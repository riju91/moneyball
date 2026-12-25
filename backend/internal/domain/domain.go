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

// Payment methods. Payment method on an expense is optional (nil).
var PaymentMethods = []string{"UPI", "CREDIT_CARD", "DEBIT_CARD", "CASH", "NET_BANKING", "WALLET", "OTHER"}

func IsValidPaymentMethod(m string) bool {
	for _, p := range PaymentMethods {
		if p == m {
			return true
		}
	}
	return false
}

// PaymentMethodNone is the filter value matching expenses with no payment method.
const PaymentMethodNone = "NONE"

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
	Type  string `json:"type,omitempty"` // category type (INCOME/EXPENSE/INVESTMENT)
}

// Expense amounts are held in paise.
type Expense struct {
	ID            int64
	Date          time.Time // date only (UTC midnight)
	PaymentMethod *string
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
	Date          time.Time
	PaymentMethod *string
	AmountPaise   int64
	CategoryID    int64
	SubcategoryID int64
	Description   string
}

const (
	SortDateDesc   = "date_desc"
	SortDateAsc    = "date_asc"
	SortAmountDesc = "amount_desc"
	SortAmountAsc  = "amount_asc"
)

type ExpenseFilter struct {
	CategoryID    *int64
	SubcategoryID *int64
	DateFrom      *time.Time
	DateTo        *time.Time
	PaymentMethod *string // a method, or PaymentMethodNone
	Sort          string
	Page          int
	PageSize      int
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
	PaymentMethod *string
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
	PaymentMethod *string
	AmountPaise   int64
	CategoryID    int64
	SubcategoryID int64
	Description   string
	Occurrences   *int
	EndDate       *time.Time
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

// ExpenseService holds expense business rules.
type ExpenseService interface {
	Create(ctx context.Context, in ExpenseInput) (*Expense, error)
	Get(ctx context.Context, id int64) (*Expense, error)
	Update(ctx context.Context, id int64, in ExpenseInput) (*Expense, error)
	Delete(ctx context.Context, id int64) error
	List(ctx context.Context, f ExpenseFilter) (*ExpensePage, error)
	// Summary returns year-to-date, current-month and filtered totals relative to today.
	Summary(ctx context.Context, f ExpenseFilter, today time.Time) (*Summary, error)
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

// Summary groups the totals shown on the dashboard.
type Summary struct {
	YTD      Totals
	Month    Totals
	Filtered Totals
}
