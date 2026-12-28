package telemetry

import "testing"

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
