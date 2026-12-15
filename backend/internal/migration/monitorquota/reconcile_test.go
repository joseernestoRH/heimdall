package monitorquota_test

import (
	"context"
	"sync"
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/migration/monitorquota"
)

type memStore struct {
	mu      sync.Mutex
	counts  map[string]int
	written map[string]int
	marked  int
}

func (m *memStore) CountMonitorsByOwner(context.Context) (map[string]int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]int, len(m.counts))
	for k, v := range m.counts {
		out[k] = v
	}
	return out, nil
}

func (m *memStore) WriteOwnerQuota(_ context.Context, ownerID string, n int, dryRun bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.written == nil {
		m.written = make(map[string]int)
	}
	if !dryRun {
		m.written[ownerID] = n
	}
	return nil
}

func (m *memStore) MarkQuotaCounted(_ context.Context, ownerIDs []string, dryRun bool) (int, error) {
	if dryRun {
		return 0, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, owner := range ownerIDs {
		n += m.counts[owner]
	}
	m.marked = n
	return n, nil
}

func TestRun_WritesCounters(t *testing.T) {
	t.Parallel()
	store := &memStore{counts: map[string]int{"owner-a": 3, "owner-b": 1}}
	res, err := monitorquota.Run(context.Background(), store, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Owners != 2 || res.Monitors != 4 || res.CountersWritten != 2 {
		t.Fatalf("result=%+v", res)
	}
	if store.written["owner-a"] != 3 || store.written["owner-b"] != 1 {
		t.Fatalf("written=%v", store.written)
	}
	if store.marked != 4 {
		t.Fatalf("marked=%d", store.marked)
	}
}

func TestRun_DryRunSkipsWrites(t *testing.T) {
	t.Parallel()
	store := &memStore{counts: map[string]int{"owner-a": 2}}
	res, err := monitorquota.Run(context.Background(), store, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.DryRun || res.CountersWritten != 1 {
		t.Fatalf("result=%+v", res)
	}
	if len(store.written) != 0 || store.marked != 0 {
		t.Fatalf("wrote=%v marked=%d", store.written, store.marked)
	}
}
