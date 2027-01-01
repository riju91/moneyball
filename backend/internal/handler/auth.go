package handler

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"moneyball/backend/internal/auth"
	"moneyball/backend/internal/domain"
)

// Authenticator is the sign-in and session logic the HTTP layer needs.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (*domain.Principal, error)
	Login(ctx context.Context, id auth.Identity) (token string, expires time.Time, err error)
	Logout(ctx context.Context, token string) error
	SelectAccount(ctx context.Context, token string, p *domain.Principal, accountID int64) error
}

// csrfHeader must be present on every state-changing API request. A cross-site page cannot
// add a custom header without a CORS preflight, which this server never approves, so the
// check stops forged requests even if a browser were to send the session cookie.
const (
	csrfHeader = "X-Requested-With"
	csrfValue  = "moneyball"
)

func (h *Handler) sessionCookieName() string {
	if h.CookieSecure {
		return "__Host-mb_session" // __Host- pins the cookie to this exact host over HTTPS
	}
	return "mb_session"
}

func (h *Handler) loginCookieName() string {
	if h.CookieSecure {
		return "__Host-mb_login"
	}
	return "mb_login"
}

func (h *Handler) setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: h.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) clearCookie(w http.ResponseWriter, name string) { h.setCookie(w, name, "", -1) }

func (h *Handler) sessionToken(r *http.Request) string {
	c, err := r.Cookie(h.sessionCookieName())
	if err != nil {
		return ""
	}
	return c.Value
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// safeNext only allows a same-site path, so a login link cannot bounce people to another site.
func safeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") ||
		strings.Contains(next, "\n") || strings.Contains(next, "\r") || strings.HasPrefix(next, "/api/") {
		return "/"
	}
	return next
}

// loginFailed sends the browser back to the app, which shows the reason on its sign-in page.
func loginFailed(w http.ResponseWriter, r *http.Request, reason string) {
	http.Redirect(w, r, "/?login_error="+url.QueryEscape(reason), http.StatusFound)
}

// googleLogin starts the OpenID Connect flow: random state, nonce and PKCE verifier are kept
// in a short-lived HttpOnly cookie, and the browser is sent to Google.
func (h *Handler) googleLogin(w http.ResponseWriter, r *http.Request) {
	if h.Identity == nil {
		loginFailed(w, r, "not_configured")
		return
	}
	state, err1 := randomToken()
	nonce, err2 := randomToken()
	verifier, err3 := randomToken()
	if err := errors.Join(err1, err2, err3); err != nil {
		h.Logger.Error("login: random", "err", err)
		loginFailed(w, r, "failed")
		return
	}
	dest, err := h.Identity.AuthURL(r.Context(), state, nonce, verifier)
	if err != nil {
		h.Logger.Error("login: build url", "err", err)
		loginFailed(w, r, "not_configured")
		return
	}
	next := base64.RawURLEncoding.EncodeToString([]byte(safeNext(r.URL.Query().Get("next"))))
	h.setCookie(w, h.loginCookieName(), strings.Join([]string{state, nonce, verifier, next}, "."), 600)
	http.Redirect(w, r, dest, http.StatusFound)
}

func (h *Handler) googleCallback(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(h.loginCookieName())
	h.clearCookie(w, h.loginCookieName()) // single use
	if err != nil {
		loginFailed(w, r, "expired")
		return
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 4 {
		loginFailed(w, r, "expired")
		return
	}
	state, nonce, verifier := parts[0], parts[1], parts[2]
	q := r.URL.Query()
	if q.Get("error") != "" {
		loginFailed(w, r, "denied")
		return
	}
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 || q.Get("code") == "" {
		loginFailed(w, r, "state")
		return
	}
	id, err := h.Identity.Exchange(r.Context(), q.Get("code"), verifier, nonce)
	if err != nil {
		h.Logger.Warn("login: exchange failed", "err", err)
		loginFailed(w, r, "failed")
		return
	}
	token, expires, err := h.Auth.Login(r.Context(), *id)
	if errors.Is(err, auth.ErrNotAuthorized) {
		h.Logger.Info("login refused: not a participant or admin", "email", id.Email)
		loginFailed(w, r, "not_authorized")
		return
	}
	if err != nil {
		h.Logger.Error("login: create session", "err", err)
		loginFailed(w, r, "failed")
		return
	}
	h.setCookie(w, h.sessionCookieName(), token, int(time.Until(expires).Seconds()))
	next := "/"
	if raw, err := base64.RawURLEncoding.DecodeString(parts[3]); err == nil {
		next = safeNext(string(raw))
	}
	http.Redirect(w, r, next, http.StatusFound)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if err := h.Auth.Logout(r.Context(), h.sessionToken(r)); err != nil {
		writeError(w, h.Logger, err)
		return
	}
	h.clearCookie(w, h.sessionCookieName())
	w.WriteHeader(http.StatusNoContent)
}

type meAccount struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type meResponse struct {
	Email       string     `json:"email"`
	Name        string     `json:"name"`
	IsAdmin     bool       `json:"isAdmin"`
	Participant *meAccount `json:"participant"`
	Account     *meAccount `json:"account"`
}

// me reports who is signed in, and which account they are working in.
func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	p, err := h.Auth.Authenticate(r.Context(), h.sessionToken(r))
	if err != nil {
		if errors.Is(err, auth.ErrUnauthenticated) {
			writeUnauthorized(w)
			return
		}
		writeError(w, h.Logger, err)
		return
	}
	out := meResponse{Email: p.Email, Name: p.Name, IsAdmin: p.IsAdmin}
	if p.ParticipantID != nil {
		out.Participant = &meAccount{ID: *p.ParticipantID, Name: p.ParticipantName}
	}
	if p.AccountID != nil {
		if a, err := h.Accounts.Get(r.Context(), *p.AccountID); err == nil {
			out.Account = &meAccount{ID: a.ID, Name: a.Name}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) selectAccount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AccountID int64 `json:"accountId"`
	}
	if !decode(w, r, &req) {
		return
	}
	p, _ := domain.PrincipalFrom(r.Context())
	if req.AccountID <= 0 {
		badRequest(w, "accountId is required")
		return
	}
	if err := h.Auth.SelectAccount(r.Context(), h.sessionToken(r), p, req.AccountID); err != nil {
		writeError(w, h.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeUnauthorized(w http.ResponseWriter) {
	writeJSON(w, http.StatusUnauthorized, errorBody{errorDetail{Code: "UNAUTHORIZED", Message: "sign in to continue"}})
}

// ---- middleware ----

// requireUser lets only signed-in users through and puts them in the request context.
func (h *Handler) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := h.Auth.Authenticate(r.Context(), h.sessionToken(r))
		if err != nil {
			if errors.Is(err, auth.ErrUnauthenticated) {
				h.clearCookie(w, h.sessionCookieName())
				writeUnauthorized(w)
				return
			}
			writeError(w, h.Logger, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(domain.WithPrincipal(r.Context(), p)))
	})
}

// requireAdmin is for the admin-only routes.
func requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := domain.PrincipalFrom(r.Context()); !ok || !p.IsAdmin {
			writeJSON(w, http.StatusForbidden, errorBody{errorDetail{Code: "FORBIDDEN", Message: "only an administrator can do this"}})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireAccount scopes the request to the user's account. Every data route sits behind it,
// and the repositories refuse to run without the account it sets.
func requireAccount(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := domain.PrincipalFrom(r.Context())
		if !ok || p.AccountID == nil {
			writeError(w, nil, domain.ErrNoAccount)
			return
		}
		next.ServeHTTP(w, r.WithContext(domain.WithAccount(r.Context(), *p.AccountID)))
	})
}

// csrf requires the custom header on state-changing requests.
func csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if r.Header.Get(csrfHeader) != csrfValue {
				writeJSON(w, http.StatusForbidden, errorBody{errorDetail{Code: "FORBIDDEN", Message: "missing " + csrfHeader + " header"}})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// securityHeaders adds the standard browser protections.
func (h *Handler) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		hd.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		hd.Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; "+
				"frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		if h.CookieSecure {
			hd.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			hd.Set("Cache-Control", "no-store") // personal data: never cached by the browser or a proxy
		}
		next.ServeHTTP(w, r)
	})
}

// ---- admin: accounts ----

type accountRequest struct {
	Name string `json:"name"`
}

func (h *Handler) listAccounts(w http.ResponseWriter, r *http.Request) {
	out, err := h.Accounts.List(r.Context())
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) createAccount(w http.ResponseWriter, r *http.Request) {
	var req accountRequest
	if !decode(w, r, &req) {
		return
	}
	a, err := h.Accounts.Create(r.Context(), req.Name)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

func (h *Handler) updateAccount(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req accountRequest
	if !decode(w, r, &req) {
		return
	}
	a, err := h.Accounts.Update(r.Context(), id, req.Name)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (h *Handler) deleteAccount(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.Accounts.Delete(r.Context(), id, r.URL.Query().Get("confirmName")); err != nil {
		writeError(w, h.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
