package incident

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const destinationIDPrefix = "whd1_"

// DestinationID returns a stable, non-secret identity for a webhook URL.
// Outbox events store it instead of the URL (which may carry tokens) so a
// pending event is never sent to a destination other than the one that was
// configured when it was enqueued. It is a domain-separated SHA-256 truncated
// to 128 bits: it reveals nothing usable about the URL. Empty URL → "".
func DestinationID(webhookURL string) string {
	u := strings.TrimSpace(webhookURL)
	if u == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("heimdall/webhook-destination/v1\x00" + u))
	return destinationIDPrefix + hex.EncodeToString(sum[:16])
}
