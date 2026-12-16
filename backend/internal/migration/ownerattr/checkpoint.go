// Package ownerattr runs the incident-owner attribute backfill with a durable
// checkpoint and the readiness signals that gate /health/ready.
package ownerattr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Kind is the checkpoint destination selected by HEIMDALL_MIGRATE_CHECKPOINT_URI.
type Kind string

const (
	// KindFile is a local JSON file (file:// absolute path).
	KindFile Kind = "file"
	// KindDynamoDB is a DynamoDB table name. The table must use the incidents
	// key schema (monitorId hash, incidentSk range).
	KindDynamoDB Kind = "dynamodb"
)

// Checkpoint is the durable cursor and cumulative page stats for one run.
type Checkpoint struct {
	Dataset        string    `json:"dataset,omitempty"`
	Version        string    `json:"version,omitempty"`
	Cursor         string    `json:"cursor"`
	Examined       int       `json:"examined"`
	Updated        int       `json:"updated"`
	Unattributable int       `json:"unattributable"`
	Conflicts      int       `json:"conflicts"`
	Completed      bool      `json:"completed"`
	DryRun         bool      `json:"dryRun"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// Store persists a checkpoint across process restarts.
type Store interface {
	Load(ctx context.Context) (Checkpoint, bool, error)
	Save(ctx context.Context, cp Checkpoint) error
}

// MemoryStore is an in-process checkpoint used by tests.
type MemoryStore struct {
	mu    sync.Mutex
	cp    Checkpoint
	found bool
}

// Load returns the last saved checkpoint.
func (m *MemoryStore) Load(context.Context) (Checkpoint, bool, error) {
	if m == nil {
		return Checkpoint{}, false, fmt.Errorf("memory checkpoint store is nil")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.found {
		return Checkpoint{}, false, nil
	}
	return m.cp, true, nil
}

// Save replaces the in-memory checkpoint.
func (m *MemoryStore) Save(_ context.Context, cp Checkpoint) error {
	if m == nil {
		return fmt.Errorf("memory checkpoint store is nil")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cp = cp
	m.found = true
	return nil
}

// FileStore writes the checkpoint as JSON, replacing the file atomically.
type FileStore struct {
	Path string
}

// Load reads the checkpoint file. A missing file is an empty checkpoint.
func (f FileStore) Load(context.Context) (Checkpoint, bool, error) {
	if f.Path == "" {
		return Checkpoint{}, false, fmt.Errorf("checkpoint file path is empty")
	}
	raw, err := os.ReadFile(f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return Checkpoint{}, false, nil
	}
	if err != nil {
		return Checkpoint{}, false, fmt.Errorf("read checkpoint: %w", err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return Checkpoint{}, false, fmt.Errorf("read checkpoint: %s is empty", f.Path)
	}
	var cp Checkpoint
	if err := json.Unmarshal(raw, &cp); err != nil {
		return Checkpoint{}, false, fmt.Errorf("decode checkpoint: %w", err)
	}
	return cp, true, nil
}

// Save writes the checkpoint via a temp file in the same directory.
func (f FileStore) Save(_ context.Context, cp Checkpoint) error {
	if f.Path == "" {
		return fmt.Errorf("checkpoint file path is empty")
	}
	raw, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return fmt.Errorf("encode checkpoint: %w", err)
	}
	raw = append(raw, '\n')
	return writeAtomic(f.Path, raw)
}

func writeAtomic(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("checkpoint dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".migrate-checkpoint-*")
	if err != nil {
		return fmt.Errorf("checkpoint temp: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("checkpoint write: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("checkpoint mode: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("checkpoint close: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("checkpoint rename: %w", err)
	}
	cleanup = false
	return nil
}

var tableNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,255}$`)

// ParseCheckpointURI accepts file://<absolute path> or a DynamoDB table name.
func ParseCheckpointURI(raw string) (Kind, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", fmt.Errorf("HEIMDALL_MIGRATE_CHECKPOINT_URI is empty")
	}
	if strings.HasPrefix(raw, "file:") || strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return "", "", fmt.Errorf("checkpoint URI: %w", err)
		}
		if u.Scheme != "file" {
			return "", "", fmt.Errorf("checkpoint URI scheme %q is not supported (use file:// or a DynamoDB table name)", u.Scheme)
		}
		if u.Host != "" && u.Host != "localhost" {
			return "", "", fmt.Errorf("checkpoint file URI host %q is not supported", u.Host)
		}
		path := u.Path
		if !filepath.IsAbs(path) {
			return "", "", fmt.Errorf("checkpoint file URI must be an absolute path")
		}
		return KindFile, path, nil
	}
	if !tableNamePattern.MatchString(raw) {
		return "", "", fmt.Errorf("checkpoint URI %q is not a file:// path or DynamoDB table name", raw)
	}
	return KindDynamoDB, raw, nil
}
