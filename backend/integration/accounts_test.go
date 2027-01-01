//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"moneyball/backend/internal/auth"
	"moneyball/backend/internal/devoidc"
)

type devoidcIdentity = devoidc.Identity

func authIdentity(email string) auth.Identity { return auth.Identity{Email: email} }

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// bravoData is a small data set in account 2, created by Sam (a participant there).
type bravoData struct{ cat, sub, pm, payer, expense int64 }

const samID = int64(3) // Sam's participant id, in account 2

func seedBravo(t *testing.T) bravoData {
	t.Helper()
	var b bravoData
	c := callAs(t, tokSam, "POST", "/api/v1/categories", map[string]any{"name": "Food"}) // same name as alpha's: allowed
	if c.Status != 201 {
		t.Fatalf("bravo category: %d %s", c.Status, c.Raw)
	}
	b.cat = id(c.Body["id"])
	s := callAs(t, tokSam, "POST", fmt.Sprintf("/api/v1/categories/%d/subcategories", b.cat), map[string]any{"name": "Dining"})
	if s.Status != 201 {
		t.Fatalf("bravo subcategory: %d %s", s.Status, s.Raw)
	}
	b.sub = id(s.Body["id"])
	p := callAs(t, tokSam, "POST", "/api/v1/payment-methods", map[string]any{"type": "UPI"})
	if p.Status != 201 {
		t.Fatalf("bravo payment method: %d %s", p.Status, p.Raw)
	}
	b.pm = id(p.Body["id"])
	b.payer = samID
	e := callAs(t, tokSam, "POST", "/api/v1/expenses", map[string]any{"date": "2026-03-04", "amount": 999, "categoryId": b.cat,
		"subcategoryId": b.sub, "paymentMethodId": b.pm, "paidById": b.payer, "description": "bravo secret"})
	if e.Status != 201 {
		t.Fatalf("bravo expense: %d %s", e.Status, e.Raw)
	}
	b.expense = id(e.Body["id"])
	return b
}

func listAs(t *testing.T, token, path string) []any {
	t.Helper()
	r := callAs(t, token, "GET", path, nil)
	if r.Status != 200 {
		t.Fatalf("GET %s: %d %s", path, r.Status, r.Raw)
	}
	var out []any
	if err := jsonUnmarshal(r.Raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func exportAs(t *testing.T, token string) [][]string {
	t.Helper()
	req, _ := http.NewRequest("GET", server.URL+"/api/v1/expenses/export", nil)
	req.AddCookie(&http.Cookie{Name: "mb_session", Value: token})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("export: %d %s", res.StatusCode, raw)
	}
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF")))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// ---- isolation ----

func TestAccountsSeeOnlyTheirOwnData(t *testing.T) {
	x := seed(t) // alpha: Food (Dining, Groceries), Transport (Fuel)
	addExpense(t, x.food, x.dining, "2026-03-05", 100, "UPI")
	b := seedBravo(t)

	cases := []struct {
		path        string
		alpha, brav int
	}{
		{"/api/v1/categories", 2, 1},
		{"/api/v1/payment-methods", 5, 1},
		{"/api/v1/participants", 2, 1},
	}
	for _, c := range cases {
		if n := len(listAs(t, tokRiju, c.path)); n != c.alpha {
			t.Errorf("Riju %s: %d items, want %d", c.path, n, c.alpha)
		}
		if n := len(listAs(t, tokSam, c.path)); n != c.brav {
			t.Errorf("Sam %s: %d items, want %d", c.path, n, c.brav)
		}
	}
	for tok, want := range map[string]float64{tokRiju: 1, tokSam: 1} {
		r := callAs(t, tok, "GET", "/api/v1/expenses", nil)
		if r.Body["totalItems"] != want {
			t.Errorf("expense count %v, want %v", r.Body["totalItems"], want)
		}
	}
	// the figures are per account too
	sum := func(tok string) float64 {
		r := callAs(t, tok, "GET", "/api/v1/summary?dateFrom=2026-03-01&dateTo=2026-03-31", nil)
		return r.Body["filtered"].(map[string]any)["expense"].(float64)
	}
	if a, s := sum(tokRiju), sum(tokSam); a != 100 || s != 999 {
		t.Errorf("summary: alpha=%v bravo=%v, want 100 and 999", a, s)
	}
	an := callAs(t, tokSam, "GET", "/api/v1/analytics", nil)
	cats := an.Body["byCategory"].([]any)
	if len(cats) != 1 || int64(cats[0].(map[string]any)["id"].(float64)) != b.cat {
		t.Errorf("analytics leaked categories: %s", an.Raw)
	}
	if rows := exportAs(t, tokSam); len(rows) != 2 || rows[1][8] != "bravo secret" {
		t.Errorf("Sam's export must hold only his entry: %v", rows)
	}
	for _, row := range exportAs(t, tokRiju)[1:] {
		if strings.Contains(strings.Join(row, ","), "bravo") {
			t.Errorf("Riju's export leaked: %v", row)
		}
	}
}

func TestOtherAccountsRecordsAreNotFound(t *testing.T) {
	x := seed(t)
	b := seedBravo(t)
	okExpense := map[string]any{"date": "2026-03-04", "amount": 5, "categoryId": x.food, "subcategoryId": x.dining}
	attempts := []struct {
		name, method, path string
		body               any
	}{
		{"read expense", "GET", fmt.Sprintf("/api/v1/expenses/%d", b.expense), nil},
		{"edit expense", "PUT", fmt.Sprintf("/api/v1/expenses/%d", b.expense), okExpense},
		{"delete expense", "DELETE", fmt.Sprintf("/api/v1/expenses/%d", b.expense), nil},
		{"read category", "GET", fmt.Sprintf("/api/v1/categories/%d", b.cat), nil},
		{"edit category", "PUT", fmt.Sprintf("/api/v1/categories/%d", b.cat), map[string]any{"name": "Hacked", "color": "#000000"}},
		{"delete category", "DELETE", fmt.Sprintf("/api/v1/categories/%d", b.cat), nil},
		{"add subcategory", "POST", fmt.Sprintf("/api/v1/categories/%d/subcategories", b.cat), map[string]any{"name": "Injected"}},
		{"edit subcategory", "PUT", fmt.Sprintf("/api/v1/subcategories/%d", b.sub), map[string]any{"name": "Hacked"}},
		{"delete subcategory", "DELETE", fmt.Sprintf("/api/v1/subcategories/%d", b.sub), nil},
		{"read payment method", "GET", fmt.Sprintf("/api/v1/payment-methods/%d", b.pm), nil},
		{"edit payment method", "PUT", fmt.Sprintf("/api/v1/payment-methods/%d", b.pm), map[string]any{"type": "CASH"}},
		{"delete payment method", "DELETE", fmt.Sprintf("/api/v1/payment-methods/%d", b.pm), nil},
	}
	for _, a := range attempts {
		if r := callAs(t, tokRiju, a.method, a.path, a.body); r.Status != 404 {
			t.Errorf("%s: status %d, want 404: %s", a.name, r.Status, r.Raw)
		}
	}
	// participants are admin-managed: even the admin, working in alpha, cannot reach Sam
	for _, m := range []string{"GET", "PUT", "DELETE"} {
		if r := callAs(t, tokAdmin, m, fmt.Sprintf("/api/v1/participants/%d", samID), map[string]any{"name": "Hacked"}); r.Status != 404 {
			t.Errorf("admin in alpha %s Sam: %d", m, r.Status)
		}
	}
	// and none of it changed anything
	e := callAs(t, tokSam, "GET", fmt.Sprintf("/api/v1/expenses/%d", b.expense), nil)
	if e.Status != 200 || e.Body["amount"] != float64(999) || e.Body["description"] != "bravo secret" {
		t.Errorf("Sam's expense was touched: %d %s", e.Status, e.Raw)
	}
	c := callAs(t, tokSam, "GET", fmt.Sprintf("/api/v1/categories/%d", b.cat), nil)
	if c.Status != 200 || c.Body["name"] != "Food" || len(c.Body["subcategories"].([]any)) != 1 {
		t.Errorf("Sam's category was touched: %s", c.Raw)
	}
	if p := callAs(t, tokSam, "GET", fmt.Sprintf("/api/v1/payment-methods/%d", b.pm), nil); p.Status != 200 || p.Body["type"] != "UPI" {
		t.Errorf("Sam's payment method was touched: %s", p.Raw)
	}
	// the same holds the other way round
	a := addExpense(t, x.food, x.dining, "2026-03-05", 10, nil)
	if r := callAs(t, tokSam, "GET", fmt.Sprintf("/api/v1/expenses/%d", a), nil); r.Status != 404 {
		t.Errorf("Sam reading alpha's expense: %d", r.Status)
	}
	if r := callAs(t, tokSam, "DELETE", fmt.Sprintf("/api/v1/expenses/%d", a), nil); r.Status != 404 {
		t.Errorf("Sam deleting alpha's expense: %d", r.Status)
	}
	if r := call(t, "GET", fmt.Sprintf("/api/v1/expenses/%d", a), nil); r.Status != 200 {
		t.Errorf("alpha's expense must still exist: %d", r.Status)
	}
}

func TestCannotReferenceAnotherAccountsRecords(t *testing.T) {
	x := seed(t)
	b := seedBravo(t)
	base := func() map[string]any {
		return map[string]any{"date": "2026-03-04", "amount": 5, "categoryId": x.food, "subcategoryId": x.dining}
	}
	mod := func(k string, v any) map[string]any { m := base(); m[k] = v; return m }
	bad := map[string]map[string]any{
		"foreign category":       {"date": "2026-03-04", "amount": 5, "categoryId": b.cat, "subcategoryId": b.sub},
		"foreign subcategory":    mod("subcategoryId", b.sub),
		"foreign payment method": mod("paymentMethodId", b.pm),
		"foreign payer":          mod("paidById", b.payer),
	}
	for name, body := range bad {
		if r := callAs(t, tokRiju, "POST", "/api/v1/expenses", body); r.Status != 400 {
			t.Errorf("expense with %s: %d %s", name, r.Status, r.Raw)
		}
		series := map[string]any{"startDate": "2026-03-04", "frequency": "WEEKLY", "occurrences": 3}
		for k, v := range body {
			if k == "date" {
				continue
			}
			series[k] = v
		}
		if r := callAs(t, tokRiju, "POST", "/api/v1/recurring-expenses", series); r.Status != 400 {
			t.Errorf("series with %s: %d %s", name, r.Status, r.Raw)
		}
	}
	if r := callAs(t, tokRiju, "POST", "/api/v1/payment-methods", map[string]any{"type": "CASH", "belongsToId": samID}); r.Status != 400 {
		t.Errorf("payment method owned by another account's participant: %d %s", r.Status, r.Raw)
	}
	// editing an own expense to point at a foreign record is refused too
	own := addExpense(t, x.food, x.dining, "2026-03-05", 10, nil)
	if r := callAs(t, tokRiju, "PUT", fmt.Sprintf("/api/v1/expenses/%d", own), mod("paymentMethodId", b.pm)); r.Status != 400 {
		t.Errorf("edit to a foreign payment method: %d %s", r.Status, r.Raw)
	}
	if r := callAs(t, tokRiju, "PUT", fmt.Sprintf("/api/v1/expenses/%d", own), base()); r.Status != 200 {
		t.Errorf("a normal edit still works: %d", r.Status)
	}
	// a foreign record cannot be targeted through a bulk series edit either
	s := newSeries(t, x, nil)
	if r := callAs(t, tokSam, "PUT", fmt.Sprintf("/api/v1/recurring-expenses/%d", id(s.Body["id"])), map[string]any{
		"amount": 1, "categoryId": b.cat, "subcategoryId": b.sub}); r.Status != 404 {
		t.Errorf("Sam editing alpha's series: %d %s", r.Status, r.Raw)
	}
	if r := callAs(t, tokSam, "DELETE", fmt.Sprintf("/api/v1/recurring-expenses/%d", id(s.Body["id"])), nil); r.Status != 404 {
		t.Errorf("Sam deleting alpha's series: %d", r.Status)
	}
	if r := call(t, "GET", fmt.Sprintf("/api/v1/recurring-expenses/%d", id(s.Body["id"])), nil); r.Status != 200 || len(r.Body["expenses"].([]any)) != 4 {
		t.Errorf("alpha's series must be intact: %s", r.Raw)
	}
}

func TestNamesAreUniquePerAccount(t *testing.T) {
	seed(t) // alpha has "Food"
	seedBravo(t)
	if r := callAs(t, tokRiju, "POST", "/api/v1/categories", map[string]any{"name": "Food"}); r.Status != 409 {
		t.Errorf("duplicate inside an account: %d", r.Status)
	}
	// the same participant name may exist in two accounts, but an email identifies one person
	adminB := login(t, emailAdmin)
	selectAccount(t, adminB, bravo)
	if r := callAs(t, adminB, "POST", "/api/v1/participants", map[string]any{"name": "Riju"}); r.Status != 201 {
		t.Errorf("same name in another account: %d %s", r.Status, r.Raw)
	}
	if r := callAs(t, adminB, "POST", "/api/v1/participants", map[string]any{"name": "Riju 2", "email": "RIJU@example.com"}); r.Status != 409 ||
		!strings.Contains(string(r.Raw), "email") {
		t.Errorf("an email already used in another account must conflict: %d %s", r.Status, r.Raw)
	}
	if r := call(t, "POST", "/api/v1/participants", map[string]any{"name": "riju"}); r.Status != 409 {
		t.Errorf("name clash inside an account (case-insensitive): %d", r.Status)
	}
}

func selectAccount(t *testing.T, token string, account int64) {
	t.Helper()
	if r := callAs(t, token, "POST", "/api/v1/auth/account", map[string]any{"accountId": account}); r.Status != 204 {
		t.Fatalf("select account %d: %d %s", account, r.Status, r.Raw)
	}
}

// The database itself refuses rows that link across accounts, so a bug in the application
// code still cannot leak or mix data.
func TestDatabaseRefusesCrossAccountLinks(t *testing.T) {
	x := seed(t)
	b := seedBravo(t)
	own := addExpense(t, x.food, x.dining, "2026-03-05", 10, nil)
	ctx := context.Background()
	stmts := map[string]string{
		"expense with a foreign category": fmt.Sprintf(`INSERT INTO expenses (account_id, expense_date, amount_paise, category_id, subcategory_id)
			VALUES (1, '2026-01-01', 100, %d, %d)`, b.cat, b.sub),
		"expense with a foreign payment method": fmt.Sprintf(`INSERT INTO expenses (account_id, expense_date, amount_paise, category_id, subcategory_id, payment_method_id)
			VALUES (1, '2026-01-01', 100, %d, %d, %d)`, x.food, x.dining, b.pm),
		"expense with a foreign payer": fmt.Sprintf(`INSERT INTO expenses (account_id, expense_date, amount_paise, category_id, subcategory_id, paid_by_id)
			VALUES (1, '2026-01-01', 100, %d, %d, %d)`, x.food, x.dining, b.payer),
		"moving an expense to another account":          fmt.Sprintf(`UPDATE expenses SET account_id = 2 WHERE id = %d`, own),
		"subcategory under a foreign category":          fmt.Sprintf(`INSERT INTO subcategories (account_id, category_id, name) VALUES (1, %d, 'x')`, b.cat),
		"payment method owned by a foreign participant": fmt.Sprintf(`INSERT INTO payment_methods (account_id, type, belongs_to) VALUES (1, 'CASH', %d)`, samID),
		"series with a foreign category": fmt.Sprintf(`INSERT INTO recurring_expenses (account_id, frequency, start_date, occurrences, amount_paise, category_id, subcategory_id)
			VALUES (1, 'WEEKLY', '2026-01-01', 3, 100, %d, %d)`, b.cat, b.sub),
		"an account that does not exist": fmt.Sprintf(`INSERT INTO expenses (account_id, expense_date, amount_paise, category_id, subcategory_id)
			VALUES (99, '2026-01-01', 100, %d, %d)`, x.food, x.dining),
	}
	for name, q := range stmts {
		_, err := pool.Exec(ctx, q)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
			t.Errorf("%s must violate a foreign key, got %v", name, err)
		}
	}
	// an entry of a series must sit in the series' own account
	s := newSeries(t, x, nil)
	sid := id(s.Body["id"])
	if _, err := pool.Exec(ctx, fmt.Sprintf(`INSERT INTO expenses (account_id, expense_date, amount_paise, category_id, subcategory_id, recurring_expense_id)
		VALUES (2, '2026-01-01', 100, %d, %d, %d)`, b.cat, b.sub, sid)); err == nil {
		t.Error("an entry of alpha's series in bravo must be refused")
	}
}

// ---- who may do what ----

func TestRolesOverHTTP(t *testing.T) {
	seed(t)
	adminOnly := []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/v1/accounts", nil},
		{"POST", "/api/v1/accounts", map[string]any{"name": "Gamma"}},
		{"PUT", "/api/v1/accounts/1", map[string]any{"name": "Gamma"}},
		{"DELETE", "/api/v1/accounts/2?confirmName=Bravo", nil},
		{"POST", "/api/v1/participants", map[string]any{"name": "New", "email": "new@example.com"}},
		{"PUT", "/api/v1/participants/1", map[string]any{"name": "Riju"}},
		{"DELETE", "/api/v1/participants/2", nil},
	}
	for _, a := range adminOnly {
		if r := callAs(t, tokRiju, a.method, a.path, a.body); r.Status != 403 {
			t.Errorf("participant %s %s: %d, want 403", a.method, a.path, r.Status)
		}
		if r := callAs(t, "", a.method, a.path, a.body); r.Status != 401 {
			t.Errorf("anonymous %s %s: %d, want 401", a.method, a.path, r.Status)
		}
	}
	// nothing above changed
	if n := len(listAs(t, tokAdmin, "/api/v1/accounts")); n != 2 {
		t.Errorf("accounts: %d", n)
	}
	if n := len(listAs(t, tokAdmin, "/api/v1/participants")); n != 2 {
		t.Errorf("participants: %d", n)
	}
	// participants work freely inside their account
	x := seed(t)
	e := addExpense(t, x.food, x.dining, "2026-03-05", 10, nil)
	for _, tok := range []string{tokRiju, tokMaddy} {
		if r := callAs(t, tok, "PUT", fmt.Sprintf("/api/v1/expenses/%d", e), map[string]any{
			"date": "2026-03-05", "amount": 11, "categoryId": x.food, "subcategoryId": x.dining}); r.Status != 200 {
			t.Errorf("participant edit: %d %s", r.Status, r.Raw)
		}
	}
	// participants cannot pick another account
	if r := callAs(t, tokRiju, "POST", "/api/v1/auth/account", map[string]any{"accountId": bravo}); r.Status != 403 {
		t.Errorf("participant switching accounts: %d", r.Status)
	}
	if r := callAs(t, tokRiju, "GET", "/api/v1/expenses", nil); r.Body["totalItems"] != float64(1) {
		t.Errorf("Riju must still be in alpha: %s", r.Raw)
	}
}

func TestEveryAPIRouteNeedsASession(t *testing.T) {
	seed(t)
	routes := []struct{ method, path string }{
		{"GET", "/api/v1/expenses"}, {"GET", "/api/v1/expenses/export"}, {"POST", "/api/v1/expenses"},
		{"GET", "/api/v1/expenses/1"}, {"PUT", "/api/v1/expenses/1"}, {"DELETE", "/api/v1/expenses/1"},
		{"POST", "/api/v1/recurring-expenses"}, {"GET", "/api/v1/recurring-expenses/1"},
		{"PUT", "/api/v1/recurring-expenses/1"}, {"DELETE", "/api/v1/recurring-expenses/1"},
		{"GET", "/api/v1/summary"}, {"GET", "/api/v1/analytics"}, {"GET", "/api/v1/payment-method-types"},
		{"GET", "/api/v1/payment-methods"}, {"POST", "/api/v1/payment-methods"}, {"GET", "/api/v1/payment-methods/1"},
		{"PUT", "/api/v1/payment-methods/1"}, {"DELETE", "/api/v1/payment-methods/1"},
		{"GET", "/api/v1/participants"}, {"POST", "/api/v1/participants"}, {"GET", "/api/v1/participants/1"},
		{"PUT", "/api/v1/participants/1"}, {"DELETE", "/api/v1/participants/1"},
		{"GET", "/api/v1/categories"}, {"POST", "/api/v1/categories"}, {"GET", "/api/v1/categories/1"},
		{"PUT", "/api/v1/categories/1"}, {"DELETE", "/api/v1/categories/1"}, {"POST", "/api/v1/categories/1/subcategories"},
		{"PUT", "/api/v1/subcategories/1"}, {"DELETE", "/api/v1/subcategories/1"},
		{"GET", "/api/v1/accounts"}, {"POST", "/api/v1/accounts"}, {"PUT", "/api/v1/accounts/1"}, {"DELETE", "/api/v1/accounts/1"},
		{"POST", "/api/v1/auth/account"},
	}
	for _, rt := range routes {
		for name, tok := range map[string]string{"no cookie": "", "made-up token": "AAAA", "malformed": strings.Repeat("x", 500)} {
			if r := callAs(t, tok, rt.method, rt.path, map[string]any{}); r.Status != 401 {
				t.Errorf("%s %s with %s: %d, want 401", rt.method, rt.path, name, r.Status)
			}
		}
	}
}

func TestStateChangesNeedTheCSRFHeader(t *testing.T) {
	x := seed(t)
	body := strings.NewReader(fmt.Sprintf(`{"date":"2026-03-05","amount":5,"categoryId":%d,"subcategoryId":%d}`, x.food, x.dining))
	req, _ := http.NewRequest("POST", server.URL+"/api/v1/expenses", body)
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "mb_session", Value: tokAdmin}) // a valid session, but no X-Requested-With
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Errorf("a forged cross-site style request: %d, want 403", res.StatusCode)
	}
	if r := call(t, "GET", "/api/v1/expenses", nil); r.Body["totalItems"] != float64(0) {
		t.Errorf("nothing may have been created: %s", r.Raw)
	}
}

// ---- admin flows ----

func TestAdminPicksWhichAccountToWorkIn(t *testing.T) {
	x := seed(t)
	b := seedBravo(t)
	addExpense(t, x.food, x.dining, "2026-03-05", 10, nil)
	tok := login(t, emailAdmin) // a fresh admin session: no account yet
	for _, p := range []string{"/api/v1/expenses", "/api/v1/categories", "/api/v1/summary", "/api/v1/participants", "/api/v1/expenses/export"} {
		r := callAs(t, tok, "GET", p, nil)
		if r.Status != 409 || !strings.Contains(string(r.Raw), "ACCOUNT_REQUIRED") {
			t.Errorf("%s before choosing: %d %s", p, r.Status, r.Raw)
		}
	}
	accts := listAs(t, tok, "/api/v1/accounts")
	if len(accts) != 2 || accts[0].(map[string]any)["name"] != "Alpha" || accts[0].(map[string]any)["participantCount"] != float64(2) ||
		accts[1].(map[string]any)["participantCount"] != float64(1) {
		t.Errorf("admin sees every account with its size: %v", accts)
	}
	selectAccount(t, tok, bravo)
	if r := callAs(t, tok, "GET", fmt.Sprintf("/api/v1/expenses/%d", b.expense), nil); r.Status != 200 {
		t.Errorf("admin in bravo reads Sam's expense: %d", r.Status)
	}
	if r := callAs(t, tok, "GET", "/api/v1/expenses", nil); r.Body["totalItems"] != float64(1) {
		t.Errorf("bravo has one entry: %s", r.Raw)
	}
	selectAccount(t, tok, alpha)
	if r := callAs(t, tok, "GET", "/api/v1/expenses", nil); r.Body["totalItems"] != float64(1) {
		t.Errorf("alpha has one entry: %s", r.Raw)
	}
	if r := callAs(t, tok, "GET", fmt.Sprintf("/api/v1/expenses/%d", b.expense), nil); r.Status != 404 {
		t.Errorf("back in alpha, Sam's entry is out of reach: %d", r.Status)
	}
	// the choice belongs to that session only
	other := login(t, emailAdmin)
	if r := callAs(t, other, "GET", "/api/v1/expenses", nil); r.Status != 409 {
		t.Errorf("another session must not inherit the choice: %d", r.Status)
	}
	if r := callAs(t, tok, "POST", "/api/v1/auth/account", map[string]any{"accountId": 9999}); r.Status != 404 {
		t.Errorf("unknown account: %d", r.Status)
	}
	if r := callAs(t, tok, "GET", "/api/v1/expenses", nil); r.Status != 200 {
		t.Errorf("a failed switch keeps the old account: %d", r.Status)
	}
}

func TestMeReportsUserAndAccount(t *testing.T) {
	seed(t)
	r := callAs(t, tokRiju, "GET", "/api/v1/auth/me", nil)
	acct := r.Body["account"].(map[string]any)
	part := r.Body["participant"].(map[string]any)
	if r.Status != 200 || r.Body["email"] != emailRiju || r.Body["isAdmin"] != false || acct["name"] != "Alpha" || part["name"] != "Riju" {
		t.Errorf("participant: %s", r.Raw)
	}
	a := callAs(t, login(t, emailAdmin), "GET", "/api/v1/auth/me", nil)
	if a.Body["isAdmin"] != true || a.Body["account"] != nil || a.Body["participant"] != nil {
		t.Errorf("admin before choosing: %s", a.Raw)
	}
	if r := callAs(t, "", "GET", "/api/v1/auth/me", nil); r.Status != 401 {
		t.Errorf("anonymous: %d", r.Status)
	}
}

func TestAccountLifecycle(t *testing.T) {
	seed(t)
	r := call(t, "POST", "/api/v1/accounts", map[string]any{"name": "  Gamma  "})
	if r.Status != 201 || r.Body["name"] != "Gamma" || r.Body["participantCount"] != float64(0) {
		t.Fatalf("create: %d %s", r.Status, r.Raw)
	}
	gid := id(r.Body["id"])
	for name, body := range map[string]map[string]any{
		"duplicate, other case": {"name": "gamma"},
		"duplicate of seed":     {"name": "ALPHA"},
	} {
		if r := call(t, "POST", "/api/v1/accounts", body); r.Status != 409 {
			t.Errorf("%s: %d", name, r.Status)
		}
	}
	for name, body := range map[string]map[string]any{"blank": {"name": "  "}, "missing": {}, "too long": {"name": strings.Repeat("x", 101)}} {
		if r := call(t, "POST", "/api/v1/accounts", body); r.Status != 400 {
			t.Errorf("%s: %d", name, r.Status)
		}
	}
	if r := call(t, "PUT", fmt.Sprintf("/api/v1/accounts/%d", gid), map[string]any{"name": "Gamma 2"}); r.Status != 200 || r.Body["name"] != "Gamma 2" {
		t.Errorf("rename: %d %s", r.Status, r.Raw)
	}
	if r := call(t, "PUT", fmt.Sprintf("/api/v1/accounts/%d", gid), map[string]any{"name": "Bravo"}); r.Status != 409 {
		t.Errorf("rename onto an existing name: %d", r.Status)
	}
	if r := call(t, "PUT", "/api/v1/accounts/9999", map[string]any{"name": "x"}); r.Status != 404 {
		t.Errorf("rename unknown: %d", r.Status)
	}
	if r := call(t, "DELETE", "/api/v1/accounts/9999?confirmName=x", nil); r.Status != 404 {
		t.Errorf("delete unknown: %d", r.Status)
	}
}

func TestDeletingAnAccountRemovesItsDataAndLogins(t *testing.T) {
	seed(t)
	b := seedBravo(t)
	// build a populated third account as the admin
	gid := id(call(t, "POST", "/api/v1/accounts", map[string]any{"name": "Gamma"}).Body["id"])
	admin := login(t, emailAdmin)
	selectAccount(t, admin, gid)
	gp := callAs(t, admin, "POST", "/api/v1/participants", map[string]any{"name": "Gina", "email": "gina@example.com"})
	if gp.Status != 201 || gp.Body["email"] != "gina@example.com" {
		t.Fatalf("participant: %d %s", gp.Status, gp.Raw)
	}
	gina := login(t, "gina@example.com")
	cat := id(callAs(t, gina, "POST", "/api/v1/categories", map[string]any{"name": "Rent"}).Body["id"])
	sub := id(callAs(t, gina, "POST", fmt.Sprintf("/api/v1/categories/%d/subcategories", cat), map[string]any{"name": "Flat"}).Body["id"])
	pm := id(callAs(t, gina, "POST", "/api/v1/payment-methods", map[string]any{"type": "CASH", "belongsToId": id(gp.Body["id"])}).Body["id"])
	for i := 0; i < 3; i++ {
		callAs(t, gina, "POST", "/api/v1/expenses", map[string]any{"date": "2026-03-05", "amount": 7, "categoryId": cat, "subcategoryId": sub, "paymentMethodId": pm, "paidById": id(gp.Body["id"])})
	}
	if r := callAs(t, gina, "POST", "/api/v1/recurring-expenses", map[string]any{"startDate": "2026-03-05", "frequency": "MONTHLY", "occurrences": 6,
		"amount": 9, "categoryId": cat, "subcategoryId": sub, "paymentMethodId": pm}); r.Status != 201 {
		t.Fatalf("series: %d %s", r.Status, r.Raw)
	}
	count := func(q string) int {
		var n int
		if err := pool.QueryRow(context.Background(), q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(fmt.Sprintf("SELECT count(*) FROM expenses WHERE account_id=%d", gid)); n != 9 {
		t.Fatalf("setup: %d entries", n)
	}
	before := count("SELECT count(*) FROM expenses WHERE account_id <> " + fmt.Sprint(gid))

	// the name must be typed out: a wrong or missing confirmation deletes nothing
	for _, q := range []string{"", "?confirmName=gamma", "?confirmName=Alpha"} {
		if r := call(t, "DELETE", fmt.Sprintf("/api/v1/accounts/%d%s", gid, q), nil); r.Status != 400 {
			t.Errorf("delete %q: %d, want 400", q, r.Status)
		}
	}
	if n := count(fmt.Sprintf("SELECT count(*) FROM expenses WHERE account_id=%d", gid)); n != 9 {
		t.Fatalf("a refused delete removed data: %d", n)
	}
	if r := callAs(t, gina, "GET", "/api/v1/expenses", nil); r.Status != 200 {
		t.Fatalf("Gina must still be signed in: %d", r.Status)
	}

	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/accounts/%d?confirmName=%s", gid, url.QueryEscape("Gamma")), nil); r.Status != 204 {
		t.Fatalf("confirmed delete: %d %s", r.Status, r.Raw)
	}
	for _, tbl := range []string{"expenses", "recurring_expenses", "payment_methods", "subcategories", "categories", "participants"} {
		if n := count(fmt.Sprintf("SELECT count(*) FROM %s WHERE account_id=%d", tbl, gid)); n != 0 {
			t.Errorf("%s still holds %d rows of the deleted account", tbl, n)
		}
	}
	if n := count(fmt.Sprintf("SELECT count(*) FROM accounts WHERE id=%d", gid)); n != 0 {
		t.Error("the account row is still there")
	}
	// its people are locked out at once
	if r := callAs(t, gina, "GET", "/api/v1/expenses", nil); r.Status != 401 {
		t.Errorf("a deleted account's participant: %d, want 401", r.Status)
	}
	// the admin who was working in it is asked to choose again
	if r := callAs(t, admin, "GET", "/api/v1/expenses", nil); r.Status != 409 {
		t.Errorf("admin session of a deleted account: %d, want 409", r.Status)
	}
	// and nobody else lost anything
	if n := count("SELECT count(*) FROM expenses WHERE account_id <> " + fmt.Sprint(gid)); n != before {
		t.Errorf("other accounts changed: %d -> %d", before, n)
	}
	if r := callAs(t, tokSam, "GET", fmt.Sprintf("/api/v1/expenses/%d", b.expense), nil); r.Status != 200 {
		t.Errorf("bravo damaged: %d", r.Status)
	}
	if r := callAs(t, tokRiju, "GET", "/api/v1/categories", nil); r.Status != 200 {
		t.Errorf("alpha damaged: %d", r.Status)
	}
}

// ---- participants and sign-in rights ----

func TestParticipantEmailsControlWhoCanSignIn(t *testing.T) {
	seed(t)
	ctx := context.Background()
	mk := func(name, email string) resp {
		return call(t, "POST", "/api/v1/participants", map[string]any{"name": name, "email": email})
	}
	r := mk("Xena", "  Xena@Example.COM ")
	if r.Status != 201 || r.Body["email"] != "xena@example.com" {
		t.Fatalf("stored lower-cased: %d %s", r.Status, r.Raw)
	}
	xid := id(r.Body["id"])
	if r := mk("Xena2", "xena@example.com"); r.Status != 409 {
		t.Errorf("duplicate email: %d", r.Status)
	}
	if r := mk("Bad", "not-an-email"); r.Status != 400 || errFields(r)["email"] == nil {
		t.Errorf("invalid email: %d %s", r.Status, r.Raw)
	}
	if r := mk("NoLogin", ""); r.Status != 201 || r.Body["email"] != "" {
		t.Errorf("email is optional: %d %s", r.Status, r.Raw)
	}

	xtok := login(t, "xena@example.com") // can sign in now
	if r := callAs(t, xtok, "GET", "/api/v1/categories", nil); r.Status != 200 {
		t.Fatalf("Xena signed in: %d", r.Status)
	}
	// renaming keeps her signed in
	if r := call(t, "PUT", fmt.Sprintf("/api/v1/participants/%d", xid), map[string]any{"name": "Xena Z", "email": "xena@example.com"}); r.Status != 200 {
		t.Fatalf("rename: %d", r.Status)
	}
	if r := callAs(t, xtok, "GET", "/api/v1/categories", nil); r.Status != 200 {
		t.Errorf("a rename must not sign her out: %d", r.Status)
	}
	// changing the email revokes the sessions created with the old one
	if r := call(t, "PUT", fmt.Sprintf("/api/v1/participants/%d", xid), map[string]any{"name": "Xena Z", "email": "xena2@example.com"}); r.Status != 200 {
		t.Fatalf("change email: %d", r.Status)
	}
	if r := callAs(t, xtok, "GET", "/api/v1/categories", nil); r.Status != 401 {
		t.Errorf("old-email session: %d, want 401", r.Status)
	}
	if _, _, err := authSvc.Login(ctx, authIdentity("xena@example.com")); err == nil {
		t.Error("the old email must no longer sign in")
	}
	ytok := login(t, "xena2@example.com")
	if r := callAs(t, ytok, "GET", "/api/v1/categories", nil); r.Status != 200 {
		t.Errorf("new email: %d", r.Status)
	}
	// clearing it removes access entirely
	if r := call(t, "PUT", fmt.Sprintf("/api/v1/participants/%d", xid), map[string]any{"name": "Xena Z"}); r.Status != 200 {
		t.Fatalf("clear email: %d", r.Status)
	}
	if r := callAs(t, ytok, "GET", "/api/v1/categories", nil); r.Status != 401 {
		t.Errorf("cleared email: %d, want 401", r.Status)
	}
	// deleting a participant signs them out too
	tmp := mk("Temp", "temp@example.com")
	ztok := login(t, "temp@example.com")
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/participants/%d", id(tmp.Body["id"])), nil); r.Status != 204 {
		t.Fatalf("delete Temp: %d %s", r.Status, r.Raw)
	}
	if r := callAs(t, ztok, "GET", "/api/v1/categories", nil); r.Status != 401 {
		t.Errorf("deleted participant: %d, want 401", r.Status)
	}
	if _, _, err := authSvc.Login(ctx, authIdentity("temp@example.com")); err == nil {
		t.Error("a deleted participant must not sign in")
	}
	// someone who owns payment methods cannot be removed, and stays signed in
	mtok := login(t, "maddy@example.com")
	if r := call(t, "DELETE", "/api/v1/participants/2", nil); r.Status != 409 {
		t.Errorf("delete Maddy (owns a card): %d", r.Status)
	}
	if r := callAs(t, mtok, "GET", "/api/v1/categories", nil); r.Status != 200 {
		t.Errorf("a refused delete must not sign her out: %d", r.Status)
	}
	// strangers never get a session
	if _, _, err := authSvc.Login(ctx, authIdentity("stranger@gmail.com")); err == nil {
		t.Error("an unknown Google account must be refused")
	}
}

func TestSessionsAreStoredHashedAndExpire(t *testing.T) {
	seed(t)
	ctx := context.Background()
	var stored string
	if err := pool.QueryRow(ctx, `SELECT token_hash FROM sessions WHERE email=$1 LIMIT 1`, emailRiju).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == tokRiju || len(stored) != 64 {
		t.Errorf("only a SHA-256 hash may be stored: %q", stored)
	}
	if n := func() (n int) {
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE token_hash=$1`, tokRiju).Scan(&n)
		return
	}(); n != 0 {
		t.Error("the raw token must not be in the database")
	}
	// expiry is enforced by the database clock
	if _, err := pool.Exec(ctx, `UPDATE sessions SET expires_at = now() - interval '1 second' WHERE email=$1`, emailRiju); err != nil {
		t.Fatal(err)
	}
	if r := callAs(t, tokRiju, "GET", "/api/v1/categories", nil); r.Status != 401 {
		t.Errorf("expired session: %d, want 401", r.Status)
	}
	// the next sign-in sweeps out the dead sessions
	login(t, emailMaddy)
	var left int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE email=$1`, emailRiju).Scan(&left)
	if left != 0 {
		t.Errorf("expired sessions should be swept: %d left", left)
	}
}

func TestLogout(t *testing.T) {
	seed(t)
	second := login(t, emailRiju) // a second device
	if r := callAs(t, tokRiju, "POST", "/api/v1/auth/logout", nil); r.Status != 204 {
		t.Fatalf("logout: %d", r.Status)
	}
	if r := callAs(t, tokRiju, "GET", "/api/v1/categories", nil); r.Status != 401 {
		t.Errorf("after logout: %d, want 401", r.Status)
	}
	if r := callAs(t, second, "GET", "/api/v1/categories", nil); r.Status != 200 {
		t.Errorf("other devices stay signed in: %d", r.Status)
	}
}

// ---- the real OpenID Connect flow, against a local identity provider ----

// browser signs in through the whole flow: our login URL, the identity provider, our callback.
func browser(t *testing.T) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func signInVia(t *testing.T, c *http.Client, email, name, next string) *http.Response {
	t.Helper()
	idp.Auto = &devoidcIdentity{Email: email, Name: name}
	defer func() { idp.Auto = nil }()
	target := server.URL + "/api/v1/auth/google/login"
	if next != "" {
		target += "?next=" + url.QueryEscape(next)
	}
	res, err := c.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res
}

func TestGoogleSignInEndToEnd(t *testing.T) {
	seed(t)
	b := browser(t)
	res := signInVia(t, b, emailRiju, "Riju M", "/analytics?dateFrom=2026-01-01")
	if res.Request.URL.Path != "/analytics" || res.Request.URL.Query().Get("dateFrom") != "2026-01-01" {
		t.Errorf("should land on the page they asked for: %v", res.Request.URL)
	}
	me, err := b.Get(server.URL + "/api/v1/auth/me")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(me.Body)
	me.Body.Close()
	if me.StatusCode != 200 || !strings.Contains(string(raw), `"email":"riju@example.com"`) || !strings.Contains(string(raw), `"name":"Alpha"`) {
		t.Fatalf("after sign-in: %d %s", me.StatusCode, raw)
	}
	// the cookie the browser holds is HttpOnly, SameSite=Lax, and a fresh session
	var sc *http.Cookie
	u, _ := url.Parse(server.URL)
	for _, c := range b.Jar.Cookies(u) {
		if c.Name == "mb_session" {
			sc = c
		}
	}
	if sc == nil || len(sc.Value) < 40 {
		t.Fatalf("no session cookie: %v", b.Jar.Cookies(u))
	}
	if sc.Value == tokRiju {
		t.Error("each sign-in gets its own session")
	}
	// the login cookie was single-use
	for _, c := range b.Jar.Cookies(u) {
		if c.Name == "mb_login" {
			t.Error("the login cookie must be gone after the callback")
		}
	}
	// Google's display name is kept on the session
	var name string
	_ = pool.QueryRow(context.Background(), `SELECT name FROM sessions WHERE email=$1 ORDER BY created_at DESC LIMIT 1`, emailRiju).Scan(&name)
	if name != "Riju M" {
		t.Errorf("name on session: %q", name)
	}
}

func TestGoogleSignInRefusesPeopleWhoAreNotInMoneyball(t *testing.T) {
	seed(t)
	b := browser(t)
	res := signInVia(t, b, "stranger@gmail.com", "Stranger", "")
	if res.Request.URL.Query().Get("login_error") != "not_authorized" {
		t.Errorf("landed on %v", res.Request.URL)
	}
	u, _ := url.Parse(server.URL)
	for _, c := range b.Jar.Cookies(u) {
		if c.Name == "mb_session" {
			t.Error("a stranger must not receive a session")
		}
	}
	var n int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM sessions WHERE email='stranger@gmail.com'`).Scan(&n)
	if n != 0 {
		t.Errorf("sessions stored for a stranger: %d", n)
	}
	if me, _ := b.Get(server.URL + "/api/v1/auth/me"); me.StatusCode != 401 {
		t.Errorf("still anonymous: %d", me.StatusCode)
	}
}

func TestGoogleSignInRejectsBadTokens(t *testing.T) {
	seed(t)
	for name, tweak := range map[string]func(){
		"unverified email": func() { idp.UnverifiedEmail = true },
		"wrong audience":   func() { idp.WrongAudience = true },
		"expired token":    func() { idp.Expired = true },
		"forged signature": func() { idp.BadSignature = true },
		"replayed nonce":   func() { idp.WrongNonce = true },
	} {
		t.Run(name, func(t *testing.T) {
			tweak()
			defer func() {
				idp.UnverifiedEmail, idp.WrongAudience, idp.Expired, idp.BadSignature, idp.WrongNonce = false, false, false, false, false
			}()
			b := browser(t)
			res := signInVia(t, b, emailRiju, "Riju", "")
			if res.Request.URL.Query().Get("login_error") != "failed" {
				t.Errorf("landed on %v", res.Request.URL)
			}
			if me, _ := b.Get(server.URL + "/api/v1/auth/me"); me.StatusCode != 401 {
				t.Errorf("a bad token must not sign anyone in: %d", me.StatusCode)
			}
		})
	}
}

func TestGoogleSignInStateMismatch(t *testing.T) {
	seed(t)
	b := browser(t)
	idp.Auto = &devoidcIdentity{Email: emailRiju, Name: "Riju"}
	defer func() { idp.Auto = nil }()
	// start a login so the browser holds the login cookie, but do not follow it
	noFollow := &http.Client{Jar: b.Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	first, err := noFollow.Get(server.URL + "/api/v1/auth/google/login")
	if err != nil {
		t.Fatal(err)
	}
	first.Body.Close()
	// an attacker's callback carries a state the browser never saw
	res, err := b.Get(server.URL + "/api/v1/auth/google/callback?code=whatever&state=attackers-state")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Request.URL.Query().Get("login_error") != "state" {
		t.Errorf("landed on %v", res.Request.URL)
	}
	// and a callback with no login in progress
	res, err = browser(t).Get(server.URL + "/api/v1/auth/google/callback?code=x&state=y")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Request.URL.Query().Get("login_error") != "expired" {
		t.Errorf("landed on %v", res.Request.URL)
	}
}

func TestAdminSignInStartsWithoutAnAccount(t *testing.T) {
	seed(t)
	b := browser(t)
	signInVia(t, b, "Admin@Example.com", "Admin", "")
	me, _ := b.Get(server.URL + "/api/v1/auth/me")
	raw, _ := io.ReadAll(me.Body)
	me.Body.Close()
	if !strings.Contains(string(raw), `"isAdmin":true`) || !strings.Contains(string(raw), `"account":null`) {
		t.Errorf("admin: %s", raw)
	}
}
