package otlp

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/telemetry"
	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonv1 "go.opentelemetry.io/proto/otlp/common/v1"
	logsv1 "go.opentelemetry.io/proto/otlp/logs/v1"
	metricsv1 "go.opentelemetry.io/proto/otlp/metrics/v1"
	tracev1 "go.opentelemetry.io/proto/otlp/trace/v1"
)

var (
	errTooManyRecords     = errors.New("too many records")
	errNormalizedTooLarge = errors.New("normalized batch too large")
)

type decodeLimits struct {
	maxRecords int
	maxBytes   int
}

type decodeBudget struct {
	limits  decodeLimits
	records int
	bytes   int
}

// allows reports whether a batch of this many records is within the limit.
func (l decodeLimits) allows(records int) bool { return l.maxRecords <= 0 || records <= l.maxRecords }

func (b *decodeBudget) add(rec ports.Record) error {
	b.records++
	if b.limits.maxRecords > 0 && b.records > b.limits.maxRecords {
		return errTooManyRecords
	}
	b.bytes += recordBytes(rec)
	if b.limits.maxBytes > 0 && b.bytes > b.limits.maxBytes {
		return errNormalizedTooLarge
	}
	return nil
}

func recordBytes(rec ports.Record) int {
	n := len(rec.Signal) + len(rec.ServiceName) + len(rec.TraceID) + len(rec.SpanID) + len(rec.Body)
	if rec.HasMetricValue {
		n += 8
	}
	for key, value := range rec.Attributes {
		n += len(key) + len(value)
	}
	return n + rec.Metric.Size()
}

func defaultDecodeLimits() decodeLimits {
	return decodeLimits{maxRecords: 10_000, maxBytes: 4 << 20}
}

func decodeTraces(contentType string, body []byte, limits decodeLimits) ([]ports.Record, error) {
	if isJSON(contentType) {
		return decodeTraceJSON(body, limits)
	}
	var req coltrace.ExportTraceServiceRequest
	if err := proto.Unmarshal(body, &req); err != nil {
		return nil, err
	}
	return recordsFromTraces(req.ResourceSpans, limits)
}

func decodeMetrics(contentType string, body []byte, limits decodeLimits) ([]ports.Record, error) {
	if isJSON(contentType) {
		return decodeMetricJSON(body, limits)
	}
	var req colmetrics.ExportMetricsServiceRequest
	if err := proto.Unmarshal(body, &req); err != nil {
		return nil, err
	}
	return recordsFromMetrics(req.ResourceMetrics, limits)
}

func decodeLogs(contentType string, body []byte, limits decodeLimits) ([]ports.Record, error) {
	if isJSON(contentType) {
		return decodeLogJSON(body, limits)
	}
	var req collogs.ExportLogsServiceRequest
	if err := proto.Unmarshal(body, &req); err != nil {
		return nil, err
	}
	return recordsFromLogs(req.ResourceLogs, limits)
}

func isJSON(contentType string) bool {
	return strings.Contains(strings.ToLower(contentType), "json")
}

func recordsFromTraces(resources []*tracev1.ResourceSpans, limits decodeLimits) ([]ports.Record, error) {
	out := make([]ports.Record, 0)
	budget := decodeBudget{limits: limits}
	for _, rs := range resources {
		attrs := resourceAttrs(rs.GetResource().GetAttributes())
		service := attrs["service.name"]
		for _, ss := range rs.GetScopeSpans() {
			for _, span := range ss.GetSpans() {
				merged := mergeAttrs(attrs, attrMap(span.GetAttributes()))
				rec := ports.Record{
					Signal: "span", ServiceName: service, TraceID: hex.EncodeToString(span.GetTraceId()),
					SpanID: hex.EncodeToString(span.GetSpanId()), Timestamp: unixNano(span.GetStartTimeUnixNano()),
					Attributes: merged, Body: span.GetName(),
					ServiceNamespace: attrs["service.namespace"], Environment: attrs["deployment.environment.name"],
					Span: spanData(span.GetStartTimeUnixNano(), span.GetEndTimeUnixNano(), int(span.GetKind()),
						int(span.GetStatus().GetCode()), hex.EncodeToString(span.GetParentSpanId())),
				}
				for _, event := range span.GetEvents() {
					if event.GetName() == exceptionEvent && len(rec.Span.Exceptions) < telemetry.MaxExceptionsPerSpan {
						rec.Span.Exceptions = append(rec.Span.Exceptions, exception(attrMap(event.GetAttributes())))
					}
				}
				if err := budget.add(rec); err != nil {
					return nil, err
				}
				out = append(out, rec)
			}
		}
	}
	return out, nil
}

const (
	maxParentIDBytes = 32
	exceptionEvent   = "exception"
)

// exception keeps the raw event text; ingest sanitizes and bounds it.
func exception(attrs map[string]string) apm.Exception {
	return apm.Exception{Type: attrs["exception.type"], Message: attrs["exception.message"], Stack: attrs["exception.stacktrace"]}
}

var spanKinds = []string{"", apm.KindInternal, apm.KindServer, apm.KindClient, apm.KindProducer, apm.KindConsumer}

func spanData(startNano, endNano uint64, kind, status int, parentID string) *ports.SpanData {
	data := &ports.SpanData{Status: apm.SpanUnset}
	// Without a start, a substituted time would give a made up duration.
	// A value past int64 nanoseconds would wrap and fail the whole batch.
	if startNano != 0 && endNano != 0 && endNano <= math.MaxInt64 {
		data.End = time.Unix(0, int64(endNano)).UTC()
	}
	if kind > 0 && kind < len(spanKinds) {
		data.Kind = spanKinds[kind]
	}
	switch status {
	case int(tracev1.Status_STATUS_CODE_OK):
		data.Status = apm.SpanOK
	case int(tracev1.Status_STATUS_CODE_ERROR):
		data.Status = apm.SpanError
	}
	if len(parentID) <= maxParentIDBytes {
		data.ParentID = parentID
	}
	return data
}

// jsonEnum accepts an enum as its number or its name.
func jsonEnum(v any, names map[string]int32) int {
	if n, ok := names[str(v)]; ok {
		return int(n)
	}
	n, err := strconv.Atoi(str(v))
	if err != nil {
		return 0
	}
	return n
}

// pointCount is the number of records a metric becomes.
func pointCount(m *metricsv1.Metric) int {
	return len(m.GetGauge().GetDataPoints()) + len(m.GetSum().GetDataPoints()) + len(m.GetHistogram().GetDataPoints()) +
		len(m.GetExponentialHistogram().GetDataPoints()) + len(m.GetSummary().GetDataPoints())
}

func recordsFromMetrics(resources []*metricsv1.ResourceMetrics, limits decodeLimits) ([]ports.Record, error) {
	// Counted before the points are expanded, which costs far more than parsing.
	points := 0
	for _, rm := range resources {
		for _, sm := range rm.GetScopeMetrics() {
			for _, metric := range sm.GetMetrics() {
				points += pointCount(metric)
			}
		}
	}
	if !limits.allows(points) {
		return nil, errTooManyRecords
	}
	out := make([]ports.Record, 0)
	budget := decodeBudget{limits: limits}
	for _, rm := range resources {
		attrs := resourceAttrs(rm.GetResource().GetAttributes())
		service := attrs["service.name"]
		for _, sm := range rm.GetScopeMetrics() {
			for _, metric := range sm.GetMetrics() {
				for _, point := range metricDataPoints(metric) {
					pointAttrs := attrMap(point.attrs)
					traceID, spanID := pointIdentity(point.attrs, point.exemplars)
					if traceID == "" {
						traceID, spanID = attrs["trace.id"], attrs["span.id"]
					}
					data := point.data
					data.Unit = truncate(metric.GetUnit(), maxUnitBytes)
					data.SeriesID = telemetry.SeriesID(service, metric.GetName()+"\x00"+data.Type+"\x00"+data.Unit, telemetry.Redact(attrs), telemetry.Redact(pointAttrs))
					data.SourceID = telemetry.SourceID(telemetry.Redact(attrs))
					rec := ports.Record{
						Signal: "metric", ServiceName: service, Timestamp: unixNano(point.timeUnixNano),
						Attributes: mergeAttrs(attrs, mergeAttrs(pointAttrs, map[string]string{"metric.name": metric.GetName()})),
						Body:       metric.GetName(), TraceID: traceID, SpanID: spanID,
						ServiceNamespace: attrs["service.namespace"], Environment: attrs["deployment.environment.name"],
						Metric: &data,
					}
					if class, ok := infra.Classify(metric.GetName(), attrs, pointAttrs); ok && point.timeUnixNano != 0 {
						rec.Infra = &class
					}
					if finite(point.value) {
						rec.MetricValue, rec.HasMetricValue = point.value, true
					} else {
						data.State = invalidState(data.State)
					}
					// Without a time, a retry cannot be told apart, so it is never counted.
					if point.timeUnixNano == 0 {
						data.State = apm.PointNoValue
					}
					if err := budget.add(rec); err != nil {
						return nil, err
					}
					out = append(out, rec)
				}
			}
		}
	}
	return out, nil
}

func recordsFromLogs(resources []*logsv1.ResourceLogs, limits decodeLimits) ([]ports.Record, error) {
	out := make([]ports.Record, 0)
	budget := decodeBudget{limits: limits}
	for _, rl := range resources {
		attrs := resourceAttrs(rl.GetResource().GetAttributes())
		service := attrs["service.name"]
		for _, sl := range rl.GetScopeLogs() {
			for _, rec := range sl.GetLogRecords() {
				merged := mergeAttrs(attrs, attrMap(rec.GetAttributes()))
				item := ports.Record{
					Signal: "log", ServiceName: service, TraceID: hex.EncodeToString(rec.GetTraceId()),
					SpanID: hex.EncodeToString(rec.GetSpanId()), Timestamp: unixNano(rec.GetTimeUnixNano()),
					Attributes: merged, Body: anyString(rec.GetBody()),
					ServiceNamespace: attrs["service.namespace"], Environment: attrs["deployment.environment.name"],
					SeverityText: rec.GetSeverityText(), SeverityNumber: int32(rec.GetSeverityNumber()),
				}
				if err := budget.add(item); err != nil {
					return nil, err
				}
				out = append(out, item)
			}
		}
	}
	return out, nil
}

const maxUnitBytes = 63

type metricPoint struct {
	attrs        []*commonv1.KeyValue
	exemplars    []*metricsv1.Exemplar
	timeUnixNano uint64
	value        float64
	data         ports.MetricData
}

func metricDataPoints(metric *metricsv1.Metric) []metricPoint {
	out := make([]metricPoint, 0)
	for _, point := range metric.GetGauge().GetDataPoints() {
		out = append(out, metricPoint{attrs: point.GetAttributes(), exemplars: point.GetExemplars(), timeUnixNano: point.GetTimeUnixNano(), value: numberValue(point),
			data: pointData(apm.TypeGauge, point.GetStartTimeUnixNano(), point.GetFlags())})
	}
	for _, point := range metric.GetSum().GetDataPoints() {
		data := pointData(apm.TypeSum, point.GetStartTimeUnixNano(), point.GetFlags())
		data.Temporality = temporality(metric.GetSum().GetAggregationTemporality())
		data.Monotonic = metric.GetSum().GetIsMonotonic()
		out = append(out, metricPoint{attrs: point.GetAttributes(), exemplars: point.GetExemplars(), timeUnixNano: point.GetTimeUnixNano(), value: numberValue(point), data: data})
	}
	for _, point := range metric.GetHistogram().GetDataPoints() {
		data := pointData(apm.TypeHistogram, point.GetStartTimeUnixNano(), point.GetFlags())
		data.Temporality = temporality(metric.GetHistogram().GetAggregationTemporality())
		data.Count = point.GetCount()
		setSum(&data, point.Sum)
		if bounds, counts := point.GetExplicitBounds(), point.GetBucketCounts(); apm.ValidHistogram(point.GetCount(), bounds, counts) {
			data.Bounds, data.Counts = bounds, counts
		} else {
			data.State = invalidState(data.State)
		}
		out = append(out, metricPoint{attrs: point.GetAttributes(), exemplars: point.GetExemplars(), timeUnixNano: point.GetTimeUnixNano(), value: point.GetSum(), data: data})
	}
	for _, point := range metric.GetExponentialHistogram().GetDataPoints() {
		data := pointData(apm.TypeExponentialHistogram, point.GetStartTimeUnixNano(), point.GetFlags())
		data.Temporality = temporality(metric.GetExponentialHistogram().GetAggregationTemporality())
		data.Count = point.GetCount()
		setSum(&data, point.Sum)
		out = append(out, metricPoint{attrs: point.GetAttributes(), exemplars: point.GetExemplars(), timeUnixNano: point.GetTimeUnixNano(), value: point.GetSum(), data: data})
	}
	for _, point := range metric.GetSummary().GetDataPoints() {
		data := pointData(apm.TypeSummary, point.GetStartTimeUnixNano(), point.GetFlags())
		data.Count = point.GetCount()
		sum := point.GetSum()
		setSum(&data, &sum)
		out = append(out, metricPoint{attrs: point.GetAttributes(), timeUnixNano: point.GetTimeUnixNano(), value: sum, data: data})
	}
	return out
}

func pointData(metricType string, startNano uint64, flags uint32) ports.MetricData {
	data := ports.MetricData{Type: metricType, State: apm.PointOK}
	if startNano != 0 {
		data.StartTime = time.Unix(0, int64(startNano)).UTC()
	}
	if flags&uint32(metricsv1.DataPointFlags_DATA_POINT_FLAGS_NO_RECORDED_VALUE_MASK) != 0 {
		data.State = apm.PointNoValue
	}
	return data
}

func setSum(data *ports.MetricData, sum *float64) {
	switch {
	case sum == nil:
	case finite(*sum):
		data.Sum, data.HasSum = *sum, true
	default:
		data.State = invalidState(data.State)
	}
}

func invalidState(current apm.PointState) apm.PointState {
	if current == apm.PointNoValue {
		return current
	}
	return apm.PointInvalid
}

func temporality(value metricsv1.AggregationTemporality) apm.Temporality {
	switch value {
	case metricsv1.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA:
		return apm.Delta
	case metricsv1.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE:
		return apm.Cumulative
	default:
		return ""
	}
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}

func numberValue(point *metricsv1.NumberDataPoint) float64 {
	if point == nil {
		return 0
	}
	switch value := point.Value.(type) {
	case *metricsv1.NumberDataPoint_AsDouble:
		return value.AsDouble
	case *metricsv1.NumberDataPoint_AsInt:
		return float64(value.AsInt)
	default:
		if point.GetAsDouble() != 0 {
			return point.GetAsDouble()
		}
		return float64(point.GetAsInt())
	}
}

func pointIdentity(attrs []*commonv1.KeyValue, exemplars []*metricsv1.Exemplar) (string, string) {
	for _, exemplar := range exemplars {
		if id := hex.EncodeToString(exemplar.GetTraceId()); id != "" {
			return id, hex.EncodeToString(exemplar.GetSpanId())
		}
	}
	mapped := attrMap(attrs)
	if mapped["trace.id"] != "" {
		return mapped["trace.id"], mapped["span.id"]
	}
	return "", ""
}

func resourceAttrs(attrs []*commonv1.KeyValue) map[string]string {
	return telemetry.DropProcessCommand(attrMap(attrs))
}

func attrMap(attrs []*commonv1.KeyValue) map[string]string {
	out := make(map[string]string, len(attrs))
	for _, kv := range attrs {
		if kv == nil {
			continue
		}
		out[kv.GetKey()] = anyString(kv.GetValue())
	}
	return out
}

func anyString(v *commonv1.AnyValue) string {
	if v == nil {
		return ""
	}
	switch value := v.Value.(type) {
	case *commonv1.AnyValue_StringValue:
		return value.StringValue
	case *commonv1.AnyValue_BoolValue:
		return strconv.FormatBool(value.BoolValue)
	case *commonv1.AnyValue_IntValue:
		return strconv.FormatInt(value.IntValue, 10)
	case *commonv1.AnyValue_DoubleValue:
		return strconv.FormatFloat(value.DoubleValue, 'f', -1, 64)
	case nil:
		return ""
	default:
		return canonicalJSON(v)
	}
}

// canonicalJSON renders arrays, maps and bytes the same way in every build; the
// protobuf text and JSON formats deliberately vary their spacing.
func canonicalJSON(v *commonv1.AnyValue) string {
	raw, err := protojson.Marshal(v)
	if err != nil {
		return ""
	}
	var out bytes.Buffer
	if err := json.Compact(&out, raw); err != nil {
		return ""
	}
	return out.String()
}

func mergeAttrs(base, extra map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func unixNano(n uint64) time.Time {
	if n == 0 {
		return time.Now().UTC()
	}
	return time.Unix(0, int64(n)).UTC()
}

type jsonEnvelope map[string]any

func decodeTraceJSON(body []byte, limits decodeLimits) ([]ports.Record, error) {
	env, err := decodeEnvelope(body)
	if err != nil {
		return nil, err
	}
	out := make([]ports.Record, 0)
	budget := decodeBudget{limits: limits}
	for _, rs := range asMaps(env["resourceSpans"]) {
		attrs := jsonAttrs(rs["resource"])
		service := attrs["service.name"]
		for _, ss := range asMaps(rs["scopeSpans"]) {
			for _, span := range asMaps(ss["spans"]) {
				merged := mergeAttrs(attrs, jsonKV(span["attributes"]))
				rec := ports.Record{
					Signal: "span", ServiceName: service, TraceID: str(span["traceId"]), SpanID: str(span["spanId"]),
					Timestamp: jsonTime(span["startTimeUnixNano"]), Attributes: merged, Body: str(span["name"]),
					ServiceNamespace: attrs["service.namespace"], Environment: attrs["deployment.environment.name"],
				}
				start, _ := strconv.ParseUint(str(span["startTimeUnixNano"]), 10, 64)
				end, _ := strconv.ParseUint(str(span["endTimeUnixNano"]), 10, 64)
				status, _ := span["status"].(map[string]any)
				rec.Span = spanData(start, end, jsonEnum(span["kind"], tracev1.Span_SpanKind_value),
					jsonEnum(status["code"], tracev1.Status_StatusCode_value), str(span["parentSpanId"]))
				for _, event := range asMaps(span["events"]) {
					if str(event["name"]) == exceptionEvent && len(rec.Span.Exceptions) < telemetry.MaxExceptionsPerSpan {
						rec.Span.Exceptions = append(rec.Span.Exceptions, exception(jsonKV(event["attributes"])))
					}
				}
				if err := budget.add(rec); err != nil {
					return nil, err
				}
				out = append(out, rec)
			}
		}
	}
	return out, nil
}

// decodeMetricJSON rebuilds the payload with only the fields Heimdall reads,
// each in the shape protojson expects. Both encodings then share one mapping,
// and a field of the wrong shape is ignored instead of failing the batch.
func decodeMetricJSON(body []byte, limits decodeLimits) ([]ports.Record, error) {
	env, err := decodeEnvelope(body)
	if err != nil {
		return nil, err
	}
	if !limits.allows(jsonPointCount(env)) {
		return nil, errTooManyRecords
	}
	ids := exemplarIDs{}
	raw, err := json.Marshal(normalizeMetrics(env, ids))
	if err != nil {
		return nil, err
	}
	var req colmetrics.ExportMetricsServiceRequest
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	records, err := recordsFromMetrics(req.ResourceMetrics, limits)
	if err != nil {
		return nil, err
	}
	for i := range records {
		if original, ok := ids[records[i].TraceID]; ok {
			records[i].TraceID, records[i].SpanID = original[0], original[1]
		}
	}
	return records, nil
}

// exemplarIDs maps a placeholder trace ID to the trace and span ID as written,
// so they keep the form the same producer uses in its spans and logs.
type exemplarIDs map[string][2]string

func (ids exemplarIDs) placeholder(traceID, spanID string) map[string]any {
	var trace [16]byte
	for i := range 8 {
		trace[i] = 0xff
	}
	binary.BigEndian.PutUint64(trace[8:], uint64(len(ids)+1))
	ids[hex.EncodeToString(trace[:])] = [2]string{traceID, spanID}
	return map[string]any{
		"traceId": base64.StdEncoding.EncodeToString(trace[:]),
		"spanId":  base64.StdEncoding.EncodeToString(trace[8:]),
	}
}

var metricKinds = []string{"gauge", "sum", "histogram", "exponentialHistogram", "summary"}

// jsonPointCount is the number of points normalizeMetrics would rebuild.
func jsonPointCount(env jsonEnvelope) int {
	points := 0
	for _, rm := range asMaps(env["resourceMetrics"]) {
		for _, sm := range asMaps(rm["scopeMetrics"]) {
			for _, metric := range asMaps(sm["metrics"]) {
				for _, kind := range metricKinds {
					data, _ := metric[kind].(map[string]any)
					points += len(asMaps(data["dataPoints"]))
				}
			}
		}
	}
	return points
}

// normalizeMetrics leaves out entries without points, which become no record.
func normalizeMetrics(env jsonEnvelope, ids exemplarIDs) map[string]any {
	var resources []any
	for _, rm := range asMaps(env["resourceMetrics"]) {
		resource, _ := rm["resource"].(map[string]any)
		var scopes []any
		for _, sm := range asMaps(rm["scopeMetrics"]) {
			var metrics []any
			for _, metric := range asMaps(sm["metrics"]) {
				// One entry per kind: protobuf allows only one on a metric.
				for _, kind := range metricKinds {
					data, ok := metric[kind].(map[string]any)
					if !ok {
						continue
					}
					var points []any
					for _, point := range asMaps(data["dataPoints"]) {
						points = append(points, normalizePoint(kind, point, ids))
					}
					if len(points) == 0 {
						continue
					}
					body := map[string]any{"dataPoints": points}
					if kind != "gauge" && kind != "summary" {
						switch str(data["aggregationTemporality"]) {
						case "1", "AGGREGATION_TEMPORALITY_DELTA":
							body["aggregationTemporality"] = 1
						case "2", "AGGREGATION_TEMPORALITY_CUMULATIVE":
							body["aggregationTemporality"] = 2
						}
					}
					if kind == "sum" && data["isMonotonic"] == true {
						body["isMonotonic"] = true
					}
					metrics = append(metrics, map[string]any{"name": str(metric["name"]), "unit": str(metric["unit"]), kind: body})
				}
			}
			if len(metrics) > 0 {
				scopes = append(scopes, map[string]any{"metrics": metrics})
			}
		}
		if len(scopes) == 0 {
			continue
		}
		resources = append(resources, map[string]any{
			"resource":     map[string]any{"attributes": stringAttributes(resource["attributes"])},
			"scopeMetrics": scopes,
		})
	}
	return map[string]any{"resourceMetrics": resources}
}

func normalizePoint(kind string, point map[string]any, ids exemplarIDs) map[string]any {
	out := map[string]any{"attributes": stringAttributes(point["attributes"])}
	for _, key := range []string{"timeUnixNano", "startTimeUnixNano"} {
		if n, ok := jsonUint(point[key]); ok {
			out[key] = n
		}
	}
	if n, err := strconv.ParseUint(str(point["flags"]), 10, 32); err == nil {
		out["flags"] = n
	}
	for _, exemplar := range asMaps(point["exemplars"]) {
		if id := str(exemplar["traceId"]); id != "" && kind != "summary" {
			out["exemplars"] = []any{ids.placeholder(id, str(exemplar["spanId"]))}
			break
		}
	}
	if kind == "gauge" || kind == "sum" {
		if v := point["asDouble"]; v != nil {
			if f, ok := jsonDouble(v); ok {
				out["asDouble"] = f
			}
		} else if n, err := strconv.ParseInt(str(point["asInt"]), 10, 64); err == nil {
			out["asInt"] = strconv.FormatInt(n, 10)
		} else if f, ok := jsonDouble(point["asInt"]); ok {
			out["asDouble"] = f
		}
		return out
	}
	if n, ok := jsonUint(point["count"]); ok {
		out["count"] = n
	}
	if f, ok := jsonDouble(point["sum"]); ok {
		out["sum"] = f
	}
	if kind == "histogram" {
		bounds, boundsOK := jsonList(point["explicitBounds"], jsonDouble)
		counts, countsOK := jsonList(point["bucketCounts"], jsonUint)
		if !boundsOK || !countsOK {
			// Keep the point, marked unusable.
			bounds, counts = []any{"NaN"}, []any{"0", "0"}
		}
		out["explicitBounds"], out["bucketCounts"] = bounds, counts
	}
	return out
}

// jsonUint accepts the integer forms protojson does, such as 3, "3" and 3.0.
func jsonUint(v any) (any, bool) {
	text := str(v)
	if n, err := strconv.ParseUint(text, 10, 64); err == nil {
		return strconv.FormatUint(n, 10), true
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil || f < 0 || f >= 1<<64 || f != math.Trunc(f) {
		return nil, false
	}
	return strconv.FormatUint(uint64(f), 10), true
}

// jsonDouble accepts a number or numeric string, including NaN and infinities.
// A number too large for a double is infinite, so the point is marked unusable.
func jsonDouble(v any) (any, bool) {
	f, err := strconv.ParseFloat(str(v), 64)
	switch {
	case err != nil && !errors.Is(err, strconv.ErrRange):
		return nil, false
	case math.IsNaN(f):
		return "NaN", true
	case math.IsInf(f, 1):
		return "Infinity", true
	case math.IsInf(f, -1):
		return "-Infinity", true
	default:
		return f, true
	}
}

func jsonList(raw any, convert func(any) (any, bool)) ([]any, bool) {
	list, _ := raw.([]any)
	out := make([]any, 0, len(list))
	for _, item := range list {
		v, ok := convert(item)
		if !ok {
			return nil, false
		}
		out = append(out, v)
	}
	return out, true
}

// stringAttributes keeps one entry per key, the last one, so repeated keys are
// not rebuilt.
func stringAttributes(raw any) []any {
	var out []any
	for key, value := range jsonKV(raw) {
		out = append(out, map[string]any{"key": key, "value": map[string]any{"stringValue": value}})
	}
	return out
}

// decodeEnvelope keeps numbers as written, so 64 bit integers are not rounded.
func decodeEnvelope(body []byte) (jsonEnvelope, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var env jsonEnvelope
	if err := dec.Decode(&env); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected data after JSON payload")
	}
	return env, nil
}

func decodeLogJSON(body []byte, limits decodeLimits) ([]ports.Record, error) {
	env, err := decodeEnvelope(body)
	if err != nil {
		return nil, err
	}
	out := make([]ports.Record, 0)
	budget := decodeBudget{limits: limits}
	for _, rl := range asMaps(env["resourceLogs"]) {
		attrs := jsonAttrs(rl["resource"])
		for _, sl := range asMaps(rl["scopeLogs"]) {
			for _, rec := range asMaps(sl["logRecords"]) {
				merged := mergeAttrs(attrs, jsonKV(rec["attributes"]))
				item := ports.Record{
					Signal: "log", ServiceName: attrs["service.name"], TraceID: str(rec["traceId"]), SpanID: str(rec["spanId"]),
					Timestamp: jsonTime(rec["timeUnixNano"]), Attributes: merged, Body: jsonAny(rec["body"]),
					ServiceNamespace: attrs["service.namespace"], Environment: attrs["deployment.environment.name"],
					SeverityText: str(rec["severityText"]), SeverityNumber: jsonSeverity(rec["severityNumber"]),
				}
				if err := budget.add(item); err != nil {
					return nil, err
				}
				out = append(out, item)
			}
		}
	}
	return out, nil
}

func jsonAttrs(resource any) map[string]string {
	m, _ := resource.(map[string]any)
	if m == nil {
		return map[string]string{}
	}
	return telemetry.DropProcessCommand(jsonKV(m["attributes"]))
}

func jsonKV(raw any) map[string]string {
	out := map[string]string{}
	for _, item := range asMaps(raw) {
		out[str(item["key"])] = jsonAny(item["value"])
	}
	return out
}

func jsonAny(raw any) string {
	m, _ := raw.(map[string]any)
	if m == nil {
		return str(raw)
	}
	if v, ok := m["stringValue"]; ok {
		return str(v)
	}
	// Every other value kind goes through the protobuf form for parity.
	encoded, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	var value commonv1.AnyValue
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(encoded, &value); err != nil {
		return str(raw)
	}
	return anyString(&value)
}

func asMaps(raw any) []map[string]any {
	list, _ := raw.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	default:
		if v == nil {
			return ""
		}
		return fmt.Sprint(v)
	}
}

func jsonTime(v any) time.Time {
	n, _ := strconv.ParseInt(str(v), 10, 64)
	return unixNano(uint64(n))
}

func jsonSeverity(v any) int32 {
	switch n := v.(type) {
	case float64:
		return int32(n)
	case string:
		parsed, _ := strconv.ParseInt(n, 10, 32)
		return int32(parsed)
	default:
		parsed, _ := strconv.ParseInt(str(v), 10, 32)
		return int32(parsed)
	}
}
