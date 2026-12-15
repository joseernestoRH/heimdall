package main

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	httpserver "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/http"
	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/migration/ownerattr"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/config"
)

// migrationReadyCheck evaluates the incident-owner gate. A DynamoDB client is
// opened on the first check that needs it and then reused.
func migrationReadyCheck(cfg config.Config) func(context.Context) (bool, error) {
	var (
		mu     sync.Mutex
		marker ownerattr.MarkerReader
	)
	return func(ctx context.Context) (bool, error) {
		q := ownerattr.ReadyQuery{
			Required:      cfg.MigrationRequired,
			CompletedEnv:  cfg.MigrationCompleted,
			MarkerPath:    cfg.MigrationMarkerPath,
			CheckpointURI: cfg.MigrateCheckpointURI,
		}
		if !cfg.MigrationRequired || !cfg.UsesDynamoDBMonitorStore() {
			return ownerattr.Satisfied(ctx, q)
		}
		mu.Lock()
		if marker == nil {
			opened, err := openMigrationMarkers(ctx, cfg)
			if err != nil {
				mu.Unlock()
				ok, fileErr := ownerattr.Satisfied(ctx, q)
				if fileErr != nil {
					return false, fileErr
				}
				if ok {
					return true, nil
				}
				return false, err
			}
			marker = opened
		}
		q.Dynamo = marker
		mu.Unlock()
		return ownerattr.Satisfied(ctx, q)
	}
}

func openMigrationMarkers(ctx context.Context, cfg config.Config) (ownerattr.MarkerReader, error) {
	settings, err := cfg.DynamoDBClientSettings()
	if err != nil {
		return nil, err
	}
	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region:          settings.Region,
		Endpoint:        settings.Endpoint,
		AccessKeyID:     settings.AccessKeyID,
		SecretAccessKey: settings.SecretAccessKey,
	})
	if err != nil {
		return nil, err
	}
	tables := []string{cfg.DynamoDBIncidentsTable}
	if cfg.MigrateCheckpointURI != "" {
		kind, loc, err := ownerattr.ParseCheckpointURI(cfg.MigrateCheckpointURI)
		if err != nil {
			return nil, err
		}
		if kind == ownerattr.KindDynamoDB && loc != cfg.DynamoDBIncidentsTable {
			tables = append(tables, loc)
		}
	}
	return ddbadapter.NewMigrationMarkers(client, tables)
}

// watchMigrationReady polls until the gate opens or ctx is canceled.
// acceptReady is cleared at shutdown so a late poll cannot mark the
// process ready again. onOpen runs once after SetReady(true) (start scheduler).
func watchMigrationReady(
	ctx context.Context,
	interval time.Duration,
	srv *httpserver.Server,
	check func(context.Context) (bool, error),
	logger *slog.Logger,
	acceptReady *atomic.Bool,
	onOpen func(),
) {
	if interval <= 0 {
		interval = ownerattr.ReadyPollInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			ok, err := check(ctx)
			if err != nil {
				logger.Warn("migration readiness check failed", "err", err)
				continue
			}
			if !ok || ctx.Err() != nil || (acceptReady != nil && !acceptReady.Load()) {
				continue
			}
			srv.SetReady(true)
			if acceptReady != nil && !acceptReady.Load() {
				srv.SetReady(false)
				return
			}
			logger.Info("incident-owner migration gate open")
			if onOpen != nil {
				onOpen()
			}
			return
		}
	}
}
