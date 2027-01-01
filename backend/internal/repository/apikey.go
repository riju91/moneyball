package repository

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"moneyball/backend/internal/domain"
)

type APIKeyRepo struct{ pool *pgxpool.Pool }

func NewAPIKeyRepo(pool *pgxpool.Pool) *APIKeyRepo { return &APIKeyRepo{pool: pool} }

var _ domain.APIKeyRepository = (*APIKeyRepo)(nil)

func (r *APIKeyRepo) Create(ctx context.Context, name, prefix, keyHash, createdBy string) (*domain.APIKey, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	k := domain.APIKey{Name: name, Prefix: prefix, CreatedBy: createdBy}
	err = r.pool.QueryRow(ctx, `
INSERT INTO api_keys (account_id, name, prefix, key_hash, created_by) VALUES ($1,$2,$3,$4,$5)
RETURNING id, created_at`, acct, name, prefix, keyHash, createdBy).Scan(&k.ID, &k.CreatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return &k, nil
}

func (r *APIKeyRepo) List(ctx context.Context) ([]domain.APIKey, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
SELECT id, name, prefix, created_by, created_at, last_used_at
FROM api_keys WHERE account_id = $1 AND revoked_at IS NULL ORDER BY created_at DESC, id DESC`, acct)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.APIKey{}
	for rows.Next() {
		var k domain.APIKey
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.CreatedBy, &k.CreatedAt, &k.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (r *APIKeyRepo) Revoke(ctx context.Context, id int64) error {
	acct, err := accountOf(ctx)
	if err != nil {
		return err
	}
	// the row is deleted, not flagged: a revoked key leaves nothing behind. Drafts it sent keep existing
	// (their api_key_id is set to NULL by the foreign key).
	tag, err := r.pool.Exec(ctx, `DELETE FROM api_keys WHERE id = $1 AND account_id = $2`, id, acct)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *APIKeyRepo) CountActive(ctx context.Context) (int, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return 0, err
	}
	var n int
	err = r.pool.QueryRow(ctx, `SELECT count(*) FROM api_keys WHERE account_id = $1 AND revoked_at IS NULL`, acct).Scan(&n)
	return n, err
}

// FindActive is the one lookup that is not scoped to an account: a key identifies its account.
func (r *APIKeyRepo) FindActive(ctx context.Context, keyHash string) (*domain.APIKeyPrincipal, error) {
	var p domain.APIKeyPrincipal
	err := r.pool.QueryRow(ctx, `SELECT id, account_id, name FROM api_keys WHERE key_hash = $1 AND revoked_at IS NULL`, keyHash).
		Scan(&p.KeyID, &p.AccountID, &p.Name)
	if err != nil {
		return nil, mapErr(err)
	}
	// note the use, at most once a minute so a busy app does not write on every request
	_, _ = r.pool.Exec(ctx, `UPDATE api_keys SET last_used_at = now()
WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')`, p.KeyID)
	return &p, nil
}
