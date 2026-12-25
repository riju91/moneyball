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

func TestValidateRequiresDatabase(t *testing.T) {
	if _, err := Parse([]byte("server: {port: 1}")); err == nil {
		t.Fatal("expected validation error")
	}
}
