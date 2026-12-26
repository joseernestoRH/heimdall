package secret

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// Item is an owner-scoped sealed secret metadata record (no plaintext).
type Item struct {
	ID         string
	OwnerID    string
	Name       string
	Ciphertext []byte
	CreatedAt  time.Time
	UpdatedAt  time.Time
	Version    int
}

var (
	ErrInvalid = errors.New("invalid secret")
	ErrDenied  = errors.New("secret denied")
)

// NewInput constructs a sealed item (ciphertext already sealed by the adapter).
type NewInput struct {
	ID         string
	OwnerID    string
	Name       string
	Ciphertext []byte
	CreatedAt  time.Time
	UpdatedAt  time.Time
	Version    int
}

// New validates metadata; ciphertext must be non-empty sealed bytes.
func New(in NewInput) (Item, error) {
	id := strings.TrimSpace(in.ID)
	owner := strings.TrimSpace(in.OwnerID)
	name := strings.TrimSpace(in.Name)
	if id == "" || owner == "" {
		return Item{}, ErrInvalid
	}
	if n := utf8.RuneCountInString(name); n < 1 || n > 120 {
		return Item{}, ErrInvalid
	}
	if len(in.Ciphertext) == 0 {
		return Item{}, ErrInvalid
	}
	v := in.Version
	if v == 0 {
		v = 1
	}
	if v < 1 || in.CreatedAt.IsZero() || in.UpdatedAt.IsZero() {
		return Item{}, ErrInvalid
	}
	return Item{
		ID: id, OwnerID: owner, Name: name, Ciphertext: append([]byte(nil), in.Ciphertext...),
		CreatedAt: in.CreatedAt.UTC(), UpdatedAt: in.UpdatedAt.UTC(), Version: v,
	}, nil
}

// PublicView is safe for APIs (never includes ciphertext or plaintext).
type PublicView struct {
	ID        string
	OwnerID   string
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
	Version   int
}

// View returns API-safe metadata.
func (i Item) View() PublicView {
	return PublicView{
		ID: i.ID, OwnerID: i.OwnerID, Name: i.Name,
		CreatedAt: i.CreatedAt, UpdatedAt: i.UpdatedAt, Version: i.Version,
	}
}
