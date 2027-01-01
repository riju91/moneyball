package handler

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeClock lets the limiter tests move time by hand.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *fakeClock                   { return &fakeClock{t: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)} }

func TestLimiterBurstThenBlocks(t *testing.T) {
	c := newClock()
	l := newLimiter(60, c.now) // 1 token a second, burst 20
	for i := 0; i < 20; i++ {
		if ok, _ := l.allow("a"); !ok {
			t.Fatalf("request %d of the burst refused", i+1)
		}
	}
	ok, wait := l.allow("a")
	if ok {
		t.Fatal("request past the burst must be refused")
	}
	if wait <= 0 || wait > time.Second {
		t.Errorf("wait for the next token should be about a second, got %v", wait)
	}
}

func TestLimiterRefillsOverTime(t *testing.T) {
	c := newClock()
	l := newLimiter(60, c.now)
	for i := 0; i < 20; i++ {
		l.allow("a")
	}
	if ok, _ := l.allow("a"); ok {
		t.Fatal("should be empty")
	}
	c.advance(3 * time.Second) // three tokens back
	for i := 0; i < 3; i++ {
		if ok, _ := l.allow("a"); !ok {
			t.Fatalf("token %d should have refilled", i+1)
		}
	}
	if ok, _ := l.allow("a"); ok {
		t.Error("only three tokens should have refilled")
	}
	c.advance(9 * time.Minute) // long enough to refill many times over, short of the idle-forget window: never exceeds the burst
	n := 0
	for ok, _ := l.allow("a"); ok; ok, _ = l.allow("a") {
		n++
	}
	if n != 20 {
		t.Errorf("after a long pause exactly the burst is available, got %d", n)
	}
}

func TestLimiterKeysAreIndependent(t *testing.T) {
	c := newClock()
	l := newLimiter(6, c.now) // burst 5
	for i := 0; i < 5; i++ {
		l.allow("noisy")
	}
	if ok, _ := l.allow("noisy"); ok {
		t.Fatal("noisy client should be blocked")
	}
	if ok, _ := l.allow("quiet"); !ok {
		t.Error("a different client must not be affected")
	}
}

func TestLimiterSmallRatesStillAllowAShortBurst(t *testing.T) {
	l := newLimiter(1, newClock().now)
	n := 0
	for ok, _ := l.allow("a"); ok; ok, _ = l.allow("a") {
		n++
	}
	if n != minBurst {
		t.Errorf("burst %d, want %d", n, minBurst)
	}
}

func TestLimiterForgetsIdleClients(t *testing.T) {
	c := newClock()
	l := newLimiter(60, c.now)
	l.allow("gone")
	l.allow("stays")
	c.advance(idleAfter / 2)
	l.allow("stays")
	c.advance(idleAfter/2 + pruneEvery) // "gone" idle for more than idleAfter, "stays" is not
	l.allow("trigger")
	l.mu.Lock()
	_, gone := l.buckets["gone"]
	_, stays := l.buckets["stays"]
	l.mu.Unlock()
	if gone || !stays {
		t.Errorf("idle bucket should be pruned, recent kept: gone=%v stays=%v", gone, stays)
	}
}

func TestLimiterMemoryIsBounded(t *testing.T) {
	c := newClock()
	l := newLimiter(60, c.now)
	for i := 0; i < maxTracked; i++ {
		l.buckets["k"+strconv.Itoa(i)] = &bucket{tokens: 1, last: c.now()}
	}
	for i := 0; i < 30; i++ {
		if ok, _ := l.allow("new-" + strconv.Itoa(i)); !ok {
			t.Fatal("past the cap, new clients are let through rather than everyone being refused")
		}
	}
	l.mu.Lock()
	n := len(l.buckets)
	l.mu.Unlock()
	if n != maxTracked {
		t.Errorf("table grew past its cap: %d", n)
	}
	// tracked clients are still limited
	l.buckets["k0"].tokens = 0
	if ok, _ := l.allow("k0"); ok {
		t.Error("an already-tracked client must still be limited")
	}
}

func req(remote, xff string) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = remote
	if xff != "" {
		r.Header.Set("X-Forwarded-For", xff)
	}
	return r
}

func TestClientKey(t *testing.T) {
	cases := []struct {
		name   string
		r      *http.Request
		hops   int
		expect string
	}{
		{"direct peer", req("203.0.113.7:5555", ""), 0, "203.0.113.7"},
		{"header ignored without a trusted proxy", req("203.0.113.7:5555", "198.51.100.1"), 0, "203.0.113.7"},
		{"one proxy: rightmost entry", req("10.0.0.1:80", "198.51.100.9"), 1, "198.51.100.9"},
		{"client cannot pick its address by prefixing the header", req("10.0.0.1:80", "1.2.3.4, 5.6.7.8, 198.51.100.9"), 1, "198.51.100.9"},
		{"two proxies", req("10.0.0.1:80", "1.2.3.4, 198.51.100.9, 10.0.0.2"), 2, "198.51.100.9"},
		{"header shorter than the hops: fall back to the peer", req("10.0.0.1:80", "198.51.100.9"), 2, "10.0.0.1"},
		{"no header behind a proxy: fall back to the peer", req("10.0.0.1:80", ""), 1, "10.0.0.1"},
		{"garbage in the trusted slot: fall back to the peer", req("10.0.0.1:80", "not-an-ip"), 1, "10.0.0.1"},
		{"spaces and empty items", req("10.0.0.1:80", " 198.51.100.9 ,, "), 1, "198.51.100.9"},
		{"ipv6 is grouped by its /64", req("[2001:db8:1:2:aaaa:bbbb:cccc:dddd]:80", ""), 0, "2001:db8:1:2::/64"},
		{"ipv6 neighbours share a key", req("[2001:db8:1:2:1111:2222:3333:4444]:80", ""), 0, "2001:db8:1:2::/64"},
		{"ipv4-mapped ipv6 is ipv4", req("[::ffff:203.0.113.7]:80", ""), 0, "203.0.113.7"},
		{"peer without a port", req("203.0.113.7", ""), 0, "203.0.113.7"},
	}
	for _, c := range cases {
		if got := clientKey(c.r, c.hops, ""); got != c.expect {
			t.Errorf("%s: got %q, want %q", c.name, got, c.expect)
		}
	}
	// several X-Forwarded-For header lines count as one list
	r := req("10.0.0.1:80", "")
	r.Header.Add("X-Forwarded-For", "1.2.3.4")
	r.Header.Add("X-Forwarded-For", "198.51.100.9")
	if got := clientKey(r, 1, ""); got != "198.51.100.9" {
		t.Errorf("repeated header: %q", got)
	}
}

// ---- through the real router ----

func limitedRouter(l Limits) http.Handler {
	return NewRouter(Deps{Auth: testAuth(), Expenses: &fakeExpenses{}, Categories: fakeCats{}, Pinger: failPinger{}, Limits: l})
}

func get(h http.Handler, path, remote, xff string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	r.RemoteAddr = remote
	if xff != "" {
		r.Header.Set("X-Forwarded-For", xff)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestAPIRateLimitReturns429WithRetryAfter(t *testing.T) {
	h := limitedRouter(Limits{APIPerMinute: 6}) // burst 5
	for i := 0; i < 5; i++ {
		if rec := get(h, "/api/v1/auth/me", "203.0.113.7:1", ""); rec.Code != 401 {
			t.Fatalf("request %d: %d (401 = reached the handler, not signed in)", i+1, rec.Code)
		}
	}
	rec := get(h, "/api/v1/auth/me", "203.0.113.7:1", "")
	if rec.Code != 429 {
		t.Fatalf("status %d, want 429", rec.Code)
	}
	if ra, err := strconv.Atoi(rec.Header().Get("Retry-After")); err != nil || ra < 1 || ra > 10 {
		t.Errorf("Retry-After %q", rec.Header().Get("Retry-After"))
	}
	if !strings.Contains(rec.Body.String(), `"RATE_LIMITED"`) || rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("body %q (%s)", rec.Body, rec.Header().Get("Content-Type"))
	}
	// security headers still go out on the refusal
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("a 429 should carry the security headers too")
	}
	// another client is unaffected
	if rec := get(h, "/api/v1/auth/me", "198.51.100.2:1", ""); rec.Code != 401 {
		t.Errorf("other client: %d", rec.Code)
	}
}

func TestSignedInRequestsAreLimitedToo(t *testing.T) {
	h := limitedRouter(Limits{APIPerMinute: 6})
	for i := 0; i < 5; i++ {
		r := httptest.NewRequest("GET", "/api/v1/categories", nil)
		r.RemoteAddr = "203.0.113.7:1"
		r.AddCookie(&http.Cookie{Name: "mb_session", Value: tokAdmin})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != 200 {
			t.Fatalf("request %d: %d", i+1, rec.Code)
		}
	}
	if rec := get(h, "/api/v1/categories", "203.0.113.7:1", ""); rec.Code != 429 {
		t.Errorf("the limit is checked before sign-in, so it also protects the session lookup: %d", rec.Code)
	}
}

func TestSignInEndpointsHaveTheirOwnStricterLimit(t *testing.T) {
	h := limitedRouter(Limits{AuthPerMinute: 6, APIPerMinute: 6000})
	codes := []int{}
	for i := 0; i < 7; i++ {
		codes = append(codes, get(h, "/api/v1/auth/google/login", "203.0.113.7:1", "").Code)
	}
	for i := 0; i < 5; i++ {
		if codes[i] == 429 {
			t.Fatalf("first five must pass: %v", codes)
		}
	}
	if codes[5] != 429 || codes[6] != 429 {
		t.Errorf("sixth and seventh must be limited: %v", codes)
	}
	// the callback shares the same limiter: spent already
	if rec := get(h, "/api/v1/auth/google/callback?code=x&state=y", "203.0.113.7:1", ""); rec.Code != 429 {
		t.Errorf("callback: %d", rec.Code)
	}
	// but ordinary API calls from that client are fine: they use the generous API limit
	if rec := get(h, "/api/v1/auth/me", "203.0.113.7:1", ""); rec.Code == 429 {
		t.Error("/auth/me must not be held to the sign-in limit")
	}
}

func TestExportHasItsOwnLimit(t *testing.T) {
	h := limitedRouter(Limits{ExportPerMinute: 6, APIPerMinute: 6000})
	export := func() int {
		r := httptest.NewRequest("GET", "/api/v1/expenses/export", nil)
		r.RemoteAddr = "203.0.113.7:1"
		r.AddCookie(&http.Cookie{Name: "mb_session", Value: tokAdmin})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}
	for i := 0; i < 5; i++ {
		if c := export(); c == 429 {
			t.Fatalf("export %d refused early", i+1)
		}
	}
	if c := export(); c != 429 {
		t.Errorf("sixth export: %d, want 429", c)
	}
	if rec := get(h, "/api/v1/auth/me", "203.0.113.7:1", ""); rec.Code == 429 {
		t.Error("normal calls keep working while exports are limited")
	}
}

func TestProbesAndTheAppShellAreNotLimited(t *testing.T) {
	h := limitedRouter(Limits{APIPerMinute: 6, AuthPerMinute: 6, ExportPerMinute: 6})
	for i := 0; i < 40; i++ {
		if rec := get(h, "/healthz", "203.0.113.7:1", ""); rec.Code != 200 {
			t.Fatalf("healthz %d: %d", i+1, rec.Code)
		}
		if rec := get(h, "/readyz", "203.0.113.7:1", ""); rec.Code == 429 {
			t.Fatalf("readyz limited at %d", i+1)
		}
	}
}

func TestLimitsOffByDefault(t *testing.T) {
	h := limitedRouter(Limits{})
	for i := 0; i < 200; i++ {
		if rec := get(h, "/api/v1/auth/me", "203.0.113.7:1", ""); rec.Code == 429 {
			t.Fatalf("zero Limits must not limit (request %d)", i+1)
		}
	}
}

func TestForgedForwardingHeaderCannotDodgeTheLimit(t *testing.T) {
	// no trusted proxy: the header is ignored, so rotating it changes nothing
	h := limitedRouter(Limits{APIPerMinute: 6})
	for i := 0; i < 5; i++ {
		get(h, "/api/v1/auth/me", "203.0.113.7:1", "10.0."+strconv.Itoa(i)+".1")
	}
	if rec := get(h, "/api/v1/auth/me", "203.0.113.7:1", "10.9.9.9"); rec.Code != 429 {
		t.Errorf("rotating X-Forwarded-For must not give a fresh allowance: %d", rec.Code)
	}

	// one trusted proxy: only the address our proxy appended counts; the client's prefix is free to forge
	h = limitedRouter(Limits{APIPerMinute: 6, TrustedProxyHops: 1})
	for i := 0; i < 5; i++ {
		get(h, "/api/v1/auth/me", "10.0.0.1:80", "1.2.3."+strconv.Itoa(i)+", 198.51.100.9") // valid-looking fakes on the left
	}
	if rec := get(h, "/api/v1/auth/me", "10.0.0.1:80", "9.9.9.9, 198.51.100.9"); rec.Code != 429 {
		t.Errorf("forged prefix must not dodge the limit: %d", rec.Code)
	}
	// a genuinely different client (different proxy-written address) has its own allowance
	if rec := get(h, "/api/v1/auth/me", "10.0.0.1:80", "198.51.100.10"); rec.Code == 429 {
		t.Errorf("a different real client must not share the bucket: %d", rec.Code)
	}
}

func TestBehindAProxyClientsAreTelledApartOnlyWithTheHopSetting(t *testing.T) {
	// without the setting every visitor looks like the proxy: documented, and warned about at start-up
	h := limitedRouter(Limits{APIPerMinute: 6})
	for i := 0; i < 5; i++ {
		get(h, "/api/v1/auth/me", "10.0.0.1:80", "198.51.100."+strconv.Itoa(i))
	}
	if rec := get(h, "/api/v1/auth/me", "10.0.0.1:80", "198.51.100.200"); rec.Code != 429 {
		t.Errorf("shared bucket expected without the hop setting: %d", rec.Code)
	}
	h = limitedRouter(Limits{APIPerMinute: 6, TrustedProxyHops: 1})
	for i := 0; i < 5; i++ {
		get(h, "/api/v1/auth/me", "10.0.0.1:80", "198.51.100."+strconv.Itoa(i))
	}
	if rec := get(h, "/api/v1/auth/me", "10.0.0.1:80", "198.51.100.200"); rec.Code == 429 {
		t.Errorf("with the hop setting each visitor has their own bucket: %d", rec.Code)
	}
}

func TestClientKeyFromTrustedHeader(t *testing.T) {
	with := func(remote, hdr, val, xff string) *http.Request {
		r := req(remote, xff)
		if hdr != "" {
			r.Header.Set(hdr, val)
		}
		return r
	}
	cases := []struct {
		name   string
		r      *http.Request
		hops   int
		expect string
	}{
		{"the platform header is used", with("10.0.0.1:80", "Fly-Client-IP", "198.51.100.9", ""), 0, "198.51.100.9"},
		{"it wins over the forwarded list", with("10.0.0.1:80", "Fly-Client-IP", "198.51.100.9", "1.2.3.4, 5.6.7.8"), 1, "198.51.100.9"},
		{"ipv6 from the header is grouped by /64", with("10.0.0.1:80", "Fly-Client-IP", "2001:db8:1:2:9:9:9:9", ""), 0, "2001:db8:1:2::/64"},
		{"absent header: fall back to the forwarded list", with("10.0.0.1:80", "", "", "198.51.100.9"), 1, "198.51.100.9"},
		{"absent header and no list: fall back to the peer", with("10.0.0.1:80", "", "", ""), 0, "10.0.0.1"},
		{"garbage in the header: fall back to the peer", with("10.0.0.1:80", "Fly-Client-IP", "not-an-ip", ""), 0, "10.0.0.1"},
		{"spaces are trimmed", with("10.0.0.1:80", "Fly-Client-IP", "  198.51.100.9 ", ""), 0, "198.51.100.9"},
	}
	for _, c := range cases {
		if got := clientKey(c.r, c.hops, "Fly-Client-IP"); got != c.expect {
			t.Errorf("%s: got %q, want %q", c.name, got, c.expect)
		}
	}
	// a header that was not configured is never trusted
	r := with("10.0.0.1:80", "Fly-Client-IP", "198.51.100.9", "")
	if got := clientKey(r, 0, ""); got != "10.0.0.1" {
		t.Errorf("unconfigured header must be ignored: %q", got)
	}
}

func TestRouterUsesTheClientIPHeader(t *testing.T) {
	h := limitedRouter(Limits{APIPerMinute: 6, ClientIPHeader: "Fly-Client-IP"})
	call := func(ip string) int {
		r := httptest.NewRequest("GET", "/api/v1/auth/me", nil)
		r.RemoteAddr = "10.0.0.1:80" // always the proxy
		r.Header.Set("Fly-Client-IP", ip)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}
	for i := 0; i < 5; i++ {
		call("198.51.100.9")
	}
	if c := call("198.51.100.9"); c != 429 {
		t.Errorf("same real client: %d, want 429", c)
	}
	if c := call("198.51.100.10"); c == 429 {
		t.Errorf("another real client behind the same proxy must have its own allowance: %d", c)
	}
}
