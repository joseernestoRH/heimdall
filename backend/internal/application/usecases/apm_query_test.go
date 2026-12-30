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

var apmNow = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

func apmRange() APMRange { return APMRange{From: apmNow.Add(-time.Minute), To: apmNow} }

func seedDuration(t *testing.T, store *memory.TelemetryRepository, owner, service, route, series string, at time.Time, count uint64) {
	t.Helper()
	err := store.Write(context.Background(), ports.Record{
		OwnerID: owner, Signal: "metric", ServiceName: service, Timestamp: at, Body: "http.server.request.duration",
		Attributes: map[string]string{"http.request.method": "GET", "http.route": route, "http.response.status_code": "200"},
		Metric: &ports.MetricData{SeriesID: series, SourceID: series, Type: apm.TypeHistogram, Temporality: apm.Delta, Unit: "s",
			StartTime: at.Add(-10 * time.Second), Count: count, Bounds: []float64{1}, Counts: []uint64{count, 0}, State: apm.PointOK},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAPMQueryValidatesInput(t *testing.T) {
	uc := NewAPMQuery(memory.NewTelemetryRepository())
	ctx := context.Background()
	long := strings.Repeat("a", 256)
	cases := map[string]APMServiceRequest{
		"window too short": {Range: APMRange{From: apmNow.Add(-30 * time.Second), To: apmNow}, Service: apm.Service{Name: "a"}},
		"window too long":  {Range: APMRange{From: apmNow.Add(-25 * time.Hour), To: apmNow}, Service: apm.Service{Name: "a"}},
		"inverted":         {Range: APMRange{From: apmNow, To: apmNow.Add(-time.Hour)}, Service: apm.Service{Name: "a"}},
		"no service":       {Range: apmRange()},
		"long namespace":   {Range: apmRange(), Service: apm.Service{Name: "a", Namespace: long}},
		"control char":     {Range: apmRange(), Service: apm.Service{Name: "a\nb"}},
		"small step":       {Range: apmRange(), Service: apm.Service{Name: "a"}, Step: time.Second},
		"too many steps":   {Range: APMRange{From: apmNow.Add(-24 * time.Hour), To: apmNow}, Service: apm.Service{Name: "a"}, Step: 15 * time.Second},
		"long route":       {Range: apmRange(), Service: apm.Service{Name: "a"}, Route: long},
	}
	for name, req := range cases {
		if _, err := uc.RED(ctx, "owner-a", req); !errors.Is(err, ErrAPMInvalid) {
			t.Fatalf("%s: err=%v", name, err)
		}
	}
	if _, err := uc.Services(ctx, "", APMServicesRequest{Range: apmRange()}); !errors.Is(err, ErrAPMInvalid) {
		t.Fatalf("empty owner err=%v", err)
	}
}

func TestAPMQueryREDAndEndpointsAreOwnerScoped(t *testing.T) {
	store := memory.NewTelemetryRepository()
	seedDuration(t, store, "owner-a", "checkout", "/a", "i1", apmNow.Add(-30*time.Second), 60)
	seedDuration(t, store, "owner-a", "checkout", "/a", "i2", apmNow.Add(-20*time.Second), 60)
	seedDuration(t, store, "owner-a", "checkout", "/b", "i3", apmNow.Add(-20*time.Second), 30)
	seedDuration(t, store, "owner-b", "checkout", "/a", "i1", apmNow.Add(-20*time.Second), 999)
	uc := NewAPMQuery(store)
	ctx := context.Background()
	req := APMServiceRequest{Range: apmRange(), Service: apm.Service{Name: "checkout"}}

	red, err := uc.RED(ctx, "owner-a", req)
	if err != nil || *red.Summary.Requests.Value != 150 || len(red.Series) != 4 || !red.LastSample.Equal(apmNow.Add(-20*time.Second)) {
		t.Fatalf("red=%+v err=%v", red.Summary.Requests, err)
	}
	filtered := req
	filtered.Method, filtered.Route = "GET", "/b"
	red, err = uc.RED(ctx, "owner-a", filtered)
	if err != nil || *red.Summary.Requests.Value != 30 {
		t.Fatalf("filtered err=%v red=%+v", err, red.Summary.Requests)
	}

	endpoints, err := uc.Endpoints(ctx, "owner-a", req)
	if err != nil || endpoints.Truncated || len(endpoints.Items) != 2 || endpoints.Items[0].Endpoint.Route != "/a" ||
		*endpoints.Items[0].Summary.Requests.Value != 120 {
		t.Fatalf("endpoints=%+v err=%v", endpoints, err)
	}
	limited, err := NewAPMQuery(store).WithLimits(APMLimits{Endpoints: 1}).Endpoints(ctx, "owner-a", req)
	if err != nil || !limited.Truncated || len(limited.Items) != 1 {
		t.Fatalf("limited=%+v err=%v", limited, err)
	}

	missing := APMServiceRequest{Range: apmRange(), Service: apm.Service{Name: "nope"}}
	if _, err := uc.RED(ctx, "owner-a", missing); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("missing err=%v", err)
	}
	if _, err := uc.RED(ctx, "owner-c", req); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("foreign red err=%v", err)
	}
	if _, err := uc.Endpoints(ctx, "owner-c", req); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("foreign endpoints err=%v", err)
	}
}

// US1.16: empty service names are counted and left out of identified RED.
func TestAPMQueryCountsUnidentifiedRecordsWithoutChangingRED(t *testing.T) {
	store := memory.NewTelemetryRepository()
	seedDuration(t, store, "owner-a", "checkout", "/a", "named", apmNow.Add(-20*time.Second), 6)
	before, err := NewAPMQuery(store).Services(context.Background(), "owner-a", APMServicesRequest{Range: apmRange()})
	if err != nil || len(before.Items) != 1 {
		t.Fatalf("before=%+v err=%v", before, err)
	}
	for _, rec := range []ports.Record{
		{OwnerID: "owner-a", Signal: "span", Timestamp: apmNow.Add(-10 * time.Second), TraceID: "anon", SpanID: "01", Body: "GET /a"},
		{OwnerID: "owner-a", Signal: "log", Timestamp: apmNow.Add(-10 * time.Second), Body: "ready"},
		{OwnerID: "owner-b", Signal: "span", Timestamp: apmNow.Add(-10 * time.Second), TraceID: "other", SpanID: "02", Body: "GET /b"},
	} {
		if err := store.Write(context.Background(), rec); err != nil {
			t.Fatal(err)
		}
	}
	uc := NewAPMQuery(store)
	got, err := uc.Services(context.Background(), "owner-a", APMServicesRequest{Range: apmRange()})
	if err != nil || got.UnidentifiedRecords != 2 || len(got.Items) != 1 {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	if before.Items[0].Summary.Requests.Value == nil || got.Items[0].Summary.Requests.Value == nil ||
		*before.Items[0].Summary.Requests.Value != *got.Items[0].Summary.Requests.Value {
		t.Fatalf("identified RED changed: before=%+v after=%+v", before.Items[0].Summary.Requests, got.Items[0].Summary.Requests)
	}
	foreign, err := uc.Services(context.Background(), "owner-b", APMServicesRequest{Range: apmRange()})
	if err != nil || foreign.UnidentifiedRecords != 1 || len(foreign.Items) != 0 {
		t.Fatalf("foreign=%+v err=%v", foreign, err)
	}
}

func TestAPMQueryServicesPagesWithOwnerBoundCursor(t *testing.T) {
	store := memory.NewTelemetryRepository()
	for i, name := range []string{"a", "b", "c"} {
		seedDuration(t, store, "owner-a", name, "/a", fmt.Sprintf("s%d", i), apmNow.Add(-20*time.Second), 6)
	}
	seedDuration(t, store, "owner-b", "z", "/a", "z", apmNow.Add(-20*time.Second), 6)
	uc := NewAPMQuery(store).WithLimits(APMLimits{ServicePage: 2})
	ctx := context.Background()

	first, err := uc.Services(ctx, "owner-a", APMServicesRequest{Range: apmRange()})
	if err != nil || len(first.Items) != 2 || first.NextCursor == "" || *first.Items[0].Summary.Rate.Value != 0.1 {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	second, err := uc.Services(ctx, "owner-a", APMServicesRequest{Range: apmRange(), Cursor: first.NextCursor})
	if err != nil || len(second.Items) != 1 || second.Items[0].Service.Name != "c" || second.NextCursor != "" {
		t.Fatalf("second=%+v err=%v", second, err)
	}
	for _, cursor := range []string{first.NextCursor, "not-base64!", strings.Repeat("A", 4096)} {
		if _, err := uc.Services(ctx, "owner-b", APMServicesRequest{Range: apmRange(), Cursor: cursor}); !errors.Is(err, ErrAPMInvalid) {
			t.Fatalf("cursor %.20q accepted: %v", cursor, err)
		}
	}
}

func TestAPMQueryScanLimit(t *testing.T) {
	store := memory.NewTelemetryRepository()
	for i := range 3 {
		seedDuration(t, store, "owner-a", "busy", "/a", "busy", apmNow.Add(-time.Duration(i+1)*time.Second), 1)
	}
	seedDuration(t, store, "owner-a", "quiet", "/a", "quiet", apmNow.Add(-20*time.Second), 1)
	uc := NewAPMQuery(store).WithLimits(APMLimits{MaxPoints: 2})
	ctx := context.Background()

	req := APMServiceRequest{Range: apmRange(), Service: apm.Service{Name: "busy"}}
	if _, err := uc.RED(ctx, "owner-a", req); !errors.Is(err, ErrAPMTooBroad) {
		t.Fatalf("red err=%v", err)
	}
	if _, err := uc.Endpoints(ctx, "owner-a", req); !errors.Is(err, ErrAPMTooBroad) {
		t.Fatalf("endpoints err=%v", err)
	}
	result, err := uc.Services(ctx, "owner-a", APMServicesRequest{Range: apmRange()})
	if err != nil || len(result.Items) != 2 {
		t.Fatalf("services=%+v err=%v", result, err)
	}
	if got := result.Items[0].Summary.Rate; got.Status != apm.StatusUnknown || got.Reason != apm.ReasonQueryTooBroad {
		t.Fatalf("busy=%+v", got)
	}
	if got := result.Items[1].Summary.Requests; got.Value == nil || *got.Value != 1 {
		t.Fatalf("quiet=%+v", got)
	}
}

// A noisy service is unknown; it does not hide the rest of the page.
func TestAPMQuerySeriesLimitAppliesPerService(t *testing.T) {
	store := memory.NewTelemetryRepository()
	for i := range 3 {
		seedDuration(t, store, "owner-a", "busy", "/a", fmt.Sprintf("busy-%d", i), apmNow.Add(-20*time.Second), 1)
	}
	seedDuration(t, store, "owner-a", "quiet", "/a", "quiet", apmNow.Add(-20*time.Second), 1)
	uc := NewAPMQuery(store).WithLimits(APMLimits{MaxSeries: 2})
	ctx := context.Background()

	result, err := uc.Services(ctx, "owner-a", APMServicesRequest{Range: apmRange()})
	if err != nil || len(result.Items) != 2 {
		t.Fatalf("services=%+v err=%v", result, err)
	}
	if got := result.Items[0].Summary.Rate; got.Status != apm.StatusUnknown || got.Reason != apm.ReasonQueryTooBroad {
		t.Fatalf("busy=%+v", got)
	}
	if got := result.Items[1].Summary.Requests; got.Value == nil || *got.Value != 1 {
		t.Fatalf("quiet=%+v", got)
	}
	req := APMServiceRequest{Range: apmRange(), Service: apm.Service{Name: "busy"}}
	if _, err := uc.RED(ctx, "owner-a", req); !errors.Is(err, ErrAPMTooBroad) {
		t.Fatalf("red err=%v", err)
	}
}

// A service that fits the series limit on its own must not hide quieter services.
func TestAPMQueryNoisyServiceThatFitsDoesNotHideQuietOnes(t *testing.T) {
	store := memory.NewTelemetryRepository()
	for i := range 4 {
		seedDuration(t, store, "owner-a", "a-noisy", "/a", fmt.Sprintf("n-%d", i), apmNow.Add(-20*time.Second), 1)
	}
	for _, name := range []string{"b-quiet", "c-quiet"} {
		seedDuration(t, store, "owner-a", name, "/a", name, apmNow.Add(-20*time.Second), 1)
	}
	result, err := NewAPMQuery(store).WithLimits(APMLimits{MaxSeries: 4}).Services(context.Background(), "owner-a",
		APMServicesRequest{Range: apmRange()})
	if err != nil || len(result.Items) != 3 {
		t.Fatalf("services=%+v err=%v", result.Items, err)
	}
	for _, item := range result.Items {
		if item.Summary.Requests.Value == nil {
			t.Fatalf("%s=%+v", item.Service.Name, item.Summary.Requests)
		}
	}
}

// A route seen only in the baseline lookback is not part of the window.
func TestAPMQueryEndpointsSkipRoutesFromTheLookback(t *testing.T) {
	store := memory.NewTelemetryRepository()
	seedDuration(t, store, "owner-a", "checkout", "/live", "live", apmNow.Add(-20*time.Second), 1)
	seedDuration(t, store, "owner-a", "checkout", "/gone", "gone", apmNow.Add(-3*time.Minute), 1)
	got, err := NewAPMQuery(store).Endpoints(context.Background(), "owner-a",
		APMServiceRequest{Range: apmRange(), Service: apm.Service{Name: "checkout"}})
	if err != nil || len(got.Items) != 1 || got.Items[0].Endpoint.Route != "/live" {
		t.Fatalf("endpoints=%+v err=%v", got.Items, err)
	}
}

type scriptedAPMStore struct {
	ports.APMStore
	scan func(context.Context, func(apm.Point) error) error
}

func (s scriptedAPMStore) ScanPoints(ctx context.Context, _ string, _ ports.APMFilter, visit func(apm.Point) error) error {
	return s.scan(ctx, visit)
}

func seededAPMStore(t *testing.T) *memory.TelemetryRepository {
	store := memory.NewTelemetryRepository()
	seedDuration(t, store, "owner-a", "checkout", "/a", "i1", apmNow.Add(-20*time.Second), 6)
	return store
}

func TestAPMQueryMidStreamFailureReturnsNoNumbers(t *testing.T) {
	broken := errors.New("connection lost")
	uc := NewAPMQuery(scriptedAPMStore{APMStore: seededAPMStore(t), scan: func(_ context.Context, visit func(apm.Point) error) error {
		if err := visit(apm.Point{SeriesID: "i1", Time: apmNow, Temporality: apm.Delta, Count: 6}); err != nil {
			return err
		}
		return broken
	}})
	got, err := uc.RED(context.Background(), "owner-a", APMServiceRequest{Range: apmRange(), Service: apm.Service{Name: "checkout"}})
	if !errors.Is(err, broken) || got.Summary.Requests.Value != nil {
		t.Fatalf("got=%+v err=%v", got.Summary.Requests, err)
	}
}

func TestAPMQueryLimitsConcurrencyAndReleasesSlots(t *testing.T) {
	entered := make(chan struct{}, 4)
	uc := NewAPMQuery(scriptedAPMStore{APMStore: seededAPMStore(t), scan: func(ctx context.Context, _ func(apm.Point) error) error {
		entered <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}})
	ctx, cancel := context.WithCancel(context.Background())
	req := APMServiceRequest{Range: apmRange(), Service: apm.Service{Name: "checkout"}}
	done := make(chan error, 4)
	for range 4 {
		go func() {
			_, err := uc.RED(ctx, "owner-a", req)
			done <- err
		}()
	}
	for range 4 {
		<-entered
	}
	if _, err := uc.RED(context.Background(), "owner-a", req); !errors.Is(err, ErrAPMBusy) {
		t.Fatalf("fifth err=%v", err)
	}
	if _, err := uc.RED(context.Background(), "owner-b", req); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("another owner has its own slots: %v", err)
	}
	cancel()
	for range 4 {
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled err=%v", err)
		}
	}

	// A deadline cancels the store call and frees the slot.
	uc.WithLimits(APMLimits{Timeout: 10 * time.Millisecond, InFlight: 1})
	for range 2 {
		if _, err := uc.RED(context.Background(), "owner-a", req); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("deadline err=%v", err)
		}
		<-entered
	}
}

// US1.9: rows written before the typed fields carry no usable APM data.
func TestAPMQueryTelemetryWithoutTypedFieldsIsUnknown(t *testing.T) {
	store := memory.NewTelemetryRepository()
	err := store.Write(context.Background(), ports.Record{
		OwnerID: "owner-a", Signal: "metric", ServiceName: "checkout", Timestamp: apmNow.Add(-20 * time.Second),
		Body: "http.server.request.duration", MetricValue: 12, HasMetricValue: true,
		Attributes: map[string]string{"http.route": "/a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := NewAPMQuery(store).RED(context.Background(), "owner-a", APMServiceRequest{Range: apmRange(), Service: apm.Service{Name: "checkout"}})
	if err != nil {
		t.Fatal(err)
	}
	s := got.Summary
	for name, v := range map[string]apm.Value{"requests": s.Requests, "rate": s.Rate, "errorRatio": s.ErrorRatio, "p50": s.P50, "p95": s.P95, "p99": s.P99} {
		if v.Status != apm.StatusUnknown || v.Value != nil || v.Reason == "" {
			t.Fatalf("%s=%+v", name, v)
		}
	}
}

func seedSpan(t *testing.T, store *memory.TelemetryRepository, owner, trace, id, route, status string, length time.Duration) {
	t.Helper()
	start := apmNow.Add(-30 * time.Second)
	err := store.Write(context.Background(), ports.Record{
		OwnerID: owner, Signal: "span", ServiceName: "checkout", TraceID: trace, SpanID: id, Timestamp: start,
		Body: "GET " + route, Sanitized: true, Attributes: map[string]string{"http.request.method": "GET", "http.route": route},
		Span: &ports.SpanData{Kind: apm.KindServer, Status: status, End: start.Add(length)},
	})
	if err != nil {
		t.Fatal(err)
	}
}

// US2.2 and US2.3.
func TestAPMQuerySamplesAreFailedThenSlowestOnePerTrace(t *testing.T) {
	store := memory.NewTelemetryRepository()
	seedSpan(t, store, "owner-a", "fast", "1", "/a", apm.SpanUnset, time.Millisecond)
	seedSpan(t, store, "owner-a", "slow", "1", "/a", apm.SpanUnset, time.Second)
	seedSpan(t, store, "owner-a", "slow", "1", "/a", apm.SpanUnset, time.Second) // producer retry
	seedSpan(t, store, "owner-a", "slow", "2", "/a", apm.SpanUnset, 2*time.Second)
	seedSpan(t, store, "owner-a", "failed", "1", "/a", apm.SpanError, 10*time.Millisecond)
	seedSpan(t, store, "owner-a", "other", "1", "/b", apm.SpanUnset, time.Minute)
	seedSpan(t, store, "owner-b", "foreign", "1", "/a", apm.SpanError, time.Second)
	uc := NewAPMQuery(store)
	ctx := context.Background()
	req := APMServiceRequest{Range: apmRange(), Service: apm.Service{Name: "checkout"}, Method: "GET", Route: "/a"}

	ids := func(spans []apm.Span) string {
		var out []string
		for _, s := range spans {
			out = append(out, s.TraceID+"/"+s.SpanID)
		}
		return strings.Join(out, " ")
	}
	got, err := uc.Samples(ctx, "owner-a", req)
	if err != nil || ids(got) != "failed/1 slow/2 fast/1" {
		t.Fatalf("samples=%q err=%v", ids(got), err)
	}
	limited, err := NewAPMQuery(store).WithLimits(APMLimits{Samples: 2}).Samples(ctx, "owner-a", req)
	if err != nil || ids(limited) != "failed/1 slow/2" {
		t.Fatalf("limited=%q err=%v", ids(limited), err)
	}
	none := req
	none.Route = "/missing"
	if got, err := uc.Samples(ctx, "owner-a", none); err != nil || len(got) != 0 {
		t.Fatalf("endpoint without traces=%v err=%v", got, err)
	}
	if _, err := uc.Samples(ctx, "owner-c", req); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("foreign samples err=%v", err)
	}
	if _, err := NewAPMQuery(store).WithLimits(APMLimits{MaxPoints: 2}).Samples(ctx, "owner-a", req); !errors.Is(err, ErrAPMTooBroad) {
		t.Fatalf("scan limit err=%v", err)
	}
}

type ignoreCancelAPMStore struct {
	ports.APMStore
}

func (s ignoreCancelAPMStore) TraceRows(ctx context.Context, ownerID, traceID string, limit int) ([]apm.Span, error) {
	return s.APMStore.TraceRows(context.Background(), ownerID, traceID, limit)
}

func (s ignoreCancelAPMStore) ScanTraceSpans(ctx context.Context, ownerID string, filter ports.TraceScanFilter, visit func(apm.Span) error) error {
	return s.APMStore.ScanTraceSpans(context.Background(), ownerID, filter, visit)
}

func TestAPMQueryTraceHonorsCancellationAfterRead(t *testing.T) {
	store := memory.NewTelemetryRepository()
	seedSpan(t, store, "owner-a", "t1", "1", "/a", apm.SpanOK, time.Second)
	uc := NewAPMQuery(ignoreCancelAPMStore{store})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	page, err := uc.Trace(ctx, "owner-a", "t1", "")
	if err == nil || len(page.Spans) != 0 || len(page.Roots) != 0 {
		t.Fatalf("cancelled page=%+v err=%v", page, err)
	}
}

func TestAPMQuerySearchHonorsCancellationAfterRead(t *testing.T) {
	store := memory.NewTelemetryRepository()
	seedSpan(t, store, "owner-a", "t1", "1", "/a", apm.SpanOK, time.Second)
	uc := NewAPMQuery(ignoreCancelAPMStore{store})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	hits, err := uc.Search(ctx, "owner-a", APMTraceSearch{Range: apmRange()})
	if err == nil || len(hits.Items) != 0 {
		t.Fatalf("cancelled hits=%+v err=%v", hits, err)
	}
}

func TestAPMQuerySearchHonorsCancellationWhenEmpty(t *testing.T) {
	store := memory.NewTelemetryRepository()
	uc := NewAPMQuery(ignoreCancelAPMStore{store})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	hits, err := uc.Search(ctx, "owner-a", APMTraceSearch{Range: apmRange()})
	if err == nil || len(hits.Items) != 0 {
		t.Fatalf("empty cancelled hits=%+v err=%v", hits, err)
	}
}

func TestAPMQueryTraceBoundsRoots(t *testing.T) {
	store := memory.NewTelemetryRepository()
	for _, id := range []string{"1", "2", "3"} {
		seedSpan(t, store, "owner-a", "t1", id, "/a", apm.SpanOK, time.Second)
	}
	page, err := NewAPMQuery(store).WithLimits(APMLimits{Spans: 2}).Trace(context.Background(), "owner-a", "t1", "")
	if err != nil || !page.Truncated || len(page.Spans) != 2 || len(page.Roots) > 2 {
		t.Fatalf("page spans=%d roots=%d truncated=%t err=%v", len(page.Spans), len(page.Roots), page.Truncated, err)
	}
}

func TestAPMQueryTraceIsOwnerScopedAndBounded(t *testing.T) {
	store := memory.NewTelemetryRepository()
	for _, id := range []string{"1", "2", "2", "3"} {
		seedSpan(t, store, "owner-a", "t1", id, "/a", apm.SpanUnset, time.Second)
	}
	uc := NewAPMQuery(store)
	ctx := context.Background()
	page, err := uc.Trace(ctx, "owner-a", "t1", "")
	if err != nil || page.Truncated || len(page.Spans) != 3 {
		t.Fatalf("spans=%d truncated=%t err=%v", len(page.Spans), page.Truncated, err)
	}
	page, err = NewAPMQuery(store).WithLimits(APMLimits{Spans: 2}).Trace(ctx, "owner-a", "t1", "")
	if err != nil || !page.Truncated || len(page.Spans) != 2 || page.NextCursor == "" {
		t.Fatalf("limited=%d truncated=%t cursor=%q err=%v", len(page.Spans), page.Truncated, page.NextCursor, err)
	}
	next, err := NewAPMQuery(store).WithLimits(APMLimits{Spans: 2}).Trace(ctx, "owner-a", "t1", page.NextCursor)
	if err != nil || !next.Truncated || len(next.Spans) != 1 || len(next.Roots) > 2 {
		t.Fatalf("next=%d roots=%d truncated=%t err=%v", len(next.Spans), len(next.Roots), next.Truncated, err)
	}
	if _, err := uc.Trace(ctx, "owner-b", "t1", ""); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("foreign trace err=%v", err)
	}
	if _, err := uc.Trace(ctx, "owner-b", "t1", page.NextCursor); !errors.Is(err, ErrAPMInvalid) {
		t.Fatalf("foreign cursor err=%v", err)
	}
	for _, id := range []string{"", strings.Repeat("a", 65), "a\nb"} {
		if _, err := uc.Trace(ctx, "owner-a", id, ""); !errors.Is(err, ErrAPMInvalid) {
			t.Fatalf("id %q err=%v", id, err)
		}
	}
}

func TestAPMQuerySearchFiltersAndPages(t *testing.T) {
	store := memory.NewTelemetryRepository()
	seedSpan(t, store, "owner-a", "t1", "1", "/a", apm.SpanError, 2*time.Second)
	seedSpan(t, store, "owner-a", "t2", "1", "/b", apm.SpanOK, time.Second)
	seedSpan(t, store, "owner-b", "t1", "1", "/a", apm.SpanError, 2*time.Second)
	uc := NewAPMQuery(store)
	ctx := context.Background()
	hits, err := uc.Search(ctx, "owner-a", APMTraceSearch{Range: apmRange(), Status: apm.SpanError})
	if err != nil || len(hits.Items) != 1 || hits.Items[0].TraceID != "t1" {
		t.Fatalf("hits=%+v err=%v", hits, err)
	}
	hits, err = NewAPMQuery(store).WithLimits(APMLimits{Search: 1}).Search(ctx, "owner-a", APMTraceSearch{Range: apmRange()})
	if err != nil || len(hits.Items) != 1 || hits.NextCursor == "" {
		t.Fatalf("page=%+v err=%v", hits, err)
	}
	if _, err := uc.Search(ctx, "owner-b", APMTraceSearch{Range: apmRange(), Cursor: hits.NextCursor}); !errors.Is(err, ErrAPMInvalid) {
		t.Fatalf("foreign cursor err=%v", err)
	}
	if _, err := uc.Search(ctx, "owner-a", APMTraceSearch{Range: APMRange{From: apmNow.Add(-30 * time.Second), To: apmNow}}); !errors.Is(err, ErrAPMInvalid) {
		t.Fatalf("short window err=%v", err)
	}

	filtered := memory.NewTelemetryRepository()
	start := apmNow.Add(-30 * time.Second)
	write := func(trace, span, service, namespace, environment string, length time.Duration) {
		t.Helper()
		err := filtered.Write(context.Background(), ports.Record{
			OwnerID: "owner-a", Signal: "span", ServiceName: service, ServiceNamespace: namespace, Environment: environment,
			TraceID: trace, SpanID: span, Timestamp: start, Body: span, Sanitized: true,
			Span: &ports.SpanData{Kind: apm.KindServer, Status: apm.SpanOK, End: start.Add(length)},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	write("java-long", "1", "apm-java", "demo", "local", 2*time.Second)
	write("go-short", "1", "apm-go", "demo", "local", 200*time.Millisecond)
	write("other-ns", "1", "apm-java", "other", "prod", time.Second)
	query := NewAPMQuery(filtered)

	byService, err := query.Search(ctx, "owner-a", APMTraceSearch{Range: apmRange(), Service: apm.Service{Name: "apm-java", Namespace: "demo", Environment: "local"}})
	if err != nil || len(byService.Items) != 1 || byService.Items[0].TraceID != "java-long" {
		t.Fatalf("service filter=%+v err=%v", byService, err)
	}
	min := 1.5
	byDuration, err := query.Search(ctx, "owner-a", APMTraceSearch{Range: apmRange(), MinDuration: &min})
	if err != nil || len(byDuration.Items) != 1 || byDuration.Items[0].TraceID != "java-long" {
		t.Fatalf("duration filter=%+v err=%v", byDuration, err)
	}
	byTrace, err := query.Search(ctx, "owner-a", APMTraceSearch{Range: apmRange(), TraceID: "go-short"})
	if err != nil || len(byTrace.Items) != 1 || byTrace.Items[0].TraceID != "go-short" {
		t.Fatalf("trace id filter=%+v err=%v", byTrace, err)
	}
	missing, err := query.Search(ctx, "owner-a", APMTraceSearch{Range: apmRange(), Service: apm.Service{Name: "payments"}})
	if err != nil || len(missing.Items) != 0 {
		t.Fatalf("missing service=%+v err=%v", missing, err)
	}
}

func TestAPMQuerySearchScanLimit(t *testing.T) {
	store := memory.NewTelemetryRepository()
	seedSpan(t, store, "owner-a", "t1", "1", "/a", apm.SpanOK, time.Second)
	seedSpan(t, store, "owner-a", "t2", "1", "/b", apm.SpanOK, time.Second)
	if _, err := NewAPMQuery(store).WithLimits(APMLimits{MaxPoints: 1}).Search(context.Background(), "owner-a", APMTraceSearch{Range: apmRange()}); !errors.Is(err, ErrAPMTooBroad) {
		t.Fatalf("scan limit err=%v", err)
	}
}

func TestAPMQueryMapHonorsCancellationAfterRead(t *testing.T) {
	store := memory.NewTelemetryRepository()
	start := apmNow.Add(-30 * time.Second)
	err := store.Write(context.Background(), ports.Record{
		OwnerID: "owner-a", Signal: "span", ServiceName: "apm-java", TraceID: "map-1", SpanID: "1", Timestamp: start,
		Body: "1", Sanitized: true, Span: &ports.SpanData{Kind: apm.KindServer, Status: apm.SpanOK, End: start.Add(time.Millisecond)},
	})
	if err != nil {
		t.Fatal(err)
	}
	uc := NewAPMQuery(ignoreCancelAPMStore{store})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := uc.Map(ctx, "owner-a", APMMapRequest{Range: apmRange()})
	if err == nil || len(got.Nodes) != 0 || len(got.Edges) != 0 {
		t.Fatalf("cancelled map=%+v err=%v", got, err)
	}
}

func TestAPMQueryMapHonorsCancellationWhenEmpty(t *testing.T) {
	store := memory.NewTelemetryRepository()
	uc := NewAPMQuery(ignoreCancelAPMStore{store})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := uc.Map(ctx, "owner-a", APMMapRequest{Range: apmRange()})
	if err == nil || len(got.Nodes) != 0 || len(got.Edges) != 0 {
		t.Fatalf("empty cancelled map=%+v err=%v", got, err)
	}
}

func TestAPMQueryMapUsesObservedParentsOnly(t *testing.T) {
	store := memory.NewTelemetryRepository()
	start := apmNow.Add(-30 * time.Second)
	write := func(owner, service, spanID, parent string) {
		t.Helper()
		err := store.Write(context.Background(), ports.Record{
			OwnerID: owner, Signal: "span", ServiceName: service, TraceID: "map-1", SpanID: spanID, Timestamp: start,
			Body: spanID, Sanitized: true, Attributes: map[string]string{"peer.service": "payments"},
			Span: &ports.SpanData{ParentID: parent, Kind: apm.KindServer, Status: apm.SpanOK, End: start.Add(time.Millisecond)},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	write("owner-a", "apm-java", "1", "")
	write("owner-a", "apm-go", "2", "1")
	write("owner-b", "apm-java", "1", "")
	write("owner-b", "secret", "2", "1")
	uc := NewAPMQuery(store)
	got, err := uc.Map(context.Background(), "owner-a", APMMapRequest{Range: apmRange()})
	if err != nil || len(got.Edges) != 1 || got.Edges[0].From.Name != "apm-java" || got.Edges[0].To.Name != "apm-go" || got.Edges[0].Observations != 1 {
		t.Fatalf("map=%+v err=%v", got, err)
	}
	foreign, err := uc.Map(context.Background(), "owner-b", APMMapRequest{Range: apmRange()})
	if err != nil || len(foreign.Edges) != 1 || foreign.Edges[0].To.Name != "secret" {
		t.Fatalf("foreign=%+v err=%v", foreign, err)
	}
	if _, err := NewAPMQuery(store).WithLimits(APMLimits{MaxPoints: 1}).Map(context.Background(), "owner-a", APMMapRequest{Range: apmRange()}); !errors.Is(err, ErrAPMTooBroad) {
		t.Fatalf("scan limit err=%v", err)
	}
}

func TestAPMQuerySamplesARareEndpointOfABusyService(t *testing.T) {
	store := memory.NewTelemetryRepository()
	for _, id := range []string{"1", "2", "3", "4", "5"} {
		seedSpan(t, store, "owner-a", "busy"+id, id, "/busy", apm.SpanUnset, time.Second)
	}
	seedSpan(t, store, "owner-a", "rare", "1", "/rare", apm.SpanUnset, time.Second)
	uc := NewAPMQuery(store).WithLimits(APMLimits{MaxPoints: 2})
	req := APMServiceRequest{Range: apmRange(), Service: apm.Service{Name: "checkout"}, Method: "GET", Route: "/rare"}

	got, err := uc.Samples(context.Background(), "owner-a", req)
	if err != nil || len(got) != 1 || got[0].TraceID != "rare" {
		t.Fatalf("samples=%v err=%v", got, err)
	}
}

func TestAPMQueryNoMethodIsNotEveryMethod(t *testing.T) {
	store := memory.NewTelemetryRepository()
	seedSpan(t, store, "owner-a", "with-method", "1", "/a", apm.SpanUnset, time.Second)
	uc := NewAPMQuery(store)
	req := APMServiceRequest{Range: apmRange(), Service: apm.Service{Name: "checkout"}, Route: "/a"}

	all, err := uc.Samples(context.Background(), "owner-a", req)
	if err != nil || len(all) != 1 {
		t.Fatalf("any method=%v err=%v", all, err)
	}
	req.NoMethod = true
	if none, err := uc.Samples(context.Background(), "owner-a", req); err != nil || len(none) != 0 {
		t.Fatalf("no method=%v err=%v", none, err)
	}
}

// US3: the runtime, exception and database views are owner-scoped and bounded.
func TestAPMQueryViewsAreOwnerScopedAndBounded(t *testing.T) {
	store := memory.NewTelemetryRepository()
	start := apmNow.Add(-30 * time.Second)
	span := func(id, kind string, attrs map[string]string, exceptions []apm.Exception) ports.Record {
		return ports.Record{
			OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: "t-" + id, SpanID: id, Timestamp: start,
			Body: "SELECT orders", Sanitized: true, Attributes: attrs,
			Span: &ports.SpanData{Kind: kind, Status: apm.SpanError, End: start.Add(time.Second), Exceptions: exceptions},
		}
	}
	gauge := func(name string) ports.Record {
		return ports.Record{
			OwnerID: "owner-a", Signal: "metric", ServiceName: "checkout", Timestamp: start, Body: name, MetricValue: 4, HasMetricValue: true,
			Metric: &ports.MetricData{SeriesID: name, Type: apm.TypeGauge, State: apm.PointOK},
		}
	}
	if err := store.WriteBatch(context.Background(), []ports.Record{
		span("db", apm.KindClient, map[string]string{"db.system": "mysql", "db.statement": "SELECT ?"}, nil),
		span("boom", apm.KindServer, nil, []apm.Exception{{Type: "E"}, {Type: "F"}}),
		gauge("jvm.memory.used"), gauge("jvm.threads.count"),
	}); err != nil {
		t.Fatal(err)
	}
	uc := NewAPMQuery(store)
	ctx := context.Background()
	req := APMServiceRequest{Range: apmRange(), Service: apm.Service{Name: "checkout"}}

	series, cut, err := uc.Runtime(ctx, "owner-a", req)
	if err != nil || cut || len(series) != 2 {
		t.Fatalf("runtime=%#v cut=%t err=%v", series, cut, err)
	}
	groups, cut, err := uc.Exceptions(ctx, "owner-a", req)
	if err != nil || cut || len(groups) != 2 {
		t.Fatalf("exceptions=%#v cut=%t err=%v", groups, cut, err)
	}
	calls, cut, err := uc.Database(ctx, "owner-a", req)
	if err != nil || cut || len(calls) != 1 || calls[0].Statement != "SELECT ?" || calls[0].Errors != 1 {
		t.Fatalf("database=%#v cut=%t err=%v", calls, cut, err)
	}

	limited := NewAPMQuery(store).WithLimits(APMLimits{Runtime: 1, Groups: 1})
	if series, cut, err = limited.Runtime(ctx, "owner-a", req); err != nil || !cut || len(series) != 1 {
		t.Fatalf("limited runtime=%#v cut=%t err=%v", series, cut, err)
	}
	if groups, cut, err = limited.Exceptions(ctx, "owner-a", req); err != nil || !cut || len(groups) != 1 {
		t.Fatalf("limited exceptions=%#v cut=%t err=%v", groups, cut, err)
	}

	views := map[string]func(*APMQuery, string, APMServiceRequest) error{
		"runtime": func(q *APMQuery, owner string, r APMServiceRequest) error {
			_, _, err := q.Runtime(ctx, owner, r)
			return err
		},
		"exceptions": func(q *APMQuery, owner string, r APMServiceRequest) error {
			_, _, err := q.Exceptions(ctx, owner, r)
			return err
		},
		"database": func(q *APMQuery, owner string, r APMServiceRequest) error {
			_, _, err := q.Database(ctx, owner, r)
			return err
		},
	}
	// One point over the limit: two runtime points, one exception span, one call.
	for name, view := range views {
		if err := view(uc, "owner-b", req); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("%s foreign err=%v", name, err)
		}
		if err := view(uc, "", req); err == nil {
			t.Fatalf("%s without owner succeeded", name)
		}
		bad := req
		bad.Range.From = bad.Range.To.Add(-25 * time.Hour)
		if err := view(uc, "owner-a", bad); !errors.Is(err, ErrAPMInvalid) {
			t.Fatalf("%s window err=%v", name, err)
		}
	}
	if err := views["runtime"](NewAPMQuery(store).WithLimits(APMLimits{MaxPoints: 1}), "owner-a", req); !errors.Is(err, ErrAPMTooBroad) {
		t.Fatalf("runtime scan limit err=%v", err)
	}
}
