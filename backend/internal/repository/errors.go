// Package repository contains the PostgreSQL implementations of the domain repositories.
package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"moneyball/backend/internal/domain"
)

// mapErr translates driver errors into domain errors.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505", "23503": // unique_violation, foreign_key_violation
			return domain.ErrConflict
		}
	}
	return err
}

// conflictMsg is mapErr, but a conflict carries a specific user-facing message.
func conflictMsg(err error, msg string) error {
	if mapped := mapErr(err); errors.Is(mapped, domain.ErrConflict) {
		return &domain.ConflictError{Msg: msg}
	} else {
		return mapped
	}
}

// accountOf returns the account the request is scoped to. Every data query calls it, so a
// request without an account context can never read or write anything.
func accountOf(ctx context.Context) (int64, error) {
	id, ok := domain.AccountID(ctx)
	if !ok {
		return 0, domain.ErrNoAccount
	}
	return id, nil
}

// pgErrConstraint returns the name of the violated constraint or index, or "".
func pgErrConstraint(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.ConstraintName
	}
	return ""
}
