package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"moneyball/backend/internal/devoidc"
)

const redirect = "http://app.test/api/v1/auth/google/callback"

type idp struct {
	srv *devoidc.Server
	ts  *httptest.Server
	cl  *OIDC
}

func newIDP(t *testing.T) *idp {
	t.Helper()
	srv := devoidc.New("client-1", "secret-1")
	srv.Auto = &devoidc.Identity{Email: "riju@example.com", Name: "Riju"}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	srv.Issuer = ts.URL
	return &idp{srv: srv, ts: ts, cl: NewOIDC(OIDCConfig{Issuer: ts.URL, ClientID: "client-1", ClientSecret: "secret-1", RedirectURL: redirect})}
}

// signIn runs the browser's leg: open the authorization URL and read back code and state.
func (p *idp) signIn(t *testing.T, state, nonce, verifier string) (code, gotState string) {
	t.Helper()
	dest, err := p.cl.AuthURL(context.Background(), state, nonce, verifier)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(dest)
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("nonce") != nonce ||
		q.Get("state") != state || q.Get("response_type") != "code" || q.Get("client_id") != "client-1" ||
		q.Get("redirect_uri") != redirect || !strings.Contains(q.Get("scope"), "openid") || !strings.Contains(q.Get("scope"), "email") {
		t.Fatalf("authorization request is missing protections: %v", q)
	}
	if len(verifier) >= 10 && strings.Contains(dest, verifier) {
		t.Fatal("the PKCE verifier must never be sent in the authorization URL")
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	loc, _ := url.Parse(res.Header.Get("Location"))
	return loc.Query().Get("code"), loc.Query().Get("state")
}

func TestOIDCHappyPath(t *testing.T) {
	p := newIDP(t)
	code, state := p.signIn(t, "st", "no1", "verifier-123")
	if code == "" || state != "st" {
		t.Fatalf("code=%q state=%q", code, state)
	}
	id, err := p.cl.Exchange(context.Background(), code, "verifier-123", "no1")
	if err != nil || id.Email != "riju@example.com" || id.Name != "Riju" {
		t.Fatalf("%+v %v", id, err)
	}
}

func TestOIDCRejectsTokensThatShouldNotBeTrusted(t *testing.T) {
	tests := []struct {
		name   string
		tweak  func(*devoidc.Server)
		verify string // nonce the client expects
	}{
		{"unverified email", func(s *devoidc.Server) { s.UnverifiedEmail = true }, "n"},
		{"token for another client", func(s *devoidc.Server) { s.WrongAudience = true }, "n"},
		{"expired token", func(s *devoidc.Server) { s.Expired = true }, "n"},
		{"forged signature", func(s *devoidc.Server) { s.BadSignature = true }, "n"},
		{"replayed nonce", func(s *devoidc.Server) { s.WrongNonce = true }, "n"},
		{"client expects another nonce", func(*devoidc.Server) {}, "different"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := newIDP(t)
			tc.tweak(p.srv)
			code, _ := p.signIn(t, "s", "n", "v")
			if id, err := p.cl.Exchange(context.Background(), code, "v", tc.verify); err == nil {
				t.Errorf("must be rejected, got identity %+v", id)
			}
		})
	}
}

func TestOIDCPKCEAndCodeAreEnforced(t *testing.T) {
	p := newIDP(t)
	code, _ := p.signIn(t, "s", "n", "the-real-verifier")
	if _, err := p.cl.Exchange(context.Background(), code, "a-guessed-verifier", "n"); err == nil {
		t.Error("a stolen code without the verifier must not work")
	}
	// the failed attempt used up the code
	if _, err := p.cl.Exchange(context.Background(), code, "the-real-verifier", "n"); err == nil {
		t.Error("a code is single-use")
	}
	code, _ = p.signIn(t, "s", "n", "v2")
	if _, err := p.cl.Exchange(context.Background(), code, "v2", "n"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.cl.Exchange(context.Background(), code, "v2", "n"); err == nil {
		t.Error("replaying a used code must fail")
	}
	if _, err := p.cl.Exchange(context.Background(), "made-up", "v", "n"); err == nil {
		t.Error("an unknown code must fail")
	}
}

func TestOIDCWrongClientSecret(t *testing.T) {
	p := newIDP(t)
	bad := NewOIDC(OIDCConfig{Issuer: p.ts.URL, ClientID: "client-1", ClientSecret: "wrong", RedirectURL: redirect})
	dest, _ := bad.AuthURL(context.Background(), "s", "n", "v")
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, _ := c.Get(dest)
	loc, _ := url.Parse(res.Header.Get("Location"))
	if _, err := bad.Exchange(context.Background(), loc.Query().Get("code"), "v", "n"); err == nil {
		t.Error("a wrong client secret must fail")
	}
}

func TestOIDCNotConfigured(t *testing.T) {
	o := NewOIDC(OIDCConfig{})
	if o.cfg.Configured() || o.cfg.Issuer != "https://accounts.google.com" {
		t.Errorf("defaults: %+v", o.cfg)
	}
	if _, err := o.AuthURL(context.Background(), "s", "n", "v"); err == nil {
		t.Error("AuthURL must fail without settings")
	}
	if _, err := o.Exchange(context.Background(), "c", "v", "n"); err == nil {
		t.Error("Exchange must fail without settings")
	}
}

func TestOIDCRecoversWhenTheProviderComesBackUp(t *testing.T) {
	o := NewOIDC(OIDCConfig{Issuer: "http://127.0.0.1:1", ClientID: "c", ClientSecret: "s", RedirectURL: redirect})
	if _, err := o.AuthURL(context.Background(), "s", "n", "v"); err == nil {
		t.Fatal("an unreachable provider is an error, not a panic")
	}
	// a later attempt retries discovery instead of caching the failure
	p := newIDP(t)
	o.cfg.Issuer = p.ts.URL
	o.cfg.ClientID, o.cfg.ClientSecret = "client-1", "secret-1"
	if _, err := o.AuthURL(context.Background(), "s", "n", "v"); err != nil {
		t.Errorf("should recover: %v", err)
	}
}
