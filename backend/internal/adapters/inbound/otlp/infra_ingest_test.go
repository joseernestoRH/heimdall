package otlp_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
)

func TestInfraIngestParityAcrossTransports(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	ts := func(s int) int64 { return now.Add(-time.Duration(s) * time.Second).UnixNano() }
	attrs := ""
	for i, kv := range [][2]string{{"k8s.cluster.name", "c"}, {"k8s.namespace.name", "n"}, {"k8s.pod.name", "p"}, {"k8s.pod.uid", "u"}, {"k8s.container.name", "app"}} {
		if i > 0 {
			attrs += ","
		}
		attrs += fmt.Sprintf(`{"key":%q,"value":{"stringValue":%q}}`, kv[0], kv[1])
	}
	body := fmt.Sprintf(`{"resourceMetrics":[{"resource":{"attributes":[%s]},"scopeMetrics":[{"metrics":[
	{"name":"container.cpu.time","unit":"s","sum":{"aggregationTemporality":2,"isMonotonic":true,"dataPoints":[
	 {"startTimeUnixNano":"%d","timeUnixNano":"%d","asDouble":100},{"startTimeUnixNano":"%d","timeUnixNano":"%d","asDouble":115}]}},
	{"name":"k8s.container.cpu_limit","unit":"{cpu}","gauge":{"dataPoints":[{"timeUnixNano":"%d","asDouble":0.5}]}},
	{"name":"container.memory.working_set","unit":"By","gauge":{"dataPoints":[{"timeUnixNano":"%d","asInt":"268435456"}]}}]}]},
	{"scopeMetrics":[{"metrics":[{"name":"system.memory.limit","unit":"By","gauge":{"dataPoints":[{"timeUnixNano":"%d","asInt":"1",
	 "attributes":[{"key":"host.name","value":{"stringValue":"spoof"}}]}]}}]}]}]}`, attrs, ts(3600), ts(60), ts(3600), ts(0), ts(0), ts(0), ts(0))
	req := &colmetrics.ExportMetricsServiceRequest{}
	if err := protojson.Unmarshal([]byte(body), req); err != nil {
		t.Fatal(err)
	}
	bin, _ := proto.Marshal(req)
	query := func(s ports.InfraStore) usecases.InfraDetail {
		uc := usecases.NewInfraQuery(s).WithClock(func() time.Time { return now })
		w := usecases.APMRange{From: now.Add(-5 * time.Minute), To: now}
		l, err := uc.List(context.Background(), "owner-a", usecases.InfraListRequest{Range: w})
		if err != nil || len(l.Items) != 1 {
			t.Fatalf("%+v %v", l, err)
		}
		d, err := uc.Detail(context.Background(), "owner-a", l.Items[0].Resource.ID, w, 0)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	var results []usecases.InfraDetail
	for _, c := range []struct {
		ct string
		b  []byte
	}{{"application/json", []byte(body)}, {"application/x-protobuf", bin}} {
		srv, store, tok := newOTLPHTTP(t)
		r := httptest.NewRequest(http.MethodPost, "/v1/metrics", bytes.NewReader(c.b))
		r.Header.Set("Content-Type", c.ct)
		r.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, r)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if n, _ := store.CountUnidentified(context.Background(), "owner-a", now.Add(-time.Hour), now); n != 1 {
			t.Fatalf("unclassified record not kept: %d", n)
		}
		results = append(results, query(store))
	}
	lab := startGRPCIngest(t, usecases.IngestLimits{}, 0)
	issued, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "c"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lab.metrics.Export(metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+issued.Token)), req); err != nil {
		t.Fatal(err)
	}
	results = append(results, query(lab.store))
	if m := results[0].Result.Current["cpu.utilization"]; m.Status != infra.OK || m.Value != 0.5 {
		t.Fatalf("%+v", m)
	}
	for _, r := range results[1:] {
		if !reflect.DeepEqual(r, results[0]) {
			t.Fatal("transports differ")
		}
	}
}
