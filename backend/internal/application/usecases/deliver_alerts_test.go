package usecases_test

import (
	"context"
	"errors"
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
	inc, err := incident.NewOpen("m1", at.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	ev, err := incident.NewEvent(inc, incident.EventOpened, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ApplyTransition(context.Background(), ports.IncidentTransition{
		Action: incident.ActionOpen, Incident: inc, Event: ev, Enqueue: true,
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
		WebhookURL: "https://hooks.example/hook", MaxAttempts: 3,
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
		WebhookURL: "https://hooks.example/hook", MaxAttempts: 8,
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
