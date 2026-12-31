package repository

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"moneyball/backend/internal/domain"
)

type ParticipantRepo struct{ pool *pgxpool.Pool }

func NewParticipantRepo(pool *pgxpool.Pool) *ParticipantRepo { return &ParticipantRepo{pool: pool} }

var _ domain.ParticipantRepository = (*ParticipantRepo)(nil)

const selectParticipant = `SELECT id, name, created_at, updated_at FROM participants`

func (r *ParticipantRepo) List(ctx context.Context) ([]domain.Participant, error) {
	rows, err := r.pool.Query(ctx, selectParticipant+" ORDER BY lower(name), id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Participant{}
	for rows.Next() {
		var p domain.Participant
		if err := rows.Scan(&p.ID, &p.Name, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *ParticipantRepo) Get(ctx context.Context, id int64) (*domain.Participant, error) {
	var p domain.Participant
	err := r.pool.QueryRow(ctx, selectParticipant+" WHERE id=$1", id).Scan(&p.ID, &p.Name, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return &p, nil
}

const dupParticipant = "A participant with this name already exists"

func (r *ParticipantRepo) Create(ctx context.Context, name string) (*domain.Participant, error) {
	var id int64
	if err := r.pool.QueryRow(ctx, `INSERT INTO participants (name) VALUES ($1) RETURNING id`, name).Scan(&id); err != nil {
		return nil, conflictMsg(err, dupParticipant)
	}
	return r.Get(ctx, id)
}

func (r *ParticipantRepo) Update(ctx context.Context, id int64, name string) (*domain.Participant, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE participants SET name=$2, updated_at=now() WHERE id=$1`, id, name)
	if err != nil {
		return nil, conflictMsg(err, dupParticipant)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.ErrNotFound
	}
	return r.Get(ctx, id)
}

func (r *ParticipantRepo) Delete(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM participants WHERE id=$1`, id)
	if err != nil {
		return conflictMsg(err, "This participant owns payment methods or has paid expenses; reassign or remove those first")
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
