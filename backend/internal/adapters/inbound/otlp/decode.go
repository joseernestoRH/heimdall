package otlp

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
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
	return n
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
		attrs := attrMap(rs.GetResource().GetAttributes())
		service := attrs["service.name"]
		for _, ss := range rs.GetScopeSpans() {
			for _, span := range ss.GetSpans() {
				merged := mergeAttrs(attrs, attrMap(span.GetAttributes()))
				rec := ports.Record{
					Signal: "span", ServiceName: service, TraceID: hex.EncodeToString(span.GetTraceId()),
					SpanID: hex.EncodeToString(span.GetSpanId()), Timestamp: unixNano(span.GetStartTimeUnixNano()),
					Attributes: merged, Body: span.GetName(),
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

func recordsFromMetrics(resources []*metricsv1.ResourceMetrics, limits decodeLimits) ([]ports.Record, error) {
	out := make([]ports.Record, 0)
	budget := decodeBudget{limits: limits}
	for _, rm := range resources {
		attrs := attrMap(rm.GetResource().GetAttributes())
		service := attrs["service.name"]
		for _, sm := range rm.GetScopeMetrics() {
			for _, metric := range sm.GetMetrics() {
				for _, point := range metricDataPoints(metric) {
					traceID, spanID := pointIdentity(point.attrs, point.exemplars)
					if traceID == "" {
						traceID, spanID = attrs["trace.id"], attrs["span.id"]
					}
					rec := ports.Record{
						Signal: "metric", ServiceName: service, Timestamp: unixNano(point.timeUnixNano),
						Attributes: mergeAttrs(attrs, mergeAttrs(attrMap(point.attrs), map[string]string{"metric.name": metric.GetName()})),
						Body:       metric.GetName(), TraceID: traceID, SpanID: spanID,
						MetricValue: point.value, HasMetricValue: true,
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
		attrs := attrMap(rl.GetResource().GetAttributes())
		service := attrs["service.name"]
		for _, sl := range rl.GetScopeLogs() {
			for _, rec := range sl.GetLogRecords() {
				merged := mergeAttrs(attrs, attrMap(rec.GetAttributes()))
				item := ports.Record{
					Signal: "log", ServiceName: service, TraceID: hex.EncodeToString(rec.GetTraceId()),
					SpanID: hex.EncodeToString(rec.GetSpanId()), Timestamp: unixNano(rec.GetTimeUnixNano()),
					Attributes: merged, Body: anyString(rec.GetBody()),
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

type metricPoint struct {
	attrs        []*commonv1.KeyValue
	exemplars    []*metricsv1.Exemplar
	timeUnixNano uint64
	value        float64
}

func metricDataPoints(metric *metricsv1.Metric) []metricPoint {
	out := make([]metricPoint, 0)
	for _, point := range metric.GetGauge().GetDataPoints() {
		out = append(out, metricPoint{attrs: point.GetAttributes(), exemplars: point.GetExemplars(), timeUnixNano: point.GetTimeUnixNano(), value: numberValue(point)})
	}
	for _, point := range metric.GetSum().GetDataPoints() {
		out = append(out, metricPoint{attrs: point.GetAttributes(), exemplars: point.GetExemplars(), timeUnixNano: point.GetTimeUnixNano(), value: numberValue(point)})
	}
	for _, point := range metric.GetHistogram().GetDataPoints() {
		out = append(out, metricPoint{attrs: point.GetAttributes(), exemplars: point.GetExemplars(), timeUnixNano: point.GetTimeUnixNano(), value: point.GetSum()})
	}
	for _, point := range metric.GetExponentialHistogram().GetDataPoints() {
		out = append(out, metricPoint{attrs: point.GetAttributes(), exemplars: point.GetExemplars(), timeUnixNano: point.GetTimeUnixNano(), value: point.GetSum()})
	}
	for _, point := range metric.GetSummary().GetDataPoints() {
		out = append(out, metricPoint{attrs: point.GetAttributes(), timeUnixNano: point.GetTimeUnixNano(), value: point.GetSum()})
	}
	return out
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

func jsonPointIdentity(point map[string]any, resource map[string]string) (string, string) {
	for _, exemplar := range asMaps(point["exemplars"]) {
		if id := str(exemplar["traceId"]); id != "" {
			return id, str(exemplar["spanId"])
		}
	}
	attrs := jsonKV(point["attributes"])
	if attrs["trace.id"] != "" {
		return attrs["trace.id"], attrs["span.id"]
	}
	return resource["trace.id"], resource["span.id"]
}

func jsonPointValue(point map[string]any) float64 {
	if v, ok := point["asDouble"]; ok {
		n, _ := strconv.ParseFloat(str(v), 64)
		return n
	}
	if v, ok := point["asInt"]; ok {
		n, _ := strconv.ParseFloat(str(v), 64)
		return n
	}
	if v, ok := point["sum"]; ok {
		n, _ := strconv.ParseFloat(str(v), 64)
		return n
	}
	return 0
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
	default:
		return fmt.Sprint(v)
	}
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
	var env jsonEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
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

func decodeMetricJSON(body []byte, limits decodeLimits) ([]ports.Record, error) {
	var env jsonEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	out := make([]ports.Record, 0)
	budget := decodeBudget{limits: limits}
	for _, rm := range asMaps(env["resourceMetrics"]) {
		attrs := jsonAttrs(rm["resource"])
		for _, sm := range asMaps(rm["scopeMetrics"]) {
			for _, metric := range asMaps(sm["metrics"]) {
				for _, kind := range []string{"gauge", "sum", "histogram", "exponentialHistogram", "summary"} {
					metricBody, _ := metric[kind].(map[string]any)
					for _, point := range asMaps(metricBody["dataPoints"]) {
						traceID, spanID := jsonPointIdentity(point, attrs)
						rec := ports.Record{
							Signal: "metric", ServiceName: attrs["service.name"], Timestamp: jsonTime(point["timeUnixNano"]),
							Attributes: mergeAttrs(attrs, mergeAttrs(jsonKV(point["attributes"]), map[string]string{"metric.name": str(metric["name"])})),
							Body:       str(metric["name"]), TraceID: traceID, SpanID: spanID,
							MetricValue: jsonPointValue(point), HasMetricValue: true,
						}
						if err := budget.add(rec); err != nil {
							return nil, err
						}
						out = append(out, rec)
					}
				}
			}
		}
	}
	return out, nil
}

func decodeLogJSON(body []byte, limits decodeLimits) ([]ports.Record, error) {
	var env jsonEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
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
	return jsonKV(m["attributes"])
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
	return str(raw)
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
