package telemetry

import (
	"strings"
	"testing"
	"time"
)

func TestNormalizeSeverityUsesTextThenNumber(t *testing.T) {
	text, number := NormalizeSeverity("ERROR", 0)
	if text != "ERROR" || number != 0 {
		t.Fatalf("text=%q number=%d", text, number)
	}
	text, number = NormalizeSeverity("", 17)
	if text != "ERROR" || number != 17 {
		t.Fatalf("mapped text=%q number=%d", text, number)
	}
	text, number = NormalizeSeverity("", 0)
	if text != "unknown" || number != 0 {
		t.Fatalf("empty text=%q number=%d", text, number)
	}
	text, number = NormalizeSeverity("NOTICE", 99)
	if text != "unknown" || number != 99 {
		t.Fatalf("out of range text=%q number=%d", text, number)
	}
}

func TestRedactLogTextRemovesSecretFixtures(t *testing.T) {
	in := `login password=hunter2 token: abc123 Authorization: Bearer secret-token cookie=sid=abc api-key=xyz`
	out := RedactLogText(in)
	for _, secret := range []string{"hunter2", "abc123", "secret-token", "sid=abc", "xyz"} {
		if strings.Contains(out, secret) {
			t.Fatalf("secret %q still present: %q", secret, out)
		}
	}
	if !strings.Contains(out, "[redacted]") {
		t.Fatalf("missing redaction mark: %q", out)
	}
	if RedactLogText("checkout ok") != "checkout ok" {
		t.Fatalf("plain body changed: %q", RedactLogText("checkout ok"))
	}
}

func TestBoundLogBodyMarksTruncation(t *testing.T) {
	short, truncated := BoundLogBody("ok")
	if short != "ok" || truncated {
		t.Fatalf("short=%q truncated=%v", short, truncated)
	}
	long := strings.Repeat("a", MaxLogBodyBytes+8)
	got, truncated := BoundLogBody(long)
	if !truncated || len(got) != MaxLogBodyBytes {
		t.Fatalf("len=%d truncated=%v", len(got), truncated)
	}
}

func TestPrepareLogRedactsAttributesAndBody(t *testing.T) {
	body, attrs, truncated := PrepareLog("password=hunter2", map[string]string{
		"service.name": "checkout",
		"password":     "hunter2",
		"note":         "token=abc123",
	})
	if truncated || body != "password=[redacted]" {
		t.Fatalf("body=%q truncated=%v", body, truncated)
	}
	if _, ok := attrs["password"]; ok {
		t.Fatalf("password key stored: %#v", attrs)
	}
	if attrs["note"] != "token=[redacted]" || attrs["service.name"] != "checkout" {
		t.Fatalf("attrs=%#v", attrs)
	}
}

func TestPrepareLogRedactsStructuredSecretsBeforePersistence(t *testing.T) {
	body, attrs, truncated := PrepareLog(`{"password":"hunter2"} Cookie: sid=abc; theme=dark`, map[string]string{
		"payload": `{"token":"abc123"}`,
		"hdr":     "Authorization: Basic dXNlcjpwYXNz",
	})
	if truncated {
		t.Fatal("short body truncated")
	}
	for _, secret := range []string{"hunter2", "sid=abc", "theme=dark", "abc123", "dXNlcjpwYXNz"} {
		if strings.Contains(body, secret) || strings.Contains(attrs["payload"], secret) || strings.Contains(attrs["hdr"], secret) {
			t.Fatalf("secret %q stored body=%q attrs=%#v", secret, body, attrs)
		}
	}
}

func TestLogIdentityIsStableAndOrderBreaksEqualTimestamps(t *testing.T) {
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	base := LogKey{OwnerID: "owner-a", Timestamp: at, Service: "checkout", Body: "ok", Attributes: map[string]string{"b": "2", "a": "1"}}
	same := LogKey{OwnerID: "owner-a", Timestamp: at, Service: "checkout", Body: "ok", Attributes: map[string]string{"a": "1", "b": "2"}}
	other := LogKey{OwnerID: "owner-a", Timestamp: at, Service: "checkout", Body: "other"}
	if LogIdentity(base) != LogIdentity(same) {
		t.Fatal("attribute order changed identity")
	}
	if LogIdentity(base) == LogIdentity(other) {
		t.Fatal("distinct bodies shared an identity")
	}
	if CompareLogs(at, LogIdentity(base), at, LogIdentity(other)) == 0 {
		t.Fatal("equal timestamps were not ordered by identity")
	}
}

func TestLogIdentitySeparatesSeverityAndIgnoresArrivalOrder(t *testing.T) {
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	info := LogKey{OwnerID: "owner-a", Timestamp: at, Service: "checkout", Body: "same", Severity: "INFO", SeverityNumber: 9}
	errk := LogKey{OwnerID: "owner-a", Timestamp: at, Service: "checkout", Body: "same", Severity: "ERROR", SeverityNumber: 17}
	if LogIdentity(info) == LogIdentity(errk) {
		t.Fatal("different severities shared an identity")
	}
	if LogIdentity(info) != LogIdentity(info) {
		t.Fatal("identity was not stable")
	}
	first, second := LogIdentity(errk), LogIdentity(info)
	if CompareLogs(at, first, at, second) == 0 {
		t.Fatal("distinct identities were not ordered")
	}
}

func TestLogMatchesTextIsBoundedSubstring(t *testing.T) {
	if !LogMatchesText("Checkout failed", map[string]string{"note": "retry"}, "FAIL") {
		t.Fatal("body substring missed")
	}
	if !LogMatchesText("ok", map[string]string{"note": "Retry later"}, "retry") {
		t.Fatal("attribute substring missed")
	}
	if LogMatchesText("ok", map[string]string{"note": "later"}, "missing") {
		t.Fatal("unrelated text matched")
	}
}

func TestLogCursorBindsOwnerWindowAndFilters(t *testing.T) {
	from := time.Date(2026, 12, 30, 11, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	filters := LogFilterKey("checkout", "", "prod", "ERROR", "", "", "fail")
	last := from.Add(10 * time.Minute)
	cursor := EncodeLogCursor("owner-a", from, to, filters, last, "abc")
	gotAt, gotID, err := DecodeLogCursor("owner-a", cursor, from, to, filters)
	if err != nil || !gotAt.Equal(last) || gotID != "abc" {
		t.Fatalf("decode at=%s id=%q err=%v", gotAt, gotID, err)
	}
	if _, _, err := DecodeLogCursor("owner-b", cursor, from, to, filters); err == nil {
		t.Fatal("foreign owner cursor accepted")
	}
	if _, _, err := DecodeLogCursor("owner-a", cursor, from, to.Add(time.Minute), filters); err == nil {
		t.Fatal("other window cursor accepted")
	}
	if _, _, err := DecodeLogCursor("owner-a", "%%%", from, to, filters); err == nil {
		t.Fatal("invalid cursor accepted")
	}
}
