package handler

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func staticRouter(t *testing.T, user, pass string) http.Handler {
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
	return NewRouter(Deps{Expenses: &fakeExpenses{}, Categories: fakeCats{}, StaticDir: dir, AuthUser: user, AuthPassword: pass})
}

func TestStaticServesFilesAndSPAFallback(t *testing.T) {
	r := staticRouter(t, "", "")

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
	r := staticRouter(t, "", "")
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

func TestBasicAuth(t *testing.T) {
	r := staticRouter(t, "riju", "s3cret")
	get := func(path, user, pass string, withAuth bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if withAuth {
			req.SetBasicAuth(user, pass)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	// the UI, the API and unknown paths all require credentials
	for _, p := range []string{"/", "/expenses/new", "/assets/app-abc123.js", "/api/v1/categories", "/api/v1/expenses"} {
		rec := get(p, "", "", false)
		if rec.Code != 401 || !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Basic") {
			t.Errorf("%s without credentials: %d", p, rec.Code)
		}
	}
	for _, c := range [][2]string{{"riju", "wrong"}, {"other", "s3cret"}, {"", ""}, {"riju", "s3cret "}} {
		if rec := get("/api/v1/categories", c[0], c[1], true); rec.Code != 401 {
			t.Errorf("credentials %v accepted: %d", c, rec.Code)
		}
	}
	if rec := get("/api/v1/categories", "riju", "s3cret", true); rec.Code != 200 {
		t.Errorf("valid credentials: %d", rec.Code)
	}
	if rec := get("/expenses/new", "riju", "s3cret", true); rec.Code != 200 || !strings.Contains(rec.Body.String(), "app shell") {
		t.Errorf("shell with credentials: %d", rec.Code)
	}
	// probes stay open so the platform can health-check
	if rec := get("/healthz", "", "", false); rec.Code != 200 {
		t.Errorf("healthz must be open: %d", rec.Code)
	}
	if rec := get("/readyz", "", "", false); rec.Code == 401 {
		t.Errorf("readyz must be open")
	}
}

func TestNoAuthConfiguredMeansOpen(t *testing.T) {
	r := staticRouter(t, "", "")
	if rec := do(t, r, "GET", "/api/v1/categories", ""); rec.Code != 200 {
		t.Errorf("open by default: %d", rec.Code)
	}
	// a half-configured pair does not enable auth (config validation rejects it earlier)
	half := NewRouter(Deps{Expenses: &fakeExpenses{}, Categories: fakeCats{}, AuthUser: "riju"})
	if rec := do(t, half, "GET", "/api/v1/categories", ""); rec.Code != 200 {
		t.Errorf("half-configured auth: %d", rec.Code)
	}
}

// The mobile apps call the API cross-origin with credentials: the preflight must pass
// without them, and a 401 must still carry CORS headers so the app can read it and
// show the sign-in screen instead of a generic network error.
func TestMobileOriginsWithBasicAuth(t *testing.T) {
	origins := []string{"capacitor://localhost", "https://localhost"}
	r := NewRouter(Deps{Expenses: &fakeExpenses{}, Categories: fakeCats{}, AllowedOrigins: origins, AuthUser: "riju", AuthPassword: "pw"})
	for _, o := range origins {
		pre := httptest.NewRequest("OPTIONS", "/api/v1/categories", nil)
		pre.Header.Set("Origin", o)
		pre.Header.Set("Access-Control-Request-Method", "GET")
		pre.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, pre)
		if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != o || !strings.Contains(rec.Header().Get("Access-Control-Allow-Headers"), "Authorization") {
			t.Errorf("%s preflight: %d %v", o, rec.Code, rec.Header())
		}
		req := httptest.NewRequest("GET", "/api/v1/categories", nil)
		req.Header.Set("Origin", o)
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != 401 || rec.Header().Get("Access-Control-Allow-Origin") != o {
			t.Errorf("%s 401 must carry CORS headers: %d %v", o, rec.Code, rec.Header())
		}
		req.SetBasicAuth("riju", "pw")
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != o {
			t.Errorf("%s authenticated: %d %v", o, rec.Code, rec.Header())
		}
	}
	// an unlisted origin gets no CORS grant
	req := httptest.NewRequest("GET", "/api/v1/categories", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.SetBasicAuth("riju", "pw")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("unlisted origin granted: %v", rec.Header())
	}
}
