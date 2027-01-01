package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// OIDCConfig configures the OpenID Connect client.
type OIDCConfig struct {
	Issuer       string // https://accounts.google.com
	ClientID     string
	ClientSecret string
	RedirectURL  string // https://<host>/api/v1/auth/google/callback
}

// Configured reports whether sign-in can work.
func (c OIDCConfig) Configured() bool {
	return c.ClientID != "" && c.ClientSecret != "" && c.RedirectURL != ""
}

// OIDC is the Google identity provider. It uses the authorization-code flow with PKCE and
// verifies the ID token's signature, issuer, audience, expiry and nonce.
type OIDC struct {
	cfg OIDCConfig

	mu       sync.Mutex
	oauth    *oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func NewOIDC(cfg OIDCConfig) *OIDC {
	if cfg.Issuer == "" {
		cfg.Issuer = "https://accounts.google.com"
	}
	return &OIDC{cfg: cfg}
}

var _ IdentityProvider = (*OIDC)(nil)

// setup discovers the provider on first use, so the server starts even when Google is
// briefly unreachable, and retries on the next sign-in.
func (o *OIDC) setup(ctx context.Context) (*oauth2.Config, *oidc.IDTokenVerifier, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.oauth != nil {
		return o.oauth, o.verifier, nil
	}
	if !o.cfg.Configured() {
		return nil, nil, errors.New("google sign-in is not configured")
	}
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	p, err := oidc.NewProvider(dctx, o.cfg.Issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("discover identity provider: %w", err)
	}
	o.oauth = &oauth2.Config{
		ClientID: o.cfg.ClientID, ClientSecret: o.cfg.ClientSecret, RedirectURL: o.cfg.RedirectURL,
		Endpoint: p.Endpoint(), Scopes: []string{oidc.ScopeOpenID, "email", "profile"},
	}
	o.verifier = p.Verifier(&oidc.Config{ClientID: o.cfg.ClientID})
	return o.oauth, o.verifier, nil
}

func (o *OIDC) AuthURL(ctx context.Context, state, nonce, verifier string) (string, error) {
	cfg, _, err := o.setup(ctx)
	if err != nil {
		return "", err
	}
	return cfg.AuthCodeURL(state,
		oauth2.S256ChallengeOption(verifier),
		oidc.Nonce(nonce),
		oauth2.SetAuthURLParam("prompt", "select_account"),
	), nil
}

func (o *OIDC) Exchange(ctx context.Context, code, verifier, nonce string) (*Identity, error) {
	cfg, ver, err := o.setup(ctx)
	if err != nil {
		return nil, err
	}
	tok, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("exchange code: %w", err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return nil, errors.New("identity provider returned no id_token")
	}
	idt, err := ver.Verify(ctx, raw)
	if err != nil {
		return nil, fmt.Errorf("verify id_token: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(nonce)) != 1 {
		return nil, errors.New("id_token nonce mismatch")
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := idt.Claims(&claims); err != nil {
		return nil, fmt.Errorf("read claims: %w", err)
	}
	if claims.Email == "" || !claims.EmailVerified {
		return nil, errors.New("the Google account has no verified email address")
	}
	return &Identity{Email: claims.Email, Name: claims.Name}, nil
}
