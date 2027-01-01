package repository

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"moneyball/backend/internal/domain"
)

type CategoryRuleRepo struct{ pool *pgxpool.Pool }

func NewCategoryRuleRepo(pool *pgxpool.Pool) *CategoryRuleRepo { return &CategoryRuleRepo{pool: pool} }

var _ domain.CategoryRuleRepository = (*CategoryRuleRepo)(nil)

const ruleSelect = `
SELECT r.id, r.position, r.keywords, r.category_id, c.name, c.type, r.subcategory_id, COALESCE(s.name, ''), r.merchant, r.anywhere
FROM category_rules r
JOIN categories c ON c.id = r.category_id AND c.account_id = r.account_id
LEFT JOIN subcategories s ON s.id = r.subcategory_id AND s.category_id = r.category_id`

func scanRule(row pgx.Row) (*domain.CategoryRule, error) {
	var r domain.CategoryRule
	if err := row.Scan(&r.ID, &r.Position, &r.Keywords, &r.CategoryID, &r.CategoryName, &r.CategoryType,
		&r.SubcategoryID, &r.SubcategoryName, &r.Merchant, &r.Anywhere); err != nil {
		return nil, err
	}
	return &r, nil
}

func (r *CategoryRuleRepo) List(ctx context.Context) ([]domain.CategoryRule, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, ruleSelect+` WHERE r.account_id = $1 ORDER BY r.position, r.id`, acct)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.CategoryRule{}
	for rows.Next() {
		rule, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rule)
	}
	return out, rows.Err()
}

func (r *CategoryRuleRepo) Get(ctx context.Context, id int64) (*domain.CategoryRule, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	rule, err := scanRule(r.pool.QueryRow(ctx, ruleSelect+` WHERE r.id = $1 AND r.account_id = $2`, id, acct))
	if err != nil {
		return nil, mapErr(err)
	}
	return rule, nil
}

func (r *CategoryRuleRepo) Create(ctx context.Context, in domain.CategoryRuleInput) (*domain.CategoryRule, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	var id int64
	err = r.pool.QueryRow(ctx, `
INSERT INTO category_rules (account_id, position, keywords, category_id, subcategory_id, merchant, anywhere)
VALUES ($1, COALESCE((SELECT max(position) FROM category_rules WHERE account_id = $1), 0) + 1, $2, $3, $4, $5, $6)
RETURNING id`, acct, in.Keywords, in.CategoryID, in.SubcategoryID, in.Merchant, in.Anywhere).Scan(&id)
	if err != nil {
		return nil, mapErr(err)
	}
	return r.Get(ctx, id)
}

func (r *CategoryRuleRepo) Update(ctx context.Context, id int64, in domain.CategoryRuleInput) (*domain.CategoryRule, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	tag, err := r.pool.Exec(ctx, `
UPDATE category_rules SET keywords = $3, category_id = $4, subcategory_id = $5, merchant = $6, anywhere = $7, updated_at = now()
WHERE id = $1 AND account_id = $2`, id, acct, in.Keywords, in.CategoryID, in.SubcategoryID, in.Merchant, in.Anywhere)
	if err != nil {
		return nil, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.ErrNotFound
	}
	return r.Get(ctx, id)
}

func (r *CategoryRuleRepo) Delete(ctx context.Context, id int64) error {
	acct, err := accountOf(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM category_rules WHERE id = $1 AND account_id = $2`, id, acct)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *CategoryRuleRepo) Count(ctx context.Context) (int, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return 0, err
	}
	var n int
	err = r.pool.QueryRow(ctx, `SELECT count(*) FROM category_rules WHERE account_id = $1`, acct).Scan(&n)
	return n, err
}

func (r *CategoryRuleRepo) Reorder(ctx context.Context, ids []int64) error {
	acct, err := accountOf(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// lock the account's rules so two reorders cannot interleave, then require the exact set
	rows, err := tx.Query(ctx, `SELECT id FROM category_rules WHERE account_id = $1 ORDER BY id FOR UPDATE`, acct)
	if err != nil {
		return err
	}
	var have []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		have = append(have, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	want := slices.Clone(ids)
	slices.Sort(want)
	if !slices.Equal(have, want) {
		return &domain.ConflictError{Msg: "the rules changed since you loaded them: reload the page and try again"}
	}
	for i, id := range ids {
		if _, err := tx.Exec(ctx, `UPDATE category_rules SET position = $3 WHERE id = $1 AND account_id = $2`, id, acct, i+1); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
