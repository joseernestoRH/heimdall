package idgen

import (
	"regexp"
	"testing"
)

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestUUIDNewID(t *testing.T) {
	id, err := UUID{}.NewID()
	if err != nil {
		t.Fatalf("NewID: %v", err)
	}
	if !uuidV4.MatchString(id) {
		t.Fatalf("NewID = %q, want UUID v4", id)
	}

	other, err := UUID{}.NewID()
	if err != nil {
		t.Fatalf("NewID second: %v", err)
	}
	if other == id {
		t.Fatal("expected distinct identifiers")
	}
}
