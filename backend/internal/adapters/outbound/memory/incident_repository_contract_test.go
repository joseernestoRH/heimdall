package memory

import (
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
)

func TestIncidentRepositoryContract(t *testing.T) {
	repocontract.RunIncidentRepository(t, NewIncidentRepository(), time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC))
}

func TestIncidentReaderContract(t *testing.T) {
	repocontract.RunIncidentReader(t, NewIncidentRepository(), time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC))
}
