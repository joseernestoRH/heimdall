package otlp

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonv1 "go.opentelemetry.io/proto/otlp/common/v1"
	logsv1 "go.opentelemetry.io/proto/otlp/logs/v1"
	metricsv1 "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcev1 "go.opentelemetry.io/proto/otlp/resource/v1"
	tracev1 "go.opentelemetry.io/proto/otlp/trace/v1"
)

func stringKV(key, value string) *commonv1.KeyValue {
	return &commonv1.KeyValue{Key: key, Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: value}}}
}

const parityJSON = `{"resourceMetrics":[{"resource":{"attributes":[
 {"key":"service.name","value":{"stringValue":"checkout"}},{"key":"service.namespace","value":{"stringValue":"shop"}},
 {"key":"deployment.environment.name","value":{"stringValue":"dev"}},
 {"key":"process.command_args","value":{"arrayValue":{"values":[{"stringValue":"-Dpassword=hunter2"}]}}}]},
 "scopeMetrics":[{"metrics":[{"name":"http.server.request.duration","unit":"s","histogram":{"aggregationTemporality":"AGGREGATION_TEMPORALITY_CUMULATIVE",
 "dataPoints":[{"startTimeUnixNano":"1766750400000000001","timeUnixNano":"1766750460000000001","count":"3","sum":0.5,
 "explicitBounds":[0.1,1],"bucketCounts":["1","2","0"],
 "exemplars":[{"traceId":"0af7651916cd43dd8448eb211c80319c","spanId":"b7ad6b7169203331","asDouble":0.2}],
 "attributes":[{"key":"http.response.status_code","value":{"intValue":"500"}},{"key":"retry","value":{"boolValue":true}},
 {"key":"ratio","value":{"doubleValue":0.5}},{"key":"size","value":{"intValue":42}}]}]}}]}]}]}`

func parityRequest() *colmetrics.ExportMetricsServiceRequest {
	sum := 0.5
	intKV := func(key string, v int64) *commonv1.KeyValue {
		return &commonv1.KeyValue{Key: key, Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_IntValue{IntValue: v}}}
	}
	return &colmetrics.ExportMetricsServiceRequest{ResourceMetrics: []*metricsv1.ResourceMetrics{{
		Resource: &resourcev1.Resource{Attributes: []*commonv1.KeyValue{
			stringKV("service.name", "checkout"), stringKV("service.namespace", "shop"), stringKV("deployment.environment.name", "dev"),
			stringKV("process.command_args", "-Dpassword=hunter2"),
		}},
		ScopeMetrics: []*metricsv1.ScopeMetrics{{Metrics: []*metricsv1.Metric{{
			Name: "http.server.request.duration", Unit: "s",
			Data: &metricsv1.Metric_Histogram{Histogram: &metricsv1.Histogram{
				AggregationTemporality: metricsv1.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE,
				DataPoints: []*metricsv1.HistogramDataPoint{{
					StartTimeUnixNano: 1766750400000000001, TimeUnixNano: 1766750460000000001, Count: 3, Sum: &sum,
					ExplicitBounds: []float64{0.1, 1}, BucketCounts: []uint64{1, 2, 0},
					Exemplars: []*metricsv1.Exemplar{{
						TraceId: []byte{0x0a, 0xf7, 0x65, 0x19, 0x16, 0xcd, 0x43, 0xdd, 0x84, 0x48, 0xeb, 0x21, 0x1c, 0x80, 0x31, 0x9c},
						SpanId:  []byte{0xb7, 0xad, 0x6b, 0x71, 0x69, 0x20, 0x33, 0x31},
					}},
					Attributes: []*commonv1.KeyValue{
						intKV("http.response.status_code", 500),
						{Key: "retry", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_BoolValue{BoolValue: true}}},
						{Key: "ratio", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_DoubleValue{DoubleValue: 0.5}}},
						intKV("size", 42),
					},
				}},
			}},
		}}}},
	}}}
}

func decodeBoth(t *testing.T, jsonBody string, req *colmetrics.ExportMetricsServiceRequest) (fromJSON, fromProto []ports.Record) {
	t.Helper()
	fromJSON, err := decodeMetrics("application/json", []byte(jsonBody), defaultDecodeLimits())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	fromProto, err = decodeMetrics("application/x-protobuf", raw, defaultDecodeLimits())
	if err != nil {
		t.Fatal(err)
	}
	return fromJSON, fromProto
}

func TestDecodeMetricsJSONAndProtobufAgree(t *testing.T) {
	fromJSON, fromProto := decodeBoth(t, parityJSON, parityRequest())
	if len(fromJSON) != 1 || !reflect.DeepEqual(fromJSON, fromProto) {
		t.Fatalf("json=%#v %#v\nproto=%#v %#v", fromJSON, fromJSON[0].Metric, fromProto, fromProto[0].Metric)
	}
	rec, m := fromJSON[0], fromJSON[0].Metric
	if rec.Attributes["http.response.status_code"] != "500" || rec.Attributes["size"] != "42" ||
		rec.Attributes["retry"] != "true" || rec.Attributes["ratio"] != "0.5" {
		t.Fatalf("attributes=%v", rec.Attributes)
	}
	if _, kept := rec.Attributes["process.command_args"]; kept {
		t.Fatal("process command arguments stored")
	}
	if rec.ServiceNamespace != "shop" || rec.Environment != "dev" || rec.TraceID != "0af7651916cd43dd8448eb211c80319c" || rec.SpanID != "b7ad6b7169203331" {
		t.Fatalf("record=%#v", rec)
	}
	if m.Type != apm.TypeHistogram || m.Temporality != apm.Cumulative || m.Unit != "s" || m.Count != 3 || !m.HasSum || m.Sum != 0.5 ||
		!reflect.DeepEqual(m.Counts, []uint64{1, 2, 0}) || m.State != apm.PointOK || m.StartTime.UnixNano() != 1766750400000000001 ||
		m.SeriesID == "" || m.SourceID == "" || rec.Timestamp.UnixNano() != 1766750460000000001 {
		t.Fatalf("metric=%#v", m)
	}
	// A histogram keeps its sum as the value the existing telemetry API returns.
	if !rec.HasMetricValue || rec.MetricValue != 0.5 {
		t.Fatalf("value=%v", rec.MetricValue)
	}
}

func TestDecodeSeriesIDSeparatesResourceAndPointAttributes(t *testing.T) {
	body := func(resourceEnv, pointEnv string) string {
		return `{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"a"}}` + resourceEnv +
			`]},"scopeMetrics":[{"metrics":[{"name":"m","gauge":{"dataPoints":[{"asInt":"1","timeUnixNano":"1","attributes":[` + pointEnv + `]}]}}]}]}]}`
	}
	const attr = `{"key":"service.instance.id","value":{"stringValue":"i1"}}`
	onResource, err := decodeMetrics("application/json", []byte(body(","+attr, "")), defaultDecodeLimits())
	if err != nil {
		t.Fatal(err)
	}
	onPoint, err := decodeMetrics("application/json", []byte(body("", attr)), defaultDecodeLimits())
	if err != nil {
		t.Fatal(err)
	}
	if onResource[0].Metric.SeriesID == onPoint[0].Metric.SeriesID {
		t.Fatal("a point attribute impersonated a resource attribute")
	}
}

// US1.8: bad histograms are stored marked, never rejected.
func TestDecodeMarksUnusablePoints(t *testing.T) {
	sum := math.NaN()
	histogram := func(p *metricsv1.HistogramDataPoint) *metricsv1.Metric {
		return &metricsv1.Metric{Name: "h", Unit: strings.Repeat("u", 100), Data: &metricsv1.Metric_Histogram{Histogram: &metricsv1.Histogram{DataPoints: []*metricsv1.HistogramDataPoint{p}}}}
	}
	tooMany := make([]float64, apm.MaxBounds+1)
	for i := range tooMany {
		tooMany[i] = float64(i)
	}
	cases := []struct {
		name   string
		metric *metricsv1.Metric
		state  apm.PointState
		value  bool
	}{
		{"count mismatch", histogram(&metricsv1.HistogramDataPoint{TimeUnixNano: 1, Count: 5, ExplicitBounds: []float64{1}, BucketCounts: []uint64{1, 1}}), apm.PointInvalid, true},
		{"nan bound", histogram(&metricsv1.HistogramDataPoint{TimeUnixNano: 1, Count: 2, ExplicitBounds: []float64{math.NaN()}, BucketCounts: []uint64{1, 1}}), apm.PointInvalid, true},
		{"too many bounds", histogram(&metricsv1.HistogramDataPoint{TimeUnixNano: 1, ExplicitBounds: tooMany, BucketCounts: make([]uint64, len(tooMany)+1)}), apm.PointInvalid, true},
		{"nan sum", histogram(&metricsv1.HistogramDataPoint{TimeUnixNano: 1, Sum: &sum}), apm.PointInvalid, false},
		{"no time", histogram(&metricsv1.HistogramDataPoint{}), apm.PointNoValue, true},
		{"no recorded value", histogram(&metricsv1.HistogramDataPoint{TimeUnixNano: 1, Flags: 1}), apm.PointNoValue, true},
		{"infinite gauge", &metricsv1.Metric{Name: "g", Data: &metricsv1.Metric_Gauge{Gauge: &metricsv1.Gauge{DataPoints: []*metricsv1.NumberDataPoint{
			{TimeUnixNano: 1, Value: &metricsv1.NumberDataPoint_AsDouble{AsDouble: math.Inf(1)}}}}}}, apm.PointInvalid, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := recordsFromMetrics([]*metricsv1.ResourceMetrics{{ScopeMetrics: []*metricsv1.ScopeMetrics{{Metrics: []*metricsv1.Metric{tc.metric}}}}}, defaultDecodeLimits())
			if err != nil || len(got) != 1 {
				t.Fatalf("records=%d err=%v", len(got), err)
			}
			m := got[0].Metric
			if m.State != tc.state || got[0].HasMetricValue != tc.value || len(m.Unit) > maxUnitBytes {
				t.Fatalf("state=%s value=%t unit=%d", m.State, got[0].HasMetricValue, len(m.Unit))
			}
			if m.State == apm.PointInvalid && len(m.Bounds) != 0 {
				t.Fatalf("unusable bounds stored: %v", m.Bounds)
			}
			if math.IsNaN(got[0].MetricValue) || math.IsInf(got[0].MetricValue, 0) || math.IsNaN(m.Sum) {
				t.Fatal("non finite number stored")
			}
		})
	}
}

func TestDecodeBudgetCountsTypedFields(t *testing.T) {
	req := parityRequest()
	full, err := recordsFromMetrics(req.ResourceMetrics, defaultDecodeLimits())
	if err != nil {
		t.Fatal(err)
	}
	untyped := full[0]
	untyped.Metric = nil
	limits := decodeLimits{maxRecords: 10, maxBytes: recordBytes(untyped)}
	if _, err := recordsFromMetrics(req.ResourceMetrics, limits); err == nil {
		t.Fatal("typed fields are not counted in the batch budget")
	}
}

func TestDecodeJSONRejectsTrailingData(t *testing.T) {
	for _, body := range []string{`{}{}`, `{"resourceMetrics":[]} x`} {
		if _, err := decodeMetrics("application/json", []byte(body), defaultDecodeLimits()); err == nil {
			t.Fatalf("accepted %q", body)
		}
		if _, err := decodeTraces("application/json", []byte(body), defaultDecodeLimits()); err == nil {
			t.Fatalf("accepted traces %q", body)
		}
	}
}

// The decoder before T014 accepted these; one odd field must not lose the batch.
func TestDecodeMetricJSONKeepsAcceptingLooseInput(t *testing.T) {
	wrap := func(metric string) string {
		return `{"resourceMetrics":[{"resource":{"attributes":[null,{"key":"service.name","value":{"stringValue":"a"}},{"key":"n","value":{"stringValue":5}}]},` +
			`"scopeMetrics":[null,{"metrics":[` + metric + `]}]}]}`
	}
	cases := map[string]struct {
		metric  string
		records int
		value   float64
	}{
		"null double":     {`{"name":"m","gauge":{"dataPoints":[{"asDouble":null,"asInt":"5","timeUnixNano":"1"}]}}`, 1, 5},
		"decimal count":   {`{"name":"m","histogram":{"dataPoints":[{"count":3.0,"sum":2,"timeUnixNano":"1"}]}}`, 1, 2},
		"null point":      {`{"name":"m","gauge":{"dataPoints":[null,{"asInt":"3","timeUnixNano":"1"}]}}`, 1, 3},
		"empty time":      {`{"name":"m","gauge":{"dataPoints":[{"asInt":"3","timeUnixNano":""}]}}`, 1, 3},
		"both values":     {`{"name":"m","gauge":{"dataPoints":[{"asDouble":1.5,"asInt":"3","timeUnixNano":"1","attributes":[null]}]}}`, 1, 1.5},
		"two kinds":       {`{"name":"m","gauge":{"dataPoints":[{"asInt":1}]},"sum":{"aggregationTemporality":"bogus","isMonotonic":"yes","dataPoints":[{"asDouble":"2"}]}}`, 2, 1},
		"bad numbers":     {`{"name":"m","histogram":{"dataPoints":[{"count":"x","sum":"y","timeUnixNano":"z","explicitBounds":["q"],"bucketCounts":[1]}]}}`, 1, 0},
		"wrong container": {`{"name":5,"gauge":{"dataPoints":{}}},{"name":"m","gauge":{"dataPoints":[{"asInt":"4"}]}}`, 1, 4},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := decodeMetrics("application/json", []byte(wrap(tc.metric)), defaultDecodeLimits())
			if err != nil || len(got) != tc.records || got[0].MetricValue != tc.value || got[0].Attributes["n"] != "5" {
				t.Fatalf("records=%#v err=%v", got, err)
			}
		})
	}
}

// Spans and logs keep identifiers as written, so metric exemplars must too.
func TestDecodeMetricJSONKeepsExemplarIdentifiersAsWritten(t *testing.T) {
	const body = `{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"name":"m","gauge":{"dataPoints":[
	{"asInt":"1","exemplars":[{"spanId":"x"},{"traceId":"4BF92F3577B34DA6A3CE929D0E0E4736","spanId":"00F067AA0BA902B7"}]},
	{"asInt":"2","exemplars":[{"traceId":"not-hex"}]},{"asInt":"3"}]}}]}]}]}`
	got, err := decodeMetrics("application/json", []byte(body), defaultDecodeLimits())
	if err != nil || len(got) != 3 {
		t.Fatalf("records=%d err=%v", len(got), err)
	}
	want := [][2]string{{"4BF92F3577B34DA6A3CE929D0E0E4736", "00F067AA0BA902B7"}, {"not-hex", ""}, {"", ""}}
	for i, w := range want {
		if got[i].TraceID != w[0] || got[i].SpanID != w[1] {
			t.Fatalf("record %d ids=%q %q", i, got[i].TraceID, got[i].SpanID)
		}
	}
}

func TestDecodeSeriesIdentityIsStable(t *testing.T) {
	body := func(unit string) string {
		return `{"resourceMetrics":[{"resource":{"attributes":[{"key":"host.ip","value":{"arrayValue":{"values":[{"stringValue":"10.0.0.1"},{"stringValue":"a  b"}]}}}]},` +
			`"scopeMetrics":[{"metrics":[{"name":"m","unit":"` + unit + `","gauge":{"dataPoints":[{"asInt":"1","timeUnixNano":"1"}]}}]}]}]}`
	}
	decode := func(unit string) ports.Record {
		got, err := decodeMetrics("application/json", []byte(body(unit)), defaultDecodeLimits())
		if err != nil || len(got) != 1 {
			t.Fatalf("records=%d err=%v", len(got), err)
		}
		return got[0]
	}
	seconds := decode("s")
	if want := `{"arrayValue":{"values":[{"stringValue":"10.0.0.1"},{"stringValue":"a  b"}]}}`; seconds.Attributes["host.ip"] != want {
		t.Fatalf("array attribute=%q", seconds.Attributes["host.ip"])
	}
	if seconds.Metric.SeriesID == decode("ms").Metric.SeriesID {
		t.Fatal("a unit change must start another series")
	}
}

func TestDecodeMetricJSONNumberForms(t *testing.T) {
	const body = `{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"name":"h","histogram":{"dataPoints":[{"count":3.0,"timeUnixNano":"1"}]}},
	{"name":"g","gauge":{"dataPoints":[{"asDouble":"1e400","timeUnixNano":"1"}]}}]}]}]}`
	got, err := decodeMetrics("application/json", []byte(body), defaultDecodeLimits())
	if err != nil || len(got) != 2 {
		t.Fatalf("records=%d err=%v", len(got), err)
	}
	if got[0].Metric.Count != 3 || got[1].HasMetricValue || got[1].Metric.State != apm.PointInvalid {
		t.Fatalf("histogram=%#v gauge=%#v", got[0].Metric, got[1].Metric)
	}
}

func TestDecodeSpansKeepTimingInBothEncodings(t *testing.T) {
	const body = `{"resourceSpans":[{"scopeSpans":[{"spans":[{"traceId":"0af7651916cd43dd8448eb211c80319c","spanId":"b7ad6b7169203331","parentSpanId":"00f067aa0ba902b7",
	"name":"GET /a","kind":"SPAN_KIND_SERVER","status":{"code":2,"message":"token=hunter2"},"startTimeUnixNano":"1766750400000000000","endTimeUnixNano":"1766750401500000000"}]}]}]}`
	id := func(s string) []byte {
		raw, err := hex.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	req := &coltrace.ExportTraceServiceRequest{ResourceSpans: []*tracev1.ResourceSpans{{ScopeSpans: []*tracev1.ScopeSpans{{Spans: []*tracev1.Span{{
		TraceId: id("0af7651916cd43dd8448eb211c80319c"), SpanId: id("b7ad6b7169203331"), ParentSpanId: id("00f067aa0ba902b7"),
		Name: "GET /a", Kind: tracev1.Span_SPAN_KIND_SERVER,
		Status:            &tracev1.Status{Code: tracev1.Status_STATUS_CODE_ERROR, Message: "token=hunter2"},
		StartTimeUnixNano: 1766750400000000000, EndTimeUnixNano: 1766750401500000000,
	}}}}}}}
	raw, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	for name, input := range map[string]struct {
		contentType string
		body        []byte
	}{"json": {"application/json", []byte(body)}, "protobuf": {"application/x-protobuf", raw}} {
		got, err := decodeTraces(input.contentType, input.body, defaultDecodeLimits())
		if err != nil || len(got) != 1 {
			t.Fatalf("%s records=%d err=%v", name, len(got), err)
		}
		span := got[0].Span
		if span.Kind != apm.KindServer || span.Status != apm.SpanError || span.ParentID != "00f067aa0ba902b7" ||
			span.End.Sub(got[0].Timestamp).Seconds() != 1.5 {
			t.Fatalf("%s span=%#v", name, span)
		}
		if strings.Contains(fmt.Sprintf("%#v %#v", got[0], *span), "hunter2") {
			t.Fatalf("%s stored the status message", name)
		}
	}

	loose := `{"resourceSpans":[{"scopeSpans":[{"spans":[{"name":"x","kind":"bogus","status":5,"endTimeUnixNano":"1766750401500000000","parentSpanId":"` + strings.Repeat("a", 40) + `"}]}]}]}`
	got, err := decodeTraces("application/json", []byte(loose), defaultDecodeLimits())
	if err != nil || len(got) != 1 {
		t.Fatalf("records=%d err=%v", len(got), err)
	}
	if s := got[0].Span; s.Kind != "" || s.Status != apm.SpanUnset || !s.End.IsZero() || s.ParentID != "" {
		t.Fatalf("loose span=%#v", s)
	}
}

func TestSpanDataIgnoresAnEndPastTheStorableRange(t *testing.T) {
	if got := spanData(1, 1<<63, 2, 0, ""); !got.End.IsZero() {
		t.Fatalf("end=%v", got.End)
	}
}

func TestDecodeSpansKeepExceptionEventsInBothEncodings(t *testing.T) {
	event := `{"name":"exception","attributes":[{"key":"exception.type","value":{"stringValue":"E"}},
	{"key":"exception.message","value":{"stringValue":"boom"}},{"key":"exception.stacktrace","value":{"stringValue":"at"}}]}`
	body := `{"resourceSpans":[{"scopeSpans":[{"spans":[{"name":"a","events":[{"name":"log"},` +
		strings.Repeat(event+",", 16) + event + `]}]}]}]}`

	kv := func(k, v string) *commonv1.KeyValue {
		return &commonv1.KeyValue{Key: k, Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: v}}}
	}
	events := []*tracev1.Span_Event{{Name: "log"}}
	for range 17 {
		events = append(events, &tracev1.Span_Event{Name: "exception",
			Attributes: []*commonv1.KeyValue{kv("exception.type", "E"), kv("exception.message", "boom"), kv("exception.stacktrace", "at")}})
	}
	raw, err := proto.Marshal(&coltrace.ExportTraceServiceRequest{ResourceSpans: []*tracev1.ResourceSpans{{
		ScopeSpans: []*tracev1.ScopeSpans{{Spans: []*tracev1.Span{{Name: "a", Events: events}}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	for name, input := range map[string]struct {
		contentType string
		body        []byte
	}{"json": {"application/json", []byte(body)}, "protobuf": {"application/x-protobuf", raw}} {
		got, err := decodeTraces(input.contentType, input.body, defaultDecodeLimits())
		if err != nil || len(got) != 1 {
			t.Fatalf("%s records=%d err=%v", name, len(got), err)
		}
		list := got[0].Span.Exceptions
		if len(list) != 16 || list[0] != (apm.Exception{Type: "E", Message: "boom", Stack: "at"}) {
			t.Fatalf("%s exceptions=%#v", name, list)
		}
	}
}

func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// NFR-007: a batch over the record limit is refused before its points are
// expanded, and neither are entries without points or repeated keys.
func TestDecodeMetricsRefusalCostsLittleMoreThanParsing(t *testing.T) {
	const n = 100_000
	list := strings.TrimSuffix(strings.Repeat("{},", n), ",")
	field := func(num protowire.Number, b []byte) []byte {
		return protowire.AppendBytes(protowire.AppendTag(nil, num, protowire.BytesType), b)
	}
	var points []byte
	for range n {
		points = append(points, field(1, nil)...) // Gauge.data_points
	}
	cases := []struct {
		name, contentType string
		body              []byte
		want              error
	}{
		{"json points", "application/json", []byte(`{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"name":"m","gauge":{"dataPoints":[` + list + `]}}]}]}]}`), errTooManyRecords},
		{"protobuf points", "application/x-protobuf", field(1, field(2, field(2, field(5, points)))), errTooManyRecords},
		{"json empty resources", "application/json", []byte(`{"resourceMetrics":[` + list + `]}`), nil},
		{"json empty scopes", "application/json", []byte(`{"resourceMetrics":[{"scopeMetrics":[` + list + `]}]}`), nil},
		{"json repeated attributes", "application/json", []byte(`{"resourceMetrics":[{"resource":{"attributes":[` + list + `]}}]}`), nil},
		{"json empty metrics", "application/json", []byte(`{"resourceMetrics":[{"scopeMetrics":[{"metrics":[` + list + `]}]}]}`), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parsed := allocated(func() {
				var err error
				if isJSON(tc.contentType) {
					_, err = decodeEnvelope(tc.body)
				} else {
					err = proto.Unmarshal(tc.body, &colmetrics.ExportMetricsServiceRequest{})
				}
				if err != nil {
					t.Fatal(err)
				}
			})
			decoded := allocated(func() {
				got, err := decodeMetrics(tc.contentType, tc.body, defaultDecodeLimits())
				if !errors.Is(err, tc.want) || len(got) != 0 {
					t.Fatalf("records=%d err=%v", len(got), err)
				}
			})
			if decoded > parsed+parsed/2 {
				t.Fatalf("decoding allocated %d bytes, parsing %d", decoded, parsed)
			}
		})
	}
}

func TestDecodeLogsCopiesSeverity(t *testing.T) {
	jsonBody := []byte(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeLogs":[{"logRecords":[{"timeUnixNano":"1766750400000000000","severityText":"ERROR","severityNumber":17,"body":{"stringValue":"failed"}}]}]}]}`)
	got, err := decodeLogs("application/json", jsonBody, defaultDecodeLimits())
	if err != nil || len(got) != 1 || got[0].SeverityText != "ERROR" || got[0].SeverityNumber != 17 {
		t.Fatalf("json logs=%#v err=%v", got, err)
	}
	req := &collogs.ExportLogsServiceRequest{ResourceLogs: []*logsv1.ResourceLogs{{
		Resource: &resourcev1.Resource{Attributes: []*commonv1.KeyValue{stringKV("service.name", "checkout")}},
		ScopeLogs: []*logsv1.ScopeLogs{{LogRecords: []*logsv1.LogRecord{{
			TimeUnixNano: 1766750400000000000, SeverityText: "WARN", SeverityNumber: logsv1.SeverityNumber_SEVERITY_NUMBER_WARN, Body: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "slow"}},
		}}}},
	}}}
	raw, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	got, err = decodeLogs("application/x-protobuf", raw, defaultDecodeLimits())
	if err != nil || len(got) != 1 || got[0].SeverityText != "WARN" || got[0].SeverityNumber != 13 {
		t.Fatalf("protobuf logs=%#v err=%v", got, err)
	}
}
