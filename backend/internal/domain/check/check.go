package check

import "time"

// Outcome is the health classification of a completed probe attempt.
type Outcome string

const (
	OutcomeHealthy   Outcome = "healthy"
	OutcomeUnhealthy Outcome = "unhealthy"
)

// FailureReason classifies why a probe was unhealthy or failed policy/transport.
type FailureReason string

const (
	ReasonDNS              FailureReason = "dns"
	ReasonPolicyDenied     FailureReason = "policy_denied"
	ReasonConnect          FailureReason = "connect"
	ReasonTLS              FailureReason = "tls"
	ReasonTimeout          FailureReason = "timeout"
	ReasonRedirectDenied   FailureReason = "redirect_denied"
	ReasonResponseTooLarge FailureReason = "response_too_large"
	ReasonHTTP4xx          FailureReason = "http_4xx"
	ReasonHTTP5xx          FailureReason = "http_5xx"
	ReasonInvalidURL       FailureReason = "invalid_url"
	ReasonCanceled         FailureReason = "canceled"
)

// Result is the outcome of a single ProbeClient.Check call.
type Result struct {
	Outcome       Outcome
	StatusCode    *int
	Duration      time.Duration
	FailureReason FailureReason
	CheckedAt     time.Time
}

// Healthy builds a successful probe result.
func Healthy(statusCode int, duration time.Duration, at time.Time) Result {
	code := statusCode
	return Result{
		Outcome:    OutcomeHealthy,
		StatusCode: &code,
		Duration:   duration,
		CheckedAt:  at.UTC(),
	}
}

// Unhealthy builds a failed probe result with an optional HTTP status.
func Unhealthy(reason FailureReason, statusCode *int, duration time.Duration, at time.Time) Result {
	return Result{
		Outcome:       OutcomeUnhealthy,
		StatusCode:    statusCode,
		Duration:      duration,
		FailureReason: reason,
		CheckedAt:     at.UTC(),
	}
}
