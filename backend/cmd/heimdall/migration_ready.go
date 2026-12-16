package main

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	httpserver "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/http"
	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/migration/ownerattr"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/config"
)

func requiresMigrations(cfg config.Config) bool {
	return cfg.Hosted || cfg.MigrationRequired || (cfg.UsesDynamoDBMonitorStore() && !cfg.DynamoDBLocal)
}

type migrationCheck func(context.Context) (bool, error)

func bothVerified(ctx context.Context, incident, quota migrationCheck) (bool, error) {
	if ok, err := incident(ctx); err != nil || !ok {
		return false, err
	}
	return quota(ctx)
}

// Hosted and external DynamoDB always require both durable markers. Only
// local memory fixtures can signal completion by environment or file.
func migrationReadyCheck(cfg config.Config) func(context.Context) (bool, error) {
	var check migrationCheck
	return func(ctx context.Context) (bool, error) {
		if !requiresMigrations(cfg) {
			return true, nil
		}
		if cfg.Hosted && (cfg.DynamoDBLocal || !cfg.UsesDynamoDBMonitorStore() || cfg.DynamoDBEndpoint != "") {
			return false, errors.New("hosted migration verification requires production DynamoDB")
		}
		if !cfg.UsesDynamoDBMonitorStore() {
			return ownerattr.Satisfied(ctx, ownerattr.ReadyQuery{Required: true, CompletedEnv: cfg.MigrationCompleted, MarkerPath: cfg.MigrationMarkerPath, CheckpointURI: cfg.MigrateCheckpointURI})
		}
		ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		if check == nil {
			opened, err := openMigrationMarkers(ctx, cfg)
			if err != nil {
				return false, err
			}
			check = opened
		}
		return check(ctx)
	}
}

func openMigrationMarkers(ctx context.Context, cfg config.Config) (migrationCheck, error) {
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
	repo, err := ddbadapter.NewMonitorRepository(client, cfg.DynamoDBMonitorsTable)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) (bool, error) {
		dataset, err := ddbadapter.MigrationDataset(ctx, client, cfg.DynamoDBMonitorsTable, cfg.DynamoDBIncidentsTable)
		if err != nil {
			return false, err
		}
		return bothVerified(ctx, func(ctx context.Context) (bool, error) {
			return ddbadapter.VerifiedIncidentMigration(ctx, client, cfg.DynamoDBIncidentsTable, dataset)
		}, func(ctx context.Context) (bool, error) {
			quotaDataset, err := ddbadapter.MigrationDataset(ctx, client, cfg.DynamoDBMonitorsTable, cfg.DynamoDBMembershipsTable)
			if err != nil {
				return false, err
			}
			return repo.VerifiedQuotaMigration(ctx, quotaDataset)
		})
	}, nil
}

// watchMigrationReady polls until shutdown or loss of verified evidence.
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
				ok = false
			}
			if srv.Ready() {
				if !ok {
					srv.SetReady(false)
					logger.Warn("migration evidence lost; draining workers")
					return
				}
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
			logger.Info("migration gate open")
			if onOpen != nil {
				onOpen()
			}
		}
	}
}
