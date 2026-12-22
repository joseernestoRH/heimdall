// Package probe defines typed synthetic probe specifications and outcomes.
package probe

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Type discriminates registered probe strategies.
type Type string

const (
	TypeHTTP       Type = "http"
	TypeTCP        Type = "tcp"
	TypeDNS        Type = "dns"
	TypeTLSExpiry  Type = "tls_expiry"
	TypeHTTPAssert Type = "http_assert"
	TypeMultiStep  Type = "multi_step"
)

// Budgets from ADR-0012.
const (
	MaxSteps           = 5
	MaxTotalDeadline   = 60 * time.Second
	MaxResponseBody    = 256 * 1024
	MaxExtractValue    = 4 * 1024
	MaxExtractTotal    = 16 * 1024
	MaxLocations       = 5
	MaxTLSWarnDays     = 3650
	DefaultTLSWarnDays = 30
	MinTimeout         = time.Second
)

var (
	ErrInvalidType    = errors.New("unknown or invalid probe type")
	ErrInvalidSpec    = errors.New("invalid probe specification")
	ErrBudgetExceeded = errors.New("probe budget exceeded")
)

// Spec is a versioned discriminated probe configuration (no secrets plaintext).
type Spec struct {
	Type    Type `json:"type"`
	Version int  `json:"version"`

	// HTTP / http_assert / multi-step share URL or step URLs (public worker).
	HTTP   *HTTPSpec   `json:"http,omitempty"`
	TCP    *TCPSpec    `json:"tcp,omitempty"`
	DNS    *DNSSpec    `json:"dns,omitempty"`
	TLS    *TLSSpec    `json:"tls,omitempty"`
	Assert *AssertSpec `json:"assert,omitempty"`
	Steps  []StepSpec  `json:"steps,omitempty"`
}

// HTTPSpec is the legacy single-request HTTP probe.
type HTTPSpec struct {
	URL     string        `json:"url"`
	Timeout time.Duration `json:"timeout"`
}

// TCPSpec checks that a TCP dial succeeds.
type TCPSpec struct {
	Host    string        `json:"host"`
	Port    int           `json:"port"`
	Timeout time.Duration `json:"timeout"`
}

// DNSSpec resolves A and/or AAAA and optionally expects an address.
type DNSSpec struct {
	Name    string        `json:"name"`
	QType   string        `json:"qtype"` // A, AAAA, or BOTH
	Timeout time.Duration `json:"timeout"`
	Expect  string        `json:"expect,omitempty"` // optional exact IP
}

// TLSSpec verifies trust/hostname and certificate NotAfter threshold.
type TLSSpec struct {
	Host       string        `json:"host"`
	Port       int           `json:"port"`
	ServerName string        `json:"serverName,omitempty"`
	WarnWithin time.Duration `json:"warnWithin"`
	Timeout    time.Duration `json:"timeout"`
}

// AssertSpec adds semantic checks on an HTTP response.
type AssertSpec struct {
	URL           string        `json:"url,omitempty"`
	Timeout       time.Duration `json:"timeout,omitempty"`
	ExpectStatus  int           `json:"expectStatus,omitempty"`
	HeaderName    string        `json:"headerName,omitempty"`
	HeaderValue   string        `json:"headerValue,omitempty"`
	JSONPath      string        `json:"jsonPath,omitempty"` // bounded dotted path, e.g. status
	JSONEquals    string        `json:"jsonEquals,omitempty"`
	JSONMustExist bool          `json:"jsonMustExist,omitempty"`
}

// StepSpec is one multi-step transition.
type StepSpec struct {
	ID           string        `json:"id"`
	URL          string        `json:"url"`
	Method       string        `json:"method,omitempty"`
	Timeout      time.Duration `json:"timeout,omitempty"`
	SecretHeader string        `json:"secretHeader,omitempty"` // opaque secret ID for Authorization header value
	Assert       *AssertSpec   `json:"assert,omitempty"`
	Extract      []ExtractSpec `json:"extract,omitempty"`
}

// ExtractSpec copies a bounded JSON field into a named variable.
type ExtractSpec struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Validate rejects unknown types and budget violations.
func (s Spec) Validate() error {
	if s.Version < 1 {
		s.Version = 1
	}
	switch s.Type {
	case TypeHTTP, "":
		if s.Type == "" {
			s.Type = TypeHTTP
		}
		if s.HTTP == nil || strings.TrimSpace(s.HTTP.URL) == "" {
			return fmt.Errorf("%w: http url required", ErrInvalidSpec)
		}
		if s.HTTP.Timeout < time.Second || s.HTTP.Timeout > MaxTotalDeadline {
			return fmt.Errorf("%w: http timeout", ErrInvalidSpec)
		}
	case TypeTCP:
		if s.TCP == nil || s.TCP.Host == "" || s.TCP.Port < 1 || s.TCP.Port > 65535 {
			return fmt.Errorf("%w: tcp host/port", ErrInvalidSpec)
		}
	case TypeDNS:
		if s.DNS == nil || s.DNS.Name == "" {
			return fmt.Errorf("%w: dns name", ErrInvalidSpec)
		}
		qt := strings.ToUpper(s.DNS.QType)
		if qt == "" {
			qt = "A"
		}
		if qt != "A" && qt != "AAAA" && qt != "BOTH" {
			return fmt.Errorf("%w: dns qtype", ErrInvalidSpec)
		}
	case TypeTLSExpiry:
		if s.TLS == nil || s.TLS.Host == "" {
			return fmt.Errorf("%w: tls host", ErrInvalidSpec)
		}
		if s.TLS.WarnWithin <= 0 {
			s.TLS.WarnWithin = DefaultTLSWarnDays * 24 * time.Hour
		}
	case TypeHTTPAssert:
		if s.Assert == nil || s.Assert.URL == "" {
			return fmt.Errorf("%w: assert url", ErrInvalidSpec)
		}
	case TypeMultiStep:
		if len(s.Steps) == 0 || len(s.Steps) > MaxSteps {
			return fmt.Errorf("%w: steps 1..%d", ErrBudgetExceeded, MaxSteps)
		}
		total := 0
		for i, st := range s.Steps {
			if st.URL == "" || st.ID == "" {
				return fmt.Errorf("%w: step %d id/url", ErrInvalidSpec, i)
			}
			if strings.Contains(st.URL, "{{") || strings.Contains(st.URL, "}}") {
				return fmt.Errorf("%w: step %d destination must be static", ErrInvalidSpec, i)
			}
			for _, ex := range st.Extract {
				if len(ex.Name) == 0 || len(ex.Path) == 0 {
					return fmt.Errorf("%w: extract", ErrInvalidSpec)
				}
				if !extractNameOK(ex.Name) {
					return fmt.Errorf("%w: extract name", ErrInvalidSpec)
				}
				total += MaxExtractValue // budget reservation per extract slot
			}
		}
		if total > MaxExtractTotal {
			return fmt.Errorf("%w: extract total", ErrBudgetExceeded)
		}
	default:
		return fmt.Errorf("%w: %q", ErrInvalidType, s.Type)
	}
	return nil
}

// MonitorBudget is the execution cap for nested probe timeouts.
func MonitorBudget(monitorTimeout time.Duration) time.Duration {
	if monitorTimeout <= 0 || monitorTimeout > MaxTotalDeadline {
		return MaxTotalDeadline
	}
	return monitorTimeout
}

// WithMonitorBudget fills omitted nested timeouts from the monitor budget.
// Over-budget persisted values are left unchanged so write paths can reject them.
func (s Spec) WithMonitorBudget(monitorTimeout time.Duration) Spec {
	budget := MonitorBudget(monitorTimeout)
	fill := func(d time.Duration) time.Duration {
		if d <= 0 {
			return budget
		}
		return d
	}
	if s.HTTP != nil {
		cp := *s.HTTP
		cp.Timeout = fill(cp.Timeout)
		s.HTTP = &cp
	}
	if s.TCP != nil {
		cp := *s.TCP
		cp.Timeout = fill(cp.Timeout)
		s.TCP = &cp
	}
	if s.DNS != nil {
		cp := *s.DNS
		cp.Timeout = fill(cp.Timeout)
		s.DNS = &cp
	}
	if s.TLS != nil {
		cp := *s.TLS
		cp.Timeout = fill(cp.Timeout)
		s.TLS = &cp
	}
	if s.Assert != nil {
		cp := *s.Assert
		cp.Timeout = fill(cp.Timeout)
		s.Assert = &cp
	}
	if len(s.Steps) > 0 {
		steps := make([]StepSpec, len(s.Steps))
		copy(steps, s.Steps)
		for i := range steps {
			steps[i].Timeout = fill(steps[i].Timeout)
			if steps[i].Assert != nil {
				ac := *steps[i].Assert
				ac.Timeout = fill(ac.Timeout)
				steps[i].Assert = &ac
			}
		}
		s.Steps = steps
	}
	return s
}

// CapForExecution fills omitted timeouts and caps every nested timeout to budget.
func (s Spec) CapForExecution(monitorTimeout time.Duration) Spec {
	s = s.WithMonitorBudget(monitorTimeout)
	budget := MonitorBudget(monitorTimeout)
	capTo := func(d time.Duration) time.Duration {
		if d <= 0 || d > budget {
			return budget
		}
		return d
	}
	if s.HTTP != nil {
		cp := *s.HTTP
		cp.Timeout = capTo(cp.Timeout)
		s.HTTP = &cp
	}
	if s.TCP != nil {
		cp := *s.TCP
		cp.Timeout = capTo(cp.Timeout)
		s.TCP = &cp
	}
	if s.DNS != nil {
		cp := *s.DNS
		cp.Timeout = capTo(cp.Timeout)
		s.DNS = &cp
	}
	if s.TLS != nil {
		cp := *s.TLS
		cp.Timeout = capTo(cp.Timeout)
		s.TLS = &cp
	}
	if s.Assert != nil {
		cp := *s.Assert
		cp.Timeout = capTo(cp.Timeout)
		s.Assert = &cp
	}
	if len(s.Steps) > 0 {
		steps := make([]StepSpec, len(s.Steps))
		copy(steps, s.Steps)
		for i := range steps {
			steps[i].Timeout = capTo(steps[i].Timeout)
			if steps[i].Assert != nil {
				ac := *steps[i].Assert
				ac.Timeout = capTo(ac.Timeout)
				steps[i].Assert = &ac
			}
		}
		s.Steps = steps
	}
	return s
}

// ValidateBudget rejects nested timeouts outside 1s..min(monitor timeout, 60s).
func (s Spec) ValidateBudget(monitorTimeout time.Duration) error {
	budget := MonitorBudget(monitorTimeout)
	check := func(d time.Duration, field string) error {
		if d <= 0 {
			return nil
		}
		if d < MinTimeout || d > budget {
			return fmt.Errorf("%w: %s timeout", ErrInvalidSpec, field)
		}
		return nil
	}
	switch s.Type {
	case TypeHTTP, "":
		if s.HTTP != nil {
			return check(s.HTTP.Timeout, "http")
		}
	case TypeTCP:
		if s.TCP != nil {
			return check(s.TCP.Timeout, "tcp")
		}
	case TypeDNS:
		if s.DNS != nil {
			return check(s.DNS.Timeout, "dns")
		}
	case TypeTLSExpiry:
		if s.TLS != nil {
			return check(s.TLS.Timeout, "tls")
		}
	case TypeHTTPAssert:
		if s.Assert != nil {
			return check(s.Assert.Timeout, "http_assert")
		}
	case TypeMultiStep:
		for i, st := range s.Steps {
			if err := check(st.Timeout, fmt.Sprintf("step %d", i)); err != nil {
				return err
			}
			if st.Assert != nil {
				if err := check(st.Assert.Timeout, fmt.Sprintf("step %d assert", i)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func extractNameOK(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' {
			continue
		}
		if i > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}
