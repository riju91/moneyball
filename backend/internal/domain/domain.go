// Package domain holds core models, errors and the interfaces that the
// repository, service and handler layers depend on.
package domain

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// ValidationError carries per-field validation messages.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string { return "validation failed" }

func NewValidationError() *ValidationError { return &ValidationError{Fields: map[string]string{}} }

func (e *ValidationError) Add(field, msg string) { e.Fields[field] = msg }
func (e *ValidationError) HasErrors() bool       { return len(e.Fields) > 0 }

// Category types. Every category has exactly one; the default is expense.
const (
	TypeIncome     = "INCOME"
	TypeExpense    = "EXPENSE"
	TypeInvestment = "INVESTMENT"
)

func IsValidCategoryType(t string) bool {
	return t == TypeIncome || t == TypeExpense || t == TypeInvestment
}

// ConflictError is an ErrConflict that carries a specific user-facing message.
type ConflictError struct{ Msg string }

func (e *ConflictError) Error() string        { return e.Msg }
func (e *ConflictError) Is(target error) bool { return target == ErrConflict }

type Subcategory struct {
	ID         int64  `json:"id"`
	CategoryID int64  `json:"categoryId"`
	Name       string `json:"name"`
}

type Category struct {
	ID            int64         `json:"id"`
	Name          string        `json:"name"`
	Color         string        `json:"color"`
	Type          string        `json:"type"`
	Subcategories []Subcategory `json:"subcategories"`
}

// Ref is a lightweight id/name pair embedded in expenses.
type Ref struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
	Type  string `json:"type,omitempty"` // category type (INCOME/EXPENSE/INVESTMENT) or payment method type
}

// Expense amounts are held in paise.
type Expense struct {
	ID            int64
	Date          time.Time // date only (UTC midnight)
	PaymentMethod *Ref      // optional
	PaidBy        *Ref      // optional: the participant who paid
	AmountPaise   int64
	Category      Ref
	Subcategory   Ref
	Description   string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	// RecurringExpenseID is set when the expense belongs to a recurring series.
	RecurringExpenseID *int64
}

// ExpenseInput is the validated payload for create/update.
type ExpenseInput struct {
	Date            time.Time
	PaymentMethodID *int64
	PaidByID        *int64
	AmountPaise     int64
	CategoryID      int64
	SubcategoryID   int64
	Description     string
}

const (
	SortDateDesc   = "date_desc"
	SortDateAsc    = "date_asc"
	SortAmountDesc = "amount_desc"
	SortAmountAsc  = "amount_asc"
)

type ExpenseFilter struct {
	CategoryType    string // INCOME, EXPENSE or INVESTMENT; empty = any
	CategoryID      *int64
	SubcategoryID   *int64
	DateFrom        *time.Time
	DateTo          *time.Time
	PaymentMethodID *int64
	NoPaymentMethod bool // only entries without a payment method
	PaidByID        *int64
	Sort            string
	Page            int
	PageSize        int
}

type ExpensePage struct {
	Items            []Expense
	Total            int
	TotalAmountPaise int64
}

// ExpenseRepository persists expenses.
type ExpenseRepository interface {
	Create(ctx context.Context, in ExpenseInput) (*Expense, error)
	Get(ctx context.Context, id int64) (*Expense, error)
	Update(ctx context.Context, id int64, in ExpenseInput) (*Expense, error)
	Delete(ctx context.Context, id int64) error
	List(ctx context.Context, f ExpenseFilter) (*ExpensePage, error)
	// Totals sums the filtered entries by category type.
	Totals(ctx context.Context, f ExpenseFilter) (Totals, error)
	// Analytics aggregates the filtered entries for charts.
	Analytics(ctx context.Context, f ExpenseFilter) (*Analytics, error)
	// SpendByPeriod sums the filtered entries per category, subcategory and period start.
	SpendByPeriod(ctx context.Context, f ExpenseFilter, g Granularity) ([]PeriodSpend, error)
}

// Recurrence frequencies.
const (
	FrequencyWeekly  = "WEEKLY"
	FrequencyMonthly = "MONTHLY"

	MinOccurrences = 2
	MaxOccurrences = 52
)

// RecurringExpense is a series template; Expenses holds its current entries.
type RecurringExpense struct {
	ID            int64
	Frequency     string
	StartDate     time.Time
	Occurrences   int
	PaymentMethod *Ref
	PaidBy        *Ref
	AmountPaise   int64
	Category      Ref
	Subcategory   Ref
	Description   string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Expenses      []Expense
}

// RecurringInput creates a series; ExpenseInput.Date is the start date.
// Exactly one of Occurrences or EndDate must be set.
type RecurringInput struct {
	ExpenseInput
	Frequency   string
	Occurrences *int
	EndDate     *time.Time
}

// RecurringUpdate holds the fields editable in bulk (applied to every entry).
// Optionally one of Occurrences/EndDate resizes the series.
type RecurringUpdate struct {
	PaymentMethodID *int64
	PaidByID        *int64
	AmountPaise     int64
	CategoryID      int64
	SubcategoryID   int64
	Description     string
	Occurrences     *int
	EndDate         *time.Time
}

// ResizePlan describes how a series changes length. The zero value means "unchanged".
type ResizePlan struct {
	Occurrences int         // new total (0 = unchanged)
	AddDates    []time.Time // entries to append
	DeleteAfter *time.Time  // delete entries dated after this
}

// RecurringRepository persists recurring series and their entries.
type RecurringRepository interface {
	// Create stores the series and one expense per date, atomically.
	// The series' occurrence count is len(dates).
	Create(ctx context.Context, in RecurringInput, dates []time.Time) (*RecurringExpense, error)
	Get(ctx context.Context, id int64) (*RecurringExpense, error)
	// Update applies the bulk edit to the series and all its entries, then resizes per plan.
	Update(ctx context.Context, id int64, in RecurringUpdate, plan ResizePlan) (*RecurringExpense, error)
	// Delete removes the series and all its entries.
	Delete(ctx context.Context, id int64) error
}

// RecurringService holds recurring-expense business rules.
type RecurringService interface {
	Create(ctx context.Context, in RecurringInput) (*RecurringExpense, error)
	Get(ctx context.Context, id int64) (*RecurringExpense, error)
	Update(ctx context.Context, id int64, in RecurringUpdate) (*RecurringExpense, error)
	Delete(ctx context.Context, id int64) error
}

// CategoryRepository persists categories and subcategories.
type CategoryRepository interface {
	List(ctx context.Context) ([]Category, error)
	GetCategory(ctx context.Context, id int64) (*Category, error)
	CreateCategory(ctx context.Context, name, color, typ string) (*Category, error)
	UpdateCategory(ctx context.Context, id int64, name, color, typ string) (*Category, error)
	DeleteCategory(ctx context.Context, id int64) error
	CreateSubcategory(ctx context.Context, categoryID int64, name string) (*Subcategory, error)
	UpdateSubcategory(ctx context.Context, id int64, name string) (*Subcategory, error)
	DeleteSubcategory(ctx context.Context, id int64) error
	// CategoryHasEntries reports whether any expense or recurring series uses the category.
	CategoryHasEntries(ctx context.Context, id int64) (bool, error)
	// SubcategoryBelongs reports whether the subcategory exists under the category.
	SubcategoryBelongs(ctx context.Context, subcategoryID, categoryID int64) (bool, error)
	CategoryExists(ctx context.Context, id int64) (bool, error)
}

// MaxCategoryRules is the most rules one account may have; MaxRuleKeywords the most words in one rule.
const (
	MaxCategoryRules = 200
	MaxRuleKeywords  = 20
	MaxKeywordLength = 60
)

// CategoryRule says: when the payee contains one of Keywords (or, with Anywhere, the rest of the message
// does), file the entry under Category and Subcategory. Rules are tried in Position order; the first
// match wins. Whether it is for money spent or received follows from the category's type.
type CategoryRule struct {
	ID              int64
	Position        int
	Keywords        []string
	CategoryID      int64
	CategoryName    string
	CategoryType    string
	SubcategoryID   *int64
	SubcategoryName string
	Merchant        string // the name to show instead of the payee text; empty = keep the payee
	Anywhere        bool
}

// Received reports whether the rule is for money received (an income category).
func (r CategoryRule) Received() bool { return r.CategoryType == TypeIncome }

// CategoryRuleInput is what a person edits.
type CategoryRuleInput struct {
	Keywords      []string
	CategoryID    int64
	SubcategoryID *int64
	Merchant      string
	Anywhere      bool
}

// CategoryRuleRepository persists rules in the account of the context.
type CategoryRuleRepository interface {
	// List returns the rules in the order they are tried.
	List(ctx context.Context) ([]CategoryRule, error)
	Get(ctx context.Context, id int64) (*CategoryRule, error)
	// Create adds the rule after the last one.
	Create(ctx context.Context, in CategoryRuleInput) (*CategoryRule, error)
	Update(ctx context.Context, id int64, in CategoryRuleInput) (*CategoryRule, error)
	Delete(ctx context.Context, id int64) error
	Count(ctx context.Context) (int, error)
	// Reorder gives the rules the order of ids, which must be every rule of the account exactly once.
	Reorder(ctx context.Context, ids []int64) error
}

// CategoryRuleService holds the rules' business rules.
type CategoryRuleService interface {
	List(ctx context.Context) ([]CategoryRule, error)
	Get(ctx context.Context, id int64) (*CategoryRule, error)
	Create(ctx context.Context, in CategoryRuleInput) (*CategoryRule, error)
	Update(ctx context.Context, id int64, in CategoryRuleInput) (*CategoryRule, error)
	Delete(ctx context.Context, id int64) error
	Reorder(ctx context.Context, ids []int64) error
}

// ExpenseService holds expense business rules.
type ExpenseService interface {
	Create(ctx context.Context, in ExpenseInput) (*Expense, error)
	Get(ctx context.Context, id int64) (*Expense, error)
	Update(ctx context.Context, id int64, in ExpenseInput) (*Expense, error)
	Delete(ctx context.Context, id int64) error
	List(ctx context.Context, f ExpenseFilter) (*ExpensePage, error)
	// Summary returns year-to-date, current-month and filtered totals relative to today.
	Summary(ctx context.Context, f ExpenseFilter, today time.Time) (*Summary, error)
	// Analytics returns chart data for the filtered entries (see Analytics).
	Analytics(ctx context.Context, f ExpenseFilter) (*Analytics, error)
	// SpendSeries returns per-category and per-subcategory spend over time (see SpendSeries).
	SpendSeries(ctx context.Context, f ExpenseFilter, g Granularity) (*SpendSeries, error)
}

// CategoryService holds category business rules.
type CategoryService interface {
	Get(ctx context.Context, id int64) (*Category, error)
	List(ctx context.Context) ([]Category, error)
	// CreateCategory: empty typ means EXPENSE. UpdateCategory: empty typ keeps the current type.
	CreateCategory(ctx context.Context, name, color, typ string) (*Category, error)
	UpdateCategory(ctx context.Context, id int64, name, color, typ string) (*Category, error)
	DeleteCategory(ctx context.Context, id int64) error
	CreateSubcategory(ctx context.Context, categoryID int64, name string) (*Subcategory, error)
	UpdateSubcategory(ctx context.Context, id int64, name string) (*Subcategory, error)
	DeleteSubcategory(ctx context.Context, id int64) error
}

// Pinger is used by the readiness probe.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Totals are sums in paise per category type.
type Totals struct {
	Income     int64
	Expense    int64
	Investment int64
}

// Savings is income minus expenses. Investments are part of savings, not deducted.
func (t Totals) Savings() int64 { return t.Income - t.Expense }

// MaxAnalyticsMonths caps the monthly trend to the most recent months.
const MaxAnalyticsMonths = 36

// BreakdownItem is one slice of a breakdown. ID is nil for "not specified".
type BreakdownItem struct {
	ID     *int64
	Name   string
	Color  string // categories only
	Amount int64  // paise
	Count  int
}

// MonthTotals are the sums for one calendar month ("YYYY-MM").
type MonthTotals struct {
	Month      string
	Income     int64
	Expense    int64
	Investment int64
}

// Analytics is the chart data for a set of filters. The three breakdowns cover entries of
// BreakdownType only (the type filter if set, otherwise EXPENSE), largest first; Monthly
// covers every type, oldest first.
type Analytics struct {
	BreakdownType   string
	ByCategory      []BreakdownItem
	ByPaymentMethod []BreakdownItem
	ByPaidBy        []BreakdownItem
	Monthly         []MonthTotals
}

// Granularity is the size of a period in the spend-over-time charts.
type Granularity string

const (
	GranularityDay   Granularity = "day"
	GranularityWeek  Granularity = "week"
	GranularityMonth Granularity = "month"
)

// MaxSeriesPeriods caps how many periods a series returns, the most recent ones.
var MaxSeriesPeriods = map[Granularity]int{GranularityDay: 92, GranularityWeek: 104, GranularityMonth: 36}

// PeriodSpend is the spend of one subcategory in one period; Period is the period's first day.
type PeriodSpend struct {
	CategoryID      int64
	CategoryName    string
	CategoryColor   string
	SubcategoryID   int64
	SubcategoryName string
	Period          time.Time
	Amount          int64 // paise
}

// SeriesNode is one category or subcategory with its spend per period; Series lines up with
// SpendSeries.Periods.
type SeriesNode struct {
	ID            int64
	Name          string
	Color         string // categories only
	Total         int64  // paise
	Series        []int64
	Subcategories []SeriesNode
}

// SpendSeries is spend over time for one category type: a dense axis of periods (named by
// their first day) and, per category and subcategory, the paise spent in each, largest first.
type SpendSeries struct {
	BreakdownType string
	Granularity   Granularity
	Periods       []time.Time
	Truncated     bool // the range was longer than MaxSeriesPeriods, so only the latest are shown
	Categories    []SeriesNode
}

// Summary groups the totals shown on the dashboard.
type Summary struct {
	YTD      Totals
	Month    Totals
	Filtered Totals
}
