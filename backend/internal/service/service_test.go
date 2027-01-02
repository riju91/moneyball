package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"moneyball/backend/internal/domain"
)

type fakeExpenseRepo struct {
	totalsFilters    []domain.ExpenseFilter
	totals           domain.Totals
	created          *domain.ExpenseInput
	lastList         domain.ExpenseFilter
	analytics        domain.Analytics
	analyticsFilter  domain.ExpenseFilter
	spend            []domain.PeriodSpend
	spendFilter      domain.ExpenseFilter
	spendGranularity domain.Granularity
	existing         *domain.Expense // returned by Get
	err              error
}

func (f *fakeExpenseRepo) Create(_ context.Context, in domain.ExpenseInput) (*domain.Expense, error) {
	f.created = &in
	return &domain.Expense{ID: 1, AmountPaise: in.AmountPaise}, f.err
}
func (f *fakeExpenseRepo) Get(context.Context, int64) (*domain.Expense, error) {
	if f.existing == nil {
		return nil, domain.ErrNotFound
	}
	return f.existing, nil
}
func (f *fakeExpenseRepo) Update(_ context.Context, id int64, in domain.ExpenseInput) (*domain.Expense, error) {
	f.created = &in
	return &domain.Expense{ID: id}, f.err
}
func (f *fakeExpenseRepo) Totals(_ context.Context, fl domain.ExpenseFilter) (domain.Totals, error) {
	f.totalsFilters = append(f.totalsFilters, fl)
	return f.totals, f.err
}
func (f *fakeExpenseRepo) SpendByPeriod(_ context.Context, fl domain.ExpenseFilter, g domain.Granularity) ([]domain.PeriodSpend, error) {
	f.spendFilter, f.spendGranularity = fl, g
	return f.spend, f.err
}
func (f *fakeExpenseRepo) Analytics(_ context.Context, fl domain.ExpenseFilter) (*domain.Analytics, error) {
	f.analyticsFilter = fl
	return &f.analytics, f.err
}
func (f *fakeExpenseRepo) Delete(context.Context, int64) error { return f.err }
func (f *fakeExpenseRepo) List(_ context.Context, fl domain.ExpenseFilter) (*domain.ExpensePage, error) {
	f.lastList = fl
	return &domain.ExpensePage{}, nil
}

type fakeCatRepo struct {
	belongs, exists, hasEntries bool
	cat                         *domain.Category
	savedType                   string
}

func (f *fakeCatRepo) List(context.Context) ([]domain.Category, error) { return nil, nil }
func (f *fakeCatRepo) GetCategory(context.Context, int64) (*domain.Category, error) {
	if f.cat == nil {
		return nil, domain.ErrNotFound
	}
	return f.cat, nil
}
func (f *fakeCatRepo) CreateCategory(_ context.Context, n, c, t string) (*domain.Category, error) {
	f.savedType = t
	return &domain.Category{Name: n, Color: c, Type: t}, nil
}
func (f *fakeCatRepo) UpdateCategory(_ context.Context, id int64, n, c, t string) (*domain.Category, error) {
	f.savedType = t
	return &domain.Category{ID: id, Name: n, Color: c, Type: t}, nil
}
func (f *fakeCatRepo) CategoryHasEntries(context.Context, int64) (bool, error) {
	return f.hasEntries, nil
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
		{"valid with payment method", func(in *domain.ExpenseInput) { in.PaymentMethodID = ptr64(1) }, true, ""},
		{"valid with payer", func(in *domain.ExpenseInput) { in.PaidByID = ptr64(2) }, true, ""},
		{"unknown payment method", func(in *domain.ExpenseInput) { in.PaymentMethodID = ptr64(99) }, true, "paymentMethodId"},
		{"inactive payment method", func(in *domain.ExpenseInput) { in.PaymentMethodID = ptr64(2) }, true, "paymentMethodId"},
		{"non-positive payment method", func(in *domain.ExpenseInput) { in.PaymentMethodID = ptr64(0) }, true, "paymentMethodId"},
		{"unknown payer", func(in *domain.ExpenseInput) { in.PaidByID = ptr64(99) }, true, "paidById"},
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
			svc := NewExpenseService(repo, &fakeCatRepo{belongs: tc.belongs}, newMethods(), newPeople())
			in := validInput()
			tc.mutate(&in)
			_, err := svc.Create(context.Background(), in)
			if tc.wantField == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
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
	svc := NewExpenseService(repo, &fakeCatRepo{belongs: true}, newMethods(), newPeople())
	if _, err := svc.Update(context.Background(), 9, validInput()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	bad := validInput()
	bad.AmountPaise = 0
	fields(t, func() error { _, err := svc.Update(context.Background(), 9, bad); return err }())
}

func TestListDefaultsAndLimits(t *testing.T) {
	repo := &fakeExpenseRepo{}
	svc := NewExpenseService(repo, &fakeCatRepo{}, newMethods(), newPeople())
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
	svc := NewExpenseService(&fakeExpenseRepo{}, &fakeCatRepo{}, newMethods(), newPeople())
	from := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err := svc.List(context.Background(), domain.ExpenseFilter{DateFrom: &from, DateTo: &to})
	fields(t, err)
	_, err = svc.List(context.Background(), domain.ExpenseFilter{Sort: "bogus"})
	fields(t, err)
	_, err = svc.List(context.Background(), domain.ExpenseFilter{PaymentMethodID: ptr64(1), NoPaymentMethod: true})
	fields(t, err)
	_, err = svc.List(context.Background(), domain.ExpenseFilter{CategoryType: "SAVINGS"})
	if _, ok := fields(t, err)["categoryType"]; !ok {
		t.Errorf("unknown category type should be rejected: %v", err)
	}
	for _, typ := range []string{domain.TypeIncome, domain.TypeExpense, domain.TypeInvestment, ""} {
		if _, err = svc.List(context.Background(), domain.ExpenseFilter{CategoryType: typ}); err != nil {
			t.Errorf("category type %q should be accepted: %v", typ, err)
		}
	}
	if _, err = svc.Summary(context.Background(), domain.ExpenseFilter{CategoryType: "bogus"}, time.Now()); err == nil {
		t.Error("summary should validate the category type too")
	}
	if _, err = svc.List(context.Background(), domain.ExpenseFilter{NoPaymentMethod: true}); err != nil {
		t.Errorf("no-payment-method filter should be accepted: %v", err)
	}
}

func TestCategoryService(t *testing.T) {
	svc := NewCategoryService(&fakeCatRepo{exists: false})
	ctx := context.Background()
	if _, err := svc.CreateCategory(ctx, "  ", "", ""); err == nil {
		t.Error("blank name should fail")
	}
	if _, err := svc.CreateCategory(ctx, "Food", "red", ""); err == nil {
		t.Error("bad colour should fail")
	}
	c, err := svc.CreateCategory(ctx, " Food ", "", "")
	if err != nil || c.Name != "Food" || c.Color != DefaultColor {
		t.Errorf("got %+v, %v", c, err)
	}
	if _, err := svc.CreateSubcategory(ctx, 1, "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("want ErrNotFound for missing category, got %v", err)
	}
}

func TestCategoryTypeOnCreate(t *testing.T) {
	repo := &fakeCatRepo{}
	svc := NewCategoryService(repo)
	ctx := context.Background()
	if c, err := svc.CreateCategory(ctx, "Misc", "", ""); err != nil || c.Type != domain.TypeExpense {
		t.Errorf("default type should be EXPENSE: %+v %v", c, err)
	}
	for _, typ := range []string{domain.TypeIncome, domain.TypeExpense, domain.TypeInvestment} {
		if _, err := svc.CreateCategory(ctx, "X", "", typ); err != nil || repo.savedType != typ {
			t.Errorf("%s: %v (saved %q)", typ, err, repo.savedType)
		}
	}
	_, err := svc.CreateCategory(ctx, "X", "", "SAVINGS")
	fields(t, err)
	if _, ok := fields(t, err)["type"]; !ok {
		t.Error("invalid type should be a field error")
	}
}

func TestCategoryTypeChangeRules(t *testing.T) {
	ctx := context.Background()
	cur := func() *domain.Category { return &domain.Category{ID: 1, Name: "Salary", Type: domain.TypeIncome} }

	// omitted type keeps the current one, even when entries exist
	repo := &fakeCatRepo{cat: cur(), hasEntries: true}
	if _, err := NewCategoryService(repo).UpdateCategory(ctx, 1, "Salary", "", ""); err != nil || repo.savedType != domain.TypeIncome {
		t.Errorf("keep type: %v saved=%q", err, repo.savedType)
	}
	// same type with entries is fine
	if _, err := NewCategoryService(repo).UpdateCategory(ctx, 1, "Salary", "", domain.TypeIncome); err != nil {
		t.Errorf("same type: %v", err)
	}
	// changing with entries is a conflict carrying a message
	_, err := NewCategoryService(repo).UpdateCategory(ctx, 1, "Salary", "", domain.TypeExpense)
	var ce *domain.ConflictError
	if !errors.Is(err, domain.ErrConflict) || !errors.As(err, &ce) || ce.Msg == "" {
		t.Errorf("want ConflictError, got %v", err)
	}
	// changing without entries is allowed
	repo = &fakeCatRepo{cat: cur()}
	if _, err := NewCategoryService(repo).UpdateCategory(ctx, 1, "Salary", "", domain.TypeInvestment); err != nil || repo.savedType != domain.TypeInvestment {
		t.Errorf("change without entries: %v", err)
	}
	// invalid type and missing category
	fields(t, func() error { _, e := NewCategoryService(repo).UpdateCategory(ctx, 1, "S", "", "BAD"); return e }())
	if _, err := NewCategoryService(&fakeCatRepo{}).UpdateCategory(ctx, 9, "S", "", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
}

func TestSummaryScopes(t *testing.T) {
	repo := &fakeExpenseRepo{totals: domain.Totals{Income: 100000, Expense: 40000, Investment: 20000}}
	svc := NewExpenseService(repo, &fakeCatRepo{}, newMethods(), newPeople())
	cat := int64(7)
	from := d(2026, 12, 5)
	got, err := svc.Summary(context.Background(), domain.ExpenseFilter{CategoryID: &cat, DateFrom: &from}, d(2026, 12, 26))
	if err != nil {
		t.Fatal(err)
	}
	if len(repo.totalsFilters) != 3 {
		t.Fatalf("expected 3 queries, got %d", len(repo.totalsFilters))
	}
	ytd, month, filtered := repo.totalsFilters[0], repo.totalsFilters[1], repo.totalsFilters[2]
	if !ytd.DateFrom.Equal(d(2026, 1, 1)) || !ytd.DateTo.Equal(d(2026, 12, 26)) || ytd.CategoryID != nil {
		t.Errorf("ytd filter: %+v", ytd)
	}
	if !month.DateFrom.Equal(d(2026, 12, 1)) || !month.DateTo.Equal(d(2026, 12, 31)) || month.CategoryID != nil {
		t.Errorf("month filter: %+v", month)
	}
	if filtered.CategoryID == nil || *filtered.CategoryID != 7 || !filtered.DateFrom.Equal(from) {
		t.Errorf("filtered scope must carry the caller's filters: %+v", filtered)
	}
	if got.Filtered.Savings() != 60000 {
		t.Errorf("savings = income - expense: %d", got.Filtered.Savings())
	}
}

func TestSummaryMonthEnds(t *testing.T) {
	repo := &fakeExpenseRepo{}
	svc := NewExpenseService(repo, &fakeCatRepo{}, newMethods(), newPeople())
	_, _ = svc.Summary(context.Background(), domain.ExpenseFilter{}, d(2028, 2, 10)) // leap year
	if m := repo.totalsFilters[1]; !m.DateTo.Equal(d(2028, 2, 29)) {
		t.Errorf("leap February ends %v", m.DateTo)
	}
}

func TestSummaryValidatesFilter(t *testing.T) {
	svc := NewExpenseService(&fakeExpenseRepo{}, &fakeCatRepo{}, newMethods(), newPeople())
	from, to := d(2026, 3, 1), d(2026, 1, 1)
	_, err := svc.Summary(context.Background(), domain.ExpenseFilter{DateFrom: &from, DateTo: &to}, d(2026, 6, 1))
	fields(t, err)
}

func TestSavingsCanBeNegative(t *testing.T) {
	if s := (domain.Totals{Income: 100, Expense: 250, Investment: 50}).Savings(); s != -150 {
		t.Errorf("got %d", s)
	}
}

func TestAnalyticsValidatesAndLimitsMonths(t *testing.T) {
	repo := &fakeExpenseRepo{}
	svc := NewExpenseService(repo, &fakeCatRepo{}, newMethods(), newPeople())
	if _, err := svc.Analytics(context.Background(), domain.ExpenseFilter{CategoryType: "bogus"}); err == nil {
		t.Error("an invalid category type must be rejected")
	}
	from, to := d(2026, 6, 1), d(2026, 1, 1)
	if _, err := svc.Analytics(context.Background(), domain.ExpenseFilter{DateFrom: &from, DateTo: &to}); err == nil {
		t.Error("an inverted date range must be rejected")
	}
	// the monthly trend keeps only the most recent months
	for m := 0; m < 40; m++ {
		repo.analytics.Monthly = append(repo.analytics.Monthly, domain.MonthTotals{Month: fmt.Sprintf("m%02d", m)})
	}
	cat := int64(3)
	got, err := svc.Analytics(context.Background(), domain.ExpenseFilter{CategoryID: &cat})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Monthly) != domain.MaxAnalyticsMonths || got.Monthly[0].Month != "m04" || got.Monthly[len(got.Monthly)-1].Month != "m39" {
		t.Errorf("want the latest %d months, got %d starting %s", domain.MaxAnalyticsMonths, len(got.Monthly), got.Monthly[0].Month)
	}
	if repo.analyticsFilter.CategoryID == nil || *repo.analyticsFilter.CategoryID != 3 {
		t.Error("filters must reach the repository")
	}
}
