package config

import (
	"fmt"
	"log/slog"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultHTTPAddr              = ":8080"
	defaultLogLevel              = "info"
	defaultShutdownTimeout       = 10 * time.Second
	defaultDynamoDBRegion        = "us-east-1"
	defaultMonitorsTable         = "heimdall-monitors"
	defaultChecksTable           = "heimdall-checks"
	defaultIncidentsTable        = "heimdall-incidents"
	defaultAlertEventsTable      = "heimdall-alert-events"
	defaultMembershipsTable      = "heimdall-memberships"
	defaultAgentsTable           = "heimdall-agents"
	defaultSecretsTable          = "heimdall-secrets"
	defaultIngestCredTable       = "heimdall-ingest-credentials"
	defaultDynamoDBLocalEndpoint = "http://127.0.0.1:8000"
	defaultMonitorStore          = MonitorStoreMemory
	defaultIncidentOpenAfter     = 2
	defaultIncidentResolveAfter  = 2
	defaultWebhookMaxAttempts    = 8
	defaultWebhookBackoffBase    = time.Second
	defaultWebhookBackoffMax     = 15 * time.Minute
	maxIncidentThreshold         = 1000
	maxWebhookMaxAttempts        = 32
	defaultReconcileInterval     = time.Minute
	minReconcileInterval         = time.Second
	maxReconcileInterval         = time.Hour
	defaultReconcileBatch        = 100
	maxReconcileBatch            = 1000

	MonitorStoreMemory   = "memory"
	MonitorStoreDynamoDB = "dynamodb"

	MembershipStoreMemory   = "memory"
	MembershipStoreDynamoDB = "dynamodb"

	envHTTPAddr                 = "HEIMDALL_HTTP_ADDR"
	envLogLevel                 = "HEIMDALL_LOG_LEVEL"
	envShutdownTimeout          = "HEIMDALL_SHUTDOWN_TIMEOUT"
	envMonitorStore             = "HEIMDALL_MONITOR_STORE"
	envDynamoDBLocal            = "HEIMDALL_DYNAMODB_LOCAL"
	envDynamoDBEndpoint         = "HEIMDALL_DYNAMODB_ENDPOINT"
	envDynamoDBRegion           = "HEIMDALL_DYNAMODB_REGION"
	envDynamoDBTable            = "HEIMDALL_DYNAMODB_MONITORS_TABLE"
	envDynamoDBChecksTable      = "HEIMDALL_DYNAMODB_CHECKS_TABLE"
	envDynamoDBIncidentsTable   = "HEIMDALL_DYNAMODB_INCIDENTS_TABLE"
	envDynamoDBAlertEventsTable = "HEIMDALL_DYNAMODB_ALERT_EVENTS_TABLE"
	envDynamoDBMembershipsTable = "HEIMDALL_DYNAMODB_MEMBERSHIPS_TABLE"
	envDynamoDBAgentsTable      = "HEIMDALL_DYNAMODB_AGENTS_TABLE"
	envDynamoDBSecretsTable     = "HEIMDALL_DYNAMODB_SECRETS_TABLE"
	envDynamoDBIngestCredTable  = "HEIMDALL_DYNAMODB_INGEST_CREDENTIALS_TABLE"
	envSecretSealKeyFile        = "HEIMDALL_SECRET_SEAL_KEY_FILE"
	envMembershipStore          = "HEIMDALL_MEMBERSHIP_STORE"
	envWebhookURL               = "HEIMDALL_WEBHOOK_URL"
	envIncidentOpenAfter        = "HEIMDALL_INCIDENT_OPEN_AFTER"
	envIncidentResolveAfter     = "HEIMDALL_INCIDENT_RESOLVE_AFTER"
	envWebhookMaxAttempts       = "HEIMDALL_WEBHOOK_MAX_ATTEMPTS"
	envWebhookBackoffBase       = "HEIMDALL_WEBHOOK_BACKOFF_BASE"
	envWebhookBackoffMax        = "HEIMDALL_WEBHOOK_BACKOFF_MAX"
	envReconcileInterval        = "HEIMDALL_INCIDENT_RECONCILE_INTERVAL"
	envReconcileBatch           = "HEIMDALL_INCIDENT_RECONCILE_BATCH"
	envDynamoDBAccessKeyID      = "HEIMDALL_DYNAMODB_ACCESS_KEY_ID"
	envDynamoDBSecretKey        = "HEIMDALL_DYNAMODB_SECRET_ACCESS_KEY"
	envDevOwnerAuth             = "HEIMDALL_DEV_OWNER_AUTH"
	envHosted                   = "HEIMDALL_HOSTED"
	envProbeTLSInsecure         = "HEIMDALL_PROBE_TLS_INSECURE"
	envProbeMaxConcurrent       = "HEIMDALL_PROBE_MAX_CONCURRENT"
	envSchedulerWorkers         = "HEIMDALL_SCHEDULER_WORKERS"
	envSchedulerTick            = "HEIMDALL_SCHEDULER_TICK"
	envSchedulerEnabled         = "HEIMDALL_SCHEDULER_ENABLED"
	envCheckRetentionDays       = "HEIMDALL_CHECK_RETENTION_DAYS"
	envDevFixtures              = "HEIMDALL_DEV_FIXTURES"
	envMigrationRequired        = "HEIMDALL_MIGRATION_REQUIRED"
	envMigrationCompleted       = "HEIMDALL_MIGRATION_COMPLETED"
	envMigrationMarkerPath      = "HEIMDALL_MIGRATION_MARKER_PATH"
	envMigrateCheckpointURI     = "HEIMDALL_MIGRATE_CHECKPOINT_URI"
	envOwnerMonitorQuota        = "HEIMDALL_OWNER_MONITOR_QUOTA"
	envRateLimitRPS             = "HEIMDALL_RATE_LIMIT_RPS"
	envRateLimitBurst           = "HEIMDALL_RATE_LIMIT_BURST"
	envOTELEndpoint             = "HEIMDALL_OTEL_ENDPOINT"
	envAgentGRPCAddr            = "HEIMDALL_AGENT_GRPC_ADDR"
	envAgentCAFile              = "HEIMDALL_AGENT_CA_FILE"
	envAgentCAKeyFile           = "HEIMDALL_AGENT_CA_KEY_FILE"
	envAgentServerCertFile      = "HEIMDALL_AGENT_SERVER_CERT_FILE"
	envAgentServerKeyFile       = "HEIMDALL_AGENT_SERVER_KEY_FILE"
	envOTLPHTTPAddr             = "HEIMDALL_OTLP_HTTP_ADDR"
	envOTLPGRPCAddr             = "HEIMDALL_OTLP_GRPC_ADDR"
	envTelemetryMaxPayload      = "HEIMDALL_TELEMETRY_MAX_PAYLOAD_BYTES"
	envTelemetryMaxRecords      = "HEIMDALL_TELEMETRY_MAX_RECORDS"
	envTelemetryRateRPS         = "HEIMDALL_TELEMETRY_RATE_RPS"
	envTelemetryRateBurst       = "HEIMDALL_TELEMETRY_RATE_BURST"
	envTelemetryInFlight        = "HEIMDALL_TELEMETRY_IN_FLIGHT"
	envTelemetryQueue           = "HEIMDALL_TELEMETRY_QUEUE"
	envTelemetryRetries         = "HEIMDALL_TELEMETRY_RETRIES"
	envTelemetryRetryElapsed    = "HEIMDALL_TELEMETRY_RETRY_ELAPSED"
	envTelemetryMaxSeries       = "HEIMDALL_TELEMETRY_MAX_SERIES"
	envTelemetrySpanLimit       = "HEIMDALL_TELEMETRY_SPAN_LIMIT"
	envTelemetryRetentionDays   = "HEIMDALL_TELEMETRY_RETENTION_DAYS"
	envClickHouseEndpoint       = "HEIMDALL_CLICKHOUSE_ENDPOINT"
	envClickHouseUser           = "HEIMDALL_CLICKHOUSE_USER"
	envClickHousePassword       = "HEIMDALL_CLICKHOUSE_PASSWORD"
	envClickHouseDatabase       = "HEIMDALL_CLICKHOUSE_DATABASE"

	defaultSchedulerWorkers       = 32
	defaultSchedulerTick          = time.Second
	defaultCheckRetentionDays     = 7
	defaultOwnerMonitorQuota      = 50
	defaultRateLimitRPS           = 20
	defaultRateLimitBurst         = 40
	defaultOTLPHTTPAddr           = "127.0.0.1:4318"
	defaultOTLPGRPCAddr           = "127.0.0.1:4317"
	defaultTelemetryMaxPayload    = 4 << 20
	defaultTelemetryMaxRecords    = 10_000
	defaultTelemetryRateRPS       = 50
	defaultTelemetryRateBurst     = 100
	defaultTelemetryInFlight      = 32
	defaultTelemetryQueue         = 1_000
	defaultTelemetryRetries       = 3
	defaultTelemetryRetryElapsed  = 15 * time.Second
	defaultTelemetryMaxSeries     = 10_000
	defaultTelemetrySpanLimit     = 1_000
	defaultTelemetryRetentionDays = 7
	maxTelemetryRetentionDays     = 30

	maxSchedulerWorkers   = 10_000
	maxCheckRetentionDays = 3650
	maxOwnerMonitorQuota  = 10_000
)

// OIDC / demo env names are declared in oidc.go and demolab.go.

// Config holds process-level runtime settings loaded from the environment.
type Config struct {
	HTTPAddr        string
	LogLevel        slog.Level
	ShutdownTimeout time.Duration

	// DevOwnerAuth enables the local/dev owner identity stub and monitor REST
	// routes. When true, HTTPAddr must bind to loopback only. Must never be
	// enabled for hosted production. When false, only health endpoints are served.
	DevOwnerAuth bool

	// MonitorStore selects the monitor persistence adapter: "memory" (default)
	// or "dynamodb". Selection is explicit; DynamoDB Local/endpoint flags do not
	// silently switch the store.
	MonitorStore string

	// DynamoDBLocal enables DynamoDB Local development helpers (default endpoint
	// and dummy credentials when unset, and automatic table creation). It does
	// not select the store by itself; set MonitorStore=dynamodb.
	DynamoDBLocal bool
	// DynamoDBEndpoint overrides the AWS API endpoint (e.g. DynamoDB Local URL).
	// Credential selection is independent: Local mode defaults to dummy static
	// credentials; otherwise empty keys use the AWS default credential chain.
	DynamoDBEndpoint         string
	DynamoDBRegion           string
	DynamoDBMonitorsTable    string
	DynamoDBChecksTable      string
	DynamoDBIncidentsTable   string
	DynamoDBAlertEventsTable string
	// DynamoDBMembershipsTable is the subject→owner grant table (pk/sk).
	DynamoDBMembershipsTable string
	// DynamoDBAgentsTable is the private-agent + remote-job single table.
	DynamoDBAgentsTable            string
	DynamoDBSecretsTable           string
	DynamoDBIngestCredentialsTable string
	SecretSealKeyFile              string
	DynamoDBAccessKeyID            string
	DynamoDBSecretAccessKey        string

	// WebhookURL is the process-wide alert destination. Empty disables outbox enqueue.
	WebhookURL string
	// IncidentOpenAfter / IncidentResolveAfter are consecutive eligible thresholds.
	IncidentOpenAfter    int
	IncidentResolveAfter int
	// WebhookMaxAttempts / Backoff* bound outbox delivery (env-configurable).
	WebhookMaxAttempts int
	WebhookBackoffBase time.Duration
	WebhookBackoffMax  time.Duration
	// IncidentReconcileInterval / Batch bound the background incident sweep.
	IncidentReconcileInterval time.Duration
	IncidentReconcileBatch    int

	// Hosted marks a production/hosted deployment profile. When true,
	// HEIMDALL_PROBE_TLS_INSECURE must not be enabled.
	Hosted bool
	// ProbeTLSInsecure disables TLS certificate verification for probes.
	// Default false; forbidden when Hosted is true.
	ProbeTLSInsecure bool
	// ProbeMaxConcurrent mirrors SchedulerWorkers for the probe adapter.
	// HEIMDALL_PROBE_MAX_CONCURRENT is accepted only as a deprecated alias for
	// HEIMDALL_SCHEDULER_WORKERS; conflicting values are rejected.
	ProbeMaxConcurrent int

	// SchedulerEnabled starts the inbound scheduler. Default true for local/dev;
	// when Hosted=true the default is false unless explicitly set (safe deploy).
	SchedulerEnabled bool
	// SchedulerWorkers is the single concurrency bound for due-check workers
	// and the probe client semaphore.
	SchedulerWorkers int
	// SchedulerTick is how often the scheduler polls for due monitors.
	SchedulerTick time.Duration
	// CheckRetentionDays controls check history TTL (expiresAt).
	CheckRetentionDays int
	// DevFixtures seeds labeled synthetic data at startup ("" disables).
	// Local development only; see ValidateDevFixtures.
	DevFixtures string

	// AuthMode is "dev" (loopback owner header) or "oidc" (JWT + membership).
	AuthMode string
	// OIDCIssuer / OIDCAudience / OIDCJWKSURL configure access-token validation.
	OIDCIssuer   string
	OIDCAudience string
	OIDCJWKSURL  string
	// MembershipStore is "memory" (default, local/demo) or "dynamodb".
	// Hosted OIDC requires dynamodb and refuses an empty in-memory grant list.
	MembershipStore string
	// Memberships seed the in-memory store, or DynamoDB Local on demo startup.
	Memberships []MembershipGrant

	// OwnerMonitorQuota caps monitors per owner (ADR-0007). Hosted requires > 0.
	OwnerMonitorQuota int
	// RateLimitRPS / RateLimitBurst bound per-owner request velocity (per replica).
	RateLimitRPS   float64
	RateLimitBurst int

	// OTELEndpoint is an optional OTLP HTTP collector URL (ADR-0009). Empty disables export.
	OTELEndpoint string

	// DemoLab enables the isolated Compose demo profile (real probes + fixtures).
	DemoLab bool
	// DemoFixtureAllowlistRaw is a CSV of exact IP:port entries (no CIDR).
	DemoFixtureAllowlistRaw string

	// AgentGRPCAddr binds the private-agent gRPC listener (empty disables).
	AgentGRPCAddr string
	// AgentCAFile / AgentCAKeyFile are the Demo Lab signing CA paths (optional).
	AgentCAFile    string
	AgentCAKeyFile string
	// AgentServerCertFile / AgentServerKeyFile are the gRPC server identity.
	// When empty, the CA key pair is used only as a lab fallback.
	AgentServerCertFile string
	AgentServerKeyFile  string

	OTLPHTTPAddr             string
	OTLPGRPCAddr             string
	TelemetryMaxPayloadBytes int
	TelemetryMaxRecords      int
	TelemetryRateRPS         float64
	TelemetryRateBurst       int
	TelemetryInFlight        int
	TelemetryQueue           int
	TelemetryRetries         int
	TelemetryRetryElapsed    time.Duration
	TelemetryMaxSeries       int
	TelemetrySpanLimit       int
	TelemetryRetentionDays   int
	ClickHouseEndpoint       string
	ClickHouseUser           string
	ClickHousePassword       string
	ClickHouseDatabase       string

	// MigrationRequired keeps /health/ready false until a completion signal
	// exists (env, marker file, or DynamoDB marker item).
	MigrationRequired bool
	// MigrationCompleted is HEIMDALL_MIGRATION_COMPLETED=true, an explicit
	// operator signal that the incident-owner migration has finished.
	MigrationCompleted bool
	// MigrationMarkerPath is an optional local file whose contents mark the
	// migration complete. Empty disables the file check.
	MigrationMarkerPath string
	// MigrateCheckpointURI is file://<abs path> or a DynamoDB table name used
	// by the migration CLI to persist the scan cursor. The API also treats a
	// completed file checkpoint as a readiness signal.
	MigrateCheckpointURI string
}

// Load reads configuration from process environment variables.
func Load() (Config, error) {
	return LoadFrom(os.Getenv)
}

// LoadFrom reads configuration using the provided lookup function.
func LoadFrom(getenv func(string) string) (Config, error) {
	addr := strings.TrimSpace(getenv(envHTTPAddr))
	if addr == "" {
		addr = defaultHTTPAddr
	}

	levelName := strings.TrimSpace(getenv(envLogLevel))
	if levelName == "" {
		levelName = defaultLogLevel
	}
	level, err := parseLogLevel(levelName)
	if err != nil {
		return Config{}, err
	}

	timeout := defaultShutdownTimeout
	if raw := strings.TrimSpace(getenv(envShutdownTimeout)); raw != "" {
		parsed, parseErr := time.ParseDuration(raw)
		if parseErr != nil {
			return Config{}, fmt.Errorf("invalid %s: %w", envShutdownTimeout, parseErr)
		}
		if parsed <= 0 {
			return Config{}, fmt.Errorf("invalid %s: must be greater than zero", envShutdownTimeout)
		}
		timeout = parsed
	}

	region := strings.TrimSpace(getenv(envDynamoDBRegion))
	if region == "" {
		region = defaultDynamoDBRegion
	}
	table := strings.TrimSpace(getenv(envDynamoDBTable))
	if table == "" {
		table = defaultMonitorsTable
	}
	checksTable := strings.TrimSpace(getenv(envDynamoDBChecksTable))
	if checksTable == "" {
		checksTable = defaultChecksTable
	}
	incidentsTable := strings.TrimSpace(getenv(envDynamoDBIncidentsTable))
	if incidentsTable == "" {
		incidentsTable = defaultIncidentsTable
	}
	alertEventsTable := strings.TrimSpace(getenv(envDynamoDBAlertEventsTable))
	if alertEventsTable == "" {
		alertEventsTable = defaultAlertEventsTable
	}
	membershipsTable := strings.TrimSpace(getenv(envDynamoDBMembershipsTable))
	if membershipsTable == "" {
		membershipsTable = defaultMembershipsTable
	}
	agentsTable := strings.TrimSpace(getenv(envDynamoDBAgentsTable))
	if agentsTable == "" {
		agentsTable = defaultAgentsTable
	}
	secretsTable := strings.TrimSpace(getenv(envDynamoDBSecretsTable))
	if secretsTable == "" {
		secretsTable = defaultSecretsTable
	}
	ingestCredTable := strings.TrimSpace(getenv(envDynamoDBIngestCredTable))
	if ingestCredTable == "" {
		ingestCredTable = defaultIngestCredTable
	}
	webhookURL := strings.TrimSpace(getenv(envWebhookURL))

	openAfter := defaultIncidentOpenAfter
	if raw := strings.TrimSpace(getenv(envIncidentOpenAfter)); raw != "" {
		n, parseErr := parsePositiveInt(envIncidentOpenAfter, raw, maxIncidentThreshold)
		if parseErr != nil {
			return Config{}, parseErr
		}
		openAfter = n
	}
	resolveAfter := defaultIncidentResolveAfter
	if raw := strings.TrimSpace(getenv(envIncidentResolveAfter)); raw != "" {
		n, parseErr := parsePositiveInt(envIncidentResolveAfter, raw, maxIncidentThreshold)
		if parseErr != nil {
			return Config{}, parseErr
		}
		resolveAfter = n
	}
	webhookMaxAttempts := defaultWebhookMaxAttempts
	if raw := strings.TrimSpace(getenv(envWebhookMaxAttempts)); raw != "" {
		n, parseErr := parsePositiveInt(envWebhookMaxAttempts, raw, maxWebhookMaxAttempts)
		if parseErr != nil {
			return Config{}, parseErr
		}
		webhookMaxAttempts = n
	}
	webhookBackoffBase := defaultWebhookBackoffBase
	if raw := strings.TrimSpace(getenv(envWebhookBackoffBase)); raw != "" {
		parsed, parseErr := time.ParseDuration(raw)
		if parseErr != nil || parsed <= 0 {
			return Config{}, fmt.Errorf("invalid %s: %q", envWebhookBackoffBase, raw)
		}
		webhookBackoffBase = parsed
	}
	webhookBackoffMax := defaultWebhookBackoffMax
	if raw := strings.TrimSpace(getenv(envWebhookBackoffMax)); raw != "" {
		parsed, parseErr := time.ParseDuration(raw)
		if parseErr != nil || parsed <= 0 {
			return Config{}, fmt.Errorf("invalid %s: %q", envWebhookBackoffMax, raw)
		}
		webhookBackoffMax = parsed
	}
	if webhookBackoffBase > webhookBackoffMax {
		return Config{}, fmt.Errorf("%s must be <= %s", envWebhookBackoffBase, envWebhookBackoffMax)
	}
	reconcileInterval := defaultReconcileInterval
	if raw := strings.TrimSpace(getenv(envReconcileInterval)); raw != "" {
		parsed, parseErr := time.ParseDuration(raw)
		if parseErr != nil || parsed < minReconcileInterval || parsed > maxReconcileInterval {
			return Config{}, fmt.Errorf("invalid %s: %q (want %s..%s)", envReconcileInterval, raw, minReconcileInterval, maxReconcileInterval)
		}
		reconcileInterval = parsed
	}
	reconcileBatch := defaultReconcileBatch
	if raw := strings.TrimSpace(getenv(envReconcileBatch)); raw != "" {
		n, parseErr := parsePositiveInt(envReconcileBatch, raw, maxReconcileBatch)
		if parseErr != nil {
			return Config{}, parseErr
		}
		reconcileBatch = n
	}

	store, err := parseMonitorStore(getenv(envMonitorStore))
	if err != nil {
		return Config{}, err
	}

	dynamoEndpoint := strings.TrimSpace(getenv(envDynamoDBEndpoint))
	dynamoLocal, err := parseBoolEnv(envDynamoDBLocal, getenv(envDynamoDBLocal))
	if err != nil {
		return Config{}, err
	}
	accessKey := strings.TrimSpace(getenv(envDynamoDBAccessKeyID))
	secretKey := strings.TrimSpace(getenv(envDynamoDBSecretKey))

	if err := validateDynamoDBCredentials(accessKey, secretKey); err != nil {
		return Config{}, err
	}

	devOwnerAuth, err := parseBoolEnv(envDevOwnerAuth, getenv(envDevOwnerAuth))
	if err != nil {
		return Config{}, err
	}
	hosted, err := parseBoolEnv(envHosted, getenv(envHosted))
	if err != nil {
		return Config{}, err
	}
	probeTLSInsecure, err := parseBoolEnv(envProbeTLSInsecure, getenv(envProbeTLSInsecure))
	if err != nil {
		return Config{}, err
	}
	schedulerWorkers := defaultSchedulerWorkers
	workersFromScheduler := false
	if raw := strings.TrimSpace(getenv(envSchedulerWorkers)); raw != "" {
		n, parseErr := parsePositiveInt(envSchedulerWorkers, raw, maxSchedulerWorkers)
		if parseErr != nil {
			return Config{}, parseErr
		}
		schedulerWorkers = n
		workersFromScheduler = true
	}
	if raw := strings.TrimSpace(getenv(envProbeMaxConcurrent)); raw != "" {
		n, parseErr := parsePositiveInt(envProbeMaxConcurrent, raw, maxSchedulerWorkers)
		if parseErr != nil {
			return Config{}, parseErr
		}
		if workersFromScheduler && n != schedulerWorkers {
			return Config{}, fmt.Errorf("%s (%d) conflicts with %s (%d); use %s only",
				envProbeMaxConcurrent, n, envSchedulerWorkers, schedulerWorkers, envSchedulerWorkers)
		}
		if !workersFromScheduler {
			schedulerWorkers = n
		}
	}

	schedulerTick := defaultSchedulerTick
	if raw := strings.TrimSpace(getenv(envSchedulerTick)); raw != "" {
		parsed, parseErr := time.ParseDuration(raw)
		if parseErr != nil || parsed <= 0 {
			return Config{}, fmt.Errorf("invalid %s: %q", envSchedulerTick, raw)
		}
		schedulerTick = parsed
	}

	retentionDays := defaultCheckRetentionDays
	if raw := strings.TrimSpace(getenv(envCheckRetentionDays)); raw != "" {
		n, parseErr := parsePositiveInt(envCheckRetentionDays, raw, maxCheckRetentionDays)
		if parseErr != nil {
			return Config{}, parseErr
		}
		retentionDays = n
	}

	// Safe deploy default: hosted deployments leave scheduler off unless explicit.
	schedulerEnabledDefault := !hosted
	schedulerEnabled, err := parseBoolEnvDefault(envSchedulerEnabled, getenv(envSchedulerEnabled), schedulerEnabledDefault)
	if err != nil {
		return Config{}, err
	}

	authMode, err := parseAuthMode(getenv(envAuthMode), devOwnerAuth)
	if err != nil {
		return Config{}, err
	}
	memberships, err := ParseMemberships(getenv(envMemberships))
	if err != nil {
		return Config{}, err
	}
	membershipStore, err := parseMembershipStore(getenv(envMembershipStore), hosted)
	if err != nil {
		return Config{}, err
	}
	quota := defaultOwnerMonitorQuota
	if raw := strings.TrimSpace(getenv(envOwnerMonitorQuota)); raw != "" {
		n, parseErr := parsePositiveInt(envOwnerMonitorQuota, raw, maxOwnerMonitorQuota)
		if parseErr != nil {
			return Config{}, parseErr
		}
		quota = n
	}
	rateRPS := float64(defaultRateLimitRPS)
	if raw := strings.TrimSpace(getenv(envRateLimitRPS)); raw != "" {
		parsed, parseErr := strconv.ParseFloat(raw, 64)
		if parseErr != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed <= 0 || parsed > 10_000 {
			return Config{}, fmt.Errorf("invalid %s: %q", envRateLimitRPS, raw)
		}
		rateRPS = parsed
	}
	rateBurst := defaultRateLimitBurst
	if raw := strings.TrimSpace(getenv(envRateLimitBurst)); raw != "" {
		n, parseErr := parsePositiveInt(envRateLimitBurst, raw, 100_000)
		if parseErr != nil {
			return Config{}, parseErr
		}
		rateBurst = n
	}
	demoLab, err := parseBoolEnv(envDemoLab, getenv(envDemoLab))
	if err != nil {
		return Config{}, err
	}
	migrationRequired, err := parseBoolEnv(envMigrationRequired, getenv(envMigrationRequired))
	if err != nil {
		return Config{}, err
	}
	migrationCompleted, err := parseBoolEnv(envMigrationCompleted, getenv(envMigrationCompleted))
	if err != nil {
		return Config{}, err
	}
	telemetry, err := loadTelemetry(getenv)
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		HTTPAddr:                       addr,
		LogLevel:                       level,
		ShutdownTimeout:                timeout,
		DevOwnerAuth:                   devOwnerAuth,
		MonitorStore:                   store,
		DynamoDBLocal:                  dynamoLocal,
		DynamoDBEndpoint:               dynamoEndpoint,
		DynamoDBRegion:                 region,
		DynamoDBMonitorsTable:          table,
		DynamoDBChecksTable:            checksTable,
		DynamoDBIncidentsTable:         incidentsTable,
		DynamoDBAlertEventsTable:       alertEventsTable,
		DynamoDBMembershipsTable:       membershipsTable,
		DynamoDBAgentsTable:            agentsTable,
		DynamoDBSecretsTable:           secretsTable,
		DynamoDBIngestCredentialsTable: ingestCredTable,
		SecretSealKeyFile:              strings.TrimSpace(getenv(envSecretSealKeyFile)),
		DynamoDBAccessKeyID:            accessKey,
		DynamoDBSecretAccessKey:        secretKey,
		WebhookURL:                     webhookURL,
		IncidentOpenAfter:              openAfter,
		IncidentResolveAfter:           resolveAfter,
		WebhookMaxAttempts:             webhookMaxAttempts,
		WebhookBackoffBase:             webhookBackoffBase,
		WebhookBackoffMax:              webhookBackoffMax,

		IncidentReconcileInterval: reconcileInterval,
		IncidentReconcileBatch:    reconcileBatch,
		Hosted:                    hosted,
		ProbeTLSInsecure:          probeTLSInsecure,
		ProbeMaxConcurrent:        schedulerWorkers,
		SchedulerEnabled:          schedulerEnabled,
		SchedulerWorkers:          schedulerWorkers,
		SchedulerTick:             schedulerTick,
		CheckRetentionDays:        retentionDays,
		DevFixtures:               strings.TrimSpace(getenv(envDevFixtures)),
		AuthMode:                  authMode,
		OIDCIssuer:                strings.TrimSpace(getenv(envOIDCIssuer)),
		OIDCAudience:              strings.TrimSpace(getenv(envOIDCAudience)),
		OIDCJWKSURL:               strings.TrimSpace(getenv(envOIDCJWKSURL)),
		MembershipStore:           membershipStore,
		Memberships:               memberships,
		OwnerMonitorQuota:         quota,
		RateLimitRPS:              rateRPS,
		RateLimitBurst:            rateBurst,
		OTELEndpoint:              strings.TrimSpace(getenv(envOTELEndpoint)),
		DemoLab:                   demoLab,
		DemoFixtureAllowlistRaw:   strings.TrimSpace(getenv(envDemoFixtureAllowlist)),
		AgentGRPCAddr:             strings.TrimSpace(getenv(envAgentGRPCAddr)),
		AgentCAFile:               strings.TrimSpace(getenv(envAgentCAFile)),
		AgentCAKeyFile:            strings.TrimSpace(getenv(envAgentCAKeyFile)),
		AgentServerCertFile:       strings.TrimSpace(getenv(envAgentServerCertFile)),
		AgentServerKeyFile:        strings.TrimSpace(getenv(envAgentServerKeyFile)),
		OTLPHTTPAddr:              telemetry.httpAddr,
		OTLPGRPCAddr:              telemetry.grpcAddr,
		TelemetryMaxPayloadBytes:  telemetry.maxPayload,
		TelemetryMaxRecords:       telemetry.maxRecords,
		TelemetryRateRPS:          telemetry.rateRPS,
		TelemetryRateBurst:        telemetry.rateBurst,
		TelemetryInFlight:         telemetry.inFlight,
		TelemetryQueue:            telemetry.queue,
		TelemetryRetries:          telemetry.retries,
		TelemetryRetryElapsed:     telemetry.retryElapsed,
		TelemetryMaxSeries:        telemetry.maxSeries,
		TelemetrySpanLimit:        telemetry.spanLimit,
		TelemetryRetentionDays:    telemetry.retentionDays,
		ClickHouseEndpoint:        strings.TrimSpace(getenv(envClickHouseEndpoint)),
		ClickHouseUser:            strings.TrimSpace(getenv(envClickHouseUser)),
		ClickHousePassword:        getenv(envClickHousePassword),
		ClickHouseDatabase:        strings.TrimSpace(getenv(envClickHouseDatabase)),
		MigrationRequired:         migrationRequired,
		MigrationCompleted:        migrationCompleted,
		MigrationMarkerPath:       strings.TrimSpace(getenv(envMigrationMarkerPath)),
		MigrateCheckpointURI:      strings.TrimSpace(getenv(envMigrateCheckpointURI)),
	}
	if err := cfg.validateStoreConsistency(); err != nil {
		return Config{}, err
	}
	if err := cfg.ValidateProbeTLS(); err != nil {
		return Config{}, err
	}
	if err := cfg.ValidateDevFixtures(); err != nil {
		return Config{}, err
	}
	if err := cfg.ValidateAuthMode(); err != nil {
		return Config{}, err
	}
	if err := cfg.ValidateDemoLab(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// ValidateProbeTLS rejects insecure probe TLS when the hosted profile is active.
func (c Config) ValidateProbeTLS() error {
	if c.Hosted && c.ProbeTLSInsecure {
		return fmt.Errorf("%s=true forbids %s=true", envHosted, envProbeTLSInsecure)
	}
	return nil
}

func parseLogLevel(name string) (slog.Level, error) {
	switch strings.ToLower(name) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("invalid %s: %q", envLogLevel, name)
	}
}

func parseMonitorStore(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch value {
	case "":
		return defaultMonitorStore, nil
	case MonitorStoreMemory, MonitorStoreDynamoDB:
		return value, nil
	default:
		return "", fmt.Errorf("invalid %s: %q (supported: %s, %s)", envMonitorStore, raw, MonitorStoreMemory, MonitorStoreDynamoDB)
	}
}

type telemetrySettings struct {
	httpAddr, grpcAddr                  string
	maxPayload, maxRecords, rateBurst   int
	inFlight, queue, retries, maxSeries int
	spanLimit, retentionDays            int
	rateRPS                             float64
	retryElapsed                        time.Duration
}

func loadTelemetry(getenv func(string) string) (telemetrySettings, error) {
	httpAddr := defaultOTLPHTTPAddr
	if raw := strings.TrimSpace(getenv(envOTLPHTTPAddr)); raw != "" {
		httpAddr = raw
	}
	grpcAddr := defaultOTLPGRPCAddr
	if raw := strings.TrimSpace(getenv(envOTLPGRPCAddr)); raw != "" {
		grpcAddr = raw
	}
	if err := requireLoopbackAddr(envOTLPHTTPAddr, httpAddr); err != nil {
		return telemetrySettings{}, err
	}
	if err := requireLoopbackAddr(envOTLPGRPCAddr, grpcAddr); err != nil {
		return telemetrySettings{}, err
	}
	maxPayload := defaultTelemetryMaxPayload
	if raw := strings.TrimSpace(getenv(envTelemetryMaxPayload)); raw != "" {
		n, err := parsePositiveInt(envTelemetryMaxPayload, raw, 64<<20)
		if err != nil {
			return telemetrySettings{}, err
		}
		maxPayload = n
	}
	maxRecords := defaultTelemetryMaxRecords
	if raw := strings.TrimSpace(getenv(envTelemetryMaxRecords)); raw != "" {
		n, err := parsePositiveInt(envTelemetryMaxRecords, raw, 100_000)
		if err != nil {
			return telemetrySettings{}, err
		}
		maxRecords = n
	}
	rateRPS := float64(defaultTelemetryRateRPS)
	if raw := strings.TrimSpace(getenv(envTelemetryRateRPS)); raw != "" {
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed <= 0 || parsed > 10_000 {
			return telemetrySettings{}, fmt.Errorf("invalid %s: %q", envTelemetryRateRPS, raw)
		}
		rateRPS = parsed
	}
	rateBurst := defaultTelemetryRateBurst
	if raw := strings.TrimSpace(getenv(envTelemetryRateBurst)); raw != "" {
		n, err := parsePositiveInt(envTelemetryRateBurst, raw, 100_000)
		if err != nil {
			return telemetrySettings{}, err
		}
		rateBurst = n
	}
	inFlight := defaultTelemetryInFlight
	if raw := strings.TrimSpace(getenv(envTelemetryInFlight)); raw != "" {
		n, err := parsePositiveInt(envTelemetryInFlight, raw, 10_000)
		if err != nil {
			return telemetrySettings{}, err
		}
		inFlight = n
	}
	queue := defaultTelemetryQueue
	if raw := strings.TrimSpace(getenv(envTelemetryQueue)); raw != "" {
		n, err := parsePositiveInt(envTelemetryQueue, raw, 100_000)
		if err != nil {
			return telemetrySettings{}, err
		}
		queue = n
	}
	retries := defaultTelemetryRetries
	if raw := strings.TrimSpace(getenv(envTelemetryRetries)); raw != "" {
		n, err := parsePositiveInt(envTelemetryRetries, raw, 10)
		if err != nil {
			return telemetrySettings{}, err
		}
		retries = n
	}
	retryElapsed := defaultTelemetryRetryElapsed
	if raw := strings.TrimSpace(getenv(envTelemetryRetryElapsed)); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 {
			return telemetrySettings{}, fmt.Errorf("invalid %s: %q", envTelemetryRetryElapsed, raw)
		}
		retryElapsed = parsed
	}
	maxSeries := defaultTelemetryMaxSeries
	if raw := strings.TrimSpace(getenv(envTelemetryMaxSeries)); raw != "" {
		n, err := parsePositiveInt(envTelemetryMaxSeries, raw, 1_000_000)
		if err != nil {
			return telemetrySettings{}, err
		}
		maxSeries = n
	}
	spanLimit := defaultTelemetrySpanLimit
	if raw := strings.TrimSpace(getenv(envTelemetrySpanLimit)); raw != "" {
		n, err := parsePositiveInt(envTelemetrySpanLimit, raw, 10_000)
		if err != nil {
			return telemetrySettings{}, err
		}
		spanLimit = n
	}
	retentionDays := defaultTelemetryRetentionDays
	if raw := strings.TrimSpace(getenv(envTelemetryRetentionDays)); raw != "" {
		n, err := parsePositiveInt(envTelemetryRetentionDays, raw, maxTelemetryRetentionDays)
		if err != nil {
			return telemetrySettings{}, err
		}
		retentionDays = n
	}
	return telemetrySettings{
		httpAddr: httpAddr, grpcAddr: grpcAddr, maxPayload: maxPayload, maxRecords: maxRecords,
		rateRPS: rateRPS, rateBurst: rateBurst, inFlight: inFlight, queue: queue, retries: retries,
		retryElapsed: retryElapsed, maxSeries: maxSeries, spanLimit: spanLimit, retentionDays: retentionDays,
	}, nil
}

func requireLoopbackAddr(envName, addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid %s: %q", envName, addr)
	}
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("%s must bind to loopback: %q", envName, addr)
	}
	return nil
}

func parsePositiveInt(envName, raw string, max int) (int, error) {
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %q", envName, raw)
	}
	if n <= 0 {
		return 0, fmt.Errorf("invalid %s: must be greater than zero", envName)
	}
	if n > max {
		return 0, fmt.Errorf("invalid %s: must be <= %d", envName, max)
	}
	return n, nil
}
