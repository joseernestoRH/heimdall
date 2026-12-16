// Demo Lab HTTP fixtures + loopback fault-injection controller (T010 Module H).
//
// Simplification vs the issue's multi-language sketch: one Go process serves
// payment/customer/inventory/notification/reporting health endpoints under
// path prefixes. Business logic is intentionally minimal so probes exercise
// Heimdall's real scheduler, not application domains.
package main

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

type mode string

const (
	modeHealthy      mode = "healthy"
	modeSlow         mode = "slow"
	modeUnavailable  mode = "unavailable"
	modeTimeout      mode = "timeout"
	modeIntermittent mode = "intermittent"
)

type serviceState struct {
	Mode     mode `json:"mode"`
	SlowMS   int  `json:"slowMs"`
	FailEvery int `json:"failEvery"` // intermittent: fail 1 of N
	hits     atomic.Uint64
}

type controller struct {
	mu       sync.RWMutex
	services map[string]*serviceState
}

func newController() *controller {
	names := []string{"payment", "customer", "inventory", "notification", "reporting"}
	c := &controller{services: make(map[string]*serviceState, len(names))}
	for _, n := range names {
		c.services[n] = &serviceState{Mode: modeHealthy, SlowMS: 1500, FailEvery: 3}
	}
	return c
}

func (c *controller) get(name string) (*serviceState, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s, ok := c.services[name]
	return s, ok
}

func (c *controller) set(name string, next serviceState) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.services[name]
	if !ok {
		return false
	}
	if next.Mode != "" {
		s.Mode = next.Mode
	}
	if next.SlowMS > 0 {
		s.SlowMS = next.SlowMS
	}
	if next.FailEvery > 0 {
		s.FailEvery = next.FailEvery
	}
	return true
}

func (c *controller) handleHealth(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.get(name)
		if !ok {
			http.NotFound(w, r)
			return
		}
		n := s.hits.Add(1)
		switch s.Mode {
		case modeHealthy:
			writeJSON(w, http.StatusOK, map[string]any{"service": name, "status": "ok"})
		case modeSlow:
			time.Sleep(time.Duration(s.SlowMS) * time.Millisecond)
			writeJSON(w, http.StatusOK, map[string]any{"service": name, "status": "ok", "slowMs": s.SlowMS})
		case modeUnavailable:
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"service": name, "status": "unavailable"})
		case modeTimeout:
			// Exceed typical monitor timeouts; client aborts first.
			time.Sleep(60 * time.Second)
			writeJSON(w, http.StatusOK, map[string]any{"service": name, "status": "late"})
		case modeIntermittent:
			if s.FailEvery > 0 && int(n)%s.FailEvery == 0 {
				writeJSON(w, http.StatusServiceUnavailable, map[string]any{"service": name, "status": "intermittent_fail", "hit": n})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"service": name, "status": "ok", "hit": n})
		default:
			writeJSON(w, http.StatusOK, map[string]any{"service": name, "status": "ok"})
		}
	}
}

func (c *controller) routes() http.Handler {
	mux := http.NewServeMux()
	for name := range c.services {
		mux.HandleFunc("GET /"+name+"/health", c.handleHealth(name))
	}
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	return mux
}

func (c *controller) controlRoutes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/services", func(w http.ResponseWriter, r *http.Request) {
		c.mu.RLock()
		defer c.mu.RUnlock()
		out := make(map[string]any, len(c.services))
		for k, v := range c.services {
			out[k] = map[string]any{"mode": v.Mode, "slowMs": v.SlowMS, "failEvery": v.FailEvery, "hits": v.hits.Load()}
		}
		writeJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("PUT /v1/services/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		var body serviceState
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		switch body.Mode {
		case "", modeHealthy, modeSlow, modeUnavailable, modeTimeout, modeIntermittent:
		default:
			http.Error(w, "unknown mode", http.StatusBadRequest)
			return
		}
		if !c.set(name, body) {
			http.NotFound(w, r)
			return
		}
		s, _ := c.get(name)
		writeJSON(w, http.StatusOK, map[string]any{"service": name, "mode": s.Mode, "slowMs": s.SlowMS, "failEvery": s.FailEvery})
	})
	mux.HandleFunc("POST /v1/reset", func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		for _, s := range c.services {
			s.Mode = modeHealthy
			s.SlowMS = 1500
			s.FailEvery = 3
			s.hits.Store(0)
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "reset"})
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func main() {
	publicAddr := envOr("DEMO_FIXTURE_ADDR", ":80")
	controlAddr := envOr("DEMO_CONTROL_ADDR", "127.0.0.1:9090")

	c := newController()

	publicLn, err := net.Listen("tcp", publicAddr)
	if err != nil {
		log.Fatalf("public listen: %v", err)
	}
	controlLn, err := net.Listen("tcp", controlAddr)
	if err != nil {
		log.Fatalf("control listen: %v", err)
	}

	log.Printf("demo fixtures public=%s control=%s services=%d", publicAddr, controlAddr, len(c.services))
	go func() {
		if err := http.Serve(controlLn, c.controlRoutes()); err != nil {
			log.Fatalf("control serve: %v", err)
		}
	}()
	if err := http.Serve(publicLn, c.routes()); err != nil {
		log.Fatalf("public serve: %v", err)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
