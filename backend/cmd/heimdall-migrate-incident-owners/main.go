// Command heimdall-migrate-incident-owners runs the production incident owner
// attribute backfill (T010). It verifies owner GSIs are ACTIVE, persists a
// checkpoint after every successful page, and writes a completion marker when
// the scan finishes with zero conflicts.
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

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/migration/ownerattr"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/config"
	platformotel "github.com/joseernestoRH/heimdall/backend/internal/platform/otel"
)

func main() {
	dryRun := flag.Bool("dry-run", false, "scan and report without writing incident attributes")
	pageSize := flag.Int("page-size", 100, "DynamoDB Scan Limit per page")
	deadline := flag.Duration("deadline", 30*time.Minute, "overall wall-clock bound")
	cursorFlag := flag.String("resume-cursor", "", "optional cursor override; empty uses the durable checkpoint")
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
	if *pageSize <= 0 {
		fmt.Fprintf(os.Stderr, "page-size must be greater than zero\n")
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

	kind, loc, err := ownerattr.ParseCheckpointURI(cfg.MigrateCheckpointURI)
	if err != nil {
		logger.Error("checkpoint uri", "err", err)
		os.Exit(2)
	}
	store, err := openCheckpointStore(client, kind, loc)
	if err != nil {
		logger.Error("checkpoint store", "err", err)
		os.Exit(1)
	}

	before, err := ddbadapter.RequireIncidentOwnerIndexesActive(ctx, client, cfg.DynamoDBIncidentsTable)
	if err != nil {
		logger.Error("owner GSIs are not ACTIVE; migration not started", "err", err, "table", cfg.DynamoDBIncidentsTable)
		os.Exit(1)
	}
	logger.Info("owner GSIs ACTIVE",
		"table", before.TableName,
		"tableStatus", before.TableStatus,
		"tableItemCount", before.ItemCount,
		"ownerOpenedAtItemCount", before.Count(ddbadapter.IncidentOwnerIndexName),
		"ownerOpenItemCount", before.Count(ddbadapter.IncidentOpenOwnerIndexName),
		"itemCountNote", "DescribeTable ItemCount is approximate",
	)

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

	marker, err := completionMarker(client, cfg, kind, loc)
	if err != nil {
		logger.Error("completion marker", "err", err)
		os.Exit(2)
	}

	summary, runErr := ownerattr.Run(ctx, ownerattr.Options{
		DryRun:       *dryRun,
		PageSize:     *pageSize,
		ResumeCursor: *cursorFlag,
		Store:        store,
		Reconciler:   incidents,
		Marker:       marker,
		Logger:       logger,
	})

	descCtx, descCancel := context.WithTimeout(context.Background(), 10*time.Second)
	after, descErr := ddbadapter.RequireIncidentOwnerIndexesActive(descCtx, client, cfg.DynamoDBIncidentsTable)
	descCancel()
	if descErr != nil {
		logger.Error("post-migration describe", "err", descErr)
	}
	args := []any{
		"examined", summary.Examined,
		"updated", summary.Updated,
		"unattributable", summary.Unattributable,
		"conflicts", summary.Conflicts,
		"cursor", summary.Cursor,
		"completed", summary.Completed,
		"dryRun", summary.DryRun,
	}
	if descErr == nil {
		args = append(args,
			"tableItemCount", after.ItemCount,
			"ownerOpenedAtItemCount", after.Count(ddbadapter.IncidentOwnerIndexName),
			"ownerOpenItemCount", after.Count(ddbadapter.IncidentOpenOwnerIndexName),
			"itemCountNote", "DescribeTable ItemCount is approximate",
		)
	}
	logger.Info("migration summary", args...)
	platformotel.ObserveMigrationProgress(context.Background(),
		int64(summary.Examined), int64(summary.Updated), int64(summary.Conflicts))
	if runErr != nil {
		logger.Error("migration failed", "err", runErr)
		os.Exit(1)
	}
}

func openCheckpointStore(client *dynamodb.Client, kind ownerattr.Kind, loc string) (ownerattr.Store, error) {
	switch kind {
	case ownerattr.KindFile:
		return ownerattr.FileStore{Path: loc}, nil
	case ownerattr.KindDynamoDB:
		inner, err := ddbadapter.NewMigrationStore(client, loc)
		if err != nil {
			return nil, err
		}
		return ddbCheckpointStore{inner: inner}, nil
	default:
		return nil, fmt.Errorf("unsupported checkpoint kind %q", kind)
	}
}

func completionMarker(client *dynamodb.Client, cfg config.Config, kind ownerattr.Kind, loc string) (ownerattr.CompletionMarker, error) {
	tables := []string{cfg.DynamoDBIncidentsTable}
	if kind == ownerattr.KindDynamoDB && loc != cfg.DynamoDBIncidentsTable {
		tables = append(tables, loc)
	}
	markers, err := ddbadapter.NewMigrationMarkers(client, tables)
	if err != nil {
		return nil, err
	}
	var out ownerattr.Markers
	out = append(out, ownerattr.MarkerFunc(func(ctx context.Context, summary ownerattr.Summary) error {
		return markers.PutCompleted(ctx, ddbadapter.MigrationRecord{
			Examined:       summary.Examined,
			Updated:        summary.Updated,
			Unattributable: summary.Unattributable,
			Conflicts:      summary.Conflicts,
			Completed:      true,
		})
	}))
	if path := cfg.MigrationMarkerPath; path != "" {
		if kind == ownerattr.KindFile && path == loc {
			return out, nil
		}
		out = append(out, ownerattr.FileMarker{Path: path})
	}
	return out, nil
}

type ddbCheckpointStore struct {
	inner *ddbadapter.MigrationStore
}

func (s ddbCheckpointStore) Load(ctx context.Context) (ownerattr.Checkpoint, bool, error) {
	rec, found, err := s.inner.LoadCheckpoint(ctx)
	if err != nil || !found {
		return ownerattr.Checkpoint{}, false, err
	}
	return ownerattr.Checkpoint{
		Cursor:         rec.Cursor,
		Examined:       rec.Examined,
		Updated:        rec.Updated,
		Unattributable: rec.Unattributable,
		Conflicts:      rec.Conflicts,
		Completed:      rec.Completed,
		DryRun:         rec.DryRun,
		UpdatedAt:      rec.UpdatedAt,
	}, true, nil
}

func (s ddbCheckpointStore) Save(ctx context.Context, cp ownerattr.Checkpoint) error {
	return s.inner.SaveCheckpoint(ctx, ddbadapter.MigrationRecord{
		Cursor:         cp.Cursor,
		Examined:       cp.Examined,
		Updated:        cp.Updated,
		Unattributable: cp.Unattributable,
		Conflicts:      cp.Conflicts,
		Completed:      cp.Completed,
		DryRun:         cp.DryRun,
		UpdatedAt:      cp.UpdatedAt,
	})
}
