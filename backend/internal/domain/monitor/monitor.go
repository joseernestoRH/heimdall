package monitor

import (
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	minNameLength  = 1
	maxNameLength  = 120
	minInterval    = 30 * time.Second
	minTimeout     = 1 * time.Second
	maxTimeout     = 60 * time.Second
	defaultVersion = 1
)

// Monitor is a validated HTTP(S) check definition.
type Monitor struct {
	ID          string
	OwnerID     string
	Name        string
	URL         string
	Interval    time.Duration
	Timeout     time.Duration
	Enabled     bool
	NextCheckAt time.Time // zero when disabled / not scheduled
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Version     int
}

// NewMonitorInput carries the values required to construct a Monitor.
type NewMonitorInput struct {
	ID          string
	OwnerID     string
	Name        string
	URL         string
	Interval    time.Duration
	Timeout     time.Duration
	Enabled     bool
	NextCheckAt time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Version     int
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

	normalizedURL, err := normalizeURL(in.URL)
	if err != nil {
		return Monitor{}, err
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

	var nextCheckAt time.Time
	if !in.NextCheckAt.IsZero() {
		nextCheckAt = in.NextCheckAt.UTC()
	}

	return Monitor{
		ID:          id,
		OwnerID:     ownerID,
		Name:        name,
		URL:         normalizedURL,
		Interval:    in.Interval,
		Timeout:     in.Timeout,
		Enabled:     in.Enabled,
		NextCheckAt: nextCheckAt,
		CreatedAt:   in.CreatedAt.UTC(),
		UpdatedAt:   in.UpdatedAt.UTC(),
		Version:     version,
	}, nil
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
