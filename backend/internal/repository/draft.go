package repository

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"moneyball/backend/internal/domain"
)

type DraftRepo struct{ pool *pgxpool.Pool }

func NewDraftRepo(pool *pgxpool.Pool) *DraftRepo { return &DraftRepo{pool: pool} }

var _ domain.DraftRepository = (*DraftRepo)(nil)

const selectDraft = `
SELECT d.id, d.expense_date, d.amount_paise, d.description, d.source, COALESCE(d.external_id, ''),
       d.hint_category, d.hint_subcategory, d.hint_payment_method, d.hint_paid_by,
       d.status, d.expense_id, d.api_key_id, d.created_at, d.updated_at,
       c.id, c.name, c.color, c.type, s.id, s.name,
       pm.id, pm.type, pm.nickname, pm.bank_name, pm.last4, pb.id, pb.name
FROM draft_expenses d
LEFT JOIN categories c        ON c.id = d.category_id
LEFT JOIN subcategories s     ON s.id = d.subcategory_id
LEFT JOIN payment_methods pm  ON pm.id = d.payment_method_id
LEFT JOIN participants pb     ON pb.id = d.paid_by_id`

func scanDraft(row pgx.Row) (*domain.Draft, error) {
	var d domain.Draft
	var pmc pmRefCols
	var catID, subID *int64
	var catName, catColor, catType, subName *string
	err := row.Scan(&d.ID, &d.Date, &d.AmountPaise, &d.Description, &d.Source, &d.ExternalID,
		&d.Hints.Category, &d.Hints.Subcategory, &d.Hints.PaymentMethod, &d.Hints.PaidBy,
		&d.Status, &d.ExpenseID, &d.APIKeyID, &d.CreatedAt, &d.UpdatedAt,
		&catID, &catName, &catColor, &catType, &subID, &subName,
		&pmc.pmID, &pmc.pmType, &pmc.pmNick, &pmc.pmBank, &pmc.pmL4, &pmc.payerID, &pmc.payerName)
	if err != nil {
		return nil, err
	}
	if catID != nil {
		d.Category = &domain.Ref{ID: *catID, Name: *catName, Color: *catColor, Type: *catType}
	}
	if subID != nil {
		d.Subcategory = &domain.Ref{ID: *subID, Name: *subName}
	}
	d.PaymentMethod, d.PaidBy = pmc.refs()
	return &d, nil
}

func (r *DraftRepo) Create(ctx context.Context, in domain.DraftInput) (*domain.Draft, bool, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, false, err
	}
	var ext *string
	if in.ExternalID != "" {
		ext = &in.ExternalID
	}
	var id int64
	err = r.pool.QueryRow(ctx, `
INSERT INTO draft_expenses (account_id, expense_date, amount_paise, category_id, subcategory_id, payment_method_id,
    paid_by_id, description, source, external_id, hint_category, hint_subcategory, hint_payment_method, hint_paid_by, api_key_id)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
ON CONFLICT (account_id, source, external_id) WHERE external_id IS NOT NULL DO NOTHING
RETURNING id`,
		acct, in.Date, in.AmountPaise, in.CategoryID, in.SubcategoryID, in.PaymentMethodID, in.PaidByID,
		in.Description, in.Source, ext, in.Hints.Category, in.Hints.Subcategory, in.Hints.PaymentMethod, in.Hints.PaidBy,
		in.APIKeyID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		// the app already sent this one: hand back what is there, whatever became of it
		d, err := scanDraft(r.pool.QueryRow(ctx,
			selectDraft+" WHERE d.account_id = $1 AND d.source = $2 AND d.external_id = $3", acct, in.Source, in.ExternalID))
		return d, false, mapErr(err)
	}
	if err != nil {
		return nil, false, mapErr(err)
	}
	d, err := r.Get(ctx, id)
	return d, true, err
}

func (r *DraftRepo) Get(ctx context.Context, id int64) (*domain.Draft, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	d, err := scanDraft(r.pool.QueryRow(ctx, selectDraft+" WHERE d.id = $1 AND d.account_id = $2", id, acct))
	return d, mapErr(err)
}

func (r *DraftRepo) List(ctx context.Context, page, pageSize int) (*domain.DraftPage, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	out := &domain.DraftPage{Items: []domain.Draft{}}
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM draft_expenses WHERE account_id = $1 AND status = 'PENDING'`, acct).Scan(&out.Total); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, selectDraft+`
WHERE d.account_id = $1 AND d.status = 'PENDING'
ORDER BY d.expense_date DESC, d.id DESC LIMIT $2 OFFSET $3`, acct, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		d, err := scanDraft(rows)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, *d)
	}
	return out, rows.Err()
}

func (r *DraftRepo) CountPending(ctx context.Context) (int, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return 0, err
	}
	var n int
	err = r.pool.QueryRow(ctx, `SELECT count(*) FROM draft_expenses WHERE account_id = $1 AND status = 'PENDING'`, acct).Scan(&n)
	return n, err
}

func (r *DraftRepo) Update(ctx context.Context, id int64, in domain.DraftEdit) (*domain.Draft, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	// a hint is dropped once the reviewer has chosen what it was about
	tag, err := r.pool.Exec(ctx, `
UPDATE draft_expenses SET expense_date=$3, amount_paise=$4, category_id=$5, subcategory_id=$6,
       payment_method_id=$7, paid_by_id=$8, description=$9,
       hint_category        = CASE WHEN $5::bigint IS NOT NULL THEN '' ELSE hint_category END,
       hint_subcategory     = CASE WHEN $6::bigint IS NOT NULL THEN '' ELSE hint_subcategory END,
       hint_payment_method  = CASE WHEN $7::bigint IS NOT NULL THEN '' ELSE hint_payment_method END,
       hint_paid_by         = CASE WHEN $8::bigint IS NOT NULL THEN '' ELSE hint_paid_by END,
       updated_at = now()
WHERE id = $1 AND account_id = $2 AND status = 'PENDING'`,
		id, acct, in.Date, in.AmountPaise, in.CategoryID, in.SubcategoryID, in.PaymentMethodID, in.PaidByID, in.Description)
	if err != nil {
		return nil, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.ErrNotFound
	}
	return r.Get(ctx, id)
}

// tombstone is what remains of a reviewed draft: no links and no text, only the identity
// (source + external id) that keeps a retry from bringing it back.
const tombstone = `category_id = NULL, subcategory_id = NULL, payment_method_id = NULL, paid_by_id = NULL,
       description = '', hint_category = '', hint_subcategory = '', hint_payment_method = '', hint_paid_by = '',
       reviewed_at = now(), updated_at = now()`

func (r *DraftRepo) Discard(ctx context.Context, id int64) error {
	acct, err := accountOf(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `UPDATE draft_expenses SET status = 'DISCARDED', `+tombstone+`
WHERE id = $1 AND account_id = $2 AND status = 'PENDING'`, id, acct)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *DraftRepo) Approve(ctx context.Context, id int64) (int64, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return 0, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// lock the draft, so two clicks (or two tabs) cannot approve it twice
	var (
		date                time.Time
		amount              int64
		cat, sub, pm, payer *int64
		description         string
	)
	err = tx.QueryRow(ctx, `
SELECT expense_date, amount_paise, category_id, subcategory_id, payment_method_id, paid_by_id, description
FROM draft_expenses WHERE id = $1 AND account_id = $2 AND status = 'PENDING' FOR UPDATE`, id, acct).
		Scan(&date, &amount, &cat, &sub, &pm, &payer, &description)
	if err != nil {
		return 0, mapErr(err)
	}
	ve := domain.NewValidationError()
	if cat == nil {
		ve.Add("categoryId", "choose a category before adding this to your expenses")
	}
	if sub == nil {
		ve.Add("subcategoryId", "choose a subcategory before adding this to your expenses")
	}
	if pm != nil {
		var active bool
		if err := tx.QueryRow(ctx, `SELECT is_active FROM payment_methods WHERE id = $1 AND account_id = $2`, *pm, acct).Scan(&active); err != nil {
			return 0, mapErr(err)
		}
		if !active {
			ve.Add("paymentMethodId", "this payment method is inactive; choose another before adding this to your expenses")
		}
	}
	if ve.HasErrors() {
		return 0, ve
	}
	var expenseID int64
	if err := tx.QueryRow(ctx, `
INSERT INTO expenses (expense_date, payment_method_id, paid_by_id, amount_paise, category_id, subcategory_id, description, account_id)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`,
		date, pm, payer, amount, *cat, *sub, description, acct).Scan(&expenseID); err != nil {
		return 0, mapErr(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE draft_expenses SET status = 'APPROVED', expense_id = $3, `+tombstone+`
WHERE id = $1 AND account_id = $2`, id, acct, expenseID); err != nil {
		return 0, mapErr(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return expenseID, nil
}
