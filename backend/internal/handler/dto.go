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
	Date          string      `json:"date"`
	PaymentMethod *string     `json:"paymentMethod"`
	Amount        json.Number `json:"amount"`
	CategoryID    int64       `json:"categoryId"`
	SubcategoryID int64       `json:"subcategoryId"`
	Description   string      `json:"description"`
}

// toInput converts the request into a domain input, reporting format errors.
func (r expenseRequest) toInput() (domain.ExpenseInput, *domain.ValidationError) {
	ve := domain.NewValidationError()
	in := domain.ExpenseInput{
		PaymentMethod: r.PaymentMethod,
		CategoryID:    r.CategoryID,
		SubcategoryID: r.SubcategoryID,
		Description:   strings.TrimSpace(r.Description),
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
	ID            int64      `json:"id"`
	Date          string     `json:"date"`
	PaymentMethod *string    `json:"paymentMethod"`
	Amount        Rupees     `json:"amount"`
	Category      domain.Ref `json:"category"`
	Subcategory   domain.Ref `json:"subcategory"`
	Description   string     `json:"description"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

func toExpenseResponse(e *domain.Expense) expenseResponse {
	return expenseResponse{
		ID: e.ID, Date: e.Date.Format(dateLayout), PaymentMethod: e.PaymentMethod,
		Amount: Rupees(e.AmountPaise), Category: e.Category, Subcategory: e.Subcategory,
		Description: e.Description, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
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
}

type subcategoryRequest struct {
	Name string `json:"name"`
}
