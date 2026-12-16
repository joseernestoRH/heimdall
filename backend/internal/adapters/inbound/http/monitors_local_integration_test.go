package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	httpserver "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/http"
	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

func TestMonitorHTTP_DynamoDBLocalCRUD(t *testing.T) {
	t.Logf("executing HTTP→DynamoDB Local monitor CRUD (required=%v)", ddbadapter.IntegrationRequired())
	ctx := context.Background()
	endpoint, terminate := startDynamoDBLocal(t, ctx)
	defer terminate()

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region:          "us-east-1",
		Endpoint:        endpoint,
		AccessKeyID:     "local",
		SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	table := "heimdall-monitors-http-crud"
	if err := ddbadapter.EnsureMonitorsTable(ctx, client, table); err != nil {
		t.Fatalf("EnsureMonitorsTable: %v", err)
	}
	repo, err := ddbadapter.NewMonitorRepository(client, table)
	if err != nil {
		t.Fatalf("NewMonitorRepository: %v", err)
	}

	clk := clock.System{}
	api := &httpserver.MonitorAPI{
		Create: usecases.NewCreateMonitor(repo, clk, idgen.UUID{}, 0),
		Get:    usecases.NewGetMonitor(repo),
		List:   usecases.NewListMonitors(repo),
		Update: usecases.NewUpdateMonitor(repo, clk),
		Delete: usecases.NewDeleteMonitor(repo),
	}
	srv := httpserver.NewServer(":0", nil, api, httpserver.AuthDeps{})

	createBody := `{"name":"Payments","url":"https://example.com/ready","intervalSeconds":60,"timeoutSeconds":10}`
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(createBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Heimdall-Owner-Id", "owner-local")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusCreated {
		t.Fatalf("POST create status=%d body=%s", rec.Code, rec.Body.String())
	}

	var created struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
		URL     string `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.ID == "" || created.Version != 1 {
		t.Fatalf("create response %#v", created)
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/monitors/"+created.ID, nil)
	req.Header.Set("X-Heimdall-Owner-Id", "owner-local")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("GET status=%d", rec.Code)
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/monitors?limit=10", nil)
	req.Header.Set("X-Heimdall-Owner-Id", "owner-local")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("LIST status=%d", rec.Code)
	}

	req = httptest.NewRequest(stdhttp.MethodPatch, "/api/v1/monitors/"+created.ID, bytes.NewBufferString(`{"enabled":false}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Heimdall-Owner-Id", "owner-local")
	req.Header.Set("If-Match", "1")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("PATCH status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodDelete, "/api/v1/monitors/"+created.ID, nil)
	req.Header.Set("X-Heimdall-Owner-Id", "owner-local")
	req.Header.Set("If-Match", "2")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNoContent {
		t.Fatalf("DELETE status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/monitors/"+created.ID, nil)
	req.Header.Set("X-Heimdall-Owner-Id", "owner-local")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNotFound {
		t.Fatalf("GET after delete status=%d, want 404", rec.Code)
	}
	t.Log("HTTP→DynamoDB Local monitor CRUD completed")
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
