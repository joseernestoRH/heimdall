package memory

import (
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
)

func TestInfraStoreContract(t *testing.T) {
	repocontract.RunInfraStore(t, NewTelemetryRepository())
}
