package monitor

import (
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
)

const (
	ExecutionPublicHTTP   = "public_http"
	ExecutionPrivateAgent = "private_agent"

	minNameLength  = 1
	maxNameLength  = 120
	minInterval    = 30 * time.Second
	minTimeout     = 1 * time.Second
	maxTimeout     = 60 * time.Second
	defaultVersion = 1
)

var aliasPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Monitor is a validated HTTP(S) check definition.
type Monitor struct {
	ID          string
	OwnerID     string
	Name        string
	Execution   string
	AgentID     string
	Alias       string
	URL         string
	Interval    time.Duration
	Timeout     time.Duration
	Enabled     bool
	NextCheckAt time.Time // zero when disabled / not scheduled
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Version     int
	// Probe is the typed synthetic spec. Empty Type means legacy HTTP GET.
	Probe probe.Spec
	// Locations is the explicit execution fanout (1–5). Empty means legacy default.
	Locations []probe.Location
}

// ExecutionMode treats absent execution on pre-T011 monitors as public HTTP.
func (m Monitor) ExecutionMode() string {
	if m.Execution == "" {
		return ExecutionPublicHTTP
	}
	return m.Execution
}

// NewMonitorInput carries the values required to construct a Monitor.
type NewMonitorInput struct {
	ID          string
	OwnerID     string
	Name        string
	Execution   string
	AgentID     string
	Alias       string
	URL         string
	Interval    time.Duration
	Timeout     time.Duration
	Enabled     bool
	NextCheckAt time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Version     int
	Probe       probe.Spec
	Locations   []probe.Location
}

// NewMonitor validates and normalizes monitor configuration.
func NewMonitor(in NewMonitorInput) (Monitor, error) {
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return Monitor{}, invalid("id", "must not be empty")
	}

	ownerID := strings.TrimSpace(in.OwnerID)
	if ownerID == "" {
		return Monitor{}, invalid("ownerId", "must not be empty")
	}

	name := strings.TrimSpace(in.Name)
	nameLen := utf8.RuneCountInString(name)
	if nameLen < minNameLength {
		return Monitor{}, invalid("name", "must not be empty")
	}
	if nameLen > maxNameLength {
		return Monitor{}, invalid("name", "must be at most 120 characters")
	}

	switch in.Execution {
	case "", ExecutionPublicHTTP, ExecutionPrivateAgent:
	default:
		return Monitor{}, invalid("execution", "must be public_http or private_agent")
	}
	if in.Execution == "" {
		in.Execution = ExecutionPublicHTTP
	}

	if in.Interval < minInterval {
		return Monitor{}, invalid("interval", "must be at least 30 seconds")
	}
	if in.Timeout < minTimeout {
		return Monitor{}, invalid("timeout", "must be at least 1 second")
	}
	if in.Timeout > maxTimeout {
		return Monitor{}, invalid("timeout", "must be at most 60 seconds")
	}
	if in.Timeout > in.Interval {
		return Monitor{}, invalid("timeout", "must not exceed interval")
	}

	if in.CreatedAt.IsZero() {
		return Monitor{}, invalid("createdAt", "must be set")
	}
	if in.UpdatedAt.IsZero() {
		return Monitor{}, invalid("updatedAt", "must be set")
	}

	version := in.Version
	if version == 0 {
		version = defaultVersion
	}
	if version < 1 {
		return Monitor{}, invalid("version", "must be at least 1")
	}

	locs := in.Locations
	if len(locs) == 0 {
		locs = probe.DefaultLocations(in.Execution, in.AgentID)
	}
	if err := probe.ValidateLocations(locs); err != nil {
		return Monitor{}, invalid("locations", err.Error())
	}
	agentLocs := 0
	for i, l := range locs {
		if l.Type != probe.LocationAgent {
			continue
		}
		agentLocs++
		alias := strings.TrimSpace(l.Alias)
		if alias == "" {
			alias = strings.TrimSpace(in.Alias)
		}
		if !aliasPattern.MatchString(alias) {
			return Monitor{}, invalid("alias", "agent location requires a 1-64 character alias")
		}
		locs[i].Alias = alias
	}
	if in.Execution == ExecutionPrivateAgent && in.AgentID == "" {
		if loc, ok := firstAgent(locs); ok {
			in.AgentID = loc.AgentID
			if in.Alias == "" {
				in.Alias = loc.Alias
			}
		}
	}

	switch in.Execution {
	case ExecutionPublicHTTP:
		if in.AgentID != "" {
			return Monitor{}, invalid("agentId", "only allowed for private monitors")
		}
		if in.Alias != "" && agentLocs == 0 {
			return Monitor{}, invalid("alias", "only allowed for private monitors")
		}
		if agentLocs > 0 && strings.TrimSpace(in.Alias) == "" {
			in.Alias = locsAgentAlias(locs)
		}
		probeType := in.Probe.Type
		if probeType == "" {
			probeType = probe.TypeHTTP
		}
		if probeType == probe.TypeHTTP {
			normalized, err := normalizeURL(in.URL)
			if err != nil {
				return Monitor{}, err
			}
			in.URL = normalized
		} else if strings.TrimSpace(in.URL) != "" {
			normalized, err := normalizeURL(in.URL)
			if err != nil {
				return Monitor{}, err
			}
			in.URL = normalized
		}
	case ExecutionPrivateAgent:
		if in.URL != "" {
			return Monitor{}, invalid("url", "must be empty for private monitors")
		}
		if in.AgentID == "" || strings.TrimSpace(in.AgentID) != in.AgentID {
			return Monitor{}, invalid("agentId", "a non-empty agent ID without surrounding whitespace is required")
		}
		if !aliasPattern.MatchString(in.Alias) {
			return Monitor{}, invalid("alias", "must be 1-64 ASCII letters, digits, underscores or hyphens")
		}
	}

	ps := in.Probe
	if ps.Version < 1 {
		ps.Version = 1
	}
	if ps.Type == "" {
		ps.Type = probe.TypeHTTP
	}
	switch {
	case in.Execution == ExecutionPrivateAgent && ps.Type == probe.TypeHTTP:
		// Private agents execute an opaque alias; no public HTTP URL probe spec.
	case ps.Type == probe.TypeHTTP && ps.HTTP == nil && in.Execution == ExecutionPublicHTTP:
		ps.HTTP = &probe.HTTPSpec{URL: in.URL, Timeout: in.Timeout}
		if err := ps.Validate(); err != nil {
			return Monitor{}, invalid("probe", err.Error())
		}
	default:
		if err := ps.Validate(); err != nil {
			return Monitor{}, invalid("probe", err.Error())
		}
	}
	ps = ps.WithMonitorBudget(in.Timeout)
	if ps.Type != probe.TypeHTTP {
		for _, l := range locs {
			if l.Type != probe.LocationPublic {
				return Monitor{}, invalid("probe", "non-http probes require public locations only")
			}
		}
	}

	var nextCheckAt time.Time
	if !in.NextCheckAt.IsZero() {
		nextCheckAt = in.NextCheckAt.UTC()
	}

	return Monitor{
		ID:          id,
		OwnerID:     ownerID,
		Name:        name,
		Execution:   in.Execution,
		AgentID:     in.AgentID,
		Alias:       in.Alias,
		URL:         in.URL,
		Interval:    in.Interval,
		Timeout:     in.Timeout,
		Enabled:     in.Enabled,
		NextCheckAt: nextCheckAt,
		CreatedAt:   in.CreatedAt.UTC(),
		UpdatedAt:   in.UpdatedAt.UTC(),
		Version:     version,
		Probe:       ps,
		Locations:   locs,
	}, nil
}

// EffectiveLocations returns explicit locations or the legacy default.
func (m Monitor) EffectiveLocations() []probe.Location {
	if len(m.Locations) > 0 {
		return m.Locations
	}
	return probe.DefaultLocations(m.ExecutionMode(), m.AgentID)
}

// ProbeSpec returns the typed probe, defaulting legacy public HTTP from URL/timeout.
func (m Monitor) ProbeSpec() probe.Spec {
	if m.Probe.Type != "" && m.Probe.Type != probe.TypeHTTP {
		return m.Probe
	}
	if m.Probe.HTTP != nil {
		return m.Probe
	}
	if m.ExecutionMode() == ExecutionPublicHTTP && m.URL != "" {
		return probe.Spec{
			Type:    probe.TypeHTTP,
			Version: 1,
			HTTP:    &probe.HTTPSpec{URL: m.URL, Timeout: m.Timeout},
		}
	}
	return m.Probe
}

// HasPublicLocation reports whether any location runs on the public worker.
func (m Monitor) HasPublicLocation() bool {
	for _, l := range m.EffectiveLocations() {
		if l.Type == probe.LocationPublic {
			return true
		}
	}
	return false
}

// PrimaryAgentLocation returns the first agent location when present.
func (m Monitor) PrimaryAgentLocation() (probe.Location, bool) {
	return firstAgent(m.EffectiveLocations())
}

// AgentLocations returns every distinct agent execution location.
func (m Monitor) AgentLocations() []probe.Location {
	var out []probe.Location
	for _, l := range m.EffectiveLocations() {
		if l.Type == probe.LocationAgent {
			out = append(out, l)
		}
	}
	return out
}

func firstAgent(locs []probe.Location) (probe.Location, bool) {
	for _, l := range locs {
		if l.Type == probe.LocationAgent {
			return l, true
		}
	}
	return probe.Location{}, false
}

func locsAgentAlias(locs []probe.Location) string {
	if loc, ok := firstAgent(locs); ok {
		return loc.Alias
	}
	return ""
}

func normalizeURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", invalid("url", "must not be empty")
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", invalid("url", "must be a valid absolute URL")
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return "", invalid("url", "must be an absolute HTTP(S) URL")
	}

	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", invalid("url", "scheme must be http or https")
	}
	if parsed.Hostname() == "" {
		return "", invalid("url", "host must not be empty")
	}

	parsed.Scheme = scheme
	parsed.Host = strings.ToLower(parsed.Host)
	return parsed.String(), nil
}
