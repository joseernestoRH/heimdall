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
	"github.com/joseernestoRH/heimdall/backend/internal/domain/ingestcred"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/telemetry"
)

func TestTelemetryIngestBindsCredentialOwnerAndRejectsSpoof(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store)
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	rec := ports.Record{Signal: "span", ServiceName: "checkout", TraceID: "t1", SpanID: "s1", Timestamp: clk.Now(), Attributes: map[string]string{"service.name": "checkout"}}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{rec}); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetTrace(context.Background(), "owner-a", "t1", 10)
	if err != nil || len(got.Spans) != 1 || got.Spans[0].OwnerID != "owner-a" {
		t.Fatalf("stored=%#v err=%v", got, err)
	}
	spoof := rec
	spoof.TraceID = "t2"
	spoof.Attributes = map[string]string{"heimdall.owner_id": "owner-b"}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{spoof}); !errors.Is(err, telemetry.ErrDenied) {
		t.Fatalf("spoof attr err=%v", err)
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "owner-b", []ports.Record{rec}); !errors.Is(err, telemetry.ErrDenied) {
		t.Fatalf("spoof header err=%v", err)
	}
	if _, err := store.GetTrace(context.Background(), "owner-b", "t1", 10); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("owner-b saw owner-a trace: %v", err)
	}
}

func TestTelemetryIngestRejectsMissingOrRevokedCredential(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store)
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	rec := ports.Record{Signal: "span", ServiceName: "checkout", TraceID: "t1", SpanID: "s1", Timestamp: clk.Now()}
	if err := ingest.Ingest(context.Background(), "", "", []ports.Record{rec}); !errors.Is(err, ingestcred.ErrDenied) {
		t.Fatalf("missing token err=%v", err)
	}
	if err := creds.Revoke(context.Background(), "owner-a", issued.Credential.ID); err != nil {
		t.Fatal(err)
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{rec}); !errors.Is(err, ingestcred.ErrDenied) {
		t.Fatalf("revoked token err=%v", err)
	}
	if _, err := store.GetTrace(context.Background(), "owner-a", "t1", 10); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("revoked ingest stored data: %v", err)
	}
}

func TestTelemetryIngestRejectsDecodedRecordOverflow(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 2, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 3, RetryElapsed: 15 * time.Second, MaxSeries: 10_000})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	recs := []ports.Record{
		{Signal: "span", ServiceName: "checkout", TraceID: "t1", SpanID: "s1", Timestamp: clk.Now()},
		{Signal: "span", ServiceName: "checkout", TraceID: "t1", SpanID: "s2", Timestamp: clk.Now()},
		{Signal: "span", ServiceName: "checkout", TraceID: "t1", SpanID: "s3", Timestamp: clk.Now()},
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", recs); !errors.Is(err, telemetry.ErrInvalid) {
		t.Fatalf("overflow err=%v", err)
	}
	if _, err := store.GetTrace(context.Background(), "owner-a", "t1", 10); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("overflow stored data: %v", err)
	}
	if snap := ingest.Snapshot(); snap.Rejected == 0 {
		t.Fatalf("snapshot=%#v", snap)
	}
}

func TestTelemetryIngestAccountsOverloadAndRetries(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := &flakyTelemetryStore{inner: memory.NewTelemetryRepository(), fails: 1}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 1, Burst: 1, InFlight: 1, Queue: 1, Retries: 3, RetryElapsed: 15 * time.Second, MaxSeries: 10_000})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	rec := ports.Record{Signal: "span", ServiceName: "checkout", TraceID: "t1", SpanID: "s1", Timestamp: clk.Now()}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{rec}); !errors.Is(err, telemetry.ErrDenied) {
		t.Fatalf("rate err=%v", err)
	}
	snap := ingest.Snapshot()
	if snap.Accepted == 0 || snap.Rejected == 0 || snap.Retried == 0 {
		t.Fatalf("snapshot=%#v", snap)
	}
}

func TestTelemetryIngestRetriesWaitBetweenStoreAttempts(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := &flakyTelemetryStore{inner: memory.NewTelemetryRepository(), fails: 2}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 3, RetryElapsed: 2 * time.Second, MaxSeries: 10_000})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{{Signal: "span", ServiceName: "checkout", TraceID: "t-retry", SpanID: "s1", Timestamp: clk.Now()}}); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
		t.Fatalf("retries completed without waiting: %s", elapsed)
	}
	if snap := ingest.Snapshot(); snap.Retried < 2 || snap.Accepted == 0 {
		t.Fatalf("snapshot=%#v", snap)
	}
}

func TestTelemetryIngestRetriesStayInsideElapsedBudget(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := &flakyTelemetryStore{inner: memory.NewTelemetryRepository(), fails: 10}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 3, RetryElapsed: 80 * time.Millisecond, MaxSeries: 10_000})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{{Signal: "span", ServiceName: "checkout", TraceID: "t-budget", SpanID: "s1", Timestamp: clk.Now()}}); err == nil {
		t.Fatal("exhausted retries succeeded")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("retries exceeded elapsed budget: %s", elapsed)
	}
	if snap := ingest.Snapshot(); snap.Dropped == 0 {
		t.Fatalf("snapshot=%#v", snap)
	}
}

func TestTelemetryIngestOverloadIncrementsDropped(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	block := make(chan struct{})
	store := &blockingTelemetryStore{inner: memory.NewTelemetryRepository(), started: make(chan struct{}), release: block}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 1, Queue: 1, Retries: 1, RetryElapsed: time.Second, MaxSeries: 10_000})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{{Signal: "span", ServiceName: "checkout", TraceID: "t-drop", SpanID: "s1", Timestamp: clk.Now()}})
	}()
	select {
	case <-store.started:
	case <-time.After(2 * time.Second):
		t.Fatal("ingest did not start")
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{{Signal: "span", ServiceName: "checkout", TraceID: "t-drop-2", SpanID: "s2", Timestamp: clk.Now()}}); !errors.Is(err, telemetry.ErrDenied) {
		t.Fatalf("overload err=%v", err)
	}
	if snap := ingest.Snapshot(); snap.Dropped == 0 {
		t.Fatalf("dropped counter stayed zero: %#v", snap)
	}
	close(block)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestTelemetryIngestCancellationReleasesInFlight(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	block := make(chan struct{})
	store := &blockingTelemetryStore{inner: memory.NewTelemetryRepository(), started: make(chan struct{}), release: block}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 1, Queue: 1000, Retries: 1, RetryElapsed: time.Second, MaxSeries: 10_000})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- ingest.Ingest(ctx, issued.Token, "", []ports.Record{{Signal: "span", ServiceName: "checkout", TraceID: "t1", SpanID: "s1", Timestamp: clk.Now()}})
	}()
	select {
	case <-store.started:
	case <-time.After(2 * time.Second):
		t.Fatal("ingest did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled ingest succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled ingest did not return")
	}
	close(block)
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{{Signal: "span", ServiceName: "checkout", TraceID: "t2", SpanID: "s2", Timestamp: clk.Now()}}); err != nil {
		t.Fatalf("in-flight slot not released: %v", err)
	}
}

func TestTelemetryIngestFailedLaterRecordStoresNothing(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := &failAfterWriteStore{inner: memory.NewTelemetryRepository(), failAt: 1}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 1, RetryElapsed: 50 * time.Millisecond, MaxSeries: 10_000})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	recs := []ports.Record{
		{Signal: "span", ServiceName: "checkout", TraceID: "t-atomic", SpanID: "s1", Timestamp: clk.Now()},
		{Signal: "span", ServiceName: "checkout", TraceID: "t-atomic", SpanID: "s2", Timestamp: clk.Now()},
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", recs); err == nil {
		t.Fatal("later record failure succeeded")
	}
	if _, err := store.GetTrace(context.Background(), "owner-a", "t-atomic", 10); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("failed ingest stored a partial batch: %v", err)
	}
}

func TestTelemetryIngestSuccessfulRequestStoresEveryRecord(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store)
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	recs := []ports.Record{
		{Signal: "span", ServiceName: "checkout", TraceID: "t-all", SpanID: "s1", Timestamp: clk.Now()},
		{Signal: "span", ServiceName: "checkout", TraceID: "t-all", SpanID: "s2", Timestamp: clk.Now()},
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", recs); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetTrace(context.Background(), "owner-a", "t-all", 10)
	if err != nil || len(got.Spans) != 2 {
		t.Fatalf("trace=%#v err=%v", got, err)
	}
}

func TestTelemetryIngestRetryAfterFailedRequestDoesNotDuplicatePartialBatch(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := &failAfterWriteStore{inner: memory.NewTelemetryRepository(), failAt: 1}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 1, RetryElapsed: 50 * time.Millisecond, MaxSeries: 10_000})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	recs := []ports.Record{
		{Signal: "span", ServiceName: "checkout", TraceID: "t-retry-batch", SpanID: "s1", Timestamp: clk.Now()},
		{Signal: "span", ServiceName: "checkout", TraceID: "t-retry-batch", SpanID: "s2", Timestamp: clk.Now()},
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", recs); err == nil {
		t.Fatal("first ingest succeeded")
	}
	store.failAt = 0
	if err := ingest.Ingest(context.Background(), issued.Token, "", recs); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetTrace(context.Background(), "owner-a", "t-retry-batch", 10)
	if err != nil || len(got.Spans) != 2 {
		t.Fatalf("retry stored=%#v err=%v", got, err)
	}
}

func TestTelemetryIngestRedactsSensitiveAttributesBeforeStore(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store)
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	rec := ports.Record{
		Signal: "span", ServiceName: "checkout", TraceID: "t-redact", SpanID: "s1", Timestamp: clk.Now(),
		Attributes: map[string]string{
			"service.name": "checkout", "http.header.authorization": "Bearer secret-token",
			"cookie": "sid=abc", "password": "hunter2",
		},
		Body: "GET /checkout",
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{rec}); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetTrace(context.Background(), "owner-a", "t-redact", 10)
	if err != nil || len(got.Spans) != 1 {
		t.Fatalf("trace=%#v err=%v", got, err)
	}
	for _, key := range []string{"http.header.authorization", "cookie", "password"} {
		if _, ok := got.Spans[0].Attributes[key]; ok {
			t.Fatalf("sensitive key %s stored: %#v", key, got.Spans[0].Attributes)
		}
	}
	if got.Spans[0].Attributes["service.name"] != "checkout" {
		t.Fatalf("attrs=%#v", got.Spans[0].Attributes)
	}
}

type flakyTelemetryStore struct {
	inner *memory.TelemetryRepository
	fails int
}

func (s *flakyTelemetryStore) Write(ctx context.Context, rec ports.Record) error {
	return s.WriteBatch(ctx, []ports.Record{rec})
}
func (s *flakyTelemetryStore) WriteBatch(ctx context.Context, recs []ports.Record) error {
	if s.fails > 0 {
		s.fails--
		return errors.New("store unavailable")
	}
	return s.inner.WriteBatch(ctx, recs)
}
func (s *flakyTelemetryStore) GetTrace(ctx context.Context, ownerID, traceID string, spanLimit int) (ports.Trace, error) {
	return s.inner.GetTrace(ctx, ownerID, traceID, spanLimit)
}
func (s *flakyTelemetryStore) ListSignals(ctx context.Context, ownerID, traceID string, limit int) ([]ports.Record, error) {
	return s.inner.ListSignals(ctx, ownerID, traceID, limit)
}
func (s *flakyTelemetryStore) Expire(ctx context.Context, ownerID string, cutoff time.Time) (int, error) {
	return s.inner.Expire(ctx, ownerID, cutoff)
}

type blockingTelemetryStore struct {
	inner   *memory.TelemetryRepository
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *blockingTelemetryStore) Write(ctx context.Context, rec ports.Record) error {
	return s.WriteBatch(ctx, []ports.Record{rec})
}
func (s *blockingTelemetryStore) WriteBatch(ctx context.Context, recs []ports.Record) error {
	s.once.Do(func() { close(s.started) })
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.release:
		return s.inner.WriteBatch(ctx, recs)
	}
}
func (s *blockingTelemetryStore) GetTrace(ctx context.Context, ownerID, traceID string, spanLimit int) (ports.Trace, error) {
	return s.inner.GetTrace(ctx, ownerID, traceID, spanLimit)
}
func (s *blockingTelemetryStore) ListSignals(ctx context.Context, ownerID, traceID string, limit int) ([]ports.Record, error) {
	return s.inner.ListSignals(ctx, ownerID, traceID, limit)
}
func (s *blockingTelemetryStore) Expire(ctx context.Context, ownerID string, cutoff time.Time) (int, error) {
	return s.inner.Expire(ctx, ownerID, cutoff)
}

type failAfterWriteStore struct {
	inner  *memory.TelemetryRepository
	failAt int
}

func (s *failAfterWriteStore) Write(ctx context.Context, rec ports.Record) error {
	return s.WriteBatch(ctx, []ports.Record{rec})
}
func (s *failAfterWriteStore) WriteBatch(ctx context.Context, recs []ports.Record) error {
	if s.failAt > 0 {
		return errors.New("store unavailable")
	}
	return s.inner.WriteBatch(ctx, recs)
}
func (s *failAfterWriteStore) GetTrace(ctx context.Context, ownerID, traceID string, spanLimit int) (ports.Trace, error) {
	return s.inner.GetTrace(ctx, ownerID, traceID, spanLimit)
}
func (s *failAfterWriteStore) ListSignals(ctx context.Context, ownerID, traceID string, limit int) ([]ports.Record, error) {
	return s.inner.ListSignals(ctx, ownerID, traceID, limit)
}
func (s *failAfterWriteStore) Expire(ctx context.Context, ownerID string, cutoff time.Time) (int, error) {
	return s.inner.Expire(ctx, ownerID, cutoff)
}
