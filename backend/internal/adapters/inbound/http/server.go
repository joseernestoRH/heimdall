package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	stdhttp "net/http"
	"sync/atomic"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/otel"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 10 * time.Second
	writeTimeout      = 10 * time.Second
	idleTimeout       = 60 * time.Second
	maxHeaderBytes    = 1 << 16
)

// Server is the inbound HTTP adapter for process health and optional monitor APIs.
type Server struct {
	httpServer *stdhttp.Server
	ready      atomic.Bool
	logger     *slog.Logger
	monitors   *MonitorAPI
	agents     *AgentsAPI
	secrets    *SecretsAPI
	telemetry  *TelemetryAPI
	apm        *usecases.APMQuery
	logs       *usecases.LogQuery
	infra      *usecases.InfraQuery
	auth       AuthDeps
	limiter    *TokenBucket
}

// ServerOptions configures optional HTTP adapter behavior.
type ServerOptions struct {
	RateLimitRPS   float64
	RateLimitBurst int
	Agents         *AgentsAPI
	Secrets        *SecretsAPI
	Telemetry      *TelemetryAPI
	APM            *usecases.APMQuery
	Logs           *usecases.LogQuery
	Infra          *usecases.InfraQuery
}

type statusResponse struct {
	Status string `json:"status"`
}

// NewServer constructs an HTTP server bound to addr.
// When monitors is nil, only health endpoints are registered.
// auth defaults to AuthModeDev when Mode is empty (unit tests).
func NewServer(addr string, logger *slog.Logger, monitors *MonitorAPI, auth AuthDeps, opts ...ServerOptions) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	if auth.Mode == "" {
		auth.Mode = AuthModeDev
	}

	s := &Server{logger: logger, monitors: monitors, auth: auth}
	if len(opts) > 0 {
		o := opts[0]
		if o.RateLimitRPS > 0 || o.RateLimitBurst > 0 {
			s.limiter = NewTokenBucket(o.RateLimitRPS, o.RateLimitBurst)
		}
		s.agents = o.Agents
		s.secrets = o.Secrets
		s.telemetry = o.Telemetry
		s.apm = o.APM
		s.logs = o.Logs
		s.infra = o.Infra
	}
	// Local and test servers start ready. When HEIMDALL_MIGRATION_REQUIRED=true
	// the composition root calls SetReady(false) before Serve and opens the
	// gate only after a completion marker is present.
	s.ready.Store(true)

	mux := stdhttp.NewServeMux()
	mux.HandleFunc("/health/live", s.handleLive)
	mux.HandleFunc("/health/ready", s.handleReady)
	if monitors != nil {
		mux.Handle("/api/v1/me", s.withRateLimit(stdhttp.HandlerFunc(s.handleMe)))
		mux.Handle("/api/v1/monitors", s.protect(s.handleMonitorsCollection, identity.ActionRead, identity.ActionWriteMonitor))
		mux.Handle("/api/v1/monitors/{monitorId}", s.protectMonitorItem(s.handleMonitorItem))
		if monitors.Checks != nil {
			mux.Handle("/api/v1/monitors/{monitorId}/checks", s.protect(s.handleMonitorChecks, identity.ActionRead, identity.ActionRead))
		}
		if monitors.Summary != nil {
			mux.Handle("/api/v1/monitors/{monitorId}/summary", s.protect(s.handleMonitorSummary, identity.ActionRead, identity.ActionRead))
		}
		if monitors.Incidents != nil && monitors.Incident != nil && monitors.MonitorIncidents != nil {
			mux.Handle("/api/v1/incidents", s.protect(s.handleIncidentsCollection, identity.ActionRead, identity.ActionRead))
			mux.Handle("/api/v1/incidents/{incidentId}", s.protect(s.handleIncidentItem, identity.ActionRead, identity.ActionRead))
			mux.Handle("/api/v1/monitors/{monitorId}/incidents", s.protect(s.handleMonitorIncidents, identity.ActionRead, identity.ActionRead))
		}
		if monitors.Overview != nil {
			mux.Handle("/api/v1/overview", s.protect(s.handleOverview, identity.ActionRead, identity.ActionRead))
		}
	}
	if s.agents != nil {
		mux.Handle("/api/v1/agents", s.protect(s.handleAgentsCollection, identity.ActionRead, identity.ActionManageMembers))
		mux.Handle("/api/v1/agents/{agentId}", s.protect(s.handleAgentItem, identity.ActionRead, identity.ActionRead))
		mux.Handle("/api/v1/agents/{agentId}/enrollments", s.protect(s.handleAgentEnrollments, identity.ActionManageMembers, identity.ActionManageMembers))
		mux.Handle("/api/v1/agents/{agentId}/revoke", s.protect(s.handleAgentRevoke, identity.ActionManageMembers, identity.ActionManageMembers))
	}
	if s.secrets != nil {
		mux.Handle("/api/v1/secrets", s.protect(s.handleSecretsCollection, identity.ActionRead, identity.ActionWriteMonitor))
		mux.Handle("/api/v1/secrets/{secretId}", s.protect(s.handleSecretItem, identity.ActionRead, identity.ActionWriteMonitor))
	}
	if s.telemetry != nil && s.telemetry.Credentials != nil {
		mux.Handle("/api/v1/telemetry/credentials", s.protect(s.handleTelemetryCredentials, identity.ActionWriteMonitor, identity.ActionWriteMonitor))
		mux.Handle("/api/v1/telemetry/credentials/{credentialId}/rotate", s.protect(s.handleTelemetryCredentialRotate, identity.ActionWriteMonitor, identity.ActionWriteMonitor))
		mux.Handle("/api/v1/telemetry/credentials/{credentialId}/revoke", s.protect(s.handleTelemetryCredentialRevoke, identity.ActionWriteMonitor, identity.ActionWriteMonitor))
	}
	if s.telemetry != nil && s.telemetry.Query != nil {
		mux.Handle("/api/v1/telemetry/traces/{traceId}", s.protect(s.handleTelemetryTrace, identity.ActionRead, identity.ActionRead))
		mux.Handle("/api/v1/telemetry/traces/{traceId}/signals", s.protect(s.handleTelemetryTraceSignals, identity.ActionRead, identity.ActionRead))
	}

	if s.infra != nil {
		mux.Handle("/api/v1/infra/resources", s.protect(s.handleInfraList, identity.ActionRead, identity.ActionRead))
		mux.Handle("/api/v1/infra/resources/{id}", s.protect(s.handleInfraDetail, identity.ActionRead, identity.ActionRead))
	}
	if s.logs != nil {
		mux.Handle("/api/v1/logs", s.protect(s.handleLogs, identity.ActionRead, identity.ActionRead))
	}
	if s.apm != nil {
		mux.Handle("/api/v1/apm/services", s.protect(s.handleAPMServices, identity.ActionRead, identity.ActionRead))
		mux.Handle("/api/v1/apm/endpoints", s.protect(s.handleAPMEndpoints, identity.ActionRead, identity.ActionRead))
		mux.Handle("/api/v1/apm/red", s.protect(s.handleAPMRED, identity.ActionRead, identity.ActionRead))
		mux.Handle("/api/v1/apm/runtime", s.protect(s.handleAPMRuntime, identity.ActionRead, identity.ActionRead))
		mux.Handle("/api/v1/apm/exceptions", s.protect(s.handleAPMExceptions, identity.ActionRead, identity.ActionRead))
		mux.Handle("/api/v1/apm/database", s.protect(s.handleAPMDatabase, identity.ActionRead, identity.ActionRead))
		mux.Handle("/api/v1/apm/traces", s.protect(s.handleAPMTraces, identity.ActionRead, identity.ActionRead))
		mux.Handle("/api/v1/apm/trace-search", s.protect(s.handleAPMTraceSearch, identity.ActionRead, identity.ActionRead))
		mux.Handle("/api/v1/apm/service-map", s.protect(s.handleAPMServiceMap, identity.ActionRead, identity.ActionRead))
		mux.Handle("/api/v1/apm/traces/{traceId}", s.protect(s.handleAPMTrace, identity.ActionRead, identity.ActionRead))
	}

	s.httpServer = &stdhttp.Server{
		Addr: addr,
		Handler: otel.WrapHTTP(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			if !s.Ready() && r.URL.Path != "/health/live" && r.URL.Path != "/health/ready" {
				writeHealthJSON(w, stdhttp.StatusServiceUnavailable, statusResponse{Status: "not_ready"})
				return
			}
			mux.ServeHTTP(w, r)
		})),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
	return s
}

// Handler returns the HTTP handler for tests.
func (s *Server) Handler() stdhttp.Handler {
	return s.httpServer.Handler
}

// SetReady updates readiness used by /health/ready.
func (s *Server) SetReady(ready bool) {
	s.ready.Store(ready)
}

// Ready reports whether the process is accepting work.
func (s *Server) Ready() bool {
	return s.ready.Load()
}

// ListenAndServe starts accepting connections.
func (s *Server) ListenAndServe() error {
	return s.httpServer.ListenAndServe()
}

// Serve accepts connections on ln.
func (s *Server) Serve(ln net.Listener) error {
	return s.httpServer.Serve(ln)
}

// Shutdown marks the process not ready and stops accepting new work.
func (s *Server) Shutdown(ctx context.Context) error {
	s.SetReady(false)
	return s.httpServer.Shutdown(ctx)
}

func (s *Server) handleLive(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodGet {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	writeHealthJSON(w, stdhttp.StatusOK, statusResponse{Status: "ok"})
}

func (s *Server) handleReady(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodGet {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	if !s.ready.Load() {
		writeHealthJSON(w, stdhttp.StatusServiceUnavailable, statusResponse{Status: "not_ready"})
		return
	}
	writeHealthJSON(w, stdhttp.StatusOK, statusResponse{Status: "ready"})
}

func writeHealthJSON(w stdhttp.ResponseWriter, status int, body statusResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// protect authenticates, rate-limits by owner, then authorizes.
func (s *Server) protect(h stdhttp.HandlerFunc, readAction, writeAction identity.Action) stdhttp.Handler {
	return s.auth.requireAuth(s.withRateLimit(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		action := readAction
		switch r.Method {
		case stdhttp.MethodGet, stdhttp.MethodHead:
			action = readAction
		default:
			action = writeAction
		}
		requireAction(action, h).ServeHTTP(w, r)
	})))
}

func (s *Server) protectMonitorItem(h stdhttp.HandlerFunc) stdhttp.Handler {
	return s.auth.requireAuth(s.withRateLimit(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		var action identity.Action
		switch r.Method {
		case stdhttp.MethodGet, stdhttp.MethodHead:
			action = identity.ActionRead
		case stdhttp.MethodDelete:
			action = identity.ActionDeleteMonitor
		default:
			action = identity.ActionWriteMonitor
		}
		requireAction(action, h).ServeHTTP(w, r)
	})))
}

func (s *Server) withRateLimit(next stdhttp.Handler) stdhttp.Handler {
	if s.limiter == nil {
		return next
	}
	return s.limiter.middleware(next)
}
