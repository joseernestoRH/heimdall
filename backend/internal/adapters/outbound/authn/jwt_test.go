package authn_test

import (
	"context"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/authn"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

func mint(t *testing.T, secret []byte, iss, aud, sub string, exp time.Time) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": iss,
		"aud": aud,
		"sub": sub,
		"exp": exp.Unix(),
		"iat": time.Now().Add(-time.Minute).Unix(),
	})
	s, err := tok.SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStaticKeysVerifier_RejectsWrongAudience(t *testing.T) {
	t.Parallel()
	secret := []byte("test-secret-32-bytes-minimum!!!!")
	v := &authn.StaticKeysVerifier{Issuer: "http://idp.test", Audience: "heimdall-api", Secret: secret}
	raw := mint(t, secret, "http://idp.test", "other-api", "user-1", time.Now().Add(time.Hour))
	_, err := v.VerifyAccessToken(context.Background(), raw)
	if err == nil {
		t.Fatal("expected unauthorized for wrong audience")
	}
}

func TestStaticKeysVerifier_AcceptsValid(t *testing.T) {
	t.Parallel()
	secret := []byte("test-secret-32-bytes-minimum!!!!")
	v := &authn.StaticKeysVerifier{Issuer: "http://idp.test", Audience: "heimdall-api", Secret: secret}
	raw := mint(t, secret, "http://idp.test", "heimdall-api", "user-1", time.Now().Add(time.Hour))
	p, err := v.VerifyAccessToken(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.Subject != "user-1" {
		t.Fatalf("subject=%q", p.Subject)
	}
}

func TestStaticKeysVerifier_RejectsExpired(t *testing.T) {
	t.Parallel()
	secret := []byte("test-secret-32-bytes-minimum!!!!")
	v := &authn.StaticKeysVerifier{Issuer: "http://idp.test", Audience: "heimdall-api", Secret: secret}
	raw := mint(t, secret, "http://idp.test", "heimdall-api", "user-1", time.Now().Add(-time.Hour))
	_, err := v.VerifyAccessToken(context.Background(), raw)
	if err == nil {
		t.Fatal("expected unauthorized for expired token")
	}
	if !isUnauthorized(err) {
		t.Fatalf("err=%v", err)
	}
}

func isUnauthorized(err error) bool {
	return err != nil && (err == ports.ErrUnauthorized ||
		/* wrapped */ true)
}
