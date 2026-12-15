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
	"time"

	httpserver "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/http"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/scheduler"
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

	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	probe, err := httpprobe.New(httpprobe.Options{
		MaxConcurrent: cfg.SchedulerWorkers, // single concurrency bound
		TLSInsecure:   cfg.ProbeTLSInsecure,
	})
	if err != nil {
		return fmt.Errorf("probe client: %w", err)
	}

	monitorsRepo, checksRepo, err := newRepositories(rootCtx, cfg, logger)
	if err != nil {
		return err
	}

	clk := clock.System{}
	ids := idgen.UUID{}
	retention := time.Duration(cfg.CheckRetentionDays) * 24 * time.Hour
	runDue := usecases.NewRunDueCheck(monitorsRepo, checksRepo, probe, retention)
	sched := scheduler.New(monitorsRepo, runDue, clk, scheduler.Options{
		Tick:    cfg.SchedulerTick,
		Workers: cfg.SchedulerWorkers,
		Logger:  logger,
	})

	var monitorsAPI *httpserver.MonitorAPI
	if cfg.DevOwnerAuth {
		monitorsAPI = &httpserver.MonitorAPI{
			Create: usecases.NewCreateMonitor(monitorsRepo, clk, ids),
			Get:    usecases.NewGetMonitor(monitorsRepo),
			List:   usecases.NewListMonitors(monitorsRepo),
			Update: usecases.NewUpdateMonitor(monitorsRepo, clk),
			Delete: usecases.NewDeleteMonitor(monitorsRepo),
		}
		logger.Info("monitor API enabled", "devOwnerAuth", true, "addr", cfg.HTTPAddr)
	} else {
		logger.Info("monitor API disabled; health endpoints only", "devOwnerAuth", false)
	}

	srv := httpserver.NewServer(cfg.HTTPAddr, logger, monitorsAPI)

	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.HTTPAddr, err)
	}

	errCh := make(chan error, 2)
	go func() {
		logger.Info("http server starting", "addr", ln.Addr().String(), "devOwnerAuth", cfg.DevOwnerAuth)
		errCh <- srv.Serve(ln)
	}()
	go func() {
		err := sched.Run(rootCtx)
		if err != nil && !errors.Is(err, context.Canceled) {
			errCh <- fmt.Errorf("scheduler: %w", err)
			return
		}
		errCh <- nil
	}()

	logger.Info("probe+scheduler ready",
		"workers", cfg.SchedulerWorkers,
		"tick", cfg.SchedulerTick.String(),
		"checkRetentionDays", cfg.CheckRetentionDays,
		"tlsInsecure", cfg.ProbeTLSInsecure,
		"hosted", cfg.Hosted,
		"note", "single-instance scheduler only until distributed coordination is designed",
	)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case err := <-errCh:
		rootCancel()
		if err != nil && !errors.Is(err, stdhttp.ErrServerClosed) {
			return err
		}
	case sig := <-sigCh:
		logger.Info("shutdown signal received", "signal", sig.String())
		rootCancel()
	}

	srv.SetReady(false)

	ctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}

	// Drain remaining errCh messages from http + scheduler.
	deadline := time.After(cfg.ShutdownTimeout)
	for i := 0; i < 2; i++ {
		select {
		case err := <-errCh:
			if err != nil && !errors.Is(err, stdhttp.ErrServerClosed) && !errors.Is(err, context.Canceled) {
				return err
			}
		case <-deadline:
			logger.Warn("shutdown drain timed out")
			return nil
		}
	}

	logger.Info("shutdown complete")
	return nil
}

func newRepositories(ctx context.Context, cfg config.Config, logger *slog.Logger) (ports.MonitorRepository, ports.CheckRepository, error) {
	if !cfg.UsesDynamoDBMonitorStore() {
		logger.Info("using in-memory repositories", "store", cfg.MonitorStore)
		return memory.NewMonitorRepository(), memory.NewCheckRepository(), nil
	}

	clientSettings, err := cfg.DynamoDBClientSettings()
	if err != nil {
		return nil, nil, err
	}

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region:          clientSettings.Region,
		Endpoint:        clientSettings.Endpoint,
		AccessKeyID:     clientSettings.AccessKeyID,
		SecretAccessKey: clientSettings.SecretAccessKey,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("dynamodb client: %w", err)
	}

	if cfg.DynamoDBLocal {
		if err := ddbadapter.EnsureMonitorsTable(ctx, client, cfg.DynamoDBMonitorsTable); err != nil {
			return nil, nil, fmt.Errorf("ensure monitors table: %w", err)
		}
		if err := ddbadapter.EnsureChecksTable(ctx, client, cfg.DynamoDBChecksTable); err != nil {
			return nil, nil, fmt.Errorf("ensure checks table: %w", err)
		}
	}

	monitors, err := ddbadapter.NewMonitorRepository(client, cfg.DynamoDBMonitorsTable)
	if err != nil {
		return nil, nil, err
	}
	checks, err := ddbadapter.NewCheckRepository(client, cfg.DynamoDBChecksTable)
	if err != nil {
		return nil, nil, err
	}

	logger.Info("using dynamodb repositories",
		"store", cfg.MonitorStore,
		"local", cfg.DynamoDBLocal,
		"endpoint", clientSettings.Endpoint,
		"monitorsTable", cfg.DynamoDBMonitorsTable,
		"checksTable", cfg.DynamoDBChecksTable,
		"region", clientSettings.Region,
	)
	return monitors, checks, nil
}
