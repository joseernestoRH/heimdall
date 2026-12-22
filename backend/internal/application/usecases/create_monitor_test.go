package usecases

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
)

type fakeClock struct {
	now time.Time
}

func (c fakeClock) Now() time.Time { return c.now }

type fakeIDs struct {
	id  string
	err error
}

func (f fakeIDs) NewID() (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.id, nil
}

type fakeRepo struct {
	mu        sync.Mutex
	items     map[string]monitor.Monitor
	createErr error
	getErr    error
	creates   int
	gets      int
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{items: make(map[string]monitor.Monitor)}
}

func (r *fakeRepo) Create(_ context.Context, m monitor.Monitor) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.creates++
	if r.createErr != nil {
		return r.createErr
	}
	if _, exists := r.items[m.ID]; exists {
		return ports.ErrConflict
	}
	r.items[m.ID] = m
	return nil
}

func (r *fakeRepo) GetByID(_ context.Context, id string) (monitor.Monitor, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gets++
	if r.getErr != nil {
		return monitor.Monitor{}, r.getErr
	}
	m, ok := r.items[id]
	if !ok {
		return monitor.Monitor{}, ports.ErrNotFound
	}
	return m, nil
}

func (r *fakeRepo) Update(_ context.Context, m monitor.Monitor) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.items[m.ID]
	if !ok {
		return ports.ErrNotFound
	}
	if current.Version != m.Version {
		return ports.ErrConflict
	}
	m.Version++
	r.items[m.ID] = m
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, id string, expectedVersion int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.items[id]
	if !ok {
		return ports.ErrNotFound
	}
	if current.Version != expectedVersion {
		return ports.ErrConflict
	}
	delete(r.items, id)
	return nil
}

func (r *fakeRepo) ListByOwner(_ context.Context, ownerID string, limit int, cursor string) (ports.MonitorListPage, error) {
	_ = limit
	_ = cursor
	r.mu.Lock()
	defer r.mu.Unlock()
	page := ports.MonitorListPage{Items: make([]monitor.Monitor, 0)}
	for _, m := range r.items {
		if m.OwnerID == ownerID {
			page.Items = append(page.Items, m)
		}
	}
	return page, nil
}

func (r *fakeRepo) ListDue(_ context.Context, asOf time.Time, limit int) ([]monitor.Monitor, error) {
	_ = asOf
	_ = limit
	return nil, nil
}

func (r *fakeRepo) ClaimDue(_ context.Context, id string, expectedDue, nextDue time.Time, expectedVersion int) (monitor.Monitor, error) {
	_ = id
	_ = expectedDue
	_ = nextDue
	_ = expectedVersion
	return monitor.Monitor{}, ports.ErrNotFound
}

func (r *fakeRepo) ReconcileMissingSchedules(_ context.Context, now time.Time, cursor string, limit int) (ports.ScheduleReconcilePage, error) {
	_ = now
	_ = cursor
	_ = limit
	return ports.ScheduleReconcilePage{}, nil
}

func (r *fakeRepo) ListMonitorIDs(context.Context, string, int) (ports.MonitorIDPage, error) {
	return ports.MonitorIDPage{}, nil
}

func (r *fakeRepo) CreateUnderQuota(ctx context.Context, m monitor.Monitor, maxPerOwner int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if maxPerOwner > 0 {
		n := 0
		for _, existing := range r.items {
			if existing.OwnerID == m.OwnerID {
				n++
				if n >= maxPerOwner {
					return ports.ErrQuotaExceeded
				}
			}
		}
	}
	r.creates++
	if r.createErr != nil {
		return r.createErr
	}
	if _, exists := r.items[m.ID]; exists {
		return ports.ErrConflict
	}
	r.items[m.ID] = m
	return nil
}

func TestCreateMonitorPersistsNormalizedConfiguration(t *testing.T) {
	repo := newFakeRepo()
	now := time.Date(2026, 12, 10, 15, 4, 5, 0, time.FixedZone("EST", -5*3600))
	uc := NewCreateMonitor(repo, fakeClock{now: now}, fakeIDs{id: "stable-id"}, 0)

	got, err := uc.Execute(context.Background(), CreateMonitorInput{
		OwnerID:  " owner-1 ",
		Name:     "  Payments API ",
		URL:      "HTTPS://Example.COM/ready",
		Interval: 45 * time.Second,
		Timeout:  10 * time.Second,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got.ID != "stable-id" {
		t.Fatalf("ID = %q, want stable-id", got.ID)
	}
	if got.Name != "Payments API" {
		t.Fatalf("Name = %q", got.Name)
	}
	if got.URL != "https://example.com/ready" {
		t.Fatalf("URL = %q", got.URL)
	}
	if got.OwnerID != "owner-1" {
		t.Fatalf("OwnerID = %q", got.OwnerID)
	}
	if !got.Enabled {
		t.Fatal("expected enabled monitor")
	}
	if got.Version != 1 {
		t.Fatalf("Version = %d, want 1", got.Version)
	}
	wantTime := now.UTC()
	if !got.CreatedAt.Equal(wantTime) || !got.UpdatedAt.Equal(wantTime) {
		t.Fatalf("timestamps = %v/%v, want %v", got.CreatedAt, got.UpdatedAt, wantTime)
	}

	stored, err := repo.GetByID(context.Background(), "stable-id")
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if stored.ID != got.ID || stored.URL != got.URL || stored.Version != got.Version {
		t.Fatalf("stored monitor %#v != returned %#v", stored, got)
	}
	if repo.gets != 1 {
		t.Fatalf("GetByID calls = %d, want 1 from the test assertion only", repo.gets)
	}
}

func TestCreateMonitorReturnsCreatedEntityWhenGetByIDWouldFail(t *testing.T) {
	repo := newFakeRepo()
	repo.getErr = errors.New("eventual consistency miss")
	uc := NewCreateMonitor(repo, fakeClock{now: time.Now().UTC()}, fakeIDs{id: "stable-id"}, 0)

	got, err := uc.Execute(context.Background(), CreateMonitorInput{
		OwnerID:  "owner-1",
		Name:     "API",
		URL:      "https://example.com",
		Interval: 30 * time.Second,
		Timeout:  5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got.ID != "stable-id" {
		t.Fatalf("ID = %q, want stable-id", got.ID)
	}
	if repo.creates != 1 {
		t.Fatalf("Create calls = %d, want 1", repo.creates)
	}
	if repo.gets != 0 {
		t.Fatalf("GetByID calls = %d, want 0 after successful Create", repo.gets)
	}

	stored, ok := repo.items["stable-id"]
	if !ok {
		t.Fatal("expected monitor to be persisted")
	}
	if stored.ID != got.ID || stored.URL != got.URL || stored.Version != got.Version {
		t.Fatalf("stored monitor %#v != returned %#v", stored, got)
	}
}

func TestCreateMonitorRejectsInvalidInputWithoutPersisting(t *testing.T) {
	repo := newFakeRepo()
	uc := NewCreateMonitor(repo, fakeClock{now: time.Now().UTC()}, fakeIDs{id: "id-1"}, 0)

	_, err := uc.Execute(context.Background(), CreateMonitorInput{
		OwnerID:  "owner-1",
		Name:     "",
		URL:      "https://example.com",
		Interval: 30 * time.Second,
		Timeout:  5 * time.Second,
	})
	if err == nil {
		t.Fatal("expected validation error")
	}
	if !errors.Is(err, monitor.ErrValidation) {
		t.Fatalf("error %v is not a validation error", err)
	}
	if repo.creates != 0 {
		t.Fatalf("repository Create called %d times, want 0", repo.creates)
	}
}

func TestCreateMonitorRejectsUnsafeURLWithoutPersisting(t *testing.T) {
	repo := newFakeRepo()
	uc := NewCreateMonitor(repo, fakeClock{now: time.Now().UTC()}, fakeIDs{id: "id-1"}, 0)

	_, err := uc.Execute(context.Background(), CreateMonitorInput{
		OwnerID:  "owner-1",
		Name:     "API",
		URL:      "http://169.254.169.254/",
		Interval: 30 * time.Second,
		Timeout:  5 * time.Second,
	})
	if err == nil {
		t.Fatal("expected policy denial")
	}
	if repo.creates != 0 {
		t.Fatalf("repository Create called %d times, want 0", repo.creates)
	}
}

func TestCreateMonitorPropagatesRepositoryError(t *testing.T) {
	repo := newFakeRepo()
	repo.createErr = errors.New("disk full")
	uc := NewCreateMonitor(repo, fakeClock{now: time.Now().UTC()}, fakeIDs{id: "id-1"}, 0)

	_, err := uc.Execute(context.Background(), CreateMonitorInput{
		OwnerID:  "owner-1",
		Name:     "API",
		URL:      "https://example.com",
		Interval: 30 * time.Second,
		Timeout:  5 * time.Second,
	})
	if err == nil {
		t.Fatal("expected repository error")
	}
	if !errors.Is(err, repo.createErr) {
		t.Fatalf("error %v does not wrap repository failure", err)
	}
}

func TestCreateMonitorHonorsCanceledContext(t *testing.T) {
	repo := newFakeRepo()
	uc := NewCreateMonitor(repo, fakeClock{now: time.Now().UTC()}, fakeIDs{id: "id-1"}, 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := uc.Execute(ctx, CreateMonitorInput{
		OwnerID:  "owner-1",
		Name:     "API",
		URL:      "https://example.com",
		Interval: 30 * time.Second,
		Timeout:  5 * time.Second,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if repo.creates != 0 {
		t.Fatal("canceled context should not persist")
	}
}

func TestCreateMonitorConcurrentQuotaIsAtomic(t *testing.T) {
	repo := newFakeRepo()
	var seq atomic.Uint64
	ids := idSeq{next: &seq}
	uc := NewCreateMonitor(repo, fakeClock{now: time.Now().UTC()}, ids, 5)

	var wg sync.WaitGroup
	var okCount, quotaCount atomic.Int32
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, err := uc.Execute(context.Background(), CreateMonitorInput{
				OwnerID:  "owner-a",
				Name:     "m",
				URL:      "https://example.com/health",
				Interval: 30 * time.Second,
				Timeout:  5 * time.Second,
			})
			switch {
			case err == nil:
				okCount.Add(1)
			case errors.Is(err, ports.ErrQuotaExceeded):
				quotaCount.Add(1)
			default:
				t.Errorf("unexpected err: %v", err)
			}
			_ = n
		}(i)
	}
	wg.Wait()
	if okCount.Load() != 5 {
		t.Fatalf("created=%d want 5", okCount.Load())
	}
	if quotaCount.Load() != 35 {
		t.Fatalf("quota=%d want 35", quotaCount.Load())
	}
}

type idSeq struct{ next *atomic.Uint64 }

func (s idSeq) NewID() (string, error) {
	return fmt.Sprintf("id-%d", s.next.Add(1)), nil
}

func TestCreateMonitorRejectsNestedTimeoutAboveBudget(t *testing.T) {
	repo := newFakeRepo()
	uc := NewCreateMonitor(repo, fakeClock{now: time.Now().UTC()}, fakeIDs{id: "tcp-1"}, 0)
	_, err := uc.Execute(context.Background(), CreateMonitorInput{
		OwnerID:  "owner-1",
		Name:     "TCP",
		URL:      "https://example.com/health",
		Interval: 30 * time.Second,
		Timeout:  5 * time.Second,
		Probe: probe.Spec{
			Type: probe.TypeTCP, Version: 1,
			TCP: &probe.TCPSpec{Host: "example.com", Port: 443, Timeout: 9 * time.Second},
		},
	})
	if err == nil {
		t.Fatal("expected nested timeout rejection")
	}
	if repo.creates != 0 {
		t.Fatal("rejected create must not persist")
	}
}

func TestCreateMonitorPrivateRequiresAuthorizedAdmin(t *testing.T) {
	repo := newFakeRepo()
	uc := NewCreateMonitor(repo, fakeClock{now: time.Now().UTC()}, fakeIDs{id: "priv-1"}, 0)

	_, err := uc.Execute(context.Background(), CreateMonitorInput{
		OwnerID:   "owner-1",
		Name:      "Private",
		Execution: monitor.ExecutionPrivateAgent,
		AgentID:   "agent-1",
		Alias:     "ready",
		Interval:  30 * time.Second,
		Timeout:   5 * time.Second,
	})
	if !errors.Is(err, ports.ErrForbidden) {
		t.Fatalf("nil access: err=%v want forbidden", err)
	}
	if repo.creates != 0 {
		t.Fatal("forbidden create must not persist")
	}

	authorized := false
	got, err := uc.Execute(context.Background(), CreateMonitorInput{
		OwnerID:   "owner-1",
		Name:      "Private",
		Execution: monitor.ExecutionPrivateAgent,
		AgentID:   "agent-1",
		Alias:     "ready",
		Interval:  30 * time.Second,
		Timeout:   5 * time.Second,
		PrivateAccess: PrivateMonitorAccess{
			Role: identity.RoleAdmin,
			AuthorizeAgent: func(ctx context.Context, ownerID, agentID string) error {
				authorized = true
				if ownerID != "owner-1" || agentID != "agent-1" {
					t.Fatalf("authorize args owner=%q agent=%q", ownerID, agentID)
				}
				return nil
			},
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !authorized || got.Execution != monitor.ExecutionPrivateAgent || got.URL != "" || got.Alias != "ready" {
		t.Fatalf("created=%#v authorized=%v", got, authorized)
	}
}

func TestCreateMonitorPrivateRejectsURL(t *testing.T) {
	repo := newFakeRepo()
	uc := NewCreateMonitor(repo, fakeClock{now: time.Now().UTC()}, fakeIDs{id: "priv-2"}, 0)
	_, err := uc.Execute(context.Background(), CreateMonitorInput{
		OwnerID:   "owner-1",
		Name:      "Private",
		Execution: monitor.ExecutionPrivateAgent,
		AgentID:   "agent-1",
		Alias:     "ready",
		URL:       "https://example.com",
		Interval:  30 * time.Second,
		Timeout:   5 * time.Second,
		PrivateAccess: PrivateMonitorAccess{
			Role:           identity.RoleAdmin,
			AuthorizeAgent: func(context.Context, string, string) error { return nil },
		},
	})
	if !errors.Is(err, monitor.ErrValidation) {
		t.Fatalf("err=%v want validation", err)
	}
	if repo.creates != 0 {
		t.Fatal("invalid private create must not persist")
	}
}
