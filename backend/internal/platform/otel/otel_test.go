package otel_test

import (
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/platform/otel"
)

func TestExportQueue_DropsWhenSaturated(t *testing.T) {
	t.Parallel()
	q := otel.NewExportQueue(2)
	if !q.TryPush() || !q.TryPush() {
		t.Fatal("expected first two pushes to succeed")
	}
	if q.TryPush() {
		t.Fatal("expected drop when saturated")
	}
	if q.Drops() != 1 {
		t.Fatalf("drops=%d", q.Drops())
	}
	q.Pop()
	if !q.TryPush() {
		t.Fatal("expected push after pop")
	}
}
