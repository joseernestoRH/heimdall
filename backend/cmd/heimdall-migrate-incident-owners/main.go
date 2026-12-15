// Command heimdall-migrate-incident-owners runs the production incident owner
// attribute backfill (T010). Supports dry-run, resumable cursors and deadlines.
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
	"github.com/joseernestoRH/heimdall/backend/internal/platform/config"
)

func main() {
	dryRun := flag.Bool("dry-run", false, "scan and report without writing")
	pageSize := flag.Int("page-size", 100, "DynamoDB Scan Limit per page")
	deadline := flag.Duration("deadline", 30*time.Minute, "overall wall-clock bound")
	cursorFlag := flag.String("resume-cursor", "", "opaque NextCursor from a prior run")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(2)
	}
	if !cfg.UsesDynamoDBMonitorStore() {
		fmt.Fprintf(os.Stderr, "migration requires HEIMDALL_MONITOR_STORE=dynamodb\n")
		os.Exit(2)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *deadline)
	defer cancel()

	clientSettings, err := cfg.DynamoDBClientSettings()
	if err != nil {
		logger.Error("dynamodb settings", "err", err)
		os.Exit(1)
	}
	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region: clientSettings.Region, Endpoint: clientSettings.Endpoint,
		AccessKeyID: clientSettings.AccessKeyID, SecretAccessKey: clientSettings.SecretAccessKey,
	})
	if err != nil {
		logger.Error("dynamodb client", "err", err)
		os.Exit(1)
	}
	monitors, err := ddbadapter.NewMonitorRepository(client, cfg.DynamoDBMonitorsTable)
	if err != nil {
		logger.Error("monitors repo", "err", err)
		os.Exit(1)
	}
	incidents, err := ddbadapter.NewIncidentRepository(client, cfg.DynamoDBIncidentsTable, cfg.DynamoDBAlertEventsTable)
	if err != nil {
		logger.Error("incidents repo", "err", err)
		os.Exit(1)
	}
	incidents.SetMonitorOwnerLookup(func(ctx context.Context, monitorID string) (string, error) {
		m, err := monitors.GetByID(ctx, monitorID)
		if err != nil {
			return "", err
		}
		return m.OwnerID, nil
	})
	incidents.SetDryRun(*dryRun)

	cur := *cursorFlag
	var updated, skipped, conflicts, examined int
	for {
		if err := ctx.Err(); err != nil {
			logger.Error("deadline or cancel", "err", err, "cursor", cur, "updated", updated, "conflicts", conflicts)
			os.Exit(1)
		}
		page, err := incidents.ReconcileMissingOwnerAttributes(ctx, cur, *pageSize)
		if err != nil {
			logger.Error("reconcile", "err", err)
			os.Exit(1)
		}
		updated += page.Updated
		skipped += page.SkippedUnattributable
		conflicts += page.Conflicts
		examined += page.Examined
		logger.Info("migrate page",
			"examined", page.Examined, "updated", page.Updated,
			"unattributable", page.SkippedUnattributable, "conflicts", page.Conflicts,
			"next", page.NextCursor, "dryRun", *dryRun)
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cur {
			logger.Error("repeated cursor", "cursor", cur)
			os.Exit(1)
		}
		cur = page.NextCursor
	}
	if !*dryRun && conflicts > 0 {
		logger.Error("unresolved conflicts remain", "conflicts", conflicts, "updated", updated, "unattributable", skipped)
		os.Exit(1)
	}
	logger.Info("migration complete", "examined", examined, "updated", updated, "unattributable", skipped, "dryRun", *dryRun)
}
