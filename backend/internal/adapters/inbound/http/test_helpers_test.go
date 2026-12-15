package http

import (
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

func newTestMonitorAPI(t *testing.T) (*MonitorAPI, *memory.MonitorRepository) {
	t.Helper()
	repo := memory.NewMonitorRepository()
	clk := clock.System{}
	api := &MonitorAPI{
		Create: usecases.NewCreateMonitor(repo, clk, idgen.UUID{}, 0),
		Get:    usecases.NewGetMonitor(repo),
		List:   usecases.NewListMonitors(repo),
		Update: usecases.NewUpdateMonitor(repo, clk),
		Delete: usecases.NewDeleteMonitor(repo),
	}
	return api, repo
}

// newTestHistoryServer wires history endpoints with a fixed clock and shared stores.
func newTestHistoryServer(t *testing.T, clk ports.Clock) (*Server, *memory.MonitorRepository, *memory.CheckRepository) {
	t.Helper()
	api, repo := newTestMonitorAPI(t)
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: clk})
	api.Checks = usecases.NewListMonitorChecks(repo, checks, clk, 7*24*time.Hour)
	api.Summary = usecases.NewGetMonitorSummary(repo, checks, clk, 7*24*time.Hour)
	return NewServer(":0", nil, api, AuthDeps{}), repo, checks
}

// newTestSummaryServer wires the summary endpoint to an arbitrary check repository.
func newTestSummaryServer(t *testing.T, clk ports.Clock, checks ports.CheckRepository, retention time.Duration, limits usecases.HistoryLimits) (*Server, *memory.MonitorRepository) {
	t.Helper()
	api, repo := newTestMonitorAPI(t)
	api.Checks = usecases.NewListMonitorChecks(repo, checks, clk, retention)
	api.Summary = usecases.NewGetMonitorSummaryWithLimits(repo, checks, clk, retention, limits)
	return NewServer(":0", nil, api, AuthDeps{}), repo
}

// newTestOverviewServer wires the overview and incident endpoints on shared stores.
func newTestOverviewServer(t *testing.T, limits usecases.OverviewLimits) (*Server, *memory.MonitorRepository, *memory.CheckRepository, *memory.IncidentRepository) {
	t.Helper()
	clk := stubClock{now: historyClockNow}
	api, repo := newTestMonitorAPI(t)
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: clk})
	incidents := memory.NewIncidentRepository()
	api.Checks = usecases.NewListMonitorChecks(repo, checks, clk, 7*24*time.Hour)
	api.Summary = usecases.NewGetMonitorSummary(repo, checks, clk, 7*24*time.Hour)
	api.Incidents = usecases.NewListIncidents(incidents, repo)
	api.Incident = usecases.NewGetIncident(incidents, incidents, repo)
	api.MonitorIncidents = usecases.NewListMonitorIncidents(incidents, repo, clk)
	api.Overview = usecases.NewGetOverview(repo, checks, incidents, clk, 7*24*time.Hour, limits)
	return NewServer(":0", nil, api, AuthDeps{}), repo, checks, incidents
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	api, _ := newTestMonitorAPI(t)
	return NewServer(":0", nil, api, AuthDeps{})
}
