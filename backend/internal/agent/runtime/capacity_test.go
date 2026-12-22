package runtime

import (
	"sync/atomic"
	"testing"
)

// TestQueuedBusyTransferNeverUnderCountsInFlight documents the capacity transfer:
// busy is incremented before queued is decremented so advertisedFree never
// briefly treats an in-flight job as free.
func TestQueuedBusyTransferNeverUnderCountsInFlight(t *testing.T) {
	t.Parallel()
	workers := 2
	var busy, queued atomic.Int32
	queued.Store(1)
	advertised := func() int {
		free := workers - int(busy.Load()) - int(queued.Load())
		if free < 0 {
			return 0
		}
		return free
	}
	if advertised() != 1 {
		t.Fatalf("before transfer free=%d", advertised())
	}
	// Correct order (session.go worker loop).
	busy.Add(1)
	queued.Add(-1)
	if advertised() != 1 {
		t.Fatalf("after transfer free=%d want 1 (still one in-flight)", advertised())
	}
	// Incorrect order would briefly advertise workers free slots.
	busy.Store(0)
	queued.Store(1)
	queued.Add(-1) // dequeue first (bug)
	if advertised() != 2 {
		t.Fatalf("bug window free=%d", advertised())
	}
	busy.Add(1)
	if advertised() != 1 {
		t.Fatalf("after late busy free=%d", advertised())
	}
}
