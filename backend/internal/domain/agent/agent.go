// Package agent defines the durable, bounded state of one private executor.
package agent

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

const (
	MaxAgents = 10
	MaxJobs   = 32
	Workers   = 4
	Heartbeat = 15 * time.Second
	GrantTTL  = 10 * time.Minute
	Overlap   = 5 * time.Minute
	LeafTTL   = 24 * time.Hour
	// TerminalJobTTL bounds retention of completed/expired/canceled job rows.
	TerminalJobTTL = 7 * 24 * time.Hour
	maxNameLen     = 120
	grantBytes     = 32
)

var (
	ErrDenied      = errors.New("agent authorization denied")
	ErrInvalid     = errors.New("invalid agent request")
	ErrUnavailable = errors.New("agent issuer unavailable")
	ErrBusy        = errors.New("agent queue full")
)

// Key uniquely identifies an agent within an owner.
type Key struct {
	Owner string
	ID    string
}

// Principal is derived only from the peer certificate verified by TLS.
type Principal struct {
	Key
	Fingerprint string
}

// State is the durable registration and identity metadata for one agent.
type State struct {
	Key
	Name                   string
	Revision               int
	Revoked                bool
	GrantHash              string
	GrantUntil             time.Time
	Current, Previous      string
	Expires, PreviousUntil time.Time
	LastBeat               time.Time
	Capacity               int
	Jobs                   []Job
}

// Status classifies connection/identity using server time only.
func (a State) Status(now time.Time) string {
	switch {
	case a.Revoked:
		return "revoked"
	case a.Current == "":
		return "pending_enrollment"
	case !now.Before(a.Expires) || (!a.LastBeat.IsZero() && now.Sub(a.LastBeat) >= 4*Heartbeat) || a.LastBeat.IsZero():
		return "offline"
	case now.Sub(a.LastBeat) >= 2*Heartbeat:
		return "degraded"
	default:
		return "online"
	}
}

// Allows reports whether the verified principal may act as this agent now.
func (a State) Allows(p Principal, now time.Time) bool {
	return a.Key == p.Key && !a.Revoked && p.Fingerprint != "" && now.Before(a.Expires) &&
		(p.Fingerprint == a.Current || (p.Fingerprint == a.Previous && now.Before(a.PreviousUntil)))
}

// A pending job has no fence. Once leased it cannot be issued again.
// AgentID is the bound executor; lease, commit and replay must match it.
type Job struct {
	ID, AgentID, MonitorID, Alias, Fence string
	Version                              int
	ScheduledAt, Deadline                time.Time
	Timeout                              time.Duration
}

// BoundTo reports whether this job is assigned to the principal's agent.
func (j Job) BoundTo(p Principal) bool {
	return j.AgentID != "" && p.Owner != "" && p.ID != "" && j.AgentID == p.ID
}

// Report is the typed agent observation; never includes URLs or raw errors.
type Report struct {
	ID, Fence string
	Status    int
	Duration  time.Duration
	Reason    check.FailureReason
}

// Missing builds an OutcomeUnknown observation that must not affect streaks.
func Missing(reason check.FailureReason, now time.Time) check.Result {
	return check.Result{Outcome: check.OutcomeUnknown, FailureReason: reason, CheckedAt: now.UTC()}
}

// Result derives health and timestamps server-side. Never persist arbitrary
// agent-supplied error strings, URLs, headers or response bodies.
func (j Job) Result(r Report, now time.Time) (check.Result, error) {
	if j.ID != r.ID || j.Fence == "" || j.Fence != r.Fence || !now.Before(j.Deadline) {
		return check.Result{}, ErrDenied
	}
	if r.Duration < 0 || r.Duration > j.Timeout+time.Second || (r.Status != 0 && (r.Status < 100 || r.Status > 599)) {
		return check.Result{}, ErrInvalid
	}
	switch r.Reason {
	case "":
		if r.Status/100 != 2 {
			return check.Result{}, ErrInvalid
		}
		return check.Healthy(r.Status, r.Duration, now), nil
	case check.ReasonPolicyDenied, check.ReasonRedirectDenied, check.ReasonInvalidURL:
		return Missing(check.ReasonDestinationDenied, now), nil
	case check.ReasonCanceled:
		return Missing(check.ReasonAgentUnavailable, now), nil
	case check.ReasonHTTP4xx:
		if r.Status/100 != 4 {
			return check.Result{}, ErrInvalid
		}
	case check.ReasonHTTP5xx:
		if r.Status/100 != 5 {
			return check.Result{}, ErrInvalid
		}
	case check.ReasonDNS, check.ReasonConnect, check.ReasonTLS, check.ReasonTimeout, check.ReasonResponseTooLarge:
	default:
		return check.Result{}, ErrInvalid
	}
	var status *int
	if r.Status != 0 {
		status = &r.Status
	}
	return check.Unhealthy(r.Reason, status, r.Duration, now), nil
}

// NewState validates a new agent registration before persistence.
func NewState(ownerID, id, name string, now time.Time) (State, error) {
	ownerID = strings.TrimSpace(ownerID)
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	if ownerID == "" || id == "" {
		return State{}, ErrInvalid
	}
	if name == "" || utf8.RuneCountInString(name) > maxNameLen {
		return State{}, ErrInvalid
	}
	return State{
		Key:      Key{Owner: ownerID, ID: id},
		Name:     name,
		Revision: 1,
		Capacity: Workers,
	}, nil
}

// HashGrant returns the durable hash of a one-use enrollment token.
func HashGrant(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// NewGrantToken returns a high-entropy enrollment token and its hash.
func NewGrantToken() (token, hash string, err error) {
	var raw [grantBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", "", fmt.Errorf("generate enrollment grant: %w", err)
	}
	token = hex.EncodeToString(raw[:])
	return token, HashGrant(token), nil
}

// FingerprintSHA256 returns the hex SHA-256 of a certificate DER.
func FingerprintSHA256(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// ApplyCertificate records a newly issued leaf, retaining the previous
// fingerprint for a bounded overlap window.
func (a *State) ApplyCertificate(fingerprint string, expires, now time.Time) error {
	if a.Revoked || fingerprint == "" || !expires.After(now) {
		return ErrDenied
	}
	if a.Current != "" && a.Current != fingerprint {
		a.Previous = a.Current
		overlapEnd := now.Add(Overlap)
		if expires.Before(overlapEnd) {
			overlapEnd = expires
		}
		a.PreviousUntil = overlapEnd
	}
	a.Current = fingerprint
	a.Expires = expires.UTC()
	a.GrantHash = ""
	a.GrantUntil = time.Time{}
	return nil
}

// Revoke marks the agent unusable and clears active grant material.
func (a *State) Revoke() {
	a.Revoked = true
	a.GrantHash = ""
	a.GrantUntil = time.Time{}
	a.Previous = ""
	a.PreviousUntil = time.Time{}
}

// LeaseDeadline is timeout + 15s per T011 budgets.
func LeaseDeadline(scheduledAt time.Time, timeout time.Duration) time.Time {
	return scheduledAt.UTC().Add(timeout + 15*time.Second)
}
