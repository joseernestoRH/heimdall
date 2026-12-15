package ownerattr

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestMemoryStoreSaveLoad(t *testing.T) {
	ctx := context.Background()
	store := &MemoryStore{}
	if _, found, err := store.Load(ctx); err != nil || found {
		t.Fatalf("empty load found=%v err=%v", found, err)
	}
	cp := Checkpoint{
		Cursor: "c1", Examined: 4, Updated: 2, Unattributable: 1, Conflicts: 0,
		UpdatedAt: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC),
	}
	if err := store.Save(ctx, cp); err != nil {
		t.Fatal(err)
	}
	got, found, err := store.Load(ctx)
	if err != nil || !found {
		t.Fatalf("load found=%v err=%v", found, err)
	}
	if got != cp {
		t.Fatalf("checkpoint %+v want %+v", got, cp)
	}
}

func TestFileStoreSaveLoad(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nested", "checkpoint.json")
	store := FileStore{Path: path}
	if _, found, err := store.Load(ctx); err != nil || found {
		t.Fatalf("missing file found=%v err=%v", found, err)
	}
	cp := Checkpoint{
		Cursor: "page-2", Examined: 10, Updated: 3, Unattributable: 2, Conflicts: 1,
		DryRun: false, UpdatedAt: time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC),
	}
	if err := store.Save(ctx, cp); err != nil {
		t.Fatal(err)
	}
	got, found, err := FileStore{Path: path}.Load(ctx)
	if err != nil || !found {
		t.Fatalf("load found=%v err=%v", found, err)
	}
	if got.Cursor != cp.Cursor || got.Examined != 10 || got.Unattributable != 2 || got.Conflicts != 1 || got.Updated != 3 {
		t.Fatalf("checkpoint %+v", got)
	}
	if !got.UpdatedAt.Equal(cp.UpdatedAt) {
		t.Fatalf("updatedAt %s want %s", got.UpdatedAt, cp.UpdatedAt)
	}
}

func TestParseCheckpointURI(t *testing.T) {
	tests := []struct {
		raw     string
		kind    Kind
		loc     string
		wantErr bool
	}{
		{raw: "file:///var/lib/heimdall/cp.json", kind: KindFile, loc: "/var/lib/heimdall/cp.json"},
		{raw: "file://localhost/tmp/cp.json", kind: KindFile, loc: "/tmp/cp.json"},
		{raw: "heimdall-incidents", kind: KindDynamoDB, loc: "heimdall-incidents"},
		{raw: "s3://bucket/key", wantErr: true},
		{raw: "file://remote.example/tmp/cp.json", wantErr: true},
		{raw: "file:///relative", kind: KindFile, loc: "/relative"},
		{raw: "not a table", wantErr: true},
		{raw: "", wantErr: true},
	}
	for _, tt := range tests {
		kind, loc, err := ParseCheckpointURI(tt.raw)
		if tt.wantErr {
			if err == nil {
				t.Fatalf("%q: expected error", tt.raw)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%q: %v", tt.raw, err)
		}
		if kind != tt.kind || loc != tt.loc {
			t.Fatalf("%q: kind=%s loc=%s want %s %s", tt.raw, kind, loc, tt.kind, tt.loc)
		}
	}
}

func TestFileCompleted(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	ok, err := FileCompleted(missing)
	if err != nil || ok {
		t.Fatalf("missing ok=%v err=%v", ok, err)
	}
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"token", "true\n", true},
		{"word", "completed", true},
		{"json", "{\"completed\":true}\n", true},
		{"dry", "{\"completed\":true,\"dryRun\":true}\n", false},
		{"open", "{\"completed\":false,\"cursor\":\"c1\"}\n", false},
		{"empty", "\n", false},
	}
	for _, tc := range cases {
		path := filepath.Join(dir, tc.name)
		if err := writeAtomic(path, []byte(tc.body)); err != nil {
			t.Fatal(err)
		}
		got, err := FileCompleted(path)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestSatisfied(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	if err := writeAtomic(marker, []byte("{\"completed\":true}\n")); err != nil {
		t.Fatal(err)
	}
	cp := filepath.Join(dir, "cp.json")
	if err := (FileStore{Path: cp}).Save(context.Background(), Checkpoint{Completed: true}); err != nil {
		t.Fatal(err)
	}

	dynYes := markerReaderFunc(func(context.Context) (bool, error) { return true, nil })
	dynNo := markerReaderFunc(func(context.Context) (bool, error) { return false, nil })
	dynErr := markerReaderFunc(func(context.Context) (bool, error) { return false, errors.New("ddb") })

	tests := []struct {
		name    string
		q       ReadyQuery
		want    bool
		wantErr bool
	}{
		{name: "not required", q: ReadyQuery{}, want: true},
		{name: "required closed", q: ReadyQuery{Required: true, Dynamo: dynNo}, want: false},
		{name: "env", q: ReadyQuery{Required: true, CompletedEnv: true}, want: true},
		{name: "marker file", q: ReadyQuery{Required: true, MarkerPath: marker}, want: true},
		{name: "checkpoint file", q: ReadyQuery{Required: true, CheckpointURI: "file://" + cp}, want: true},
		{name: "dynamo", q: ReadyQuery{Required: true, Dynamo: dynYes}, want: true},
		{name: "dynamo error", q: ReadyQuery{Required: true, Dynamo: dynErr}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Satisfied(context.Background(), tt.q)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("got %v want %v", got, tt.want)
			}
		})
	}
	if InitialReady(false, false) != true {
		t.Fatal("unrequired process should start ready")
	}
	if InitialReady(true, false) != false {
		t.Fatal("required unfinished process should start not ready")
	}
	if InitialReady(true, true) != true {
		t.Fatal("required finished process should start ready")
	}
}

type markerReaderFunc func(context.Context) (bool, error)

func (f markerReaderFunc) MigrationMarkerPresent(ctx context.Context) (bool, error) {
	return f(ctx)
}
