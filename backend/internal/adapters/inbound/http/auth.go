package http

import (
	"context"
	stdhttp "net/http"
	"strings"
)

const ownerHeader = "X-Heimdall-Owner-Id"

type contextKey string

const ownerContextKey contextKey = "ownerID"

func withOwner(ctx context.Context, ownerID string) context.Context {
	return context.WithValue(ctx, ownerContextKey, ownerID)
}

func ownerFromContext(ctx context.Context) (string, bool) {
	owner, ok := ctx.Value(ownerContextKey).(string)
	if !ok || owner == "" {
		return "", false
	}
	return owner, true
}

func requireOwner(next stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		owner := strings.TrimSpace(r.Header.Get(ownerHeader))
		if owner == "" {
			writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity header", nil)
			return
		}
		next.ServeHTTP(w, r.WithContext(withOwner(r.Context(), owner)))
	})
}
