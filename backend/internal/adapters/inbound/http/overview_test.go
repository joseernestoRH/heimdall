package http

import (
	stdhttp "net/http"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

func TestOverview_OwnerScopedCountsAndScope(t *testing.T) {
	srv, monitors, checks, incidents := newTestOverviewServer(t, usecases.OverviewLimits{})
	seedHistoryMonitor(t, monitors, "a-up", "owner-a", true)
	seedHistoryMonitor(t, monitors, "a-down", "owner-a", true)
	seedHistoryMonitor(t, monitors, "b-down", "owner-b", true)
	seedHistoryCheck(t, checks, "a-up", time.Minute, check.Healthy(200, 50*time.Millisecond, historyClockNow))
	seedHistoryCheck(t, checks, "a-down", time.Minute, check.Unhealthy(check.ReasonConnect, nil, 0, historyClockNow))
	seedHistoryCheck(t, checks, "b-down", time.Minute, check.Unhealthy(check.ReasonConnect, nil, 0, historyClockNow))
	openIncident(t, incidents, "owner-b", "b-down", historyClockNow.Add(-time.Minute), false)

	body := decode(t, getAs(t, srv, "owner-a", "/api/v1/overview?window=1h").Body.Bytes())
	counts := body["counts"].(map[string]any)
	if counts["total"].(float64) != 2 || counts["healthy"].(float64) != 1 || counts["unhealthy"].(float64) != 1 {
		t.Fatalf("counts=%v", counts)
	}
	if body["openIncidents"].(float64) != 0 {
		t.Fatalf("foreign incident counted: %v", body["openIncidents"])
	}
	for _, m := range body["monitors"].([]any) {
		if id := m.(map[string]any)["monitor"].(map[string]any)["id"]; id == "b-down" {
			t.Fatal("foreign monitor in overview")
		}
	}
	scope := body["scope"].(map[string]any)
	if scope["complete"] != true || scope["wholeFleet"] != true || scope["hasMore"] != false || scope["monitors"].(float64) != 2 {
		t.Fatalf("scope=%v", scope)
	}
	if body["openIncidentsComplete"] != true || body["openIncidentsUnknown"].(float64) != 0 {
		t.Fatalf("openIncidents completeness=%v unknown=%v", body["openIncidentsComplete"], body["openIncidentsUnknown"])
	}

	paged := decode(t, getAs(t, srv, "owner-a", "/api/v1/overview?limit=1").Body.Bytes())
	if s := paged["scope"].(map[string]any); s["complete"] != false || s["hasMore"] != true || s["wholeFleet"] != false || s["nextCursor"] == "" {
		t.Fatalf("paged scope=%v", s)
	}
	// Walk to the last page: pagination complete but not wholeFleet.
	next := paged["scope"].(map[string]any)["nextCursor"].(string)
	last := decode(t, getAs(t, srv, "owner-a", "/api/v1/overview?limit=1&cursor="+next).Body.Bytes())
	if s := last["scope"].(map[string]any); s["complete"] != true || s["hasMore"] != false || s["wholeFleet"] != false {
		t.Fatalf("last mid-list scope=%v", s)
	}

	if rec := getAs(t, srv, "", "/api/v1/overview"); rec.Code != stdhttp.StatusUnauthorized {
		t.Fatalf("anonymous=%d", rec.Code)
	}
	if rec := getAs(t, srv, "owner-a", "/api/v1/overview?window=30d"); rec.Code != stdhttp.StatusBadRequest {
		t.Fatalf("bad window=%d", rec.Code)
	}
	if rec := getAs(t, srv, "owner-a", "/api/v1/overview?limit=-1"); rec.Code != stdhttp.StatusBadRequest {
		t.Fatalf("bad limit=%d", rec.Code)
	}
}
