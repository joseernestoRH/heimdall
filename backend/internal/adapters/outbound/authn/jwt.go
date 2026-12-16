package authn

import (
	"context"
	"fmt"
	"sync"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

// JWTConfig configures access-token validation.
type JWTConfig struct {
	Issuer   string
	Audience string
	JWKSURL  string
}

// JWTVerifier validates RS256/ES256 access tokens against a JWKS endpoint.
type JWTVerifier struct {
	issuer   string
	audience string
	jwks     keyfunc.Keyfunc
}

var _ ports.TokenVerifier = (*JWTVerifier)(nil)

// NewJWTVerifier builds a verifier with JWKS from cfg.JWKSURL.
func NewJWTVerifier(ctx context.Context, cfg JWTConfig) (*JWTVerifier, error) {
	if cfg.Issuer == "" || cfg.Audience == "" || cfg.JWKSURL == "" {
		return nil, fmt.Errorf("oidc issuer, audience and jwks url are required")
	}
	jwks, err := keyfunc.NewDefaultCtx(ctx, []string{cfg.JWKSURL})
	if err != nil {
		return nil, fmt.Errorf("jwks: %w", err)
	}
	return &JWTVerifier{issuer: cfg.Issuer, audience: cfg.Audience, jwks: jwks}, nil
}

// VerifyAccessToken parses and validates the JWT.
func (v *JWTVerifier) VerifyAccessToken(ctx context.Context, raw string) (identity.Principal, error) {
	if err := ctx.Err(); err != nil {
		return identity.Principal{}, err
	}
	token, err := jwt.Parse(raw, v.jwks.Keyfunc,
		jwt.WithValidMethods([]string{"RS256", "ES256"}),
		jwt.WithIssuer(v.issuer),
		jwt.WithAudience(v.audience),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !token.Valid {
		return identity.Principal{}, fmt.Errorf("%w: %v", ports.ErrUnauthorized, err)
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return identity.Principal{}, ports.ErrUnauthorized
	}
	sub, _ := claims["sub"].(string)
	if sub == "" {
		return identity.Principal{}, ports.ErrUnauthorized
	}
	email, _ := claims["email"].(string)
	return identity.Principal{Subject: sub, Email: email}, nil
}

// StaticKeysVerifier is a test double that accepts HS256 tokens signed with a shared secret.
type StaticKeysVerifier struct {
	Issuer   string
	Audience string
	Secret   []byte
	mu       sync.Mutex
}

var _ ports.TokenVerifier = (*StaticKeysVerifier)(nil)

func (v *StaticKeysVerifier) VerifyAccessToken(ctx context.Context, raw string) (identity.Principal, error) {
	if err := ctx.Err(); err != nil {
		return identity.Principal{}, err
	}
	v.mu.Lock()
	secret := v.Secret
	iss, aud := v.Issuer, v.Audience
	v.mu.Unlock()
	token, err := jwt.Parse(raw, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != "HS256" {
			return nil, fmt.Errorf("unexpected alg %s", t.Method.Alg())
		}
		return secret, nil
	},
		jwt.WithValidMethods([]string{"HS256"}),
		jwt.WithIssuer(iss),
		jwt.WithAudience(aud),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !token.Valid {
		return identity.Principal{}, fmt.Errorf("%w: %v", ports.ErrUnauthorized, err)
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return identity.Principal{}, ports.ErrUnauthorized
	}
	sub, _ := claims["sub"].(string)
	if sub == "" {
		return identity.Principal{}, ports.ErrUnauthorized
	}
	email, _ := claims["email"].(string)
	return identity.Principal{Subject: sub, Email: email}, nil
}
