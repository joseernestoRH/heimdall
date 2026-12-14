package memory

import (
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
)

func TestMonitorRepositoryContract(t *testing.T) {
	repocontract.RunMonitorRepository(t, NewMonitorRepository())
}
