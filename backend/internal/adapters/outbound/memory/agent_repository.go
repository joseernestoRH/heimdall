package memory

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

// AgentStore is the in-memory agent, enrollment, job and session registry.
type AgentStore struct {
	mu       sync.Mutex
	agents   map[string]agent.State // owner#id
	grants   map[string]ports.EnrollmentGrant
	jobs     map[string]ports.RemoteJob
	agentOf  map[string]string // jobID -> agentID
	sessions map[string]ports.AgentSession
	monitors ports.MonitorRepository
	checks   ports.CheckRepository
}

var (
	_ ports.AgentRepository       = (*AgentStore)(nil)
	_ ports.EnrollmentRepository  = (*AgentStore)(nil)
	_ ports.RemoteJobRepository   = (*AgentStore)(nil)
	_ ports.RemoteResultCommitter = (*AgentStore)(nil)
	_ ports.AgentSessionRegistry  = (*AgentStore)(nil)
)

// NewAgentStore constructs an empty agent store.
func NewAgentStore(monitors ports.MonitorRepository, checks ports.CheckRepository) *AgentStore {
	return &AgentStore{
		agents:   make(map[string]agent.State),
		grants:   make(map[string]ports.EnrollmentGrant),
		jobs:     make(map[string]ports.RemoteJob),
		agentOf:  make(map[string]string),
		sessions: make(map[string]ports.AgentSession),
		monitors: monitors,
		checks:   checks,
	}
}

func agentMapKey(k agent.Key) string { return k.Owner + "\x00" + k.ID }

func (s *AgentStore) Create(ctx context.Context, a agent.State) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := agentMapKey(a.Key)
	if _, ok := s.agents[key]; ok {
		return ports.ErrConflict
	}
	n := 0
	for _, existing := range s.agents {
		if existing.Owner == a.Owner {
			n++
		}
	}
	if n >= agent.MaxAgents {
		return ports.ErrQuotaExceeded
	}
	stored := a
	if stored.Capacity <= 0 {
		stored.Capacity = agent.Workers
	}
	s.agents[key] = stored
	return nil
}

func (s *AgentStore) Get(ctx context.Context, key agent.Key) (agent.State, error) {
	if err := ctx.Err(); err != nil {
		return agent.State{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.agents[agentMapKey(key)]
	if !ok {
		return agent.State{}, ports.ErrNotFound
	}
	return a, nil
}

func (s *AgentStore) Update(ctx context.Context, a agent.State, expectedRevision int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := agentMapKey(a.Key)
	cur, ok := s.agents[key]
	if !ok {
		return ports.ErrNotFound
	}
	if cur.Revision != expectedRevision {
		return ports.ErrConflict
	}
	next := a
	next.Revision = expectedRevision + 1
	s.agents[key] = next
	return nil
}

type agentCursor struct {
	ID string `json:"id"`
}

func (s *AgentStore) ListByOwner(ctx context.Context, ownerID string, limit int, cursor string) (ports.AgentListPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.AgentListPage{}, err
	}
	if limit <= 0 {
		limit = ports.DefaultAgentListLimit
	}
	if limit > ports.MaxAgentListLimit {
		limit = ports.MaxAgentListLimit
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]agent.State, 0)
	for _, a := range s.agents {
		if a.Owner == ownerID {
			items = append(items, a)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	start := 0
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			return ports.AgentListPage{}, ports.ErrInvalidCursor
		}
		var c agentCursor
		if err := json.Unmarshal(raw, &c); err != nil || c.ID == "" {
			return ports.AgentListPage{}, ports.ErrInvalidCursor
		}
		matched := false
		for i, a := range items {
			if a.ID == c.ID {
				start = i + 1
				matched = true
				break
			}
		}
		if !matched {
			return ports.AgentListPage{}, ports.ErrInvalidCursor
		}
	}
	if start > len(items) {
		start = len(items)
	}
	end := start + limit
	if end > len(items) {
		end = len(items)
	}
	page := ports.AgentListPage{Items: append([]agent.State(nil), items[start:end]...)}
	if end < len(items) {
		enc, _ := json.Marshal(agentCursor{ID: items[end-1].ID})
		page.NextCursor = base64.RawURLEncoding.EncodeToString(enc)
	}
	return page, nil
}

func (s *AgentStore) CountByOwner(ctx context.Context, ownerID string) (int, error) {
	n := 0
	cursor := ""
	for {
		page, err := s.ListByOwner(ctx, ownerID, ports.MaxAgentListLimit, cursor)
		if err != nil {
			return 0, err
		}
		n += len(page.Items)
		if page.NextCursor == "" {
			return n, nil
		}
		cursor = page.NextCursor
	}
}

func (s *AgentStore) PutGrant(ctx context.Context, g ports.EnrollmentGrant) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.grants[g.Hash]; ok {
		return ports.ErrConflict
	}
	s.grants[g.Hash] = g
	return nil
}

func (s *AgentStore) ConsumeGrant(ctx context.Context, hash string, now time.Time) (ports.EnrollmentGrant, error) {
	if err := ctx.Err(); err != nil {
		return ports.EnrollmentGrant{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.grants[hash]
	if !ok || !now.Before(g.ExpiresAt) {
		return ports.EnrollmentGrant{}, ports.ErrNotFound
	}
	delete(s.grants, hash)
	return g, nil
}

// DispatchPrivate advances NextCheckAt and inserts a pending job together.
// Preconditions match ClaimDue: enabled, expected due, and expected version.
// The schedule is left unchanged when the queue is full or the job ID exists.
func (s *AgentStore) DispatchPrivate(ctx context.Context, in ports.DispatchPrivateInput) (ports.RemoteJob, error) {
	if err := ctx.Err(); err != nil {
		return ports.RemoteJob{}, err
	}
	mem, ok := s.monitors.(*MonitorRepository)
	if !ok || mem == nil {
		return ports.RemoteJob{}, ports.ErrConflict
	}
	if strings.TrimSpace(in.JobID) == "" || in.NextDue.IsZero() {
		return ports.RemoteJob{}, ports.ErrConflict
	}

	// Monitor lock first, then the agent lock. No other method takes both.
	mem.mu.Lock()
	defer mem.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()

	current, exists := mem.items[in.Monitor.ID]
	if !exists {
		return ports.RemoteJob{}, ports.ErrNotFound
	}
	if !current.Enabled || current.Version != in.ExpectedVersion {
		return ports.RemoteJob{}, ports.ErrConflict
	}
	due := in.ScheduledAt.UTC()
	if current.NextCheckAt.IsZero() || !current.NextCheckAt.Equal(due) {
		return ports.RemoteJob{}, ports.ErrConflict
	}
	if current.OwnerID != in.Monitor.OwnerID || current.AgentID == "" || current.AgentID != in.Monitor.AgentID ||
		current.ExecutionMode() != monitor.ExecutionPrivateAgent {
		return ports.RemoteJob{}, ports.ErrConflict
	}
	outstanding := 0
	for id, j := range s.jobs {
		if j.OwnerID == current.OwnerID && s.agentOf[id] == current.AgentID &&
			(j.Status == ports.RemoteJobPending || j.Status == ports.RemoteJobLeased) {
			outstanding++
		}
	}
	if outstanding >= agent.MaxJobs {
		return ports.RemoteJob{}, agent.ErrBusy
	}
	if _, exists := s.jobs[in.JobID]; exists {
		return ports.RemoteJob{}, ports.ErrConflict
	}

	current.NextCheckAt = in.NextDue.UTC()
	current.UpdatedAt = time.Now().UTC()
	mem.items[current.ID] = current

	job := ports.RemoteJob{
		Job: agent.Job{
			ID: in.JobID, AgentID: current.AgentID, MonitorID: current.ID, Alias: current.Alias,
			Version: current.Version, ScheduledAt: due, Deadline: in.Deadline.UTC(),
			Timeout: current.Timeout,
		},
		OwnerID: current.OwnerID,
		Status:  ports.RemoteJobPending,
	}
	s.jobs[in.JobID] = job
	s.agentOf[in.JobID] = current.AgentID
	return job, nil
}

// EnqueueLocation inserts a pending job for one agent location after ClaimDue.
func (s *AgentStore) EnqueueLocation(ctx context.Context, in ports.EnqueueLocationInput) (ports.RemoteJob, error) {
	if err := ctx.Err(); err != nil {
		return ports.RemoteJob{}, err
	}
	if strings.TrimSpace(in.JobID) == "" || strings.TrimSpace(in.AgentID) == "" {
		return ports.RemoteJob{}, ports.ErrConflict
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	outstanding := 0
	for id, j := range s.jobs {
		if j.OwnerID == in.Monitor.OwnerID && s.agentOf[id] == in.AgentID &&
			(j.Status == ports.RemoteJobPending || j.Status == ports.RemoteJobLeased) {
			outstanding++
		}
	}
	if outstanding >= agent.MaxJobs {
		return ports.RemoteJob{}, agent.ErrBusy
	}
	if _, exists := s.jobs[in.JobID]; exists {
		return ports.RemoteJob{}, ports.ErrConflict
	}
	alias := strings.TrimSpace(in.Alias)
	if alias == "" {
		alias = in.Monitor.Alias
	}
	job := ports.RemoteJob{
		Job: agent.Job{
			ID: in.JobID, AgentID: in.AgentID, MonitorID: in.Monitor.ID, Alias: alias,
			Version: in.ExpectedVersion, ScheduledAt: in.ScheduledAt.UTC(), Deadline: in.Deadline.UTC(),
			Timeout: in.Monitor.Timeout,
		},
		OwnerID: in.Monitor.OwnerID,
		Status:  ports.RemoteJobPending,
	}
	s.jobs[in.JobID] = job
	s.agentOf[in.JobID] = in.AgentID
	return job, nil
}

func (s *AgentStore) LeaseJob(ctx context.Context, principal agent.Principal, jobID, fence string, now time.Time) (ports.RemoteJob, error) {
	if err := ctx.Err(); err != nil {
		return ports.RemoteJob{}, err
	}
	if strings.TrimSpace(fence) == "" || principal.Fingerprint == "" {
		return ports.RemoteJob{}, agent.ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[jobID]
	if !ok {
		return ports.RemoteJob{}, ports.ErrNotFound
	}
	if job.OwnerID != principal.Owner || s.agentOf[jobID] != principal.ID {
		return ports.RemoteJob{}, agent.ErrDenied
	}
	ag, ok := s.agents[agentMapKey(principal.Key)]
	if !ok || !ag.Allows(principal, now) {
		return ports.RemoteJob{}, agent.ErrDenied
	}
	if job.Status != ports.RemoteJobPending || job.Fence != "" {
		return ports.RemoteJob{}, ports.ErrConflict
	}
	if !now.Before(job.Deadline) {
		return ports.RemoteJob{}, agent.ErrDenied
	}
	if ag.Capacity <= 0 {
		return ports.RemoteJob{}, agent.ErrBusy
	}
	leased := 0
	for id, j := range s.jobs {
		if j.Status == ports.RemoteJobLeased && j.OwnerID == principal.Owner && s.agentOf[id] == principal.ID {
			leased++
		}
	}
	if leased >= ag.Capacity {
		return ports.RemoteJob{}, agent.ErrBusy
	}
	job.Fence = fence
	job.Status = ports.RemoteJobLeased
	s.jobs[jobID] = job
	return job, nil
}

func (s *AgentStore) GetJob(ctx context.Context, jobID string) (ports.RemoteJob, error) {
	if err := ctx.Err(); err != nil {
		return ports.RemoteJob{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[jobID]
	if !ok {
		return ports.RemoteJob{}, ports.ErrNotFound
	}
	return job, nil
}

func (s *AgentStore) ListDeliverable(ctx context.Context, key agent.Key, limit int) ([]ports.RemoteJob, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > agent.MaxJobs {
		limit = agent.MaxJobs
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	out := make([]ports.RemoteJob, 0)
	for id, j := range s.jobs {
		if j.Status == ports.RemoteJobPending && j.OwnerID == key.Owner && s.agentOf[id] == key.ID && now.Before(j.Deadline) {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ScheduledAt.Before(out[j].ScheduledAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *AgentStore) ListExpired(ctx context.Context, asOf time.Time, limit int) ([]ports.RemoteJob, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ports.RemoteJob, 0)
	for _, j := range s.jobs {
		if (j.Status == ports.RemoteJobLeased || j.Status == ports.RemoteJobPending) && !asOf.Before(j.Deadline) {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Deadline.Equal(out[j].Deadline) {
			return out[i].ID < out[j].ID
		}
		return out[i].Deadline.Before(out[j].Deadline)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *AgentStore) CountPending(ctx context.Context, key agent.Key) (int, error) {
	jobs, err := s.ListDeliverable(ctx, key, agent.MaxJobs)
	if err != nil {
		return 0, err
	}
	return len(jobs), nil
}

func (s *AgentStore) CountOutstanding(ctx context.Context, key agent.Key) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for id, j := range s.jobs {
		if j.OwnerID == key.Owner && s.agentOf[id] == key.ID &&
			(j.Status == ports.RemoteJobPending || j.Status == ports.RemoteJobLeased) {
			n++
		}
	}
	return n, nil
}

func (s *AgentStore) Commit(ctx context.Context, in ports.CommitRemoteResultInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.checks == nil {
		return errors.New("check repository required")
	}
	if in.Principal.Fingerprint == "" || !in.Job.BoundTo(in.Principal) {
		return agent.ErrDenied
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ag, ok := s.agents[agentMapKey(in.Principal.Key)]
	if !ok || !ag.Allows(in.Principal, in.Now) {
		return agent.ErrDenied
	}
	job, ok := s.jobs[in.Job.ID]
	if !ok {
		return ports.ErrNotFound
	}
	if job.Status == ports.RemoteJobCompleted && job.Fence == in.Report.Fence {
		return nil
	}
	if job.Status != ports.RemoteJobLeased || job.Fence != in.Report.Fence {
		return agent.ErrDenied
	}
	if job.OwnerID != in.Principal.Owner || job.AgentID != in.Principal.ID || s.agentOf[job.ID] != in.Principal.ID {
		return agent.ErrDenied
	}
	if !in.Now.Before(job.Deadline) {
		return agent.ErrDenied
	}
	if err := s.checks.Put(ctx, in.Record); err != nil {
		return err
	}
	job.Status = ports.RemoteJobCompleted
	s.jobs[in.Job.ID] = job
	return nil
}

func (s *AgentStore) Expire(ctx context.Context, in ports.ExpireRemoteJobInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.checks == nil {
		return errors.New("check repository required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[in.Job.ID]
	if !ok {
		return ports.ErrNotFound
	}
	if job.Status == ports.RemoteJobExpired {
		return nil
	}
	observed := in.Job
	if observed.Status != ports.RemoteJobPending && observed.Status != ports.RemoteJobLeased {
		observed = job
	}
	if job.Status != observed.Status {
		return ports.ErrConflict
	}
	if job.Status != ports.RemoteJobPending && job.Status != ports.RemoteJobLeased {
		return ports.ErrConflict
	}
	if job.Status == ports.RemoteJobLeased && job.Fence != observed.Fence {
		return ports.ErrConflict
	}
	if in.Now.Before(job.Deadline) {
		return ports.ErrConflict
	}
	if err := s.checks.Put(ctx, in.Record); err != nil {
		return err
	}
	job.Status = ports.RemoteJobExpired
	job.Fence = ""
	s.jobs[in.Job.ID] = job
	return nil
}

func (s *AgentStore) Register(ctx context.Context, sess ports.AgentSession) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[agentMapKey(sess.Key)] = sess
	return nil
}

func (s *AgentStore) Heartbeat(ctx context.Context, key agent.Key, sessionID string, capacity int, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[agentMapKey(key)]
	if !ok || sess.SessionID != sessionID {
		return ports.ErrConflict
	}
	sess.Capacity = capacity
	sess.LastBeat = now.UTC()
	s.sessions[agentMapKey(key)] = sess
	if a, ok := s.agents[agentMapKey(key)]; ok {
		a.LastBeat = now.UTC()
		a.Capacity = capacity
		s.agents[agentMapKey(key)] = a
	}
	return nil
}

func (s *AgentStore) Unregister(ctx context.Context, key agent.Key, sessionID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[agentMapKey(key)]
	if ok && sess.SessionID == sessionID {
		delete(s.sessions, agentMapKey(key))
	}
	return nil
}

func (s *AgentStore) GetSession(ctx context.Context, key agent.Key) (ports.AgentSession, bool) {
	_ = ctx
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[agentMapKey(key)]
	return sess, ok
}

func (s *AgentStore) Disconnect(ctx context.Context, key agent.Key) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, agentMapKey(key))
	return nil
}
