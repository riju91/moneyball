package handler

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"moneyball/backend/internal/domain"
)

// exportPageSize is how many rows are read per query while streaming an export.
const exportPageSize = 100

var exportHeader = []string{"ID", "Date", "Type", "Category", "Subcategory", "Payment method", "Paid by", "Amount (INR)", "Description", "Recurring"}

// safeCell stops spreadsheet formula injection: a text cell that starts with = + - @ (or a
// tab / carriage return) would be run as a formula by Excel and Sheets, so it is prefixed
// with an apostrophe. Only free text is passed through this; numbers and dates are not.
func safeCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

func typeName(t string) string {
	switch t {
	case domain.TypeIncome:
		return "Income"
	case domain.TypeInvestment:
		return "Investment"
	default:
		return "Expense"
	}
}

func exportRow(e *domain.Expense) []string {
	method, payer, recurring := "", "", "No"
	if e.PaymentMethod != nil {
		method = e.PaymentMethod.Name
	}
	if e.PaidBy != nil {
		payer = e.PaidBy.Name
	}
	if e.RecurringExpenseID != nil {
		recurring = "Yes"
	}
	return []string{
		strconv.FormatInt(e.ID, 10), e.Date.Format(dateLayout), typeName(e.Category.Type),
		safeCell(e.Category.Name), safeCell(e.Subcategory.Name), safeCell(method), safeCell(payer),
		fmt.Sprintf("%d.%02d", e.AmountPaise/100, e.AmountPaise%100), safeCell(e.Description), recurring,
	}
}

// exportExpenses streams every entry matching the list filters (page and pageSize are
// ignored) as a UTF-8 CSV download, in the requested sort order.
func (h *Handler) exportExpenses(w http.ResponseWriter, r *http.Request) {
	f, ve := parseFilter(r)
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	f.Page, f.PageSize = 1, exportPageSize

	// read the first page before sending headers so a bad request or a database error is
	// still a proper JSON error instead of a broken download
	page, err := h.Expenses.List(r.Context(), f)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}

	name := "moneyball-expenses-" + time.Now().UTC().Format(dateLayout) + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte("\xEF\xBB\xBF")) // UTF-8 byte order mark so Excel reads ₹ and accents correctly

	cw := csv.NewWriter(w)
	_ = cw.Write(exportHeader)
	sent := 0
	for {
		for i := range page.Items {
			_ = cw.Write(exportRow(&page.Items[i]))
		}
		sent += len(page.Items)
		if len(page.Items) < exportPageSize || sent >= page.Total {
			break
		}
		f.Page++
		if page, err = h.Expenses.List(r.Context(), f); err != nil {
			// headers are gone: abort the connection so the client sees a failed download
			// rather than a CSV that looks complete but is cut short
			h.Logger.Error("export aborted", "err", err, "rows_sent", sent)
			panic(http.ErrAbortHandler)
		}
	}
	cw.Flush()
}
