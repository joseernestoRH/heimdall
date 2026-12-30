package http

import (
	"context"
	"errors"
	stdhttp "net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
)

type apmValueResponse struct {
	Status  string   `json:"status"`
	Value   *float64 `json:"value"`
	Reason  string   `json:"reason"`
	AtLeast bool     `json:"atLeast"`
}

type apmSummaryResponse struct {
	Requests   apmValueResponse `json:"requests"`
	Errors     apmValueResponse `json:"errors"`
	Rate       apmValueResponse `json:"rate"`
	ErrorRatio apmValueResponse `json:"errorRatio"`
	P50        apmValueResponse `json:"p50"`
	P95        apmValueResponse `json:"p95"`
	P99        apmValueResponse `json:"p99"`
}

type apmServiceResponse struct {
	Namespace   string `json:"namespace"`
	Name        string `json:"name"`
	Environment string `json:"environment"`
}

type apmEnvelope struct {
	From         string `json:"from"`
	To           string `json:"to"`
	LastSampleAt string `json:"lastSampleAt,omitempty"`
}

type apmServiceItemResponse struct {
	apmServiceResponse
	Summary apmSummaryResponse `json:"summary"`
}

type apmServicesResponse struct {
	apmEnvelope
	UnidentifiedRecords int                      `json:"unidentifiedRecords"`
	Items               []apmServiceItemResponse `json:"items"`
	NextCursor          string                   `json:"nextCursor,omitempty"`
}

type apmEndpointResponse struct {
	Protocol string             `json:"protocol"`
	Method   string             `json:"method"`
	Route    string             `json:"route"`
	Summary  apmSummaryResponse `json:"summary"`
}

type apmEndpointsResponse struct {
	apmEnvelope
	Service   apmServiceResponse    `json:"service"`
	Items     []apmEndpointResponse `json:"items"`
	Truncated bool                  `json:"truncated"`
}

type apmStepResponse struct {
	At         string           `json:"at"`
	Rate       apmValueResponse `json:"rate"`
	ErrorRatio apmValueResponse `json:"errorRatio"`
	P95        apmValueResponse `json:"p95"`
}

type apmREDResponse struct {
	apmEnvelope
	Service apmServiceResponse `json:"service"`
	Summary apmSummaryResponse `json:"summary"`
	Series  []apmStepResponse  `json:"series"`
}

func (s *Server) handleAPMServices(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.handleAPM(w, r, func(ctx context.Context, owner string, query url.Values, span usecases.APMRange) (any, error) {
		result, err := s.apm.Services(ctx, owner, usecases.APMServicesRequest{Range: span, Cursor: query.Get("cursor")})
		if err != nil {
			return nil, err
		}
		out := apmServicesResponse{apmEnvelope: envelope(span, result.LastSample), UnidentifiedRecords: result.UnidentifiedRecords, Items: []apmServiceItemResponse{}, NextCursor: result.NextCursor}
		for _, item := range result.Items {
			out.Items = append(out.Items, apmServiceItemResponse{apmServiceResponse: toAPMService(item.Service), Summary: toAPMSummary(item.Summary)})
		}
		return out, nil
	})
}

func (s *Server) handleAPMEndpoints(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.handleAPM(w, r, func(ctx context.Context, owner string, query url.Values, span usecases.APMRange) (any, error) {
		req, err := serviceRequest(query, span)
		if err != nil {
			return nil, err
		}
		result, err := s.apm.Endpoints(ctx, owner, req)
		if err != nil {
			return nil, err
		}
		out := apmEndpointsResponse{apmEnvelope: envelope(span, result.LastSample), Service: toAPMService(req.Service),
			Items: []apmEndpointResponse{}, Truncated: result.Truncated}
		for _, item := range result.Items {
			out.Items = append(out.Items, apmEndpointResponse{Protocol: item.Endpoint.Protocol, Method: item.Endpoint.Method,
				Route: item.Endpoint.Route, Summary: toAPMSummary(item.Summary)})
		}
		return out, nil
	})
}

func (s *Server) handleAPMRED(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.handleAPM(w, r, func(ctx context.Context, owner string, query url.Values, span usecases.APMRange) (any, error) {
		req, err := serviceRequest(query, span)
		if err != nil {
			return nil, err
		}
		result, err := s.apm.RED(ctx, owner, req)
		if err != nil {
			return nil, err
		}
		out := apmREDResponse{apmEnvelope: envelope(span, result.LastSample), Service: toAPMService(req.Service),
			Summary: toAPMSummary(result.Summary), Series: []apmStepResponse{}}
		for _, step := range result.Series {
			out.Series = append(out.Series, apmStepResponse{At: formatTime(step.At), Rate: toAPMValue(step.Rate),
				ErrorRatio: toAPMValue(step.ErrorRatio), P95: toAPMValue(step.P95)})
		}
		return out, nil
	})
}

type apmSampleResponse struct {
	TraceID   string           `json:"traceId"`
	SpanID    string           `json:"spanId"`
	Name      string           `json:"name"`
	Status    string           `json:"status"`
	StartedAt string           `json:"startedAt"`
	Duration  apmValueResponse `json:"duration"`
}

type apmSamplesResponse struct {
	apmEnvelope
	Service apmServiceResponse  `json:"service"`
	Items   []apmSampleResponse `json:"items"`
}

type apmSpanResponse struct {
	SpanID        string           `json:"spanId"`
	ParentSpanID  string           `json:"parentSpanId"`
	Service       string           `json:"service"`
	Namespace     string           `json:"namespace"`
	Environment   string           `json:"environment"`
	Name          string           `json:"name"`
	Kind          string           `json:"kind"`
	Status        string           `json:"status"`
	StartedAt     string           `json:"startedAt"`
	Duration      apmValueResponse `json:"duration"`
	ParentStatus  string           `json:"parentStatus"`
	Depth         int              `json:"depth"`
	ClockSkew     bool             `json:"clockSkew"`
	PeerService   string           `json:"peerService,omitempty"`
	ServerAddress string           `json:"serverAddress,omitempty"`
}

type apmTraceResponse struct {
	TraceID    string            `json:"traceId"`
	Spans      []apmSpanResponse `json:"spans"`
	Truncated  bool              `json:"truncated"`
	Roots      []string          `json:"roots"`
	Incomplete bool              `json:"incomplete"`
	Reasons    []string          `json:"reasons"`
	Coverage   string            `json:"coverage"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

type apmTraceHitResponse struct {
	TraceID      string           `json:"traceId"`
	StartedAt    string           `json:"startedAt"`
	Duration     apmValueResponse `json:"duration"`
	Status       string           `json:"status"`
	SpanCount    int              `json:"spanCount"`
	ServiceCount int              `json:"serviceCount"`
	Incomplete   bool             `json:"incomplete"`
}

type apmTraceSearchResponse struct {
	apmEnvelope
	Coverage   string                `json:"coverage"`
	Items      []apmTraceHitResponse `json:"items"`
	NextCursor string                `json:"nextCursor,omitempty"`
}

func (s *Server) handleAPMTraces(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.handleAPM(w, r, func(ctx context.Context, owner string, query url.Values, span usecases.APMRange) (any, error) {
		req, err := serviceRequest(query, span)
		if err != nil {
			return nil, err
		}
		spans, err := s.apm.Samples(ctx, owner, req)
		if err != nil {
			return nil, err
		}
		out := apmSamplesResponse{apmEnvelope: envelope(span, time.Time{}), Service: toAPMService(req.Service), Items: []apmSampleResponse{}}
		for _, item := range spans {
			out.Items = append(out.Items, apmSampleResponse{TraceID: item.TraceID, SpanID: item.SpanID, Name: item.DisplayName(),
				Status: item.Status, StartedAt: formatTime(item.Start), Duration: toAPMValue(item.Duration())})
		}
		return out, nil
	})
}

type apmRuntimePointResponse struct {
	At    string  `json:"at"`
	Value float64 `json:"value"`
}

type apmRuntimeSeriesResponse struct {
	Name        string                    `json:"name"`
	Unit        string                    `json:"unit"`
	Type        string                    `json:"type"`
	Temporality string                    `json:"temporality"`
	Monotonic   bool                      `json:"monotonic"`
	Instance    string                    `json:"instance"`
	Labels      map[string]string         `json:"labels"`
	ID          string                    `json:"id"`
	Latest      apmRuntimePointResponse   `json:"latest"`
	Minimum     float64                   `json:"min"`
	Maximum     float64                   `json:"max"`
	Points      []apmRuntimePointResponse `json:"points"`
}

type apmRuntimeResponse struct {
	apmEnvelope
	Service   apmServiceResponse         `json:"service"`
	Series    []apmRuntimeSeriesResponse `json:"series"`
	Truncated bool                       `json:"truncated"`
}

type apmExceptionResponse struct {
	Type       string `json:"type"`
	Message    string `json:"message"`
	StackTrace string `json:"stackTrace"`
	Count      int    `json:"count"`
	LastSeenAt string `json:"lastSeenAt"`
	TraceID    string `json:"traceId"`
	SpanID     string `json:"spanId"`
}

type apmExceptionsResponse struct {
	apmEnvelope
	Service   apmServiceResponse     `json:"service"`
	Items     []apmExceptionResponse `json:"items"`
	Truncated bool                   `json:"truncated"`
}

type apmStatementResponse struct {
	System          string           `json:"system"`
	Operation       string           `json:"operation"`
	Statement       string           `json:"statement"`
	Count           int              `json:"count"`
	Errors          int              `json:"errors"`
	AverageDuration apmValueResponse `json:"averageDuration"`
	MaxDuration     apmValueResponse `json:"maxDuration"`
	TraceID         string           `json:"traceId"`
	SpanID          string           `json:"spanId"`
}

type apmDatabaseResponse struct {
	apmEnvelope
	Service   apmServiceResponse     `json:"service"`
	Items     []apmStatementResponse `json:"items"`
	Truncated bool                   `json:"truncated"`
}

// serviceView parses a service selection and runs one view of it.
func (s *Server) serviceView(w stdhttp.ResponseWriter, r *stdhttp.Request,
	view func(context.Context, string, usecases.APMServiceRequest) (any, error)) {
	s.handleAPM(w, r, func(ctx context.Context, owner string, query url.Values, span usecases.APMRange) (any, error) {
		req, err := serviceRequest(query, span)
		if err != nil {
			return nil, err
		}
		return view(ctx, owner, req)
	})
}

func (s *Server) handleAPMRuntime(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.serviceView(w, r, func(ctx context.Context, owner string, req usecases.APMServiceRequest) (any, error) {
		series, truncated, err := s.apm.Runtime(ctx, owner, req)
		if err != nil {
			return nil, err
		}
		out := apmRuntimeResponse{apmEnvelope: envelope(req.Range, time.Time{}), Service: toAPMService(req.Service),
			Series: []apmRuntimeSeriesResponse{}, Truncated: truncated}
		for _, item := range series {
			entry := apmRuntimeSeriesResponse{Name: item.Name, Unit: item.Unit, Type: item.Type, Temporality: string(item.Temporality),
				Monotonic: item.Monotonic, Instance: item.Instance, Labels: item.Labels, Points: []apmRuntimePointResponse{},
				ID: item.ID, Latest: apmRuntimePointResponse{At: formatTime(item.Latest.At), Value: item.Latest.Value},
				Minimum: item.Minimum, Maximum: item.Maximum}
			for _, sample := range item.Samples {
				entry.Points = append(entry.Points, apmRuntimePointResponse{At: formatTime(sample.At), Value: sample.Value})
			}
			out.Series = append(out.Series, entry)
		}
		return out, nil
	})
}

func (s *Server) handleAPMExceptions(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.serviceView(w, r, func(ctx context.Context, owner string, req usecases.APMServiceRequest) (any, error) {
		groups, truncated, err := s.apm.Exceptions(ctx, owner, req)
		if err != nil {
			return nil, err
		}
		out := apmExceptionsResponse{apmEnvelope: envelope(req.Range, time.Time{}), Service: toAPMService(req.Service),
			Items: []apmExceptionResponse{}, Truncated: truncated}
		for _, g := range groups {
			out.Items = append(out.Items, apmExceptionResponse{Type: g.Type, Message: g.Message, StackTrace: g.Stack,
				Count: g.Count, LastSeenAt: formatTime(g.LastSeen), TraceID: g.TraceID, SpanID: g.SpanID})
		}
		return out, nil
	})
}

func (s *Server) handleAPMDatabase(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.serviceView(w, r, func(ctx context.Context, owner string, req usecases.APMServiceRequest) (any, error) {
		groups, truncated, err := s.apm.Database(ctx, owner, req)
		if err != nil {
			return nil, err
		}
		out := apmDatabaseResponse{apmEnvelope: envelope(req.Range, time.Time{}), Service: toAPMService(req.Service),
			Items: []apmStatementResponse{}, Truncated: truncated}
		for _, g := range groups {
			out.Items = append(out.Items, apmStatementResponse{System: g.System, Operation: g.Operation, Statement: g.Statement,
				Count: g.Count, Errors: g.Errors, AverageDuration: toAPMValue(g.Average), MaxDuration: toAPMValue(g.Maximum),
				TraceID: g.TraceID, SpanID: g.SpanID})
		}
		return out, nil
	})
}

type apmMapEdgeResponse struct {
	From         apmServiceResponse `json:"from"`
	To           apmServiceResponse `json:"to"`
	Observations int                `json:"observations"`
}

type apmMapResponse struct {
	apmEnvelope
	Coverage   string               `json:"coverage"`
	Nodes      []apmServiceResponse `json:"nodes"`
	Edges      []apmMapEdgeResponse `json:"edges"`
	Truncated  bool                 `json:"truncated"`
	Incomplete bool                 `json:"incomplete"`
}

// handleAPMServiceMap returns the observed service map of one owner window.
func (s *Server) handleAPMServiceMap(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.handleAPM(w, r, func(ctx context.Context, owner string, query url.Values, span usecases.APMRange) (any, error) {
		result, err := s.apm.Map(ctx, owner, usecases.APMMapRequest{
			Range: span, Namespace: query.Get("namespace"), Environment: query.Get("environment"),
		})
		if err != nil {
			return nil, err
		}
		out := apmMapResponse{apmEnvelope: envelope(span, time.Time{}), Coverage: result.Coverage,
			Nodes: []apmServiceResponse{}, Edges: []apmMapEdgeResponse{}, Truncated: result.Truncated, Incomplete: result.Incomplete}
		for _, node := range result.Nodes {
			out.Nodes = append(out.Nodes, toAPMService(node.Service))
		}
		for _, edge := range result.Edges {
			out.Edges = append(out.Edges, apmMapEdgeResponse{From: toAPMService(edge.From), To: toAPMService(edge.To), Observations: edge.Observations})
		}
		return out, nil
	})
}

// handleAPMTraceSearch returns one page of owner traces.
func (s *Server) handleAPMTraceSearch(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.handleAPM(w, r, func(ctx context.Context, owner string, query url.Values, span usecases.APMRange) (any, error) {
		req := usecases.APMTraceSearch{
			Range: span, Status: query.Get("status"), TraceID: query.Get("traceId"), Cursor: query.Get("cursor"),
			Service: apm.Service{Namespace: query.Get("namespace"), Name: query.Get("service"), Environment: query.Get("environment")},
		}
		if raw := query.Get("minDuration"); raw != "" {
			value, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				return nil, usecases.ErrAPMInvalid
			}
			req.MinDuration = &value
		}
		result, err := s.apm.Search(ctx, owner, req)
		if err != nil {
			return nil, err
		}
		out := apmTraceSearchResponse{apmEnvelope: envelope(span, time.Time{}), Coverage: apm.ReasonUnknownCoverage,
			Items: []apmTraceHitResponse{}, NextCursor: result.NextCursor}
		for _, item := range result.Items {
			out.Items = append(out.Items, apmTraceHitResponse{TraceID: item.TraceID, StartedAt: formatTime(item.StartedAt),
				Duration: toAPMValue(item.Duration), Status: item.Status, SpanCount: item.SpanCount,
				ServiceCount: item.ServiceCount, Incomplete: item.Incomplete})
		}
		return out, nil
	})
}

// handleAPMTrace returns one page of spans without the raw attribute map.
func (s *Server) handleAPMTrace(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodGet {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	traceID := r.PathValue("traceId")
	page, err := s.apm.Trace(r.Context(), owner, traceID, r.URL.Query().Get("cursor"))
	if errors.Is(err, ports.ErrNotFound) {
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "trace not found", nil)
		return
	}
	if err != nil {
		writeAPMError(w, err)
		return
	}
	out := apmTraceResponse{TraceID: traceID, Spans: make([]apmSpanResponse, 0, len(page.Spans)), Truncated: page.Truncated,
		Roots: page.Roots, Incomplete: page.Incomplete, Reasons: page.Reasons, Coverage: apm.ReasonUnknownCoverage, NextCursor: page.NextCursor}
	if out.Roots == nil {
		out.Roots = []string{}
	}
	if out.Reasons == nil {
		out.Reasons = []string{}
	}
	for _, span := range page.Spans {
		out.Spans = append(out.Spans, apmSpanResponse{SpanID: span.SpanID, ParentSpanID: span.ParentID, Service: span.Service.Name,
			Namespace: span.Service.Namespace, Environment: span.Service.Environment, Name: span.DisplayName(), Kind: span.Kind,
			Status: span.Status, StartedAt: formatTime(span.Start), Duration: toAPMValue(span.Duration()),
			ParentStatus: span.ParentStatus, Depth: span.Depth, ClockSkew: span.ClockSkew,
			PeerService: span.Attributes["peer.service"], ServerAddress: span.Attributes["server.address"]})
	}
	writeJSONStatus(w, stdhttp.StatusOK, out)
}

// handleAPM takes the owner from authentication only and parses the window.
func (s *Server) handleAPM(w stdhttp.ResponseWriter, r *stdhttp.Request,
	query func(context.Context, string, url.Values, usecases.APMRange) (any, error)) {
	if r.Method != stdhttp.MethodGet {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	values := r.URL.Query()
	from, fromErr := time.Parse(time.RFC3339Nano, values.Get("from"))
	to, toErr := time.Parse(time.RFC3339Nano, values.Get("to"))
	if fromErr != nil || toErr != nil {
		writeAPMError(w, usecases.ErrAPMInvalid)
		return
	}
	body, err := query(r.Context(), owner, values, usecases.APMRange{From: from.UTC(), To: to.UTC()})
	if err != nil {
		writeAPMError(w, err)
		return
	}
	writeJSONStatus(w, stdhttp.StatusOK, body)
}

func serviceRequest(query url.Values, span usecases.APMRange) (usecases.APMServiceRequest, error) {
	req := usecases.APMServiceRequest{
		Range:   span,
		Service: apm.Service{Namespace: query.Get("namespace"), Name: query.Get("service"), Environment: query.Get("environment")},
		Method:  query.Get("method"),
		Route:   query.Get("route"),
		// "method=" means endpoints without a method; no parameter means all.
		NoMethod: query.Has("method") && query.Get("method") == "",
	}
	if raw := query.Get("step"); raw != "" {
		seconds, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || seconds <= 0 {
			return req, usecases.ErrAPMInvalid
		}
		req.Step = time.Duration(seconds) * time.Second
	}
	return req, nil
}

func writeAPMError(w stdhttp.ResponseWriter, err error) {
	switch {
	case errors.Is(err, usecases.ErrAPMInvalid):
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid apm query", nil)
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "service not found", nil)
	case errors.Is(err, usecases.ErrAPMTooBroad):
		writeError(w, stdhttp.StatusUnprocessableEntity, codeQueryTooBroad, "query too broad, narrow the window or selection", nil)
	case errors.Is(err, usecases.ErrAPMBusy):
		writeError(w, stdhttp.StatusTooManyRequests, codeRateLimited, "too many apm queries in flight", nil)
	default:
		writeError(w, stdhttp.StatusServiceUnavailable, codeInternal, "apm query unavailable", nil)
	}
}

func envelope(span usecases.APMRange, lastSample time.Time) apmEnvelope {
	out := apmEnvelope{From: formatTime(span.From), To: formatTime(span.To)}
	if !lastSample.IsZero() {
		out.LastSampleAt = formatTime(lastSample)
	}
	return out
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func toAPMService(s apm.Service) apmServiceResponse {
	return apmServiceResponse{Namespace: s.Namespace, Name: s.Name, Environment: s.Environment}
}

func toAPMValue(v apm.Value) apmValueResponse {
	return apmValueResponse{Status: string(v.Status), Value: v.Value, Reason: v.Reason, AtLeast: v.AtLeast}
}

func toAPMSummary(s apm.Summary) apmSummaryResponse {
	return apmSummaryResponse{
		Requests: toAPMValue(s.Requests), Errors: toAPMValue(s.Errors), Rate: toAPMValue(s.Rate),
		ErrorRatio: toAPMValue(s.ErrorRatio), P50: toAPMValue(s.P50), P95: toAPMValue(s.P95), P99: toAPMValue(s.P99),
	}
}
