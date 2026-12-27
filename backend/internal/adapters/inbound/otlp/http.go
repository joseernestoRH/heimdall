package otlp

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/ingestcred"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/telemetry"
)

// HTTPServer accepts authenticated OTLP/HTTP ingest.
type HTTPServer struct {
	ingest     *usecases.TelemetryIngest
	maxPayload int64
}

// NewHTTPServer constructs the OTLP HTTP adapter.
func NewHTTPServer(ingest *usecases.TelemetryIngest) *HTTPServer {
	maxPayload := int64(4 << 20)
	if ingest != nil {
		if n := ingest.Limits().MaxPayloadBytes; n > 0 {
			maxPayload = int64(n)
		}
	}
	return &HTTPServer{ingest: ingest, maxPayload: maxPayload}
}

// Handler returns the OTLP HTTP mux.
func (s *HTTPServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/traces", s.handle("traces"))
	mux.HandleFunc("/v1/metrics", s.handle("metrics"))
	mux.HandleFunc("/v1/logs", s.handle("logs"))
	return mux
}

func (s *HTTPServer) handle(signal string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if err := s.ingest.Authenticate(r.Context(), bearer(r.Header.Get("Authorization"))); err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		body, status, err := s.readPayload(r)
		if err != nil {
			if status != http.StatusBadRequest {
				s.ingest.Reject()
			}
			http.Error(w, payloadError(status), status)
			return
		}
		records, err := decodeSignal(signal, r.Header.Get("Content-Type"), body)
		if err != nil {
			s.ingest.Reject()
			http.Error(w, "invalid telemetry", http.StatusBadRequest)
			return
		}
		maxRecords := 10_000
		if s.ingest != nil {
			if n := s.ingest.Limits().MaxRecords; n > 0 {
				maxRecords = n
			}
		}
		if len(records) > maxRecords {
			s.ingest.Reject()
			http.Error(w, "too many records", http.StatusRequestEntityTooLarge)
			return
		}
		err = s.ingest.Ingest(r.Context(), bearer(r.Header.Get("Authorization")), r.Header.Get("X-Heimdall-Owner-Id"), records)
		switch {
		case err == nil:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"partialSuccess":{}}`))
		case errors.Is(err, ingestcred.ErrDenied):
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		case errors.Is(err, telemetry.ErrDenied):
			http.Error(w, "denied", http.StatusForbidden)
		case errors.Is(err, telemetry.ErrInvalid):
			http.Error(w, "invalid telemetry", http.StatusRequestEntityTooLarge)
		case errors.Is(err, r.Context().Err()) && r.Context().Err() != nil:
			http.Error(w, "canceled", 499)
		default:
			http.Error(w, "ingest failed", http.StatusServiceUnavailable)
		}
	}
}

func (s *HTTPServer) readPayload(r *http.Request) ([]byte, int, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, s.maxPayload+1))
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	if int64(len(raw)) > s.maxPayload {
		return nil, http.StatusRequestEntityTooLarge, errPayloadTooLarge
	}
	switch contentEncoding(r.Header.Get("Content-Encoding")) {
	case "", "identity":
		return raw, 0, nil
	case "gzip":
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, http.StatusBadRequest, err
		}
		defer zr.Close()
		decoded, err := io.ReadAll(io.LimitReader(zr, s.maxPayload+1))
		if err != nil {
			return nil, http.StatusBadRequest, err
		}
		if int64(len(decoded)) > s.maxPayload {
			return nil, http.StatusRequestEntityTooLarge, errPayloadTooLarge
		}
		return decoded, 0, nil
	default:
		return nil, http.StatusUnsupportedMediaType, errUnsupportedEncoding
	}
}

func contentEncoding(header string) string {
	return strings.ToLower(strings.TrimSpace(header))
}

func payloadError(status int) string {
	switch status {
	case http.StatusRequestEntityTooLarge:
		return "payload too large"
	case http.StatusUnsupportedMediaType:
		return "unsupported content encoding"
	default:
		return "invalid telemetry"
	}
}

var (
	errPayloadTooLarge     = errors.New("payload too large")
	errUnsupportedEncoding = errors.New("unsupported content encoding")
)

func decodeSignal(signal, contentType string, body []byte) ([]ports.Record, error) {
	switch signal {
	case "traces":
		return decodeTraces(contentType, body)
	case "metrics":
		return decodeMetrics(contentType, body)
	default:
		return decodeLogs(contentType, body)
	}
}

func bearer(header string) string {
	header = strings.TrimSpace(header)
	if len(header) < 7 || !strings.EqualFold(header[:7], "bearer ") {
		return ""
	}
	return strings.TrimSpace(header[7:])
}
