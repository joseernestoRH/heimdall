package runtime

import (
	"crypto/x509"
	"time"
)

// ShouldRenew reports whether now has reached threshold of the leaf lifetime.
// threshold is clamped to (0,1). The default is 66 percent.
func ShouldRenew(cert *x509.Certificate, threshold float64, now time.Time) bool {
	if cert == nil {
		return false
	}
	if threshold <= 0 || threshold >= 1 {
		threshold = DefaultRenewThreshold
	}
	life := cert.NotAfter.Sub(cert.NotBefore)
	if life <= 0 {
		return true
	}
	renewAt := cert.NotBefore.Add(time.Duration(float64(life) * threshold))
	return !now.Before(renewAt)
}
