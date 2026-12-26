package ports

import (
	"context"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

const (
	// DefaultAgentListLimit is used when ListByOwner is called with limit <= 0.
	DefaultAgentListLimit = 50
	// MaxAgentListLimit caps a single ListByOwner page.
	MaxAgentListLimit = 100
)

// AgentListPage is one owner-scoped page of agents.
type AgentListPage struct {
	Items      []agent.State
	NextCursor string
}

// AgentRepository persists agent registration and identity metadata.
//
// Create fails with ErrConflict on duplicate (ownerID, agentID).
// Get returns ErrNotFound when absent.
// Update requires expectedRevision and bumps Revision on success.
// ListByOwner is owner-scoped and paginated; cursors are opaque.
type AgentRepository interface {
	Create(ctx context.Context, a agent.State) error
	Get(ctx context.Context, key agent.Key) (agent.State, error)
	Update(ctx context.Context, a agent.State, expectedRevision int) error
	ListByOwner(ctx context.Context, ownerID string, limit int, cursor string) (AgentListPage, error)
	CountByOwner(ctx context.Context, ownerID string) (int, error)
}

// EnrollmentGrant is a one-use hashed authorization for certificate issuance.
type EnrollmentGrant struct {
	OwnerID   string
	AgentID   string
	Hash      string
	ExpiresAt time.Time
}

// EnrollmentRepository stores hashed grants and consumes them exactly once.
type EnrollmentRepository interface {
	PutGrant(ctx context.Context, g EnrollmentGrant) error
	// ConsumeGrant deletes the matching unexpired grant and returns it.
	// Missing, expired or already-consumed grants return ErrNotFound.
	ConsumeGrant(ctx context.Context, hash string, now time.Time) (EnrollmentGrant, error)
}

// CertificateIssuer signs short-lived agent client certificates.
// ownerID and agentID must come from an authorized grant or renew path — never the CSR.
type CertificateIssuer interface {
	Issue(ctx context.Context, ownerID, agentID string, csrDER []byte, now time.Time) ([]byte, error)
}

// RemoteJobStatus is the durable lifecycle of one private scheduled slot.
type RemoteJobStatus string

const (
	RemoteJobPending   RemoteJobStatus = "pending"
	RemoteJobLeased    RemoteJobStatus = "leased"
	RemoteJobCompleted RemoteJobStatus = "completed"
	RemoteJobExpired   RemoteJobStatus = "expired"
	RemoteJobCanceled  RemoteJobStatus = "canceled"
)

// RemoteJob is durable work associated with one monitor schedule slot.
type RemoteJob struct {
	agent.Job
	OwnerID string
	Status  RemoteJobStatus
}

// BoundTo reports owner+agent authorization for lease/commit/replay.
func (j RemoteJob) BoundTo(p agent.Principal) bool {
	return j.OwnerID == p.Owner && j.Job.BoundTo(p)
}

// DispatchPrivateInput atomically advances a private monitor schedule and
// creates a pending remote job. Claim semantics match ClaimDue for the schedule.
type DispatchPrivateInput struct {
	Monitor         monitor.Monitor
	ScheduledAt     time.Time
	NextDue         time.Time
	JobID           string
	Deadline        time.Time
	ExpectedVersion int
}

// RemoteJobRepository manages pending/leased private jobs.
//
// DispatchPrivate advances NextCheckAt and inserts a pending job in one
// transaction when the claim preconditions still hold and outstanding work
// is under MaxJobs.
// LeaseJob sets Fence when the job is still pending, the authenticated principal
// matches owner/agent with a non-revoked, non-expired certificate fingerprint,
// and the agent has remaining lease capacity. A leased job is never issued again.
// ListDeliverable returns pending jobs for an online agent up to capacity.
// ListExpired returns pending and leased jobs whose deadline has passed.
// EnqueueLocationInput inserts a pending agent job after the schedule was claimed.
type EnqueueLocationInput struct {
	Monitor         monitor.Monitor
	AgentID         string
	Alias           string
	ScheduledAt     time.Time
	JobID           string
	Deadline        time.Time
	ExpectedVersion int
}

type RemoteJobRepository interface {
	DispatchPrivate(ctx context.Context, in DispatchPrivateInput) (RemoteJob, error)
	EnqueueLocation(ctx context.Context, in EnqueueLocationInput) (RemoteJob, error)
	LeaseJob(ctx context.Context, principal agent.Principal, jobID, fence string, now time.Time) (RemoteJob, error)
	GetJob(ctx context.Context, jobID string) (RemoteJob, error)
	ListDeliverable(ctx context.Context, key agent.Key, limit int) ([]RemoteJob, error)
	ListExpired(ctx context.Context, asOf time.Time, limit int) ([]RemoteJob, error)
	CountPending(ctx context.Context, key agent.Key) (int, error)
	// CountOutstanding is pending+leased work that consumes the durable quota.
	CountOutstanding(ctx context.Context, key agent.Key) (int, error)
}

// CommitRemoteResultInput confirms a leased job and persists its observation.
// Principal is required so commit can re-validate certificate identity atomically.
type CommitRemoteResultInput struct {
	Principal agent.Principal
	Job       RemoteJob
	Report    agent.Report
	Result    check.Result
	Record    check.Record
	Now       time.Time
}

// ExpireRemoteJobInput marks an overdue pending/leased job expired and
// persists a single OutcomeUnknown observation atomically with the transition.
type ExpireRemoteJobInput struct {
	Job    RemoteJob
	Record check.Record
	Now    time.Time
}

// RemoteResultCommitter writes the terminal job state and check history together.
// A duplicate commit of an already-completed matching fence returns success
// without inserting a second history row (idempotent ACK recovery).
// Commit and Expire must be atomic across the check row and job transition.
type RemoteResultCommitter interface {
	Commit(ctx context.Context, in CommitRemoteResultInput) error
	Expire(ctx context.Context, in ExpireRemoteJobInput) error
}

// AgentSession describes one live stream session.
type AgentSession struct {
	Key       agent.Key
	SessionID string
	Capacity  int
	LastBeat  time.Time
}

// AgentSessionRegistry tracks effective live sessions (at most one per agent).
// Implementations are process-local; reconnect replaces the prior session.
type AgentSessionRegistry interface {
	Register(ctx context.Context, s AgentSession) error
	Heartbeat(ctx context.Context, key agent.Key, sessionID string, capacity int, now time.Time) error
	Unregister(ctx context.Context, key agent.Key, sessionID string) error
	GetSession(ctx context.Context, key agent.Key) (AgentSession, bool)
	Disconnect(ctx context.Context, key agent.Key) error
}
