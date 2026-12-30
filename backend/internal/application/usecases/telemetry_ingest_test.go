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
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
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

func TestTelemetryIngestKeepsMetricDatapointsAndRejectsLabelCardinality(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 3, RetryElapsed: 15 * time.Second, MaxSeries: 1})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	first := ports.Record{
		Signal: "metric", ServiceName: "checkout", TraceID: "t-metric", SpanID: "s1", Timestamp: clk.Now(),
		Body: "http.server.duration", MetricValue: 1.5, HasMetricValue: true,
		Attributes: map[string]string{"http.route": "/checkout"},
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{first}); err != nil {
		t.Fatal(err)
	}
	got, err := store.ListSignals(context.Background(), "owner-a", "t-metric", 10)
	if err != nil || len(got) != 1 || !got[0].HasMetricValue || got[0].MetricValue != 1.5 || got[0].Attributes["http.route"] != "/checkout" {
		t.Fatalf("stored metric=%#v err=%v", got, err)
	}
	second := first
	second.TraceID = "t-metric-2"
	second.Attributes = map[string]string{"http.route": "/health"}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{second}); !errors.Is(err, telemetry.ErrDenied) {
		t.Fatalf("cardinality err=%v", err)
	}
	forbidden := first
	forbidden.TraceID = "t-metric-3"
	forbidden.Attributes = map[string]string{"user.id": "u1"}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{forbidden}); !errors.Is(err, telemetry.ErrDenied) {
		t.Fatalf("forbidden label err=%v", err)
	}
}

func TestTelemetryIngestRejectsNormalizedBatchOverflowAndReleasesAdmission(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{
		MaxPayloadBytes: 4 << 20, MaxRecords: 10, MaxNormalizedBatchBytes: 32, RateRPS: 50, Burst: 100, InFlight: 1, Queue: 1, Retries: 1, RetryElapsed: time.Second, MaxSeries: 10_000,
	})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	large := ports.Record{Signal: "span", ServiceName: "checkout", TraceID: "t-norm", SpanID: "s1", Timestamp: clk.Now(), Body: strings.Repeat("n", 64)}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{large}); !errors.Is(err, telemetry.ErrInvalid) {
		t.Fatalf("normalized overflow err=%v", err)
	}
	if _, err := store.GetTrace(context.Background(), "owner-a", "t-norm", 10); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("normalized overflow stored data: %v", err)
	}
	small := ports.Record{Signal: "span", ServiceName: "checkout", TraceID: "t-norm-ok", SpanID: "s1", Timestamp: clk.Now(), Body: "ok"}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{small}); err != nil {
		t.Fatalf("admission not released after overflow: %v", err)
	}
}

func TestTelemetryIngestSlowStoreStopsAtRetryDeadlineAndReleasesSlot(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := &deadlineTelemetryStore{inner: memory.NewTelemetryRepository()}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{
		MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 1, Queue: 1, Retries: 3, RetryElapsed: 80 * time.Millisecond, MaxSeries: 10_000,
	})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{{Signal: "span", ServiceName: "checkout", TraceID: "t-slow", SpanID: "s1", Timestamp: clk.Now()}}); err == nil {
		t.Fatal("slow store ingest succeeded")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("slow store exceeded retry deadline: %s", elapsed)
	}
	if store.attemptsAfterDeadline > 0 {
		t.Fatalf("store attempt started after deadline: %d", store.attemptsAfterDeadline)
	}
	if snap := ingest.Snapshot(); snap.Dropped == 0 {
		t.Fatalf("snapshot=%#v", snap)
	}
	store.allowWrite = true
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{{Signal: "span", ServiceName: "checkout", TraceID: "t-slow-ok", SpanID: "s1", Timestamp: clk.Now()}}); err != nil {
		t.Fatalf("in-flight slot not released: %v", err)
	}
}

func TestTelemetryIngestLostAckDoesNotDuplicateAndReconcileSucceeds(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := &commitThenLoseAckStore{inner: memory.NewTelemetryRepository()}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{
		MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 3, RetryElapsed: 15 * time.Second, MaxSeries: 10_000,
	})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	recs := []ports.Record{
		{Signal: "span", ServiceName: "checkout", TraceID: "t-ack", SpanID: "s1", Timestamp: clk.Now()},
		{Signal: "span", ServiceName: "checkout", TraceID: "t-ack", SpanID: "s2", Timestamp: clk.Now()},
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", recs); err != nil {
		t.Fatalf("reconciled ingest err=%v", err)
	}
	got, err := store.GetTrace(context.Background(), "owner-a", "t-ack", 10)
	if err != nil || len(got.Spans) != 2 {
		t.Fatalf("lost ack duplicated rows: %#v err=%v", got, err)
	}
}

func TestTelemetryIngestUnreachableReconcileFailsClosed(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := &commitThenLoseAckStore{inner: memory.NewTelemetryRepository(), unreachableAfterCommit: true}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{
		MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 3, RetryElapsed: 200 * time.Millisecond, MaxSeries: 10_000,
	})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{{Signal: "span", ServiceName: "checkout", TraceID: "t-partition", SpanID: "s1", Timestamp: clk.Now()}}); err == nil {
		t.Fatal("unreachable reconcile succeeded")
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

func TestTelemetryIngestRedactsLogBodiesBeforeStore(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store)
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	rec := ports.Record{
		Signal: "log", ServiceName: "checkout", TraceID: "t-log-redact", SpanID: "s1", Timestamp: clk.Now(),
		SeverityText: "ERROR", SeverityNumber: 17, Body: "password=hunter2",
		Attributes: map[string]string{"service.name": "checkout", "password": "hunter2", "note": "token=abc123"},
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{rec}); err != nil {
		t.Fatal(err)
	}
	got, err := store.ListSignals(context.Background(), "owner-a", "t-log-redact", 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("signals=%#v err=%v", got, err)
	}
	if strings.Contains(got[0].Body, "hunter2") || strings.Contains(got[0].Attributes["note"], "abc123") {
		t.Fatalf("secret stored: %#v", got[0])
	}
	if got[0].SeverityText != "ERROR" || got[0].SeverityNumber != 17 {
		t.Fatalf("severity=%q/%d", got[0].SeverityText, got[0].SeverityNumber)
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
func (s *failAfterWriteStore) HasBatch(ctx context.Context, ownerID, batchID string) (bool, error) {
	return s.inner.HasBatch(ctx, ownerID, batchID)
}

func (s *flakyTelemetryStore) HasBatch(ctx context.Context, ownerID, batchID string) (bool, error) {
	return s.inner.HasBatch(ctx, ownerID, batchID)
}

func (s *blockingTelemetryStore) HasBatch(ctx context.Context, ownerID, batchID string) (bool, error) {
	return s.inner.HasBatch(ctx, ownerID, batchID)
}

type deadlineTelemetryStore struct {
	inner                 *memory.TelemetryRepository
	attemptsAfterDeadline int
	allowWrite            bool
}

func (s *deadlineTelemetryStore) Write(ctx context.Context, rec ports.Record) error {
	return s.WriteBatch(ctx, []ports.Record{rec})
}
func (s *deadlineTelemetryStore) WriteBatch(ctx context.Context, recs []ports.Record) error {
	if s.allowWrite {
		return s.inner.WriteBatch(ctx, recs)
	}
	deadline, ok := ctx.Deadline()
	if ok && time.Now().After(deadline) {
		s.attemptsAfterDeadline++
	}
	<-ctx.Done()
	return ctx.Err()
}
func (s *deadlineTelemetryStore) HasBatch(ctx context.Context, ownerID, batchID string) (bool, error) {
	return s.inner.HasBatch(ctx, ownerID, batchID)
}
func (s *deadlineTelemetryStore) GetTrace(ctx context.Context, ownerID, traceID string, spanLimit int) (ports.Trace, error) {
	return s.inner.GetTrace(ctx, ownerID, traceID, spanLimit)
}
func (s *deadlineTelemetryStore) ListSignals(ctx context.Context, ownerID, traceID string, limit int) ([]ports.Record, error) {
	return s.inner.ListSignals(ctx, ownerID, traceID, limit)
}
func (s *deadlineTelemetryStore) Expire(ctx context.Context, ownerID string, cutoff time.Time) (int, error) {
	return s.inner.Expire(ctx, ownerID, cutoff)
}

type commitThenLoseAckStore struct {
	inner                  *memory.TelemetryRepository
	lost                   bool
	unreachableAfterCommit bool
}

func (s *commitThenLoseAckStore) Write(ctx context.Context, rec ports.Record) error {
	return s.WriteBatch(ctx, []ports.Record{rec})
}
func (s *commitThenLoseAckStore) WriteBatch(ctx context.Context, recs []ports.Record) error {
	if s.unreachableAfterCommit && s.lost {
		return errors.New("store unavailable")
	}
	if err := s.inner.WriteBatch(ctx, recs); err != nil {
		return err
	}
	if !s.lost {
		s.lost = true
		return errors.New("acknowledgement lost")
	}
	return nil
}
func (s *commitThenLoseAckStore) HasBatch(ctx context.Context, ownerID, batchID string) (bool, error) {
	if s.unreachableAfterCommit && s.lost {
		return false, errors.New("store unavailable")
	}
	return s.inner.HasBatch(ctx, ownerID, batchID)
}
func (s *commitThenLoseAckStore) GetTrace(ctx context.Context, ownerID, traceID string, spanLimit int) (ports.Trace, error) {
	return s.inner.GetTrace(ctx, ownerID, traceID, spanLimit)
}
func (s *commitThenLoseAckStore) ListSignals(ctx context.Context, ownerID, traceID string, limit int) ([]ports.Record, error) {
	return s.inner.ListSignals(ctx, ownerID, traceID, limit)
}
func (s *commitThenLoseAckStore) Expire(ctx context.Context, ownerID string, cutoff time.Time) (int, error) {
	return s.inner.Expire(ctx, ownerID, cutoff)
}

func metricIngestRecord(ts time.Time, traceID, route string) ports.Record {
	return ports.Record{
		Signal: "metric", ServiceName: "checkout", TraceID: traceID, SpanID: "s1", Timestamp: ts,
		Body: "http.server.duration", MetricValue: 1.5, HasMetricValue: true,
		Attributes: map[string]string{"http.route": route},
	}
}

// The policy applies to records from any adapter, not only the OTLP decoder.
func TestTelemetryIngestSanitizesBeforeStorage(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store)
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	err = ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{{
		Signal: "span", ServiceName: "checkout", TraceID: "t1", SpanID: "s1", Timestamp: clk.Now(), Body: "SELECT 'hunter2'",
		Attributes: map[string]string{"db.system": "mysql", "db.statement": "SELECT 'hunter2'", "process.command_line": "x --token=hunter2"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.GetTrace(context.Background(), "owner-a", "t1", 10)
	if err != nil || len(got.Spans) != 1 {
		t.Fatalf("trace=%#v err=%v", got, err)
	}
	span := got.Spans[0]
	if !span.Sanitized || span.Body != "mysql" || span.Attributes["db.statement"] != "SELECT ?" || len(span.Attributes) != 2 {
		t.Fatalf("span=%#v", span)
	}
}

func TestTelemetryIngestBudgetUsesSeriesIdentityAndTypedSize(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	ingest := usecases.NewTelemetryIngest(creds, memory.NewTelemetryRepository()).WithLimits(usecases.IngestLimits{MaxSeries: 1, MaxNormalizedBatchBytes: 1024})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	record := func(series string, bounds int) ports.Record {
		rec := metricIngestRecord(clk.Now(), "t", "/a")
		rec.Metric = &ports.MetricData{SeriesID: series, Bounds: make([]float64, bounds)}
		return rec
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{record("one", 1)}); err != nil {
		t.Fatal(err)
	}
	// Same merged attributes, different resource: a different series.
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{record("two", 1)}); !errors.Is(err, telemetry.ErrDenied) {
		t.Fatalf("second series err=%v", err)
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{record("one", 160)}); !errors.Is(err, telemetry.ErrInvalid) {
		t.Fatalf("oversized typed batch err=%v", err)
	}
}

func TestTelemetryIngestRejectedMixedBatchDoesNotConsumeSeriesBudget(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 1, RetryElapsed: time.Second, MaxSeries: 1})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	valid := metricIngestRecord(clk.Now(), "t-mixed", "/checkout")
	forbidden := valid
	forbidden.Attributes = map[string]string{"user.id": "u1"}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{valid, forbidden}); !errors.Is(err, telemetry.ErrDenied) {
		t.Fatalf("mixed batch err=%v", err)
	}
	if got, err := store.ListSignals(context.Background(), "owner-a", "t-mixed", 10); err != nil || len(got) != 0 {
		t.Fatalf("rejected mixed batch stored %#v err=%v", got, err)
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{metricIngestRecord(clk.Now(), "t-after-reject", "/health")}); err != nil {
		t.Fatalf("valid request after rejected batch err=%v", err)
	}
	got, err := store.ListSignals(context.Background(), "owner-a", "t-after-reject", 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("valid series after reject stored %#v err=%v", got, err)
	}
}

func TestTelemetryIngestFailedPersistenceReleasesReservedSeries(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := &failAfterWriteStore{inner: memory.NewTelemetryRepository(), failAt: 1}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 1, RetryElapsed: 50 * time.Millisecond, MaxSeries: 1})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{metricIngestRecord(clk.Now(), "t-fail", "/checkout")}); err == nil {
		t.Fatal("failed persistence succeeded")
	}
	if got, err := store.ListSignals(context.Background(), "owner-a", "t-fail", 10); err != nil || len(got) != 0 {
		t.Fatalf("failed persist stored %#v err=%v", got, err)
	}
	store.failAt = 0
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{metricIngestRecord(clk.Now(), "t-after-fail", "/health")}); err != nil {
		t.Fatalf("series leaked after failed persistence: %v", err)
	}
}

func TestTelemetryIngestConcurrentRequestsCannotExceedMaxSeries(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 1, RetryElapsed: time.Second, MaxSeries: 1})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, rec := range []ports.Record{
		metricIngestRecord(clk.Now(), "t-conc-a", "/checkout"),
		metricIngestRecord(clk.Now(), "t-conc-b", "/health"),
	} {
		wg.Add(1)
		go func(rec ports.Record) {
			defer wg.Done()
			<-start
			results <- ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{rec})
		}(rec)
	}
	close(start)
	wg.Wait()
	close(results)
	var succeeded int
	for err := range results {
		if err == nil {
			succeeded++
		}
	}
	if succeeded != 1 {
		t.Fatalf("concurrent ingest succeeded=%d want 1", succeeded)
	}
	stored := 0
	for _, traceID := range []string{"t-conc-a", "t-conc-b"} {
		got, err := store.ListSignals(context.Background(), "owner-a", traceID, 10)
		if err != nil {
			t.Fatal(err)
		}
		stored += len(got)
	}
	if stored != 1 {
		t.Fatalf("stored series=%d", stored)
	}
}

func TestTelemetryIngestSuccessfulPersistenceCommitsSeriesReservation(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 1, RetryElapsed: time.Second, MaxSeries: 1})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{metricIngestRecord(clk.Now(), "t-commit", "/checkout")}); err != nil {
		t.Fatal(err)
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{metricIngestRecord(clk.Now(), "t-commit-2", "/health")}); !errors.Is(err, telemetry.ErrDenied) {
		t.Fatalf("committed series did not consume capacity: %v", err)
	}
}

func TestTelemetryIngestRejectsDistinctSeriesWithCollidingLabelDelimiters(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 1, RetryElapsed: time.Second, MaxSeries: 1})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	first := ports.Record{
		Signal: "metric", ServiceName: "checkout", TraceID: "t-collide-a", SpanID: "s1", Timestamp: clk.Now(),
		Body: "requests", MetricValue: 1, HasMetricValue: true, Attributes: map[string]string{"a": "b|c=d"},
	}
	second := ports.Record{
		Signal: "metric", ServiceName: "checkout", TraceID: "t-collide-b", SpanID: "s1", Timestamp: clk.Now(),
		Body: "requests", MetricValue: 2, HasMetricValue: true, Attributes: map[string]string{"a": "b", "c": "d"},
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{first}); err != nil {
		t.Fatal(err)
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{second}); !errors.Is(err, telemetry.ErrDenied) {
		t.Fatalf("colliding distinct series err=%v", err)
	}
	if got, err := store.ListSignals(context.Background(), "owner-a", "t-collide-b", 10); err != nil || len(got) != 0 {
		t.Fatalf("second distinct series stored %#v err=%v", got, err)
	}
	repeat := first
	repeat.TraceID = "t-collide-repeat"
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{repeat}); err != nil {
		t.Fatalf("repeat of the committed series failed: %v", err)
	}
}

func TestTelemetryIngestRepeatedExistingSeriesDoNotConsumeCapacity(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 1, RetryElapsed: time.Second, MaxSeries: 1})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{metricIngestRecord(clk.Now(), "t-repeat", "/checkout")}); err != nil {
		t.Fatal(err)
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{metricIngestRecord(clk.Now(), "t-repeat-2", "/checkout")}); err != nil {
		t.Fatalf("repeat of existing series failed: %v", err)
	}
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{metricIngestRecord(clk.Now(), "t-repeat-3", "/health")}); !errors.Is(err, telemetry.ErrDenied) {
		t.Fatalf("new series succeeded after capacity was full: %v", err)
	}
}

func TestTelemetryIngestCancellationReleasesReservedSeries(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	block := make(chan struct{})
	store := &blockingTelemetryStore{inner: memory.NewTelemetryRepository(), started: make(chan struct{}), release: block}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxRecords: 10, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 1, RetryElapsed: time.Second, MaxSeries: 1})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- ingest.Ingest(ctx, issued.Token, "", []ports.Record{metricIngestRecord(clk.Now(), "t-cancel", "/checkout")})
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
	if err := ingest.Ingest(context.Background(), issued.Token, "", []ports.Record{metricIngestRecord(clk.Now(), "t-after-cancel", "/health")}); err != nil {
		t.Fatalf("series leaked after cancellation: %v", err)
	}
}

// Exception data is sanitized before storage and never rejects a batch.
func TestTelemetryIngestSanitizesExceptionsAndDropsThemOverBudget(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	store := memory.NewTelemetryRepository()
	limits := usecases.IngestLimits{
		MaxPayloadBytes: 4 << 20, MaxRecords: 10, MaxNormalizedBatchBytes: 200, RateRPS: 50, Burst: 100, InFlight: 1, Queue: 1, Retries: 1, RetryElapsed: time.Second, MaxSeries: 10_000,
	}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(limits)
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	span := func(id, message string) ports.Record {
		return ports.Record{Signal: "span", ServiceName: "checkout", TraceID: "t-exc", SpanID: id, Timestamp: clk.Now(), Body: "a",
			Span: &ports.SpanData{Exceptions: []apm.Exception{{Type: "E", Message: message, Stack: "panic: hunter2"}}}}
	}
	input := []ports.Record{span("small", "order 42 failed"), span("large", strings.Repeat("failed ", 100))}
	if err := ingest.Ingest(context.Background(), issued.Token, "", input); err != nil {
		t.Fatal(err)
	}
	if input[0].Span.Exceptions[0].Message != "order 42 failed" {
		t.Fatalf("caller data changed: %#v", input[0].Span)
	}
	got, err := store.GetTrace(context.Background(), "owner-a", "t-exc", 10)
	if err != nil || len(got.Spans) != 2 {
		t.Fatalf("trace=%#v err=%v", got, err)
	}
	stored := map[string][]apm.Exception{}
	for _, rec := range got.Spans {
		stored[rec.SpanID] = rec.Span.Exceptions
	}
	if len(stored["large"]) != 0 || len(stored["small"]) != 1 ||
		stored["small"][0] != (apm.Exception{Type: "E", Message: "order ? failed"}) {
		t.Fatalf("stored=%#v", stored)
	}
}
