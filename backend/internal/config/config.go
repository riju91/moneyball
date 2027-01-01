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
	// TrustedProxyHops is the number of reverse proxies in front of the server (Render and
	// Fly.io: 1). Used to find the real client address for rate limiting. 0 = none.
	TrustedProxyHops int `yaml:"trustedProxyHops"`
	// ClientIPHeader is a header the platform overwrites with the real client address, e.g.
	// Fly-Client-IP on Fly.io. Wins over TrustedProxyHops when present.
	ClientIPHeader string    `yaml:"clientIPHeader"`
	RateLimit      RateLimit `yaml:"rateLimit"`
}

// RateLimit is requests per minute per client. 0 means "use the default"; a negative value turns
// that limit off.
type RateLimit struct {
	AuthPerMinute   int `yaml:"authPerMinute"`   // sign-in start and callback (default 10)
	APIPerMinute    int `yaml:"apiPerMinute"`    // every API request (default 300)
	ExportPerMinute int `yaml:"exportPerMinute"` // CSV export (default 10)
}

// Auth configures Google sign-in. Secrets belong in the environment, not the file.
type Auth struct {
	Google GoogleAuth `yaml:"google"`
	// AdminEmails are the Google accounts that administer accounts and their participants.
	AdminEmails []string `yaml:"adminEmails"`
	// SessionTTL is how long a login lasts (default 168h, one week).
	SessionTTL time.Duration `yaml:"sessionTtl"`
	// CookieSecure marks the session cookie Secure (HTTPS only). Defaults to true; set false
	// only for plain-http local development.
	CookieSecure *bool `yaml:"cookieSecure"`
}

// GoogleAuth is the OAuth client registered in Google Cloud Console.
type GoogleAuth struct {
	ClientID     string `yaml:"clientId"`
	ClientSecret string `yaml:"clientSecret"`
	// RedirectURL is where Google sends the browser back: https://<host>/api/v1/auth/google/callback
	RedirectURL string `yaml:"redirectUrl"`
	// Issuer defaults to https://accounts.google.com; a local dev identity provider can replace it.
	Issuer string `yaml:"issuer"`
}

// Configured reports whether Google sign-in can work.
func (a Auth) Configured() bool {
	return a.Google.ClientID != "" && a.Google.ClientSecret != "" && a.Google.RedirectURL != ""
}

// Secure reports whether the session cookie is Secure.
func (a Auth) Secure() bool { return a.CookieSecure == nil || *a.CookieSecure }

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
	if c.Server.RateLimit.AuthPerMinute == 0 {
		c.Server.RateLimit.AuthPerMinute = 10
	}
	if c.Server.RateLimit.APIPerMinute == 0 {
		c.Server.RateLimit.APIPerMinute = 300
	}
	if c.Server.RateLimit.ExportPerMinute == 0 {
		c.Server.RateLimit.ExportPerMinute = 10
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
	if c.Auth.SessionTTL == 0 {
		c.Auth.SessionTTL = 7 * 24 * time.Hour
	}
	for i, e := range c.Auth.AdminEmails {
		c.Auth.AdminEmails[i] = strings.ToLower(strings.TrimSpace(e))
	}
}

func (c *Config) validate() error {
	if c.Database.Host == "" || c.Database.User == "" || c.Database.Name == "" {
		return fmt.Errorf("config: database host, user and name are required")
	}
	if c.Server.TrustedProxyHops < 0 {
		return fmt.Errorf("config: server.trustedProxyHops must not be negative")
	}
	g := c.Auth.Google
	if any := g.ClientID != "" || g.ClientSecret != "" || g.RedirectURL != ""; any && !c.Auth.Configured() {
		return fmt.Errorf("config: auth.google clientId, clientSecret and redirectUrl must be set together")
	}
	if g.RedirectURL != "" {
		u, err := url.Parse(g.RedirectURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("config: auth.google.redirectUrl must be an absolute http(s) URL")
		}
	}
	if c.Auth.SessionTTL < 0 {
		return fmt.Errorf("config: auth.sessionTtl must be positive")
	}
	for _, e := range c.Auth.AdminEmails {
		if e == "" || !strings.Contains(e, "@") {
			return fmt.Errorf("config: auth.adminEmails contains an invalid address %q", e)
		}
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
	num("MONEYBALL_SERVER_TRUSTEDPROXYHOPS", &c.Server.TrustedProxyHops)
	str("MONEYBALL_SERVER_CLIENTIPHEADER", &c.Server.ClientIPHeader)
	num("MONEYBALL_SERVER_RATELIMIT_AUTHPERMINUTE", &c.Server.RateLimit.AuthPerMinute)
	num("MONEYBALL_SERVER_RATELIMIT_APIPERMINUTE", &c.Server.RateLimit.APIPerMinute)
	num("MONEYBALL_SERVER_RATELIMIT_EXPORTPERMINUTE", &c.Server.RateLimit.ExportPerMinute)
	// comma-separated list, e.g. "http://localhost:5173" when the UI is served from another origin
	if v := os.Getenv("MONEYBALL_SERVER_ALLOWEDORIGINS"); v != "" {
		c.Server.AllowedOrigins = nil
		for _, o := range strings.Split(v, ",") {
			if o = strings.TrimSpace(o); o != "" {
				c.Server.AllowedOrigins = append(c.Server.AllowedOrigins, o)
			}
		}
	}
	str("MONEYBALL_AUTH_GOOGLE_CLIENTID", &c.Auth.Google.ClientID)
	str("MONEYBALL_AUTH_GOOGLE_CLIENTSECRET", &c.Auth.Google.ClientSecret)
	str("MONEYBALL_AUTH_GOOGLE_REDIRECTURL", &c.Auth.Google.RedirectURL)
	str("MONEYBALL_AUTH_GOOGLE_ISSUER", &c.Auth.Google.Issuer)
	// comma-separated, e.g. "me@gmail.com,partner@gmail.com"
	if v, ok := os.LookupEnv("MONEYBALL_AUTH_ADMINEMAILS"); ok {
		c.Auth.AdminEmails = nil
		for _, e := range strings.Split(v, ",") {
			if e = strings.TrimSpace(e); e != "" {
				c.Auth.AdminEmails = append(c.Auth.AdminEmails, e)
			}
		}
	}
	if v, ok := os.LookupEnv("MONEYBALL_AUTH_SESSIONTTL"); ok {
		if d, err := time.ParseDuration(v); err == nil {
			c.Auth.SessionTTL = d
		}
	}
	if v, ok := os.LookupEnv("MONEYBALL_AUTH_COOKIESECURE"); ok {
		if b, err := strconv.ParseBool(v); err == nil {
			c.Auth.CookieSecure = &b
		}
	}
	str("MONEYBALL_DATABASE_HOST", &c.Database.Host)
	num("MONEYBALL_DATABASE_PORT", &c.Database.Port)
	str("MONEYBALL_DATABASE_USER", &c.Database.User)
	str("MONEYBALL_DATABASE_PASSWORD", &c.Database.Password)
	str("MONEYBALL_DATABASE_NAME", &c.Database.Name)
	str("MONEYBALL_DATABASE_SSLMODE", &c.Database.SSLMode)
	str("MONEYBALL_LOG_LEVEL", &c.Log.Level)
}
