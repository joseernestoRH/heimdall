// Package runtime is the outbound heimdall-agent control loop.
package runtime

import (
	"crypto/rand"
	"encoding/binary"
	"time"
)

const (
	// MinBackoff is the first reconnect delay.
	MinBackoff = time.Second
	// MaxBackoff caps the reconnect delay before jitter is applied.
	MaxBackoff = 30 * time.Second
	// HeartbeatEvery is the agent heartbeat interval.
	HeartbeatEvery = 15 * time.Second
	// MaxWorkers bounds concurrent private checks.
	MaxWorkers = 4
	// MaxPendingResults bounds unacknowledged observations held in memory.
	MaxPendingResults = 32
	// ShutdownGrace is how long in-flight checks may finish after SIGTERM.
	ShutdownGrace = 30 * time.Second
	// DefaultRenewThreshold renews after this fraction of the leaf lifetime.
	DefaultRenewThreshold = 0.66
	// MaxMessageBytes matches the control-plane gRPC frame cap.
	MaxMessageBytes = 64 << 10
)

// Backoff grows from MinBackoff to MaxBackoff after failed connects.
// A healthy session restarts the sequence.
type Backoff struct {
	current time.Duration
}

// Reset starts the next failure at MinBackoff.
func (b *Backoff) Reset() {
	if b == nil {
		return
	}
	b.current = 0
}

// Next returns the delay for this failure and advances the sequence.
// jitter is clamped to [0,1]. 0 shortens the base by 20 percent, 1 lengthens
// it by 20 percent, and the result stays inside [MinBackoff, MaxBackoff].
func (b *Backoff) Next(jitter float64) time.Duration {
	if b == nil {
		return MinBackoff
	}
	if jitter < 0 {
		jitter = 0
	}
	if jitter > 1 {
		jitter = 1
	}
	base := b.current
	if base < MinBackoff {
		base = MinBackoff
	}
	if base > MaxBackoff {
		base = MaxBackoff
	}
	factor := 0.8 + 0.4*jitter
	delay := time.Duration(float64(base) * factor)
	if delay < MinBackoff {
		delay = MinBackoff
	}
	if delay > MaxBackoff {
		delay = MaxBackoff
	}
	next := base * 2
	if next > MaxBackoff {
		next = MaxBackoff
	}
	b.current = next
	return delay
}

// AfterReconnect is the delay before the next dial.
// A session that heartbeated or received a server frame restarts at MinBackoff.
func AfterReconnect(b *Backoff, healthy bool, jitter float64) time.Duration {
	if healthy {
		b.Reset()
	}
	return b.Next(jitter)
}

// Jitter returns a uniform value in [0,1].
func Jitter() float64 {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return 0.5
	}
	return float64(binary.BigEndian.Uint64(buf[:])) / float64(^uint64(0))
}
