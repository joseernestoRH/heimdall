package telemetry

import "strings"

var sensitiveKeys = []string{
	"authorization",
	"cookie",
	"set-cookie",
	"password",
	"secret",
	"token",
	"api-key",
	"apikey",
	"x-api-key",
	"http.request.header.authorization",
}

// Redact returns a copy without configured sensitive attributes.
func Redact(attrs map[string]string) map[string]string {
	out := make(map[string]string, len(attrs))
	for key, value := range attrs {
		if sensitiveKey(key) {
			continue
		}
		out[key] = value
	}
	return out
}

func sensitiveKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	normalized = strings.ReplaceAll(normalized, "_", "-")
	for _, candidate := range sensitiveKeys {
		if normalized == candidate || strings.HasSuffix(normalized, "."+candidate) || strings.HasSuffix(normalized, "-"+candidate) {
			return true
		}
	}
	return strings.Contains(normalized, "authorization") || strings.Contains(normalized, "cookie")
}
