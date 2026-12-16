package monitor

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func validInput() NewMonitorInput {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	return NewMonitorInput{
		ID:        "mon-1",
		OwnerID:   "owner-1",
		Name:      "Example API",
		URL:       "https://example.com/health",
		Interval:  30 * time.Second,
		Timeout:   5 * time.Second,
		Enabled:   true,
		CreatedAt: now,
		UpdatedAt: now,
		Version:   1,
	}
}

func TestNewMonitorValid(t *testing.T) {
	in := validInput()
	in.Name = "  Example API  "
	in.URL = "HTTPS://Example.COM/health"

	got, err := NewMonitor(in)
	if err != nil {
		t.Fatalf("NewMonitor: %v", err)
	}
	if got.Name != "Example API" {
		t.Fatalf("Name = %q, want trimmed value", got.Name)
	}
	if got.URL != "https://example.com/health" {
		t.Fatalf("URL = %q, want normalized scheme and host", got.URL)
	}
	if got.CreatedAt.Location() != time.UTC {
		t.Fatalf("CreatedAt location = %v, want UTC", got.CreatedAt.Location())
	}
}

func TestNewMonitorValidation(t *testing.T) {
	longName := strings.Repeat("a", 121)

	tests := []struct {
		name      string
		mutate    func(*NewMonitorInput)
		wantField string
	}{
		{name: "empty name", mutate: func(in *NewMonitorInput) { in.Name = "" }, wantField: "name"},
		{name: "whitespace name", mutate: func(in *NewMonitorInput) { in.Name = "   " }, wantField: "name"},
		{name: "name too long", mutate: func(in *NewMonitorInput) { in.Name = longName }, wantField: "name"},
		{name: "empty url", mutate: func(in *NewMonitorInput) { in.URL = "" }, wantField: "url"},
		{name: "ftp scheme", mutate: func(in *NewMonitorInput) { in.URL = "ftp://example.com" }, wantField: "url"},
		{name: "file scheme", mutate: func(in *NewMonitorInput) { in.URL = "file:///tmp/x" }, wantField: "url"},
		{name: "javascript scheme", mutate: func(in *NewMonitorInput) { in.URL = "javascript:alert(1)" }, wantField: "url"},
		{name: "missing host", mutate: func(in *NewMonitorInput) { in.URL = "https:///path" }, wantField: "url"},
		{name: "relative url", mutate: func(in *NewMonitorInput) { in.URL = "/health" }, wantField: "url"},
		{name: "interval too small", mutate: func(in *NewMonitorInput) { in.Interval = 29 * time.Second }, wantField: "interval"},
		{name: "zero interval", mutate: func(in *NewMonitorInput) { in.Interval = 0 }, wantField: "interval"},
		{name: "timeout too small", mutate: func(in *NewMonitorInput) { in.Timeout = 0 }, wantField: "timeout"},
		{name: "timeout too large", mutate: func(in *NewMonitorInput) {
			in.Interval = 120 * time.Second
			in.Timeout = 61 * time.Second
		}, wantField: "timeout"},
		{name: "timeout exceeds interval", mutate: func(in *NewMonitorInput) {
			in.Interval = 30 * time.Second
			in.Timeout = 31 * time.Second
		}, wantField: "timeout"},
		{name: "empty owner", mutate: func(in *NewMonitorInput) { in.OwnerID = " " }, wantField: "ownerId"},
		{name: "empty id", mutate: func(in *NewMonitorInput) { in.ID = "" }, wantField: "id"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := validInput()
			tt.mutate(&in)

			_, err := NewMonitor(in)
			if err == nil {
				t.Fatal("expected validation error")
			}
			if !errors.Is(err, ErrValidation) {
				t.Fatalf("error %v is not ErrValidation", err)
			}

			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("error %v is not *ValidationError", err)
			}
			if verr.Field != tt.wantField {
				t.Fatalf("field = %q, want %q (%v)", verr.Field, tt.wantField, err)
			}
		})
	}
}

func TestNewMonitorTimeoutEqualToInterval(t *testing.T) {
	in := validInput()
	in.Timeout = in.Interval
	if _, err := NewMonitor(in); err != nil {
		t.Fatalf("timeout equal to interval should be valid: %v", err)
	}
}

func TestNewMonitorPrivateAgent(t *testing.T) {
	in := validInput()
	in.Execution = ExecutionPrivateAgent
	in.URL = ""
	in.AgentID = "agent-1"
	in.Alias = "svc_ready-1"

	got, err := NewMonitor(in)
	if err != nil {
		t.Fatalf("NewMonitor: %v", err)
	}
	if got.Execution != ExecutionPrivateAgent || got.AgentID != "agent-1" || got.Alias != "svc_ready-1" || got.URL != "" {
		t.Fatalf("private monitor = %#v", got)
	}
	if got.ExecutionMode() != ExecutionPrivateAgent {
		t.Fatalf("ExecutionMode = %q", got.ExecutionMode())
	}
}

func TestNewMonitorPrivateValidation(t *testing.T) {
	tests := []struct {
		name      string
		mutate    func(*NewMonitorInput)
		wantField string
	}{
		{name: "private with url", mutate: func(in *NewMonitorInput) {
			in.Execution = ExecutionPrivateAgent
			in.URL = "https://example.com"
			in.AgentID = "agent-1"
			in.Alias = "alias1"
		}, wantField: "url"},
		{name: "private missing agent", mutate: func(in *NewMonitorInput) {
			in.Execution = ExecutionPrivateAgent
			in.URL = ""
			in.AgentID = ""
			in.Alias = "alias1"
		}, wantField: "agentId"},
		{name: "private padded agent", mutate: func(in *NewMonitorInput) {
			in.Execution = ExecutionPrivateAgent
			in.URL = ""
			in.AgentID = " agent-1 "
			in.Alias = "alias1"
		}, wantField: "agentId"},
		{name: "private bad alias", mutate: func(in *NewMonitorInput) {
			in.Execution = ExecutionPrivateAgent
			in.URL = ""
			in.AgentID = "agent-1"
			in.Alias = "bad alias"
		}, wantField: "alias"},
		{name: "public with agent", mutate: func(in *NewMonitorInput) {
			in.AgentID = "agent-1"
		}, wantField: "agentId"},
		{name: "public with alias", mutate: func(in *NewMonitorInput) {
			in.Alias = "alias1"
		}, wantField: "alias"},
		{name: "unknown execution", mutate: func(in *NewMonitorInput) {
			in.Execution = "other"
		}, wantField: "execution"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := validInput()
			tt.mutate(&in)
			_, err := NewMonitor(in)
			if err == nil {
				t.Fatal("expected validation error")
			}
			var verr *ValidationError
			if !errors.As(err, &verr) || verr.Field != tt.wantField {
				t.Fatalf("err=%v want field %q", err, tt.wantField)
			}
		})
	}
}

func TestExecutionModeLegacyEmpty(t *testing.T) {
	m := Monitor{}
	if m.ExecutionMode() != ExecutionPublicHTTP {
		t.Fatalf("ExecutionMode = %q", m.ExecutionMode())
	}
}
