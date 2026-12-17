package ports

import (
	"context"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
)

// SyntheticProbe runs one typed public-worker probe. Secrets are resolved by
// the adapter using opaque IDs from the spec; raw secret values must not appear
// in Result evidence.
type SyntheticProbe interface {
	Run(ctx context.Context, spec probe.Spec) (check.Result, error)
}

// ProbeRegistry selects a strategy by probe.Type.
type ProbeRegistry interface {
	Run(ctx context.Context, spec probe.Spec) (check.Result, error)
}
