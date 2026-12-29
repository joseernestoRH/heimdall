package memory

import (
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
)

func TestAPMStoreContract(t *testing.T) {
	repocontract.RunAPMStore(t, NewTelemetryRepository())
}
