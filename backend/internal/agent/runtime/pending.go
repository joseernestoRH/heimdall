package runtime

import (
	"context"
	"sync"

	"google.golang.org/protobuf/proto"

	agentv1 "github.com/joseernestoRH/heimdall/backend/internal/gen/agent/v1"
)

// Pending holds unacknowledged results across reconnects, capped at MaxPendingResults.
type Pending struct {
	mu     sync.Mutex
	items  []*agentv1.Result
	notify chan struct{}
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

// Add stores a result until a receipt arrives. It waits while the buffer is full.
func (p *Pending) Add(ctx context.Context, res *agentv1.Result) error {
	if p == nil || res == nil {
		return nil
	}
	item := proto.Clone(res).(*agentv1.Result)
	for {
		p.mu.Lock()
		if len(p.items) < MaxPendingResults {
			p.items = append(p.items, item)
			p.mu.Unlock()
			return nil
		}
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.notify:
		}
	}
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
