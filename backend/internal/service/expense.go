// Package service implements business rules on top of repositories.
package service

import (
	"context"
	"fmt"
	"time"

	"moneyball/backend/internal/domain"
)

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
	// MaxAmountPaise caps a single expense at ₹1,00,00,000.
	MaxAmountPaise = 1_00_00_000 * 100
	MaxDescription = 500
)

type expenseService struct {
	expenses   domain.ExpenseRepository
	categories domain.CategoryRepository
}

func NewExpenseService(e domain.ExpenseRepository, c domain.CategoryRepository) domain.ExpenseService {
	return &expenseService{expenses: e, categories: c}
}

func (s *expenseService) validate(ctx context.Context, in *domain.ExpenseInput) error {
	return validateExpenseInput(ctx, s.categories, in, true)
}

// validateExpenseInput checks an expense payload; shared with recurring series.
// The date is only checked when requireDate is set (bulk series edits have none).
func validateExpenseInput(ctx context.Context, cats domain.CategoryRepository, in *domain.ExpenseInput, requireDate bool) error {
	ve := domain.NewValidationError()
	if requireDate && in.Date.IsZero() {
		ve.Add("date", "date is required")
	}
	if in.AmountPaise <= 0 {
		ve.Add("amount", "amount must be greater than 0")
	} else if in.AmountPaise > MaxAmountPaise {
		ve.Add("amount", "amount is too large")
	}
	if in.PaymentMethod != nil {
		if *in.PaymentMethod == "" {
			in.PaymentMethod = nil // blank == not specified
		} else if !domain.IsValidPaymentMethod(*in.PaymentMethod) {
			ve.Add("paymentMethod", fmt.Sprintf("must be one of %v", domain.PaymentMethods))
		}
	}
	if len(in.Description) > MaxDescription {
		ve.Add("description", fmt.Sprintf("must be at most %d characters", MaxDescription))
	}
	if in.CategoryID <= 0 {
		ve.Add("categoryId", "category is required")
	}
	if in.SubcategoryID <= 0 {
		ve.Add("subcategoryId", "subcategory is required")
	}
	if in.CategoryID > 0 && in.SubcategoryID > 0 {
		ok, err := cats.SubcategoryBelongs(ctx, in.SubcategoryID, in.CategoryID)
		if err != nil {
			return err
		}
		if !ok {
			ve.Add("subcategoryId", "subcategory does not exist under the selected category")
		}
	}
	if ve.HasErrors() {
		return ve
	}
	return nil
}

func (s *expenseService) Create(ctx context.Context, in domain.ExpenseInput) (*domain.Expense, error) {
	if err := s.validate(ctx, &in); err != nil {
		return nil, err
	}
	return s.expenses.Create(ctx, in)
}

func (s *expenseService) Get(ctx context.Context, id int64) (*domain.Expense, error) {
	return s.expenses.Get(ctx, id)
}

func (s *expenseService) Update(ctx context.Context, id int64, in domain.ExpenseInput) (*domain.Expense, error) {
	if err := s.validate(ctx, &in); err != nil {
		return nil, err
	}
	return s.expenses.Update(ctx, id, in)
}

func (s *expenseService) Delete(ctx context.Context, id int64) error {
	return s.expenses.Delete(ctx, id)
}

// normalizeFilter applies defaults/limits and validates a list filter.
func normalizeFilter(f domain.ExpenseFilter) (domain.ExpenseFilter, *domain.ValidationError) {
	ve := domain.NewValidationError()
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize < 1 {
		f.PageSize = DefaultPageSize
	}
	if f.PageSize > MaxPageSize {
		f.PageSize = MaxPageSize
	}
	switch f.Sort {
	case "":
		f.Sort = domain.SortDateDesc
	case domain.SortDateDesc, domain.SortDateAsc, domain.SortAmountDesc, domain.SortAmountAsc:
	default:
		ve.Add("sort", "must be one of date_desc, date_asc, amount_desc, amount_asc")
	}
	if f.DateFrom != nil && f.DateTo != nil && f.DateFrom.After(*f.DateTo) {
		ve.Add("dateFrom", "dateFrom must not be after dateTo")
	}
	if f.PaymentMethod != nil && *f.PaymentMethod != domain.PaymentMethodNone && !domain.IsValidPaymentMethod(*f.PaymentMethod) {
		ve.Add("paymentMethod", "invalid payment method")
	}
	return f, ve
}

func (s *expenseService) List(ctx context.Context, f domain.ExpenseFilter) (*domain.ExpensePage, error) {
	f, ve := normalizeFilter(f)
	if ve.HasErrors() {
		return nil, ve
	}
	return s.expenses.List(ctx, f)
}

// Summary computes year-to-date (1 Jan..today), the whole current calendar month,
// and the totals for the caller's filters. The first two ignore the filters.
func (s *expenseService) Summary(ctx context.Context, f domain.ExpenseFilter, today time.Time) (*domain.Summary, error) {
	f, ve := normalizeFilter(f)
	if ve.HasErrors() {
		return nil, ve
	}
	y, m, _ := today.Date()
	yearStart := time.Date(y, time.January, 1, 0, 0, 0, 0, time.UTC)
	monthStart := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
	monthEnd := monthStart.AddDate(0, 1, -1)
	today = time.Date(y, m, today.Day(), 0, 0, 0, 0, time.UTC)

	var out domain.Summary
	var err error
	if out.YTD, err = s.expenses.Totals(ctx, domain.ExpenseFilter{DateFrom: &yearStart, DateTo: &today}); err != nil {
		return nil, err
	}
	if out.Month, err = s.expenses.Totals(ctx, domain.ExpenseFilter{DateFrom: &monthStart, DateTo: &monthEnd}); err != nil {
		return nil, err
	}
	if out.Filtered, err = s.expenses.Totals(ctx, f); err != nil {
		return nil, err
	}
	return &out, nil
}
