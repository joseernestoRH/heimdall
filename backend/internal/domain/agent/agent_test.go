package agent_test

import (
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

func TestStatus(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	base := agent.State{
		Key:      agent.Key{Owner: "o1", ID: "a1"},
		Current:  "fp",
		Expires:  now.Add(time.Hour),
		LastBeat: now.Add(-time.Second),
	}
	cases := []struct {
		name string
		mut  func(agent.State) agent.State
		want string
	}{
		{"revoked", func(s agent.State) agent.State { s.Revoked = true; return s }, "revoked"},
		{"pending", func(s agent.State) agent.State { s.Current = ""; return s }, "pending_enrollment"},
		{"online", func(s agent.State) agent.State { return s }, "online"},
		{"degraded", func(s agent.State) agent.State { s.LastBeat = now.Add(-2 * agent.Heartbeat); return s }, "degraded"},
		{"offline heartbeat", func(s agent.State) agent.State { s.LastBeat = now.Add(-4 * agent.Heartbeat); return s }, "offline"},
		{"offline expired", func(s agent.State) agent.State { s.Expires = now; return s }, "offline"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.mut(base).Status(now); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestAllowsFingerprintOverlap(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	st := agent.State{
		Key:           agent.Key{Owner: "o1", ID: "a1"},
		Current:       "new",
		Previous:      "old",
		PreviousUntil: now.Add(agent.Overlap),
		Expires:       now.Add(time.Hour),
	}
	if !st.Allows(agent.Principal{Key: st.Key, Fingerprint: "new"}, now) {
		t.Fatal("current fingerprint should allow")
	}
	if !st.Allows(agent.Principal{Key: st.Key, Fingerprint: "old"}, now) {
		t.Fatal("previous fingerprint should allow within overlap")
	}
	if st.Allows(agent.Principal{Key: st.Key, Fingerprint: "old"}, now.Add(agent.Overlap)) {
		t.Fatal("previous fingerprint must expire with overlap")
	}
	foreign := st
	foreign.Key.Owner = "other"
	if foreign.Allows(agent.Principal{Key: st.Key, Fingerprint: "new"}, now) {
		t.Fatal("foreign owner must deny")
	}
}

func TestJobResultMissingObservations(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	job := agent.Job{
		ID: "j1", Fence: "f1", Timeout: 5 * time.Second, Deadline: now.Add(time.Minute),
	}
	res, err := job.Result(agent.Report{
		ID: "j1", Fence: "f1", Reason: check.ReasonPolicyDenied,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != check.OutcomeUnknown || res.FailureReason != check.ReasonDestinationDenied {
		t.Fatalf("policy denial must be missing observation, got %+v", res)
	}
	if _, err := job.Result(agent.Report{ID: "j1", Fence: "wrong"}, now); err != agent.ErrDenied {
		t.Fatalf("bad fence: %v", err)
	}
	if _, err := job.Result(agent.Report{ID: "j1", Fence: "f1", Status: 200}, now.Add(time.Minute)); err != agent.ErrDenied {
		t.Fatalf("expired lease: %v", err)
	}
}

func TestJobResultHealthyAndUnhealthy(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	job := agent.Job{ID: "j1", Fence: "f1", Timeout: time.Second, Deadline: now.Add(time.Minute)}
	ok, err := job.Result(agent.Report{ID: "j1", Fence: "f1", Status: 200, Duration: 10 * time.Millisecond}, now)
	if err != nil || ok.Outcome != check.OutcomeHealthy || ok.StatusCode == nil || *ok.StatusCode != 200 {
		t.Fatalf("healthy: %+v %v", ok, err)
	}
	bad, err := job.Result(agent.Report{ID: "j1", Fence: "f1", Status: 503, Duration: 10 * time.Millisecond, Reason: check.ReasonHTTP5xx}, now)
	if err != nil || bad.Outcome != check.OutcomeUnhealthy {
		t.Fatalf("unhealthy: %+v %v", bad, err)
	}
}

func TestNewGrantTokenAndHash(t *testing.T) {
	tok, hash, err := agent.NewGrantToken()
	if err != nil || tok == "" || hash == "" || agent.HashGrant(tok) != hash {
		t.Fatalf("grant: tok=%q hash=%q err=%v", tok, hash, err)
	}
	if agent.HashGrant("other") == hash {
		t.Fatal("hashes must differ")
	}
}

func TestNewStateRevokeAndLeaseDeadline(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	st, err := agent.NewState(" owner ", " agent-1 ", "  payments  ", now)
	if err != nil {
		t.Fatal(err)
	}
	if st.Owner != "owner" || st.ID != "agent-1" || st.Name != "payments" || st.Revision != 1 || st.Capacity != agent.Workers {
		t.Fatalf("state = %+v", st)
	}
	if _, err := agent.NewState("", "a", "n", now); err != agent.ErrInvalid {
		t.Fatalf("empty owner: %v", err)
	}
	if _, err := agent.NewState("o", "a", "", now); err != agent.ErrInvalid {
		t.Fatalf("empty name: %v", err)
	}
	st.GrantHash = "h"
	st.Current = "fp"
	st.Previous = "old"
	st.Revoke()
	if !st.Revoked || st.GrantHash != "" || st.Previous != "" {
		t.Fatalf("revoke = %+v", st)
	}
	deadline := agent.LeaseDeadline(now, 5*time.Second)
	if !deadline.Equal(now.Add(5*time.Second + 15*time.Second)) {
		t.Fatalf("deadline = %s", deadline)
	}
}

func TestApplyCertificateOverlap(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	st := agent.State{Key: agent.Key{Owner: "o", ID: "a"}, Current: "old", Expires: now.Add(time.Hour)}
	if err := st.ApplyCertificate("new", now.Add(agent.LeafTTL), now); err != nil {
		t.Fatal(err)
	}
	if st.Current != "new" || st.Previous != "old" || !st.PreviousUntil.Equal(now.Add(agent.Overlap)) {
		t.Fatalf("overlap not recorded: %+v", st)
	}
}
