package dynamodb_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

func TestMonitorRepositoryIntegrationContract(t *testing.T) {
	t.Logf("executing DynamoDB MonitorRepository contract suite (required=%v)", ddbadapter.IntegrationRequired())
	ctx := context.Background()
	endpoint, terminate := startDynamoDBLocal(t, ctx)
	defer terminate()

	repo := newLocalTestRepository(t, ctx, endpoint, "heimdall-monitors-contract")
	repocontract.RunMonitorRepositoryWithOptions(t, repo, repocontract.Options{
		WaitForOwnerCount: repocontract.WaitForOwnerCountPoll(5 * time.Second),
	})
	t.Log("DynamoDB MonitorRepository contract suite completed")
}

func TestMonitorRepositoryInfrastructureFailures(t *testing.T) {
	ctx := context.Background()

	t.Run("canceled_context", func(t *testing.T) {
		endpoint, terminate := startDynamoDBLocal(t, ctx)
		defer terminate()
		repo := newLocalTestRepository(t, ctx, endpoint, "heimdall-monitors-infra")

		canceled, cancel := context.WithCancel(context.Background())
		cancel()
		m := sampleMonitor(t, "mon-cancel", "owner-a", time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC))
		if err := repo.Create(canceled, m); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Create error = %v, want canceled", err)
		}
		if err := repo.Update(canceled, m); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Update error = %v, want canceled", err)
		}
	})

	t.Run("unavailable_endpoint_create", func(t *testing.T) {
		badRepo := newUnavailableRepo(t, ctx)
		err := badRepo.Create(ctx, sampleMonitor(t, "mon-down-create", "owner-a", time.Date(2026, 12, 13, 12, 1, 0, 0, time.UTC)))
		assertInfraError(t, err, "Create")
	})

	t.Run("unavailable_endpoint_update", func(t *testing.T) {
		badRepo := newUnavailableRepo(t, ctx)
		err := badRepo.Update(ctx, sampleMonitor(t, "mon-down-update", "owner-a", time.Date(2026, 12, 13, 12, 2, 0, 0, time.UTC)))
		assertInfraError(t, err, "Update")
	})
}

func newUnavailableRepo(t *testing.T, ctx context.Context) ports.MonitorRepository {
	t.Helper()
	badClient, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region:          "us-east-1",
		Endpoint:        "http://127.0.0.1:1",
		AccessKeyID:     "local",
		SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatalf("bad NewClient: %v", err)
	}
	badRepo, err := ddbadapter.NewMonitorRepository(badClient, "heimdall-monitors")
	if err != nil {
		t.Fatalf("bad NewMonitorRepository: %v", err)
	}
	return badRepo
}

func assertInfraError(t *testing.T, err error, op string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s against down endpoint: want error", op)
	}
	if errors.Is(err, ports.ErrConflict) || errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("%s against down endpoint: unexpected sentinel %v", op, err)
	}
}

func newLocalTestRepository(t *testing.T, ctx context.Context, endpoint, tableName string) ports.MonitorRepository {
	t.Helper()

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region:          "us-east-1",
		Endpoint:        endpoint,
		AccessKeyID:     "local",
		SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if err := ddbadapter.EnsureMonitorsTable(ctx, client, tableName); err != nil {
		t.Fatalf("EnsureMonitorsTable: %v", err)
	}
	repo, err := ddbadapter.NewMonitorRepository(client, tableName)
	if err != nil {
		t.Fatalf("NewMonitorRepository: %v", err)
	}
	return repo
}

func startDynamoDBLocal(t *testing.T, ctx context.Context) (endpoint string, terminate func()) {
	t.Helper()

	req := testcontainers.ContainerRequest{
		Image:        "amazon/dynamodb-local:2.5.2",
		ExposedPorts: []string{"8000/tcp"},
		Cmd:          []string{"-jar", "DynamoDBLocal.jar", "-inMemory", "-sharedDb"},
		WaitingFor:   wait.ForListeningPort("8000/tcp").WithStartupTimeout(60 * time.Second),
	}
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: req,
		Started:          true,
	})
	if err != nil {
		ddbadapter.FailOrSkip(t, "%v", err)
	}

	host, err := container.Host(ctx)
	if err != nil {
		_ = container.Terminate(ctx)
		t.Fatalf("container host: %v", err)
	}
	port, err := container.MappedPort(ctx, "8000/tcp")
	if err != nil {
		_ = container.Terminate(ctx)
		t.Fatalf("container port: %v", err)
	}

	endpoint = fmt.Sprintf("http://%s:%s", host, port.Port())
	return endpoint, func() {
		_ = container.Terminate(context.Background())
	}
}

func sampleMonitor(t *testing.T, id, owner string, created time.Time) monitor.Monitor {
	t.Helper()
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID:        id,
		OwnerID:   owner,
		Name:      "API",
		URL:       "https://example.com/health",
		Interval:  30 * time.Second,
		Timeout:   5 * time.Second,
		Enabled:   true,
		CreatedAt: created,
		UpdatedAt: created,
		Version:   1,
	})
	if err != nil {
		t.Fatalf("NewMonitor: %v", err)
	}
	return m
}
