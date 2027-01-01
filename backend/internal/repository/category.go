package repository

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"moneyball/backend/internal/domain"
)

type CategoryRepo struct{ pool *pgxpool.Pool }

func NewCategoryRepo(pool *pgxpool.Pool) *CategoryRepo { return &CategoryRepo{pool: pool} }

var _ domain.CategoryRepository = (*CategoryRepo)(nil)

func (r *CategoryRepo) List(ctx context.Context) ([]domain.Category, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT id, name, color, type FROM categories WHERE account_id=$1 ORDER BY name`, acct)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cats := []domain.Category{}
	idx := map[int64]int{}
	for rows.Next() {
		c := domain.Category{Subcategories: []domain.Subcategory{}}
		if err := rows.Scan(&c.ID, &c.Name, &c.Color, &c.Type); err != nil {
			return nil, err
		}
		idx[c.ID] = len(cats)
		cats = append(cats, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	srows, err := r.pool.Query(ctx, `SELECT id, category_id, name FROM subcategories WHERE account_id=$1 ORDER BY name`, acct)
	if err != nil {
		return nil, err
	}
	defer srows.Close()
	for srows.Next() {
		var s domain.Subcategory
		if err := srows.Scan(&s.ID, &s.CategoryID, &s.Name); err != nil {
			return nil, err
		}
		if i, ok := idx[s.CategoryID]; ok {
			cats[i].Subcategories = append(cats[i].Subcategories, s)
		}
	}
	return cats, srows.Err()
}

func (r *CategoryRepo) GetCategory(ctx context.Context, id int64) (*domain.Category, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	c := domain.Category{Subcategories: []domain.Subcategory{}}
	if err := r.pool.QueryRow(ctx, `SELECT id, name, color, type FROM categories WHERE id=$1 AND account_id=$2`, id, acct).
		Scan(&c.ID, &c.Name, &c.Color, &c.Type); err != nil {
		return nil, mapErr(err)
	}
	rows, err := r.pool.Query(ctx, `SELECT id, category_id, name FROM subcategories WHERE category_id=$1 AND account_id=$2 ORDER BY name`, id, acct)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s domain.Subcategory
		if err := rows.Scan(&s.ID, &s.CategoryID, &s.Name); err != nil {
			return nil, err
		}
		c.Subcategories = append(c.Subcategories, s)
	}
	return &c, rows.Err()
}

func (r *CategoryRepo) CreateCategory(ctx context.Context, name, color, typ string) (*domain.Category, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	var id int64
	if err := r.pool.QueryRow(ctx, `INSERT INTO categories (account_id, name, color, type) VALUES ($1,$2,$3,$4) RETURNING id`,
		acct, name, color, typ).Scan(&id); err != nil {
		return nil, mapErr(err)
	}
	return r.GetCategory(ctx, id)
}

func (r *CategoryRepo) UpdateCategory(ctx context.Context, id int64, name, color, typ string) (*domain.Category, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	tag, err := r.pool.Exec(ctx, `UPDATE categories SET name=$3, color=$4, type=$5 WHERE id=$1 AND account_id=$2`, id, acct, name, color, typ)
	if err != nil {
		return nil, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.ErrNotFound
	}
	return r.GetCategory(ctx, id)
}

func (r *CategoryRepo) DeleteCategory(ctx context.Context, id int64) error {
	acct, err := accountOf(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM categories WHERE id=$1 AND account_id=$2`, id, acct)
	if err != nil {
		return mapErr(err) // FK violation (has subcategories/expenses) -> conflict
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *CategoryRepo) CreateSubcategory(ctx context.Context, categoryID int64, name string) (*domain.Subcategory, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	s := domain.Subcategory{}
	// the SELECT finds the category only inside this account: a foreign category id is "not found"
	err = r.pool.QueryRow(ctx,
		`INSERT INTO subcategories (category_id, account_id, name)
		 SELECT id, account_id, $3 FROM categories WHERE id=$1 AND account_id=$2
		 RETURNING id, category_id, name`,
		categoryID, acct, name).Scan(&s.ID, &s.CategoryID, &s.Name)
	if err != nil {
		return nil, mapErr(err)
	}
	return &s, nil
}

func (r *CategoryRepo) UpdateSubcategory(ctx context.Context, id int64, name string) (*domain.Subcategory, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return nil, err
	}
	s := domain.Subcategory{}
	err = r.pool.QueryRow(ctx,
		`UPDATE subcategories SET name=$3 WHERE id=$1 AND account_id=$2 RETURNING id, category_id, name`,
		id, acct, name).Scan(&s.ID, &s.CategoryID, &s.Name)
	if err != nil {
		return nil, mapErr(err)
	}
	return &s, nil
}

func (r *CategoryRepo) DeleteSubcategory(ctx context.Context, id int64) error {
	acct, err := accountOf(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM subcategories WHERE id=$1 AND account_id=$2`, id, acct)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *CategoryRepo) SubcategoryBelongs(ctx context.Context, subcategoryID, categoryID int64) (bool, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return false, err
	}
	var ok bool
	err = r.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM subcategories WHERE id=$1 AND category_id=$2 AND account_id=$3)`,
		subcategoryID, categoryID, acct).Scan(&ok)
	return ok, err
}

func (r *CategoryRepo) CategoryExists(ctx context.Context, id int64) (bool, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return false, err
	}
	var ok bool
	err = r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM categories WHERE id=$1 AND account_id=$2)`, id, acct).Scan(&ok)
	return ok, err
}

func (r *CategoryRepo) CategoryHasEntries(ctx context.Context, id int64) (bool, error) {
	acct, err := accountOf(ctx)
	if err != nil {
		return false, err
	}
	var ok bool
	err = r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM expenses WHERE category_id=$1 AND account_id=$2)
	    OR EXISTS(SELECT 1 FROM recurring_expenses WHERE category_id=$1 AND account_id=$2)`, id, acct).Scan(&ok)
	return ok, err
}
