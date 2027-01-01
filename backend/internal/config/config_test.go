package config

import (
	"strings"
	"testing"
	"time"
)

const sample = `
server: {port: 9000}
database: {host: h, user: u, password: p, name: n}
`

func TestParseDefaultsAndValues(t *testing.T) {
	c, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.Port != 9000 || c.Server.ReadTimeout != 10*time.Second {
		t.Errorf("unexpected server cfg: %+v", c.Server)
	}
	if c.Database.Port != 5432 || c.Database.SSLMode != "disable" || c.Database.MaxConns != 10 {
		t.Errorf("unexpected db defaults: %+v", c.Database)
	}
}

func TestEnvOverridesPassword(t *testing.T) {
	t.Setenv("MONEYBALL_DATABASE_PASSWORD", "s3cret/p@ss")
	c, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if c.Database.Password != "s3cret/p@ss" {
		t.Fatalf("password not overridden: %q", c.Database.Password)
	}
	if !strings.Contains(c.Database.DSN(), "s3cret%2Fp%40ss") {
		t.Errorf("dsn not escaped: %s", c.Database.DSN())
	}
}

func TestPlatformPortAndStaticDir(t *testing.T) {
	t.Setenv("PORT", "10000")
	c, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.Port != 10000 {
		t.Errorf("PORT should override the file: %d", c.Server.Port)
	}
	t.Setenv("MONEYBALL_SERVER_PORT", "7000")
	t.Setenv("MONEYBALL_SERVER_STATICDIR", "/app/public")
	c, _ = Parse([]byte(sample))
	if c.Server.Port != 7000 || c.Server.StaticDir != "/app/public" {
		t.Errorf("explicit port must win and static dir must load: %+v", c.Server)
	}
}

func TestAuthDefaults(t *testing.T) {
	c, err := Parse([]byte(sample))
	if err != nil || c.Auth.Configured() || !c.Auth.Secure() || c.Auth.SessionTTL != 7*24*time.Hour || len(c.Auth.AdminEmails) != 0 {
		t.Fatalf("defaults: %v %+v", err, c.Auth)
	}
}

func TestAuthFromFileAndEnv(t *testing.T) {
	c, err := Parse([]byte(sample + `
auth:
  adminEmails: ["Admin@Example.com "]
  sessionTtl: 2h
  cookieSecure: false
  google: {clientId: id, clientSecret: sec, redirectUrl: "http://localhost:5173/api/v1/auth/google/callback"}
`))
	if err != nil || !c.Auth.Configured() || c.Auth.Secure() || c.Auth.SessionTTL != 2*time.Hour ||
		len(c.Auth.AdminEmails) != 1 || c.Auth.AdminEmails[0] != "admin@example.com" {
		t.Fatalf("file: %v %+v", err, c.Auth)
	}
	t.Setenv("MONEYBALL_AUTH_GOOGLE_CLIENTID", "env-id")
	t.Setenv("MONEYBALL_AUTH_GOOGLE_CLIENTSECRET", "env-secret")
	t.Setenv("MONEYBALL_AUTH_GOOGLE_REDIRECTURL", "https://app.example.com/api/v1/auth/google/callback")
	t.Setenv("MONEYBALL_AUTH_ADMINEMAILS", "a@x.com, B@x.com ,")
	t.Setenv("MONEYBALL_AUTH_COOKIESECURE", "true")
	t.Setenv("MONEYBALL_AUTH_SESSIONTTL", "24h")
	c, err = Parse([]byte(sample))
	if err != nil || c.Auth.Google.ClientID != "env-id" || c.Auth.Google.ClientSecret != "env-secret" ||
		!c.Auth.Secure() || c.Auth.SessionTTL != 24*time.Hour ||
		len(c.Auth.AdminEmails) != 2 || c.Auth.AdminEmails[1] != "b@x.com" {
		t.Fatalf("env: %v %+v", err, c.Auth)
	}
}

func TestAuthValidation(t *testing.T) {
	for name, y := range map[string]string{
		"partial google settings": "auth: {google: {clientId: id}}",
		"relative redirect":       "auth: {google: {clientId: i, clientSecret: s, redirectUrl: /callback}}",
		"bad admin email":         "auth: {adminEmails: [not-an-email]}",
		"negative ttl":            "auth: {sessionTtl: -1h}",
	} {
		if _, err := Parse([]byte(sample + "\n" + y)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestValidateRequiresDatabase(t *testing.T) {
	if _, err := Parse([]byte("server: {port: 1}")); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestAllowedOriginsFromEnv(t *testing.T) {
	c, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	before := len(c.Server.AllowedOrigins)
	t.Setenv("MONEYBALL_SERVER_ALLOWEDORIGINS", " capacitor://localhost, https://localhost ,,")
	c, err = Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	got := c.Server.AllowedOrigins
	if len(got) != 2 || got[0] != "capacitor://localhost" || got[1] != "https://localhost" {
		t.Errorf("env should replace the file list (was %d entries): %v", before, got)
	}
}

func TestRateLimitDefaults(t *testing.T) {
	c, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	rl := c.Server.RateLimit
	if rl.AuthPerMinute != 10 || rl.APIPerMinute != 300 || rl.ExportPerMinute != 10 || c.Server.TrustedProxyHops != 0 {
		t.Errorf("defaults: %+v hops=%d", rl, c.Server.TrustedProxyHops)
	}
}

func TestRateLimitFromFileAndEnv(t *testing.T) {
	c, err := Parse([]byte(`
server:
  port: 9000
  trustedProxyHops: 2
  clientIPHeader: Fly-Client-IP
  rateLimit: {authPerMinute: 3, apiPerMinute: 120, exportPerMinute: -1}
database: {host: h, user: u, password: p, name: n}
`))
	if err != nil {
		t.Fatal(err)
	}
	rl := c.Server.RateLimit
	if rl.AuthPerMinute != 3 || rl.APIPerMinute != 120 || rl.ExportPerMinute != -1 || c.Server.TrustedProxyHops != 2 || c.Server.ClientIPHeader != "Fly-Client-IP" {
		t.Errorf("from file: %+v hops=%d", rl, c.Server.TrustedProxyHops)
	}
	t.Setenv("MONEYBALL_SERVER_TRUSTEDPROXYHOPS", "1")
	t.Setenv("MONEYBALL_SERVER_RATELIMIT_APIPERMINUTE", "600")
	t.Setenv("MONEYBALL_SERVER_RATELIMIT_AUTHPERMINUTE", "-1")
	c, err = Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	rl = c.Server.RateLimit
	if c.Server.TrustedProxyHops != 1 || rl.APIPerMinute != 600 || rl.AuthPerMinute != -1 || rl.ExportPerMinute != 10 {
		t.Errorf("from env: %+v hops=%d", rl, c.Server.TrustedProxyHops)
	}
}

func TestNegativeProxyHopsRejected(t *testing.T) {
	_, err := Parse([]byte(`
server: {trustedProxyHops: -1}
database: {host: h, user: u, password: p, name: n}
`))
	if err == nil || !strings.Contains(err.Error(), "trustedProxyHops") {
		t.Errorf("want a trustedProxyHops error, got %v", err)
	}
}
