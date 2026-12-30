package usecases

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
)

var (
	// ErrAPMInvalid rejects a request outside the documented bounds.
	ErrAPMInvalid = errors.New("invalid apm query")
	// ErrAPMBusy means the owner already has the maximum queries in flight.
	ErrAPMBusy = errors.New("too many apm queries in flight")
	// ErrAPMTooBroad means the selection exceeds the scan limit.
	ErrAPMTooBroad = errors.New("apm query too broad")
)

const (
	apmMinWindow = time.Minute
	apmMaxWindow = 24 * time.Hour
	apmMinStep   = 15 * time.Second
	apmMaxSteps  = 120
	apmMaxText   = apm.MaxIdentityBytes
	apmMaxCursor = 8192 // three escaped identity parts of 255 bytes
	apmMaxID     = 64
)

// APMLimits bound one query. Zero values keep the current value.
type APMLimits struct {
	Timeout     time.Duration
	InFlight    int
	MaxPoints   int
	MaxSeries   int
	ServicePage int
	Endpoints   int
	Samples     int
	Spans       int
	Search      int
	Groups      int // exception or statement groups
	Runtime     int // runtime series
	Nodes       int
	Edges       int
}

// QueryGate bounds concurrent telemetry queries per owner.
type QueryGate struct {
	mu       sync.Mutex
	inflight map[string]int
	limit    int
}

// NewQueryGate constructs a gate with the local in-flight limit.
func NewQueryGate() *QueryGate {
	return &QueryGate{inflight: map[string]int{}, limit: 4}
}

func (g *QueryGate) setLimit(n int) {
	if g == nil || n <= 0 {
		return
	}
	g.mu.Lock()
	g.limit = n
	g.mu.Unlock()
}

func (g *QueryGate) acquire(ownerID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.inflight[ownerID] >= g.limit {
		return false
	}
	g.inflight[ownerID]++
	return true
}

func (g *QueryGate) release(ownerID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.inflight[ownerID]--; g.inflight[ownerID] <= 0 {
		delete(g.inflight, ownerID)
	}
}

// APMQuery computes owner-scoped RED values.
type APMQuery struct {
	store  ports.APMStore
	limits APMLimits
	gate   *QueryGate
}

// NewAPMQuery constructs the query use case with the local limits.
func NewAPMQuery(store ports.APMStore) *APMQuery {
	return &APMQuery{store: store, gate: NewQueryGate(), limits: APMLimits{
		Timeout: 5 * time.Second, InFlight: 4, MaxPoints: 500_000, MaxSeries: 20_000, ServicePage: 100, Endpoints: 100,
		Samples: 20, Spans: 1000, Search: 50, Groups: 50, Runtime: 100, Nodes: 200, Edges: 500,
	}}
}

// Gate returns the in-flight slot shared with other telemetry queries.
func (uc *APMQuery) Gate() *QueryGate {
	if uc == nil {
		return NewQueryGate()
	}
	return uc.gate
}

// WithLimits overrides the positive fields.
func (uc *APMQuery) WithLimits(l APMLimits) *APMQuery {
	if l.Timeout > 0 {
		uc.limits.Timeout = l.Timeout
	}
	for _, field := range []struct {
		target *int
		value  int
	}{
		{&uc.limits.InFlight, l.InFlight}, {&uc.limits.MaxPoints, l.MaxPoints}, {&uc.limits.MaxSeries, l.MaxSeries},
	} {
		if field.value > 0 {
			*field.target = field.value
		}
	}
	uc.gate.setLimit(uc.limits.InFlight)
	for _, field := range []struct {
		target *int
		value  int
	}{
		{&uc.limits.ServicePage, l.ServicePage}, {&uc.limits.Endpoints, l.Endpoints},
		{&uc.limits.Samples, l.Samples}, {&uc.limits.Spans, l.Spans}, {&uc.limits.Search, l.Search},
		{&uc.limits.Groups, l.Groups}, {&uc.limits.Runtime, l.Runtime},
		{&uc.limits.Nodes, l.Nodes}, {&uc.limits.Edges, l.Edges},
	} {
		if field.value > 0 {
			*field.target = field.value
		}
	}
	return uc
}

// APMRange is the queried window (From, To].
type APMRange struct {
	From time.Time
	To   time.Time
}

// APMServicesRequest lists one page of services.
type APMServicesRequest struct {
	Range  APMRange
	Cursor string
}

// APMServiceRequest selects one service and optionally one endpoint.
type APMServiceRequest struct {
	Range   APMRange
	Service apm.Service
	Step    time.Duration
	Method  string
	// NoMethod selects endpoints without a method instead of every method.
	NoMethod bool
	Route    string
}

// selects reports whether the endpoint passes the method and route filters.
func (r APMServiceRequest) selects(e apm.Endpoint) bool {
	if (r.Method != "" || r.NoMethod) && e.Method != r.Method {
		return false
	}
	return r.Route == "" || e.Route == r.Route
}

// APMServiceSummary is one inventory row.
type APMServiceSummary struct {
	Service apm.Service
	Summary apm.Summary
}

// APMServices is a page of the inventory.
type APMServices struct {
	Items               []APMServiceSummary
	NextCursor          string
	LastSample          time.Time
	UnidentifiedRecords int
}

// APMEndpointSummary is one endpoint row.
type APMEndpointSummary struct {
	Endpoint apm.Endpoint
	Summary  apm.Summary
}

// APMEndpoints lists endpoints by request count.
type APMEndpoints struct {
	Items      []APMEndpointSummary
	Truncated  bool
	LastSample time.Time
}

// APMRED is the summary and time series of one selection.
type APMRED struct {
	Summary    apm.Summary
	Series     []apm.Step
	LastSample time.Time
}

// Services returns a page of services with their RED summary.
func (uc *APMQuery) Services(ctx context.Context, ownerID string, req APMServicesRequest) (APMServices, error) {
	if err := validateRange(ownerID, req.Range); err != nil {
		return APMServices{}, err
	}
	after, err := decodeCursor(ownerID, req.Cursor)
	if err != nil {
		return APMServices{}, err
	}
	ctx, done, err := uc.begin(ctx, ownerID)
	if err != nil {
		return APMServices{}, err
	}
	defer done()

	services, err := uc.store.ListServices(ctx, ownerID, req.Range.From, req.Range.To, after, uc.limits.ServicePage+1)
	if err != nil {
		return APMServices{}, fmt.Errorf("list apm services: %w", err)
	}
	var out APMServices
	unidentified, err := uc.store.CountUnidentified(ctx, ownerID, req.Range.From, req.Range.To)
	if err != nil {
		return APMServices{}, fmt.Errorf("count unidentified telemetry: %w", err)
	}
	out.UnidentifiedRecords = unidentified
	if len(services) > uc.limits.ServicePage {
		services = services[:uc.limits.ServicePage]
		out.NextCursor = encodeCursor(ownerID, services[len(services)-1])
	}
	if len(services) == 0 {
		return out, nil
	}
	series, refused, err := uc.pageSeries(ctx, ownerID, req.Range, services)
	if err != nil {
		return APMServices{}, err
	}

	// Services that do not fit the scan limit are unknown, never truncated.
	perService := pointsByService(series)
	included := make([]apm.Service, 0, len(services))
	total := 0
	for _, svc := range services {
		if !refused[svc] && total+perService[svc] <= uc.limits.MaxPoints {
			total += perService[svc]
			included = append(included, svc)
		}
	}
	acc, err := uc.accumulate(ctx, ownerID, apm.Window{From: req.Range.From, To: req.Range.To}, included, series,
		func(s apm.Series) (string, bool) { return serviceKey(s.Service), slices.Contains(included, s.Service) })
	if err != nil {
		return APMServices{}, err
	}
	for _, svc := range services {
		summary := apm.UnknownSummary(apm.ReasonQueryTooBroad)
		if slices.Contains(included, svc) {
			summary = acc.Summary(serviceKey(svc))
		}
		out.Items = append(out.Items, APMServiceSummary{Service: svc, Summary: summary})
	}
	out.LastSample = acc.LastSample()
	return out, nil
}

// Endpoints returns the endpoints of one service ordered by request count.
func (uc *APMQuery) Endpoints(ctx context.Context, ownerID string, req APMServiceRequest) (APMEndpoints, error) {
	if err := validateService(ownerID, req); err != nil {
		return APMEndpoints{}, err
	}
	ctx, done, err := uc.begin(ctx, ownerID)
	if err != nil {
		return APMEndpoints{}, err
	}
	defer done()

	endpoints := map[string]apm.Endpoint{}
	acc, err := uc.serviceValues(ctx, ownerID, req, apm.Window{From: req.Range.From, To: req.Range.To},
		func(s apm.Series) (string, bool) {
			e := apm.EndpointOf(s)
			key := e.Protocol + "\x00" + e.Route + "\x00" + e.Method
			endpoints[key] = e
			return key, true
		})
	if err != nil {
		return APMEndpoints{}, err
	}
	out := APMEndpoints{LastSample: acc.LastSample()}
	for _, key := range acc.Keys() {
		out.Items = append(out.Items, APMEndpointSummary{Endpoint: endpoints[key], Summary: acc.Summary(key)})
	}
	slices.SortStableFunc(out.Items, func(a, b APMEndpointSummary) int {
		return int(requestsOf(b.Summary) - requestsOf(a.Summary))
	})
	if len(out.Items) > uc.limits.Endpoints {
		out.Items, out.Truncated = out.Items[:uc.limits.Endpoints], true
	}
	return out, nil
}

// RED returns the summary and time series of a service or one of its endpoints.
func (uc *APMQuery) RED(ctx context.Context, ownerID string, req APMServiceRequest) (APMRED, error) {
	if err := validateService(ownerID, req); err != nil {
		return APMRED{}, err
	}
	step, err := queryStep(req)
	if err != nil {
		return APMRED{}, err
	}
	ctx, done, err := uc.begin(ctx, ownerID)
	if err != nil {
		return APMRED{}, err
	}
	defer done()

	acc, err := uc.serviceValues(ctx, ownerID, req, apm.Window{From: req.Range.From, To: req.Range.To, Step: step},
		func(s apm.Series) (string, bool) {
			return "", req.selects(apm.EndpointOf(s))
		})
	if err != nil {
		return APMRED{}, err
	}
	return APMRED{Summary: acc.Summary(""), Series: acc.Steps(""), LastSample: acc.LastSample()}, nil
}

// queryStep applies the default step and the bounds of NFR-001.
func queryStep(req APMServiceRequest) (time.Duration, error) {
	length := req.Range.To.Sub(req.Range.From)
	step := req.Step
	if step == 0 {
		step = max(apmMinStep, ((length+apmMaxSteps-1)/apmMaxSteps + time.Second - 1).Truncate(time.Second))
	}
	if step < apmMinStep || step > apmMaxWindow || (length+step-1)/step > apmMaxSteps {
		return 0, ErrAPMInvalid
	}
	return step, nil
}

// withService takes a query slot, checks that the owner has the service and
// runs query with the deadline.
func (uc *APMQuery) withService(ctx context.Context, ownerID string, req APMServiceRequest, query func(context.Context) error) error {
	if err := validateService(ownerID, req); err != nil {
		return err
	}
	ctx, done, err := uc.begin(ctx, ownerID)
	if err != nil {
		return err
	}
	defer done()

	exists, err := uc.store.ServiceExists(ctx, ownerID, req.Service)
	if err != nil {
		return fmt.Errorf("find apm service: %w", err)
	}
	if !exists {
		return ports.ErrNotFound
	}
	return query(ctx)
}

// bounded stops a scan that exceeds the point limit.
func bounded[T any](limit int, add func(T)) func(T) error {
	scanned := 0
	return func(item T) error {
		if scanned++; scanned > limit {
			return ErrAPMTooBroad
		}
		add(item)
		return nil
	}
}

// Runtime returns the runtime metric series of a service. A service without
// runtime metrics has none.
func (uc *APMQuery) Runtime(ctx context.Context, ownerID string, req APMServiceRequest) ([]apm.RuntimeSeries, bool, error) {
	step, err := queryStep(req)
	if err != nil {
		return nil, false, err
	}
	collector := apm.NewRuntimeCollector(apm.Window{From: req.Range.From, To: req.Range.To, Step: step}, uc.limits.Runtime)
	err = uc.withService(ctx, ownerID, req, func(ctx context.Context) error {
		filter := ports.RuntimeFilter{Service: req.Service, Prefixes: apm.RuntimePrefixes(), From: req.Range.From, To: req.Range.To}
		if err := uc.store.ScanRuntimePoints(ctx, ownerID, filter, bounded(uc.limits.MaxPoints, collector.Add)); err != nil {
			return fmt.Errorf("scan runtime points: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	series, truncated := collector.Series()
	return series, truncated, nil
}

// Exceptions groups the exceptions recorded by the spans of a service.
func (uc *APMQuery) Exceptions(ctx context.Context, ownerID string, req APMServiceRequest) ([]apm.ExceptionGroup, bool, error) {
	groups := apm.NewExceptionGroups()
	err := uc.withService(ctx, ownerID, req, func(ctx context.Context) error {
		filter := ports.SpanFilter{Service: req.Service, From: req.Range.From, To: req.Range.To}
		if err := uc.store.ScanExceptionSpans(ctx, ownerID, filter, bounded(uc.limits.MaxPoints, groups.Add)); err != nil {
			return fmt.Errorf("scan exception spans: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	out, truncated := groups.List(uc.limits.Groups)
	return out, truncated, nil
}

// Database summarizes the database calls recorded by the spans of a service.
func (uc *APMQuery) Database(ctx context.Context, ownerID string, req APMServiceRequest) ([]apm.DatabaseGroup, bool, error) {
	groups := apm.NewDatabaseGroups()
	err := uc.withService(ctx, ownerID, req, func(ctx context.Context) error {
		filter := ports.SpanFilter{Service: req.Service, From: req.Range.From, To: req.Range.To}
		if err := uc.store.ScanDatabaseSpans(ctx, ownerID, filter, bounded(uc.limits.MaxPoints, groups.Add)); err != nil {
			return fmt.Errorf("scan database spans: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	out, truncated := groups.List(uc.limits.Groups)
	return out, truncated, nil
}

// Samples returns server spans of a service or endpoint, one per trace, failed
// and slowest first. Traces can be sampled by the producer, so none is normal.
func (uc *APMQuery) Samples(ctx context.Context, ownerID string, req APMServiceRequest) ([]apm.Span, error) {
	if err := validateService(ownerID, req); err != nil {
		return nil, err
	}
	ctx, done, err := uc.begin(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	defer done()

	exists, err := uc.store.ServiceExists(ctx, ownerID, req.Service)
	if err != nil {
		return nil, fmt.Errorf("find apm service: %w", err)
	}
	if !exists {
		return nil, ports.ErrNotFound
	}
	var best []apm.Span
	scanned := 0
	filter := ports.SpanFilter{Service: req.Service, From: req.Range.From, To: req.Range.To}
	// Rows are streamed and only the best samples are kept. The limit counts the
	// selected spans, so one endpoint of a busy service can still be sampled;
	// the query deadline bounds the rest of the scan.
	err = uc.store.ScanServerSpans(ctx, ownerID, filter, func(span apm.Span) error {
		if !req.selects(span.Endpoint()) {
			return nil
		}
		if scanned++; scanned > uc.limits.MaxPoints {
			return ErrAPMTooBroad
		}
		best = keepSample(best, span, uc.limits.Samples)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan apm spans: %w", err)
	}
	return best, nil
}

// keepSample inserts a span into the ordered list, one per trace.
func keepSample(best []apm.Span, span apm.Span, limit int) []apm.Span {
	if i := slices.IndexFunc(best, func(s apm.Span) bool { return s.TraceID == span.TraceID }); i >= 0 {
		if !apm.SampleBefore(span, best[i]) {
			return best
		}
		best = slices.Delete(best, i, i+1)
	}
	at := 0
	for at < len(best) && apm.SampleBefore(best[at], span) {
		at++
	}
	if at >= limit {
		return best
	}
	best = slices.Insert(best, at, span)
	return best[:min(len(best), limit)]
}

// APMTraceSearch selects traces of one owner inside a window.
type APMTraceSearch struct {
	Range       APMRange
	Service     apm.Service
	Status      string
	MinDuration *float64
	TraceID     string
	Cursor      string
}

// APMTracePage is one page of a hierarchical trace.
type APMTracePage struct {
	TraceID    string
	Spans      []apm.LinkedSpan
	Roots      []string
	Incomplete bool
	Reasons    []string
	Truncated  bool
	NextCursor string
}

// APMTraceHits is one page of trace search.
type APMTraceHits struct {
	Items      []apm.TraceSummary
	NextCursor string
}

// Search returns one page of traces that match the filters.
func (uc *APMQuery) Search(ctx context.Context, ownerID string, req APMTraceSearch) (APMTraceHits, error) {
	if err := validateRange(ownerID, req.Range); err != nil {
		return APMTraceHits{}, err
	}
	if req.Status != "" && req.Status != apm.SpanOK && req.Status != apm.SpanError && req.Status != apm.SpanUnset {
		return APMTraceHits{}, ErrAPMInvalid
	}
	if req.MinDuration != nil && *req.MinDuration < 0 {
		return APMTraceHits{}, ErrAPMInvalid
	}
	for _, text := range []string{req.Service.Name, req.Service.Namespace, req.Service.Environment, req.TraceID, req.Status} {
		if !validText(text) || len(req.TraceID) > apmMaxID {
			return APMTraceHits{}, ErrAPMInvalid
		}
	}
	after, err := decodeTraceCursor(ownerID, req.Cursor)
	if err != nil {
		return APMTraceHits{}, err
	}
	ctx, done, err := uc.begin(ctx, ownerID)
	if err != nil {
		return APMTraceHits{}, err
	}
	defer done()

	grouped := map[string][]apm.Span{}
	scanned := 0
	err = uc.store.ScanTraceSpans(ctx, ownerID, ports.TraceScanFilter{
		From: req.Range.From, To: req.Range.To, AnyService: true, TraceID: req.TraceID,
	}, func(span apm.Span) error {
		if scanned++; scanned > uc.limits.MaxPoints {
			return ErrAPMTooBroad
		}
		grouped[span.TraceID] = append(grouped[span.TraceID], span)
		return nil
	})
	if err != nil {
		return APMTraceHits{}, fmt.Errorf("scan traces: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return APMTraceHits{}, err
	}
	hits := make([]apm.TraceSummary, 0, len(grouped))
	for _, spans := range grouped {
		if err := ctx.Err(); err != nil {
			return APMTraceHits{}, err
		}
		matched, err := traceMatches(ctx, spans, req)
		if err != nil {
			return APMTraceHits{}, err
		}
		if !matched {
			continue
		}
		summary, err := apm.SummarizeTraceContext(ctx, spans)
		if err != nil {
			return APMTraceHits{}, err
		}
		hits = append(hits, summary)
	}
	slices.SortFunc(hits, func(a, b apm.TraceSummary) int {
		return cmp.Or(b.StartedAt.Compare(a.StartedAt), strings.Compare(a.TraceID, b.TraceID))
	})
	if after.TraceID != "" {
		hits = slices.DeleteFunc(hits, func(item apm.TraceSummary) bool {
			return item.StartedAt.After(after.StartedAt) || (item.StartedAt.Equal(after.StartedAt) && item.TraceID <= after.TraceID)
		})
	}
	out := APMTraceHits{Items: hits}
	if len(out.Items) > uc.limits.Search {
		last := out.Items[uc.limits.Search-1]
		out.Items = out.Items[:uc.limits.Search]
		out.NextCursor = encodeTraceCursor(ownerID, last.StartedAt, last.TraceID)
	}
	if err := ctx.Err(); err != nil {
		return APMTraceHits{}, err
	}
	return out, nil
}

// Trace returns one page of a hierarchical owner trace.
func (uc *APMQuery) Trace(ctx context.Context, ownerID, traceID, cursor string) (APMTracePage, error) {
	if strings.TrimSpace(ownerID) == "" || traceID == "" || len(traceID) > apmMaxID || !validText(traceID) {
		return APMTracePage{}, ErrAPMInvalid
	}
	after, err := decodeSpanCursor(ownerID, traceID, cursor)
	if err != nil {
		return APMTracePage{}, err
	}
	ctx, done, err := uc.begin(ctx, ownerID)
	if err != nil {
		return APMTracePage{}, err
	}
	defer done()

	rows, err := uc.store.TraceRows(ctx, ownerID, traceID, uc.limits.MaxPoints+1)
	if err != nil {
		return APMTracePage{}, fmt.Errorf("read apm trace: %w", err)
	}
	if len(rows) == 0 {
		return APMTracePage{}, ports.ErrNotFound
	}
	if len(rows) > uc.limits.MaxPoints {
		return APMTracePage{}, ErrAPMTooBroad
	}
	if err := ctx.Err(); err != nil {
		return APMTracePage{}, err
	}
	view, err := apm.BuildTraceContext(ctx, rows)
	if err != nil {
		return APMTracePage{}, err
	}
	spans := view.Spans
	if after.SpanID != "" {
		spans = slices.DeleteFunc(slices.Clone(spans), func(item apm.LinkedSpan) bool {
			return item.Start.Before(after.StartedAt) || (item.Start.Equal(after.StartedAt) && item.SpanID <= after.SpanID)
		})
	}
	page := APMTracePage{TraceID: traceID, Spans: spans, Roots: view.Roots, Incomplete: view.Incomplete, Reasons: view.Reasons}
	if len(page.Spans) > uc.limits.Spans {
		last := page.Spans[uc.limits.Spans-1]
		page.Spans = page.Spans[:uc.limits.Spans]
		page.Truncated = true
		page.Incomplete = true
		page.Reasons = appendReason(page.Reasons, apm.ReasonTruncated)
		page.NextCursor = encodeSpanCursor(ownerID, traceID, last.Start, last.SpanID)
	}
	if len(page.Roots) > uc.limits.Spans {
		page.Roots = page.Roots[:uc.limits.Spans]
		page.Truncated = true
		page.Incomplete = true
		page.Reasons = appendReason(page.Reasons, apm.ReasonTruncated)
	}
	if err := ctx.Err(); err != nil {
		return APMTracePage{}, err
	}
	return page, nil
}

// APMMapRequest selects the observed service map of one owner window.
type APMMapRequest struct {
	Range       APMRange
	Namespace   string
	Environment string
}

// Map returns the observed service map of one owner.
func (uc *APMQuery) Map(ctx context.Context, ownerID string, req APMMapRequest) (apm.ServiceMap, error) {
	if err := validateRange(ownerID, req.Range); err != nil {
		return apm.ServiceMap{}, err
	}
	for _, text := range []string{req.Namespace, req.Environment} {
		if !validText(text) {
			return apm.ServiceMap{}, ErrAPMInvalid
		}
	}
	ctx, done, err := uc.begin(ctx, ownerID)
	if err != nil {
		return apm.ServiceMap{}, err
	}
	defer done()

	var spans []apm.Span
	scanned := 0
	err = uc.store.ScanTraceSpans(ctx, ownerID, ports.TraceScanFilter{
		From: req.Range.From, To: req.Range.To, AnyService: true,
	}, func(span apm.Span) error {
		if scanned++; scanned > uc.limits.MaxPoints {
			return ErrAPMTooBroad
		}
		if req.Namespace != "" && span.Service.Namespace != req.Namespace {
			return nil
		}
		if req.Environment != "" && span.Service.Environment != req.Environment {
			return nil
		}
		spans = append(spans, span)
		return nil
	})
	if err != nil {
		return apm.ServiceMap{}, fmt.Errorf("scan service map: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return apm.ServiceMap{}, err
	}
	out, err := apm.BuildServiceMapContext(ctx, spans, uc.limits.Nodes, uc.limits.Edges)
	if err != nil {
		return apm.ServiceMap{}, err
	}
	if err := ctx.Err(); err != nil {
		return apm.ServiceMap{}, err
	}
	return out, nil
}

func traceMatches(ctx context.Context, spans []apm.Span, req APMTraceSearch) (bool, error) {
	if req.Service.Name != "" || req.Service.Namespace != "" || req.Service.Environment != "" {
		matched := false
		for _, span := range spans {
			if (req.Service.Name == "" || span.Service.Name == req.Service.Name) &&
				(req.Service.Namespace == "" || span.Service.Namespace == req.Service.Namespace) &&
				(req.Service.Environment == "" || span.Service.Environment == req.Service.Environment) {
				matched = true
				break
			}
		}
		if !matched {
			return false, nil
		}
	}
	summary, err := apm.SummarizeTraceContext(ctx, spans)
	if err != nil {
		return false, err
	}
	if req.Status != "" && summary.Status != req.Status {
		return false, nil
	}
	if req.MinDuration != nil && (summary.Duration.Value == nil || *summary.Duration.Value < *req.MinDuration) {
		return false, nil
	}
	return true, nil
}

func appendReason(reasons []string, reason string) []string {
	if slices.Contains(reasons, reason) {
		return reasons
	}
	reasons = append(reasons, reason)
	slices.Sort(reasons)
	return reasons
}

type traceCursor struct {
	Owner string `json:"o"`
	At    string `json:"t"`
	ID    string `json:"i"`
	Span  string `json:"s,omitempty"`
}

type decodedCursor struct {
	StartedAt time.Time
	TraceID   string
	SpanID    string
}

func encodeTraceCursor(ownerID string, at time.Time, traceID string) string {
	return encodeCursorValue(traceCursor{Owner: ownerTag(ownerID), At: at.UTC().Format(time.RFC3339Nano), ID: traceID})
}

func encodeSpanCursor(ownerID, traceID string, at time.Time, spanID string) string {
	return encodeCursorValue(traceCursor{Owner: ownerTag(ownerID), At: at.UTC().Format(time.RFC3339Nano), ID: traceID, Span: spanID})
}

func encodeCursorValue(cursor traceCursor) string {
	raw, err := json.Marshal(cursor)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeTraceCursor(ownerID, cursor string) (decodedCursor, error) {
	got, err := decodeCursorValue(ownerID, cursor)
	if err != nil {
		return decodedCursor{}, err
	}
	if cursor != "" && got.SpanID != "" {
		return decodedCursor{}, ErrAPMInvalid
	}
	return got, nil
}

func decodeSpanCursor(ownerID, traceID, cursor string) (decodedCursor, error) {
	got, err := decodeCursorValue(ownerID, cursor)
	if err != nil {
		return decodedCursor{}, err
	}
	if cursor != "" && (got.TraceID != traceID || got.SpanID == "") {
		return decodedCursor{}, ErrAPMInvalid
	}
	return got, nil
}

func decodeCursorValue(ownerID, cursor string) (decodedCursor, error) {
	if cursor == "" {
		return decodedCursor{}, nil
	}
	if len(cursor) > apmMaxCursor {
		return decodedCursor{}, ErrAPMInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return decodedCursor{}, ErrAPMInvalid
	}
	var c traceCursor
	if err := json.Unmarshal(raw, &c); err != nil || c.Owner != ownerTag(ownerID) || c.ID == "" {
		return decodedCursor{}, ErrAPMInvalid
	}
	at, err := time.Parse(time.RFC3339Nano, c.At)
	if err != nil {
		return decodedCursor{}, ErrAPMInvalid
	}
	return decodedCursor{StartedAt: at, TraceID: c.ID, SpanID: c.Span}, nil
}

// begin takes a query slot and applies the deadline.
func (uc *APMQuery) begin(ctx context.Context, ownerID string) (context.Context, func(), error) {
	if !uc.gate.acquire(ownerID) {
		return nil, nil, ErrAPMBusy
	}
	ctx, cancel := context.WithTimeout(ctx, uc.limits.Timeout)
	return ctx, func() {
		cancel()
		uc.gate.release(ownerID)
	}, nil
}

func (uc *APMQuery) filter(r APMRange, services []apm.Service) ports.APMFilter {
	return ports.APMFilter{Services: services, Metrics: apm.DurationMetrics(), From: r.From.Add(-apm.Lookback), To: r.To}
}

func (uc *APMQuery) series(ctx context.Context, ownerID string, r APMRange, services []apm.Service) ([]apm.Series, error) {
	series, err := uc.store.MetricSeries(ctx, ownerID, uc.filter(r, services), uc.limits.MaxSeries+1)
	if err != nil {
		return nil, fmt.Errorf("list apm series: %w", err)
	}
	if len(series) > uc.limits.MaxSeries {
		return nil, ErrAPMTooBroad
	}
	return series, nil
}

// pageSeries lists the series of a page of services. A service over the series
// limit is refused alone; the others are still listed.
func (uc *APMQuery) pageSeries(ctx context.Context, ownerID string, r APMRange,
	services []apm.Service) ([]apm.Series, map[apm.Service]bool, error) {
	series, err := uc.series(ctx, ownerID, r, services)
	if !errors.Is(err, ErrAPMTooBroad) {
		return series, nil, err
	}
	counts, err := uc.store.SeriesCounts(ctx, ownerID, uc.filter(r, services))
	if err != nil {
		return nil, nil, fmt.Errorf("count apm series: %w", err)
	}
	refused := map[apm.Service]bool{}
	included := make([]apm.Service, 0, len(services))
	total := 0
	for _, svc := range services {
		if counts[svc] > uc.limits.MaxSeries {
			refused[svc] = true
			continue
		}
		included = append(included, svc)
		total += counts[svc]
	}
	if len(included) == 0 {
		return nil, refused, nil
	}
	series, err = uc.store.MetricSeries(ctx, ownerID, uc.filter(r, included), total)
	if err != nil {
		return nil, nil, fmt.Errorf("list apm series: %w", err)
	}
	return series, refused, nil
}

func (uc *APMQuery) serviceValues(ctx context.Context, ownerID string, req APMServiceRequest, window apm.Window,
	groupOf func(apm.Series) (string, bool)) (*apm.Accumulator, error) {
	exists, err := uc.store.ServiceExists(ctx, ownerID, req.Service)
	if err != nil {
		return nil, fmt.Errorf("find apm service: %w", err)
	}
	if !exists {
		return nil, ports.ErrNotFound
	}
	services := []apm.Service{req.Service}
	series, err := uc.series(ctx, ownerID, req.Range, services)
	if err != nil {
		return nil, err
	}
	if pointsByService(series)[req.Service] > uc.limits.MaxPoints {
		return nil, ErrAPMTooBroad
	}
	return uc.accumulate(ctx, ownerID, window, services, series, groupOf)
}

func (uc *APMQuery) accumulate(ctx context.Context, ownerID string, window apm.Window, services []apm.Service,
	series []apm.Series, groupOf func(apm.Series) (string, bool)) (*apm.Accumulator, error) {
	acc := apm.NewAccumulator(window, series, groupOf)
	if len(services) > 0 {
		scanned := 0
		err := uc.store.ScanPoints(ctx, ownerID, uc.filter(APMRange{From: window.From, To: window.To}, services), func(p apm.Point) error {
			// Points can arrive between the series query and the scan.
			if scanned++; scanned > uc.limits.MaxPoints {
				return ErrAPMTooBroad
			}
			acc.Add(p)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("scan apm points: %w", err)
		}
	}
	acc.Close()
	return acc, nil
}

// pointsByService counts the points a scan would read; only histograms are scanned.
func pointsByService(series []apm.Series) map[apm.Service]int {
	out := map[apm.Service]int{}
	for _, s := range series {
		if s.Type == apm.TypeHistogram {
			out[s.Service] += s.Points
		}
	}
	return out
}

func serviceKey(s apm.Service) string {
	return s.Namespace + "\x00" + s.Name + "\x00" + s.Environment
}

func requestsOf(s apm.Summary) float64 {
	if s.Requests.Value == nil {
		return -1
	}
	return *s.Requests.Value
}

func validateRange(ownerID string, r APMRange) error {
	length := r.To.Sub(r.From)
	if strings.TrimSpace(ownerID) == "" || r.From.IsZero() || length < apmMinWindow || length > apmMaxWindow ||
		r.From.Year() < 2000 || r.To.Year() > 2200 {
		return ErrAPMInvalid
	}
	return nil
}

func validateService(ownerID string, req APMServiceRequest) error {
	if err := validateRange(ownerID, req.Range); err != nil {
		return err
	}
	if req.Service.Name == "" {
		return ErrAPMInvalid
	}
	for _, text := range []string{req.Service.Name, req.Service.Namespace, req.Service.Environment, req.Method, req.Route} {
		if !validText(text) {
			return ErrAPMInvalid
		}
	}
	return nil
}

func validText(s string) bool {
	return len(s) <= apmMaxText && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

type serviceCursor struct {
	Owner       string `json:"o"`
	Namespace   string `json:"s"`
	Name        string `json:"n"`
	Environment string `json:"e"`
}

func ownerTag(ownerID string) string {
	sum := sha256.Sum256([]byte(ownerID))
	return hex.EncodeToString(sum[:8])
}

// The cursor only carries the last service of a page. Queries are owner scoped
// whatever it says; the tag refuses a cursor issued to another owner.
func encodeCursor(ownerID string, last apm.Service) string {
	raw, err := json.Marshal(serviceCursor{Owner: ownerTag(ownerID), Namespace: last.Namespace, Name: last.Name, Environment: last.Environment})
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(ownerID, cursor string) (apm.Service, error) {
	if cursor == "" {
		return apm.Service{}, nil
	}
	if len(cursor) > apmMaxCursor {
		return apm.Service{}, ErrAPMInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return apm.Service{}, ErrAPMInvalid
	}
	var c serviceCursor
	if err := json.Unmarshal(raw, &c); err != nil || c.Owner != ownerTag(ownerID) {
		return apm.Service{}, ErrAPMInvalid
	}
	return apm.Service{Namespace: c.Namespace, Name: c.Name, Environment: c.Environment}, nil
}
