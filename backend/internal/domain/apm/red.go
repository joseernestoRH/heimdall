// Package apm computes application performance values from OTLP metric points.
// It has no I/O and no storage or transport dependencies.
package apm

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Status says how far a value can be trusted.
type Status string

const (
	StatusOK      Status = "ok"
	StatusPartial Status = "partial"
	StatusUnknown Status = "unknown"
)

// Reasons explain a partial or unknown value.
const (
	ReasonNoData              = "no_data"
	ReasonNoRequests          = "no_requests"
	ReasonMissingBaseline     = "missing_baseline"
	ReasonIncompatibleBuckets = "incompatible_buckets"
	ReasonUnsupportedType     = "unsupported_type"
	ReasonUnsupportedUnit     = "unsupported_unit"
	ReasonInvalidPoints       = "invalid_points"
	ReasonMissingStatus       = "missing_status"
	ReasonAmbiguousSeries     = "ambiguous_series"
	ReasonQueryTooBroad       = "query_too_broad"
)

// Metric types as stored. An empty type marks a legacy record.
const (
	TypeGauge                = "gauge"
	TypeSum                  = "sum"
	TypeHistogram            = "histogram"
	TypeExponentialHistogram = "exponential_histogram"
	TypeSummary              = "summary"
)

// Temporality of a metric point.
type Temporality string

const (
	Delta      Temporality = "delta"
	Cumulative Temporality = "cumulative"
)

// PointState says whether a stored point can be used.
type PointState string

const (
	PointOK        PointState = "ok"
	PointNoValue   PointState = "no_recorded_value"
	PointInvalid   PointState = "invalid"
	UnmatchedRoute            = "(unmatched)"
)

const (
	protocolHTTP = "http"
	protocolRPC  = "rpc"
)

type durationMetric struct {
	protocol string
	stable   bool
}

// http.server.duration is the pre-stabilization HTTP name still emitted by
// older instrumentation.
var durationMetrics = map[string]durationMetric{
	"http.server.request.duration": {protocolHTTP, true},
	"http.server.duration":         {protocolHTTP, false},
	"rpc.server.call.duration":     {protocolRPC, true},
	"rpc.server.duration":          {protocolRPC, false},
}

// DurationMetrics lists the metric names RED is computed from.
func DurationMetrics() []string {
	return []string{"http.server.request.duration", "http.server.duration", "rpc.server.call.duration", "rpc.server.duration"}
}

// Service identifies a service of one owner. Instances are aggregated.
type Service struct {
	Namespace   string
	Name        string
	Environment string
}

// MaxIdentityBytes bounds each part of a service identity that can be listed
// and queried.
const MaxIdentityBytes = 255

// Endpoint is an HTTP method and route, or an RPC service and method.
type Endpoint struct {
	Protocol string
	Method   string
	Route    string
}

// Series describes one stored metric series inside a queried range.
type Series struct {
	ID         string
	SourceID   string
	Service    Service
	Metric     string
	Type       string
	Unit       string
	Attributes map[string]string
	Points     int
	Latest     time.Time // newest point in the queried range
}

// Point is one stored histogram point.
type Point struct {
	SeriesID    string
	Start       time.Time
	Time        time.Time
	Temporality Temporality
	Count       uint64
	Bounds      []float64
	Counts      []uint64
	State       PointState
}

// Value is a number with its trust level. Value is nil when unknown.
type Value struct {
	Status  Status
	Value   *float64
	Reason  string
	AtLeast bool
}

// Summary is the RED view of a selection over a window.
type Summary struct {
	Requests   Value
	Errors     Value
	Rate       Value
	ErrorRatio Value
	P50        Value
	P95        Value
	P99        Value
}

// UnknownSummary marks every value unknown for one reason.
func UnknownSummary(reason string) Summary {
	v := unknown(reason)
	return Summary{Requests: v, Errors: v, Rate: v, ErrorRatio: v, P50: v, P95: v, P99: v}
}

func unknown(reason string) Value { return Value{Status: StatusUnknown, Reason: reason} }

func known(value float64, reason string) Value {
	if reason != "" {
		return Value{Status: StatusPartial, Value: &value, Reason: reason}
	}
	return Value{Status: StatusOK, Value: &value}
}

// EndpointOf reads the endpoint of a duration series.
func EndpointOf(s Series) Endpoint {
	if durationMetrics[s.Metric].protocol == protocolRPC {
		method, service := s.Attributes["rpc.method"], s.Attributes["rpc.service"]
		if service == "" {
			if i := strings.LastIndex(method, "/"); i >= 0 {
				service, method = method[:i], method[i+1:]
			}
		}
		return Endpoint{Protocol: protocolRPC, Method: method, Route: orUnmatched(service)}
	}
	return Endpoint{
		Protocol: protocolHTTP,
		Method:   firstAttr(s.Attributes, "http.request.method", "http.method"),
		Route:    orUnmatched(s.Attributes["http.route"]),
	}
}

func orUnmatched(route string) string {
	if route == "" {
		return UnmatchedRoute
	}
	return route
}

func firstAttr(attrs map[string]string, keys ...string) string {
	for _, key := range keys {
		if v := attrs[key]; v != "" {
			return v
		}
	}
	return ""
}

type outcome int

const (
	outcomeOK outcome = iota
	outcomeError
	outcomeMissing
)

// Server-side gRPC errors: UNKNOWN, DEADLINE_EXCEEDED, UNIMPLEMENTED, INTERNAL,
// UNAVAILABLE and DATA_LOSS.
var grpcCodes = map[string]outcome{
	"OK": outcomeOK, "CANCELLED": outcomeOK, "UNKNOWN": outcomeError, "INVALID_ARGUMENT": outcomeOK,
	"DEADLINE_EXCEEDED": outcomeError, "NOT_FOUND": outcomeOK, "ALREADY_EXISTS": outcomeOK,
	"PERMISSION_DENIED": outcomeOK, "RESOURCE_EXHAUSTED": outcomeOK, "FAILED_PRECONDITION": outcomeOK,
	"ABORTED": outcomeOK, "OUT_OF_RANGE": outcomeOK, "UNIMPLEMENTED": outcomeError, "INTERNAL": outcomeError,
	"UNAVAILABLE": outcomeError, "DATA_LOSS": outcomeError, "UNAUTHENTICATED": outcomeOK,
}

var grpcNames = []string{
	"OK", "CANCELLED", "UNKNOWN", "INVALID_ARGUMENT", "DEADLINE_EXCEEDED", "NOT_FOUND", "ALREADY_EXISTS",
	"PERMISSION_DENIED", "RESOURCE_EXHAUSTED", "FAILED_PRECONDITION", "ABORTED", "OUT_OF_RANGE",
	"UNIMPLEMENTED", "INTERNAL", "UNAVAILABLE", "DATA_LOSS", "UNAUTHENTICATED",
}

func classify(s Series) outcome {
	if durationMetrics[s.Metric].protocol == protocolRPC {
		// Newest key first: stable since semconv v1.45, pre-stable, legacy.
		code := firstAttr(s.Attributes, "rpc.status_code", "rpc.response.status_code", "rpc.grpc.status_code")
		if n, err := strconv.Atoi(code); err == nil {
			if n < 0 || n >= len(grpcNames) {
				return outcomeMissing
			}
			code = grpcNames[n]
		}
		if result, ok := grpcCodes[code]; ok {
			return result
		}
		return outcomeMissing
	}
	n, err := strconv.Atoi(firstAttr(s.Attributes, "http.response.status_code", "http.status_code"))
	switch {
	case err != nil || n < 100 || n > 599:
		return outcomeMissing
	case n >= 500:
		return outcomeError
	default:
		return outcomeOK
	}
}

// Span kinds and statuses as stored.
const (
	KindInternal = "internal"
	KindServer   = "server"
	KindClient   = "client"
	KindProducer = "producer"
	KindConsumer = "consumer"

	SpanOK    = "ok"
	SpanError = "error"
	SpanUnset = "unset"
)

// HiddenSpanName replaces the name of a span stored before sanitizing, which may
// still hold literals.
const HiddenSpanName = "(name not available)"

// SpanEndpointKeys are the only span attributes APM reads.
func SpanEndpointKeys() []string {
	return []string{"http.request.method", "http.method", "http.route", "rpc.method", "rpc.service"}
}

// Span is one stored span.
type Span struct {
	TraceID    string
	SpanID     string
	ParentID   string
	Service    Service
	Name       string
	Kind       string
	Status     string
	Start      time.Time
	End        time.Time // zero when unknown
	Sanitized  bool
	Attributes map[string]string
	Exceptions []Exception
}

// DisplayName is the name safe to show.
func (s Span) DisplayName() string {
	if !s.Sanitized {
		return HiddenSpanName
	}
	if len(s.Name) <= MaxIdentityBytes {
		return s.Name
	}
	cut := MaxIdentityBytes
	for cut > 0 && !utf8.RuneStart(s.Name[cut]) {
		cut--
	}
	return s.Name[:cut] + "…"
}

// Duration is in seconds, unknown without a consistent end.
func (s Span) Duration() Value {
	switch {
	case s.End.IsZero():
		return unknown(ReasonNoData)
	case s.End.Before(s.Start):
		return unknown(ReasonInvalidPoints)
	default:
		return known(s.End.Sub(s.Start).Seconds(), "")
	}
}

// Endpoint reads the endpoint of a server span, as EndpointOf does for series.
func (s Span) Endpoint() Endpoint {
	metric := "http.server.request.duration"
	if firstAttr(s.Attributes, "rpc.method", "rpc.service") != "" &&
		firstAttr(s.Attributes, "http.route", "http.request.method", "http.method") == "" {
		metric = "rpc.server.call.duration"
	}
	return EndpointOf(Series{Metric: metric, Attributes: s.Attributes})
}

// SampleBefore orders sample spans: failed first, then longest, then newest.
func SampleBefore(a, b Span) bool {
	if failed := a.Status == SpanError; failed != (b.Status == SpanError) {
		return failed
	}
	da, db := a.Duration().Value, b.Duration().Value
	switch {
	case (da == nil) != (db == nil):
		return da != nil
	case da != nil && *da != *db:
		return *da > *db
	case !a.Start.Equal(b.Start):
		return a.Start.After(b.Start)
	default:
		return a.TraceID < b.TraceID || (a.TraceID == b.TraceID && a.SpanID < b.SpanID)
	}
}
