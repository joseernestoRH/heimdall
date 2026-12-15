package memory

import (
	"context"
	"errors"
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

func TestMembershipStoreGrantListAndDenyUnknown(t *testing.T) {
	s := NewMembershipStore()
	s.Grant("sub-a", "owner-b", identity.RoleViewer)
	s.Grant("sub-a", "owner-a", identity.RoleAdmin)

	list, err := s.ListBySubject(context.Background(), "sub-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("len=%d", len(list))
	}
	got, err := s.Get(context.Background(), "sub-a", "owner-a")
	if err != nil || got.Role != identity.RoleAdmin {
		t.Fatalf("get=%+v err=%v", got, err)
	}

	unknown, err := s.ListBySubject(context.Background(), "nobody")
	if err != nil || len(unknown) != 0 {
		t.Fatalf("unknown list=%v err=%v", unknown, err)
	}
	_, err = s.Get(context.Background(), "nobody", "owner-a")
	if !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("err=%v", err)
	}
	_, err = s.Get(context.Background(), "sub-a", "owner-z")
	if !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("missing owner err=%v", err)
	}
}
