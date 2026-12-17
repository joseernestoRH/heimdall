package check

// T012 protocol / semantic failure reasons.
const (
	ReasonTCPRefused     FailureReason = "tcp_refused"
	ReasonNXDOMAIN       FailureReason = "nxdomain"
	ReasonTLSExpiry      FailureReason = "tls_expiry"
	ReasonAssertFailed   FailureReason = "assert_failed"
	ReasonStepFailed     FailureReason = "step_failed"
	ReasonSemanticFailed FailureReason = "semantic_failed"
)
