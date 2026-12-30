package telemetry

import (
	"regexp"
	"strings"
)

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

var (
	bearerPattern = regexp.MustCompile(`(?i)bearer\s+\S+`)
	assignPattern = regexp.MustCompile(`(?i)\b(password|secret|token|authorization|api-key|apikey|cookie)\b(\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;]+)`)
)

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

// RedactLogText replaces approved secret fixtures in free text.
func RedactLogText(value string) string {
	out := bearerPattern.ReplaceAllString(value, "Bearer [redacted]")
	return assignPattern.ReplaceAllString(out, `${1}${2}[redacted]`)
}
