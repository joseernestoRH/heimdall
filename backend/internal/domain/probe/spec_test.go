package probe_test

import (
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
)

func TestSpecValidateMatrix(t *testing.T) {
	t.Parallel()
	ok := probe.Spec{Type: probe.TypeTCP, Version: 1, TCP: &probe.TCPSpec{Host: "127.0.0.1", Port: 80, Timeout: time.Second}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := probe.Spec{Type: "script", Version: 1}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected unknown type")
	}
	steps := make([]probe.StepSpec, probe.MaxSteps+1)
	for i := range steps {
		steps[i] = probe.StepSpec{ID: "s", URL: "https://example.com"}
	}
	multi := probe.Spec{Type: probe.TypeMultiStep, Version: 1, Steps: steps}
	if err := multi.Validate(); err == nil {
		t.Fatal("expected step budget")
	}
}

func TestValidateBudgetRejectsOverMonitorTimeout(t *testing.T) {
	t.Parallel()
	spec := probe.Spec{Type: probe.TypeTCP, Version: 1, TCP: &probe.TCPSpec{Host: "example.com", Port: 443, Timeout: 11 * time.Second}}
	if err := spec.ValidateBudget(10 * time.Second); err == nil {
		t.Fatal("expected nested timeout above monitor budget to fail")
	}
	ok := probe.Spec{Type: probe.TypeTCP, Version: 1, TCP: &probe.TCPSpec{Host: "example.com", Port: 443, Timeout: 10 * time.Second}}
	if err := ok.ValidateBudget(10 * time.Second); err != nil {
		t.Fatal(err)
	}
	omitted := probe.Spec{Type: probe.TypeDNS, Version: 1, DNS: &probe.DNSSpec{Name: "example.com", QType: "A"}}
	filled := omitted.WithMonitorBudget(7 * time.Second)
	if filled.DNS.Timeout != 7*time.Second {
		t.Fatalf("omitted timeout=%v", filled.DNS.Timeout)
	}
	over := probe.Spec{Type: probe.TypeMultiStep, Version: 1, Steps: []probe.StepSpec{{ID: "s1", URL: "https://example.com", Timeout: 2 * time.Minute}}}
	capped := over.CapForExecution(5 * time.Second)
	if capped.Steps[0].Timeout != 5*time.Second {
		t.Fatalf("capped=%v", capped.Steps[0].Timeout)
	}
}

func TestValidateLocations(t *testing.T) {
	t.Parallel()
	if err := probe.ValidateLocations(nil); err == nil {
		t.Fatal("empty")
	}
	locs := []probe.Location{{Type: probe.LocationPublic}, {Type: probe.LocationAgent, AgentID: "a1"}}
	if err := probe.ValidateLocations(locs); err != nil {
		t.Fatal(err)
	}
	if probe.DefaultLocations("private_agent", "a1")[0].ID() != "agent:a1" {
		t.Fatal("default private")
	}
	if probe.DefaultLocations("", "")[0].ID() != "public" {
		t.Fatal("default public")
	}
}
