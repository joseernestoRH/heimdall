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
	pageSize := flag.Int("page-size", 25, "items per atomic page (1-40)")
	maxPages := flag.Int("max-pages", 1000, "maximum pages this invocation")
	resume := flag.Bool("resume", false, "fence the stopped worker and continue its durable checkpoint")
	restart := flag.Bool("restart", false, "discard partial progress under exclusive maintenance")
	newOwner := flag.String("init-owner", "", "provision one new owner after verified migration; never repairs existing owners")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(2)
	}
	if !cfg.UsesDynamoDBMonitorStore() || *deadline <= 0 || flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "reconcile requires HEIMDALL_MONITOR_STORE=dynamodb, a positive deadline and no positional arguments")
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

	dataset, err := ddbadapter.MigrationDataset(ctx, client, cfg.DynamoDBMonitorsTable, cfg.DynamoDBMembershipsTable)
	if err != nil {
		logger.Error("identify migration dataset", "err", err)
		os.Exit(1)
	}
	if *newOwner != "" {
		if *dryRun || *resume || *restart {
			logger.Error("--init-owner cannot be combined with migration flags")
			os.Exit(2)
		}
		if err := repo.InitializeQuotaOwner(ctx, dataset, *newOwner); err != nil {
			logger.Error("quota initialization refused", "err", err)
			os.Exit(1)
		}
		logger.Info("initialized new owner quota")
		return
	}
	role := os.Getenv("HEIMDALL_QUOTA_MIGRATION_ROLE_ARN")
	fence := func(ctx context.Context) (string, error) {
		current, err := ddbadapter.MigrationDataset(ctx, client, cfg.DynamoDBMonitorsTable, cfg.DynamoDBMembershipsTable)
		if err != nil || current != dataset {
			return "", fmt.Errorf("quota dataset missing or changed")
		}
		if cfg.DynamoDBLocal && !cfg.Hosted && settings.IsLocalFixture() {
			return "dynamodb-local", nil
		}
		return ddbadapter.VerifyMaintenancePolicy(ctx, client, cfg.DynamoDBMonitorsTable, role)
	}
	res, err := monitorquota.Run(ctx, repo, monitorquota.Options{
		Dataset: dataset, Memberships: cfg.DynamoDBMembershipsTable, PageSize: *pageSize, MaxPages: *maxPages,
		DryRun: *dryRun, Resume: *resume, Restart: *restart, Fence: fence,
	})
	if err != nil {
		logger.Error("quota reconcile stopped", "err", err, "page", res.Page, "phase", res.Phase)
		os.Exit(1)
	}
	logger.Info("quota reconcile done",
		"owners", res.Owners,
		"monitors", res.Monitors,
		"countersVerified", res.Counters,
		"markedOrWouldMark", res.Marked,
		"verified", res.Verified(dataset),
		"dryRun", *dryRun,
	)
}
