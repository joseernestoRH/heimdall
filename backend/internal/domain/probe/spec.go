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
