package incident

import "time"

// NextBackoff returns the delay before attempt number (1-based after a failure).
// delay = min(base * 2^(attempt-1), max). Attempt < 1 is treated as 1.
func NextBackoff(attempt int, base, max time.Duration) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if base <= 0 {
		base = time.Second
	}
	if max <= 0 {
		max = 15 * time.Minute
	}
	d := base
	for i := 1; i < attempt; i++ {
		if d >= max/2 {
			return max
		}
		d *= 2
	}
	if d > max {
		return max
	}
	return d
}
