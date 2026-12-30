package telemetry

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxLogBodyBytes bounds a stored log body.
	MaxLogBodyBytes = 8 << 10
	// MaxLogFilterBytes bounds one query filter.
	MaxLogFilterBytes = 255
	// MaxLogCursorBytes bounds an opaque page token.
	MaxLogCursorBytes = 8192
)

var knownSeverity = map[string]bool{
	"TRACE": true, "DEBUG": true, "INFO": true, "WARN": true, "ERROR": true, "FATAL": true,
}

// NormalizeSeverity keeps a known severity text or maps an OTLP severity number.
func NormalizeSeverity(text string, number int32) (string, int32) {
	normalized := strings.ToUpper(strings.TrimSpace(text))
	if knownSeverity[normalized] {
		return normalized, number
	}
	switch {
	case number >= 1 && number <= 4:
		return "TRACE", number
	case number >= 5 && number <= 8:
		return "DEBUG", number
	case number >= 9 && number <= 12:
		return "INFO", number
	case number >= 13 && number <= 16:
		return "WARN", number
	case number >= 17 && number <= 20:
		return "ERROR", number
	case number >= 21 && number <= 24:
		return "FATAL", number
	default:
		return "unknown", number
	}
}

// BoundLogBody truncates a stored log body and reports whether it was cut.
func BoundLogBody(body string) (string, bool) {
	if len(body) <= MaxLogBodyBytes {
		return body, false
	}
	cut := body[:MaxLogBodyBytes]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut, true
}

// PrepareLog redacts a log body and attributes, then bounds the body.
func PrepareLog(body string, attrs map[string]string) (string, map[string]string, bool) {
	clean := Redact(attrs)
	for key, value := range clean {
		clean[key] = RedactLogText(value)
	}
	bounded, truncated := BoundLogBody(RedactLogText(body))
	return bounded, clean, truncated
}

// DisplaySeverity is the stored severity, or unknown when the row has none.
func DisplaySeverity(text string, number int32) string {
	normalized, _ := NormalizeSeverity(text, number)
	return normalized
}

// LogKey is the stored fields that identify one log.
type LogKey struct {
	OwnerID        string
	Timestamp      time.Time
	Namespace      string
	Service        string
	Environment    string
	Body           string
	Attributes     map[string]string
	TraceID        string
	SpanID         string
	Severity       string
	SeverityNumber int32
}

// LogIdentity is the SHA-256 digest of the length-prefixed stored fields.
func LogIdentity(in LogKey) string {
	var b strings.Builder
	writeLogField(&b, in.OwnerID)
	writeLogField(&b, in.Timestamp.UTC().Format(time.RFC3339Nano))
	writeLogField(&b, in.Namespace)
	writeLogField(&b, in.Service)
	writeLogField(&b, in.Environment)
	writeLogField(&b, in.Body)
	keys := make([]string, 0, len(in.Attributes))
	for key := range in.Attributes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		writeLogField(&b, key)
		writeLogField(&b, in.Attributes[key])
	}
	writeLogField(&b, in.TraceID)
	writeLogField(&b, in.SpanID)
	writeLogField(&b, in.Severity)
	writeLogField(&b, fmt.Sprintf("%d", in.SeverityNumber))
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func writeLogField(b *strings.Builder, value string) {
	fmt.Fprintf(b, "%d:%s", len(value), value)
}

// LogMatchesText reports a case-insensitive substring of the body or an attribute value.
func LogMatchesText(body string, attrs map[string]string, query string) bool {
	if query == "" {
		return true
	}
	needle := strings.ToLower(query)
	if strings.Contains(strings.ToLower(body), needle) {
		return true
	}
	for _, value := range attrs {
		if strings.Contains(strings.ToLower(value), needle) {
			return true
		}
	}
	return false
}

// CompareLogs orders newest timestamp first, then identity.
func CompareLogs(aAt time.Time, aID string, bAt time.Time, bID string) int {
	if c := bAt.Compare(aAt); c != 0 {
		return c
	}
	return strings.Compare(aID, bID)
}

// AfterLogCursor reports whether a log follows the last item of a page.
func AfterLogCursor(at time.Time, id string, lastAt time.Time, lastID string) bool {
	if lastID == "" {
		return true
	}
	return CompareLogs(at, id, lastAt, lastID) > 0
}

// ValidLogText accepts an empty filter or a bounded string without control characters.
func ValidLogText(value string) bool {
	return len(value) <= MaxLogFilterBytes && utf8.ValidString(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

// LogFilterKey binds a cursor to one filter set.
func LogFilterKey(service, namespace, environment, severity, traceID, spanID, query string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{service, namespace, environment, severity, traceID, spanID, query}, "\x00")))
	return hex.EncodeToString(sum[:8])
}

type logCursor struct {
	Owner   string `json:"o"`
	From    string `json:"f"`
	To      string `json:"t"`
	Filters string `json:"k"`
	LastAt  string `json:"a"`
	LastID  string `json:"i"`
}

func logOwnerTag(ownerID string) string {
	sum := sha256.Sum256([]byte(ownerID))
	return hex.EncodeToString(sum[:8])
}

// EncodeLogCursor issues a page token for one owner, window and filter set.
func EncodeLogCursor(ownerID string, from, to time.Time, filters string, lastAt time.Time, lastID string) string {
	raw, err := json.Marshal(logCursor{
		Owner: logOwnerTag(ownerID), From: from.UTC().Format(time.RFC3339Nano), To: to.UTC().Format(time.RFC3339Nano),
		Filters: filters, LastAt: lastAt.UTC().Format(time.RFC3339Nano), LastID: lastID,
	})
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// DecodeLogCursor accepts only a cursor issued for this owner, window and filters.
func DecodeLogCursor(ownerID, cursor string, from, to time.Time, filters string) (time.Time, string, error) {
	if cursor == "" {
		return time.Time{}, "", nil
	}
	if len(cursor) > MaxLogCursorBytes {
		return time.Time{}, "", fmt.Errorf("invalid log cursor")
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("invalid log cursor")
	}
	var c logCursor
	if err := json.Unmarshal(raw, &c); err != nil || c.Owner != logOwnerTag(ownerID) || c.Filters != filters ||
		c.From != from.UTC().Format(time.RFC3339Nano) || c.To != to.UTC().Format(time.RFC3339Nano) || c.LastID == "" {
		return time.Time{}, "", fmt.Errorf("invalid log cursor")
	}
	at, err := time.Parse(time.RFC3339Nano, c.LastAt)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("invalid log cursor")
	}
	return at, c.LastID, nil
}
