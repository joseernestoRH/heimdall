package dynamodb_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	ddb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	db "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	q "github.com/joseernestoRH/heimdall/backend/internal/migration/monitorquota"
)

type quotaTransport func(*http.Request) (*http.Response, error)

func (f quotaTransport) Do(req *http.Request) (*http.Response, error) { return f(req) }

func TestQuotaMigrationIntegration(t *testing.T) {
	ctx := context.Background()
	endpoint, stop := startDynamoDBLocal(t, ctx)
	defer stop()
	client, err := db.NewClient(ctx, db.ClientConfig{Region: "us-east-1", Endpoint: endpoint, AccessKeyID: "local", SecretAccessKey: "local"})
	if err != nil {
		t.Fatal(err)
	}
	const table, inc, grants = "quota-monitors", "quota-incidents", "quota-memberships"
	if err := db.EnsureMonitorsTable(ctx, client, table); err != nil {
		t.Fatal(err)
	}
	if err := db.EnsureIncidentsTable(ctx, client, inc); err != nil {
		t.Fatal(err)
	}
	if err := db.EnsureMembershipsTable(ctx, client, grants); err != nil {
		t.Fatal(err)
	}
	repo, err := db.NewMonitorRepository(client, table)
	if err != nil {
		t.Fatal(err)
	}
	dataset, err := db.MigrationDataset(ctx, client, table, grants)
	if err != nil {
		t.Fatal(err)
	}
	opts := q.Options{PageSize: 1, MaxPages: 200, Dataset: dataset, Memberships: grants, Fence: func(context.Context) (string, error) { return "local", nil }}
	type item = map[string]types.AttributeValue
	s := func(v string) types.AttributeValue { return &types.AttributeValueMemberS{Value: v} }
	key := func(id string) item { return item{"monitorId": s(id)} }
	put := func(name string, row item) {
		t.Helper()
		if _, err := client.PutItem(ctx, &ddb.PutItemInput{TableName: &name, Item: row}); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(id string) {
		t.Helper()
		if _, err := client.DeleteItem(ctx, &ddb.DeleteItemInput{TableName: aws.String(table), Key: key(id)}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(id string) item {
		t.Helper()
		out, err := client.GetItem(ctx, &ddb.GetItemInput{TableName: aws.String(table), Key: key(id), ConsistentRead: aws.Bool(true)})
		if err != nil {
			t.Fatal(err)
		}
		return out.Item
	}
	count := func(owner, want string) {
		t.Helper()
		n, ok := get("QUOTA#" + owner)["count"].(*types.AttributeValueMemberN)
		if !ok || n.Value != want {
			t.Fatalf("owner %s count %v, want %s", owner, n, want)
		}
	}
	legacy := sampleMonitor(t, "legacy", "a", time.Now().UTC())
	next := sampleMonitor(t, "second", "a", time.Now().UTC())
	if err := repo.Create(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	original := get(legacy.ID)
	put(grants, item{"pk": s("SUB#test"), "sk": s("OWN#empty"), "role": s("admin")})
	for _, owner := range []string{"a", "stale"} {
		v := key("QUOTA#" + owner)
		v["count"] = &types.AttributeValueMemberN{Value: "8"}
		put(table, v)
	}
	dry := opts
	dry.DryRun = true
	if c, err := q.Run(ctx, repo, dry); err != nil || c.Monitors != 1 || get("legacy")["quotaCounted"] != nil || len(get("MIGRATION#monitor-quota")) != 0 {
		t.Fatalf("dry run: %+v %v", c, err)
	}
	count("a", "8")
	if err := repo.CreateUnderQuota(ctx, next, 50); !errors.Is(err, db.ErrQuotaIntegrity) {
		t.Fatalf("unmigrated: %v", err)
	}
	partial := opts
	partial.MaxPages = 3
	first, err := q.Run(ctx, repo, partial)
	if !errors.Is(err, q.ErrPaused) || first.Page != 3 {
		t.Fatalf("pause: %+v %v", first, err)
	}
	if ok, err := repo.VerifiedQuotaMigration(ctx, dataset); ok || err != nil {
		t.Fatalf("unfinished marker: %v %v", ok, err)
	}
	if _, err := q.Run(ctx, repo, opts); err == nil {
		t.Fatal("second job acquired maintenance")
	}
	var wg sync.WaitGroup
	for _, write := range []func() error{
		func() error { return repo.Create(ctx, next) },
		func() error { return repo.CreateUnderQuota(ctx, next, 50) },
		func() error { return repo.Delete(ctx, legacy.ID, legacy.Version) },
		func() error { return repo.Update(ctx, legacy) },
		func() error {
			_, err := repo.ClaimDue(ctx, legacy.ID, legacy.NextCheckAt, time.Now().Add(time.Hour), legacy.Version)
			return err
		},
	} {
		wg.Go(func() {
			if err := write(); err == nil {
				t.Error("writer succeeded during maintenance")
			}
		})
	}
	wg.Wait()
	resume := opts
	resume.Resume = true
	finished, err := q.Run(ctx, repo, resume)
	if err != nil || !finished.Verified(dataset) || finished.Run != first.Run || finished.Marked != 1 || finished.Owners != 3 {
		t.Fatalf("resume: %+v %v", finished, err)
	}
	if _, err := repo.Step(ctx, first, 1, false); err == nil {
		t.Fatal("stale fence committed")
	}
	count("a", "1")
	count("stale", "0")
	count("empty", "0")
	if ok, err := repo.VerifiedQuotaMigration(ctx, dataset+"wrong"); ok || err != nil {
		t.Fatalf("foreign evidence: %v %v", ok, err)
	}
	control := get("MIGRATION#monitor-quota")
	invalid := get("MIGRATION#monitor-quota")
	delete(invalid, "VerifiedTotal")
	put(table, invalid)
	if ok, err := repo.VerifiedQuotaMigration(ctx, dataset); ok || err == nil {
		t.Fatalf("incomplete proof: %v %v", ok, err)
	}
	put(table, control)
	if err := repo.CreateUnderQuota(ctx, next, 1); !errors.Is(err, ports.ErrQuotaExceeded) {
		t.Fatalf("cap: %v", err)
	}
	if err := repo.Create(ctx, next); err == nil {
		t.Fatal("legacy write bypassed quota")
	}
	if err := repo.InitializeQuotaOwner(ctx, dataset, "new"); err != nil {
		t.Fatal(err)
	}
	if err := repo.InitializeQuotaOwner(ctx, dataset, "new"); err == nil {
		t.Fatal("initialized existing owner twice")
	}
	newMonitor := sampleMonitor(t, "first-new", "new", time.Now().UTC())
	repo.RequireVerifiedMigrations(inc)
	if err := repo.CreateUnderQuota(ctx, newMonitor, 1); !errors.Is(err, db.ErrQuotaIntegrity) {
		t.Fatalf("missing incident guard: %v", err)
	}
	// Simulate the incident marker fields used by the transactional check.
	put(inc, item{"monitorId": s(db.MigrationPartitionValue), "incidentSk": s(db.MigrationMarkerSK),
		"migrationVersion": s(db.IncidentMigrationVersion), "status": s("verified"),
		"completed": &types.AttributeValueMemberBOOL{Value: true}, "dryRun": &types.AttributeValueMemberBOOL{Value: false}})
	if err := repo.CreateUnderQuota(ctx, newMonitor, 1); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, newMonitor.ID, newMonitor.Version); err != nil {
		t.Fatal(err)
	}
	count("new", "0")
	bad := get("QUOTA#a")
	bad["count"] = &types.AttributeValueMemberN{Value: "0"}
	put(table, bad)
	for range 2 {
		if err := repo.CreateUnderQuota(ctx, next, 50); !errors.Is(err, db.ErrQuotaIntegrity) {
			t.Fatalf("invalid quota create: %v", err)
		}
		if err := repo.Delete(ctx, legacy.ID, legacy.Version); !errors.Is(err, db.ErrQuotaIntegrity) {
			t.Fatalf("invalid quota delete: %v", err)
		}
		if len(get(legacy.ID)) == 0 || len(get(next.ID)) != 0 {
			t.Fatal("mutation despite corrupt quota")
		}
		remove("QUOTA#a")
	}
	if err := repo.InitializeQuotaOwner(ctx, dataset, "a"); err == nil {
		t.Fatal("missing counter mistaken for new owner")
	}
	remove("QUOTA-OWNER#a")
	if err := repo.InitializeQuotaOwner(ctx, dataset, "a"); !errors.Is(err, db.ErrQuotaIntegrity) {
		t.Fatalf("lost both accounting records: %v", err)
	}
	put(table, key("orphan"))
	if _, err := q.Run(ctx, repo, opts); err == nil || !strings.Contains(err.Error(), "unattributable") {
		t.Fatalf("orphan: %v", err)
	}
	remove("orphan")
	opts.Restart = true
	opts.PageSize = 30
	opts.MaxPages = 3
	c, err := q.Run(ctx, repo, opts)
	if !errors.Is(err, q.ErrPaused) || c.Phase != q.Recount {
		t.Fatalf("before recount: %+v %v", c, err)
	}
	remove(legacy.ID)
	if _, err := q.Run(ctx, repo, resume); err == nil {
		t.Fatal("unexpected deletion passed verification")
	}
	if ok, err := repo.VerifiedQuotaMigration(ctx, dataset); ok || err != nil {
		t.Fatalf("invalid verification: %v %v", ok, err)
	}

	// Interleave a raw deletion between the strong Scan and the page commit.
	// A non-conditional UpdateItem would recreate the deleted monitor.
	put(table, original)
	options := client.Options()
	transport := options.HTTPClient
	deleted := false
	options.HTTPClient = quotaTransport(func(req *http.Request) (*http.Response, error) {
		res, err := transport.Do(req)
		if err == nil && !deleted && strings.HasSuffix(req.Header.Get("X-Amz-Target"), ".Scan") {
			deleted = true
			remove(legacy.ID)
		}
		return res, err
	})
	racing, err := db.NewMonitorRepository(ddb.New(options), table)
	if err != nil {
		t.Fatal(err)
	}
	opts.Memberships = ""
	if _, err := q.Run(ctx, racing, opts); err == nil || !deleted || !strings.Contains(err.Error(), "commit quota page") {
		t.Fatalf("concurrent delete: %v", err)
	}
	if len(get(legacy.ID)) != 0 {
		t.Fatal("recreated deleted monitor")
	}
}
