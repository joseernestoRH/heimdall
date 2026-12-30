package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	stdhttp "net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/devfixtures"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/grpcagent"
	httpserver "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/http"
	otlpingest "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/otlp"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/scheduler"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/agentpki"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/audit"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/authn"
	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/httpprobe"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/localseal"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/synthprobe"
	telemetryadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/telemetry"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/webhook"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	agentuc "github.com/joseernestoRH/heimdall/backend/internal/application/usecases/agents"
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

	secretRepo, seal, err := newSecretRuntime(rootCtx, cfg, logger)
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
	runDue.WithProbeRegistry(newSynthRegistry(probe, demoAllow, &synthprobe.SealedHeaderResolver{Repo: secretRepo, Seal: seal}))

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
	var agentsAPI *httpserver.AgentsAPI
	var secretsAPI *httpserver.SecretsAPI
	var telemetryAPI *httpserver.TelemetryAPI
	var apmQuery *usecases.APMQuery
	var logQuery *usecases.LogQuery
	var infraQuery *usecases.InfraQuery
	agents, err := newAgentStack(rootCtx, cfg, monitorsRepo, checksRepo, logger)
	if err != nil {
		return err
	}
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
		if agents != nil {
			monitorsAPI.AuthorizeAgent = func(ctx context.Context, ownerID, agentID string) error {
				return agentuc.AuthorizeBinding(ctx, agents.agents, ownerID, agentID)
			}
			agentsAPI = &httpserver.AgentsAPI{
				Create:      agentuc.NewCreate(agents.agents, ids, clk),
				Get:         agentuc.NewGet(agents.agents),
				List:        agentuc.NewList(agents.agents),
				CreateGrant: agentuc.NewCreateGrant(agents.agents, agents.enroll, clk),
				Revoke:      agentuc.NewRevoke(agents.agents, agents.sess),
				Jobs:        agents.jobs,
				Monitors:    monitorsRepo,
				Clock:       clk,
			}
		}
		if secretRepo != nil && seal != nil {
			secretsAPI = &httpserver.SecretsAPI{Service: usecases.NewSecretService(secretRepo, seal, clk, ids)}
		}
		if credRepo, err := newIngestCredentialRuntime(rootCtx, cfg, logger); err != nil {
			return err
		} else if credRepo != nil {
			store, err := newTelemetryStore(rootCtx, cfg, logger)
			if err != nil {
				return err
			}
			creds := usecases.NewIngestCredentialService(credRepo, clk, ids)
			if apmStore, ok := store.(ports.APMStore); ok {
				apmQuery = usecases.NewAPMQuery(apmStore)
			}
			if logStore, ok := store.(ports.LogStore); ok {
				logQuery = usecases.NewLogQuery(logStore)
				if apmQuery != nil {
					logQuery = logQuery.WithGate(apmQuery.Gate())
				}
			}
			if infraStore, ok := store.(ports.InfraStore); ok {
				infraQuery = usecases.NewInfraQuery(infraStore)
			}
			telemetryAPI = &httpserver.TelemetryAPI{
				Credentials: creds,
				Query:       usecases.NewTelemetryQuery(store, cfg.TelemetrySpanLimit),
				Store:       store,
			}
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
		APM:            apmQuery,
		Logs:           logQuery,
		Infra:          infraQuery,
		Agents:         agentsAPI,
		Secrets:        secretsAPI,
		Telemetry:      telemetryAPI,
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
			if telemetryAPI != nil && telemetryAPI.Store != nil {
				expire := usecases.NewTelemetryRetention(telemetryAPI.Store, clk, cfg.TelemetryRetentionDays)
				poller := scheduler.NewTelemetryRetentionPoller(expire, scheduler.TelemetryRetentionOptions{
					Tick: cfg.SchedulerTick, Logger: logger,
				})
				track("telemetry-retention", func() error { return poller.Run(rootCtx) })
			}
			if !cfg.SchedulerEnabled {
				logger.Info("scheduler disabled", "hint", "set HEIMDALL_SCHEDULER_ENABLED=true to start")
				return
			}
			logger.Info("starting scheduler after migration gate")
			var privateDispatch scheduler.PrivateDispatcher
			if agents != nil {
				privateDispatch = agentuc.NewDispatchPrivate(agents.jobs, ids, clk)
			}
			sched := scheduler.NewWithPrivate(monitorsRepo, runDue, privateDispatch, clk, scheduler.Options{
				Tick: cfg.SchedulerTick, Workers: cfg.SchedulerWorkers, Logger: logger,
			})
			if agents != nil {
				sched.WithLocationEnqueuer(agentuc.NewEnqueueLocation(agents.jobs, ids, clk))
			}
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
			if agents != nil {
				expire := agentuc.NewExpireLeases(agents.jobs, agents.commit, clk, retention)
				leaseExpiry := scheduler.NewLeaseExpiryPoller(expire, scheduler.LeaseExpiryOptions{
					Tick: cfg.SchedulerTick, Logger: logger,
				})
				track("lease-expiry", func() error { return leaseExpiry.Run(rootCtx) })
			}
		})
	}

	if enableAPI && telemetryAPI != nil && telemetryAPI.Credentials != nil && telemetryAPI.Store != nil && (cfg.OTLPHTTPAddr != "" || cfg.OTLPGRPCAddr != "") {
		ingest := usecases.NewTelemetryIngest(telemetryAPI.Credentials, telemetryAPI.Store).WithLimits(usecases.IngestLimits{
			MaxPayloadBytes: cfg.TelemetryMaxPayloadBytes,
			MaxRecords:      cfg.TelemetryMaxRecords,
			RateRPS:         cfg.TelemetryRateRPS,
			Burst:           cfg.TelemetryRateBurst,
			InFlight:        cfg.TelemetryInFlight,
			Queue:           cfg.TelemetryQueue,
			Retries:         cfg.TelemetryRetries,
			RetryElapsed:    cfg.TelemetryRetryElapsed,
			MaxSeries:       cfg.TelemetryMaxSeries,
		})
		otlpSrv := otlpingest.NewServer(cfg.OTLPHTTPAddr, cfg.OTLPGRPCAddr, ingest)
		track("otlp", func() error {
			logger.Info("starting authenticated OTLP ingest", "http", cfg.OTLPHTTPAddr, "grpc", cfg.OTLPGRPCAddr)
			return otlpSrv.ListenAndServe(rootCtx)
		})
	}

	if cfg.AgentGRPCAddr != "" {
		if agents == nil {
			return fmt.Errorf("agent gRPC requires an agent persistence stack")
		}
		if cfg.AgentCAFile == "" {
			logger.Warn("agent gRPC disabled: HEIMDALL_AGENT_CA_FILE unset (demo profile without agents overlay)")
		} else if _, err := os.Stat(cfg.AgentCAFile); err != nil {
			logger.Warn("agent gRPC disabled: CA file unavailable", "path", cfg.AgentCAFile, "err", err)
		} else {
			var issuer ports.CertificateIssuer
			if cfg.AgentCAKeyFile != "" {
				iss, err := agentpki.NewIssuer(cfg.AgentCAFile, cfg.AgentCAKeyFile)
				if err != nil {
					return fmt.Errorf("agent CA: %w", err)
				}
				issuer = iss
			}
			agentSvc := grpcagent.New(grpcagent.Deps{
				Enroll: agentuc.NewEnroll(agents.agents, agents.enroll, issuer, clk),
				Renew:  agentuc.NewRenew(agents.agents, issuer, clk),
				Accept: agentuc.NewAcceptResult(agents.agents, agents.jobs, agents.commit, clk),
				Agents: agents.agents, Jobs: agents.jobs, Sess: agents.sess, Clock: clk, Logger: logger,
			})
			tlsCfg, err := agentServerTLS(cfg)
			if err != nil {
				return err
			}
			track("agent-grpc", func() error {
				logger.Info("starting agent gRPC", "addr", cfg.AgentGRPCAddr)
				return grpcagent.ListenAndServe(rootCtx, cfg.AgentGRPCAddr, tlsCfg, agentSvc)
			})
		}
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

func newSynthRegistry(httpClient ports.ProbeClient, allow *netpolicy.Allowlist, secrets synthprobe.SecretResolver) *synthprobe.Registry {
	doer := &synthprobe.PolicyHTTPDoer{Allow: allow}
	return &synthprobe.Registry{
		HTTP:   httpClient,
		TCP:    &synthprobe.TCPRunner{Allow: allow},
		DNS:    &synthprobe.DNSRunner{},
		TLS:    &synthprobe.TLSRunner{Allow: allow},
		Assert: &synthprobe.AssertRunner{Doer: doer},
		Steps:  &synthprobe.MultiStepRunner{Doer: doer, Secrets: secrets},
	}
}

func newSecretRuntime(ctx context.Context, cfg config.Config, logger *slog.Logger) (ports.SecretRepository, ports.SecretSeal, error) {
	var seal ports.SecretSeal
	if path := strings.TrimSpace(cfg.SecretSealKeyFile); path != "" {
		env, err := localseal.NewFromFile(path, !cfg.Hosted)
		if err != nil {
			return nil, nil, fmt.Errorf("secret seal: %w", err)
		}
		seal = env
	} else if cfg.Hosted {
		return nil, nil, fmt.Errorf("hosted deployments require HEIMDALL_SECRET_SEAL_KEY_FILE")
	} else {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, nil, err
		}
		env, err := localseal.New(key)
		if err != nil {
			return nil, nil, err
		}
		seal = env
		logger.Warn("secret seal using ephemeral in-process key; set HEIMDALL_SECRET_SEAL_KEY_FILE to persist ciphertext")
	}

	if !cfg.UsesDynamoDBMonitorStore() {
		logger.Info("using in-memory secret store")
		return memory.NewSecretRepository(), seal, nil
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
		return nil, nil, fmt.Errorf("dynamodb secret client: %w", err)
	}
	if cfg.DynamoDBLocal {
		if err := ddbadapter.EnsureSecretsTable(ctx, client, cfg.DynamoDBSecretsTable); err != nil {
			return nil, nil, fmt.Errorf("ensure secrets table: %w", err)
		}
	}
	logger.Info("using dynamodb secret store", "table", cfg.DynamoDBSecretsTable)
	return ddbadapter.NewSecretRepository(client, cfg.DynamoDBSecretsTable), seal, nil
}

func newTelemetryStore(ctx context.Context, cfg config.Config, logger *slog.Logger) (ports.TelemetryStore, error) {
	if strings.TrimSpace(cfg.ClickHouseEndpoint) == "" {
		logger.Info("using in-memory telemetry store")
		return memory.NewTelemetryRepository(), nil
	}
	store, err := telemetryadapter.Open(telemetryadapter.Config{
		Endpoint:      cfg.ClickHouseEndpoint,
		Database:      cfg.ClickHouseDatabase,
		Username:      cfg.ClickHouseUser,
		Password:      cfg.ClickHousePassword,
		RetentionDays: cfg.TelemetryRetentionDays,
	})
	if err != nil {
		return nil, err
	}
	if err := store.Ping(ctx); err != nil {
		return nil, fmt.Errorf("clickhouse ping: %w", err)
	}
	if err := store.EnsureSchema(ctx); err != nil {
		return nil, fmt.Errorf("clickhouse schema: %w", err)
	}
	logger.Info("using clickhouse telemetry store", "endpoint", cfg.ClickHouseEndpoint, "database", cfg.ClickHouseDatabase)
	return store, nil
}

func newIngestCredentialRuntime(ctx context.Context, cfg config.Config, logger *slog.Logger) (ports.IngestCredentialRepository, error) {
	if !cfg.UsesDynamoDBMonitorStore() {
		logger.Info("using in-memory ingest credential store")
		return memory.NewIngestCredentialRepository(), nil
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
		return nil, fmt.Errorf("dynamodb ingest credential client: %w", err)
	}
	if cfg.DynamoDBLocal {
		if err := ddbadapter.EnsureIngestCredentialsTable(ctx, client, cfg.DynamoDBIngestCredentialsTable); err != nil {
			return nil, fmt.Errorf("ensure ingest credentials table: %w", err)
		}
	}
	logger.Info("using dynamodb ingest credential store", "table", cfg.DynamoDBIngestCredentialsTable)
	return ddbadapter.NewIngestCredentialRepository(client, cfg.DynamoDBIngestCredentialsTable), nil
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

// agentStack groups private-agent ports for HTTP, gRPC and scheduler wiring.
type agentStack struct {
	agents ports.AgentRepository
	enroll ports.EnrollmentRepository
	jobs   ports.RemoteJobRepository
	commit ports.RemoteResultCommitter
	sess   ports.AgentSessionRegistry
}

func newAgentStack(ctx context.Context, cfg config.Config, monitors ports.MonitorRepository, checks ports.CheckRepository, logger *slog.Logger) (*agentStack, error) {
	if !cfg.UsesDynamoDBMonitorStore() {
		memMon, ok := monitors.(*memory.MonitorRepository)
		if !ok {
			return nil, nil
		}
		store := memory.NewAgentStore(memMon, checks)
		return &agentStack{agents: store, enroll: store, jobs: store, commit: store, sess: store}, nil
	}

	ddbChecks, ok := checks.(*ddbadapter.CheckRepository)
	if !ok {
		return nil, fmt.Errorf("dynamodb agent stack requires dynamodb check repository")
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
		return nil, fmt.Errorf("dynamodb agent client: %w", err)
	}
	if cfg.DynamoDBLocal {
		if err := ddbadapter.EnsureAgentsTable(ctx, client, cfg.DynamoDBAgentsTable); err != nil {
			return nil, fmt.Errorf("ensure agents table: %w", err)
		}
	}
	agents := ddbadapter.NewAgentRepository(client, cfg.DynamoDBAgentsTable)
	jobs := ddbadapter.NewAgentJobRepository(client, cfg.DynamoDBAgentsTable, cfg.DynamoDBMonitorsTable, cfg.DynamoDBChecksTable, ddbChecks)
	logger.Info("using dynamodb agent stack", "table", cfg.DynamoDBAgentsTable)
	return &agentStack{
		agents: agents, enroll: agents, jobs: jobs, commit: jobs, sess: ddbadapter.NewPresenceSessions(memory.NewAgentSessions(), agents),
	}, nil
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

// agentServerTLS builds the agent gRPC server TLS config.
// Prefer dedicated server.crt/server.key from heimdall-lab-ca; fall back to the
// signing CA pair only when server material is unset (local convenience).
// Client certificates are requested and verified when presented (Connect/Renew).
func agentServerTLS(cfg config.Config) (*tls.Config, error) {
	if cfg.AgentCAFile == "" {
		return nil, errors.New("HEIMDALL_AGENT_GRPC_ADDR requires HEIMDALL_AGENT_CA_FILE")
	}
	certPath, keyPath := cfg.AgentServerCertFile, cfg.AgentServerKeyFile
	if certPath == "" || keyPath == "" {
		if cfg.AgentCAKeyFile == "" {
			return nil, errors.New("agent gRPC requires server cert/key or CA key pair")
		}
		certPath, keyPath = cfg.AgentCAFile, cfg.AgentCAKeyFile
	}
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, fmt.Errorf("load agent server key pair: %w", err)
	}
	pemBytes, err := os.ReadFile(cfg.AgentCAFile)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, errors.New("agent CA PEM is invalid")
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
		ClientCAs:    pool,
		ClientAuth:   tls.VerifyClientCertIfGiven,
		NextProtos:   []string{"h2"},
	}, nil
}
