package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	stdhttp "net/http"
	"os"
	"os/signal"
	"syscall"

	httpserver "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/http"
	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/httpprobe"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/config"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "heimdall: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.ValidateDevOwnerAuthBinding(); err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	// Probe client is constructed for T006+ scheduling; no HTTP trigger in T005.
	probe, err := httpprobe.New(httpprobe.Options{
		MaxConcurrent: cfg.ProbeMaxConcurrent,
		TLSInsecure:   cfg.ProbeTLSInsecure,
	})
	if err != nil {
		return fmt.Errorf("probe client: %w", err)
	}
	var _ ports.ProbeClient = probe
	logger.Info("probe client ready",
		"maxConcurrent", cfg.ProbeMaxConcurrent,
		"tlsInsecure", cfg.ProbeTLSInsecure,
		"hosted", cfg.Hosted,
	)

	var monitors *httpserver.MonitorAPI
	if cfg.DevOwnerAuth {
		repo, err := newMonitorRepository(context.Background(), cfg, logger)
		if err != nil {
			return err
		}
		clk := clock.System{}
		ids := idgen.UUID{}
		monitors = &httpserver.MonitorAPI{
			Create: usecases.NewCreateMonitor(repo, clk, ids),
			Get:    usecases.NewGetMonitor(repo),
			List:   usecases.NewListMonitors(repo),
			Update: usecases.NewUpdateMonitor(repo, clk),
			Delete: usecases.NewDeleteMonitor(repo),
		}
		logger.Info("monitor API enabled", "devOwnerAuth", true, "addr", cfg.HTTPAddr)
	} else {
		logger.Info("monitor API disabled; health endpoints only", "devOwnerAuth", false)
	}

	srv := httpserver.NewServer(cfg.HTTPAddr, logger, monitors)

	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.HTTPAddr, err)
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("http server starting", "addr", ln.Addr().String(), "devOwnerAuth", cfg.DevOwnerAuth)
		errCh <- srv.Serve(ln)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, stdhttp.ErrServerClosed) {
			return fmt.Errorf("http server: %w", err)
		}
		return nil
	case sig := <-sigCh:
		logger.Info("shutdown signal received", "signal", sig.String())
	}

	srv.SetReady(false)

	ctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}

	if err := <-errCh; err != nil && !errors.Is(err, stdhttp.ErrServerClosed) {
		return fmt.Errorf("http server: %w", err)
	}

	logger.Info("shutdown complete")
	return nil
}

func newMonitorRepository(ctx context.Context, cfg config.Config, logger *slog.Logger) (ports.MonitorRepository, error) {
	if !cfg.UsesDynamoDBMonitorStore() {
		logger.Info("using in-memory monitor repository", "store", cfg.MonitorStore)
		return memory.NewMonitorRepository(), nil
	}

	clientSettings, err := cfg.DynamoDBClientSettings()
	if err != nil {
		return nil, err
	}

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region:          clientSettings.Region,
		Endpoint:        clientSettings.Endpoint,
		AccessKeyID:     clientSettings.AccessKeyID,
		SecretAccessKey: clientSettings.SecretAccessKey,
	})
	if err != nil {
		return nil, fmt.Errorf("dynamodb client: %w", err)
	}

	if cfg.DynamoDBLocal {
		if err := ddbadapter.EnsureMonitorsTable(ctx, client, cfg.DynamoDBMonitorsTable); err != nil {
			return nil, fmt.Errorf("ensure monitors table: %w", err)
		}
	}

	repo, err := ddbadapter.NewMonitorRepository(client, cfg.DynamoDBMonitorsTable)
	if err != nil {
		return nil, err
	}

	logger.Info("using dynamodb monitor repository",
		"store", cfg.MonitorStore,
		"local", cfg.DynamoDBLocal,
		"endpoint", clientSettings.Endpoint,
		"table", cfg.DynamoDBMonitorsTable,
		"region", clientSettings.Region,
	)
	return repo, nil
}
