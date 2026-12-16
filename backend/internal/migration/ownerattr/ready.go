package ownerattr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// ReadyPollInterval is how often the API rechecks a migration marker.
const ReadyPollInterval = 5 * time.Second

// MarkerReader reports whether the DynamoDB migration marker item exists.
type MarkerReader interface {
	MigrationMarkerPresent(ctx context.Context) (bool, error)
}

// ReadyQuery contains compatibility signals for local development only.
type ReadyQuery struct {
	Required      bool
	CompletedEnv  bool
	MarkerPath    string
	CheckpointURI string
	Dynamo        MarkerReader
}

// InitialReady is the /health/ready value before the process accepts traffic.
// Migration-required processes start closed unless a completion signal is
// already present.
func InitialReady(required, satisfied bool) bool {
	if !required {
		return true
	}
	return satisfied
}

// Satisfied reports whether the local migration gate may open. Hosted
// readiness must instead check durable, physical-dataset-bound evidence.
// When Required is false the process is ready. Otherwise any one of
// HEIMDALL_MIGRATION_COMPLETED, a marker file, a completed checkpoint file,
// or a DynamoDB marker item is enough.
func Satisfied(ctx context.Context, q ReadyQuery) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !q.Required {
		return true, nil
	}
	if q.CompletedEnv {
		return true, nil
	}
	if path := strings.TrimSpace(q.MarkerPath); path != "" {
		ok, err := FileCompleted(path)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	if uri := strings.TrimSpace(q.CheckpointURI); uri != "" {
		kind, loc, err := ParseCheckpointURI(uri)
		if err != nil {
			return false, err
		}
		if kind == KindFile {
			ok, err := FileCompleted(loc)
			if err != nil {
				return false, err
			}
			if ok {
				return true, nil
			}
		}
	}
	if q.Dynamo != nil {
		ok, err := q.Dynamo.MigrationMarkerPresent(ctx)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// FileCompleted reports whether path contains a completion marker.
// Missing files are not complete. Accepted contents are JSON
// {"completed":true} (dry-run checkpoints do not count), or the exact
// tokens true / completed.
func FileCompleted(path string) (bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read migration marker %s: %w", path, err)
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return false, nil
	}
	switch text {
	case "true", "completed":
		return true, nil
	}
	var probe struct {
		Completed bool `json:"completed"`
		DryRun    bool `json:"dryRun"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return false, nil
	}
	return probe.Completed && !probe.DryRun, nil
}

// FileMarker writes a completion file for the readiness gate.
type FileMarker struct {
	Path string
}

// MarkCompleted writes {"completed":true} atomically.
func (f FileMarker) MarkCompleted(context.Context, Summary) error {
	if strings.TrimSpace(f.Path) == "" {
		return fmt.Errorf("migration marker path is empty")
	}
	body := []byte("{\"completed\":true}\n")
	if err := writeAtomic(f.Path, body); err != nil {
		return fmt.Errorf("write migration marker: %w", err)
	}
	return nil
}
