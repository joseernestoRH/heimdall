package runtime

import (
	"context"
	"errors"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	agentv1 "github.com/joseernestoRH/heimdall/backend/internal/gen/agent/v1"
)

// Pending holds unacknowledged results across reconnects, capped at MaxPendingResults.
// Reserved slots cover accepted jobs that have not yet produced a result, so capacity
// accounts for queued and running work before the buffer fills.
type Pending struct {
	mu       sync.Mutex
	items    []*agentv1.Result
	reserved int
	notify   chan struct{}
}

// NewPending returns an empty bounded result buffer.
func NewPending() *Pending {
	return &Pending{notify: make(chan struct{}, 1)}
}

// Len is the number of results still waiting for a receipt.
func (p *Pending) Len() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.items)
}

// Occupancy is results plus reserved in-flight slots.
func (p *Pending) Occupancy() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.items) + p.reserved
}

// ErrPendingFull is returned when the unacked result buffer cannot accept more work.
var ErrPendingFull = errors.New("pending result buffer full")

// TryReserve claims one slot before accepting a job. False means the agent must not take more work.
func (p *Pending) TryReserve() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.items)+p.reserved >= MaxPendingResults {
		return false
	}
	p.reserved++
	return true
}

// ReleaseReserve drops a reservation when a job is abandoned before producing a result.
func (p *Pending) ReleaseReserve() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.reserved > 0 {
		p.reserved--
	}
}

// Add stores a result until a receipt arrives, consuming one prior reservation when present.
// When the buffer is full it waits briefly for an ACK; it never blocks indefinitely.
func (p *Pending) Add(ctx context.Context, res *agentv1.Result) error {
	if p == nil || res == nil {
		return nil
	}
	item := proto.Clone(res).(*agentv1.Result)
	deadline := time.Now().Add(2 * time.Second)
	for {
		p.mu.Lock()
		if p.reserved > 0 {
			p.reserved--
			p.items = append(p.items, item)
			p.mu.Unlock()
			return nil
		}
		if len(p.items) < MaxPendingResults {
			p.items = append(p.items, item)
			p.mu.Unlock()
			return nil
		}
		p.mu.Unlock()
		if time.Now().After(deadline) {
			return ErrPendingFull
		}
		wait := time.Until(deadline)
		if wait <= 0 {
			return ErrPendingFull
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-p.notify:
			timer.Stop()
		case <-timer.C:
			return ErrPendingFull
		}
	}
}

// TryAdd stores a result only if capacity remains (used on reconnect replay).
func (p *Pending) TryAdd(res *agentv1.Result) error {
	if p == nil || res == nil {
		return nil
	}
	item := proto.Clone(res).(*agentv1.Result)
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.items)+p.reserved >= MaxPendingResults {
		return ErrPendingFull
	}
	p.items = append(p.items, item)
	return nil
}

// Ack drops the result so it is not replayed. A rejected receipt is still removed.
func (p *Pending) Ack(id string) {
	if p == nil || id == "" {
		return
	}
	p.mu.Lock()
	for i, item := range p.items {
		if item.GetId() == id {
			p.items = append(p.items[:i], p.items[i+1:]...)
			break
		}
	}
	p.mu.Unlock()
	select {
	case p.notify <- struct{}{}:
	default:
	}
}

// Snapshot copies currently unacknowledged results for replay on the next stream.
func (p *Pending) Snapshot() []*agentv1.Result {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]*agentv1.Result, len(p.items))
	for i, item := range p.items {
		out[i] = proto.Clone(item).(*agentv1.Result)
	}
	return out
}
