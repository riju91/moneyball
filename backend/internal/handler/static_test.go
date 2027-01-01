package handler

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func staticRouter(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "assets"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app shell</html>"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "assets", "app-abc123.js"), []byte("console.log(1)"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "favicon.svg"), []byte("<svg/>"), 0o644))
	return NewRouter(Deps{Auth: testAuth(), Expenses: &fakeExpenses{}, Categories: fakeCats{}, StaticDir: dir})
}

func TestStaticServesFilesAndSPAFallback(t *testing.T) {
	r := staticRouter(t)

	rec := do(t, r, "GET", "/", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "app shell") {
		t.Errorf("root: %d %s", rec.Code, rec.Body)
	}
	// client-side routes fall back to the shell, with no-cache so deploys are picked up
	for _, p := range []string{"/expenses/new", "/expenses/5/edit", "/categories", "/payment-methods"} {
		rec = do(t, r, "GET", p, "")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "app shell") || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %d cache=%q %s", p, rec.Code, rec.Header().Get("Cache-Control"), rec.Body)
		}
	}
	// real files are served as they are; hashed assets are cached for a year
	rec = do(t, r, "GET", "/assets/app-abc123.js", "")
	if rec.Code != 200 || rec.Body.String() != "console.log(1)" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("asset: %d %q %q", rec.Code, rec.Body, rec.Header().Get("Cache-Control"))
	}
	if rec = do(t, r, "GET", "/favicon.svg", ""); rec.Code != 200 || rec.Body.String() != "<svg/>" {
		t.Errorf("favicon: %d %s", rec.Code, rec.Body)
	}
	// path traversal cannot escape the directory
	if rec = do(t, r, "GET", "/../../../etc/passwd", ""); strings.Contains(rec.Body.String(), "root:") {
		t.Errorf("traversal leaked a file: %s", rec.Body)
	}
}

func TestStaticDoesNotShadowAPIOrProbes(t *testing.T) {
	r := staticRouter(t)
	if rec := do(t, r, "GET", "/api/v1/categories", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Food") {
		t.Errorf("api: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, r, "GET", "/healthz", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "ok") {
		t.Errorf("healthz: %d %s", rec.Code, rec.Body)
	}
	// unknown API paths and non-GET methods on unknown paths are JSON 404s, never the HTML shell
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/v1/nope"}, {"GET", "/api/nope"}, {"POST", "/expenses/new"}, {"DELETE", "/whatever"},
	} {
		rec := do(t, r, tc.method, tc.path, "")
		if rec.Code != 404 || strings.Contains(rec.Body.String(), "app shell") || !strings.Contains(rec.Body.String(), "NOT_FOUND") {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
}

func TestWithoutStaticDirUnknownPathsAre404(t *testing.T) {
	if rec := do(t, newRouter(&fakeExpenses{}), "GET", "/expenses/new", ""); rec.Code != 404 {
		t.Errorf("want 404, got %d", rec.Code)
	}
}

func TestShellIsPublicButTheAPIIsNot(t *testing.T) {
	r := staticRouter(t)
	// the app shell and its assets carry no data, so they load before sign-in
	for _, p := range []string{"/", "/expenses/new", "/assets/app-abc123.js"} {
		if rec := doAs(t, r, "", "GET", p, ""); rec.Code != 200 {
			t.Errorf("%s should load without signing in: %d", p, rec.Code)
		}
	}
	// every API route refuses anonymous requests
	for _, p := range []string{"/api/v1/categories", "/api/v1/expenses", "/api/v1/summary", "/api/v1/analytics",
		"/api/v1/participants", "/api/v1/payment-methods", "/api/v1/accounts", "/api/v1/expenses/export"} {
		if rec := doAs(t, r, "", "GET", p, ""); rec.Code != 401 {
			t.Errorf("%s without a session: %d", p, rec.Code)
		}
	}
	// probes stay open so the platform can health-check
	if rec := doAs(t, r, "", "GET", "/healthz", ""); rec.Code != 200 {
		t.Errorf("healthz must be open: %d", rec.Code)
	}
	if rec := doAs(t, r, "", "GET", "/readyz", ""); rec.Code == 401 {
		t.Errorf("readyz must be open")
	}
}

// Cookie auth never needs cross-origin requests: the API grants CORS only to listed origins,
// never lets them send credentials, and only preflights the headers the app uses.
func TestCORSNeverAllowsCredentials(t *testing.T) {
	r := NewRouter(Deps{Auth: testAuth(), Expenses: &fakeExpenses{}, Categories: fakeCats{}, AllowedOrigins: []string{"http://localhost:5173"}})
	pre := httptest.NewRequest("OPTIONS", "/api/v1/categories", nil)
	pre.Header.Set("Origin", "http://localhost:5173")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, pre)
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Errorf("listed origin: %d %v", rec.Code, rec.Header())
	}
	if rec.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Errorf("credentials must never be allowed cross-origin")
	}
	if strings.Contains(strings.ToLower(rec.Header().Get("Access-Control-Allow-Headers")), "authorization") {
		t.Errorf("Authorization is no longer used: %v", rec.Header())
	}
	bad := httptest.NewRequest("GET", "/api/v1/categories", nil)
	bad.Header.Set("Origin", "https://evil.example")
	bad.AddCookie(&http.Cookie{Name: "mb_session", Value: tokAdmin})
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, bad)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("unlisted origin granted: %v", rec.Header())
	}
}
