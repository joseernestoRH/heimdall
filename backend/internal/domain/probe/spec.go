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
	Type    Type
	Version int

	// HTTP / http_assert / multi-step share URL or step URLs (public worker).
	HTTP   *HTTPSpec
	TCP    *TCPSpec
	DNS    *DNSSpec
	TLS    *TLSSpec
	Assert *AssertSpec
	Steps  []StepSpec
}

// HTTPSpec is the legacy single-request HTTP probe.
type HTTPSpec struct {
	URL     string
	Timeout time.Duration
}

// TCPSpec checks that a TCP dial succeeds.
type TCPSpec struct {
	Host    string
	Port    int
	Timeout time.Duration
}

// DNSSpec resolves A and/or AAAA and optionally expects an address.
type DNSSpec struct {
	Name    string
	QType   string // A, AAAA, or BOTH
	Timeout time.Duration
	Expect  string // optional exact IP
}

// TLSSpec verifies trust/hostname and certificate NotAfter threshold.
type TLSSpec struct {
	Host       string
	Port       int
	ServerName string
	WarnWithin time.Duration
	Timeout    time.Duration
}

// AssertSpec adds semantic checks on an HTTP response.
type AssertSpec struct {
	URL           string
	Timeout       time.Duration
	ExpectStatus  int
	HeaderName    string
	HeaderValue   string
	JSONPath      string // bounded dotted path, e.g. status
	JSONEquals    string
	JSONMustExist bool
}

// StepSpec is one multi-step transition.
type StepSpec struct {
	ID           string
	URL          string
	Method       string
	Timeout      time.Duration
	SecretHeader string // opaque secret ID for Authorization header value
	Assert       *AssertSpec
	Extract      []ExtractSpec
}

// ExtractSpec copies a bounded JSON field into a named variable.
type ExtractSpec struct {
	Name string
	Path string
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
			for _, ex := range st.Extract {
				if len(ex.Name) == 0 || len(ex.Path) == 0 {
					return fmt.Errorf("%w: extract", ErrInvalidSpec)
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
