// Package devoidc is a tiny OpenID Connect provider for development and tests. It implements
// just enough of Google's protocol (discovery, authorization code with PKCE, RS256 ID tokens,
// JWKS) for the real sign-in code to run against it, so the login flow can be exercised
// without Google credentials. It is never linked into the server binary.
package devoidc

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Server is the provider. Set Issuer to the URL it is served at before the first request.
type Server struct {
	Issuer       string
	ClientID     string
	ClientSecret string

	// Auto, when set, signs in this identity without showing the form (tests).
	Auto *Identity

	// Misbehaviour switches, to prove the client rejects bad tokens.
	UnverifiedEmail bool
	WrongAudience   bool
	Expired         bool
	WrongNonce      bool
	BadSignature    bool

	key *rsa.PrivateKey
	mu  sync.Mutex
	// codes are single-use authorization codes.
	codes map[string]grant
}

// Identity is who signs in.
type Identity struct{ Email, Name string }

type grant struct {
	id                    Identity
	clientID, redirectURI string
	nonce, challenge      string
	expires               time.Time
}

// New creates a provider with a fresh signing key.
func New(clientID, clientSecret string) *Server {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return &Server{ClientID: clientID, ClientSecret: clientSecret, key: key, codes: map[string]grant{}}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		s.discovery(w)
	case "/jwks":
		s.jwks(w)
	case "/authorize":
		s.authorize(w, r)
	case "/token":
		s.token(w, r)
	default:
		http.NotFound(w, r)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) discovery(w http.ResponseWriter) {
	writeJSON(w, map[string]any{
		"issuer":                                s.Issuer,
		"authorization_endpoint":                s.Issuer + "/authorize",
		"token_endpoint":                        s.Issuer + "/token",
		"jwks_uri":                              s.Issuer + "/jwks",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
	})
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (s *Server) jwks(w http.ResponseWriter) {
	pub := s.key.PublicKey
	writeJSON(w, map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "devoidc",
		"n": b64(pub.N.Bytes()), "e": b64(big.NewInt(int64(pub.E)).Bytes()),
	}}})
}

func randomCode() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return b64(b)
}

// authorize shows a sign-in form (or, with Auto, signs in straight away).
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		q = r.Form
	}
	if q.Get("response_type") != "code" || q.Get("client_id") != s.ClientID || q.Get("redirect_uri") == "" ||
		q.Get("state") == "" || q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" {
		http.Error(w, "invalid authorization request", http.StatusBadRequest)
		return
	}
	id := s.Auto
	if id == nil {
		if r.Method != http.MethodPost {
			s.form(w, q)
			return
		}
		email := strings.TrimSpace(q.Get("email"))
		if email == "" {
			s.form(w, q)
			return
		}
		name := strings.TrimSpace(q.Get("name"))
		if name == "" {
			name = strings.Split(email, "@")[0]
		}
		id = &Identity{Email: email, Name: name}
	}
	code := randomCode()
	s.mu.Lock()
	s.codes[code] = grant{id: *id, clientID: q.Get("client_id"), redirectURI: q.Get("redirect_uri"),
		nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), expires: time.Now().Add(5 * time.Minute)}
	s.mu.Unlock()
	back, err := url.Parse(q.Get("redirect_uri"))
	if err != nil {
		http.Error(w, "bad redirect_uri", http.StatusBadRequest)
		return
	}
	v := back.Query()
	v.Set("code", code)
	v.Set("state", q.Get("state"))
	back.RawQuery = v.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

func (s *Server) form(w http.ResponseWriter, q url.Values) {
	var hidden strings.Builder
	for _, k := range []string{"response_type", "client_id", "redirect_uri", "state", "nonce", "code_challenge", "code_challenge_method", "scope"} {
		fmt.Fprintf(&hidden, `<input type="hidden" name="%s" value="%s">`, k, html.EscapeString(q.Get(k)))
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Dev sign-in</title>
<body style="font-family:system-ui;max-width:420px;margin:12vh auto;padding:0 16px">
<h2>Development identity provider</h2>
<p style="color:#b45309">Stand-in for Google sign-in. Not for production: it accepts any email address.</p>
<form method="post" action="/authorize">%s
<p><label>Email<br><input name="email" type="email" required autofocus style="width:100%%;padding:8px"></label></p>
<p><label>Name (optional)<br><input name="name" style="width:100%%;padding:8px"></label></p>
<button style="padding:8px 16px">Sign in</button></form>`, hidden.String())
}

func (s *Server) tokenError(w http.ResponseWriter, code, desc string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": desc})
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	_ = r.ParseForm()
	cid, secret, basic := r.BasicAuth()
	if !basic {
		cid, secret = r.Form.Get("client_id"), r.Form.Get("client_secret")
	}
	if cid != s.ClientID || secret != s.ClientSecret {
		w.WriteHeader(http.StatusUnauthorized)
		writeJSON(w, map[string]string{"error": "invalid_client"})
		return
	}
	if r.Form.Get("grant_type") != "authorization_code" {
		s.tokenError(w, "unsupported_grant_type", "")
		return
	}
	s.mu.Lock()
	g, ok := s.codes[r.Form.Get("code")]
	delete(s.codes, r.Form.Get("code")) // single use, even when the rest fails
	s.mu.Unlock()
	if !ok || time.Now().After(g.expires) {
		s.tokenError(w, "invalid_grant", "unknown, used or expired code")
		return
	}
	if g.redirectURI != r.Form.Get("redirect_uri") {
		s.tokenError(w, "invalid_grant", "redirect_uri mismatch")
		return
	}
	sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
	if b64(sum[:]) != g.challenge {
		s.tokenError(w, "invalid_grant", "PKCE verification failed")
		return
	}
	writeJSON(w, map[string]any{
		"access_token": randomCode(), "token_type": "Bearer", "expires_in": 3600,
		"id_token": s.idToken(g),
	})
}

func (s *Server) idToken(g grant) string {
	now := time.Now()
	aud, nonce, exp := s.ClientID, g.nonce, now.Add(time.Hour)
	if s.WrongAudience {
		aud = "someone-elses-client"
	}
	if s.WrongNonce {
		nonce = "not-the-nonce"
	}
	if s.Expired {
		exp = now.Add(-time.Hour)
	}
	claims := map[string]any{
		"iss": s.Issuer, "sub": "dev-" + g.id.Email, "aud": aud, "iat": now.Add(-time.Minute).Unix(), "exp": exp.Unix(),
		"nonce": nonce, "email": g.id.Email, "email_verified": !s.UnverifiedEmail, "name": g.id.Name,
	}
	hb, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "devoidc"})
	cb, _ := json.Marshal(claims)
	signing := b64(hb) + "." + b64(cb)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, sum[:])
	if err != nil {
		panic(err)
	}
	if s.BadSignature {
		sig[0] ^= 0xff
	}
	return signing + "." + b64(sig)
}
