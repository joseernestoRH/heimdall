package usecases

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/ingestcred"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/telemetry"
)

// IngestLimits are the proposed local ingest budgets.
type IngestLimits struct {
	MaxPayloadBytes         int
	MaxRecords              int
	MaxNormalizedBatchBytes int
	RateRPS                 float64
	Burst                   int
	InFlight                int
	Queue                   int
	Retries                 int
	RetryElapsed            time.Duration
	MaxSeries               int
}

func defaultIngestLimits() IngestLimits {
	return IngestLimits{
		MaxPayloadBytes: 4 << 20, MaxRecords: 10_000, MaxNormalizedBatchBytes: 4 << 20, RateRPS: 50, Burst: 100, InFlight: 32,
		Queue: 1000, Retries: 3, RetryElapsed: 15 * time.Second, MaxSeries: 10_000,
	}
}

// TelemetryIngest authenticates ingest credentials and binds ownerId on the server.
type TelemetryIngest struct {
	creds  *IngestCredentialService
	store  ports.TelemetryStore
	limits IngestLimits
	series *telemetry.SeriesBudget
	infra  *infra.Budget

	mu       sync.Mutex
	buckets  map[string]*ingestBucket
	inflight map[string]int
	queued   int
	accepted uint64
	rejected uint64
	retried  uint64
	dropped  uint64
}

type ingestBucket struct {
	tokens float64
	last   time.Time
}

// NewTelemetryIngest constructs the ingest use case.
func NewTelemetryIngest(creds *IngestCredentialService, store ports.TelemetryStore) *TelemetryIngest {
	limits := defaultIngestLimits()
	return &TelemetryIngest{
		creds: creds, store: store, limits: limits, series: telemetry.NewSeriesBudget(limits.MaxSeries),
		infra:   infra.NewBudget(limits.MaxSeries),
		buckets: map[string]*ingestBucket{}, inflight: map[string]int{},
	}
}

// WithLimits replaces ingest budgets.
func (uc *TelemetryIngest) WithLimits(limits IngestLimits) *TelemetryIngest {
	if limits.MaxPayloadBytes <= 0 {
		limits.MaxPayloadBytes = 4 << 20
	}
	if limits.MaxRecords <= 0 {
		limits.MaxRecords = 10_000
	}
	if limits.MaxNormalizedBatchBytes <= 0 {
		limits.MaxNormalizedBatchBytes = 4 << 20
	}
	if limits.RateRPS <= 0 {
		limits.RateRPS = 50
	}
	if limits.Burst <= 0 {
		limits.Burst = 100
	}
	if limits.InFlight <= 0 {
		limits.InFlight = 32
	}
	if limits.Queue <= 0 {
		limits.Queue = 1000
	}
	if limits.Retries <= 0 {
		limits.Retries = 3
	}
	if limits.RetryElapsed <= 0 {
		limits.RetryElapsed = 15 * time.Second
	}
	if limits.MaxSeries <= 0 {
		limits.MaxSeries = 10_000
	}
	uc.limits = limits
	uc.series = telemetry.NewSeriesBudget(limits.MaxSeries)
	uc.infra = infra.NewBudget(limits.MaxSeries)
	return uc
}

// Limits returns the active ingest budgets.
func (uc *TelemetryIngest) Limits() IngestLimits {
	if uc == nil {
		return defaultIngestLimits()
	}
	return uc.limits
}

// Authenticate checks the ingest credential before the adapter decodes a payload.
func (uc *TelemetryIngest) Authenticate(ctx context.Context, token string) error {
	if uc == nil || uc.creds == nil {
		return ingestcred.ErrDenied
	}
	if _, err := uc.creds.Authenticate(ctx, token); err != nil {
		uc.addRejected()
		return ingestcred.ErrDenied
	}
	return nil
}

// Snapshot returns accepted, rejected, retried and dropped counts.
func (uc *TelemetryIngest) Snapshot() ports.OverloadSnapshot {
	uc.mu.Lock()
	defer uc.mu.Unlock()
	return ports.OverloadSnapshot{Accepted: uc.accepted, Rejected: uc.rejected, Retried: uc.retried, Dropped: uc.dropped}
}

// Reject records an adapter-level rejection such as an oversized payload.
func (uc *TelemetryIngest) Reject() {
	if uc == nil {
		return
	}
	uc.mu.Lock()
	uc.rejected++
	uc.mu.Unlock()
}

// ReserveAdmission authenticates the credential and reserves rate and in-flight capacity
// before expensive decode or record expansion.
func (uc *TelemetryIngest) ReserveAdmission(ctx context.Context, token, headerOwner string) (string, error) {
	if uc == nil || uc.creds == nil {
		return "", ingestcred.ErrDenied
	}
	cred, err := uc.creds.Authenticate(ctx, token)
	if err != nil {
		uc.addRejected()
		return "", ingestcred.ErrDenied
	}
	if claimed := strings.TrimSpace(headerOwner); claimed != "" && claimed != cred.OwnerID {
		uc.addRejected()
		return "", telemetry.ErrDenied
	}
	if err := ctx.Err(); err != nil {
		uc.addDropped()
		return "", err
	}
	if !uc.allowRate(cred.OwnerID) {
		uc.addRejected()
		return "", telemetry.ErrDenied
	}
	if !uc.acquire(cred.OwnerID) {
		uc.addDropped()
		return "", telemetry.ErrDenied
	}
	return cred.OwnerID, nil
}

// ReleaseAdmission frees an admission reservation.
func (uc *TelemetryIngest) ReleaseAdmission(ownerID string) {
	if uc == nil {
		return
	}
	uc.release(ownerID)
}

// Ingest authenticates the token, reserves admission and stores records.
func (uc *TelemetryIngest) Ingest(ctx context.Context, token, headerOwner string, records []ports.Record) error {
	ownerID, err := uc.ReserveAdmission(ctx, token, headerOwner)
	if err != nil {
		return err
	}
	defer uc.ReleaseAdmission(ownerID)
	return uc.IngestAdmitted(ctx, token, headerOwner, records)
}

// IngestAdmitted stores records after the caller reserved admission.
func (uc *TelemetryIngest) IngestAdmitted(ctx context.Context, token, headerOwner string, records []ports.Record) error {
	if uc == nil || uc.creds == nil || uc.store == nil {
		return ingestcred.ErrDenied
	}
	cred, err := uc.creds.Authenticate(ctx, token)
	if err != nil {
		uc.addRejected()
		return ingestcred.ErrDenied
	}
	if claimed := strings.TrimSpace(headerOwner); claimed != "" && claimed != cred.OwnerID {
		uc.addRejected()
		return telemetry.ErrDenied
	}
	if len(records) > uc.limits.MaxRecords {
		uc.addRejected()
		return telemetry.ErrInvalid
	}
	if normalizedBatchBytes(records) > uc.limits.MaxNormalizedBatchBytes {
		uc.addRejected()
		return telemetry.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		uc.addDropped()
		return err
	}

	bound := make([]ports.Record, 0, len(records))
	seriesIDs := make([]string, 0)
	var claims []infra.Claim
	for _, rec := range records {
		owner, err := telemetry.BindOwner(cred.OwnerID, rec.Attributes)
		if err != nil {
			uc.addRejected()
			return err
		}
		rec.OwnerID = owner
		rec.Attributes = telemetry.DropProcessCommand(telemetry.Redact(rec.Attributes))
		rec.Attributes, rec.Body = telemetry.SanitizeDatabase(rec.Attributes, rec.Signal == "span", rec.Body)
		if rec.Signal == "log" {
			rec.SeverityText, rec.SeverityNumber = telemetry.NormalizeSeverity(rec.SeverityText, rec.SeverityNumber)
			rec.Body, rec.Attributes, rec.BodyTruncated = telemetry.PrepareLog(rec.Body, rec.Attributes)
		}
		rec.Sanitized = true
		if rec.Span != nil && len(rec.Span.Exceptions) > 0 {
			span := *rec.Span
			span.Exceptions = sanitizeExceptions(span.Exceptions)
			rec.Span = &span
		}
		if rec.Signal != "metric" {
			rec.Infra = nil
		}
		if rec.Signal == "metric" {
			for key := range rec.Attributes {
				if telemetry.ForbiddenMetricLabel(key) {
					uc.addRejected()
					return telemetry.ErrDenied
				}
			}
			seriesIDs = append(seriesIDs, budgetSeriesID(rec))
			if rec.Infra != nil {
				class := rec.Infra.Bind(owner)
				rec.Infra = &class
				claims = append(claims, infra.Claim{Series: budgetSeriesID(rec), Metric: rec.Body, Class: class})
			}
		}
		bound = append(bound, rec)
	}
	fitExceptions(bound, uc.limits.MaxNormalizedBatchBytes-normalizedBatchBytes(records))
	infraClaim, err := uc.infra.Reserve(cred.OwnerID, claims)
	if err != nil {
		uc.addRejected()
		return telemetry.ErrDenied
	}
	defer infraClaim.Rollback()
	reservation, err := uc.series.Reserve(cred.OwnerID, seriesIDs)
	if err != nil {
		uc.addRejected()
		return telemetry.ErrDenied
	}
	committed := false
	defer func() {
		if !committed {
			_ = uc.series.Rollback(reservation)
		}
	}()
	if err := ctx.Err(); err != nil {
		uc.addDropped()
		return err
	}
	batchID, err := newBatchID()
	if err != nil {
		uc.addDropped()
		return err
	}
	for i := range bound {
		bound[i].BatchID = batchID
	}
	if err := uc.writeBatchWithRetry(ctx, bound); err != nil {
		return err
	}
	if err := uc.series.Commit(reservation); err != nil {
		uc.addDropped()
		return err
	}
	committed = true
	infraClaim.Commit()
	uc.mu.Lock()
	uc.accepted += uint64(len(bound))
	uc.mu.Unlock()
	return nil
}

func sanitizeExceptions(list []apm.Exception) []apm.Exception {
	list = list[:min(len(list), telemetry.MaxExceptionsPerSpan)]
	out := make([]apm.Exception, len(list))
	for i, e := range list {
		out[i] = apm.Exception{
			Type:    telemetry.SanitizeExceptionType(e.Type),
			Message: telemetry.SanitizeExceptionMessage(e.Message),
			Stack:   telemetry.SanitizeStackTrace(e.Stack),
		}
	}
	return out
}

// fitExceptions charges exception data to what is left of the batch budget and
// drops it where it does not fit, so it never rejects an accepted batch.
func fitExceptions(records []ports.Record, left int) {
	for i := range records {
		span := records[i].Span
		if span == nil || len(span.Exceptions) == 0 {
			continue
		}
		size := 0
		for _, e := range span.Exceptions {
			size += len(e.Type) + len(e.Message) + len(e.Stack)
		}
		if size > left {
			span.Exceptions = nil // span is this function's copy
			continue
		}
		left -= size
	}
}

func budgetSeriesID(rec ports.Record) string {
	if rec.Metric != nil && rec.Metric.SeriesID != "" {
		return rec.Metric.SeriesID
	}
	return telemetry.SeriesIdentity(rec.ServiceName, rec.Body, rec.Attributes)
}

func normalizedBatchBytes(records []ports.Record) int {
	n := 0
	for _, rec := range records {
		n += len(rec.OwnerID) + len(rec.Signal) + len(rec.ServiceName) + len(rec.TraceID) + len(rec.SpanID) + len(rec.Body)
		if rec.HasMetricValue {
			n += 8
		}
		for key, value := range rec.Attributes {
			n += len(key) + len(value)
		}
		n += rec.Metric.Size()
	}
	return n
}

func newBatchID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate ingest batch id: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func (uc *TelemetryIngest) writeBatchWithRetry(ctx context.Context, recs []ports.Record) error {
	writeCtx, cancel := context.WithTimeout(ctx, uc.limits.RetryElapsed)
	defer cancel()
	deadline, _ := writeCtx.Deadline()
	var last error
	ownerID, batchID := "", ""
	if len(recs) > 0 {
		ownerID, batchID = recs[0].OwnerID, recs[0].BatchID
	}
	for attempt := 1; attempt <= uc.limits.Retries; attempt++ {
		if err := writeCtx.Err(); err != nil {
			uc.addDropped()
			return err
		}
		if time.Now().After(deadline) {
			break
		}
		last = uc.store.WriteBatch(writeCtx, recs)
		if last == nil {
			return nil
		}
		stored, reconErr := uc.reconcileBatch(writeCtx, ownerID, batchID)
		if reconErr != nil {
			uc.addDropped()
			return reconErr
		}
		if stored {
			return nil
		}
		if attempt < uc.limits.Retries {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				break
			}
			wait := retryBackoff(attempt)
			if wait > remaining {
				wait = remaining
			}
			uc.mu.Lock()
			uc.retried++
			uc.mu.Unlock()
			timer := time.NewTimer(wait)
			select {
			case <-writeCtx.Done():
				timer.Stop()
				uc.addDropped()
				return writeCtx.Err()
			case <-timer.C:
			}
			continue
		}
		break
	}
	uc.addDropped()
	if last == nil {
		last = context.DeadlineExceeded
	}
	return last
}

func (uc *TelemetryIngest) reconcileBatch(ctx context.Context, ownerID, batchID string) (bool, error) {
	if ownerID == "" || batchID == "" {
		return false, nil
	}
	lookup, ok := uc.store.(ports.BatchLookup)
	if !ok {
		return false, nil
	}
	stored, err := lookup.HasBatch(ctx, ownerID, batchID)
	if err != nil {
		return false, err
	}
	return stored, nil
}

func retryBackoff(attempt int) time.Duration {
	wait := 50 * time.Millisecond
	for i := 1; i < attempt; i++ {
		wait *= 2
		if wait >= time.Second {
			return time.Second
		}
	}
	return wait
}

func (uc *TelemetryIngest) allowRate(owner string) bool {
	now := time.Now()
	uc.mu.Lock()
	defer uc.mu.Unlock()
	b := uc.buckets[owner]
	if b == nil {
		b = &ingestBucket{tokens: float64(uc.limits.Burst), last: now}
		uc.buckets[owner] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	b.tokens += elapsed * uc.limits.RateRPS
	if b.tokens > float64(uc.limits.Burst) {
		b.tokens = float64(uc.limits.Burst)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (uc *TelemetryIngest) acquire(owner string) bool {
	uc.mu.Lock()
	defer uc.mu.Unlock()
	if uc.queued >= uc.limits.Queue || uc.inflight[owner] >= uc.limits.InFlight {
		return false
	}
	uc.inflight[owner]++
	uc.queued++
	return true
}

func (uc *TelemetryIngest) release(owner string) {
	uc.mu.Lock()
	defer uc.mu.Unlock()
	if uc.inflight[owner] > 0 {
		uc.inflight[owner]--
	}
	if uc.queued > 0 {
		uc.queued--
	}
}

func (uc *TelemetryIngest) addRejected() {
	uc.mu.Lock()
	uc.rejected++
	uc.mu.Unlock()
}

func (uc *TelemetryIngest) addDropped() {
	uc.mu.Lock()
	uc.dropped++
	uc.mu.Unlock()
}
