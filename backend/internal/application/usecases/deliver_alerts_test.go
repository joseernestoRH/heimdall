package usecases_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

type stubNotify struct {
	mu       sync.Mutex
	failN    int
	calls    int
	lastBody []byte
	lastID   string
}

func (s *stubNotify) Deliver(_ context.Context, req ports.NotificationRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.lastBody = append([]byte(nil), req.Body...)
	s.lastID = req.EventID
	if s.calls <= s.failN {
		return errors.New("transient webhook failure")
	}
	return nil
}

func seedPendingEvent(t *testing.T, repo *memory.IncidentRepository, at time.Time) incident.Event {
	t.Helper()
	return seedPendingEventFor(t, repo, "m1", at)
}

func seedPendingEventFor(t *testing.T, repo *memory.IncidentRepository, monitorID string, at time.Time) incident.Event {
	t.Helper()
	inc, err := incident.NewOpen(monitorID, at.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	ev, err := incident.NewEvent(inc, incident.EventOpened, at)
	if err != nil {
		t.Fatal(err)
	}
	ev.Destination = incident.DestinationID(secretHookURL)
	tr, err := repo.GetTracker(context.Background(), inc.MonitorID)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ApplyTransition(context.Background(), ports.IncidentTransition{
		Action: incident.ActionOpen, Incident: inc, Event: ev, Enqueue: true,
		Tracker: tr, ExpectedTrackerVersion: tr.Version,
	}); err != nil {
		t.Fatal(err)
	}
	return ev
}

func TestDeliverAlerts_AC04_RetriesThenDeadLetter(t *testing.T) {
	repo := memory.NewIncidentRepository()
	clk := &mutableClock{now: historyNow}
	ev := seedPendingEvent(t, repo, historyNow)
	notify := &stubNotify{failN: 100}
	opts := usecases.DeliverAlertsOptions{
		WebhookURL: secretHookURL, MaxAttempts: 3,
		BackoffBase: time.Millisecond, BackoffMax: time.Second,
	}
	uc := usecases.NewDeliverAlerts(repo, notify, clk, opts)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if err := uc.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		clk.Advance(time.Minute)
	}
	got, err := repo.GetEvent(ctx, ev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != incident.DeliveryDeadLettered || got.Attempts != 3 || got.LastError == "" {
		t.Fatalf("event=%+v want dead_lettered after 3 attempts", got)
	}
	if notify.calls != 3 {
		t.Fatalf("calls=%d", notify.calls)
	}
}

func TestDeliverAlerts_SuccessMarksDelivered(t *testing.T) {
	repo := memory.NewIncidentRepository()
	clk := fixedClock{now: historyNow}
	ev := seedPendingEvent(t, repo, historyNow)
	notify := &stubNotify{}
	uc := usecases.NewDeliverAlerts(repo, notify, clk, usecases.DeliverAlertsOptions{
		WebhookURL: secretHookURL, MaxAttempts: 8,
	})
	if err := uc.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetEvent(context.Background(), ev.ID)
	if err != nil || got.State != incident.DeliveryDelivered {
		t.Fatalf("event=%+v err=%v", got, err)
	}
	if notify.lastID != ev.ID || len(notify.lastBody) == 0 {
		t.Fatalf("notify=%+v", notify)
	}
}

const secretHookURL = "https://hooks.example/services/SECRETPATHTOKEN?token=SECRETQUERYTOKEN"

// staleIndex serves fixed (possibly stale) copies from the due index while the
// underlying repository holds the authoritative state.
type staleIndex struct {
	*memory.IncidentRepository
	stale []incident.Event
}

func (s *staleIndex) ListDueEvents(context.Context, time.Time, int) ([]incident.Event, error) {
	return s.stale, nil
}

func TestDeliverAlerts_StaleIndexCopyIsNotDelivered(t *testing.T) {
	ctx := context.Background()
	repo := memory.NewIncidentRepository()
	delivered := seedPendingEventFor(t, repo, "m1", historyNow)
	rescheduled := seedPendingEventFor(t, repo, "m2", historyNow)
	if err := repo.MarkDelivered(ctx, delivered.ID, 0, historyNow); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkAttempt(ctx, rescheduled.ID, 0, ports.DeliveryAttempt{
		Attempts: 1, NextAttempt: historyNow.Add(time.Hour), LastError: "timeout", At: historyNow,
	}); err != nil {
		t.Fatal(err)
	}
	notify := &stubNotify{}
	uc := usecases.NewDeliverAlerts(&staleIndex{IncidentRepository: repo, stale: []incident.Event{delivered, rescheduled}},
		notify, fixedClock{now: historyNow}, usecases.DeliverAlertsOptions{WebhookURL: secretHookURL, MaxAttempts: 2})
	if err := uc.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if notify.calls != 0 {
		t.Fatalf("calls=%d: stale index copies must be re-read before sending", notify.calls)
	}
	got, _ := repo.GetEvent(ctx, rescheduled.ID)
	if got.Attempts != 1 || got.State != incident.DeliveryPending {
		t.Fatalf("stale copy overwrote progress: %+v", got)
	}
}

func TestDeliverAlerts_MarkRequiresExpectedAttempts(t *testing.T) {
	ctx := context.Background()
	repo := memory.NewIncidentRepository()
	ev := seedPendingEvent(t, repo, historyNow)
	if err := repo.MarkAttempt(ctx, ev.ID, 0, ports.DeliveryAttempt{Attempts: 1, NextAttempt: historyNow, At: historyNow}); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkAttempt(ctx, ev.ID, 0, ports.DeliveryAttempt{Attempts: 1, NextAttempt: historyNow, At: historyNow}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("err=%v want conflict for stale attempt count", err)
	}
	if err := repo.MarkDelivered(ctx, ev.ID, 0, historyNow); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("err=%v want conflict for stale attempt count", err)
	}
}

// failingMarks fails every MarkAttempt / MarkDelivered.
type failingMarks struct {
	*memory.IncidentRepository
}

func (failingMarks) MarkAttempt(context.Context, string, int, ports.DeliveryAttempt) error {
	return errors.New("dynamodb throttled")
}

func (failingMarks) MarkDelivered(context.Context, string, int, time.Time) error {
	return errors.New("dynamodb throttled")
}

func TestDeliverAlerts_PersistenceFailuresAreReturnedAndBatchContinues(t *testing.T) {
	repo := memory.NewIncidentRepository()
	a := seedPendingEventFor(t, repo, "m1", historyNow)
	b := seedPendingEventFor(t, repo, "m2", historyNow)
	notify := &stubNotify{failN: 1}
	uc := usecases.NewDeliverAlerts(failingMarks{repo}, notify, fixedClock{now: historyNow},
		usecases.DeliverAlertsOptions{WebhookURL: secretHookURL, MaxAttempts: 8})
	err := uc.Tick(context.Background())
	if err == nil {
		t.Fatal("persistence failures must be returned")
	}
	if notify.calls != 2 {
		t.Fatalf("calls=%d: batch must continue after a failure", notify.calls)
	}
	msg := err.Error()
	if !strings.Contains(msg, a.ID) || !strings.Contains(msg, b.ID) {
		t.Fatalf("error should identify both events: %q", msg)
	}
	if strings.Contains(msg, "SECRET") || strings.Contains(msg, "hooks.example") {
		t.Fatalf("error leaks webhook URL: %q", msg)
	}
}

// slowNotify advances the clock as if the request took d, then fails.
type slowNotify struct {
	clk *mutableClock
	d   time.Duration
	err error
}

func (s *slowNotify) Deliver(context.Context, ports.NotificationRequest) error {
	s.clk.Advance(s.d)
	return s.err
}

func TestDeliverAlerts_BackoffMeasuredFromAttemptCompletion(t *testing.T) {
	repo := memory.NewIncidentRepository()
	clk := &mutableClock{now: historyNow}
	ev := seedPendingEvent(t, repo, historyNow)
	notify := &slowNotify{clk: clk, d: 10 * time.Second, err: &ports.NotificationError{Class: "timeout"}}
	uc := usecases.NewDeliverAlerts(repo, notify, clk, usecases.DeliverAlertsOptions{
		WebhookURL: secretHookURL, MaxAttempts: 8, BackoffBase: time.Second, BackoffMax: time.Minute,
	})
	if err := uc.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ := repo.GetEvent(context.Background(), ev.ID)
	want := historyNow.Add(10*time.Second + time.Second)
	if !got.NextAttempt.Equal(want) || !got.UpdatedAt.Equal(historyNow.Add(10*time.Second)) {
		t.Fatalf("next=%v updated=%v want next=%v", got.NextAttempt, got.UpdatedAt, want)
	}
	if err := uc.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.GetEvent(context.Background(), ev.ID); got.Attempts != 1 {
		t.Fatalf("attempts=%d: next tick must respect backoff", got.Attempts)
	}
}

type errNotify struct{ err error }

func (e errNotify) Deliver(context.Context, ports.NotificationRequest) error { return e.err }

func TestDeliverAlerts_LastErrorIsSanitized(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"classified", &ports.NotificationError{Class: "connect"}, "connect"},
		{"status", &ports.NotificationError{Class: "http_status", StatusCode: 502}, "http_status 502"},
		{"raw_transport_error", errors.New(`Post "` + secretHookURL + `": dial tcp 203.0.113.10:443: connect: connection refused`), "delivery_failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := memory.NewIncidentRepository()
			ev := seedPendingEvent(t, repo, historyNow)
			uc := usecases.NewDeliverAlerts(repo, errNotify{tc.err}, fixedClock{now: historyNow},
				usecases.DeliverAlertsOptions{WebhookURL: secretHookURL, MaxAttempts: 8})
			if err := uc.Tick(context.Background()); err != nil {
				t.Fatal(err)
			}
			got, _ := repo.GetEvent(context.Background(), ev.ID)
			if got.LastError != tc.want {
				t.Fatalf("lastError=%q want %q", got.LastError, tc.want)
			}
		})
	}
}

type cancelNotify struct{ cancel context.CancelFunc }

func (c cancelNotify) Deliver(ctx context.Context, _ ports.NotificationRequest) error {
	c.cancel()
	return ctx.Err()
}

func TestDeliverAlerts_ParentCancelDoesNotCountAttempt(t *testing.T) {
	repo := memory.NewIncidentRepository()
	ev := seedPendingEvent(t, repo, historyNow)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	uc := usecases.NewDeliverAlerts(repo, cancelNotify{cancel}, fixedClock{now: historyNow},
		usecases.DeliverAlertsOptions{WebhookURL: secretHookURL, MaxAttempts: 8})
	if err := uc.Tick(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v want context.Canceled", err)
	}
	got, _ := repo.GetEvent(context.Background(), ev.ID)
	if got.Attempts != 0 || got.State != incident.DeliveryPending {
		t.Fatalf("event=%+v: interrupted attempt must not be counted", got)
	}
}

func TestDeliverAlerts_DestinationChangeIsRefusedAndObservable(t *testing.T) {
	ctx := context.Background()
	repo := memory.NewIncidentRepository()
	ev := seedPendingEvent(t, repo, historyNow) // bound to secretHookURL
	notify := &stubNotify{}
	const newURL = "https://other-hooks.example/services/NEWTOKEN"
	uc := usecases.NewDeliverAlerts(repo, notify, fixedClock{now: historyNow},
		usecases.DeliverAlertsOptions{WebhookURL: newURL, MaxAttempts: 8})
	err := uc.Tick(ctx)
	if !errors.Is(err, usecases.ErrDestinationMismatch) {
		t.Fatalf("err=%v want ErrDestinationMismatch", err)
	}
	if strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "NEWTOKEN") || strings.Contains(err.Error(), "hooks.example") {
		t.Fatalf("mismatch error leaks a URL: %q", err.Error())
	}
	if notify.calls != 0 {
		t.Fatalf("calls=%d: event must not be sent to a different destination", notify.calls)
	}
	got, _ := repo.GetEvent(ctx, ev.ID)
	if got.State != incident.DeliveryDeadLettered || got.LastError != usecases.LastErrorDestinationMismatch || got.Attempts != 0 {
		t.Fatalf("event=%+v want dead_lettered destination_mismatch without an attempt", got)
	}
	if err := uc.Tick(ctx); err != nil {
		t.Fatalf("second tick err=%v: mismatch is reported once", err)
	}
}

func TestDeliverAlerts_EventWithoutDestinationIsRefused(t *testing.T) {
	ctx := context.Background()
	repo := memory.NewIncidentRepository()
	inc, _ := incident.NewOpen("m1", historyNow.Add(-time.Hour))
	ev, _ := incident.NewEvent(inc, incident.EventOpened, historyNow)
	tr, _ := repo.GetTracker(ctx, "m1")
	if err := repo.ApplyTransition(ctx, ports.IncidentTransition{
		Action: incident.ActionOpen, Incident: inc, Event: ev, Enqueue: true, Tracker: tr,
	}); err != nil {
		t.Fatal(err)
	}
	notify := &stubNotify{}
	uc := usecases.NewDeliverAlerts(repo, notify, fixedClock{now: historyNow},
		usecases.DeliverAlertsOptions{WebhookURL: secretHookURL, MaxAttempts: 8})
	if err := uc.Tick(ctx); !errors.Is(err, usecases.ErrDestinationMismatch) || notify.calls != 0 {
		t.Fatalf("err=%v calls=%d", err, notify.calls)
	}
}

func TestDeliverAlerts_EmptyURLNoOp(t *testing.T) {
	repo := memory.NewIncidentRepository()
	seedPendingEvent(t, repo, historyNow)
	notify := &stubNotify{}
	uc := usecases.NewDeliverAlerts(repo, notify, fixedClock{now: historyNow}, usecases.DeliverAlertsOptions{})
	if err := uc.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if notify.calls != 0 {
		t.Fatalf("calls=%d", notify.calls)
	}
}
