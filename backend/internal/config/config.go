// Package config loads application configuration from YAML with env overrides.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server   Server   `yaml:"server"`
	Database Database `yaml:"database"`
	Log      Log      `yaml:"log"`
	Auth     Auth     `yaml:"auth"`
}

type Server struct {
	Port           int           `yaml:"port"`
	ReadTimeout    time.Duration `yaml:"readTimeout"`
	WriteTimeout   time.Duration `yaml:"writeTimeout"`
	AllowedOrigins []string      `yaml:"allowedOrigins"`
	// StaticDir, when set, is a built UI served by the API itself (single-container deploys).
	StaticDir string `yaml:"staticDir"`
}

// Auth enables HTTP basic auth for everything except the health probes when both
// fields are set. Intended to be supplied through the environment, not the file.
type Auth struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// Enabled reports whether basic auth is configured.
func (a Auth) Enabled() bool { return a.Username != "" && a.Password != "" }

type Database struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	Name     string `yaml:"name"`
	SSLMode  string `yaml:"sslmode"`
	MaxConns int32  `yaml:"maxConns"`
}

type Log struct {
	Level string `yaml:"level"`
}

// DSN returns a postgres connection URL.
func (d Database) DSN() string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(d.User, d.Password),
		Host:     fmt.Sprintf("%s:%d", d.Host, d.Port),
		Path:     d.Name,
		RawQuery: "sslmode=" + url.QueryEscape(d.SSLMode),
	}
	return u.String()
}

// Load reads the YAML file at path, then applies MONEYBALL_* env overrides.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	return Parse(b)
}

// Parse parses YAML bytes into a Config, applies defaults and env overrides.
func Parse(b []byte) (*Config, error) {
	var c Config
	if err := yaml.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	applyEnv(&c)
	applyDefaults(&c)
	return &c, c.validate()
}

func applyDefaults(c *Config) {
	if c.Server.Port == 0 {
		c.Server.Port = 8080
	}
	if c.Server.ReadTimeout == 0 {
		c.Server.ReadTimeout = 10 * time.Second
	}
	if c.Server.WriteTimeout == 0 {
		c.Server.WriteTimeout = 10 * time.Second
	}
	if c.Database.Port == 0 {
		c.Database.Port = 5432
	}
	if c.Database.SSLMode == "" {
		c.Database.SSLMode = "disable"
	}
	if c.Database.MaxConns == 0 {
		c.Database.MaxConns = 10
	}
	if c.Log.Level == "" {
		c.Log.Level = "info"
	}
}

func (c *Config) validate() error {
	if c.Database.Host == "" || c.Database.User == "" || c.Database.Name == "" {
		return fmt.Errorf("config: database host, user and name are required")
	}
	if (c.Auth.Username == "") != (c.Auth.Password == "") {
		return fmt.Errorf("config: auth username and password must be set together")
	}
	return nil
}

func applyEnv(c *Config) {
	str := func(key string, dst *string) {
		if v, ok := os.LookupEnv(key); ok {
			*dst = v
		}
	}
	num := func(key string, dst *int) {
		if v, ok := os.LookupEnv(key); ok {
			if n, err := strconv.Atoi(v); err == nil {
				*dst = n
			}
		}
	}
	num("PORT", &c.Server.Port) // set by hosting platforms such as Render; MONEYBALL_SERVER_PORT wins
	num("MONEYBALL_SERVER_PORT", &c.Server.Port)
	str("MONEYBALL_SERVER_STATICDIR", &c.Server.StaticDir)
	// comma-separated list, e.g. "capacitor://localhost,https://localhost" for the mobile apps
	if v := os.Getenv("MONEYBALL_SERVER_ALLOWEDORIGINS"); v != "" {
		c.Server.AllowedOrigins = nil
		for _, o := range strings.Split(v, ",") {
			if o = strings.TrimSpace(o); o != "" {
				c.Server.AllowedOrigins = append(c.Server.AllowedOrigins, o)
			}
		}
	}
	str("MONEYBALL_AUTH_USERNAME", &c.Auth.Username)
	str("MONEYBALL_AUTH_PASSWORD", &c.Auth.Password)
	str("MONEYBALL_DATABASE_HOST", &c.Database.Host)
	num("MONEYBALL_DATABASE_PORT", &c.Database.Port)
	str("MONEYBALL_DATABASE_USER", &c.Database.User)
	str("MONEYBALL_DATABASE_PASSWORD", &c.Database.Password)
	str("MONEYBALL_DATABASE_NAME", &c.Database.Name)
	str("MONEYBALL_DATABASE_SSLMODE", &c.Database.SSLMode)
	str("MONEYBALL_LOG_LEVEL", &c.Log.Level)
}
