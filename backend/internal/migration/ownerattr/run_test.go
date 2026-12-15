package ownerattr

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

func TestRunInterruptResumeFileAndMemory(t *testing.T) {
	pages := []scriptPage{
		{cursor: "", page: ports.IncidentOwnerReconcilePage{Examined: 2, Updated: 1, SkippedUnattributable: 1, NextCursor: "c1"}},
		{cursor: "c1", page: ports.IncidentOwnerReconcilePage{Examined: 1, Conflicts: 2, NextCursor: "c2"}},
		{cursor: "c2", page: ports.IncidentOwnerReconcilePage{Examined: 1, Updated: 1, SkippedUnattributable: 1}},
	}
	stores := []struct {
		name string
		new  func(t *testing.T) (Store, Store)
	}{
		{
			name: "memory",
			new: func(t *testing.T) (Store, Store) {
				s := &MemoryStore{}
				return s, s
			},
		},
		{
			name: "file",
			new: func(t *testing.T) (Store, Store) {
				path := filepath.Join(t.TempDir(), "cp.json")
				return FileStore{Path: path}, FileStore{Path: path}
			},
		},
	}
	for _, tc := range stores {
		t.Run(tc.name, func(t *testing.T) {
			first, second := tc.new(t)
			script := &scripted{pages: pages}
			ctx, cancel := context.WithCancel(context.Background())
			script.cancel = cancel
			script.cancelAfter = 1
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))

			sum, err := Run(ctx, Options{PageSize: 25, Store: first, Reconciler: script, Logger: logger})
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("first run err=%v summary=%+v", err, sum)
			}
			if sum.Examined != 2 || sum.Updated != 1 || sum.Unattributable != 1 || sum.Cursor != "c1" {
				t.Fatalf("partial summary %+v", sum)
			}

			sum, err = Run(context.Background(), Options{PageSize: 25, Store: second, Reconciler: script, Logger: logger})
			if !errors.Is(err, ErrUnresolvedConflicts) {
				t.Fatalf("resume err=%v summary=%+v", err, sum)
			}
			if sum.Examined != 4 || sum.Updated != 2 || sum.Unattributable != 2 || sum.Conflicts != 2 || sum.Completed {
				t.Fatalf("final summary %+v", sum)
			}
			if script.i != len(pages) {
				t.Fatalf("calls=%d want %d", script.i, len(pages))
			}
		})
	}
}

func TestRunCompletesAndWritesMarker(t *testing.T) {
	dir := t.TempDir()
	store := FileStore{Path: filepath.Join(dir, "cp.json")}
	markerPath := filepath.Join(dir, "done")
	script := &scripted{pages: []scriptPage{
		{cursor: "", page: ports.IncidentOwnerReconcilePage{Examined: 3, Updated: 2, SkippedUnattributable: 1, NextCursor: "n"}},
		{cursor: "n", page: ports.IncidentOwnerReconcilePage{Examined: 1, Updated: 1}},
	}}
	var marked Summary
	sum, err := Run(context.Background(), Options{
		Store:      store,
		Reconciler: script,
		Marker: Markers{
			FileMarker{Path: markerPath},
			MarkerFunc(func(_ context.Context, s Summary) error {
				marked = s
				return nil
			}),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.Completed || sum.Examined != 4 || sum.Updated != 3 || sum.Unattributable != 1 || sum.Conflicts != 0 {
		t.Fatalf("summary %+v", sum)
	}
	if marked.Unattributable != 1 || marked.Examined != 4 {
		t.Fatalf("marker summary %+v", marked)
	}
	ok, err := FileCompleted(markerPath)
	if err != nil || !ok {
		t.Fatalf("marker file ok=%v err=%v", ok, err)
	}
	cp, found, err := store.Load(context.Background())
	if err != nil || !found || !cp.Completed || cp.Cursor != "" || cp.Unattributable != 1 {
		t.Fatalf("checkpoint found=%v %+v err=%v", found, cp, err)
	}
}

func TestRunDoesNotCheckpointFailedPage(t *testing.T) {
	store := &MemoryStore{}
	sum, err := Run(context.Background(), Options{
		Store: store,
		Reconciler: reconcilerFunc(func(context.Context, string, int) (ports.IncidentOwnerReconcilePage, error) {
			return ports.IncidentOwnerReconcilePage{Examined: 1}, errors.New("scan failed")
		}),
	})
	if err == nil {
		t.Fatal("expected scan error")
	}
	if sum.Examined != 0 {
		t.Fatalf("failed page must not count as resolved: %+v", sum)
	}
	if _, found, loadErr := store.Load(context.Background()); loadErr != nil || found {
		t.Fatalf("checkpoint should be absent found=%v err=%v", found, loadErr)
	}
}

type scriptPage struct {
	cursor string
	page   ports.IncidentOwnerReconcilePage
}

type scripted struct {
	pages       []scriptPage
	i           int
	cancel      context.CancelFunc
	cancelAfter int
}

func (s *scripted) ReconcileMissingOwnerAttributes(ctx context.Context, cursor string, limit int) (ports.IncidentOwnerReconcilePage, error) {
	if err := ctx.Err(); err != nil {
		return ports.IncidentOwnerReconcilePage{}, err
	}
	if s.i >= len(s.pages) {
		return ports.IncidentOwnerReconcilePage{}, errors.New("unexpected page")
	}
	step := s.pages[s.i]
	if cursor != step.cursor {
		return ports.IncidentOwnerReconcilePage{}, errors.New("cursor " + cursor + " want " + step.cursor)
	}
	s.i++
	if s.cancel != nil && s.cancelAfter > 0 && s.i == s.cancelAfter {
		s.cancel()
	}
	return step.page, nil
}

type reconcilerFunc func(context.Context, string, int) (ports.IncidentOwnerReconcilePage, error)

func (f reconcilerFunc) ReconcileMissingOwnerAttributes(ctx context.Context, cursor string, limit int) (ports.IncidentOwnerReconcilePage, error) {
	return f(ctx, cursor, limit)
}
