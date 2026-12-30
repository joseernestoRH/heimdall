package telemetry

import (
	"strings"
	"testing"
)

func TestRedactRemovesSensitiveAttributes(t *testing.T) {
	in := map[string]string{
		"service.name":              "checkout",
		"http.header.authorization": "Bearer secret-token",
		"cookie":                    "sid=abc",
		"password":                  "hunter2",
		"enduser.id":                "user-1",
	}
	out := Redact(in)
	if out["service.name"] != "checkout" {
		t.Fatalf("kept=%v", out)
	}
	for _, key := range []string{"http.header.authorization", "cookie", "password"} {
		if _, ok := out[key]; ok {
			t.Fatalf("sensitive key %s still present: %v", key, out)
		}
	}
	if in["password"] != "hunter2" {
		t.Fatal("input map must stay unchanged")
	}
}

func TestRedactIsCaseInsensitive(t *testing.T) {
	out := Redact(map[string]string{"Authorization": "secret", "SET-COOKIE": "a=b"})
	if len(out) != 0 {
		t.Fatalf("out=%v", out)
	}
}

func TestRedactPackageRemovesLogSecretFixtures(t *testing.T) {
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
}

func TestRedactLogTextRemovesStructuredSecretsAndCredentialHeaders(t *testing.T) {
	cases := []struct {
		in      string
		secrets []string
	}{
		{`{"password":"hunter2","token":"abc123","note":"ok"}`, []string{"hunter2", "abc123"}},
		{`Authorization: Basic dXNlcjpwYXNz`, []string{"dXNlcjpwYXNz"}},
		{`Cookie: sid=abc; theme=dark`, []string{"sid=abc", "theme=dark"}},
		{`Set-Cookie: sid=abc; HttpOnly`, []string{"sid=abc"}},
	}
	for _, tc := range cases {
		out := RedactLogText(tc.in)
		for _, secret := range tc.secrets {
			if strings.Contains(out, secret) {
				t.Fatalf("secret %q still present in %q from %q", secret, out, tc.in)
			}
		}
		if !strings.Contains(out, "[redacted]") {
			t.Fatalf("missing redaction mark: %q", out)
		}
	}
	if RedactLogText("checkout ok") != "checkout ok" {
		t.Fatalf("plain body changed")
	}
}
