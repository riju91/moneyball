package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"moneyball/backend/internal/domain"
)

type fakeExpenseRepo struct {
	created  *domain.ExpenseInput
	lastList domain.ExpenseFilter
	err      error
}

func (f *fakeExpenseRepo) Create(_ context.Context, in domain.ExpenseInput) (*domain.Expense, error) {
	f.created = &in
	return &domain.Expense{ID: 1, AmountPaise: in.AmountPaise}, f.err
}
func (f *fakeExpenseRepo) Get(context.Context, int64) (*domain.Expense, error) {
	return nil, domain.ErrNotFound
}
func (f *fakeExpenseRepo) Update(_ context.Context, id int64, in domain.ExpenseInput) (*domain.Expense, error) {
	f.created = &in
	return &domain.Expense{ID: id}, f.err
}
func (f *fakeExpenseRepo) Delete(context.Context, int64) error { return f.err }
func (f *fakeExpenseRepo) List(_ context.Context, fl domain.ExpenseFilter) (*domain.ExpensePage, error) {
	f.lastList = fl
	return &domain.ExpensePage{}, nil
}

type fakeCatRepo struct{ belongs, exists bool }

func (f *fakeCatRepo) List(context.Context) ([]domain.Category, error) { return nil, nil }
func (f *fakeCatRepo) GetCategory(context.Context, int64) (*domain.Category, error) {
	return nil, nil
}
func (f *fakeCatRepo) CreateCategory(_ context.Context, n, c string) (*domain.Category, error) {
	return &domain.Category{Name: n, Color: c}, nil
}
func (f *fakeCatRepo) UpdateCategory(_ context.Context, id int64, n, c string) (*domain.Category, error) {
	return &domain.Category{ID: id, Name: n, Color: c}, nil
}
func (f *fakeCatRepo) DeleteCategory(context.Context, int64) error { return nil }
func (f *fakeCatRepo) CreateSubcategory(_ context.Context, cid int64, n string) (*domain.Subcategory, error) {
	return &domain.Subcategory{CategoryID: cid, Name: n}, nil
}
func (f *fakeCatRepo) UpdateSubcategory(_ context.Context, id int64, n string) (*domain.Subcategory, error) {
	return &domain.Subcategory{ID: id, Name: n}, nil
}
func (f *fakeCatRepo) DeleteSubcategory(context.Context, int64) error { return nil }
func (f *fakeCatRepo) SubcategoryBelongs(context.Context, int64, int64) (bool, error) {
	return f.belongs, nil
}
func (f *fakeCatRepo) CategoryExists(context.Context, int64) (bool, error) { return f.exists, nil }

func validInput() domain.ExpenseInput {
	return domain.ExpenseInput{Date: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), AmountPaise: 10050, CategoryID: 1, SubcategoryID: 2}
}

func ptr[T any](v T) *T { return &v }

func fields(t *testing.T, err error) map[string]string {
	t.Helper()
	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	return ve.Fields
}

func TestCreateExpense(t *testing.T) {
	tests := []struct {
		name      string
		mutate    func(*domain.ExpenseInput)
		belongs   bool
		wantField string // "" == success
	}{
		{"valid without payment method", func(*domain.ExpenseInput) {}, true, ""},
		{"valid with payment method", func(in *domain.ExpenseInput) { in.PaymentMethod = ptr("UPI") }, true, ""},
		{"blank payment method becomes nil", func(in *domain.ExpenseInput) { in.PaymentMethod = ptr("") }, true, ""},
		{"invalid payment method", func(in *domain.ExpenseInput) { in.PaymentMethod = ptr("BITCOIN") }, true, "paymentMethod"},
		{"missing date", func(in *domain.ExpenseInput) { in.Date = time.Time{} }, true, "date"},
		{"zero amount", func(in *domain.ExpenseInput) { in.AmountPaise = 0 }, true, "amount"},
		{"negative amount", func(in *domain.ExpenseInput) { in.AmountPaise = -5 }, true, "amount"},
		{"huge amount", func(in *domain.ExpenseInput) { in.AmountPaise = MaxAmountPaise + 1 }, true, "amount"},
		{"missing category", func(in *domain.ExpenseInput) { in.CategoryID = 0 }, true, "categoryId"},
		{"missing subcategory", func(in *domain.ExpenseInput) { in.SubcategoryID = 0 }, true, "subcategoryId"},
		{"subcategory of other category", func(*domain.ExpenseInput) {}, false, "subcategoryId"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeExpenseRepo{}
			svc := NewExpenseService(repo, &fakeCatRepo{belongs: tc.belongs})
			in := validInput()
			tc.mutate(&in)
			_, err := svc.Create(context.Background(), in)
			if tc.wantField == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if repo.created.PaymentMethod != nil && *repo.created.PaymentMethod == "" {
					t.Error("blank payment method should be normalised to nil")
				}
				return
			}
			if _, ok := fields(t, err)[tc.wantField]; !ok {
				t.Fatalf("expected error on %q, got %v", tc.wantField, err)
			}
			if repo.created != nil {
				t.Error("repository must not be called on validation failure")
			}
		})
	}
}

func TestUpdateExpenseValidatesAndPropagatesNotFound(t *testing.T) {
	repo := &fakeExpenseRepo{err: domain.ErrNotFound}
	svc := NewExpenseService(repo, &fakeCatRepo{belongs: true})
	if _, err := svc.Update(context.Background(), 9, validInput()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	bad := validInput()
	bad.AmountPaise = 0
	fields(t, func() error { _, err := svc.Update(context.Background(), 9, bad); return err }())
}

func TestListDefaultsAndLimits(t *testing.T) {
	repo := &fakeExpenseRepo{}
	svc := NewExpenseService(repo, &fakeCatRepo{})
	if _, err := svc.List(context.Background(), domain.ExpenseFilter{}); err != nil {
		t.Fatal(err)
	}
	if repo.lastList.Page != 1 || repo.lastList.PageSize != DefaultPageSize || repo.lastList.Sort != domain.SortDateDesc {
		t.Errorf("defaults not applied: %+v", repo.lastList)
	}
	_, _ = svc.List(context.Background(), domain.ExpenseFilter{PageSize: 5000})
	if repo.lastList.PageSize != MaxPageSize {
		t.Errorf("page size not capped: %d", repo.lastList.PageSize)
	}
}

func TestListValidation(t *testing.T) {
	svc := NewExpenseService(&fakeExpenseRepo{}, &fakeCatRepo{})
	from := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err := svc.List(context.Background(), domain.ExpenseFilter{DateFrom: &from, DateTo: &to})
	fields(t, err)
	_, err = svc.List(context.Background(), domain.ExpenseFilter{Sort: "bogus"})
	fields(t, err)
	_, err = svc.List(context.Background(), domain.ExpenseFilter{PaymentMethod: ptr("XYZ")})
	fields(t, err)
	if _, err = svc.List(context.Background(), domain.ExpenseFilter{PaymentMethod: ptr(domain.PaymentMethodNone)}); err != nil {
		t.Errorf("NONE should be accepted: %v", err)
	}
}

func TestCategoryService(t *testing.T) {
	svc := NewCategoryService(&fakeCatRepo{exists: false})
	ctx := context.Background()
	if _, err := svc.CreateCategory(ctx, "  ", ""); err == nil {
		t.Error("blank name should fail")
	}
	if _, err := svc.CreateCategory(ctx, "Food", "red"); err == nil {
		t.Error("bad colour should fail")
	}
	c, err := svc.CreateCategory(ctx, " Food ", "")
	if err != nil || c.Name != "Food" || c.Color != DefaultColor {
		t.Errorf("got %+v, %v", c, err)
	}
	if _, err := svc.CreateSubcategory(ctx, 1, "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("want ErrNotFound for missing category, got %v", err)
	}
}
