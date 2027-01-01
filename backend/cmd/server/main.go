// Command server runs the Moneyball HTTP API.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"moneyball/backend/internal/auth"
	"moneyball/backend/internal/config"
	"moneyball/backend/internal/db"
	"moneyball/backend/internal/handler"
	"moneyball/backend/internal/repository"
	"moneyball/backend/internal/service"
	"moneyball/backend/migrations"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	def := os.Getenv("MONEYBALL_CONFIG")
	if def == "" {
		def = "config/config.yaml"
	}
	path := flag.String("config", def, "path to YAML config file")
	flag.Parse()

	cfg, err := config.Load(*path)
	if err != nil {
		return err
	}
	var lvl slog.Level
	_ = lvl.UnmarshalText([]byte(cfg.Log.Level))
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: lvl}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool, migrations.FS); err != nil {
		return err
	}

	if os.Getenv("MONEYBALL_AUTH_USERNAME") != "" || os.Getenv("MONEYBALL_AUTH_PASSWORD") != "" {
		logger.Warn("MONEYBALL_AUTH_USERNAME / MONEYBALL_AUTH_PASSWORD are ignored: HTTP basic auth was replaced by Google sign-in")
	}
	var identity auth.IdentityProvider
	if cfg.Auth.Configured() {
		identity = auth.NewOIDC(auth.OIDCConfig{
			Issuer: cfg.Auth.Google.Issuer, ClientID: cfg.Auth.Google.ClientID,
			ClientSecret: cfg.Auth.Google.ClientSecret, RedirectURL: cfg.Auth.Google.RedirectURL,
		})
	} else {
		logger.Warn("Google sign-in is not configured (auth.google.*): nobody can sign in, so the API serves no data")
	}
	if len(cfg.Auth.AdminEmails) == 0 {
		logger.Warn("no administrators configured (auth.adminEmails): accounts and participants cannot be managed")
	}
	if !cfg.Auth.Secure() {
		logger.Warn("session cookies are not marked Secure: only use this over plain http for local development")
	}
	catRepo := repository.NewCategoryRepo(pool)
	expRepo := repository.NewExpenseRepo(pool)
	pmRepo := repository.NewPaymentMethodRepo(pool)
	peopleRepo := repository.NewParticipantRepo(pool)
	if cfg.Server.TrustedProxyHops == 0 && cfg.Server.ClientIPHeader == "" && (os.Getenv("RENDER") != "" || os.Getenv("FLY_APP_NAME") != "") {
		logger.Warn("running behind a hosting proxy but neither server.trustedProxyHops nor server.clientIPHeader is set: every visitor looks like the proxy and shares one rate-limit bucket (Render: MONEYBALL_SERVER_TRUSTEDPROXYHOPS=1, Fly.io: MONEYBALL_SERVER_CLIENTIPHEADER=Fly-Client-IP)")
	}
	router := handler.NewRouter(handler.Deps{
		Expenses:       service.NewExpenseService(expRepo, catRepo, pmRepo, peopleRepo),
		Categories:     service.NewCategoryService(catRepo),
		CategoryRules:  service.NewCategoryRuleService(repository.NewCategoryRuleRepo(pool), catRepo),
		Recurring:      service.NewRecurringService(repository.NewRecurringRepo(pool), catRepo, pmRepo, peopleRepo),
		Accounts:       service.NewAccountService(repository.NewAccountRepo(pool)),
		Drafts:         service.NewDraftService(repository.NewDraftRepo(pool), expRepo, catRepo, pmRepo, peopleRepo),
		APIKeys:        service.NewAPIKeyService(repository.NewAPIKeyRepo(pool), peopleRepo),
		Auth:           auth.NewService(repository.NewSessionRepo(pool), cfg.Auth.AdminEmails, cfg.Auth.SessionTTL),
		Identity:       identity,
		CookieSecure:   cfg.Auth.Secure(),
		Participants:   service.NewParticipantService(peopleRepo),
		PaymentMethods: service.NewPaymentMethodService(pmRepo, peopleRepo),
		Pinger:         pool,
		Logger:         logger,
		AllowedOrigins: cfg.Server.AllowedOrigins,
		StaticDir:      cfg.Server.StaticDir,
		Limits: handler.Limits{
			AuthPerMinute:    max(cfg.Server.RateLimit.AuthPerMinute, 0), // negative in the config = off
			APIPerMinute:     max(cfg.Server.RateLimit.APIPerMinute, 0),
			ExportPerMinute:  max(cfg.Server.RateLimit.ExportPerMinute, 0),
			TrustedProxyHops: cfg.Server.TrustedProxyHops,
			ClientIPHeader:   cfg.Server.ClientIPHeader,
		},
	})
	srv := &http.Server{
		Addr: fmt.Sprintf(":%d", cfg.Server.Port), Handler: router,
		ReadTimeout: cfg.Server.ReadTimeout, WriteTimeout: cfg.Server.WriteTimeout,
	}
	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", srv.Addr)
		errCh <- srv.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		logger.Info("shutting down")
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(sctx)
	}
	return nil
}
