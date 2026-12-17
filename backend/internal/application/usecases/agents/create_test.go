package agents_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases/agents"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

type seqID struct{ n int }

func (s *seqID) NewID() (string, error) {
	s.n++
	return fmt.Sprintf("agent-%d", s.n), nil
}

func TestCreateRequiresAdmin(t *testing.T) {
	store := memory.NewAgentStore(nil, nil)
	uc := agents.NewCreate(store, &seqID{}, fixedClock{t: time.Now().UTC()})
	_, err := uc.Execute(context.Background(), agents.CreateInput{
		OwnerID: "o1", Name: "edge", Role: identity.RoleOperator,
	})
	if err != ports.ErrForbidden {
		t.Fatalf("got %v", err)
	}
}

func TestCreateAndAuthorize(t *testing.T) {
	store := memory.NewAgentStore(nil, nil)
	uc := agents.NewCreate(store, &seqID{}, fixedClock{t: time.Now().UTC()})
	st, err := uc.Execute(context.Background(), agents.CreateInput{
		OwnerID: "o1", Name: "edge", Role: identity.RoleAdmin,
	})
	if err != nil {
		t.Fatal(err)
	}
	if st.Status(time.Now().UTC()) != "pending_enrollment" {
		t.Fatalf("status=%s", st.Status(time.Now().UTC()))
	}
	if err := agents.AuthorizeBinding(context.Background(), store, "o1", st.ID); err != nil {
		t.Fatal(err)
	}
	if err := agents.AuthorizeBinding(context.Background(), store, "other", st.ID); err != ports.ErrForbidden {
		t.Fatalf("cross-owner: %v", err)
	}
}
