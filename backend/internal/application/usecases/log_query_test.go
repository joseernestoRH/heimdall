package usecases

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
)

var logNow = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

func logRange() LogRange {
	return LogRange{From: logNow.Add(-time.Hour), To: logNow}
}

func seedLogStore(t *testing.T) *memory.TelemetryRepository {
	t.Helper()
	store := memory.NewTelemetryRepository()
	write := func(owner, service, body, trace, span, severity string, at time.Time) {
		t.Helper()
		if err := store.Write(context.Background(), ports.Record{
			OwnerID: owner, Signal: "log", ServiceName: service, ServiceNamespace: "shop", Environment: "prod",
			TraceID: trace, SpanID: span, Timestamp: at, Body: body, SeverityText: severity,
			Attributes: map[string]string{"note": body},
		}); err != nil {
			t.Fatal(err)
		}
	}
	write("owner-a", "checkout", "failed once", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "01", "ERROR", logNow.Add(-3*time.Minute))
	write("owner-a", "checkout", "failed twice", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "02", "ERROR", logNow.Add(-2*time.Minute))
	write("owner-a", "billing", "ok", "", "", "INFO", logNow.Add(-time.Minute))
	write("owner-b", "checkout", "foreign", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "01", "ERROR", logNow.Add(-time.Minute))
	if err := store.Write(context.Background(), ports.Record{
		OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", SpanID: "01",
		Timestamp: logNow.Add(-3 * time.Minute), Body: "GET /checkout",
		Span: &ports.SpanData{Kind: apm.KindServer, Status: apm.SpanOK, End: logNow.Add(-3 * time.Minute)},
	}); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestLogSearchFiltersPagesAndDeduplicates(t *testing.T) {
	store := seedLogStore(t)
	if err := store.Write(context.Background(), ports.Record{
		OwnerID: "owner-a", Signal: "log", ServiceName: "checkout", ServiceNamespace: "shop", Environment: "prod",
		TraceID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", SpanID: "01", Timestamp: logNow.Add(-3 * time.Minute),
		Body: "failed once", SeverityText: "ERROR", Attributes: map[string]string{"note": "failed once"},
	}); err != nil {
		t.Fatal(err)
	}
	uc := NewLogQuery(store).WithLimits(LogLimits{Page: 1})
	req := LogSearchRequest{Range: logRange(), Service: "checkout", Environment: "prod", Severity: "ERROR", Query: "fail"}
	first, err := uc.Search(context.Background(), "owner-a", req)
	if err != nil || len(first.Items) != 1 || first.Items[0].Body != "failed twice" || first.NextCursor == "" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	req.Cursor = first.NextCursor
	second, err := uc.Search(context.Background(), "owner-a", req)
	if err != nil || len(second.Items) != 1 || second.Items[0].Body != "failed once" || second.NextCursor != "" {
		t.Fatalf("second=%+v err=%v", second, err)
	}
	again, err := NewLogQuery(store).Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange(), Service: "checkout", Environment: "prod", Severity: "ERROR", Query: "fail"})
	if err != nil || len(again.Items) != 2 || again.Items[0].ID != first.Items[0].ID {
		t.Fatalf("repeat=%+v err=%v", again, err)
	}
}

func TestLogSearchRefusesForeignTraceAndBadCursor(t *testing.T) {
	uc := NewLogQuery(seedLogStore(t))
	if _, err := uc.Search(context.Background(), "owner-b", LogSearchRequest{Range: logRange(), TraceID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("missing trace err=%v", err)
	}
	if _, err := uc.Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange(), TraceID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("unknown trace err=%v", err)
	}
	page, err := uc.WithLimits(LogLimits{Page: 1}).Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange()})
	if err != nil || page.NextCursor == "" {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	if _, err := uc.Search(context.Background(), "owner-b", LogSearchRequest{Range: logRange(), Cursor: page.NextCursor}); !errors.Is(err, ErrLogInvalid) {
		t.Fatalf("foreign cursor err=%v", err)
	}
	if _, err := uc.Search(context.Background(), "owner-a", LogSearchRequest{Range: LogRange{From: logNow.Add(-7 * 24 * time.Hour), To: logNow}}); !errors.Is(err, ErrLogInvalid) {
		t.Fatalf("wide window err=%v", err)
	}
}

func TestLogSearchRefusesBroadScanAndBusySlot(t *testing.T) {
	store := seedLogStore(t)
	uc := NewLogQuery(store).WithLimits(LogLimits{MaxScan: 2, InFlight: 1})
	if _, err := uc.Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange()}); !errors.Is(err, ErrLogTooBroad) {
		t.Fatalf("broad err=%v", err)
	}

	entered := make(chan struct{})
	blocked := blockingLogStore{LogStore: store, entered: entered, release: make(chan struct{})}
	busy := NewLogQuery(blocked).WithLimits(LogLimits{InFlight: 1, Timeout: time.Second})
	done := make(chan error, 1)
	go func() {
		_, err := busy.Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange()})
		done <- err
	}()
	<-entered
	if _, err := busy.Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange()}); !errors.Is(err, ErrLogBusy) {
		t.Fatalf("busy err=%v", err)
	}
	close(blocked.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestLogSearchSharesSlotWithAPM(t *testing.T) {
	store := seedLogStore(t)
	apmQuery := NewAPMQuery(store).WithLimits(APMLimits{InFlight: 1})
	logs := NewLogQuery(store).WithGate(apmQuery.Gate()).WithLimits(LogLimits{InFlight: 1})
	entered := make(chan struct{})
	hold := blockingAPMStore{APMStore: store, entered: entered, release: make(chan struct{})}
	apmQuery.store = hold
	done := make(chan error, 1)
	go func() {
		_, err := apmQuery.Search(context.Background(), "owner-a", APMTraceSearch{Range: APMRange{From: logNow.Add(-time.Hour), To: logNow}})
		done <- err
	}()
	<-entered
	if _, err := logs.Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange()}); !errors.Is(err, ErrLogBusy) {
		t.Fatalf("shared slot err=%v", err)
	}
	close(hold.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestLogSearchKeepsSameTimestampBodyWithDifferentSeverity(t *testing.T) {
	store := memory.NewTelemetryRepository()
	at := logNow.Add(-time.Minute)
	write := func(severity string, number int32) {
		t.Helper()
		if err := store.Write(context.Background(), ports.Record{
			OwnerID: "owner-a", Signal: "log", ServiceName: "checkout", Timestamp: at,
			Body: "same", SeverityText: severity, SeverityNumber: number,
		}); err != nil {
			t.Fatal(err)
		}
	}
	write("INFO", 9)
	write("ERROR", 17)
	uc := NewLogQuery(store).WithLimits(LogLimits{Page: 1})
	first, err := uc.Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange()})
	if err != nil || len(first.Items) != 1 || first.NextCursor == "" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	second, err := uc.Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange(), Cursor: first.NextCursor})
	if err != nil || len(second.Items) != 1 || second.NextCursor != "" {
		t.Fatalf("second=%+v err=%v", second, err)
	}
	if first.Items[0].ID == second.Items[0].ID || first.Items[0].Severity == second.Items[0].Severity {
		t.Fatalf("collapsed severities first=%+v second=%+v", first.Items[0], second.Items[0])
	}
	reversed := memory.NewTelemetryRepository()
	if err := reversed.Write(context.Background(), ports.Record{
		OwnerID: "owner-a", Signal: "log", ServiceName: "checkout", Timestamp: at,
		Body: "same", SeverityText: "ERROR", SeverityNumber: 17,
	}); err != nil {
		t.Fatal(err)
	}
	if err := reversed.Write(context.Background(), ports.Record{
		OwnerID: "owner-a", Signal: "log", ServiceName: "checkout", Timestamp: at,
		Body: "same", SeverityText: "INFO", SeverityNumber: 9,
	}); err != nil {
		t.Fatal(err)
	}
	again, err := NewLogQuery(reversed).Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange()})
	forward, ferr := NewLogQuery(store).Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange()})
	if err != nil || ferr != nil || len(again.Items) != 2 || len(forward.Items) != 2 {
		t.Fatalf("order pages again=%+v forward=%+v err=%v ferr=%v", again, forward, err, ferr)
	}
	if again.Items[0].ID != forward.Items[0].ID || again.Items[1].ID != forward.Items[1].ID {
		t.Fatalf("arrival order changed paging again=%+v forward=%+v", again.Items, forward.Items)
	}
}

func TestLogSearchIncludesLateArrivalOnANewPage(t *testing.T) {
	store := seedLogStore(t)
	uc := NewLogQuery(store)
	first, err := uc.Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange()})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(context.Background(), ports.Record{
		OwnerID: "owner-a", Signal: "log", ServiceName: "checkout", Timestamp: logNow.Add(-30 * time.Second), Body: "late",
	}); err != nil {
		t.Fatal(err)
	}
	again, err := uc.Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange()})
	if err != nil || len(again.Items) != len(first.Items)+1 || again.Items[0].Body != "late" {
		t.Fatalf("late=%+v err=%v", again, err)
	}
}

type blockingLogStore struct {
	ports.LogStore
	entered chan struct{}
	release chan struct{}
}

func (s blockingLogStore) ScanLogs(ctx context.Context, ownerID string, from, to time.Time, visit func(ports.Record) error) error {
	close(s.entered)
	select {
	case <-s.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return s.LogStore.ScanLogs(ctx, ownerID, from, to, visit)
}

type blockingAPMStore struct {
	ports.APMStore
	entered chan struct{}
	release chan struct{}
}

func (s blockingAPMStore) ScanTraceSpans(ctx context.Context, ownerID string, filter ports.TraceScanFilter, visit func(apm.Span) error) error {
	close(s.entered)
	select {
	case <-s.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return s.APMStore.ScanTraceSpans(ctx, ownerID, filter, visit)
}

func TestLogSearchBoundsLargeBodiesAndHonoursCancellation(t *testing.T) {
	store := memory.NewTelemetryRepository()
	body := strings.Repeat("a", 8<<10)
	attrs := map[string]string{"blob": strings.Repeat("b", 1024)}
	for i := 0; i < 80; i++ {
		if err := store.Write(context.Background(), ports.Record{
			OwnerID: "owner-a", Signal: "log", ServiceName: "checkout", Timestamp: logNow.Add(-time.Duration(i+1) * time.Second),
			Body: body, SeverityText: "INFO", Attributes: attrs,
		}); err != nil {
			t.Fatal(err)
		}
	}
	uc := NewLogQuery(store)
	page, err := uc.Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange()})
	if err != nil || len(page.Items) != 50 || page.NextCursor == "" {
		t.Fatalf("large page items=%d cursor=%q err=%v", len(page.Items), page.NextCursor, err)
	}
	if page.Items[0].Body != body || page.Items[0].Attributes["blob"] != attrs["blob"] {
		t.Fatal("large body or attributes were dropped from the page")
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := uc.Search(cancelled, "owner-a", LogSearchRequest{Range: logRange()}); err == nil {
		t.Fatal("cancelled search returned a successful page")
	}

	ignore := ignoreCancelLogStore{LogStore: store}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := NewLogQuery(ignore).Search(ctx, "owner-a", LogSearchRequest{Range: logRange()}); err == nil {
		t.Fatal("search succeeded after the store ignored cancellation")
	}
}

type ignoreCancelLogStore struct {
	ports.LogStore
}

func (s ignoreCancelLogStore) CountLogs(ctx context.Context, ownerID string, from, to time.Time) (int, error) {
	return s.LogStore.CountLogs(context.Background(), ownerID, from, to)
}

func (s ignoreCancelLogStore) ScanLogs(ctx context.Context, ownerID string, from, to time.Time, visit func(ports.Record) error) error {
	return s.LogStore.ScanLogs(context.Background(), ownerID, from, to, visit)
}

func (s ignoreCancelLogStore) HasTrace(ctx context.Context, ownerID, traceID string) (bool, error) {
	return s.LogStore.HasTrace(context.Background(), ownerID, traceID)
}

func TestLogSearchRejectsControlCharacters(t *testing.T) {
	uc := NewLogQuery(seedLogStore(t))
	if _, err := uc.Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange(), Query: "bad\n"}); !errors.Is(err, ErrLogInvalid) {
		t.Fatalf("control err=%v", err)
	}
	if _, err := uc.Search(context.Background(), "owner-a", LogSearchRequest{Range: logRange(), Query: fmt.Sprintf("%0256d", 1)}); !errors.Is(err, ErrLogInvalid) {
		t.Fatalf("long err=%v", err)
	}
}
