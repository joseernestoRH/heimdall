package probe

import (
	"fmt"
	"strings"
)

// LocationType is public worker or an enrolled agent.
type LocationType string

const (
	LocationPublic LocationType = "public"
	LocationAgent  LocationType = "agent"
)

// Location is one explicit execution place for a monitor.
type Location struct {
	Type    LocationType `json:"type"`
	AgentID string       `json:"agentId,omitempty"`
	Alias   string       `json:"alias,omitempty"`
}

// ID returns the stable location key used in check identity.
func (l Location) ID() string {
	switch l.Type {
	case LocationPublic:
		return "public"
	case LocationAgent:
		return "agent:" + strings.TrimSpace(l.AgentID)
	default:
		return ""
	}
}

// ValidateLocations enforces ADR-0012 fanout bounds.
func ValidateLocations(locs []Location) error {
	if len(locs) == 0 {
		return fmt.Errorf("%w: at least one location", ErrInvalidSpec)
	}
	if len(locs) > MaxLocations {
		return fmt.Errorf("%w: max %d locations", ErrBudgetExceeded, MaxLocations)
	}
	seen := map[string]struct{}{}
	for i, l := range locs {
		switch l.Type {
		case LocationPublic:
			if strings.TrimSpace(l.AgentID) != "" {
				return fmt.Errorf("%w: public location must not set agentId", ErrInvalidSpec)
			}
		case LocationAgent:
			if strings.TrimSpace(l.AgentID) == "" {
				return fmt.Errorf("%w: location %d agentId", ErrInvalidSpec, i)
			}
		default:
			return fmt.Errorf("%w: location type", ErrInvalidSpec)
		}
		id := l.ID()
		if _, ok := seen[id]; ok {
			return fmt.Errorf("%w: duplicate location %s", ErrInvalidSpec, id)
		}
		seen[id] = struct{}{}
	}
	return nil
}

// DefaultLocations migrates legacy monitors to a single location.
func DefaultLocations(execution, agentID string) []Location {
	if execution == "private_agent" && strings.TrimSpace(agentID) != "" {
		return []Location{{Type: LocationAgent, AgentID: agentID}}
	}
	return []Location{{Type: LocationPublic}}
}
