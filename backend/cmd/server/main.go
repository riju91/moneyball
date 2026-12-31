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

	if cfg.Auth.Enabled() {
		logger.Info("basic auth enabled")
	} else {
		logger.Warn("no authentication configured: anyone who can reach this server can read and change the data")
	}
	catRepo := repository.NewCategoryRepo(pool)
	pmRepo := repository.NewPaymentMethodRepo(pool)
	peopleRepo := repository.NewParticipantRepo(pool)
	router := handler.NewRouter(handler.Deps{
		Expenses:       service.NewExpenseService(repository.NewExpenseRepo(pool), catRepo, pmRepo, peopleRepo),
		Categories:     service.NewCategoryService(catRepo),
		Recurring:      service.NewRecurringService(repository.NewRecurringRepo(pool), catRepo, pmRepo, peopleRepo),
		Participants:   service.NewParticipantService(peopleRepo),
		PaymentMethods: service.NewPaymentMethodService(pmRepo, peopleRepo),
		Pinger:         pool,
		Logger:         logger,
		AllowedOrigins: cfg.Server.AllowedOrigins,
		StaticDir:      cfg.Server.StaticDir,
		AuthUser:       cfg.Auth.Username,
		AuthPassword:   cfg.Auth.Password,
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
