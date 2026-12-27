package telemetry

import "testing"

func TestForbiddenMetricLabel(t *testing.T) {
	for _, key := range []string{"user_id", "user.id", "enduser.id", "url", "http.url", "http.target"} {
		if !ForbiddenMetricLabel(key) {
			t.Fatalf("expected forbidden %s", key)
		}
	}
	if ForbiddenMetricLabel("service.name") {
		t.Fatal("service.name must be allowed")
	}
}

func TestSeriesBudgetRejectsOverflow(t *testing.T) {
	budget := NewSeriesBudget(2)
	if err := budget.Allow("owner-a", "checkout|requests"); err != nil {
		t.Fatal(err)
	}
	if err := budget.Allow("owner-a", "checkout|latency"); err != nil {
		t.Fatal(err)
	}
	if err := budget.Allow("owner-a", "checkout|errors"); err == nil {
		t.Fatal("expected cardinality rejection")
	}
	if err := budget.Allow("owner-b", "checkout|errors"); err != nil {
		t.Fatal("other owner must have an independent budget")
	}
}
