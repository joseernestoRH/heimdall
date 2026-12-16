package runtime

import (
	"fmt"

	"github.com/joseernestoRH/heimdall/backend/internal/agent/probe"
)

func loadChecker(path string) (Checker, error) {
	client, err := probe.Load(path)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	return client, nil
}
