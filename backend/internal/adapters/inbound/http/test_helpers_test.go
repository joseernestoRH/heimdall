package http

import (
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

func newTestMonitorAPI(t *testing.T) (*MonitorAPI, *memory.MonitorRepository) {
	t.Helper()
	repo := memory.NewMonitorRepository()
	clk := clock.System{}
	api := &MonitorAPI{
		Create: usecases.NewCreateMonitor(repo, clk, idgen.UUID{}),
		Get:    usecases.NewGetMonitor(repo),
		List:   usecases.NewListMonitors(repo),
		Update: usecases.NewUpdateMonitor(repo, clk),
		Delete: usecases.NewDeleteMonitor(repo),
	}
	return api, repo
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	api, _ := newTestMonitorAPI(t)
	return NewServer(":0", nil, api)
}
