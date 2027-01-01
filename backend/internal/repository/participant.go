package repository

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"moneyball/backend/internal/domain"
)

type ParticipantRepo struct{ pool *pgxpool.Pool }

func NewParticipantRepo(pool *pgxpool.Pool) *ParticipantRepo { return &ParticipantRepo{pool: pool} }

var _ domain.ParticipantRepository = (*ParticipantRepo)(nil)

const selectParticipant = `SELECT id, name, COALESCE(email,''), created_at, updated_at FROM participants`

func (r *ParticipantRepo) List(ctx context.Context) ([]domain.Participant, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, selectParticipant+" WHERE account_id=$1 ORDER BY lower(name), id", acct)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Participant{}
	for rows.Next() {
		var p domain.Participant
		if err := rows.Scan(&p.ID, &p.Name, &p.Email, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *ParticipantRepo) Get(ctx context.Context, id int64) (*domain.Participant, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	var p domain.Participant
	err = r.pool.QueryRow(ctx, selectParticipant+" WHERE id=$1 AND account_id=$2", id, acct).
		Scan(&p.ID, &p.Name, &p.Email, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return &p, nil
}

const (
	dupParticipant = "A participant with this name already exists in this account"
	dupEmail       = "This Google email is already used by another participant"
)

// dupMessage picks the right conflict text from the violated constraint.
func dupMessage(err error) error {
	if pgErrConstraint(err) == "uq_participants_email" {
		return conflictMsg(err, dupEmail)
	}
	return conflictMsg(err, dupParticipant)
}

func (r *ParticipantRepo) Create(ctx context.Context, in domain.ParticipantInput) (*domain.Participant, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	var id int64
	if err := r.pool.QueryRow(ctx, `INSERT INTO participants (account_id, name, email) VALUES ($1,$2,$3) RETURNING id`,
		acct, in.Name, nullIfEmpty(in.Email)).Scan(&id); err != nil {
		return nil, dupMessage(err)
	}
	return r.Get(ctx, id)
}

func (r *ParticipantRepo) Update(ctx context.Context, id int64, in domain.ParticipantInput) (*domain.Participant, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var oldEmail string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(email,'') FROM participants WHERE id=$1 AND account_id=$2 FOR UPDATE`, id, acct).Scan(&oldEmail); err != nil {
		return nil, mapErr(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE participants SET name=$3, email=$4, updated_at=now() WHERE id=$1 AND account_id=$2`,
		id, acct, in.Name, nullIfEmpty(in.Email)); err != nil {
		return nil, dupMessage(err)
	}
	// a changed or removed email ends the sessions of whoever signed in with the old one
	if oldEmail != "" && oldEmail != in.Email {
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE email=$1`, oldEmail); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.Get(ctx, id)
}

func (r *ParticipantRepo) Delete(ctx context.Context, id int64) error {
	acct, err := accountOf(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var email string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(email,'') FROM participants WHERE id=$1 AND account_id=$2`, id, acct).Scan(&email); err != nil {
		return mapErr(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM participants WHERE id=$1 AND account_id=$2`, id, acct); err != nil {
		return conflictMsg(err, "This participant owns payment methods, has paid expenses or is the payer of an API key; reassign or remove those first")
	}
	if email != "" {
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE email=$1`, email); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
