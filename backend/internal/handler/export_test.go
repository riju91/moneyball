package handler

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"moneyball/backend/internal/domain"
)

// pagedExpenses serves n generated rows page by page, like the real service does.
type pagedExpenses struct {
	*fakeExpenses
	n        int
	calls    []domain.ExpenseFilter
	failFrom int // fail every call from this 1-based call number on (0 = never)
	custom   []domain.Expense
}

func (p *pagedExpenses) List(_ context.Context, f domain.ExpenseFilter) (*domain.ExpensePage, error) {
	p.calls = append(p.calls, f)
	if p.failFrom > 0 && len(p.calls) >= p.failFrom {
		return nil, errors.New("db down")
	}
	all := p.custom
	if all == nil {
		for i := 1; i <= p.n; i++ {
			all = append(all, domain.Expense{ID: int64(i), Date: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), AmountPaise: int64(i) * 100,
				Category: domain.Ref{Name: "Food", Type: "EXPENSE"}, Subcategory: domain.Ref{Name: "Dining"}})
		}
	}
	lo := (f.Page - 1) * f.PageSize
	if lo > len(all) {
		lo = len(all)
	}
	hi := lo + f.PageSize
	if hi > len(all) {
		hi = len(all)
	}
	return &domain.ExpensePage{Items: all[lo:hi], Total: len(all)}, nil
}

func exportRouter(p *pagedExpenses) http.Handler {
	p.fakeExpenses = &fakeExpenses{}
	return NewRouter(Deps{Auth: testAuth(), Expenses: p, Categories: fakeCats{}})
}

func parseCSV(t *testing.T, body string) [][]string {
	t.Helper()
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatalf("not valid csv: %v\n%s", err, body)
	}
	return rows
}

func TestExportHeadersBOMAndColumns(t *testing.T) {
	id := int64(4)
	p := &pagedExpenses{custom: []domain.Expense{{
		ID: 7, Date: time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC), AmountPaise: 123456,
		Category: domain.Ref{Name: "Salary", Type: "INCOME"}, Subcategory: domain.Ref{Name: "Monthly"},
		PaymentMethod: &domain.Ref{Name: "HDFC ••1234"}, PaidBy: &domain.Ref{Name: "Riju"}, Description: "March", RecurringExpenseID: &id,
	}, {
		ID: 8, Date: time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC), AmountPaise: 5,
		Category: domain.Ref{Name: "Food"}, Subcategory: domain.Ref{Name: "Dining"},
	}}}
	rec := do(t, exportRouter(p), "GET", "/api/v1/expenses/export", "")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Errorf("content type %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="moneyball-expenses-`) || !strings.HasSuffix(cd, `.csv"`) {
		t.Errorf("content disposition %q", cd)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("exports contain personal data and must not be cached")
	}
	if !strings.HasPrefix(rec.Body.String(), "\xEF\xBB\xBF") {
		t.Error("missing UTF-8 byte order mark")
	}
	rows := parseCSV(t, rec.Body.String())
	want := [][]string{
		{"ID", "Date", "Type", "Category", "Subcategory", "Payment method", "Paid by", "Amount (INR)", "Description", "Recurring"},
		{"7", "2026-03-04", "Income", "Salary", "Monthly", "HDFC ••1234", "Riju", "1234.56", "March", "Yes"},
		{"8", "2026-03-05", "Expense", "Food", "Dining", "", "", "0.05", "", "No"}, // missing method/payer are blank, 5 paise = 0.05
	}
	if len(rows) != len(want) {
		t.Fatalf("rows: %v", rows)
	}
	for i := range want {
		if strings.Join(rows[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("row %d:\n got %q\nwant %q", i, rows[i], want[i])
		}
	}
}

func TestExportEmptyResultIsJustTheHeader(t *testing.T) {
	rec := do(t, exportRouter(&pagedExpenses{n: 0}), "GET", "/api/v1/expenses/export", "")
	if rows := parseCSV(t, rec.Body.String()); rec.Code != 200 || len(rows) != 1 {
		t.Errorf("%d %v", rec.Code, rows)
	}
}

func TestExportReadsEveryPageAndIgnoresPaging(t *testing.T) {
	p := &pagedExpenses{n: 250}
	rec := do(t, exportRouter(p), "GET", "/api/v1/expenses/export?page=2&pageSize=5&sort=amount_desc", "")
	rows := parseCSV(t, rec.Body.String())
	if len(rows) != 251 { // header + 250
		t.Fatalf("want all 250 rows, got %d", len(rows)-1)
	}
	seen := map[string]bool{}
	for _, r := range rows[1:] {
		if seen[r[0]] {
			t.Fatalf("duplicate row %s", r[0])
		}
		seen[r[0]] = true
	}
	if len(p.calls) != 3 || p.calls[0].Page != 1 || p.calls[2].Page != 3 {
		t.Errorf("expected 3 pages of 100 starting at 1, got %+v", p.calls)
	}
	for _, c := range p.calls {
		if c.PageSize != exportPageSize {
			t.Errorf("page size %d", c.PageSize)
		}
		if c.Sort != "amount_desc" {
			t.Errorf("sort should be honoured: %q", c.Sort)
		}
	}
	// exactly one full page must not trigger a pointless extra query
	p = &pagedExpenses{n: 100}
	do(t, exportRouter(p), "GET", "/api/v1/expenses/export", "")
	if len(p.calls) != 1 {
		t.Errorf("100 rows should need one query, got %d", len(p.calls))
	}
}

func TestExportPassesFilters(t *testing.T) {
	p := &pagedExpenses{n: 1}
	do(t, exportRouter(p), "GET", "/api/v1/expenses/export?categoryType=income&categoryId=2&subcategoryId=5&dateFrom=2026-01-01&dateTo=2026-01-31&paymentMethodId=none&paidById=1", "")
	f := p.calls[0]
	if f.CategoryType != "INCOME" || f.CategoryID == nil || *f.CategoryID != 2 || f.SubcategoryID == nil || f.DateFrom == nil || f.DateTo == nil || !f.NoPaymentMethod || f.PaidByID == nil {
		t.Errorf("filters not applied: %+v", f)
	}
}

func TestExportEscapingAndFormulaInjection(t *testing.T) {
	p := &pagedExpenses{custom: []domain.Expense{{
		ID: 1, Date: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), AmountPaise: 100,
		Category:      domain.Ref{Name: `=HYPERLINK("http://evil")`, Type: "EXPENSE"},
		Subcategory:   domain.Ref{Name: "+1+1"},
		PaymentMethod: &domain.Ref{Name: "@SUM(A1)"}, PaidBy: &domain.Ref{Name: "-2+3"},
		Description: "lunch, \"team\"\nsecond line",
	}, {
		ID: 2, Date: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), AmountPaise: 100,
		Category: domain.Ref{Name: "Food"}, Subcategory: domain.Ref{Name: "Dining"}, Description: "\t=cmd|' /C calc'!A0",
	}}}
	rec := do(t, exportRouter(p), "GET", "/api/v1/expenses/export", "")
	rows := parseCSV(t, rec.Body.String())
	r1 := rows[1]
	if r1[3] != `'=HYPERLINK("http://evil")` || r1[4] != "'+1+1" || r1[5] != "'@SUM(A1)" || r1[6] != "'-2+3" {
		t.Errorf("formula cells must be neutralised: %q", r1)
	}
	if r1[8] != "lunch, \"team\"\nsecond line" { // commas, quotes and newlines round-trip through CSV quoting
		t.Errorf("description mangled: %q", r1[8])
	}
	if rows[2][8] != "'\t=cmd|' /C calc'!A0" {
		t.Errorf("leading tab must be neutralised: %q", rows[2][8])
	}
	// numbers and dates are never altered
	if r1[0] != "1" || r1[1] != "2026-01-01" || r1[7] != "1.00" {
		t.Errorf("structured cells changed: %q", r1)
	}
}

func TestSafeCell(t *testing.T) {
	for in, want := range map[string]string{"": "", "plain": "plain", "=1": "'=1", "+1": "'+1", "-1": "'-1", "@x": "'@x", "\tx": "'\tx", "\rx": "'\rx", "a=b": "a=b", "'=1": "'=1"} {
		if got := safeCell(in); got != want {
			t.Errorf("safeCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExportErrors(t *testing.T) {
	r := exportRouter(&pagedExpenses{n: 1})
	if rec := do(t, r, "GET", "/api/v1/expenses/export?dateFrom=nope", ""); rec.Code != 400 || strings.Contains(rec.Header().Get("Content-Type"), "csv") {
		t.Errorf("bad filter should be a JSON 400, got %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	// a failure on the first read is still a normal error response
	rec := do(t, exportRouter(&pagedExpenses{n: 1, failFrom: 1}), "GET", "/api/v1/expenses/export", "")
	if rec.Code != 500 || strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Errorf("first-page failure: %d %v", rec.Code, rec.Header())
	}
}

func TestExportMidStreamFailureAbortsTheDownload(t *testing.T) {
	srv := httptest.NewServer(exportRouter(&pagedExpenses{n: 250, failFrom: 2}))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/api/v1/expenses/export", nil)
	req.AddCookie(&http.Cookie{Name: "mb_session", Value: tokAdmin})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return // the connection was dropped before headers: also a visible failure
	}
	defer resp.Body.Close()
	if _, err = io.ReadAll(resp.Body); err == nil {
		t.Error("a CSV cut short by a database error must not look complete (the connection should be aborted)")
	}
}

func TestExportRequiresSignIn(t *testing.T) {
	p := &pagedExpenses{n: 1}
	p.fakeExpenses = &fakeExpenses{}
	r := NewRouter(Deps{Auth: testAuth(), Expenses: p, Categories: fakeCats{}})
	if rec := doAs(t, r, "", "GET", "/api/v1/expenses/export", ""); rec.Code != 401 {
		t.Errorf("export must be protected: %d", rec.Code)
	}
	if rec := doAs(t, r, "not-a-real-token", "GET", "/api/v1/expenses/export", ""); rec.Code != 401 {
		t.Errorf("an unknown session must not export: %d", rec.Code)
	}
	if rec := doAs(t, r, tokUser, "GET", "/api/v1/expenses/export", ""); rec.Code != 200 {
		t.Errorf("a participant can export their account: %d", rec.Code)
	}
}
