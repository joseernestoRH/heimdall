// Demo Lab webhook receiver with injectable delivery failures (T010 Module H).
package main

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

type delivery struct {
	ID        uint64            `json:"id"`
	At        time.Time         `json:"at"`
	Status    int               `json:"responseStatus"`
	Bytes     int               `json:"bytes"`
	Headers   map[string]string `json:"headers,omitempty"`
	BodyPreview string          `json:"bodyPreview,omitempty"`
}

type receiver struct {
	mu       sync.RWMutex
	failNext atomic.Int64
	mode     string // "ok" | "fail" | "fail_n"
	deliveries []delivery
	seq      atomic.Uint64
}

func (r *receiver) handleHook(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(req.Body, 64*1024))
	status := http.StatusOK
	switch r.currentMode() {
	case "fail":
		status = http.StatusBadGateway
	case "fail_n":
		if r.failNext.Add(-1) >= 0 {
			status = http.StatusBadGateway
		} else {
			r.setMode("ok")
		}
	}
	id := r.seq.Add(1)
	headers := map[string]string{}
	if ct := req.Header.Get("Content-Type"); ct != "" {
		headers["Content-Type"] = ct
	}
	preview := string(body)
	if len(preview) > 256 {
		preview = preview[:256]
	}
	r.mu.Lock()
	r.deliveries = append(r.deliveries, delivery{
		ID: id, At: time.Now().UTC(), Status: status, Bytes: len(body), Headers: headers, BodyPreview: preview,
	})
	if len(r.deliveries) > 500 {
		r.deliveries = r.deliveries[len(r.deliveries)-500:]
	}
	r.mu.Unlock()
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"received":true}`))
}

func (r *receiver) currentMode() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.mode == "" {
		return "ok"
	}
	return r.mode
}

func (r *receiver) setMode(m string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mode = m
}

func main() {
	addr := envOr("DEMO_WEBHOOK_ADDR", ":80")
	controlAddr := envOr("DEMO_WEBHOOK_CONTROL_ADDR", "127.0.0.1:9091")
	r := &receiver{mode: "ok"}

	public := http.NewServeMux()
	public.HandleFunc("POST /heimdall", r.handleHook)
	public.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	control := http.NewServeMux()
	control.HandleFunc("GET /v1/deliveries", func(w http.ResponseWriter, _ *http.Request) {
		r.mu.RLock()
		defer r.mu.RUnlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(r.deliveries)
	})
	control.HandleFunc("POST /v1/fail", func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Mode string `json:"mode"`
			N    int64  `json:"n"`
		}
		_ = json.NewDecoder(req.Body).Decode(&body)
		switch body.Mode {
		case "ok", "fail":
			r.setMode(body.Mode)
		case "fail_n":
			if body.N < 1 {
				body.N = 1
			}
			r.failNext.Store(body.N)
			r.setMode("fail_n")
		default:
			http.Error(w, "mode must be ok|fail|fail_n", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	control.HandleFunc("POST /v1/reset", func(w http.ResponseWriter, _ *http.Request) {
		r.mu.Lock()
		r.deliveries = nil
		r.mode = "ok"
		r.mu.Unlock()
		r.failNext.Store(0)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	cln, err := net.Listen("tcp", controlAddr)
	if err != nil {
		log.Fatalf("control listen: %v", err)
	}
	go func() {
		log.Printf("webhook control on %s", controlAddr)
		log.Fatal(http.Serve(cln, control))
	}()

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	log.Printf("webhook receiver on %s", addr)
	log.Fatal(http.Serve(ln, public))
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
