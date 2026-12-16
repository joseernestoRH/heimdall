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
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/devfixtures"
	httpserver "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/http"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/scheduler"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/audit"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/authn"
	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/httpprobe"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/webhook"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
	"github.com/joseernestoRH/heimdall/backend/internal/migration/monitorquota"
	"github.com/joseernestoRH/heimdall/backend/internal/migration/ownerattr"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/config"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/otel"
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
	if cfg.Hosted && (cfg.DynamoDBLocal || !cfg.UsesDynamoDBMonitorStore() || cfg.DynamoDBEndpoint != "") {
		return errors.New("hosted migrations require production DynamoDB")
	}
	cfg.MigrationRequired = requiresMigrations(cfg)
	if cfg.WebhookURL != "" {
		if err := netpolicy.ValidateMonitorURL(cfg.WebhookURL); err != nil {
			return fmt.Errorf("%s: %w", "HEIMDALL_WEBHOOK_URL", err)
		}
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	shutdownTel, err := otel.Setup(rootCtx, otel.Config{ServiceName: "heimdall", Endpoint: cfg.OTELEndpoint}, logger)
	if err != nil {
		return fmt.Errorf("opentelemetry: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdownTel(shutdownCtx); err != nil {
			logger.Warn("opentelemetry shutdown", "error", err)
		}
	}()

	demoAllow, err := cfg.DemoAllowlist()
	if err != nil {
		return fmt.Errorf("demo allowlist: %w", err)
	}
	probe, err := newProbeClient(cfg, demoAllow)
	if err != nil {
		return fmt.Errorf("probe client: %w", err)
	}

	monitorsRepo, checksRepo, incidentsRepo, err := newRepositories(rootCtx, cfg, logger)
	if err != nil {
		return err
	}

	clk := clock.System{}
	ids := idgen.UUID{}
	retention := time.Duration(cfg.CheckRetentionDays) * 24 * time.Hour

	evaluate := usecases.NewEvaluateIncident(checksRepo, incidentsRepo, clk, usecases.EvaluateIncidentOptions{
		Monitors:     monitorsRepo,
		OpenAfter:    cfg.IncidentOpenAfter,
		ResolveAfter: cfg.IncidentResolveAfter,
		WebhookURL:   cfg.WebhookURL,
		Lookback:     retention,
	})
	runDue := usecases.NewRunDueCheckWithIncidents(checksRepo, probe, clk, retention, cfg.ShutdownTimeout, evaluate)

	var notify ports.NotificationPort
	if cfg.WebhookURL != "" {
		wh, err := newWebhookClient(cfg, demoAllow)
		if err != nil {
			return fmt.Errorf("webhook client: %w", err)
		}
		notify = wh
	}
	deliver := usecases.NewDeliverAlerts(incidentsRepo, notify, clk, usecases.DeliverAlertsOptions{
		WebhookURL:  cfg.WebhookURL,
		MaxAttempts: cfg.WebhookMaxAttempts,
		BackoffBase: cfg.WebhookBackoffBase,
		BackoffMax:  cfg.WebhookBackoffMax,
	})

	if cfg.DevFixtures != "" {
		// Fixture incidents enqueue outbox events toward a reserved .invalid
		// hook so delivery status is visible; the outbox poller never runs
		// because fixtures require the scheduler to be disabled.
		fixtureEval := usecases.NewEvaluateIncident(checksRepo, incidentsRepo, clk, usecases.EvaluateIncidentOptions{
			Monitors:     monitorsRepo,
			OpenAfter:    cfg.IncidentOpenAfter,
			ResolveAfter: cfg.IncidentResolveAfter,
			WebhookURL:   "https://hooks.fixture.invalid/heimdall",
			Lookback:     retention,
		})
		seeded, err := devfixtures.Seed(rootCtx, cfg.DevFixtures, devfixtures.Deps{
			Monitors: monitorsRepo, Checks: checksRepo, Evaluate: fixtureEval, Retention: retention,
		}, clk.Now())
		if err != nil {
			return fmt.Errorf("seed dev fixtures: %w", err)
		}
		logger.Warn("DEV FIXTURES LOADED: synthetic data, local development only",
			"scenario", cfg.DevFixtures, "monitors", seeded.Monitors, "checks", seeded.Checks,
			"owners", []string{devfixtures.PrimaryOwner, devfixtures.SecondaryOwner})
	}

	enableAPI := cfg.AuthMode == config.AuthModeDev || cfg.AuthMode == config.AuthModeOIDC
	var monitorsAPI *httpserver.MonitorAPI
	if enableAPI {
		monitorsAPI = &httpserver.MonitorAPI{
			Create:  usecases.NewCreateMonitor(monitorsRepo, clk, ids, cfg.OwnerMonitorQuota),
			Get:     usecases.NewGetMonitor(monitorsRepo),
			List:    usecases.NewListMonitors(monitorsRepo),
			Update:  usecases.NewUpdateMonitor(monitorsRepo, clk),
			Delete:  usecases.NewDeleteMonitor(monitorsRepo),
			Checks:  usecases.NewListMonitorChecks(monitorsRepo, checksRepo, clk, retention),
			Summary: usecases.NewGetMonitorSummary(monitorsRepo, checksRepo, clk, retention),

			Incidents:        usecases.NewListIncidents(incidentsRepo, monitorsRepo),
			Incident:         usecases.NewGetIncident(incidentsRepo, incidentsRepo, monitorsRepo),
			MonitorIncidents: usecases.NewListMonitorIncidents(incidentsRepo, monitorsRepo, clk),
			Overview:         usecases.NewGetOverview(monitorsRepo, checksRepo, incidentsRepo, clk, retention, usecases.DefaultOverviewLimits()),
		}
		logger.Info("monitor API enabled", "authMode", cfg.AuthMode, "addr", cfg.HTTPAddr)
	} else {
		logger.Info("monitor API disabled; health endpoints only", "authMode", cfg.AuthMode)
	}

	authDeps, err := buildAuthDeps(rootCtx, cfg, logger)
	if err != nil {
		return err
	}
	if cfg.MigrateCheckpointURI != "" {
		if _, _, err := ownerattr.ParseCheckpointURI(cfg.MigrateCheckpointURI); err != nil {
			return err
		}
	}
	readyCheck := migrationReadyCheck(cfg)
	satisfied, readyErr := readyCheck(rootCtx)
	if readyErr != nil {
		logger.Warn("migration readiness check failed", "err", readyErr)
		satisfied = false
	}
	srv := httpserver.NewServer(cfg.HTTPAddr, logger, monitorsAPI, authDeps, httpserver.ServerOptions{
		RateLimitRPS:   cfg.RateLimitRPS,
		RateLimitBurst: cfg.RateLimitBurst,
	})
	// Close the gate before Serve when migration is required and unfinished.
	// NewServer defaults to ready so local and test processes stay unchanged.
	var acceptReady atomic.Bool
	acceptReady.Store(true)
	srv.SetReady(ownerattr.InitialReady(cfg.MigrationRequired, satisfied))

	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.HTTPAddr, err)
	}

	type result struct {
		name string
		err  error
	}
	errCh := make(chan result, 8)
	var bg sync.WaitGroup
	var firstErr atomic.Value // error

	track := func(name string, fn func() error) {
		bg.Add(1)
		go func() {
			defer bg.Done()
			if err := fn(); err != nil &&
				!errors.Is(err, stdhttp.ErrServerClosed) &&
				!errors.Is(err, context.Canceled) {
				firstErr.CompareAndSwap(nil, fmt.Errorf("%s: %w", name, err))
			}
			select {
			case errCh <- result{name: name, err: err}:
			default:
			}
		}()
	}

	track("http", func() error {
		logger.Info("http server starting", "addr", ln.Addr().String(), "devOwnerAuth", cfg.DevOwnerAuth)
		return srv.Serve(ln)
	})

	var startScheduler sync.Once
	startSchedulerWorkers := func() {
		startScheduler.Do(func() {
			if !cfg.SchedulerEnabled {
				logger.Info("scheduler disabled", "hint", "set HEIMDALL_SCHEDULER_ENABLED=true to start")
				return
			}
			logger.Info("starting scheduler after migration gate")
			sched := scheduler.New(monitorsRepo, runDue, clk, scheduler.Options{
				Tick: cfg.SchedulerTick, Workers: cfg.SchedulerWorkers, Logger: logger,
			})
			track("scheduler", func() error { return sched.Run(rootCtx) })
			outbox := scheduler.NewOutboxPoller(deliver, scheduler.OutboxOptions{
				Tick: cfg.SchedulerTick, Logger: logger,
			})
			track("outbox", func() error { return outbox.Run(rootCtx) })
			reconciler := scheduler.NewIncidentReconciler(
				usecases.NewReconcileIncidents(monitorsRepo, evaluate, cfg.IncidentReconcileBatch),
				scheduler.ReconcilerOptions{Interval: cfg.IncidentReconcileInterval, Logger: logger},
			)
			track("incident-reconciler", func() error { return reconciler.Run(rootCtx) })
		})
	}

	if srv.Ready() {
		startSchedulerWorkers()
	} else {
		logger.Warn("readiness closed until migrations are verified; scheduler deferred")
	}
	if cfg.MigrationRequired {
		// Keep the watcher in the wait group while it can still launch workers.
		// Loss of previously verified evidence closes admission and drains the
		// process. Its replacement starts behind the same closed gate.
		track("migration gate", func() error {
			watchMigrationReady(rootCtx, ownerattr.ReadyPollInterval, srv, readyCheck, logger, &acceptReady, startSchedulerWorkers)
			return nil
		})
	}

	logger.Info("runtime ready",
		"schedulerEnabled", cfg.SchedulerEnabled,
		"schedulerDeferred", cfg.MigrationRequired && !srv.Ready(),
		"workers", cfg.SchedulerWorkers,
		"tick", cfg.SchedulerTick.String(),
		"checkRetentionDays", cfg.CheckRetentionDays,
		"incidentOpenAfter", cfg.IncidentOpenAfter,
		"incidentResolveAfter", cfg.IncidentResolveAfter,
		"webhookConfigured", cfg.WebhookURL != "",
		"webhookMaxAttempts", cfg.WebhookMaxAttempts,
		"webhookDestination", incident.DestinationID(cfg.WebhookURL),
		"incidentReconcileInterval", cfg.IncidentReconcileInterval.String(),
		"incidentReconcileBatch", cfg.IncidentReconcileBatch,
		"tlsInsecure", cfg.ProbeTLSInsecure,
		"hosted", cfg.Hosted,
		"authMode", cfg.AuthMode,
		"demoLab", cfg.DemoLab,
		"note", "single-instance scheduler/outbox; webhook delivery is at-least-once",
	)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case res := <-errCh:
		acceptReady.Store(false)
		rootCancel()
		if res.err != nil && !errors.Is(res.err, stdhttp.ErrServerClosed) && !errors.Is(res.err, context.Canceled) {
			return fmt.Errorf("%s: %w", res.name, res.err)
		}
	case sig := <-sigCh:
		logger.Info("shutdown signal received", "signal", sig.String())
		acceptReady.Store(false)
		rootCancel()
	}

	srv.SetReady(false)

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}

	done := make(chan struct{})
	go func() {
		bg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-shutdownCtx.Done():
		logger.Warn("shutdown drain timed out")
		return fmt.Errorf("graceful shutdown exceeded deadline (%s): %w", cfg.ShutdownTimeout, shutdownCtx.Err())
	}

	if v := firstErr.Load(); v != nil {
		return v.(error)
	}
	logger.Info("shutdown complete")
	return nil
}

// incidentStore is implemented by both incident adapters (write + read ports).
type incidentStore interface {
	ports.IncidentRepository
	ports.IncidentReader
}

func newProbeClient(cfg config.Config, allow *netpolicy.Allowlist) (*httpprobe.Client, error) {
	opts := httpprobe.Options{
		MaxConcurrent: cfg.SchedulerWorkers,
		TLSInsecure:   cfg.ProbeTLSInsecure,
	}
	if cfg.DemoLab {
		return httpprobe.NewDemo(opts, allow)
	}
	return httpprobe.New(opts)
}

func newWebhookClient(cfg config.Config, allow *netpolicy.Allowlist) (*webhook.Client, error) {
	if cfg.DemoLab {
		return webhook.NewDemo(webhook.Options{}, allow)
	}
	return webhook.New(webhook.Options{})
}

func newOIDCVerifier(ctx context.Context, cfg config.Config) (*authn.JWTVerifier, error) {
	var last error
	for attempt := 1; attempt <= 30; attempt++ {
		verifier, err := authn.NewJWTVerifier(ctx, authn.JWTConfig{
			Issuer:   cfg.OIDCIssuer,
			Audience: cfg.OIDCAudience,
			JWKSURL:  cfg.OIDCJWKSURL,
		})
		if err == nil {
			return verifier, nil
		}
		last = err
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return nil, last
}

func buildAuthDeps(ctx context.Context, cfg config.Config, logger *slog.Logger) (httpserver.AuthDeps, error) {
	auditor := audit.NewSlogAuditor(logger)
	switch cfg.AuthMode {
	case config.AuthModeDev:
		return httpserver.AuthDeps{Mode: httpserver.AuthModeDev, Auditor: auditor}, nil
	case config.AuthModeOIDC:
		verifier, err := newOIDCVerifier(ctx, cfg)
		if err != nil {
			return httpserver.AuthDeps{}, fmt.Errorf("oidc verifier: %w", err)
		}
		members, err := newMembershipStore(ctx, cfg, logger)
		if err != nil {
			return httpserver.AuthDeps{}, err
		}
		return httpserver.AuthDeps{
			Mode:        httpserver.AuthModeOIDC,
			Verifier:    verifier,
			Memberships: members,
			Auditor:     auditor,
		}, nil
	default:
		// Health-only: any accidental protected route denies.
		return httpserver.AuthDeps{Auditor: auditor}, nil
	}
}

func newMembershipStore(ctx context.Context, cfg config.Config, logger *slog.Logger) (ports.MembershipStore, error) {
	store := cfg.MembershipStore
	if store == "" {
		store = config.MembershipStoreMemory
	}
	if store == config.MembershipStoreMemory {
		if cfg.Hosted && cfg.AuthMode == config.AuthModeOIDC {
			return nil, fmt.Errorf("refusing to start: hosted OIDC requires HEIMDALL_MEMBERSHIP_STORE=dynamodb")
		}
		members := memory.NewMembershipStore()
		for _, g := range cfg.Memberships {
			members.Grant(g.Subject, g.OwnerID, g.Role)
		}
		if len(cfg.Memberships) == 0 {
			logger.Warn("OIDC membership store is empty; unknown subjects are denied until HEIMDALL_MEMBERSHIPS is set")
		}
		return members, nil
	}
	if store != config.MembershipStoreDynamoDB {
		return nil, fmt.Errorf("invalid HEIMDALL_MEMBERSHIP_STORE %q", store)
	}
	if !cfg.UsesDynamoDBMonitorStore() {
		return nil, fmt.Errorf("membership store dynamodb requires HEIMDALL_MONITOR_STORE=dynamodb")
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
		return nil, err
	}
	if cfg.DynamoDBLocal {
		if err := ddbadapter.EnsureMembershipsTable(ctx, client, cfg.DynamoDBMembershipsTable); err != nil {
			return nil, fmt.Errorf("ensure memberships table: %w", err)
		}
	}
	ms := ddbadapter.NewMembershipStore(client, cfg.DynamoDBMembershipsTable)
	// Env grants seed memory. On DynamoDB they sync only during local demo startup.
	// Hosted reads the table and does not write this list.
	if cfg.DynamoDBLocal && cfg.DemoLab && !cfg.Hosted {
		if !clientSettings.IsLocalFixture() {
			return nil, errors.New("demo quota setup requires isolated DynamoDB Local")
		}
		for _, g := range cfg.Memberships {
			if err := ms.Put(ctx, g.Subject, g.OwnerID, g.Role); err != nil {
				return nil, fmt.Errorf("sync demo membership: %w", err)
			}
		}
		logger.Info("demo memberships synced into dynamodb", "grants", len(cfg.Memberships))
		// The isolated demo has no operator to provision its first owners.
		// Run the same bounded conversion before serving the seed, never on POST.
		repo, err := ddbadapter.NewMonitorRepository(client, cfg.DynamoDBMonitorsTable)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		dataset, err := ddbadapter.MigrationDataset(ctx, client, cfg.DynamoDBMonitorsTable, cfg.DynamoDBMembershipsTable)
		if err != nil {
			return nil, err
		}
		verified, err := repo.VerifiedQuotaMigration(ctx, dataset)
		if err != nil {
			return nil, err
		}
		if !verified {
			_, err = monitorquota.Run(ctx, repo, monitorquota.Options{
				Dataset: dataset, Memberships: cfg.DynamoDBMembershipsTable, PageSize: 25, MaxPages: 100,
				Fence: func(context.Context) (string, error) { return "dynamodb-local", nil },
			})
			if err != nil {
				return nil, fmt.Errorf("initialize demo quotas: %w", err)
			}
		}
	} else if len(cfg.Memberships) > 0 {
		logger.Warn("ignoring HEIMDALL_MEMBERSHIPS; DynamoDB membership rows are authoritative", "grants", len(cfg.Memberships))
	}
	logger.Info("using dynamodb membership store", "table", cfg.DynamoDBMembershipsTable)
	return ms, nil
}

func newRepositories(ctx context.Context, cfg config.Config, logger *slog.Logger) (ports.MonitorRepository, ports.CheckRepository, incidentStore, error) {
	if !cfg.UsesDynamoDBMonitorStore() {
		logger.Info("using in-memory repositories", "store", cfg.MonitorStore)
		checks := memory.NewCheckRepository()
		if cfg.DevFixtures != "" {
			checks = memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{
				MaxRecordsPerMonitor: devfixtures.MinChecksPerMonitor,
				MaxRecordsTotal:      devfixtures.MinChecksTotal,
			})
		}
		return memory.NewMonitorRepository(), checks, memory.NewIncidentRepository(), nil
	}

	clientSettings, err := cfg.DynamoDBClientSettings()
	if err != nil {
		return nil, nil, nil, err
	}

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region:          clientSettings.Region,
		Endpoint:        clientSettings.Endpoint,
		AccessKeyID:     clientSettings.AccessKeyID,
		SecretAccessKey: clientSettings.SecretAccessKey,
	})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("dynamodb client: %w", err)
	}

	if cfg.DynamoDBLocal {
		if err := ddbadapter.EnsureMonitorsTable(ctx, client, cfg.DynamoDBMonitorsTable); err != nil {
			return nil, nil, nil, fmt.Errorf("ensure monitors table: %w", err)
		}
		if err := ddbadapter.EnsureDueIndex(ctx, client, cfg.DynamoDBMonitorsTable); err != nil {
			return nil, nil, nil, fmt.Errorf("ensure due index: %w", err)
		}
		if err := ddbadapter.EnsureChecksTable(ctx, client, cfg.DynamoDBChecksTable); err != nil {
			return nil, nil, nil, fmt.Errorf("ensure checks table: %w", err)
		}
		if err := ddbadapter.EnsureIncidentsTable(ctx, client, cfg.DynamoDBIncidentsTable); err != nil {
			return nil, nil, nil, fmt.Errorf("ensure incidents table: %w", err)
		}
		if err := ddbadapter.EnsureAlertEventsTable(ctx, client, cfg.DynamoDBAlertEventsTable); err != nil {
			return nil, nil, nil, fmt.Errorf("ensure alert events table: %w", err)
		}
	}

	monitors, err := ddbadapter.NewMonitorRepository(client, cfg.DynamoDBMonitorsTable)
	if err != nil {
		return nil, nil, nil, err
	}
	if requiresMigrations(cfg) {
		monitors.RequireVerifiedMigrations(cfg.DynamoDBIncidentsTable)
	}
	checks, err := ddbadapter.NewCheckRepository(client, cfg.DynamoDBChecksTable)
	if err != nil {
		return nil, nil, nil, err
	}
	incidents, err := ddbadapter.NewIncidentRepository(client, cfg.DynamoDBIncidentsTable, cfg.DynamoDBAlertEventsTable)
	if err != nil {
		return nil, nil, nil, err
	}
	incidents.SetMonitorOwnerLookup(func(ctx context.Context, monitorID string) (string, error) {
		m, err := monitors.GetByID(ctx, monitorID)
		if err != nil {
			return "", err
		}
		return m.OwnerID, nil
	})
	if cfg.DynamoDBLocal {
		if err := reconcileIncidentOwners(ctx, incidents, logger); err != nil {
			return nil, nil, nil, fmt.Errorf("reconcile incident owners: %w", err)
		}
	}

	logger.Info("using dynamodb repositories",
		"store", cfg.MonitorStore,
		"local", cfg.DynamoDBLocal,
		"endpoint", clientSettings.Endpoint,
		"monitorsTable", cfg.DynamoDBMonitorsTable,
		"checksTable", cfg.DynamoDBChecksTable,
		"incidentsTable", cfg.DynamoDBIncidentsTable,
		"alertEventsTable", cfg.DynamoDBAlertEventsTable,
		"region", clientSettings.Region,
	)
	return monitors, checks, incidents, nil
}

// incidentOwnerReconcileTimeout bounds the entire pre-T009 owner backfill so a
// large table cannot hang process startup indefinitely.
const incidentOwnerReconcileTimeout = 2 * time.Minute

// reconcileIncidentOwners runs the bounded, idempotent pre-T009 owner backfill
// until the scan cursor is exhausted (DynamoDB Local / tests only). Unresolved
// conditional conflicts after per-row retry are reported as an error.
func reconcileIncidentOwners(ctx context.Context, r ports.IncidentOwnerReconciler, logger *slog.Logger) error {
	ctx, cancel := context.WithTimeout(ctx, incidentOwnerReconcileTimeout)
	defer cancel()

	cursor := ""
	var updated, skipped, conflicts int
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("incident owner reconcile deadline exceeded after updated=%d unattributable=%d conflicts=%d: %w",
				updated, skipped, conflicts, err)
		}
		page, err := r.ReconcileMissingOwnerAttributes(ctx, cursor, 100)
		if err != nil {
			return err
		}
		updated += page.Updated
		skipped += page.SkippedUnattributable
		conflicts += page.Conflicts
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cursor {
			return fmt.Errorf("incident owner reconcile repeated cursor %q", cursor)
		}
		cursor = page.NextCursor
	}
	if updated > 0 || skipped > 0 || conflicts > 0 {
		logger.Info("reconciled incident owner attributes",
			"updated", updated, "unattributable", skipped, "conflicts", conflicts)
	}
	if conflicts > 0 {
		return fmt.Errorf("incident owner reconcile left %d unresolved conditional conflicts (updated=%d unattributable=%d); re-run migration before relying on owner indexes",
			conflicts, updated, skipped)
	}
	return nil
}
