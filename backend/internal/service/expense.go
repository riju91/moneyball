// Package service implements business rules on top of repositories.
package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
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

// refRepos are the lookup repositories an expense payload is validated against.
type refRepos struct {
	categories domain.CategoryRepository
	methods    domain.PaymentMethodRepository
	people     domain.ParticipantRepository
}

type expenseService struct {
	expenses domain.ExpenseRepository
	refRepos
}

func NewExpenseService(e domain.ExpenseRepository, c domain.CategoryRepository,
	m domain.PaymentMethodRepository, p domain.ParticipantRepository) domain.ExpenseService {
	return &expenseService{expenses: e, refRepos: refRepos{categories: c, methods: m, people: p}}
}

// checkRefs validates the optional payment method and payer. An inactive payment
// method is refused unless it is keepMethod (the one the entry already uses).
func checkRefs(ctx context.Context, rr refRepos, in *domain.ExpenseInput, keepMethod *int64, ve *domain.ValidationError) error {
	if id := in.PaymentMethodID; id != nil {
		if *id <= 0 {
			ve.Add("paymentMethodId", "invalid payment method")
		} else if m, err := rr.methods.Get(ctx, *id); errors.Is(err, domain.ErrNotFound) {
			ve.Add("paymentMethodId", "payment method does not exist")
		} else if err != nil {
			return err
		} else if !m.IsActive && (keepMethod == nil || *keepMethod != *id) {
			ve.Add("paymentMethodId", "payment method is inactive")
		}
	}
	if id := in.PaidByID; id != nil {
		if *id <= 0 {
			ve.Add("paidById", "invalid participant")
		} else if _, err := rr.people.Get(ctx, *id); errors.Is(err, domain.ErrNotFound) {
			ve.Add("paidById", "participant does not exist")
		} else if err != nil {
			return err
		}
	}
	return nil
}

// validateExpenseInput checks an expense payload; shared with recurring series.
// The date is only checked when requireDate is set (bulk series edits have none).
func validateExpenseInput(ctx context.Context, rr refRepos, in *domain.ExpenseInput, requireDate bool, keepMethod *int64) error {
	cats := rr.categories
	ve := domain.NewValidationError()
	if requireDate && in.Date.IsZero() {
		ve.Add("date", "date is required")
	}
	if in.AmountPaise <= 0 {
		ve.Add("amount", "amount must be greater than 0")
	} else if in.AmountPaise > MaxAmountPaise {
		ve.Add("amount", "amount is too large")
	}
	if err := checkRefs(ctx, rr, in, keepMethod, ve); err != nil {
		return err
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
	if err := validateExpenseInput(ctx, s.refRepos, &in, true, nil); err != nil {
		return nil, err
	}
	return s.expenses.Create(ctx, in)
}

func (s *expenseService) Get(ctx context.Context, id int64) (*domain.Expense, error) {
	return s.expenses.Get(ctx, id)
}

func (s *expenseService) Update(ctx context.Context, id int64, in domain.ExpenseInput) (*domain.Expense, error) {
	var keep *int64
	if in.PaymentMethodID != nil {
		cur, err := s.expenses.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if cur.PaymentMethod != nil {
			keep = &cur.PaymentMethod.ID
		}
	}
	if err := validateExpenseInput(ctx, s.refRepos, &in, true, keep); err != nil {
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
	if f.CategoryType != "" && !domain.IsValidCategoryType(f.CategoryType) {
		ve.Add("categoryType", "must be one of INCOME, EXPENSE, INVESTMENT")
	}
	if f.NoPaymentMethod && f.PaymentMethodID != nil {
		ve.Add("paymentMethodId", "cannot combine a payment method with 'none'")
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

// Analytics returns chart data for the caller's filters, with the monthly trend
// limited to the most recent MaxAnalyticsMonths months.
func (s *expenseService) Analytics(ctx context.Context, f domain.ExpenseFilter) (*domain.Analytics, error) {
	f, ve := normalizeFilter(f)
	if ve.HasErrors() {
		return nil, ve
	}
	a, err := s.expenses.Analytics(ctx, f)
	if err != nil {
		return nil, err
	}
	if n := len(a.Monthly); n > domain.MaxAnalyticsMonths {
		a.Monthly = a.Monthly[n-domain.MaxAnalyticsMonths:]
	}
	return a, nil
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

// periodStart is the first day of the period containing d: the day, its ISO week's Monday, or
// the first of its month.
func periodStart(d time.Time, g domain.Granularity) time.Time {
	d = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	switch g {
	case domain.GranularityWeek:
		return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
	case domain.GranularityMonth:
		return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	return d
}

func prevPeriod(d time.Time, g domain.Granularity) time.Time {
	switch g {
	case domain.GranularityWeek:
		return d.AddDate(0, 0, -7)
	case domain.GranularityMonth:
		return d.AddDate(0, -1, 0)
	}
	return d.AddDate(0, 0, -1)
}

// SpendSeries returns spend per category and subcategory over a dense axis of periods. It
// covers one category type (the filter's, else EXPENSE) and at most the latest
// MaxSeriesPeriods periods of the range.
func (s *expenseService) SpendSeries(ctx context.Context, f domain.ExpenseFilter, g domain.Granularity) (*domain.SpendSeries, error) {
	f, ve := normalizeFilter(f)
	switch g {
	case "":
		g = domain.GranularityDay
	case domain.GranularityDay, domain.GranularityWeek, domain.GranularityMonth:
	default:
		ve.Add("granularity", "must be one of day, week, month")
	}
	if ve.HasErrors() {
		return nil, ve
	}
	if f.CategoryType == "" {
		f.CategoryType = domain.TypeExpense
	}
	rows, err := s.expenses.SpendByPeriod(ctx, f, g)
	if err != nil {
		return nil, err
	}
	out := &domain.SpendSeries{BreakdownType: f.CategoryType, Granularity: g, Periods: []time.Time{}, Categories: []domain.SeriesNode{}}

	// the axis runs over the date filter when there is one, else over the periods with entries
	var lo, hi time.Time
	haveLo, haveHi := false, false
	if f.DateFrom != nil {
		lo, haveLo = periodStart(*f.DateFrom, g), true
	}
	if f.DateTo != nil {
		hi, haveHi = periodStart(*f.DateTo, g), true
	}
	for _, r := range rows {
		if !haveLo || r.Period.Before(lo) {
			lo, haveLo = r.Period, true
		}
		if !haveHi || r.Period.After(hi) {
			hi, haveHi = r.Period, true
		}
	}
	if !haveLo || !haveHi || len(rows) == 0 {
		return out, nil
	}
	// walk back from the end, so a very long range costs no more than the periods kept
	max := domain.MaxSeriesPeriods[g]
	p := hi
	for ; !p.Before(lo) && len(out.Periods) < max; p = prevPeriod(p, g) {
		out.Periods = append(out.Periods, p)
	}
	out.Truncated = !p.Before(lo)
	for a, b := 0, len(out.Periods)-1; a < b; a, b = a+1, b-1 {
		out.Periods[a], out.Periods[b] = out.Periods[b], out.Periods[a]
	}
	index := make(map[time.Time]int, len(out.Periods))
	for i, p := range out.Periods {
		index[p] = i
	}

	type key struct{ cat, sub int64 }
	cats := map[int64]*domain.SeriesNode{}
	subAt := map[key]int{} // position of a subcategory inside its category's list
	var order []int64
	for _, r := range rows {
		i, ok := index[periodStart(r.Period, g)]
		if !ok {
			continue // before the latest periods
		}
		c := cats[r.CategoryID]
		if c == nil {
			c = &domain.SeriesNode{ID: r.CategoryID, Name: r.CategoryName, Color: r.CategoryColor, Series: make([]int64, len(out.Periods))}
			cats[r.CategoryID] = c
			order = append(order, r.CategoryID)
		}
		at, ok := subAt[key{r.CategoryID, r.SubcategoryID}]
		if !ok {
			at = len(c.Subcategories)
			subAt[key{r.CategoryID, r.SubcategoryID}] = at
			c.Subcategories = append(c.Subcategories, domain.SeriesNode{ID: r.SubcategoryID, Name: r.SubcategoryName, Series: make([]int64, len(out.Periods))})
		}
		c.Series[i] += r.Amount
		c.Total += r.Amount
		c.Subcategories[at].Series[i] += r.Amount
		c.Subcategories[at].Total += r.Amount
	}
	for _, id := range order {
		c := cats[id]
		sort.SliceStable(c.Subcategories, func(a, b int) bool {
			if c.Subcategories[a].Total != c.Subcategories[b].Total {
				return c.Subcategories[a].Total > c.Subcategories[b].Total
			}
			return c.Subcategories[a].Name < c.Subcategories[b].Name
		})
		out.Categories = append(out.Categories, *c)
	}
	sort.SliceStable(out.Categories, func(a, b int) bool {
		if out.Categories[a].Total != out.Categories[b].Total {
			return out.Categories[a].Total > out.Categories[b].Total
		}
		return out.Categories[a].Name < out.Categories[b].Name
	})
	return out, nil
}
