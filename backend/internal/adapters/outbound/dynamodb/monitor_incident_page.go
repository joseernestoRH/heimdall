package dynamodb

import (
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

// monitorIncidentAssembly is the pure completeness decision for one DynamoDB
// Query page feeding ListByMonitor.
type monitorIncidentAssembly struct {
	Items           []incident.Incident
	FilledLimit     bool   // caller-facing page is full; resume via NextCursor
	NextCursor      string // last consumed SK when FilledLimit
	WindowExhausted bool   // resolved-before-from; window proven complete
	NeedsMorePages  bool   // LastEvaluatedKey set and room remains under limit
}

func decodeIncidentItems(raw []map[string]types.AttributeValue) ([]incident.Incident, error) {
	out := make([]incident.Incident, 0, len(raw))
	for _, m := range raw {
		inc, err := fromIncidentItemMap(m)
		if err != nil {
			return nil, err
		}
		out = append(out, inc)
	}
	return out, nil
}

func cursorForLast(monitorID string, from, to time.Time, items []incident.Incident) string {
	if len(items) == 0 {
		return ""
	}
	last := items[len(items)-1]
	return encodeMonitorIncidentCursor(monitorIncidentCursor{
		MonitorID: monitorID,
		From:      from.UTC().Format(time.RFC3339Nano),
		To:        to.UTC().Format(time.RFC3339Nano),
		SK:        incident.SortKey(last.OpenedAt, last.ID),
	})
}

// assembleMonitorIncidentPage merges already-accepted items with a new Query
// page. hasMoreDynamo is true when LastEvaluatedKey was non-empty on that page.
//
// Completeness rules:
//   - A resolved-before-from incident proves the window is exhausted.
//   - Filling the caller limit yields an incomplete page; cursor is the last
//     consumed sort key.
//   - Non-empty LastEvaluatedKey with fewer than limit items means more
//     DynamoDB pages may exist — NeedsMorePages, not silent completion.
func assembleMonitorIncidentPage(
	monitorID string,
	from, to time.Time,
	limit int,
	prior []incident.Incident,
	page []incident.Incident,
	hasMoreDynamo bool,
) monitorIncidentAssembly {
	out := append([]incident.Incident(nil), prior...)
	for _, inc := range page {
		if inc.ResolvedAt != nil && inc.ResolvedAt.Before(from) {
			return monitorIncidentAssembly{Items: out, WindowExhausted: true}
		}
		out = append(out, inc)
		if len(out) == limit {
			return monitorIncidentAssembly{
				Items:       out,
				FilledLimit: true,
				NextCursor:  cursorForLast(monitorID, from, to, out),
			}
		}
	}
	if hasMoreDynamo {
		return monitorIncidentAssembly{Items: out, NeedsMorePages: true}
	}
	return monitorIncidentAssembly{Items: out}
}
