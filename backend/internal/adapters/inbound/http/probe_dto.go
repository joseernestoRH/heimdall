package http

import (
	"fmt"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
)

// probeRequest is the typed create/patch payload. Timeouts are whole seconds.
type probeRequest struct {
	Type    string          `json:"type"`
	Version int             `json:"version"`
	HTTP    *httpProbeDTO   `json:"http,omitempty"`
	TCP     *tcpProbeDTO    `json:"tcp,omitempty"`
	DNS     *dnsProbeDTO    `json:"dns,omitempty"`
	TLS     *tlsProbeDTO    `json:"tls,omitempty"`
	Assert  *assertProbeDTO `json:"assert,omitempty"`
	Steps   []stepProbeDTO  `json:"steps,omitempty"`
}

type httpProbeDTO struct {
	URL            string `json:"url"`
	TimeoutSeconds int64  `json:"timeoutSeconds"`
}

type tcpProbeDTO struct {
	Host           string `json:"host"`
	Port           int    `json:"port"`
	TimeoutSeconds int64  `json:"timeoutSeconds"`
}

type dnsProbeDTO struct {
	Name           string `json:"name"`
	QType          string `json:"qtype"`
	TimeoutSeconds int64  `json:"timeoutSeconds"`
	Expect         string `json:"expect,omitempty"`
}

type tlsProbeDTO struct {
	Host           string `json:"host"`
	Port           int    `json:"port"`
	ServerName     string `json:"serverName,omitempty"`
	WarnWithinDays int    `json:"warnWithinDays"`
	TimeoutSeconds int64  `json:"timeoutSeconds"`
}

type assertProbeDTO struct {
	URL            string `json:"url,omitempty"`
	TimeoutSeconds int64  `json:"timeoutSeconds,omitempty"`
	ExpectStatus   int    `json:"expectStatus,omitempty"`
	HeaderName     string `json:"headerName,omitempty"`
	HeaderValue    string `json:"headerValue,omitempty"`
	JSONPath       string `json:"jsonPath,omitempty"`
	JSONEquals     string `json:"jsonEquals,omitempty"`
	JSONMustExist  bool   `json:"jsonMustExist,omitempty"`
}

type stepProbeDTO struct {
	ID             string          `json:"id"`
	URL            string          `json:"url"`
	Method         string          `json:"method,omitempty"`
	TimeoutSeconds int64           `json:"timeoutSeconds,omitempty"`
	SecretHeader   string          `json:"secretHeader,omitempty"`
	Assert         *assertProbeDTO `json:"assert,omitempty"`
	Extract        []extractDTO    `json:"extract,omitempty"`
}

type extractDTO struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func specFromDTO(dto *probeRequest, fallbackURL string, timeout time.Duration, probeType string) (probe.Spec, error) {
	if dto != nil && strings.TrimSpace(dto.Type) != "" {
		return dto.toSpec(timeout)
	}
	return probeFromType(probe.Type(strings.TrimSpace(probeType)), fallbackURL, timeout), nil
}

func (d probeRequest) toSpec(defaultTimeout time.Duration) (probe.Spec, error) {
	pt := probe.Type(strings.TrimSpace(d.Type))
	ver := d.Version
	if ver < 1 {
		ver = 1
	}
	s := probe.Spec{Type: pt, Version: ver}
	switch pt {
	case probe.TypeHTTP, "":
		s.Type = probe.TypeHTTP
		if d.HTTP != nil {
			to, err := nestedTimeout(d.HTTP.TimeoutSeconds, defaultTimeout, "probe.http.timeoutSeconds")
			if err != nil {
				return probe.Spec{}, err
			}
			s.HTTP = &probe.HTTPSpec{URL: strings.TrimSpace(d.HTTP.URL), Timeout: to}
		}
	case probe.TypeTCP:
		if d.TCP != nil {
			to, err := nestedTimeout(d.TCP.TimeoutSeconds, defaultTimeout, "probe.tcp.timeoutSeconds")
			if err != nil {
				return probe.Spec{}, err
			}
			s.TCP = &probe.TCPSpec{Host: strings.TrimSpace(d.TCP.Host), Port: d.TCP.Port, Timeout: to}
		}
	case probe.TypeDNS:
		if d.DNS != nil {
			qt := strings.TrimSpace(d.DNS.QType)
			if qt == "" {
				qt = "A"
			}
			to, err := nestedTimeout(d.DNS.TimeoutSeconds, defaultTimeout, "probe.dns.timeoutSeconds")
			if err != nil {
				return probe.Spec{}, err
			}
			s.DNS = &probe.DNSSpec{Name: strings.TrimSpace(d.DNS.Name), QType: qt, Timeout: to, Expect: strings.TrimSpace(d.DNS.Expect)}
		}
	case probe.TypeTLSExpiry:
		if d.TLS != nil {
			port := d.TLS.Port
			if port == 0 {
				port = 443
			}
			warn := time.Duration(d.TLS.WarnWithinDays) * 24 * time.Hour
			if warn <= 0 {
				warn = probe.DefaultTLSWarnDays * 24 * time.Hour
			}
			to, err := nestedTimeout(d.TLS.TimeoutSeconds, defaultTimeout, "probe.tls.timeoutSeconds")
			if err != nil {
				return probe.Spec{}, err
			}
			s.TLS = &probe.TLSSpec{
				Host: strings.TrimSpace(d.TLS.Host), Port: port, ServerName: strings.TrimSpace(d.TLS.ServerName),
				WarnWithin: warn, Timeout: to,
			}
		}
	case probe.TypeHTTPAssert:
		if d.Assert != nil {
			as, err := d.Assert.toSpec(defaultTimeout)
			if err != nil {
				return probe.Spec{}, err
			}
			s.Assert = as
		}
	case probe.TypeMultiStep:
		for i, st := range d.Steps {
			to, err := nestedTimeout(st.TimeoutSeconds, defaultTimeout, fmt.Sprintf("probe.steps[%d].timeoutSeconds", i))
			if err != nil {
				return probe.Spec{}, err
			}
			step := probe.StepSpec{
				ID: strings.TrimSpace(st.ID), URL: strings.TrimSpace(st.URL), Method: strings.TrimSpace(st.Method),
				Timeout: to, SecretHeader: strings.TrimSpace(st.SecretHeader),
			}
			if st.Assert != nil {
				as, err := st.Assert.toSpec(defaultTimeout)
				if err != nil {
					return probe.Spec{}, err
				}
				step.Assert = as
			}
			for _, ex := range st.Extract {
				step.Extract = append(step.Extract, probe.ExtractSpec{Name: strings.TrimSpace(ex.Name), Path: strings.TrimSpace(ex.Path)})
			}
			s.Steps = append(s.Steps, step)
		}
	}
	return s, nil
}

func (a *assertProbeDTO) toSpec(defaultTimeout time.Duration) (*probe.AssertSpec, error) {
	if a == nil {
		return nil, nil
	}
	to, err := nestedTimeout(a.TimeoutSeconds, defaultTimeout, "probe.assert.timeoutSeconds")
	if err != nil {
		return nil, err
	}
	return &probe.AssertSpec{
		URL: strings.TrimSpace(a.URL), Timeout: to,
		ExpectStatus: a.ExpectStatus, HeaderName: strings.TrimSpace(a.HeaderName), HeaderValue: a.HeaderValue,
		JSONPath: strings.TrimSpace(a.JSONPath), JSONEquals: a.JSONEquals, JSONMustExist: a.JSONMustExist,
	}, nil
}

func specToDTO(s probe.Spec) *probeRequest {
	if s.Type == "" {
		return nil
	}
	d := &probeRequest{Type: string(s.Type), Version: s.Version}
	if s.HTTP != nil {
		d.HTTP = &httpProbeDTO{URL: s.HTTP.URL, TimeoutSeconds: int64(s.HTTP.Timeout / time.Second)}
	}
	if s.TCP != nil {
		d.TCP = &tcpProbeDTO{Host: s.TCP.Host, Port: s.TCP.Port, TimeoutSeconds: int64(s.TCP.Timeout / time.Second)}
	}
	if s.DNS != nil {
		d.DNS = &dnsProbeDTO{Name: s.DNS.Name, QType: s.DNS.QType, TimeoutSeconds: int64(s.DNS.Timeout / time.Second), Expect: s.DNS.Expect}
	}
	if s.TLS != nil {
		d.TLS = &tlsProbeDTO{
			Host: s.TLS.Host, Port: s.TLS.Port, ServerName: s.TLS.ServerName,
			WarnWithinDays: int(s.TLS.WarnWithin / (24 * time.Hour)), TimeoutSeconds: int64(s.TLS.Timeout / time.Second),
		}
	}
	if s.Assert != nil {
		d.Assert = assertToDTO(s.Assert)
	}
	for _, st := range s.Steps {
		item := stepProbeDTO{
			ID: st.ID, URL: st.URL, Method: st.Method, TimeoutSeconds: int64(st.Timeout / time.Second), SecretHeader: st.SecretHeader,
		}
		if st.Assert != nil {
			item.Assert = assertToDTO(st.Assert)
		}
		for _, ex := range st.Extract {
			item.Extract = append(item.Extract, extractDTO{Name: ex.Name, Path: ex.Path})
		}
		d.Steps = append(d.Steps, item)
	}
	return d
}

func assertToDTO(a *probe.AssertSpec) *assertProbeDTO {
	return &assertProbeDTO{
		URL: a.URL, TimeoutSeconds: int64(a.Timeout / time.Second), ExpectStatus: a.ExpectStatus,
		HeaderName: a.HeaderName, HeaderValue: a.HeaderValue, JSONPath: a.JSONPath, JSONEquals: a.JSONEquals, JSONMustExist: a.JSONMustExist,
	}
}

func nestedTimeout(sec int64, fallback time.Duration, field string) (time.Duration, error) {
	if sec == 0 {
		if fallback > 0 {
			return fallback, nil
		}
		return 0, nil
	}
	d, err := durationFromSeconds(sec, field)
	if err != nil {
		return 0, err
	}
	if d < probe.MinTimeout {
		return 0, fmt.Errorf("%s must be at least 1", field)
	}
	max := probe.MaxTotalDeadline
	if fallback > 0 && fallback < max {
		max = fallback
	}
	if d > max {
		return 0, fmt.Errorf("%s must be at most %d", field, int(max/time.Second))
	}
	return d, nil
}

func probeFromType(pt probe.Type, url string, timeout time.Duration) probe.Spec {
	if pt == "" || pt == probe.TypeHTTP {
		return probe.Spec{}
	}
	switch pt {
	case probe.TypeTCP:
		host, port := hostPortFromURL(url)
		return probe.Spec{Type: pt, Version: 1, TCP: &probe.TCPSpec{Host: host, Port: port, Timeout: timeout}}
	case probe.TypeDNS:
		host, _ := hostPortFromURL(url)
		return probe.Spec{Type: pt, Version: 1, DNS: &probe.DNSSpec{Name: host, QType: "A", Timeout: timeout}}
	case probe.TypeTLSExpiry:
		host, port := hostPortFromURL(url)
		if port == 0 {
			port = 443
		}
		return probe.Spec{Type: pt, Version: 1, TLS: &probe.TLSSpec{Host: host, Port: port, Timeout: timeout, WarnWithin: probe.DefaultTLSWarnDays * 24 * time.Hour}}
	case probe.TypeHTTPAssert:
		return probe.Spec{Type: pt, Version: 1, Assert: &probe.AssertSpec{URL: url, Timeout: timeout, ExpectStatus: 200}}
	default:
		return probe.Spec{Type: pt, Version: 1}
	}
}
