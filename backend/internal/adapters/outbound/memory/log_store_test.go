package memory

import (
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
)

func TestLogStoreContract(t *testing.T) {
	repocontract.RunLogStore(t, NewTelemetryRepository())
}
