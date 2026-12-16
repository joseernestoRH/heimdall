package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	httpserver "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/http"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/config"
)

func TestHostedCannotUseLocalCompletion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "marker")
	if err := os.WriteFile(path, []byte(`{"completed":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Hosted: true, MigrationCompleted: true, MigrationMarkerPath: path, MigrateCheckpointURI: "file://" + path}
	if !requiresMigrations(cfg) {
		t.Fatal("hosted gate disabled")
	}
	if ok, err := migrationReadyCheck(cfg)(context.Background()); ok || err == nil {
		t.Fatal("hosted trusted file or env")
	}
	cfg.MonitorStore = config.MonitorStoreDynamoDB
	cfg.DynamoDBLocal = true
	if ok, err := migrationReadyCheck(cfg)(context.Background()); ok || err == nil {
		t.Fatal("hosted trusted local database")
	}
}

func TestBothMigrationsGateWorkers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httpserver.NewServer(":0", logger, nil, httpserver.AuthDeps{})
	srv.SetReady(false)
	var checks, starts atomic.Int32
	check := func(ctx context.Context) (bool, error) {
		n := checks.Add(1)
		return bothVerified(ctx, func(context.Context) (bool, error) { return n != 1, nil },
			func(context.Context) (bool, error) {
				if n == 3 {
					return false, errors.New("invalid marker")
				}
				return n == 1 || n == 4, nil
			})
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchMigrationReady(ctx, time.Millisecond, srv, check, logger, nil, func() {
			if checks.Load() != 4 || !srv.Ready() {
				t.Error("started without both verified markers")
			}
			starts.Add(1)
		})
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker gate did not close on loss of marker")
	}
	if srv.Ready() || starts.Load() != 1 {
		t.Fatalf("ready=%v starts=%d", srv.Ready(), starts.Load())
	}
}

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
