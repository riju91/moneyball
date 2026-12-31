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

func TestAuthMustBeSetTogether(t *testing.T) {
	c, err := Parse([]byte(sample))
	if err != nil || c.Auth.Enabled() {
		t.Fatalf("auth should be off by default: %v %+v", err, c.Auth)
	}
	t.Setenv("MONEYBALL_AUTH_USERNAME", "riju")
	if _, err := Parse([]byte(sample)); err == nil {
		t.Error("a username without a password must be rejected")
	}
	t.Setenv("MONEYBALL_AUTH_PASSWORD", "pw")
	c, err = Parse([]byte(sample))
	if err != nil || !c.Auth.Enabled() {
		t.Errorf("both set should enable auth: %v %+v", err, c.Auth)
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
