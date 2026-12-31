package repository

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"moneyball/backend/internal/domain"
)

type RecurringRepo struct{ pool *pgxpool.Pool }

func NewRecurringRepo(pool *pgxpool.Pool) *RecurringRepo { return &RecurringRepo{pool: pool} }

var _ domain.RecurringRepository = (*RecurringRepo)(nil)

func (r *RecurringRepo) Create(ctx context.Context, in domain.RecurringInput, dates []time.Time) (*domain.RecurringExpense, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var id int64
	err = tx.QueryRow(ctx, `
INSERT INTO recurring_expenses (frequency, start_date, occurrences, payment_method_id, paid_by_id, amount_paise, category_id, subcategory_id, description)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		in.Frequency, in.Date, len(dates), in.PaymentMethodID, in.PaidByID, in.AmountPaise, in.CategoryID, in.SubcategoryID, in.Description).Scan(&id)
	if err != nil {
		return nil, mapErr(err)
	}
	batch := &pgx.Batch{}
	for _, d := range dates {
		batch.Queue(`
INSERT INTO expenses (expense_date, payment_method_id, paid_by_id, amount_paise, category_id, subcategory_id, description, recurring_expense_id)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			d, in.PaymentMethodID, in.PaidByID, in.AmountPaise, in.CategoryID, in.SubcategoryID, in.Description, id)
	}
	br := tx.SendBatch(ctx, batch)
	for range dates {
		if _, err := br.Exec(); err != nil {
			br.Close()
			return nil, mapErr(err)
		}
	}
	if err := br.Close(); err != nil {
		return nil, mapErr(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.Get(ctx, id)
}

func (r *RecurringRepo) Get(ctx context.Context, id int64) (*domain.RecurringExpense, error) {
	var re domain.RecurringExpense
	var refs pmRefCols
	err := r.pool.QueryRow(ctx, `
SELECT r.id, r.frequency, r.start_date, r.occurrences, r.amount_paise,
       c.id, c.name, c.color, c.type, s.id, s.name, r.description, r.created_at, r.updated_at,
       pm.id, pm.type, pm.nickname, pm.bank_name, pm.last4, pb.id, pb.name
FROM recurring_expenses r
JOIN categories c ON c.id = r.category_id
JOIN subcategories s ON s.id = r.subcategory_id
LEFT JOIN payment_methods pm ON pm.id = r.payment_method_id
LEFT JOIN participants pb    ON pb.id = r.paid_by_id
WHERE r.id = $1`, id).Scan(&re.ID, &re.Frequency, &re.StartDate, &re.Occurrences, &re.AmountPaise,
		&re.Category.ID, &re.Category.Name, &re.Category.Color, &re.Category.Type, &re.Subcategory.ID, &re.Subcategory.Name,
		&re.Description, &re.CreatedAt, &re.UpdatedAt,
		&refs.pmID, &refs.pmType, &refs.pmNick, &refs.pmBank, &refs.pmL4, &refs.payerID, &refs.payerName)
	if err != nil {
		return nil, mapErr(err)
	}
	re.PaymentMethod, re.PaidBy = refs.refs()
	rows, err := r.pool.Query(ctx, selectExpense+" WHERE e.recurring_expense_id = $1 ORDER BY e.expense_date, e.id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	re.Expenses = []domain.Expense{}
	for rows.Next() {
		e, err := scanExpense(rows)
		if err != nil {
			return nil, err
		}
		re.Expenses = append(re.Expenses, *e)
	}
	return &re, rows.Err()
}

func (r *RecurringRepo) Update(ctx context.Context, id int64, in domain.RecurringUpdate, plan domain.ResizePlan) (*domain.RecurringExpense, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// occurrences = COALESCE(new, existing): $8 is NULL when the length is unchanged
	var newOcc *int
	if plan.Occurrences > 0 {
		newOcc = &plan.Occurrences
	}
	tag, err := tx.Exec(ctx, `
UPDATE recurring_expenses SET payment_method_id=$2, paid_by_id=$3, amount_paise=$4, category_id=$5, subcategory_id=$6,
       description=$7, occurrences=COALESCE($8, occurrences), updated_at=now() WHERE id=$1`,
		id, in.PaymentMethodID, in.PaidByID, in.AmountPaise, in.CategoryID, in.SubcategoryID, in.Description, newOcc)
	if err != nil {
		return nil, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.ErrNotFound
	}
	if _, err := tx.Exec(ctx, `
UPDATE expenses SET payment_method_id=$2, paid_by_id=$3, amount_paise=$4, category_id=$5, subcategory_id=$6,
       description=$7, updated_at=now() WHERE recurring_expense_id=$1`,
		id, in.PaymentMethodID, in.PaidByID, in.AmountPaise, in.CategoryID, in.SubcategoryID, in.Description); err != nil {
		return nil, mapErr(err)
	}
	if plan.DeleteAfter != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM expenses WHERE recurring_expense_id=$1 AND expense_date > $2`,
			id, *plan.DeleteAfter); err != nil {
			return nil, err
		}
	}
	for _, d := range plan.AddDates {
		if _, err := tx.Exec(ctx, `
INSERT INTO expenses (expense_date, payment_method_id, paid_by_id, amount_paise, category_id, subcategory_id, description, recurring_expense_id)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			d, in.PaymentMethodID, in.PaidByID, in.AmountPaise, in.CategoryID, in.SubcategoryID, in.Description, id); err != nil {
			return nil, mapErr(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.Get(ctx, id)
}

func (r *RecurringRepo) Delete(ctx context.Context, id int64) error {
	// expenses are removed by ON DELETE CASCADE
	tag, err := r.pool.Exec(ctx, `DELETE FROM recurring_expenses WHERE id=$1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
