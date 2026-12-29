package telemetry_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/telemetry"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
)

func TestClickHouseInfraStoreContract(t *testing.T) {
	repocontract.RunInfraStore(t, openStore(t))
}

// US1.18: the T014 column set keeps working and its rows are not infrastructure.
func TestClickHouseInfraRollback(t *testing.T) {
	store := openStore(t)
	ctx := context.Background()
	if err := store.EnsureSchema(ctx); err != nil {
		t.Fatalf("schema is not idempotent: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	owner := fmt.Sprintf("infra-rollback-%d", time.Now().UnixNano())
	clickHouseQuery(t, fmt.Sprintf(`INSERT INTO heimdall.telemetry_records FORMAT JSONEachRow
{"owner_id":"%s","signal":"metric","service_name":"legacy","ts":"%s","attributes":{"host.name":"h1"},"body":"system.memory.limit","metric_value":2,"series_id":"s","metric_type":"gauge","unit":"By","point_state":"ok"}`,
		owner, now.Format("2006-01-02 15:04:05")))
	rec := repocontract.InfraRecord(owner, "system.memory.limit", map[string]string{"host.name": "h2"}, nil, time.Time{}, now, 3)
	if err := store.Write(ctx, rec); err != nil {
		t.Fatal(err)
	}
	prev := clickHouseQuery(t, fmt.Sprintf(`SELECT service_name, series_id, metric_type, point_state FROM heimdall.telemetry_records
		WHERE owner_id = '%s' AND signal = 'metric' FORMAT JSONEachRow`, owner))
	if strings.Count(prev, "\n") != 2 {
		t.Fatalf("previous reader=%s", prev)
	}
	from, to := now.Add(-time.Minute), now
	got, err := store.InfraResources(ctx, owner, ports.InfraFilter{From: from, To: to, Limit: 10})
	if err != nil || len(got) != 1 || got[0].Resource.Name != "h2" {
		t.Fatalf("%#v %v", got, err)
	}
	svcs, err := store.ListServices(ctx, owner, from, to, apm.Service{}, 10)
	if err != nil || len(svcs) != 1 || svcs[0].Name != "legacy" {
		t.Fatalf("%#v %v", svcs, err)
	}
	if ddl := clickHouseQuery(t, "SHOW CREATE TABLE heimdall.telemetry_records"); !strings.Contains(ddl, "idx_infra_id") {
		t.Fatal("missing index")
	}
}

func TestClickHouseInfraScanRejectsMidStreamFailure(t *testing.T) {
	row := `["a","","host","","","h","","","system.memory.limit","gauge","",false,"By","ok",0,0,1798452000,0,1` + strings.Repeat(`,"x"`, len(infra.StreamLabels())) + "]\n"
	for name, tail := range map[string]string{
		"exception row": `{"exception":"Code: 159. Timeout"}` + "\n", "exception text": "Code: 159. DB::Exception\n", "truncated": `["a",`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, row+tail) }))
			defer srv.Close()
			store, err := telemetry.Open(telemetry.Config{Endpoint: srv.URL})
			if err != nil {
				t.Fatal(err)
			}
			seen := 0
			err = store.ScanInfra(context.Background(), "o", ports.InfraScan{IDs: []string{"a"}}, func(infra.Point) error { seen++; return nil })
			if err == nil || seen != 1 {
				t.Fatal("partial result accepted")
			}
		})
	}
}
