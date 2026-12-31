package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"moneyball/backend/internal/domain"
)

type ExpenseRepo struct{ pool *pgxpool.Pool }

func NewExpenseRepo(pool *pgxpool.Pool) *ExpenseRepo { return &ExpenseRepo{pool: pool} }

var _ domain.ExpenseRepository = (*ExpenseRepo)(nil)

const selectExpense = `
SELECT e.id, e.expense_date, e.amount_paise,
       c.id, c.name, c.color, c.type, s.id, s.name,
       e.description, e.created_at, e.updated_at, e.recurring_expense_id,
       pm.id, pm.type, pm.nickname, pm.bank_name, pm.last4, pb.id, pb.name
FROM expenses e
JOIN categories c    ON c.id = e.category_id
JOIN subcategories s ON s.id = e.subcategory_id
LEFT JOIN payment_methods pm ON pm.id = e.payment_method_id
LEFT JOIN participants pb    ON pb.id = e.paid_by_id`

// pmRefCols holds the nullable columns of a joined payment method and payer.
type pmRefCols struct {
	pmID                         *int64
	pmType, pmNick, pmBank, pmL4 *string
	payerID                      *int64
	payerName                    *string
}

func (c pmRefCols) refs() (pm, payer *domain.Ref) {
	if c.pmID != nil {
		deref := func(s *string) string {
			if s == nil {
				return ""
			}
			return *s
		}
		pm = &domain.Ref{ID: *c.pmID, Type: deref(c.pmType),
			Name: domain.PaymentMethodLabel(deref(c.pmType), deref(c.pmNick), deref(c.pmBank), deref(c.pmL4))}
	}
	if c.payerID != nil {
		payer = &domain.Ref{ID: *c.payerID, Name: *c.payerName}
	}
	return pm, payer
}

func scanExpense(row pgx.Row) (*domain.Expense, error) {
	var e domain.Expense
	var c pmRefCols
	err := row.Scan(&e.ID, &e.Date, &e.AmountPaise,
		&e.Category.ID, &e.Category.Name, &e.Category.Color, &e.Category.Type, &e.Subcategory.ID, &e.Subcategory.Name,
		&e.Description, &e.CreatedAt, &e.UpdatedAt, &e.RecurringExpenseID,
		&c.pmID, &c.pmType, &c.pmNick, &c.pmBank, &c.pmL4, &c.payerID, &c.payerName)
	if err != nil {
		return nil, err
	}
	e.PaymentMethod, e.PaidBy = c.refs()
	return &e, nil
}

func (r *ExpenseRepo) Create(ctx context.Context, in domain.ExpenseInput) (*domain.Expense, error) {
	var id int64
	err := r.pool.QueryRow(ctx, `
INSERT INTO expenses (expense_date, payment_method_id, paid_by_id, amount_paise, category_id, subcategory_id, description)
VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		in.Date, in.PaymentMethodID, in.PaidByID, in.AmountPaise, in.CategoryID, in.SubcategoryID, in.Description).Scan(&id)
	if err != nil {
		return nil, mapErr(err)
	}
	return r.Get(ctx, id)
}

func (r *ExpenseRepo) Get(ctx context.Context, id int64) (*domain.Expense, error) {
	e, err := scanExpense(r.pool.QueryRow(ctx, selectExpense+" WHERE e.id = $1", id))
	return e, mapErr(err)
}

func (r *ExpenseRepo) Update(ctx context.Context, id int64, in domain.ExpenseInput) (*domain.Expense, error) {
	tag, err := r.pool.Exec(ctx, `
UPDATE expenses SET expense_date=$2, payment_method_id=$3, paid_by_id=$4, amount_paise=$5,
       category_id=$6, subcategory_id=$7, description=$8, updated_at=now()
WHERE id=$1`,
		id, in.Date, in.PaymentMethodID, in.PaidByID, in.AmountPaise, in.CategoryID, in.SubcategoryID, in.Description)
	if err != nil {
		return nil, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.ErrNotFound
	}
	return r.Get(ctx, id)
}

func (r *ExpenseRepo) Delete(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM expenses WHERE id=$1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// buildWhere turns a filter into a WHERE clause and positional args.
func buildWhere(f domain.ExpenseFilter) (string, []any) {
	var conds []string
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	if f.CategoryType != "" {
		add("e.category_id IN (SELECT id FROM categories WHERE type = $%d)", f.CategoryType)
	}
	if f.CategoryID != nil {
		add("e.category_id = $%d", *f.CategoryID)
	}
	if f.SubcategoryID != nil {
		add("e.subcategory_id = $%d", *f.SubcategoryID)
	}
	if f.DateFrom != nil {
		add("e.expense_date >= $%d", *f.DateFrom)
	}
	if f.DateTo != nil {
		add("e.expense_date <= $%d", *f.DateTo)
	}
	if f.NoPaymentMethod {
		conds = append(conds, "e.payment_method_id IS NULL")
	} else if f.PaymentMethodID != nil {
		add("e.payment_method_id = $%d", *f.PaymentMethodID)
	}
	if f.PaidByID != nil {
		add("e.paid_by_id = $%d", *f.PaidByID)
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func orderBy(sort string) string {
	switch sort {
	case domain.SortDateAsc:
		return "e.expense_date ASC, e.id ASC"
	case domain.SortAmountDesc:
		return "e.amount_paise DESC, e.id DESC"
	case domain.SortAmountAsc:
		return "e.amount_paise ASC, e.id ASC"
	default:
		return "e.expense_date DESC, e.id DESC"
	}
}

func (r *ExpenseRepo) List(ctx context.Context, f domain.ExpenseFilter) (*domain.ExpensePage, error) {
	where, args := buildWhere(f)
	page := &domain.ExpensePage{Items: []domain.Expense{}}

	if err := r.pool.QueryRow(ctx,
		"SELECT COUNT(*), COALESCE(SUM(e.amount_paise),0) FROM expenses e"+where, args...,
	).Scan(&page.Total, &page.TotalAmountPaise); err != nil {
		return nil, err
	}

	q := fmt.Sprintf("%s%s ORDER BY %s LIMIT $%d OFFSET $%d",
		selectExpense, where, orderBy(f.Sort), len(args)+1, len(args)+2)
	args = append(args, f.PageSize, (f.Page-1)*f.PageSize)
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanExpense(rows)
		if err != nil {
			return nil, err
		}
		page.Items = append(page.Items, *e)
	}
	return page, rows.Err()
}

func (r *ExpenseRepo) Totals(ctx context.Context, f domain.ExpenseFilter) (domain.Totals, error) {
	where, args := buildWhere(f)
	rows, err := r.pool.Query(ctx, `
SELECT c.type, COALESCE(SUM(e.amount_paise), 0)
FROM expenses e JOIN categories c ON c.id = e.category_id`+where+` GROUP BY c.type`, args...)
	var t domain.Totals
	if err != nil {
		return t, err
	}
	defer rows.Close()
	for rows.Next() {
		var typ string
		var sum int64
		if err := rows.Scan(&typ, &sum); err != nil {
			return t, err
		}
		switch typ {
		case domain.TypeIncome:
			t.Income = sum
		case domain.TypeInvestment:
			t.Investment = sum
		default:
			t.Expense = sum
		}
	}
	return t, rows.Err()
}
