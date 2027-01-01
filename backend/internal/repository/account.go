package repository

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"moneyball/backend/internal/domain"
)

type AccountRepo struct{ pool *pgxpool.Pool }

func NewAccountRepo(pool *pgxpool.Pool) *AccountRepo { return &AccountRepo{pool: pool} }

var _ domain.AccountRepository = (*AccountRepo)(nil)

const selectAccount = `
SELECT a.id, a.name, (SELECT count(*) FROM participants p WHERE p.account_id = a.id), a.created_at, a.updated_at
FROM accounts a`

const dupAccount = "An account with this name already exists"

func (r *AccountRepo) List(ctx context.Context) ([]domain.Account, error) {
	rows, err := r.pool.Query(ctx, selectAccount+" ORDER BY lower(a.name), a.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Account{}
	for rows.Next() {
		var a domain.Account
		if err := rows.Scan(&a.ID, &a.Name, &a.ParticipantCount, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *AccountRepo) Get(ctx context.Context, id int64) (*domain.Account, error) {
	var a domain.Account
	err := r.pool.QueryRow(ctx, selectAccount+" WHERE a.id=$1", id).
		Scan(&a.ID, &a.Name, &a.ParticipantCount, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return &a, nil
}

func (r *AccountRepo) Create(ctx context.Context, name string) (*domain.Account, error) {
	var id int64
	if err := r.pool.QueryRow(ctx, `INSERT INTO accounts (name) VALUES ($1) RETURNING id`, name).Scan(&id); err != nil {
		return nil, conflictMsg(err, dupAccount)
	}
	return r.Get(ctx, id)
}

func (r *AccountRepo) Update(ctx context.Context, id int64, name string) (*domain.Account, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE accounts SET name=$2, updated_at=now() WHERE id=$1`, id, name)
	if err != nil {
		return nil, conflictMsg(err, dupAccount)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.ErrNotFound
	}
	return r.Get(ctx, id)
}

// Delete removes the account and all of its data in one transaction. The foreign keys are
// RESTRICT on purpose, so the rows are removed explicitly, children first.
func (r *AccountRepo) Delete(ctx context.Context, id int64) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// lock the account row so nothing is added to it while it is being removed
	var locked int64
	if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE id=$1 FOR UPDATE`, id).Scan(&locked); err != nil {
		return mapErr(err)
	}
	steps := []string{
		// people in this account can no longer sign in
		`DELETE FROM sessions WHERE email IN (SELECT email FROM participants WHERE account_id=$1 AND email IS NOT NULL)`,
		`DELETE FROM draft_expenses WHERE account_id=$1`,
		`DELETE FROM api_keys WHERE account_id=$1`,
		`DELETE FROM expenses WHERE account_id=$1`,
		`DELETE FROM recurring_expenses WHERE account_id=$1`,
		`DELETE FROM payment_methods WHERE account_id=$1`,
		`DELETE FROM subcategories WHERE account_id=$1`,
		`DELETE FROM categories WHERE account_id=$1`,
		`DELETE FROM participants WHERE account_id=$1`,
		`DELETE FROM accounts WHERE id=$1`,
	}
	for _, q := range steps {
		if _, err := tx.Exec(ctx, q, id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
