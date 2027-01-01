package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"moneyball/backend/internal/auth"
	"moneyball/backend/internal/domain"
)

// ---- scoping: the account the handler hands to the services ----

// acctSpy records the account and user each call arrived with.
type acctSpy struct {
	*fakeExpenses
	account   int64
	hasAcct   bool
	principal *domain.Principal
}

func (s *acctSpy) List(ctx context.Context, f domain.ExpenseFilter) (*domain.ExpensePage, error) {
	s.account, s.hasAcct = domain.AccountID(ctx)
	s.principal, _ = domain.PrincipalFrom(ctx)
	return s.fakeExpenses.List(ctx, f)
}

func spyRouter(a *fakeAuth) (http.Handler, *acctSpy) {
	spy := &acctSpy{fakeExpenses: &fakeExpenses{}}
	return NewRouter(Deps{Auth: a, Accounts: newFakeAccounts(), Expenses: spy, Categories: fakeCats{},
		Participants: &stubPeople{}, PaymentMethods: &stubMethods{}}), spy
}

func TestRequestsRunInTheUsersOwnAccount(t *testing.T) {
	r, spy := spyRouter(testAuth())
	if rec := doAs(t, r, tokUser, "GET", "/api/v1/expenses", ""); rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	if !spy.hasAcct || spy.account != 1 || spy.principal == nil || spy.principal.Email != "riju@example.com" {
		t.Errorf("service got account=%d (set=%v) principal=%+v", spy.account, spy.hasAcct, spy.principal)
	}
}

// Nothing in the request may choose the account: not a query parameter, not a header.
func TestClientCannotChooseTheAccount(t *testing.T) {
	a := testAuth()
	a.tokens[tokUser].AccountID = i64(7)
	r, spy := spyRouter(a)
	req := httptest.NewRequest("GET", "/api/v1/expenses?accountId=2&account_id=2", nil)
	req.Header.Set("X-Account-Id", "2")
	req.AddCookie(&http.Cookie{Name: "mb_session", Value: tokUser})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != 200 || spy.account != 7 {
		t.Errorf("the session decides the account: got %d (status %d)", spy.account, rec.Code)
	}
}

func TestAdminWithoutAnAccountIsToldToPickOne(t *testing.T) {
	r, spy := spyRouter(testAuth())
	for _, p := range []string{"/api/v1/expenses", "/api/v1/categories", "/api/v1/summary", "/api/v1/analytics",
		"/api/v1/participants", "/api/v1/payment-methods", "/api/v1/expenses/export"} {
		rec := doAs(t, r, tokAdminNoAcct, "GET", p, "")
		if rec.Code != 409 || !strings.Contains(rec.Body.String(), "ACCOUNT_REQUIRED") {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body)
		}
	}
	if spy.hasAcct {
		t.Error("no service call may run without an account")
	}
	// the admin endpoints do not need one
	if rec := doAs(t, r, tokAdminNoAcct, "GET", "/api/v1/accounts", ""); rec.Code != 200 {
		t.Errorf("accounts list: %d", rec.Code)
	}
}

// ---- who may do what ----

func TestOnlyAdminsManageAccountsAndParticipants(t *testing.T) {
	r, _ := spyRouter(testAuth())
	admin := []struct{ method, path, body string }{
		{"GET", "/api/v1/accounts", ""},
		{"POST", "/api/v1/accounts", `{"name":"New"}`},
		{"PUT", "/api/v1/accounts/1", `{"name":"Renamed"}`},
		{"DELETE", "/api/v1/accounts/2?confirmName=Other", ""},
		{"POST", "/api/v1/participants", `{"name":"Sam","email":"sam@example.com"}`},
		{"PUT", "/api/v1/participants/1", `{"name":"Sam"}`},
		{"DELETE", "/api/v1/participants/1", ""},
	}
	for _, c := range admin {
		if rec := doAs(t, r, tokUser, c.method, c.path, c.body); rec.Code != 403 {
			t.Errorf("participant %s %s must be forbidden: %d", c.method, c.path, rec.Code)
		}
		if rec := doAs(t, r, "", c.method, c.path, c.body); rec.Code != 401 {
			t.Errorf("anonymous %s %s must be 401: %d", c.method, c.path, rec.Code)
		}
		if rec := doAs(t, r, tokAdmin, c.method, c.path, c.body); rec.Code >= 400 {
			t.Errorf("admin %s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
}

func TestParticipantsCanWorkWithTheirAccountsData(t *testing.T) {
	r, _ := spyRouter(testAuth())
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/v1/participants", ""},
		{"GET", "/api/v1/payment-methods", ""},
		{"GET", "/api/v1/categories", ""},
		{"GET", "/api/v1/summary", ""},
		{"POST", "/api/v1/expenses", `{"date":"2026-03-04","amount":10,"categoryId":1,"subcategoryId":2}`},
		{"POST", "/api/v1/payment-methods", `{"type":"UPI"}`},
	} {
		if rec := doAs(t, r, tokUser, c.method, c.path, c.body); rec.Code >= 400 {
			t.Errorf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
}

func TestDeletingAnAccountNeedsItsName(t *testing.T) {
	accounts := newFakeAccounts()
	r := NewRouter(Deps{Auth: testAuth(), Accounts: accounts, Expenses: &fakeExpenses{}, Categories: fakeCats{}})
	if rec := do(t, r, "DELETE", "/api/v1/accounts/2", ""); rec.Code != 400 || len(accounts.deleted) != 0 {
		t.Errorf("without confirmation: %d deleted=%v", rec.Code, accounts.deleted)
	}
	if rec := do(t, r, "DELETE", "/api/v1/accounts/2?confirmName=Wrong", ""); rec.Code != 400 || len(accounts.deleted) != 0 {
		t.Errorf("wrong confirmation: %d deleted=%v", rec.Code, accounts.deleted)
	}
	if rec := do(t, r, "DELETE", "/api/v1/accounts/2?confirmName=Other", ""); rec.Code != 204 || len(accounts.deleted) != 1 {
		t.Errorf("confirmed: %d deleted=%v", rec.Code, accounts.deleted)
	}
	if rec := do(t, r, "DELETE", "/api/v1/accounts/99?confirmName=x", ""); rec.Code != 404 {
		t.Errorf("unknown account: %d", rec.Code)
	}
}

func TestParticipantEmailReachesTheService(t *testing.T) {
	p := &stubPeople{}
	r := NewRouter(Deps{Auth: testAuth(), Accounts: newFakeAccounts(), Expenses: &fakeExpenses{}, Categories: fakeCats{}, Participants: p})
	rec := do(t, r, "POST", "/api/v1/participants", `{"name":"Sam","email":"Sam@Example.com"}`)
	if rec.Code != 201 || p.email != "Sam@Example.com" || !strings.Contains(rec.Body.String(), `"email":"Sam@Example.com"`) {
		t.Errorf("create: %d email=%q %s", rec.Code, p.email, rec.Body)
	}
	if rec := do(t, r, "PUT", "/api/v1/participants/3", `{"name":"Sam","email":""}`); rec.Code != 200 || p.email != "" {
		t.Errorf("update clears the email: %d %q", rec.Code, p.email)
	}
}

// ---- select account ----

func TestSelectAccount(t *testing.T) {
	a := testAuth()
	r, _ := spyRouter(a)
	if rec := doAs(t, r, tokAdminNoAcct, "POST", "/api/v1/auth/account", `{"accountId":2}`); rec.Code != 204 || a.selected != 2 || a.selectedBy != tokAdminNoAcct {
		t.Errorf("admin select: %d selected=%d by=%q", rec.Code, a.selected, a.selectedBy)
	}
	a.selected = 0
	if rec := doAs(t, r, tokUser, "POST", "/api/v1/auth/account", `{"accountId":2}`); rec.Code != 403 || a.selected != 0 {
		t.Errorf("participants cannot switch accounts: %d selected=%d", rec.Code, a.selected)
	}
	if rec := doAs(t, r, "", "POST", "/api/v1/auth/account", `{"accountId":2}`); rec.Code != 401 {
		t.Errorf("anonymous: %d", rec.Code)
	}
	if rec := doAs(t, r, tokAdmin, "POST", "/api/v1/auth/account", `{"accountId":0}`); rec.Code != 400 {
		t.Errorf("missing id: %d", rec.Code)
	}
	a.selectErr = domain.ErrNotFound
	if rec := doAs(t, r, tokAdmin, "POST", "/api/v1/auth/account", `{"accountId":99}`); rec.Code != 404 {
		t.Errorf("unknown account: %d", rec.Code)
	}
}

// ---- CSRF ----

func TestStateChangingRequestsNeedTheCSRFHeader(t *testing.T) {
	r, _ := spyRouter(testAuth())
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/v1/expenses", `{"date":"2026-03-04","amount":10,"categoryId":1,"subcategoryId":2}`},
		{"PUT", "/api/v1/expenses/1", `{}`},
		{"DELETE", "/api/v1/expenses/1", ""},
		{"POST", "/api/v1/accounts", `{"name":"x"}`},
		{"POST", "/api/v1/auth/account", `{"accountId":1}`},
		{"POST", "/api/v1/auth/logout", ""},
	} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		req.AddCookie(&http.Cookie{Name: "mb_session", Value: tokAdmin})
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Errorf("%s %s without the header: %d", c.method, c.path, rec.Code)
		}
		req.Header.Set(csrfHeader, "something-else")
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Errorf("%s %s with a wrong header value: %d", c.method, c.path, rec.Code)
		}
	}
	// reads never need it
	if rec := doAs(t, r, tokUser, "GET", "/api/v1/expenses", ""); rec.Code != 200 {
		t.Errorf("GET: %d", rec.Code)
	}
}

// ---- sign-in flow ----

func loginRouter(a *fakeAuth, idp *fakeIdentity) http.Handler {
	return NewRouter(Deps{Auth: a, Identity: idp, Accounts: newFakeAccounts(), Expenses: &fakeExpenses{}, Categories: fakeCats{}})
}

func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// startLogin runs the first leg and returns the login cookie.
func startLogin(t *testing.T, r http.Handler, idp *fakeIdentity, next string) *http.Cookie {
	t.Helper()
	target := "/api/v1/auth/google/login"
	if next != "" {
		target += "?next=" + url.QueryEscape(next)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
	if rec.Code != 302 || !strings.HasPrefix(rec.Header().Get("Location"), "https://idp.example/authorize") {
		t.Fatalf("login start: %d %v", rec.Code, rec.Header())
	}
	c := cookieNamed(rec, "mb_login")
	if c == nil || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 600 || c.Path != "/" {
		t.Fatalf("login cookie: %+v", c)
	}
	if idp.state == "" || idp.nonce == "" || idp.verifier == "" || idp.state == idp.nonce || idp.nonce == idp.verifier {
		t.Fatalf("state, nonce and verifier must be distinct random values: %+v", idp)
	}
	return c
}

func callback(r http.Handler, c *http.Cookie, query string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/api/v1/auth/google/callback?"+query, nil)
	if c != nil {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestGoogleLoginHappyPath(t *testing.T) {
	a, idp := testAuth(), &fakeIdentity{who: auth.Identity{Email: "riju@example.com", Name: "Riju"}}
	r := loginRouter(a, idp)
	c := startLogin(t, r, idp, "/analytics?dateFrom=2026-01-01")
	rec := callback(r, c, "code=good-code&state="+url.QueryEscape(idp.state))
	if rec.Code != 302 || rec.Header().Get("Location") != "/analytics?dateFrom=2026-01-01" {
		t.Fatalf("callback: %d %v", rec.Code, rec.Header())
	}
	s := cookieNamed(rec, "mb_session")
	if s == nil || s.Value != "fresh-token" || !s.HttpOnly || s.SameSite != http.SameSiteLaxMode || s.Path != "/" || s.MaxAge <= 0 {
		t.Fatalf("session cookie: %+v", s)
	}
	if len(a.logins) != 1 || a.logins[0].Email != "riju@example.com" {
		t.Errorf("logins: %+v", a.logins)
	}
	if l := cookieNamed(rec, "mb_login"); l == nil || l.MaxAge >= 0 {
		t.Errorf("the login cookie is single-use and must be cleared: %+v", l)
	}
}

func TestSecureCookiesUseTheHostPrefixAndHSTS(t *testing.T) {
	a, idp := testAuth(), &fakeIdentity{who: auth.Identity{Email: "riju@example.com"}}
	r := NewRouter(Deps{Auth: a, Identity: idp, CookieSecure: true, Accounts: newFakeAccounts(), Expenses: &fakeExpenses{}, Categories: fakeCats{}})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/auth/google/login", nil))
	c := cookieNamed(rec, "__Host-mb_login")
	if c == nil || !c.Secure || !c.HttpOnly {
		t.Fatalf("login cookie: %+v", c)
	}
	rec = callback(r, c, "code=good-code&state="+url.QueryEscape(idp.state))
	if s := cookieNamed(rec, "__Host-mb_session"); s == nil || !s.Secure || !s.HttpOnly {
		t.Errorf("session cookie: %+v", s)
	}
	if !strings.Contains(rec.Header().Get("Strict-Transport-Security"), "max-age=") {
		t.Errorf("HSTS missing: %v", rec.Header())
	}
	// a request carrying the session cookie under its __Host- name is authenticated
	req := httptest.NewRequest("GET", "/api/v1/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: "__Host-mb_session", Value: tokUser})
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("me over secure cookie: %d", rec.Code)
	}
	// the plain name is ignored when cookies are secure
	req = httptest.NewRequest("GET", "/api/v1/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: "mb_session", Value: tokUser})
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Errorf("a non-__Host cookie must not authenticate: %d", rec.Code)
	}
}

func TestGoogleLoginRejections(t *testing.T) {
	idp := &fakeIdentity{who: auth.Identity{Email: "riju@example.com"}}
	tests := []struct {
		name  string
		setup func(a *fakeAuth, idp *fakeIdentity)
		query func(idp *fakeIdentity) string
		drop  bool // send no login cookie
		want  string
	}{
		{"wrong state", nil, func(*fakeIdentity) string { return "code=good-code&state=forged" }, false, "state"},
		{"missing code", nil, func(i *fakeIdentity) string { return "state=" + url.QueryEscape(i.state) }, false, "state"},
		{"no login cookie", nil, func(i *fakeIdentity) string { return "code=good-code&state=" + url.QueryEscape(i.state) }, true, "expired"},
		{"user denied at google", nil, func(i *fakeIdentity) string { return "error=access_denied&state=" + url.QueryEscape(i.state) }, false, "denied"},
		{"token verification fails", func(_ *fakeAuth, i *fakeIdentity) { i.exchangeErr = context.DeadlineExceeded },
			func(i *fakeIdentity) string { return "code=good-code&state=" + url.QueryEscape(i.state) }, false, "failed"},
		{"bad code", nil, func(i *fakeIdentity) string { return "code=stolen&state=" + url.QueryEscape(i.state) }, false, "failed"},
		{"not a participant", func(a *fakeAuth, _ *fakeIdentity) { a.loginErr = auth.ErrNotAuthorized },
			func(i *fakeIdentity) string { return "code=good-code&state=" + url.QueryEscape(i.state) }, false, "not_authorized"},
		{"session store down", func(a *fakeAuth, _ *fakeIdentity) { a.loginErr = context.Canceled },
			func(i *fakeIdentity) string { return "code=good-code&state=" + url.QueryEscape(i.state) }, false, "failed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := testAuth()
			idp := &fakeIdentity{who: idp.who}
			if tc.setup != nil {
				tc.setup(a, idp)
			}
			r := loginRouter(a, idp)
			c := startLogin(t, r, idp, "")
			if tc.drop {
				c = nil
			}
			rec := callback(r, c, tc.query(idp))
			if rec.Code != 302 || rec.Header().Get("Location") != "/?login_error="+tc.want {
				t.Errorf("got %d → %q, want /?login_error=%s", rec.Code, rec.Header().Get("Location"), tc.want)
			}
			if s := cookieNamed(rec, "mb_session"); s != nil && s.MaxAge > 0 {
				t.Errorf("no session may be set: %+v", s)
			}
		})
	}
}

func TestLoginCookieCannotBeReplayed(t *testing.T) {
	a, idp := testAuth(), &fakeIdentity{who: auth.Identity{Email: "riju@example.com"}}
	r := loginRouter(a, idp)
	c := startLogin(t, r, idp, "")
	q := "code=good-code&state=" + url.QueryEscape(idp.state)
	if rec := callback(r, c, q); rec.Header().Get("Location") != "/" {
		t.Fatalf("first use: %v", rec.Header())
	}
	// the browser dropped the cleared cookie, so a replay has none
	if rec := callback(r, nil, q); rec.Header().Get("Location") != "/?login_error=expired" {
		t.Errorf("replay: %v", rec.Header())
	}
}

func TestLoginIsUnavailableWithoutGoogleSettings(t *testing.T) {
	r := NewRouter(Deps{Auth: testAuth(), Accounts: newFakeAccounts(), Expenses: &fakeExpenses{}, Categories: fakeCats{}})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/auth/google/login", nil))
	if rec.Code != 302 || rec.Header().Get("Location") != "/?login_error=not_configured" {
		t.Errorf("%d %v", rec.Code, rec.Header())
	}
}

func TestSafeNextOnlyAllowsLocalPaths(t *testing.T) {
	for in, want := range map[string]string{
		"":                        "/",
		"/":                       "/",
		"/analytics?x=1":          "/analytics?x=1",
		"/expenses/5/edit":        "/expenses/5/edit",
		"https://evil.example":    "/",
		"//evil.example":          "/",
		"/\\evil.example":         "/",
		"evil.example":            "/",
		"/ok\r\nSet-Cookie: a=b":  "/",
		"/api/v1/expenses/export": "/", // never bounce a browser onto an API response
		"javascript:alert(1)":     "/",
	} {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

// ---- me / logout ----

func TestMe(t *testing.T) {
	r := NewRouter(Deps{Auth: testAuth(), Accounts: newFakeAccounts(), Expenses: &fakeExpenses{}, Categories: fakeCats{}})
	if rec := doAs(t, r, "", "GET", "/api/v1/auth/me", ""); rec.Code != 401 {
		t.Errorf("anonymous: %d", rec.Code)
	}
	var got meResponse
	rec := doAs(t, r, tokUser, "GET", "/api/v1/auth/me", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 ||
		got.Email != "riju@example.com" || got.IsAdmin || got.Participant == nil || got.Participant.ID != 1 ||
		got.Account == nil || got.Account.Name != "Home" {
		t.Errorf("participant: %d %+v %v", rec.Code, got, err)
	}
	got = meResponse{}
	rec = doAs(t, r, tokAdminNoAcct, "GET", "/api/v1/auth/me", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || !got.IsAdmin || got.Account != nil || got.Participant != nil {
		t.Errorf("admin without account: %+v %v", got, err)
	}
}

func TestLogoutEndsTheSessionAndClearsTheCookie(t *testing.T) {
	a := testAuth()
	r := NewRouter(Deps{Auth: a, Accounts: newFakeAccounts(), Expenses: &fakeExpenses{}, Categories: fakeCats{}})
	rec := doAs(t, r, tokUser, "POST", "/api/v1/auth/logout", "")
	if rec.Code != 204 || len(a.loggedOut) != 1 || a.loggedOut[0] != tokUser {
		t.Errorf("logout: %d %v", rec.Code, a.loggedOut)
	}
	if c := cookieNamed(rec, "mb_session"); c == nil || c.MaxAge >= 0 {
		t.Errorf("cookie must be cleared: %+v", c)
	}
}

func TestStaleSessionCookieIsClearedOn401(t *testing.T) {
	r, _ := spyRouter(testAuth())
	rec := doAs(t, r, "revoked-token", "GET", "/api/v1/expenses", "")
	if rec.Code != 401 {
		t.Fatalf("%d", rec.Code)
	}
	if c := cookieNamed(rec, "mb_session"); c == nil || c.MaxAge >= 0 {
		t.Errorf("the dead cookie should be cleared: %+v", c)
	}
}

// ---- headers ----

func TestSecurityHeaders(t *testing.T) {
	r, _ := spyRouter(testAuth())
	rec := doAs(t, r, tokUser, "GET", "/api/v1/expenses", "")
	h := rec.Header()
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" ||
		h.Get("Referrer-Policy") == "" || !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Errorf("headers: %v", h)
	}
	if h.Get("Cache-Control") != "no-store" {
		t.Errorf("API responses hold personal data and must not be cached: %q", h.Get("Cache-Control"))
	}
	if h.Get("Strict-Transport-Security") != "" {
		t.Errorf("HSTS only applies with secure cookies: %v", h)
	}
}
