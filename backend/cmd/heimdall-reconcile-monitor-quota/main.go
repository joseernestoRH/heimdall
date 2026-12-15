// Command heimdall-reconcile-monitor-quota rebuilds QUOTA# counters from
// existing monitor rows (pre-T010 Create path). Dry-run reports without writes.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/migration/monitorquota"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/config"
)

func main() {
	dryRun := flag.Bool("dry-run", false, "count and report without writing QUOTA# or quotaCounted")
	deadline := flag.Duration("deadline", 15*time.Minute, "overall wall-clock bound")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(2)
	}
	if !cfg.UsesDynamoDBMonitorStore() {
		fmt.Fprintf(os.Stderr, "reconcile requires HEIMDALL_MONITOR_STORE=dynamodb\n")
		os.Exit(2)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *deadline)
	defer cancel()

	settings, err := cfg.DynamoDBClientSettings()
	if err != nil {
		logger.Error("dynamodb settings", "err", err)
		os.Exit(1)
	}
	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region: settings.Region, Endpoint: settings.Endpoint,
		AccessKeyID: settings.AccessKeyID, SecretAccessKey: settings.SecretAccessKey,
	})
	if err != nil {
		logger.Error("dynamodb client", "err", err)
		os.Exit(1)
	}
	repo, err := ddbadapter.NewMonitorRepository(client, cfg.DynamoDBMonitorsTable)
	if err != nil {
		logger.Error("monitors repo", "err", err)
		os.Exit(1)
	}

	res, err := monitorquota.Run(ctx, repo, *dryRun, logger)
	if err != nil {
		logger.Error("quota reconcile failed", "err", err)
		os.Exit(1)
	}
	logger.Info("quota reconcile done",
		"owners", res.Owners,
		"monitors", res.Monitors,
		"countersWritten", res.CountersWritten,
		"markedCounted", res.MarkedCounted,
		"dryRun", res.DryRun,
	)
}
