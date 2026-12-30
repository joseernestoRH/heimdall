package http

import (
	"errors"
	stdhttp "net/http"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
)

type logItemResponse struct {
	ID             string            `json:"id"`
	Timestamp      string            `json:"timestamp"`
	Severity       string            `json:"severity"`
	SeverityNumber int32             `json:"severityNumber"`
	Service        string            `json:"service"`
	Namespace      string            `json:"namespace"`
	Environment    string            `json:"environment"`
	Body           string            `json:"body"`
	Attributes     map[string]string `json:"attributes"`
	TraceID        string            `json:"traceId"`
	SpanID         string            `json:"spanId"`
	TruncatedBody  bool              `json:"truncatedBody"`
}

type logSearchResponse struct {
	Items      []logItemResponse `json:"items"`
	NextCursor string            `json:"nextCursor,omitempty"`
	Coverage   string            `json:"coverage"`
}

func (s *Server) handleLogs(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodGet {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	values := r.URL.Query()
	from, fromErr := time.Parse(time.RFC3339Nano, values.Get("from"))
	to, toErr := time.Parse(time.RFC3339Nano, values.Get("to"))
	if fromErr != nil || toErr != nil {
		writeLogError(w, usecases.ErrLogInvalid)
		return
	}
	page, err := s.logs.Search(r.Context(), owner, usecases.LogSearchRequest{
		Range: usecases.LogRange{From: from.UTC(), To: to.UTC()}, Service: values.Get("service"), Namespace: values.Get("namespace"),
		Environment: values.Get("environment"), Severity: values.Get("severity"), TraceID: values.Get("traceId"),
		SpanID: values.Get("spanId"), Query: values.Get("q"), Cursor: values.Get("cursor"),
	})
	if err != nil {
		writeLogError(w, err)
		return
	}
	out := logSearchResponse{Items: make([]logItemResponse, 0, len(page.Items)), NextCursor: page.NextCursor, Coverage: "unknown"}
	for _, item := range page.Items {
		attrs := item.Attributes
		if attrs == nil {
			attrs = map[string]string{}
		}
		out.Items = append(out.Items, logItemResponse{
			ID: item.ID, Timestamp: formatTime(item.Timestamp), Severity: item.Severity, SeverityNumber: item.SeverityNumber,
			Service: item.Service, Namespace: item.Namespace, Environment: item.Environment, Body: item.Body, Attributes: attrs,
			TraceID: item.TraceID, SpanID: item.SpanID, TruncatedBody: item.TruncatedBody,
		})
	}
	writeJSONStatus(w, stdhttp.StatusOK, out)
}

func writeLogError(w stdhttp.ResponseWriter, err error) {
	switch {
	case errors.Is(err, usecases.ErrLogInvalid):
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid log query", nil)
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "trace not found", nil)
	case errors.Is(err, usecases.ErrLogTooBroad):
		writeError(w, stdhttp.StatusUnprocessableEntity, codeQueryTooBroad, "query too broad, narrow the window or selection", nil)
	case errors.Is(err, usecases.ErrLogBusy):
		writeError(w, stdhttp.StatusTooManyRequests, codeRateLimited, "too many log queries in flight", nil)
	default:
		writeError(w, stdhttp.StatusServiceUnavailable, codeInternal, "log query unavailable", nil)
	}
}
