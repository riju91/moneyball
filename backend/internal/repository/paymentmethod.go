package repository

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"moneyball/backend/internal/domain"
)

type PaymentMethodRepo struct{ pool *pgxpool.Pool }

func NewPaymentMethodRepo(pool *pgxpool.Pool) *PaymentMethodRepo {
	return &PaymentMethodRepo{pool: pool}
}

var _ domain.PaymentMethodRepository = (*PaymentMethodRepo)(nil)

const selectPaymentMethod = `
SELECT pm.id, pm.type, COALESCE(pm.bank_name,''), COALESCE(pm.last4,''), COALESCE(pm.nickname,''),
       p.id, p.name, pm.expiry_date, pm.is_active, pm.created_at, pm.updated_at
FROM payment_methods pm
LEFT JOIN participants p ON p.id = pm.belongs_to`

func scanPaymentMethod(row pgx.Row) (*domain.PaymentMethod, error) {
	var m domain.PaymentMethod
	var ownerID *int64
	var ownerName *string
	var expiry *time.Time
	if err := row.Scan(&m.ID, &m.Type, &m.BankName, &m.Last4, &m.Nickname,
		&ownerID, &ownerName, &expiry, &m.IsActive, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return nil, err
	}
	if ownerID != nil {
		m.BelongsTo = &domain.Ref{ID: *ownerID, Name: *ownerName}
	}
	m.ExpiryDate = expiry
	return &m, nil
}

func (r *PaymentMethodRepo) List(ctx context.Context, activeOnly bool) ([]domain.PaymentMethod, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	q := selectPaymentMethod + " WHERE pm.account_id = $1"
	if activeOnly {
		q += " AND pm.is_active"
	}
	rows, err := r.pool.Query(ctx, q+" ORDER BY pm.is_active DESC, pm.id", acct)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.PaymentMethod{}
	for rows.Next() {
		m, err := scanPaymentMethod(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

func (r *PaymentMethodRepo) Get(ctx context.Context, id int64) (*domain.PaymentMethod, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	m, err := scanPaymentMethod(r.pool.QueryRow(ctx, selectPaymentMethod+" WHERE pm.id=$1 AND pm.account_id=$2", id, acct))
	return m, mapErr(err)
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (r *PaymentMethodRepo) Create(ctx context.Context, in domain.PaymentMethodInput) (*domain.PaymentMethod, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	var id int64
	err = r.pool.QueryRow(ctx, `
INSERT INTO payment_methods (account_id, type, bank_name, last4, nickname, belongs_to, expiry_date, is_active)
VALUES ($8,$1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		in.Type, nullIfEmpty(in.BankName), nullIfEmpty(in.Last4), nullIfEmpty(in.Nickname),
		in.BelongsToID, in.ExpiryDate, in.IsActive, acct).Scan(&id)
	if err != nil {
		return nil, mapErr(err)
	}
	return r.Get(ctx, id)
}

func (r *PaymentMethodRepo) Update(ctx context.Context, id int64, in domain.PaymentMethodInput) (*domain.PaymentMethod, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	tag, err := r.pool.Exec(ctx, `
UPDATE payment_methods SET type=$2, bank_name=$3, last4=$4, nickname=$5, belongs_to=$6,
       expiry_date=$7, is_active=$8, updated_at=now() WHERE id=$1 AND account_id=$9`,
		id, in.Type, nullIfEmpty(in.BankName), nullIfEmpty(in.Last4), nullIfEmpty(in.Nickname),
		in.BelongsToID, in.ExpiryDate, in.IsActive, acct)
	if err != nil {
		return nil, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.ErrNotFound
	}
	return r.Get(ctx, id)
}

func (r *PaymentMethodRepo) Delete(ctx context.Context, id int64) error {
	acct, err := accountOf(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM payment_methods WHERE id=$1 AND account_id=$2`, id, acct)
	if err != nil {
		return conflictMsg(err, "This payment method is used by existing expenses; mark it inactive instead")
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
