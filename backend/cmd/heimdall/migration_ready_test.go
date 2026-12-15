package main

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	httpserver "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/http"
)

func TestWatchMigrationReadyOpensGate(t *testing.T) {
	srv := httpserver.NewServer(":0", slog.New(slog.NewTextHandler(io.Discard, nil)), nil, httpserver.AuthDeps{})
	srv.SetReady(false)
	var calls atomic.Int32
	var accept atomic.Bool
	accept.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go watchMigrationReady(ctx, 5*time.Millisecond, srv, func(context.Context) (bool, error) {
		return calls.Add(1) >= 2, nil
	}, slog.New(slog.NewTextHandler(io.Discard, nil)), &accept, nil)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if srv.Ready() {
			accept.Store(false)
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("readiness stayed closed")
}

func TestWatchMigrationReadyStopsOnShutdown(t *testing.T) {
	srv := httpserver.NewServer(":0", slog.New(slog.NewTextHandler(io.Discard, nil)), nil, httpserver.AuthDeps{})
	srv.SetReady(false)
	var accept atomic.Bool
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		watchMigrationReady(ctx, time.Hour, srv, func(context.Context) (bool, error) {
			return false, nil
		}, slog.New(slog.NewTextHandler(io.Discard, nil)), &accept, nil)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("watcher did not return on cancel")
	}
	if srv.Ready() {
		t.Fatal("canceled watcher must not open the gate")
	}
}
