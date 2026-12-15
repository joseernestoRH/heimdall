package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	stdhttp "net/http"
	"sync/atomic"
	"time"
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
}

type statusResponse struct {
	Status string `json:"status"`
}

// NewServer constructs an HTTP server bound to addr.
// When monitors is nil, only health endpoints are registered.
func NewServer(addr string, logger *slog.Logger, monitors *MonitorAPI) *Server {
	if logger == nil {
		logger = slog.Default()
	}

	s := &Server{logger: logger, monitors: monitors}
	s.ready.Store(true)

	mux := stdhttp.NewServeMux()
	mux.HandleFunc("/health/live", s.handleLive)
	mux.HandleFunc("/health/ready", s.handleReady)
	if monitors != nil {
		mux.Handle("/api/v1/monitors", requireOwner(stdhttp.HandlerFunc(s.handleMonitorsCollection)))
		mux.Handle("/api/v1/monitors/{monitorId}", requireOwner(stdhttp.HandlerFunc(s.handleMonitorItem)))
		if monitors.Checks != nil {
			mux.Handle("/api/v1/monitors/{monitorId}/checks", requireOwner(stdhttp.HandlerFunc(s.handleMonitorChecks)))
		}
		if monitors.Summary != nil {
			mux.Handle("/api/v1/monitors/{monitorId}/summary", requireOwner(stdhttp.HandlerFunc(s.handleMonitorSummary)))
		}
		if monitors.Incidents != nil && monitors.Incident != nil && monitors.MonitorIncidents != nil {
			mux.Handle("/api/v1/incidents", requireOwner(stdhttp.HandlerFunc(s.handleIncidentsCollection)))
			mux.Handle("/api/v1/incidents/{incidentId}", requireOwner(stdhttp.HandlerFunc(s.handleIncidentItem)))
			mux.Handle("/api/v1/monitors/{monitorId}/incidents", requireOwner(stdhttp.HandlerFunc(s.handleMonitorIncidents)))
		}
		if monitors.Overview != nil {
			mux.Handle("/api/v1/overview", requireOwner(stdhttp.HandlerFunc(s.handleOverview)))
		}
	}

	s.httpServer = &stdhttp.Server{
		Addr:              addr,
		Handler:           mux,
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
