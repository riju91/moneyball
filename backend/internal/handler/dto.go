// Package handler contains the HTTP layer.
package handler

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"moneyball/backend/internal/domain"
)

const dateLayout = "2006-01-02"

// Rupees marshals paise as a JSON number with two decimals, e.g. 450.50.
type Rupees int64

func (r Rupees) MarshalJSON() ([]byte, error) {
	sign := ""
	v := int64(r)
	if v < 0 {
		sign, v = "-", -v
	}
	return []byte(fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)), nil
}

var amountRe = regexp.MustCompile(`^-?\d+(\.\d{1,2})?$`)

// parseRupees converts a decimal string with at most 2 decimals to paise.
func parseRupees(s string) (int64, error) {
	if !amountRe.MatchString(s) {
		return 0, fmt.Errorf("amount must be a number with at most 2 decimal places")
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > 1<<50 {
		return 0, fmt.Errorf("amount is too large")
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	p := w*100 + f
	if neg {
		p = -p
	}
	return p, nil
}

// expenseRequest is the create/update payload.
type expenseRequest struct {
	Date            string      `json:"date"`
	PaymentMethodID *int64      `json:"paymentMethodId"`
	PaidByID        *int64      `json:"paidById"`
	Amount          json.Number `json:"amount"`
	CategoryID      int64       `json:"categoryId"`
	SubcategoryID   int64       `json:"subcategoryId"`
	Description     string      `json:"description"`
}

// toInput converts the request into a domain input, reporting format errors.
func (r expenseRequest) toInput() (domain.ExpenseInput, *domain.ValidationError) {
	ve := domain.NewValidationError()
	in := domain.ExpenseInput{
		PaymentMethodID: r.PaymentMethodID,
		PaidByID:        r.PaidByID,
		CategoryID:      r.CategoryID,
		SubcategoryID:   r.SubcategoryID,
		Description:     strings.TrimSpace(r.Description),
	}
	if r.Date == "" {
		ve.Add("date", "date is required")
	} else if d, err := time.Parse(dateLayout, r.Date); err != nil {
		ve.Add("date", "date must be in YYYY-MM-DD format")
	} else {
		in.Date = d
	}
	if r.Amount == "" {
		ve.Add("amount", "amount is required")
	} else if p, err := parseRupees(r.Amount.String()); err != nil {
		ve.Add("amount", err.Error())
	} else {
		in.AmountPaise = p
	}
	return in, ve
}

type expenseResponse struct {
	ID                 int64       `json:"id"`
	Date               string      `json:"date"`
	PaymentMethod      *domain.Ref `json:"paymentMethod"`
	PaidBy             *domain.Ref `json:"paidBy"`
	Amount             Rupees      `json:"amount"`
	Category           domain.Ref  `json:"category"`
	Subcategory        domain.Ref  `json:"subcategory"`
	Description        string      `json:"description"`
	CreatedAt          time.Time   `json:"createdAt"`
	UpdatedAt          time.Time   `json:"updatedAt"`
	RecurringExpenseID *int64      `json:"recurringExpenseId"`
}

func toExpenseResponse(e *domain.Expense) expenseResponse {
	return expenseResponse{
		ID: e.ID, Date: e.Date.Format(dateLayout), PaymentMethod: e.PaymentMethod, PaidBy: e.PaidBy,
		Amount: Rupees(e.AmountPaise), Category: e.Category, Subcategory: e.Subcategory,
		Description: e.Description, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
		RecurringExpenseID: e.RecurringExpenseID,
	}
}

type expenseListResponse struct {
	Items       []expenseResponse `json:"items"`
	Page        int               `json:"page"`
	PageSize    int               `json:"pageSize"`
	TotalItems  int               `json:"totalItems"`
	TotalPages  int               `json:"totalPages"`
	TotalAmount Rupees            `json:"totalAmount"`
}

type categoryRequest struct {
	Name  string `json:"name"`
	Color string `json:"color"`
	Type  string `json:"type"`
}

type totalsResponse struct {
	Income     Rupees `json:"income"`
	Expense    Rupees `json:"expense"`
	Investment Rupees `json:"investment"`
	Savings    Rupees `json:"savings"`
}

func toTotals(t domain.Totals) totalsResponse {
	return totalsResponse{Rupees(t.Income), Rupees(t.Expense), Rupees(t.Investment), Rupees(t.Savings())}
}

type summaryResponse struct {
	YTD      totalsResponse `json:"ytd"`
	Month    totalsResponse `json:"month"`
	Filtered totalsResponse `json:"filtered"`
}

type breakdownResponse struct {
	ID     *int64 `json:"id"` // null = not specified
	Name   string `json:"name"`
	Color  string `json:"color,omitempty"`
	Amount Rupees `json:"amount"`
	Count  int    `json:"count"`
}

type monthResponse struct {
	Month      string `json:"month"` // YYYY-MM
	Income     Rupees `json:"income"`
	Expense    Rupees `json:"expense"`
	Investment Rupees `json:"investment"`
}

type analyticsResponse struct {
	BreakdownType   string              `json:"breakdownType"`
	ByCategory      []breakdownResponse `json:"byCategory"`
	ByPaymentMethod []breakdownResponse `json:"byPaymentMethod"`
	ByPaidBy        []breakdownResponse `json:"byPaidBy"`
	Monthly         []monthResponse     `json:"monthly"`
}

func toBreakdown(items []domain.BreakdownItem) []breakdownResponse {
	out := make([]breakdownResponse, 0, len(items))
	for _, it := range items {
		out = append(out, breakdownResponse{it.ID, it.Name, it.Color, Rupees(it.Amount), it.Count})
	}
	return out
}

func toAnalytics(a *domain.Analytics) analyticsResponse {
	months := make([]monthResponse, 0, len(a.Monthly))
	for _, m := range a.Monthly {
		months = append(months, monthResponse{m.Month, Rupees(m.Income), Rupees(m.Expense), Rupees(m.Investment)})
	}
	return analyticsResponse{a.BreakdownType, toBreakdown(a.ByCategory), toBreakdown(a.ByPaymentMethod), toBreakdown(a.ByPaidBy), months}
}

type subcategoryRequest struct {
	Name string `json:"name"`
}

// ---- recurring expenses ----

type recurringRequest struct {
	StartDate       string      `json:"startDate"`
	Frequency       string      `json:"frequency"`
	Occurrences     *int        `json:"occurrences"`
	EndDate         string      `json:"endDate"`
	PaymentMethodID *int64      `json:"paymentMethodId"`
	PaidByID        *int64      `json:"paidById"`
	Amount          json.Number `json:"amount"`
	CategoryID      int64       `json:"categoryId"`
	SubcategoryID   int64       `json:"subcategoryId"`
	Description     string      `json:"description"`
}

// parseOptionalDate parses an optional YYYY-MM-DD field (blank = absent).
func parseOptionalDate(ve *domain.ValidationError, field, v string) *time.Time {
	if v == "" {
		return nil
	}
	d, err := time.Parse(dateLayout, v)
	if err != nil {
		ve.Add(field, "date must be in YYYY-MM-DD format")
		return nil
	}
	return &d
}

func (r recurringRequest) toInput() (domain.RecurringInput, *domain.ValidationError) {
	base, ve := expenseRequest{Date: r.StartDate, PaymentMethodID: r.PaymentMethodID, PaidByID: r.PaidByID, Amount: r.Amount,
		CategoryID: r.CategoryID, SubcategoryID: r.SubcategoryID, Description: r.Description}.toInput()
	if v, ok := ve.Fields["date"]; ok {
		delete(ve.Fields, "date")
		ve.Add("startDate", v)
	}
	end := parseOptionalDate(ve, "endDate", r.EndDate)
	return domain.RecurringInput{ExpenseInput: base, Frequency: r.Frequency, Occurrences: r.Occurrences, EndDate: end}, ve
}

type recurringUpdateRequest struct {
	PaymentMethodID *int64      `json:"paymentMethodId"`
	PaidByID        *int64      `json:"paidById"`
	Amount          json.Number `json:"amount"`
	CategoryID      int64       `json:"categoryId"`
	SubcategoryID   int64       `json:"subcategoryId"`
	Description     string      `json:"description"`
	Occurrences     *int        `json:"occurrences"`
	EndDate         string      `json:"endDate"`
}

func (r recurringUpdateRequest) toUpdate() (domain.RecurringUpdate, *domain.ValidationError) {
	// reuse expense parsing with a throwaway date; the date is not part of a bulk edit
	base, ve := expenseRequest{Date: "2000-01-01", PaymentMethodID: r.PaymentMethodID, PaidByID: r.PaidByID, Amount: r.Amount,
		CategoryID: r.CategoryID, SubcategoryID: r.SubcategoryID, Description: r.Description}.toInput()
	end := parseOptionalDate(ve, "endDate", r.EndDate)
	return domain.RecurringUpdate{PaymentMethodID: base.PaymentMethodID, PaidByID: base.PaidByID, AmountPaise: base.AmountPaise,
		CategoryID: base.CategoryID, SubcategoryID: base.SubcategoryID, Description: base.Description,
		Occurrences: r.Occurrences, EndDate: end}, ve
}

type recurringResponse struct {
	ID            int64             `json:"id"`
	Frequency     string            `json:"frequency"`
	StartDate     string            `json:"startDate"`
	EndDate       string            `json:"endDate"`
	Occurrences   int               `json:"occurrences"`
	PaymentMethod *domain.Ref       `json:"paymentMethod"`
	PaidBy        *domain.Ref       `json:"paidBy"`
	Amount        Rupees            `json:"amount"`
	Category      domain.Ref        `json:"category"`
	Subcategory   domain.Ref        `json:"subcategory"`
	Description   string            `json:"description"`
	CreatedAt     time.Time         `json:"createdAt"`
	UpdatedAt     time.Time         `json:"updatedAt"`
	Expenses      []expenseResponse `json:"expenses"`
}

func toRecurringResponse(r *domain.RecurringExpense) recurringResponse {
	out := recurringResponse{
		ID: r.ID, Frequency: r.Frequency, StartDate: r.StartDate.Format(dateLayout), Occurrences: r.Occurrences,
		EndDate:       domain.OccurrenceDate(r.StartDate, r.Frequency, r.Occurrences-1).Format(dateLayout),
		PaymentMethod: r.PaymentMethod, PaidBy: r.PaidBy, Amount: Rupees(r.AmountPaise), Category: r.Category, Subcategory: r.Subcategory,
		Description: r.Description, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		Expenses: make([]expenseResponse, 0, len(r.Expenses)),
	}
	for i := range r.Expenses {
		out.Expenses = append(out.Expenses, toExpenseResponse(&r.Expenses[i]))
	}
	return out
}

// ---- participants and payment methods ----

type participantRequest struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type paymentMethodRequest struct {
	Type        string `json:"type"`
	BankName    string `json:"bankName"`
	Last4       string `json:"last4"`
	Nickname    string `json:"nickname"`
	BelongsToID *int64 `json:"belongsToId"`
	ExpiryDate  string `json:"expiryDate"`
	IsActive    *bool  `json:"isActive"` // defaults to true when omitted
}

func (r paymentMethodRequest) toInput() (domain.PaymentMethodInput, *domain.ValidationError) {
	ve := domain.NewValidationError()
	in := domain.PaymentMethodInput{
		Type: r.Type, BankName: r.BankName, Last4: r.Last4, Nickname: r.Nickname,
		BelongsToID: r.BelongsToID, IsActive: r.IsActive == nil || *r.IsActive,
	}
	in.ExpiryDate = parseOptionalDate(ve, "expiryDate", r.ExpiryDate)
	return in, ve
}

type paymentMethodResponse struct {
	ID         int64       `json:"id"`
	Type       string      `json:"type"`
	Name       string      `json:"name"` // display label
	BankName   string      `json:"bankName"`
	Last4      string      `json:"last4"`
	Nickname   string      `json:"nickname"`
	BelongsTo  *domain.Ref `json:"belongsTo"`
	ExpiryDate *string     `json:"expiryDate"`
	IsActive   bool        `json:"isActive"`
	CreatedAt  time.Time   `json:"createdAt"`
	UpdatedAt  time.Time   `json:"updatedAt"`
}

func toPaymentMethodResponse(m *domain.PaymentMethod) paymentMethodResponse {
	out := paymentMethodResponse{
		ID: m.ID, Type: m.Type, Name: m.Label(), BankName: m.BankName, Last4: m.Last4, Nickname: m.Nickname,
		BelongsTo: m.BelongsTo, IsActive: m.IsActive, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
	if m.ExpiryDate != nil {
		d := m.ExpiryDate.Format(dateLayout)
		out.ExpiryDate = &d
	}
	return out
}

type seriesNodeResponse struct {
	ID            int64                `json:"id"`
	Name          string               `json:"name"`
	Color         string               `json:"color,omitempty"`
	Total         Rupees               `json:"total"`
	Series        []Rupees             `json:"series"`
	Subcategories []seriesNodeResponse `json:"subcategories,omitempty"`
}

type spendSeriesResponse struct {
	BreakdownType string               `json:"breakdownType"`
	Granularity   string               `json:"granularity"`
	Periods       []string             `json:"periods"` // each period's first day, YYYY-MM-DD
	Truncated     bool                 `json:"truncated"`
	Categories    []seriesNodeResponse `json:"categories"`
}

func toSeriesNode(n domain.SeriesNode) seriesNodeResponse {
	series := make([]Rupees, len(n.Series))
	for i, v := range n.Series {
		series[i] = Rupees(v)
	}
	var subs []seriesNodeResponse
	for _, s := range n.Subcategories {
		subs = append(subs, toSeriesNode(s))
	}
	return seriesNodeResponse{n.ID, n.Name, n.Color, Rupees(n.Total), series, subs}
}

func toSpendSeries(s *domain.SpendSeries) spendSeriesResponse {
	periods := make([]string, len(s.Periods))
	for i, p := range s.Periods {
		periods[i] = p.Format("2006-01-02")
	}
	cats := make([]seriesNodeResponse, 0, len(s.Categories))
	for _, c := range s.Categories {
		cats = append(cats, toSeriesNode(c))
	}
	return spendSeriesResponse{s.BreakdownType, string(s.Granularity), periods, s.Truncated, cats}
}
