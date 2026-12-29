package otlp

import (
	"fmt"
	"math"
	"testing"

	commonv1 "go.opentelemetry.io/proto/otlp/common/v1"
	metricsv1 "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcev1 "go.opentelemetry.io/proto/otlp/resource/v1"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
)

func decodeInfra(t *testing.T, name string, res, pt []*commonv1.KeyValue, at uint64, v float64) ports.Record {
	t.Helper()
	got, err := recordsFromMetrics([]*metricsv1.ResourceMetrics{{Resource: &resourcev1.Resource{Attributes: res},
		ScopeMetrics: []*metricsv1.ScopeMetrics{{Metrics: []*metricsv1.Metric{{Name: name, Unit: "By", Data: &metricsv1.Metric_Gauge{Gauge: &metricsv1.Gauge{
			DataPoints: []*metricsv1.NumberDataPoint{{Attributes: pt, TimeUnixNano: at, Value: &metricsv1.NumberDataPoint_AsDouble{AsDouble: v}}}}}}}}}}}, defaultDecodeLimits())
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	return got[0]
}

func TestInfraDecodeUsesResourceIdentityOnly(t *testing.T) {
	host := []*commonv1.KeyValue{stringKV("host.name", "h1"), stringKV("secret.note", "x")}
	const at = 1766750400000000000
	rec := decodeInfra(t, "system.memory.usage", host, []*commonv1.KeyValue{stringKV("state", "used"), stringKV("host.name", "spoof")}, at, 5)
	if rec.Infra == nil || rec.Infra.Resource.Name != "h1" || rec.Infra.Resource.Kind != infra.KindHost || rec.Infra.Labels["state"] != "used" {
		t.Fatalf("%+v", rec.Infra)
	}
	if _, ok := rec.Infra.Labels["secret.note"]; ok || rec.Attributes["secret.note"] != "x" {
		t.Fatal("labels must be allowlisted and attributes unchanged")
	}
	for name, r := range map[string]ports.Record{
		"point identity": decodeInfra(t, "system.memory.limit", nil, host, at, 5),
		"missing uid":    decodeInfra(t, "k8s.pod.memory.working_set", []*commonv1.KeyValue{stringKV("k8s.cluster.name", "c"), stringKV("k8s.namespace.name", "n"), stringKV("k8s.pod.name", "p")}, nil, at, 5),
		"uncatalogued":   decodeInfra(t, "app.memory", host, nil, at, 5),
		"no time":        decodeInfra(t, "system.memory.limit", host, nil, 0, 5),
	} {
		if r.Infra != nil {
			t.Errorf("%s classified: %s", name, fmt.Sprint(r.Infra))
		}
	}
	if r := decodeInfra(t, "system.memory.usage", host, []*commonv1.KeyValue{stringKV("state", "weird")}, at, 5); r.Infra == nil || r.Infra.Problem() != infra.ReasonInvalid {
		t.Fatal("invalid dimension must stay classified")
	}
	if r := decodeInfra(t, "system.memory.limit", host, nil, at, math.NaN()); r.Infra == nil || r.Metric.State != apm.PointInvalid {
		t.Fatal("NaN must stay classified and invalid")
	}
}
