package repository

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"moneyball/backend/internal/domain"
)

type SessionRepo struct{ pool *pgxpool.Pool }

func NewSessionRepo(pool *pgxpool.Pool) *SessionRepo { return &SessionRepo{pool: pool} }

var _ domain.SessionRepository = (*SessionRepo)(nil)

func (r *SessionRepo) Create(ctx context.Context, tokenHash, email, name string, accountID *int64, expires time.Time) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO sessions (token_hash, email, name, account_id, expires_at) VALUES ($1,$2,$3,$4,$5)`,
		tokenHash, email, name, accountID, expires)
	return err
}

// Get loads a live session together with the participant its email belongs to.
func (r *SessionRepo) Get(ctx context.Context, tokenHash string) (*domain.Session, error) {
	var s domain.Session
	var pid, pacct *int64
	var pname *string
	err := r.pool.QueryRow(ctx, `
SELECT s.email, s.name, s.account_id, s.expires_at, p.id, p.name, p.account_id
FROM sessions s
LEFT JOIN participants p ON p.email = s.email
WHERE s.token_hash = $1 AND s.expires_at > now()`, tokenHash).
		Scan(&s.Email, &s.Name, &s.AccountID, &s.ExpiresAt, &pid, &pname, &pacct)
	if err != nil {
		return nil, mapErr(err)
	}
	if pid != nil {
		s.Participant = &domain.ParticipantLink{ID: *pid, Name: *pname, AccountID: *pacct}
	}
	return &s, nil
}

func (r *SessionRepo) SetAccount(ctx context.Context, tokenHash string, accountID int64) error {
	tag, err := r.pool.Exec(ctx, `UPDATE sessions SET account_id=$2 WHERE token_hash=$1`, tokenHash, accountID)
	if err != nil {
		return mapErr(err) // unknown account -> foreign key violation
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *SessionRepo) Delete(ctx context.Context, tokenHash string) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash=$1`, tokenHash)
	return err
}

func (r *SessionRepo) DeleteByEmail(ctx context.Context, email string) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM sessions WHERE email=$1`, email)
	return err
}

func (r *SessionRepo) DeleteExpired(ctx context.Context) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`)
	return err
}

func (r *SessionRepo) FindParticipant(ctx context.Context, email string) (*domain.ParticipantLink, error) {
	var l domain.ParticipantLink
	err := r.pool.QueryRow(ctx, `SELECT id, name, account_id FROM participants WHERE email=$1`, email).
		Scan(&l.ID, &l.Name, &l.AccountID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &l, nil
}
