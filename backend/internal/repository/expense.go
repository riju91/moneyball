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
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	var id int64
	err = r.pool.QueryRow(ctx, `
INSERT INTO expenses (expense_date, payment_method_id, paid_by_id, amount_paise, category_id, subcategory_id, description, account_id)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`,
		in.Date, in.PaymentMethodID, in.PaidByID, in.AmountPaise, in.CategoryID, in.SubcategoryID, in.Description, acct).Scan(&id)
	if err != nil {
		return nil, mapErr(err)
	}
	return r.Get(ctx, id)
}

func (r *ExpenseRepo) Get(ctx context.Context, id int64) (*domain.Expense, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	e, err := scanExpense(r.pool.QueryRow(ctx, selectExpense+" WHERE e.id = $1 AND e.account_id = $2", id, acct))
	return e, mapErr(err)
}

func (r *ExpenseRepo) Update(ctx context.Context, id int64, in domain.ExpenseInput) (*domain.Expense, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	tag, err := r.pool.Exec(ctx, `
UPDATE expenses SET expense_date=$2, payment_method_id=$3, paid_by_id=$4, amount_paise=$5,
       category_id=$6, subcategory_id=$7, description=$8, updated_at=now()
WHERE id=$1 AND account_id=$9`,
		id, in.Date, in.PaymentMethodID, in.PaidByID, in.AmountPaise, in.CategoryID, in.SubcategoryID, in.Description, acct)
	if err != nil {
		return nil, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.ErrNotFound
	}
	return r.Get(ctx, id)
}

func (r *ExpenseRepo) Delete(ctx context.Context, id int64) error {
	acct, err := accountOf(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM expenses WHERE id=$1 AND account_id=$2`, id, acct)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// buildWhere turns a filter into a WHERE clause and positional args. The account condition
// comes first and is always present: no listing, total or export can leave its account.
func buildWhere(accountID int64, f domain.ExpenseFilter) (string, []any) {
	var conds []string
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	add("e.account_id = $%d", accountID)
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
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	where, args := buildWhere(acct, f)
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
	var t domain.Totals
	acct, err := accountOf(ctx)
	if err != nil {
		return t, err
	}
	where, args := buildWhere(acct, f)
	rows, err := r.pool.Query(ctx, `
SELECT c.type, COALESCE(SUM(e.amount_paise), 0)
FROM expenses e JOIN categories c ON c.id = e.category_id`+where+` GROUP BY c.type`, args...)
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

// Analytics aggregates the filtered entries. The breakdowns are limited to one category type
// (the filter's, else EXPENSE) so the slices add up to something meaningful; the monthly
// trend keeps all types.
func (r *ExpenseRepo) Analytics(ctx context.Context, f domain.ExpenseFilter) (*domain.Analytics, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	a := &domain.Analytics{BreakdownType: f.CategoryType, ByCategory: []domain.BreakdownItem{},
		ByPaymentMethod: []domain.BreakdownItem{}, ByPaidBy: []domain.BreakdownItem{}, Monthly: []domain.MonthTotals{}}
	if a.BreakdownType == "" {
		a.BreakdownType = domain.TypeExpense
	}
	bf := f
	bf.CategoryType = a.BreakdownType
	bw, bargs := buildWhere(acct, bf)
	const from = " FROM expenses e JOIN categories c ON c.id = e.category_id"

	rows, err := r.pool.Query(ctx, `SELECT c.id, c.name, c.color, SUM(e.amount_paise), COUNT(*)`+from+bw+
		` GROUP BY c.id, c.name, c.color ORDER BY 4 DESC, c.name`, bargs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var it domain.BreakdownItem
		var id int64
		if err := rows.Scan(&id, &it.Name, &it.Color, &it.Amount, &it.Count); err != nil {
			rows.Close()
			return nil, err
		}
		it.ID = &id
		a.ByCategory = append(a.ByCategory, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = r.pool.Query(ctx, `SELECT pm.id, pm.type, pm.nickname, pm.bank_name, pm.last4, SUM(e.amount_paise), COUNT(*)`+from+
		` LEFT JOIN payment_methods pm ON pm.id = e.payment_method_id`+bw+
		` GROUP BY pm.id, pm.type, pm.nickname, pm.bank_name, pm.last4 ORDER BY 6 DESC, 1`, bargs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var it domain.BreakdownItem
		var c pmRefCols
		if err := rows.Scan(&c.pmID, &c.pmType, &c.pmNick, &c.pmBank, &c.pmL4, &it.Amount, &it.Count); err != nil {
			rows.Close()
			return nil, err
		}
		it.ID = c.pmID
		if pm, _ := c.refs(); pm != nil {
			it.Name = pm.Name
		}
		a.ByPaymentMethod = append(a.ByPaymentMethod, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = r.pool.Query(ctx, `SELECT p.id, p.name, SUM(e.amount_paise), COUNT(*)`+from+
		` LEFT JOIN participants p ON p.id = e.paid_by_id`+bw+` GROUP BY p.id, p.name ORDER BY 3 DESC, 1`, bargs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var it domain.BreakdownItem
		var name *string
		if err := rows.Scan(&it.ID, &name, &it.Amount, &it.Count); err != nil {
			rows.Close()
			return nil, err
		}
		if name != nil {
			it.Name = *name
		}
		a.ByPaidBy = append(a.ByPaidBy, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	w, args := buildWhere(acct, f)
	rows, err = r.pool.Query(ctx, `SELECT to_char(e.expense_date, 'YYYY-MM'), c.type, SUM(e.amount_paise)`+from+w+
		` GROUP BY 1, 2 ORDER BY 1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var month, typ string
		var sum int64
		if err := rows.Scan(&month, &typ, &sum); err != nil {
			return nil, err
		}
		if n := len(a.Monthly); n == 0 || a.Monthly[n-1].Month != month {
			a.Monthly = append(a.Monthly, domain.MonthTotals{Month: month})
		}
		m := &a.Monthly[len(a.Monthly)-1]
		switch typ {
		case domain.TypeIncome:
			m.Income = sum
		case domain.TypeInvestment:
			m.Investment = sum
		default:
			m.Expense = sum
		}
	}
	return a, rows.Err()
}

// SpendByPeriod sums the filtered entries per category, subcategory and period start. The
// unit comes from a fixed list, never from the caller, and the period is the first day of the
// day, ISO week (Monday) or month.
func (r *ExpenseRepo) SpendByPeriod(ctx context.Context, f domain.ExpenseFilter, g domain.Granularity) ([]domain.PeriodSpend, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	var unit string
	switch g {
	case domain.GranularityDay, domain.GranularityWeek, domain.GranularityMonth:
		unit = string(g)
	default:
		return nil, fmt.Errorf("unsupported granularity %q", g)
	}
	w, args := buildWhere(acct, f)
	rows, err := r.pool.Query(ctx, `SELECT c.id, c.name, c.color, s.id, s.name,
		date_trunc('`+unit+`', e.expense_date::timestamp)::date, SUM(e.amount_paise)
		FROM expenses e JOIN categories c ON c.id = e.category_id JOIN subcategories s ON s.id = e.subcategory_id`+w+`
		GROUP BY c.id, c.name, c.color, s.id, s.name, 6 ORDER BY 6, c.id, s.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.PeriodSpend{}
	for rows.Next() {
		var p domain.PeriodSpend
		if err := rows.Scan(&p.CategoryID, &p.CategoryName, &p.CategoryColor, &p.SubcategoryID, &p.SubcategoryName, &p.Period, &p.Amount); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
