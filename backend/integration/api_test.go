//go:build integration

// Package integration exercises the HTTP API against a real PostgreSQL database
// configured in config/config.test.yaml (database name must end with "_test").
package integration

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"moneyball/backend/internal/auth"
	"moneyball/backend/internal/config"
	"moneyball/backend/internal/db"
	"moneyball/backend/internal/devoidc"
	"moneyball/backend/internal/handler"
	"moneyball/backend/internal/repository"
	"moneyball/backend/internal/service"
	"moneyball/backend/migrations"
)

var (
	dbCfg   config.Database
	pool    *pgxpool.Pool
	server  *httptest.Server
	authSvc *auth.Service
	idp     *devoidc.Server // stands in for Google
	idpURL  string
)

// The people reset() creates. Riju and Maddy belong to account 1 (alpha), Sam to account 2
// (bravo). The admin is an administrator from the config, working in account 1.
const (
	alpha, bravo = int64(1), int64(2)

	emailRiju  = "riju@example.com"
	emailMaddy = "maddy@example.com"
	emailSam   = "sam@example.com"
	emailAdmin = "admin@example.com"
)

// Session tokens for those people, refreshed by reset().
var tokRiju, tokMaddy, tokSam, tokAdmin string

func TestMain(m *testing.M) {
	path := os.Getenv("MONEYBALL_TEST_CONFIG")
	if path == "" {
		path = "../config/config.test.yaml"
	}
	cfg, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if !strings.HasSuffix(cfg.Database.Name, "_test") {
		fmt.Fprintf(os.Stderr, "refusing to run: database %q does not end in _test\n", cfg.Database.Name)
		os.Exit(1)
	}
	dbCfg = cfg.Database
	ctx := context.Background()
	pool, err = db.Connect(ctx, cfg.Database)
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect:", err)
		os.Exit(1)
	}
	if err := db.Migrate(ctx, pool, migrations.FS); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
	cats := repository.NewCategoryRepo(pool)
	methods := repository.NewPaymentMethodRepo(pool)
	people := repository.NewParticipantRepo(pool)
	expenses := repository.NewExpenseRepo(pool)

	// a local identity provider plays Google, so the real OpenID Connect code runs end to end
	idp = devoidc.New("test-client", "test-secret")
	idpServer := httptest.NewServer(idp)
	idp.Issuer = idpServer.URL
	idpURL = idpServer.URL
	server = httptest.NewUnstartedServer(nil)
	oidc := auth.NewOIDC(auth.OIDCConfig{Issuer: idpURL, ClientID: "test-client", ClientSecret: "test-secret",
		RedirectURL: "http://" + server.Listener.Addr().String() + "/api/v1/auth/google/callback"})
	authSvc = auth.NewService(repository.NewSessionRepo(pool), []string{emailAdmin}, time.Hour)
	server.Config.Handler = handler.NewRouter(handler.Deps{
		Expenses:       service.NewExpenseService(expenses, cats, methods, people),
		Drafts:         service.NewDraftService(repository.NewDraftRepo(pool), expenses, cats, methods, people),
		APIKeys:        service.NewAPIKeyService(repository.NewAPIKeyRepo(pool), people),
		Categories:     service.NewCategoryService(cats),
		CategoryRules:  service.NewCategoryRuleService(repository.NewCategoryRuleRepo(pool), cats),
		Recurring:      service.NewRecurringService(repository.NewRecurringRepo(pool), cats, methods, people),
		Participants:   service.NewParticipantService(people),
		PaymentMethods: service.NewPaymentMethodService(methods, people),
		Accounts:       service.NewAccountService(repository.NewAccountRepo(pool)),
		Auth:           authSvc,
		Identity:       oidc,
		Pinger:         pool,
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	server.Start()
	code := m.Run()
	server.Close()
	idpServer.Close()
	pool.Close()
	os.Exit(code)
}

// Ids of the baseline participants and payment methods that reset() installs.
const (
	riju  = 1
	maddy = 2

	pmUPI        = 1
	pmCash       = 2
	pmNetBanking = 3
	pmCredit     = 4 // HDFC Bank credit card, belongs to Riju
	pmDebit      = 5 // SBI debit card, belongs to Maddy
)

var pmIDs = map[string]int64{"UPI": pmUPI, "CASH": pmCash}

// reset empties all tables and reinstalls two accounts with their people, the baseline
// payment methods of account 1, and a signed-in session for each person, so every test starts
// from a clean slate. Tests act as the admin working in account 1 unless they say otherwise.
func reset(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE sessions, draft_expenses, api_keys, category_rules, expenses, recurring_expenses, subcategories,
		categories, payment_methods, participants, accounts RESTART IDENTITY CASCADE`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO accounts (name) VALUES ('Alpha'), ('Bravo');
INSERT INTO participants (account_id, name, email) VALUES
  (1, 'Riju', 'riju@example.com'), (1, 'Maddy', 'maddy@example.com'), (2, 'Sam', 'sam@example.com');
INSERT INTO payment_methods (account_id, type, bank_name, last4, nickname, belongs_to, expiry_date) VALUES
  (1, 'UPI', NULL, NULL, NULL, NULL, NULL),
  (1, 'CASH', NULL, NULL, NULL, NULL, NULL),
  (1, 'NET_BANKING', NULL, NULL, NULL, NULL, NULL),
  (1, 'CREDIT_CARD', 'HDFC Bank', '1234', NULL, 1, DATE '2028-08-31'),
  (1, 'DEBIT_CARD', 'SBI', '5678', NULL, 2, DATE '2027-11-30')`); err != nil {
		t.Fatal(err)
	}
	tokRiju, tokMaddy, tokSam = login(t, emailRiju), login(t, emailMaddy), login(t, emailSam)
	tokAdmin = login(t, emailAdmin)
	admin, err := authSvc.Authenticate(ctx, tokAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if err := authSvc.SelectAccount(ctx, tokAdmin, admin, alpha); err != nil {
		t.Fatal(err)
	}
}

// login creates a session for an email, as a successful Google sign-in would.
func login(t *testing.T, email string) string {
	t.Helper()
	tok, _, err := authSvc.Login(context.Background(), auth.Identity{Email: email, Name: email})
	if err != nil {
		t.Fatalf("login %s: %v", email, err)
	}
	return tok
}

// pmOf returns the id of an embedded payment method / payer ref, or 0 when it is null.
func refID(v any) int64 {
	if v == nil {
		return 0
	}
	return id(v.(map[string]any)["id"])
}

func refName(v any) string {
	if v == nil {
		return ""
	}
	return v.(map[string]any)["name"].(string)
}

type resp struct {
	Status int
	Body   map[string]any
	Raw    []byte
}

// call acts as the admin working in account 1.
func call(t *testing.T, method, path string, body any) resp {
	t.Helper()
	return callAs(t, tokAdmin, method, path, body)
}

// callAs sends a request with the given session token (empty = not signed in).
func callAs(t *testing.T, token, method, path string, body any) resp {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, server.URL+path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "mb_session", Value: token})
	}
	req.Header.Set("X-Requested-With", "moneyball")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	r := resp{Status: res.StatusCode, Raw: raw}
	_ = json.Unmarshal(raw, &r.Body)
	return r
}

func id(v any) int64 { return int64(v.(float64)) }

type fixture struct{ food, transport, dining, groceries, fuel int64 }

func seed(t *testing.T) fixture {
	t.Helper()
	reset(t)
	mk := func(name string) int64 {
		r := call(t, "POST", "/api/v1/categories", map[string]any{"name": name})
		if r.Status != 201 {
			t.Fatalf("create category %s: %d %s", name, r.Status, r.Raw)
		}
		return id(r.Body["id"])
	}
	sub := func(cat int64, name string) int64 {
		r := call(t, "POST", fmt.Sprintf("/api/v1/categories/%d/subcategories", cat), map[string]any{"name": name})
		if r.Status != 201 {
			t.Fatalf("create sub %s: %d %s", name, r.Status, r.Raw)
		}
		return id(r.Body["id"])
	}
	f := fixture{food: mk("Food"), transport: mk("Transport")}
	f.dining = sub(f.food, "Dining")
	f.groceries = sub(f.food, "Groceries")
	f.fuel = sub(f.transport, "Fuel")
	return f
}

func addExpense(t *testing.T, cat, sub int64, date string, amount any, pm any) int64 {
	t.Helper()
	body := map[string]any{"date": date, "amount": amount, "categoryId": cat, "subcategoryId": sub}
	switch v := pm.(type) {
	case nil:
	case string:
		body["paymentMethodId"] = pmIDs[v]
	default:
		body["paymentMethodId"] = v
	}
	r := call(t, "POST", "/api/v1/expenses", body)
	if r.Status != 201 {
		t.Fatalf("create expense: %d %s", r.Status, r.Raw)
	}
	return id(r.Body["id"])
}

func TestHealthAndReady(t *testing.T) {
	if r := call(t, "GET", "/healthz", nil); r.Status != 200 {
		t.Errorf("healthz %d", r.Status)
	}
	if r := call(t, "GET", "/readyz", nil); r.Status != 200 {
		t.Errorf("readyz %d", r.Status)
	}
}

func TestExpenseCRUD(t *testing.T) {
	f := seed(t)

	// create with all fields
	r := call(t, "POST", "/api/v1/expenses", map[string]any{
		"date": "2026-03-04", "paymentMethodId": pmUPI, "paidById": riju, "amount": 450.5,
		"categoryId": f.food, "subcategoryId": f.dining, "description": "Dinner",
	})
	if r.Status != 201 {
		t.Fatalf("create: %d %s", r.Status, r.Raw)
	}
	eid := id(r.Body["id"])
	if r.Body["amount"].(float64) != 450.5 || refID(r.Body["paymentMethod"]) != pmUPI || refName(r.Body["paymentMethod"]) != "UPI" ||
		refName(r.Body["paidBy"]) != "Riju" || r.Body["date"] != "2026-03-04" {
		t.Errorf("unexpected body: %s", r.Raw)
	}
	if r.Body["category"].(map[string]any)["name"] != "Food" || r.Body["subcategory"].(map[string]any)["name"] != "Dining" {
		t.Errorf("nested refs missing: %s", r.Raw)
	}

	// read
	r = call(t, "GET", fmt.Sprintf("/api/v1/expenses/%d", eid), nil)
	if r.Status != 200 || r.Body["description"] != "Dinner" {
		t.Errorf("get: %d %s", r.Status, r.Raw)
	}

	// update: change category, drop payment method
	r = call(t, "PUT", fmt.Sprintf("/api/v1/expenses/%d", eid), map[string]any{
		"date": "2026-03-05", "paymentMethodId": nil, "paidById": maddy, "amount": "1200.00",
		"categoryId": f.transport, "subcategoryId": f.fuel,
	})
	if r.Status != 200 {
		t.Fatalf("update: %d %s", r.Status, r.Raw)
	}
	if r.Body["paymentMethod"] != nil || refName(r.Body["paidBy"]) != "Maddy" || r.Body["amount"].(float64) != 1200 || r.Body["category"].(map[string]any)["name"] != "Transport" {
		t.Errorf("update not applied: %s", r.Raw)
	}

	// delete
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/expenses/%d", eid), nil); r.Status != 204 {
		t.Errorf("delete: %d", r.Status)
	}
	if r = call(t, "GET", fmt.Sprintf("/api/v1/expenses/%d", eid), nil); r.Status != 404 {
		t.Errorf("get after delete: %d", r.Status)
	}
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/expenses/%d", eid), nil); r.Status != 404 {
		t.Errorf("double delete: %d", r.Status)
	}
	if r = call(t, "PUT", fmt.Sprintf("/api/v1/expenses/%d", eid), map[string]any{
		"date": "2026-03-05", "amount": 1, "categoryId": f.food, "subcategoryId": f.dining}); r.Status != 404 {
		t.Errorf("update missing: %d", r.Status)
	}
}

func TestOnlyRequiredFields(t *testing.T) {
	f := seed(t)
	eid := addExpense(t, f.food, f.groceries, "2026-01-01", 99.99, nil)
	r := call(t, "GET", fmt.Sprintf("/api/v1/expenses/%d", eid), nil)
	if r.Body["paymentMethod"] != nil || r.Body["paidBy"] != nil || r.Body["description"] != "" || r.Body["amount"].(float64) != 99.99 {
		t.Errorf("unexpected: %s", r.Raw)
	}
	// explicit nulls are accepted
	body := map[string]any{"date": "2026-01-01", "amount": 5, "categoryId": f.food, "subcategoryId": f.groceries,
		"paymentMethodId": nil, "paidById": nil}
	r = call(t, "POST", "/api/v1/expenses", body)
	if r.Status != 201 || r.Body["paymentMethod"] != nil || r.Body["paidBy"] != nil {
		t.Errorf("null payment method/payer: %d %s", r.Status, r.Raw)
	}
}

func TestExpenseValidation(t *testing.T) {
	f := seed(t)
	valid := func() map[string]any {
		return map[string]any{"date": "2026-01-01", "amount": 10, "categoryId": f.food, "subcategoryId": f.dining}
	}
	tests := []struct {
		name  string
		mod   func(map[string]any)
		field string
	}{
		{"missing date", func(m map[string]any) { delete(m, "date") }, "date"},
		{"missing amount", func(m map[string]any) { delete(m, "amount") }, "amount"},
		{"zero amount", func(m map[string]any) { m["amount"] = 0 }, "amount"},
		{"negative amount", func(m map[string]any) { m["amount"] = -3 }, "amount"},
		{"unknown payment method", func(m map[string]any) { m["paymentMethodId"] = 99999 }, "paymentMethodId"},
		{"zero payment method", func(m map[string]any) { m["paymentMethodId"] = 0 }, "paymentMethodId"},
		{"unknown payer", func(m map[string]any) { m["paidById"] = 99999 }, "paidById"},
		{"missing category", func(m map[string]any) { delete(m, "categoryId") }, "categoryId"},
		{"missing subcategory", func(m map[string]any) { delete(m, "subcategoryId") }, "subcategoryId"},
		{"unknown subcategory", func(m map[string]any) { m["subcategoryId"] = 99999 }, "subcategoryId"},
		{"subcategory of different category", func(m map[string]any) { m["subcategoryId"] = f.fuel }, "subcategoryId"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := valid()
			tc.mod(m)
			r := call(t, "POST", "/api/v1/expenses", m)
			if r.Status != 400 {
				t.Fatalf("status %d: %s", r.Status, r.Raw)
			}
			fields := r.Body["error"].(map[string]any)["fields"].(map[string]any)
			if _, ok := fields[tc.field]; !ok {
				t.Errorf("expected field %q in %s", tc.field, r.Raw)
			}
		})
	}
}

func TestListPaginationAndFilters(t *testing.T) {
	f := seed(t)
	// 25 food/dining expenses, one per day in Jan, UPI; 5 transport/fuel in Feb w/o payment method; 2 food/groceries in Mar CASH
	for d := 1; d <= 25; d++ {
		addExpense(t, f.food, f.dining, fmt.Sprintf("2026-01-%02d", d), 100, "UPI")
	}
	for d := 1; d <= 5; d++ {
		addExpense(t, f.transport, f.fuel, fmt.Sprintf("2026-02-%02d", d), 50.25, nil)
	}
	addExpense(t, f.food, f.groceries, "2026-03-10", 1000, "CASH")
	addExpense(t, f.food, f.groceries, "2026-03-20", 2000, "CASH")

	list := func(q string) map[string]any {
		t.Helper()
		r := call(t, "GET", "/api/v1/expenses?"+q, nil)
		if r.Status != 200 {
			t.Fatalf("list %q: %d %s", q, r.Status, r.Raw)
		}
		return r.Body
	}
	items := func(b map[string]any) []any { return b["items"].([]any) }

	// default pagination
	b := list("")
	if len(items(b)) != 20 || b["totalItems"].(float64) != 32 || b["totalPages"].(float64) != 2 || b["page"].(float64) != 1 || b["pageSize"].(float64) != 20 {
		t.Errorf("default page wrong: %v", b)
	}
	if items(b)[0].(map[string]any)["date"] != "2026-03-20" {
		t.Errorf("default sort should be newest first: %v", items(b)[0])
	}
	if want := 25*100 + 5*50.25 + 3000; b["totalAmount"].(float64) != want {
		t.Errorf("totalAmount %v want %v", b["totalAmount"], want)
	}
	// second page and page beyond end
	if b = list("page=2"); len(items(b)) != 12 {
		t.Errorf("page 2 size %d", len(items(b)))
	}
	if b = list("page=9"); len(items(b)) != 0 || b["totalItems"].(float64) != 32 {
		t.Errorf("page beyond end: %v", b)
	}
	if b = list("pageSize=10&page=4"); len(items(b)) != 2 || b["totalPages"].(float64) != 4 {
		t.Errorf("pageSize=10 page=4: %v", b)
	}
	// pageSize cap
	if b = list("pageSize=1000"); b["pageSize"].(float64) != 100 {
		t.Errorf("page size not capped: %v", b["pageSize"])
	}

	// filters
	if b = list(fmt.Sprintf("categoryId=%d", f.transport)); b["totalItems"].(float64) != 5 {
		t.Errorf("category filter: %v", b["totalItems"])
	}
	if b = list(fmt.Sprintf("subcategoryId=%d", f.groceries)); b["totalItems"].(float64) != 2 || b["totalAmount"].(float64) != 3000 {
		t.Errorf("subcategory filter: %v", b)
	}
	if b = list(fmt.Sprintf("categoryId=%d", f.food)); b["totalItems"].(float64) != 27 {
		t.Errorf("food filter: %v", b["totalItems"])
	}
	if b = list("dateFrom=2026-01-10&dateTo=2026-01-12"); b["totalItems"].(float64) != 3 {
		t.Errorf("inclusive date range: %v", b["totalItems"])
	}
	if b = list("dateFrom=2026-03-01"); b["totalItems"].(float64) != 2 {
		t.Errorf("dateFrom only: %v", b["totalItems"])
	}
	if b = list("dateTo=2026-01-05"); b["totalItems"].(float64) != 5 {
		t.Errorf("dateTo only: %v", b["totalItems"])
	}
	if b = list(fmt.Sprintf("categoryId=%d&dateFrom=2026-01-20&dateTo=2026-03-15", f.food)); b["totalItems"].(float64) != 7 {
		t.Errorf("combined filters: %v", b["totalItems"]) // 6 dining (20-25) + 1 groceries (Mar 10)
	}
	if b = list(fmt.Sprintf("paymentMethodId=%d", pmCash)); b["totalItems"].(float64) != 2 {
		t.Errorf("payment filter: %v", b["totalItems"])
	}
	if b = list("paymentMethodId=none"); b["totalItems"].(float64) != 5 {
		t.Errorf("payment 'none' filter: %v", b["totalItems"])
	}
	if b = list("categoryId=424242"); b["totalItems"].(float64) != 0 || len(items(b)) != 0 {
		t.Errorf("no results: %v", b)
	}

	// sorting
	b = list("sort=amount_desc&pageSize=1")
	if items(b)[0].(map[string]any)["amount"].(float64) != 2000 {
		t.Errorf("amount_desc: %v", items(b)[0])
	}
	b = list("sort=date_asc&pageSize=1")
	if items(b)[0].(map[string]any)["date"] != "2026-01-01" {
		t.Errorf("date_asc: %v", items(b)[0])
	}

	// invalid params
	for _, q := range []string{"page=0", "pageSize=abc", "dateFrom=bad", "sort=nope", "dateFrom=2026-02-01&dateTo=2026-01-01", "paymentMethodId=XYZ", "paymentMethodId=0", "paidById=x", "categoryId=x"} {
		if r := call(t, "GET", "/api/v1/expenses?"+q, nil); r.Status != 400 {
			t.Errorf("%s: status %d", q, r.Status)
		}
	}
}

func TestCategoriesAndConflicts(t *testing.T) {
	f := seed(t)

	r := call(t, "GET", "/api/v1/categories", nil)
	var cats []any
	_ = json.Unmarshal(r.Raw, &cats)
	if len(cats) != 2 {
		t.Fatalf("categories: %s", r.Raw)
	}
	food := cats[0].(map[string]any)
	if food["name"] != "Food" || len(food["subcategories"].([]any)) != 2 {
		t.Errorf("nested subcategories: %s", r.Raw)
	}

	// duplicate names -> 409
	if r = call(t, "POST", "/api/v1/categories", map[string]any{"name": "Food"}); r.Status != 409 {
		t.Errorf("duplicate category: %d", r.Status)
	}
	if r = call(t, "POST", fmt.Sprintf("/api/v1/categories/%d/subcategories", f.food), map[string]any{"name": "Dining"}); r.Status != 409 {
		t.Errorf("duplicate subcategory: %d", r.Status)
	}
	// same subcategory name under another category is fine
	if r = call(t, "POST", fmt.Sprintf("/api/v1/categories/%d/subcategories", f.transport), map[string]any{"name": "Dining"}); r.Status != 201 {
		t.Errorf("same name other category: %d", r.Status)
	}
	// validation / not found
	if r = call(t, "POST", "/api/v1/categories", map[string]any{"name": ""}); r.Status != 400 {
		t.Errorf("blank name: %d", r.Status)
	}
	if r = call(t, "POST", "/api/v1/categories", map[string]any{"name": "X", "color": "red"}); r.Status != 400 {
		t.Errorf("bad colour: %d", r.Status)
	}
	if r = call(t, "POST", "/api/v1/categories/9999/subcategories", map[string]any{"name": "Y"}); r.Status != 404 {
		t.Errorf("sub under missing category: %d", r.Status)
	}

	// update
	if r = call(t, "PUT", fmt.Sprintf("/api/v1/categories/%d", f.food), map[string]any{"name": "Food & Drink", "color": "#ff0000"}); r.Status != 200 || r.Body["name"] != "Food & Drink" {
		t.Errorf("update category: %d %s", r.Status, r.Raw)
	}
	if r = call(t, "PUT", fmt.Sprintf("/api/v1/subcategories/%d", f.dining), map[string]any{"name": "Restaurants"}); r.Status != 200 || r.Body["name"] != "Restaurants" {
		t.Errorf("update subcategory: %d %s", r.Status, r.Raw)
	}
	if r = call(t, "PUT", "/api/v1/categories/9999", map[string]any{"name": "Z"}); r.Status != 404 {
		t.Errorf("update missing category: %d", r.Status)
	}

	// referenced rows cannot be deleted
	addExpense(t, f.food, f.dining, "2026-01-01", 10, nil)
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/subcategories/%d", f.dining), nil); r.Status != 409 {
		t.Errorf("delete used subcategory: %d", r.Status)
	}
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/categories/%d", f.food), nil); r.Status != 409 {
		t.Errorf("delete used category: %d", r.Status)
	}
	// unused ones can be
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/subcategories/%d", f.fuel), nil); r.Status != 204 {
		t.Errorf("delete unused subcategory: %d", r.Status)
	}
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/categories/%d", f.transport), nil); r.Status != 409 {
		t.Errorf("category with remaining subcategory should conflict: %d", r.Status) // the 'Dining' sub created above
	}
	if r = call(t, "DELETE", "/api/v1/subcategories/9999", nil); r.Status != 404 {
		t.Errorf("delete missing sub: %d", r.Status)
	}
}

func TestPaymentMethodTypes(t *testing.T) {
	r := call(t, "GET", "/api/v1/payment-method-types", nil)
	if r.Status != 200 || !bytes.Contains(r.Raw, []byte("CREDIT_CARD")) {
		t.Errorf("%d %s", r.Status, r.Raw)
	}
}

// ---------- recurring expenses ----------

func newSeries(t *testing.T, f fixture, body map[string]any) resp {
	t.Helper()
	m := map[string]any{"startDate": "2026-01-31", "frequency": "MONTHLY", "occurrences": 4,
		"amount": 250.75, "categoryId": f.food, "subcategoryId": f.dining, "description": "Gym"}
	for k, v := range body {
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	return call(t, "POST", "/api/v1/recurring-expenses", m)
}

func dates(r resp) []string {
	var out []string
	for _, e := range r.Body["expenses"].([]any) {
		out = append(out, e.(map[string]any)["date"].(string))
	}
	return out
}

func TestRecurringCreateMonthlyClampsAndLinks(t *testing.T) {
	f := seed(t)
	r := newSeries(t, f, nil)
	if r.Status != 201 {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	if got := strings.Join(dates(r), ","); got != "2026-01-31,2026-02-28,2026-03-31,2026-04-30" {
		t.Errorf("dates: %s", got)
	}
	rid := id(r.Body["id"])
	for _, e := range r.Body["expenses"].([]any) {
		m := e.(map[string]any)
		if id(m["recurringExpenseId"]) != rid || m["amount"].(float64) != 250.75 || m["description"] != "Gym" {
			t.Errorf("entry not linked/copied: %v", m)
		}
	}
	// entries also show up in the normal list with the series id
	l := call(t, "GET", "/api/v1/expenses", nil)
	if l.Body["totalItems"].(float64) != 4 {
		t.Errorf("list: %v", l.Body["totalItems"])
	}
	// ordinary expenses have a null series id
	eid := addExpense(t, f.food, f.dining, "2026-05-01", 1, nil)
	if g := call(t, "GET", fmt.Sprintf("/api/v1/expenses/%d", eid), nil); g.Body["recurringExpenseId"] != nil {
		t.Errorf("ordinary expense has series id: %s", g.Raw)
	}
}

func TestRecurringWeekly(t *testing.T) {
	f := seed(t)
	r := newSeries(t, f, map[string]any{"frequency": "WEEKLY", "startDate": "2026-12-28", "occurrences": 3, "paymentMethodId": pmUPI, "paidById": maddy})
	if r.Status != 201 {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	if got := strings.Join(dates(r), ","); got != "2026-12-28,2027-01-04,2027-01-11" {
		t.Errorf("dates: %s", got)
	}
	if refID(r.Body["paymentMethod"]) != pmUPI || refName(r.Body["paidBy"]) != "Maddy" {
		t.Errorf("payment method: %s", r.Raw)
	}
}

func TestRecurringLimits(t *testing.T) {
	f := seed(t)
	if r := newSeries(t, f, map[string]any{"occurrences": 52, "frequency": "WEEKLY"}); r.Status != 201 || len(dates(r)) != 52 {
		t.Fatalf("52 should be allowed: %d %s", r.Status, r.Raw)
	}
	for _, n := range []any{53, 100, 1, 0, -1, nil} {
		r := newSeries(t, f, map[string]any{"occurrences": n})
		if r.Status != 400 {
			t.Errorf("occurrences=%v: status %d", n, r.Status)
			continue
		}
		if _, ok := r.Body["error"].(map[string]any)["fields"].(map[string]any)["occurrences"]; !ok {
			t.Errorf("occurrences=%v: no field error: %s", n, r.Raw)
		}
	}
	// nothing extra was stored by the rejected requests (only the 52 above)
	if l := call(t, "GET", "/api/v1/expenses?pageSize=1", nil); l.Body["totalItems"].(float64) != 52 {
		t.Errorf("rejected requests leaked rows: %v", l.Body["totalItems"])
	}
}

func TestRecurringValidation(t *testing.T) {
	f := seed(t)
	tests := []struct {
		name  string
		mod   map[string]any
		field string
	}{
		{"bad frequency", map[string]any{"frequency": "DAILY"}, "frequency"},
		{"missing frequency", map[string]any{"frequency": nil}, "frequency"},
		{"missing start date", map[string]any{"startDate": nil}, "startDate"},
		{"bad start date", map[string]any{"startDate": "31/01/2026"}, "startDate"},
		{"missing amount", map[string]any{"amount": nil}, "amount"},
		{"zero amount", map[string]any{"amount": 0}, "amount"},
		{"mismatched subcategory", map[string]any{"subcategoryId": f.fuel}, "subcategoryId"},
		{"unknown payment method", map[string]any{"paymentMethodId": 9999}, "paymentMethodId"},
		{"unknown payer", map[string]any{"paidById": 9999}, "paidById"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newSeries(t, f, tc.mod)
			if r.Status != 400 {
				t.Fatalf("status %d: %s", r.Status, r.Raw)
			}
			if _, ok := r.Body["error"].(map[string]any)["fields"].(map[string]any)[tc.field]; !ok {
				t.Errorf("want field %q: %s", tc.field, r.Raw)
			}
		})
	}
}

func TestRecurringGet(t *testing.T) {
	f := seed(t)
	rid := id(newSeries(t, f, nil).Body["id"])
	r := call(t, "GET", fmt.Sprintf("/api/v1/recurring-expenses/%d", rid), nil)
	if r.Status != 200 || r.Body["frequency"] != "MONTHLY" || r.Body["occurrences"].(float64) != 4 || len(dates(r)) != 4 {
		t.Errorf("%d %s", r.Status, r.Raw)
	}
	if r = call(t, "GET", "/api/v1/recurring-expenses/99999", nil); r.Status != 404 {
		t.Errorf("missing: %d", r.Status)
	}
}

func TestRecurringIndividualEditAndDelete(t *testing.T) {
	f := seed(t)
	s := newSeries(t, f, nil)
	rid := id(s.Body["id"])
	entries := s.Body["expenses"].([]any)
	first := id(entries[0].(map[string]any)["id"])
	second := id(entries[1].(map[string]any)["id"])

	// edit one entry like a normal expense; it stays in the series
	r := call(t, "PUT", fmt.Sprintf("/api/v1/expenses/%d", first), map[string]any{
		"date": "2026-02-01", "amount": 999, "categoryId": f.food, "subcategoryId": f.groceries, "description": "edited"})
	if r.Status != 200 || r.Body["amount"].(float64) != 999 || id(r.Body["recurringExpenseId"]) != rid {
		t.Fatalf("edit: %d %s", r.Status, r.Raw)
	}
	// delete one entry; series and the rest remain
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/expenses/%d", second), nil); r.Status != 204 {
		t.Fatalf("delete one: %d", r.Status)
	}
	r = call(t, "GET", fmt.Sprintf("/api/v1/recurring-expenses/%d", rid), nil)
	if r.Status != 200 || len(dates(r)) != 3 {
		t.Errorf("series after single delete: %d %s", r.Status, r.Raw)
	}
	// unchanged entries kept original values
	for _, e := range r.Body["expenses"].([]any)[1:] {
		if e.(map[string]any)["amount"].(float64) != 250.75 {
			t.Errorf("other entries changed: %v", e)
		}
	}
}

func TestRecurringBulkUpdate(t *testing.T) {
	f := seed(t)
	s := newSeries(t, f, map[string]any{"paymentMethodId": pmUPI, "paidById": riju})
	rid := id(s.Body["id"])
	// individually edit one entry first: bulk edit overwrites shared fields on every entry
	first := id(s.Body["expenses"].([]any)[0].(map[string]any)["id"])
	call(t, "PUT", fmt.Sprintf("/api/v1/expenses/%d", first), map[string]any{
		"date": "2026-01-31", "amount": 1, "categoryId": f.food, "subcategoryId": f.dining})

	r := call(t, "PUT", fmt.Sprintf("/api/v1/recurring-expenses/%d", rid), map[string]any{
		"amount": 300, "categoryId": f.transport, "subcategoryId": f.fuel, "description": "Bulk", "paymentMethodId": nil, "paidById": maddy})
	if r.Status != 200 {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	if r.Body["amount"].(float64) != 300 || r.Body["paymentMethod"] != nil || refName(r.Body["paidBy"]) != "Maddy" || r.Body["category"].(map[string]any)["name"] != "Transport" {
		t.Errorf("template not updated: %s", r.Raw)
	}
	if got := strings.Join(dates(r), ","); got != "2026-01-31,2026-02-28,2026-03-31,2026-04-30" {
		t.Errorf("dates must not change: %s", got)
	}
	for _, e := range r.Body["expenses"].([]any) {
		m := e.(map[string]any)
		if m["amount"].(float64) != 300 || m["description"] != "Bulk" || m["paymentMethod"] != nil || refName(m["paidBy"]) != "Maddy" ||
			m["subcategory"].(map[string]any)["name"] != "Fuel" || id(m["recurringExpenseId"]) != rid {
			t.Errorf("entry not bulk-updated: %v", m)
		}
	}
	// validation + missing
	if r = call(t, "PUT", fmt.Sprintf("/api/v1/recurring-expenses/%d", rid), map[string]any{
		"amount": 5, "categoryId": f.food, "subcategoryId": f.fuel}); r.Status != 400 {
		t.Errorf("mismatched subcategory: %d", r.Status)
	}
	if r = call(t, "PUT", fmt.Sprintf("/api/v1/recurring-expenses/%d", rid), map[string]any{"categoryId": f.food, "subcategoryId": f.dining}); r.Status != 400 {
		t.Errorf("missing amount: %d", r.Status)
	}
	if r = call(t, "PUT", "/api/v1/recurring-expenses/99999", map[string]any{
		"amount": 5, "categoryId": f.food, "subcategoryId": f.dining}); r.Status != 404 {
		t.Errorf("missing series: %d", r.Status)
	}
}

func TestRecurringDeleteRemovesAllEntries(t *testing.T) {
	f := seed(t)
	keep := addExpense(t, f.food, f.dining, "2026-01-01", 10, nil)
	rid := id(newSeries(t, f, nil).Body["id"])
	if l := call(t, "GET", "/api/v1/expenses", nil); l.Body["totalItems"].(float64) != 5 {
		t.Fatalf("setup: %v", l.Body["totalItems"])
	}
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/recurring-expenses/%d", rid), nil); r.Status != 204 {
		t.Fatalf("delete: %d", r.Status)
	}
	l := call(t, "GET", "/api/v1/expenses", nil)
	if l.Body["totalItems"].(float64) != 1 || id(l.Body["items"].([]any)[0].(map[string]any)["id"]) != keep {
		t.Errorf("only the ordinary expense should remain: %s", l.Raw)
	}
	if r := call(t, "GET", fmt.Sprintf("/api/v1/recurring-expenses/%d", rid), nil); r.Status != 404 {
		t.Errorf("series still present: %d", r.Status)
	}
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/recurring-expenses/%d", rid), nil); r.Status != 404 {
		t.Errorf("double delete: %d", r.Status)
	}
}

func TestRecurringBlocksCategoryDeletion(t *testing.T) {
	f := seed(t)
	rid := id(newSeries(t, f, nil).Body["id"])
	call(t, "DELETE", fmt.Sprintf("/api/v1/recurring-expenses/%d", rid), nil)
	// after the series is gone the subcategory is free again
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/subcategories/%d", f.dining), nil); r.Status != 204 {
		t.Errorf("delete after series removed: %d", r.Status)
	}
}

// ---------- categories page APIs ----------

func TestGetCategoryByID(t *testing.T) {
	f := seed(t)
	r := call(t, "GET", fmt.Sprintf("/api/v1/categories/%d", f.food), nil)
	if r.Status != 200 || r.Body["name"] != "Food" || len(r.Body["subcategories"].([]any)) != 2 {
		t.Errorf("%d %s", r.Status, r.Raw)
	}
	if r = call(t, "GET", "/api/v1/categories/99999", nil); r.Status != 404 {
		t.Errorf("missing: %d", r.Status)
	}
	if r = call(t, "GET", "/api/v1/categories/abc", nil); r.Status != 400 {
		t.Errorf("bad id: %d", r.Status)
	}
}

func TestCategoryColorAndFullLifecycle(t *testing.T) {
	reset(t)
	r := call(t, "POST", "/api/v1/categories", map[string]any{"name": "Pets", "color": "#112233"})
	if r.Status != 201 || r.Body["color"] != "#112233" {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	cid := id(r.Body["id"])
	// default colour when omitted
	if r = call(t, "POST", "/api/v1/categories", map[string]any{"name": "NoColour"}); r.Body["color"] != "#6366f1" {
		t.Errorf("default colour: %s", r.Raw)
	}
	// subcategory lifecycle
	r = call(t, "POST", fmt.Sprintf("/api/v1/categories/%d/subcategories", cid), map[string]any{"name": "  Vet  "})
	if r.Status != 201 || r.Body["name"] != "Vet" {
		t.Fatalf("name should be trimmed: %d %s", r.Status, r.Raw)
	}
	sid := id(r.Body["id"])
	if r = call(t, "PUT", fmt.Sprintf("/api/v1/subcategories/%d", sid), map[string]any{"name": ""}); r.Status != 400 {
		t.Errorf("blank sub name: %d", r.Status)
	}
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/categories/%d", cid), nil); r.Status != 409 {
		t.Errorf("category with subcategories must conflict: %d", r.Status)
	}
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/subcategories/%d", sid), nil); r.Status != 204 {
		t.Errorf("delete sub: %d", r.Status)
	}
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/categories/%d", cid), nil); r.Status != 204 {
		t.Errorf("delete category: %d", r.Status)
	}
	if r = call(t, "GET", fmt.Sprintf("/api/v1/categories/%d", cid), nil); r.Status != 404 {
		t.Errorf("get after delete: %d", r.Status)
	}
	// renaming a category to an existing name conflicts
	a := id(call(t, "POST", "/api/v1/categories", map[string]any{"name": "A"}).Body["id"])
	if r = call(t, "PUT", fmt.Sprintf("/api/v1/categories/%d", a), map[string]any{"name": "NoColour"}); r.Status != 409 {
		t.Errorf("rename to duplicate: %d", r.Status)
	}
}

// ---------- series length: end date, extend, shrink ----------

func putSeries(t *testing.T, rid int64, f fixture, extra map[string]any) resp {
	t.Helper()
	m := map[string]any{"amount": 250.75, "categoryId": f.food, "subcategoryId": f.dining, "description": "Gym"}
	for k, v := range extra {
		m[k] = v
	}
	return call(t, "PUT", fmt.Sprintf("/api/v1/recurring-expenses/%d", rid), m)
}

func entryCount(t *testing.T) float64 {
	t.Helper()
	return call(t, "GET", "/api/v1/expenses?pageSize=1", nil).Body["totalItems"].(float64)
}

func TestRecurringCreateWithEndDate(t *testing.T) {
	f := seed(t)
	// monthly from 31 Jan to 15 May => 31 Jan, 28 Feb, 31 Mar, 30 Apr
	r := newSeries(t, f, map[string]any{"occurrences": nil, "endDate": "2026-05-15"})
	if r.Status != 201 {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	if got := strings.Join(dates(r), ","); got != "2026-01-31,2026-02-28,2026-03-31,2026-04-30" {
		t.Errorf("dates: %s", got)
	}
	if r.Body["occurrences"].(float64) != 4 || r.Body["endDate"] != "2026-04-30" {
		t.Errorf("derived occurrences/endDate: %s", r.Raw)
	}
	// an end date exactly on a scheduled date is included
	r = newSeries(t, f, map[string]any{"occurrences": nil, "frequency": "WEEKLY", "startDate": "2026-01-01", "endDate": "2026-01-22"})
	if r.Status != 201 || len(dates(r)) != 4 || r.Body["endDate"] != "2026-01-22" {
		t.Errorf("inclusive end: %d %s", r.Status, r.Raw)
	}
}

func TestRecurringEndDateLimits(t *testing.T) {
	f := seed(t)
	// exactly 2 years is allowed for monthly (25 entries)
	r := newSeries(t, f, map[string]any{"occurrences": nil, "startDate": "2026-01-15", "endDate": "2028-01-15"})
	if r.Status != 201 || len(dates(r)) != 25 {
		t.Fatalf("2 years should be allowed: %d %s", r.Status, r.Raw)
	}
	before := entryCount(t)
	bad := []map[string]any{
		{"occurrences": nil, "startDate": "2026-01-15", "endDate": "2028-01-16"}, // > 2 years
		{"occurrences": nil, "startDate": "2026-01-15", "endDate": "2030-01-01"},
		{"occurrences": nil, "startDate": "2026-01-15", "endDate": "2026-01-15"},                        // single entry
		{"occurrences": nil, "startDate": "2026-01-15", "endDate": "2026-02-14"},                        // before 2nd entry
		{"occurrences": nil, "startDate": "2026-01-15", "endDate": "2025-01-01"},                        // before start
		{"occurrences": nil, "endDate": "15/05/2026"},                                                   // bad format
		{"occurrences": nil, "frequency": "WEEKLY", "startDate": "2026-01-01", "endDate": "2027-01-01"}, // > 52 weekly entries
		{"occurrences": 5, "endDate": "2026-06-01"},                                                     // both
		{"occurrences": nil}, // neither
	}
	for i, m := range bad {
		r := newSeries(t, f, m)
		if r.Status != 400 {
			t.Errorf("case %d %v: status %d %s", i, m, r.Status, r.Raw)
		}
	}
	if entryCount(t) != before {
		t.Error("rejected requests stored entries")
	}
}

func TestRecurringExtend(t *testing.T) {
	f := seed(t)
	s := newSeries(t, f, map[string]any{"paymentMethodId": pmUPI}) // monthly from 31 Jan, 4 entries
	rid := id(s.Body["id"])

	r := putSeries(t, rid, f, map[string]any{"occurrences": 6, "amount": 300, "paymentMethodId": pmCash, "description": "Gym v2"})
	if r.Status != 200 {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	if got := strings.Join(dates(r), ","); got != "2026-01-31,2026-02-28,2026-03-31,2026-04-30,2026-05-31,2026-06-30" {
		t.Errorf("dates after extend: %s", got)
	}
	if r.Body["occurrences"].(float64) != 6 || r.Body["endDate"] != "2026-06-30" {
		t.Errorf("series: %s", r.Raw)
	}
	for _, e := range r.Body["expenses"].([]any) { // old and new entries all carry the new template values
		m := e.(map[string]any)
		if m["amount"].(float64) != 300 || refID(m["paymentMethod"]) != pmCash || m["description"] != "Gym v2" || id(m["recurringExpenseId"]) != rid {
			t.Errorf("entry: %v", m)
		}
	}
	if entryCount(t) != 6 {
		t.Errorf("total entries %v", entryCount(t))
	}
	// extend by end date (to Sept => 31 Jul, 31 Aug added)
	r = putSeries(t, rid, f, map[string]any{"amount": 300, "paymentMethodId": pmCash, "description": "Gym v2", "endDate": "2026-08-31"})
	if r.Status != 200 || len(dates(r)) != 8 || r.Body["endDate"] != "2026-08-31" || r.Body["occurrences"].(float64) != 8 {
		t.Errorf("extend by end date: %d %s", r.Status, r.Raw)
	}
	// up to the cap
	if r = putSeries(t, rid, f, map[string]any{"occurrences": 24}); r.Status != 200 || len(dates(r)) != 24 {
		t.Errorf("extend to 24: %d", r.Status)
	}
}

func TestRecurringShrink(t *testing.T) {
	f := seed(t)
	s := newSeries(t, f, map[string]any{"occurrences": 6}) // 31 Jan .. 30 Jun
	rid := id(s.Body["id"])
	entries := s.Body["expenses"].([]any)
	lastID := id(entries[5].(map[string]any)["id"])

	r := putSeries(t, rid, f, map[string]any{"occurrences": 3})
	if r.Status != 200 {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	if got := strings.Join(dates(r), ","); got != "2026-01-31,2026-02-28,2026-03-31" {
		t.Errorf("dates after shrink: %s", got)
	}
	if r.Body["occurrences"].(float64) != 3 || r.Body["endDate"] != "2026-03-31" {
		t.Errorf("series: %s", r.Raw)
	}
	if g := call(t, "GET", fmt.Sprintf("/api/v1/expenses/%d", lastID), nil); g.Status != 404 {
		t.Errorf("removed entry still exists: %d", g.Status)
	}
	if entryCount(t) != 3 {
		t.Errorf("total entries %v", entryCount(t))
	}
	// shrink by end date: cutoff 28 Feb keeps 31 Jan, 28 Feb
	r = putSeries(t, rid, f, map[string]any{"endDate": "2026-03-30"})
	if r.Status != 200 || len(dates(r)) != 2 || r.Body["endDate"] != "2026-02-28" {
		t.Errorf("shrink by end date: %d %s", r.Status, r.Raw)
	}
	// below 2 is rejected and changes nothing — not even the bulk fields
	r = putSeries(t, rid, f, map[string]any{"occurrences": 1, "amount": 12345})
	if r.Status != 400 {
		t.Errorf("shrink to 1: %d", r.Status)
	}
	g := call(t, "GET", fmt.Sprintf("/api/v1/recurring-expenses/%d", rid), nil)
	if g.Body["amount"].(float64) == 12345 || len(dates(g)) != 2 {
		t.Errorf("failed update must not change anything: %s", g.Raw)
	}
}

func TestRecurringResizeRules(t *testing.T) {
	f := seed(t)
	rid := id(newSeries(t, f, map[string]any{"occurrences": 4}).Body["id"]) // monthly from 31 Jan 2026
	before := entryCount(t)
	bad := []map[string]any{
		{"occurrences": 53},
		{"occurrences": 0},
		{"endDate": "2028-02-01"},                   // more than 2 years after the start date
		{"endDate": "2026-02-27"},                   // fewer than 2 entries
		{"endDate": "nope"},                         // bad format
		{"occurrences": 6, "endDate": "2026-06-30"}, // both
	}
	for i, m := range bad {
		if r := putSeries(t, rid, f, m); r.Status != 400 {
			t.Errorf("case %d %v: %d %s", i, m, r.Status, r.Raw)
		}
	}
	if entryCount(t) != before {
		t.Error("rejected resize changed entries")
	}
	// 2-year limit is relative to the original start date: 31 Jan 2028 is the max
	if r := putSeries(t, rid, f, map[string]any{"endDate": "2028-01-31"}); r.Status != 200 || r.Body["occurrences"].(float64) != 25 {
		t.Errorf("max end date: %d %s", r.Status, r.Raw)
	}
	if r := putSeries(t, 99999, f, map[string]any{"occurrences": 5}); r.Status != 404 {
		t.Errorf("missing series: %d", r.Status)
	}
}

func TestRecurringExtendDoesNotRecreateDeletedEntries(t *testing.T) {
	f := seed(t)
	s := newSeries(t, f, map[string]any{"occurrences": 4})
	rid := id(s.Body["id"])
	second := id(s.Body["expenses"].([]any)[1].(map[string]any)["id"])
	call(t, "DELETE", fmt.Sprintf("/api/v1/expenses/%d", second), nil)

	r := putSeries(t, rid, f, map[string]any{"occurrences": 6})
	if r.Status != 200 {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	// 3 survivors + 2 new; the manually deleted 28 Feb stays gone
	if got := strings.Join(dates(r), ","); got != "2026-01-31,2026-03-31,2026-04-30,2026-05-31,2026-06-30" {
		t.Errorf("dates: %s", got)
	}
}

func TestRecurringShrinkRemovesEditedLaterEntries(t *testing.T) {
	f := seed(t)
	s := newSeries(t, f, map[string]any{"occurrences": 5, "frequency": "WEEKLY", "startDate": "2026-01-01"})
	rid := id(s.Body["id"])
	entries := s.Body["expenses"].([]any)
	// move the 2nd entry's date far into the future via an individual edit
	moved := id(entries[1].(map[string]any)["id"])
	call(t, "PUT", fmt.Sprintf("/api/v1/expenses/%d", moved), map[string]any{
		"date": "2026-12-01", "amount": 1, "categoryId": f.food, "subcategoryId": f.dining})
	r := putSeries(t, rid, f, map[string]any{"occurrences": 3})
	// removal is by date: the entry moved past the new end disappears along with the 4th/5th
	if r.Status != 200 || len(dates(r)) != 2 {
		t.Errorf("%d %s", r.Status, r.Raw)
	}
	if g := call(t, "GET", fmt.Sprintf("/api/v1/expenses/%d", moved), nil); g.Status != 404 {
		t.Errorf("moved entry should be removed: %d", g.Status)
	}
}

func TestRecurringResizeAndListStayConsistent(t *testing.T) {
	f := seed(t)
	other := addExpense(t, f.food, f.dining, "2026-02-10", 5, nil) // unrelated ordinary expense
	rid := id(newSeries(t, f, map[string]any{"occurrences": 4}).Body["id"])
	putSeries(t, rid, f, map[string]any{"occurrences": 2})
	putSeries(t, rid, f, map[string]any{"occurrences": 8})
	l := call(t, "GET", "/api/v1/expenses?pageSize=100", nil)
	if l.Body["totalItems"].(float64) != 9 {
		t.Errorf("want 8 series entries + 1 ordinary, got %v", l.Body["totalItems"])
	}
	if g := call(t, "GET", fmt.Sprintf("/api/v1/expenses/%d", other), nil); g.Status != 200 {
		t.Errorf("ordinary expense must be untouched: %d", g.Status)
	}
}

// ---------- category types and savings summary ----------

type typed struct{ salary, salarySub, food, foodSub, invest, investSub int64 }

func seedTyped(t *testing.T) typed {
	t.Helper()
	reset(t)
	mk := func(name, typ string) (int64, int64) {
		body := map[string]any{"name": name}
		if typ != "" {
			body["type"] = typ
		}
		r := call(t, "POST", "/api/v1/categories", body)
		if r.Status != 201 {
			t.Fatalf("create %s: %d %s", name, r.Status, r.Raw)
		}
		cid := id(r.Body["id"])
		s := call(t, "POST", fmt.Sprintf("/api/v1/categories/%d/subcategories", cid), map[string]any{"name": name + " sub"})
		return cid, id(s.Body["id"])
	}
	var x typed
	x.salary, x.salarySub = mk("Salary", "INCOME")
	x.food, x.foodSub = mk("Food", "") // default type
	x.invest, x.investSub = mk("Stocks", "INVESTMENT")
	return x
}

func summary(t *testing.T, q string) map[string]map[string]float64 {
	t.Helper()
	r := call(t, "GET", "/api/v1/summary?"+q, nil)
	if r.Status != 200 {
		t.Fatalf("summary %q: %d %s", q, r.Status, r.Raw)
	}
	out := map[string]map[string]float64{}
	for k, v := range r.Body {
		out[k] = map[string]float64{}
		for kk, vv := range v.(map[string]any) {
			out[k][kk] = vv.(float64)
		}
	}
	return out
}

func TestCategoryTypeDefaultsAndValidation(t *testing.T) {
	x := seedTyped(t)
	get := func(cid int64) string {
		return call(t, "GET", fmt.Sprintf("/api/v1/categories/%d", cid), nil).Body["type"].(string)
	}
	if get(x.salary) != "INCOME" || get(x.food) != "EXPENSE" || get(x.invest) != "INVESTMENT" {
		t.Error("types not stored / defaulted")
	}
	// list includes the type
	var cats []map[string]any
	_ = json.Unmarshal(call(t, "GET", "/api/v1/categories", nil).Raw, &cats)
	for _, c := range cats {
		if c["type"] == nil || c["type"] == "" {
			t.Errorf("category without type: %v", c)
		}
	}
	if r := call(t, "POST", "/api/v1/categories", map[string]any{"name": "Bad", "type": "SAVINGS"}); r.Status != 400 {
		t.Errorf("invalid type: %d", r.Status)
	}
	if r := call(t, "POST", "/api/v1/categories", map[string]any{"name": "lower", "type": "income"}); r.Status != 400 {
		t.Errorf("types are upper-case: %d", r.Status)
	}
	// expense responses carry the category type
	eid := addExpense(t, x.salary, x.salarySub, "2026-01-01", 100, nil)
	g := call(t, "GET", fmt.Sprintf("/api/v1/expenses/%d", eid), nil)
	if g.Body["category"].(map[string]any)["type"] != "INCOME" {
		t.Errorf("expense category type: %s", g.Raw)
	}
}

func TestCategoryTypeChangeRules(t *testing.T) {
	x := seedTyped(t)
	put := func(cid int64, body map[string]any) resp {
		return call(t, "PUT", fmt.Sprintf("/api/v1/categories/%d", cid), body)
	}
	// no entries yet: allowed
	if r := put(x.food, map[string]any{"name": "Food", "type": "INCOME"}); r.Status != 200 || r.Body["type"] != "INCOME" {
		t.Fatalf("change without entries: %d %s", r.Status, r.Raw)
	}
	// omitted type keeps it
	if r := put(x.food, map[string]any{"name": "Food2"}); r.Status != 200 || r.Body["type"] != "INCOME" {
		t.Errorf("omitted type should keep: %d %s", r.Status, r.Raw)
	}
	// with an expense: blocked, with a message; unchanged afterwards
	addExpense(t, x.food, x.foodSub, "2026-01-01", 10, nil)
	r := put(x.food, map[string]any{"name": "Food2", "type": "EXPENSE"})
	if r.Status != 409 || !strings.Contains(string(r.Raw), "cannot change the type") {
		t.Errorf("blocked change: %d %s", r.Status, r.Raw)
	}
	if g := call(t, "GET", fmt.Sprintf("/api/v1/categories/%d", x.food), nil); g.Body["type"] != "INCOME" {
		t.Errorf("type changed despite conflict: %s", g.Raw)
	}
	// renaming / recolouring while keeping the type is still fine
	if r := put(x.food, map[string]any{"name": "Groceries", "color": "#123456", "type": "INCOME"}); r.Status != 200 {
		t.Errorf("rename with same type: %d %s", r.Status, r.Raw)
	}
	// a recurring series also counts as usage
	rid := id(newSeries(t, fixture{food: x.invest, dining: x.investSub}, nil).Body["id"])
	if r := put(x.invest, map[string]any{"name": "Stocks", "type": "EXPENSE"}); r.Status != 409 {
		t.Errorf("series should block: %d", r.Status)
	}
	call(t, "DELETE", fmt.Sprintf("/api/v1/recurring-expenses/%d", rid), nil)
	if r := put(x.invest, map[string]any{"name": "Stocks", "type": "EXPENSE"}); r.Status != 200 {
		t.Errorf("after series removed: %d %s", r.Status, r.Raw)
	}
	if r := put(x.invest, map[string]any{"name": "Stocks", "type": "NOPE"}); r.Status != 400 {
		t.Errorf("invalid type on update: %d", r.Status)
	}
}

func TestSummaryTotalsAndSavings(t *testing.T) {
	x := seedTyped(t)
	// today = 2026-12-26 in all queries below
	addExpense(t, x.salary, x.salarySub, "2026-12-01", 100000, nil)   // income, this month
	addExpense(t, x.salary, x.salarySub, "2026-06-01", 90000.50, nil) // income, earlier this year
	addExpense(t, x.food, x.foodSub, "2026-12-10", 12000.25, nil)     // expense, this month
	addExpense(t, x.food, x.foodSub, "2026-03-10", 5000, nil)         // expense, earlier this year
	addExpense(t, x.invest, x.investSub, "2026-12-15", 20000, nil)    // investment, this month
	addExpense(t, x.food, x.foodSub, "2025-12-31", 777, nil)          // last year
	addExpense(t, x.food, x.foodSub, "2026-12-30", 400, nil)          // later this month, after "today"

	s := summary(t, "today=2026-12-26")
	// YTD: 1 Jan..26 Dec (excludes 2025 and the 30 Dec entry)
	if y := s["ytd"]; y["income"] != 190000.50 || y["expense"] != 17000.25 || y["investment"] != 20000 || y["savings"] != 173000.25 {
		t.Errorf("ytd: %v", y)
	}
	// month: the whole of December, including the 30th
	if m := s["month"]; m["income"] != 100000 || m["expense"] != 12400.25 || m["investment"] != 20000 || m["savings"] != 87599.75 {
		t.Errorf("month: %v", m)
	}
	// filtered with no filters: all-time
	if f := s["filtered"]; f["income"] != 190000.50 || f["expense"] != 18177.25 || f["savings"] != 171823.25 {
		t.Errorf("filtered (all time): %v", f)
	}
	// investments are part of savings, not deducted: savings == income - expense exactly
	for k, v := range s {
		if v["savings"] != v["income"]-v["expense"] {
			t.Errorf("%s: savings %v != income-expense", k, v)
		}
	}
}

func TestSummaryFiltersOnlyAffectFilteredScope(t *testing.T) {
	x := seedTyped(t)
	addExpense(t, x.salary, x.salarySub, "2026-12-01", 5000, "UPI")
	addExpense(t, x.food, x.foodSub, "2026-12-02", 1000, "CASH")
	addExpense(t, x.food, x.foodSub, "2026-11-02", 300, "CASH")

	s := summary(t, fmt.Sprintf("today=2026-12-26&categoryId=%d", x.food))
	if f := s["filtered"]; f["expense"] != 1300 || f["income"] != 0 || f["savings"] != -1300 {
		t.Errorf("category filter (negative savings): %v", f)
	}
	if s["ytd"]["income"] != 5000 || s["month"]["income"] != 5000 {
		t.Errorf("ytd/month must ignore filters: %v %v", s["ytd"], s["month"])
	}
	s = summary(t, "today=2026-12-26&dateFrom=2026-12-01&dateTo=2026-12-31")
	if f := s["filtered"]; f["expense"] != 1000 || f["income"] != 5000 {
		t.Errorf("date range: %v", f)
	}
	s = summary(t, fmt.Sprintf("today=2026-12-26&subcategoryId=%d", x.salarySub))
	if f := s["filtered"]; f["income"] != 5000 || f["expense"] != 0 {
		t.Errorf("subcategory filter: %v", f)
	}
	s = summary(t, fmt.Sprintf("today=2026-12-26&paymentMethodId=%d", pmCash))
	if f := s["filtered"]; f["expense"] != 1300 || f["income"] != 0 {
		t.Errorf("payment filter: %v", f)
	}
}

func TestSummaryEmptyAndInvalid(t *testing.T) {
	seedTyped(t)
	s := summary(t, "today=2026-12-26")
	for scope, v := range s {
		if v["income"] != 0 || v["expense"] != 0 || v["investment"] != 0 || v["savings"] != 0 {
			t.Errorf("%s should be all zero: %v", scope, v)
		}
	}
	for _, q := range []string{"today=26-12-2026", "dateFrom=nope", "dateFrom=2026-02-01&dateTo=2026-01-01", "categoryId=0"} {
		if r := call(t, "GET", "/api/v1/summary?"+q, nil); r.Status != 400 {
			t.Errorf("%s: %d", q, r.Status)
		}
	}
	if r := call(t, "GET", "/api/v1/summary", nil); r.Status != 200 { // today defaults to now
		t.Errorf("no params: %d", r.Status)
	}
}

func TestSummaryCountsRecurringEntriesByType(t *testing.T) {
	x := seedTyped(t)
	// monthly salary series: 3 entries from 2026-10-25 .. 2026-12-25
	newSeries(t, fixture{food: x.salary, dining: x.salarySub}, map[string]any{
		"startDate": "2026-10-25", "occurrences": 3, "amount": 50000})
	s := summary(t, "today=2026-12-26")
	if s["ytd"]["income"] != 150000 || s["month"]["income"] != 50000 {
		t.Errorf("series income: ytd=%v month=%v", s["ytd"], s["month"])
	}
}

func TestFilterByCategoryType(t *testing.T) {
	x := seedTyped(t)
	addExpense(t, x.salary, x.salarySub, "2026-12-01", 5000, nil)
	addExpense(t, x.salary, x.salarySub, "2026-12-15", 700, nil)
	addExpense(t, x.food, x.foodSub, "2026-12-02", 1000, "CASH")
	addExpense(t, x.food, x.foodSub, "2026-11-02", 300, nil)
	addExpense(t, x.invest, x.investSub, "2026-12-03", 2000, nil)

	list := func(q string) map[string]any {
		t.Helper()
		r := call(t, "GET", "/api/v1/expenses?"+q, nil)
		if r.Status != 200 {
			t.Fatalf("%s: %d %s", q, r.Status, r.Raw)
		}
		return r.Body
	}
	for _, c := range []struct {
		q     string
		count float64
		total float64
	}{
		{"categoryType=INCOME", 2, 5700},
		{"categoryType=EXPENSE", 2, 1300},
		{"categoryType=INVESTMENT", 1, 2000},
		{"categoryType=income", 2, 5700}, // case-insensitive
		{"", 5, 9000},
		{"categoryType=EXPENSE&dateFrom=2026-12-01", 1, 1000},
		{fmt.Sprintf("categoryType=INCOME&categoryId=%d", x.salary), 2, 5700},
		{fmt.Sprintf("categoryType=INCOME&categoryId=%d", x.food), 0, 0}, // category of another type
		{fmt.Sprintf("categoryType=EXPENSE&paymentMethodId=%d", pmCash), 1, 1000},
	} {
		b := list(c.q)
		if b["totalItems"].(float64) != c.count || b["totalAmount"].(float64) != c.total {
			t.Errorf("%q: got %v items / %v, want %v / %v", c.q, b["totalItems"], b["totalAmount"], c.count, c.total)
		}
	}
	if r := call(t, "GET", "/api/v1/expenses?categoryType=SAVINGS", nil); r.Status != 400 || errFields(r)["categoryType"] == nil {
		t.Errorf("invalid type: %d %s", r.Status, r.Raw)
	}

	// the filtered scope of the summary follows the type; ytd/month ignore it
	s := summary(t, "today=2026-12-26&categoryType=INCOME")
	if f := s["filtered"]; f["income"] != 5700 || f["expense"] != 0 || f["investment"] != 0 || f["savings"] != 5700 {
		t.Errorf("filtered income: %v", f)
	}
	if s["ytd"]["expense"] != 1300 || s["ytd"]["income"] != 5700 || s["month"]["investment"] != 2000 {
		t.Errorf("ytd/month must ignore the filter: %v %v", s["ytd"], s["month"])
	}
	s = summary(t, "today=2026-12-26&categoryType=EXPENSE")
	if f := s["filtered"]; f["expense"] != 1300 || f["income"] != 0 || f["savings"] != -1300 {
		t.Errorf("filtered expense: %v", f)
	}
	if r := call(t, "GET", "/api/v1/summary?categoryType=nope", nil); r.Status != 400 {
		t.Errorf("summary invalid type: %d", r.Status)
	}
}

// ---------- analytics ----------

// addPaid creates an expense with an optional payment method and payer.
func addPaid(t *testing.T, cat, sub int64, date string, amount float64, pm, payer int64) {
	t.Helper()
	body := map[string]any{"date": date, "amount": amount, "categoryId": cat, "subcategoryId": sub}
	if pm != 0 {
		body["paymentMethodId"] = pm
	}
	if payer != 0 {
		body["paidById"] = payer
	}
	if r := call(t, "POST", "/api/v1/expenses", body); r.Status != 201 {
		t.Fatalf("create: %d %s", r.Status, r.Raw)
	}
}

type slice struct {
	ID     any     `json:"id"`
	Name   string  `json:"name"`
	Color  string  `json:"color"`
	Amount float64 `json:"amount"`
	Count  int     `json:"count"`
}
type analyticsBody struct {
	BreakdownType   string  `json:"breakdownType"`
	ByCategory      []slice `json:"byCategory"`
	ByPaymentMethod []slice `json:"byPaymentMethod"`
	ByPaidBy        []slice `json:"byPaidBy"`
	Monthly         []struct {
		Month      string  `json:"month"`
		Income     float64 `json:"income"`
		Expense    float64 `json:"expense"`
		Investment float64 `json:"investment"`
	} `json:"monthly"`
}

func analytics(t *testing.T, q string) analyticsBody {
	t.Helper()
	r := call(t, "GET", "/api/v1/analytics?"+q, nil)
	if r.Status != 200 {
		t.Fatalf("analytics %q: %d %s", q, r.Status, r.Raw)
	}
	var a analyticsBody
	if err := json.Unmarshal(r.Raw, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAnalyticsBreakdownsAndMonthlyTrend(t *testing.T) {
	x := seedTyped(t)
	// a second expense category to rank against Food
	r := call(t, "POST", "/api/v1/categories", map[string]any{"name": "Travel", "color": "#0ea5e9"})
	travel := id(r.Body["id"])
	ts := id(call(t, "POST", fmt.Sprintf("/api/v1/categories/%d/subcategories", travel), map[string]any{"name": "Cab"}).Body["id"])

	addPaid(t, x.salary, x.salarySub, "2026-11-01", 50000, 0, riju)    // income
	addPaid(t, x.invest, x.investSub, "2026-11-20", 7000, pmUPI, riju) // investment
	addPaid(t, x.food, x.foodSub, "2026-11-05", 1200.50, pmUPI, riju)  // expenses from here
	addPaid(t, x.food, x.foodSub, "2026-12-05", 300, pmCash, maddy)
	addPaid(t, travel, ts, "2026-12-07", 2500, pmUPI, maddy)
	addPaid(t, travel, ts, "2026-12-09", 100, 0, 0) // no method, no payer

	a := analytics(t, "")
	if a.BreakdownType != "EXPENSE" {
		t.Errorf("breakdown defaults to expenses: %s", a.BreakdownType)
	}
	// categories: expenses only, largest first, with colour and count
	if len(a.ByCategory) != 2 || a.ByCategory[0].Name != "Travel" || a.ByCategory[0].Amount != 2600 || a.ByCategory[0].Count != 2 ||
		a.ByCategory[0].Color != "#0ea5e9" || a.ByCategory[1].Name != "Food" || a.ByCategory[1].Amount != 1500.50 {
		t.Errorf("by category: %+v", a.ByCategory)
	}
	// payment methods: UPI 1200.50+2500, Cash 300, unspecified 100 (null id)
	pm := map[string]slice{}
	for _, s := range a.ByPaymentMethod {
		pm[s.Name] = s
	}
	if len(a.ByPaymentMethod) != 3 || pm["UPI"].Amount != 3700.50 || pm["Cash"].Amount != 300 || pm[""].Amount != 100 || pm[""].ID != nil {
		t.Errorf("by payment method: %+v", a.ByPaymentMethod)
	}
	if a.ByPaymentMethod[0].Name != "UPI" {
		t.Errorf("largest first: %+v", a.ByPaymentMethod)
	}
	// payers: Maddy 2800, Riju 1200.50, unspecified 100
	by := map[string]float64{}
	for _, s := range a.ByPaidBy {
		by[s.Name] = s.Amount
	}
	if by["Maddy"] != 2800 || by["Riju"] != 1200.50 || by[""] != 100 || len(a.ByPaidBy) != 3 {
		t.Errorf("by payer: %+v", a.ByPaidBy)
	}
	// monthly trend covers every type, oldest first
	if len(a.Monthly) != 2 || a.Monthly[0].Month != "2026-11" || a.Monthly[1].Month != "2026-12" {
		t.Fatalf("months: %+v", a.Monthly)
	}
	if m := a.Monthly[0]; m.Income != 50000 || m.Expense != 1200.50 || m.Investment != 7000 {
		t.Errorf("november: %+v", m)
	}
	if m := a.Monthly[1]; m.Income != 0 || m.Expense != 2900 || m.Investment != 0 {
		t.Errorf("december: %+v", m)
	}

	// the type filter switches what the breakdowns describe
	inc := analytics(t, "categoryType=INCOME")
	if inc.BreakdownType != "INCOME" || len(inc.ByCategory) != 1 || inc.ByCategory[0].Name != "Salary" || inc.ByCategory[0].Amount != 50000 {
		t.Errorf("income breakdown: %+v", inc)
	}
	if len(inc.Monthly) != 1 || inc.Monthly[0].Income != 50000 || inc.Monthly[0].Expense != 0 {
		t.Errorf("income-only trend: %+v", inc.Monthly)
	}
}

func TestAnalyticsHonoursFiltersAndEmpty(t *testing.T) {
	x := seedTyped(t)
	addPaid(t, x.food, x.foodSub, "2026-11-05", 100, pmUPI, riju)
	addPaid(t, x.food, x.foodSub, "2026-12-05", 200, pmCash, maddy)

	if a := analytics(t, "dateFrom=2026-12-01&dateTo=2026-12-31"); len(a.Monthly) != 1 || a.Monthly[0].Month != "2026-12" || a.ByCategory[0].Amount != 200 {
		t.Errorf("date range: %+v", a)
	}
	if a := analytics(t, fmt.Sprintf("paidById=%d", riju)); len(a.ByPaidBy) != 1 || a.ByPaidBy[0].Name != "Riju" || a.ByCategory[0].Amount != 100 {
		t.Errorf("payer filter: %+v", a)
	}
	if a := analytics(t, "paymentMethodId=none"); len(a.ByCategory) != 0 {
		t.Errorf("no entries without a method: %+v", a)
	}
	if a := analytics(t, fmt.Sprintf("categoryId=%d&subcategoryId=%d", x.food, x.foodSub)); a.ByCategory[0].Amount != 300 {
		t.Errorf("category filter: %+v", a)
	}
	// empty results are empty arrays, never null
	r := call(t, "GET", "/api/v1/analytics?dateFrom=2000-01-01&dateTo=2000-01-31", nil)
	for _, k := range []string{"byCategory", "byPaymentMethod", "byPaidBy", "monthly"} {
		if arr, ok := r.Body[k].([]any); !ok || len(arr) != 0 {
			t.Errorf("%s should be an empty array: %s", k, r.Raw)
		}
	}
	for _, q := range []string{"categoryType=bogus", "dateFrom=nope", "dateFrom=2026-12-31&dateTo=2026-01-01"} {
		if r := call(t, "GET", "/api/v1/analytics?"+q, nil); r.Status != 400 {
			t.Errorf("%q should be 400, got %d", q, r.Status)
		}
	}
}

func TestAnalyticsLimitsMonthlyTrend(t *testing.T) {
	x := seedTyped(t)
	for m := 0; m < 40; m++ {
		y, mo := 2023+m/12, m%12+1
		addPaid(t, x.food, x.foodSub, fmt.Sprintf("%d-%02d-01", y, mo), 10, 0, 0)
	}
	a := analytics(t, "")
	if len(a.Monthly) != 36 || a.Monthly[0].Month != "2023-05" || a.Monthly[35].Month != "2026-04" {
		t.Errorf("want the latest 36 months, got %d: first %s last %s", len(a.Monthly), a.Monthly[0].Month, a.Monthly[len(a.Monthly)-1].Month)
	}
}

// ---------- spend over time by category and subcategory ----------

type seriesNode struct {
	ID            int64        `json:"id"`
	Name          string       `json:"name"`
	Color         string       `json:"color"`
	Total         float64      `json:"total"`
	Series        []float64    `json:"series"`
	Subcategories []seriesNode `json:"subcategories"`
}
type seriesBody struct {
	BreakdownType string       `json:"breakdownType"`
	Granularity   string       `json:"granularity"`
	Periods       []string     `json:"periods"`
	Truncated     bool         `json:"truncated"`
	Categories    []seriesNode `json:"categories"`
}

func spendSeries(t *testing.T, q string) seriesBody {
	t.Helper()
	r := call(t, "GET", "/api/v1/analytics/series?"+q, nil)
	if r.Status != 200 {
		t.Fatalf("series %q: %d %s", q, r.Status, r.Raw)
	}
	var b seriesBody
	if err := json.Unmarshal(r.Raw, &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func sameSeries(got, want []float64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestSpendSeriesByDayWeekAndMonth(t *testing.T) {
	x := seedTyped(t)
	cab := id(call(t, "POST", fmt.Sprintf("/api/v1/categories/%d/subcategories", x.food), map[string]any{"name": "Cab"}).Body["id"])
	travel := id(call(t, "POST", "/api/v1/categories", map[string]any{"name": "Travel", "color": "#0ea5e9"}).Body["id"])
	flights := id(call(t, "POST", fmt.Sprintf("/api/v1/categories/%d/subcategories", travel), map[string]any{"name": "Flights"}).Body["id"])

	// Sun 27 Dec 2026 is the end of one ISO week; Mon 28 Dec starts the next, which runs into January
	addPaid(t, x.food, x.foodSub, "2026-12-27", 100, pmUPI, riju)
	addPaid(t, x.food, x.foodSub, "2026-12-28", 200.50, pmUPI, riju)
	addPaid(t, x.food, cab, "2026-12-28", 50, pmCash, maddy)
	addPaid(t, x.food, x.foodSub, "2027-01-03", 25, 0, 0) // Sunday, same week as 28 Dec
	addPaid(t, x.food, x.foodSub, "2027-01-04", 10, 0, 0) // next Monday
	addPaid(t, travel, flights, "2026-12-30", 9000, pmUPI, riju)
	addPaid(t, x.salary, x.salarySub, "2026-12-28", 70000, 0, riju) // income: not in an expense series

	day := spendSeries(t, "granularity=day")
	if day.BreakdownType != "EXPENSE" || day.Granularity != "day" || day.Truncated {
		t.Errorf("header: %+v", day)
	}
	// the axis has every day from the first to the last with spend, gaps as zero
	if len(day.Periods) != 9 || day.Periods[0] != "2026-12-27" || day.Periods[8] != "2027-01-04" {
		t.Fatalf("day periods: %v", day.Periods)
	}
	if len(day.Categories) != 2 || day.Categories[0].Name != "Travel" || day.Categories[0].Total != 9000 || day.Categories[0].Color != "#0ea5e9" {
		t.Fatalf("largest category first: %+v", day.Categories)
	}
	food := day.Categories[1]
	// 27 Dec, 28 Dec (200.50 + 50), five quiet days, 3 Jan, 4 Jan
	wantFood := []float64{100, 250.50, 0, 0, 0, 0, 0, 25, 10}
	if food.Name != "Food" || food.Total != 385.50 || !sameSeries(food.Series, wantFood) {
		t.Errorf("food: total %v series %v want %v", food.Total, food.Series, wantFood)
	}
	if tr := day.Categories[0]; !sameSeries(tr.Series, []float64{0, 0, 0, 9000, 0, 0, 0, 0, 0}) {
		t.Errorf("travel day series: %v", tr.Series)
	}
	if len(food.Subcategories) != 2 || food.Subcategories[0].Name != "Food sub" || food.Subcategories[0].Total != 335.50 ||
		food.Subcategories[1].Name != "Cab" || food.Subcategories[1].Total != 50 || food.Subcategories[1].Series[1] != 50 {
		t.Errorf("subcategories: %+v", food.Subcategories)
	}

	// weeks start on Monday: 21 Dec holds the 27th, 28 Dec holds the 28th to 3 Jan, 4 Jan holds the 4th
	week := spendSeries(t, "granularity=week")
	if len(week.Periods) != 3 || week.Periods[0] != "2026-12-21" || week.Periods[1] != "2026-12-28" || week.Periods[2] != "2027-01-04" {
		t.Fatalf("week periods: %v", week.Periods)
	}
	if w := week.Categories[1]; !sameSeries(w.Series, []float64{100, 275.50, 10}) {
		t.Errorf("food week series: %v", w.Series)
	}
	if tr := week.Categories[0]; !sameSeries(tr.Series, []float64{0, 9000, 0}) {
		t.Errorf("travel week series: %v", tr.Series)
	}

	month := spendSeries(t, "granularity=month")
	if len(month.Periods) != 2 || month.Periods[0] != "2026-12-01" || month.Periods[1] != "2027-01-01" {
		t.Fatalf("month periods: %v", month.Periods)
	}
	if m := month.Categories[1]; !sameSeries(m.Series, []float64{350.50, 35}) {
		t.Errorf("food month series: %v", m.Series)
	}

	// default granularity is day
	if d := spendSeries(t, ""); d.Granularity != "day" || len(d.Periods) != 9 {
		t.Errorf("default: %+v", d)
	}
}

func TestSpendSeriesFiltersTypeAndEmpty(t *testing.T) {
	x := seedTyped(t)
	addPaid(t, x.food, x.foodSub, "2026-12-05", 100, pmUPI, riju)
	addPaid(t, x.food, x.foodSub, "2026-12-07", 200, pmCash, maddy)
	addPaid(t, x.salary, x.salarySub, "2026-12-05", 5000, 0, riju)
	addPaid(t, x.invest, x.investSub, "2026-12-06", 700, pmUPI, riju)

	// the type filter picks what the charts describe
	for typ, want := range map[string]string{"INCOME": "Salary", "INVESTMENT": "Stocks", "EXPENSE": "Food"} {
		s := spendSeries(t, "granularity=month&categoryType="+typ)
		if s.BreakdownType != typ || len(s.Categories) != 1 || s.Categories[0].Name != want {
			t.Errorf("%s: %+v", typ, s)
		}
	}
	// other filters narrow it
	if s := spendSeries(t, fmt.Sprintf("granularity=day&paidById=%d", maddy)); len(s.Categories) != 1 || s.Categories[0].Total != 200 {
		t.Errorf("payer filter: %+v", s.Categories)
	}
	if s := spendSeries(t, "granularity=day&paymentMethodId=none"); len(s.Categories) != 0 {
		t.Errorf("no entries without a method: %+v", s.Categories)
	}
	// a date filter sets the axis, with empty days on it
	s := spendSeries(t, "granularity=day&dateFrom=2026-12-04&dateTo=2026-12-08")
	if len(s.Periods) != 5 || s.Periods[0] != "2026-12-04" || s.Periods[4] != "2026-12-08" || !sameSeries(s.Categories[0].Series, []float64{0, 100, 0, 200, 0}) {
		t.Errorf("date axis: %v %+v", s.Periods, s.Categories)
	}
	// nothing found: empty lists, never null
	r := call(t, "GET", "/api/v1/analytics/series?dateFrom=2000-01-01&dateTo=2000-01-31", nil)
	for _, k := range []string{"periods", "categories"} {
		if arr, ok := r.Body[k].([]any); !ok || len(arr) != 0 {
			t.Errorf("%s should be an empty array: %s", k, r.Raw)
		}
	}
	for _, q := range []string{"granularity=hourly", "categoryType=bogus", "dateFrom=nope", "dateFrom=2026-12-31&dateTo=2026-01-01"} {
		if r := call(t, "GET", "/api/v1/analytics/series?"+q, nil); r.Status != 400 {
			t.Errorf("%q should be 400, got %d", q, r.Status)
		}
	}
}

func TestSpendSeriesKeepsTheLatestPeriods(t *testing.T) {
	x := seedTyped(t)
	addPaid(t, x.food, x.foodSub, "2026-01-01", 999, 0, 0) // outside the last 92 days of a day series
	addPaid(t, x.food, x.foodSub, "2026-04-10", 10, 0, 0)  // 99 days after 1 Jan: the 92-day window starts on 9 Jan
	s := spendSeries(t, "granularity=day")
	if len(s.Periods) != 92 || !s.Truncated || s.Periods[91] != "2026-04-10" || s.Periods[0] != "2026-01-09" {
		t.Fatalf("latest 92 days: n=%d truncated=%v %s..%s", len(s.Periods), s.Truncated, s.Periods[0], s.Periods[len(s.Periods)-1])
	}
	if s.Categories[0].Total != 10 {
		t.Errorf("only spend inside the shown days counts: %+v", s.Categories[0])
	}
	// the same data by month is not truncated
	if m := spendSeries(t, "granularity=month"); m.Truncated || len(m.Periods) != 4 {
		t.Errorf("month: %+v", m)
	}
}

func TestSpendSeriesIsPerAccount(t *testing.T) {
	x := seedTyped(t)
	addPaid(t, x.food, x.foodSub, "2026-12-05", 100, pmUPI, riju)

	// Sam works in account 2 with a category of his own
	cat := callAs(t, tokSam, "POST", "/api/v1/categories", map[string]any{"name": "Pets"})
	if cat.Status != 201 {
		t.Fatalf("sam category: %d %s", cat.Status, cat.Raw)
	}
	cid := id(cat.Body["id"])
	sub := callAs(t, tokSam, "POST", fmt.Sprintf("/api/v1/categories/%d/subcategories", cid), map[string]any{"name": "Vet"})
	if r := callAs(t, tokSam, "POST", "/api/v1/expenses", map[string]any{"date": "2026-12-05", "amount": 555, "categoryId": cid, "subcategoryId": id(sub.Body["id"])}); r.Status != 201 {
		t.Fatalf("sam expense: %d %s", r.Status, r.Raw)
	}

	mine := spendSeries(t, "granularity=day")
	if len(mine.Categories) != 1 || mine.Categories[0].Name != "Food" || mine.Categories[0].Total != 100 {
		t.Errorf("account 1 must see only its own spend: %+v", mine.Categories)
	}
	r := callAs(t, tokSam, "GET", "/api/v1/analytics/series?granularity=day", nil)
	var his seriesBody
	_ = json.Unmarshal(r.Raw, &his)
	if r.Status != 200 || len(his.Categories) != 1 || his.Categories[0].Name != "Pets" || his.Categories[0].Total != 555 {
		t.Errorf("account 2 must see only its own spend: %d %s", r.Status, r.Raw)
	}
	if r := callAs(t, "", "GET", "/api/v1/analytics/series", nil); r.Status != 401 {
		t.Errorf("signed out must be 401, got %d", r.Status)
	}
}

// ---------- CSV export ----------

func exportCSV(t *testing.T, q string) (*http.Response, [][]string) {
	t.Helper()
	req, _ := http.NewRequest("GET", server.URL+"/api/v1/expenses/export?"+q, nil)
	req.AddCookie(&http.Cookie{Name: "mb_session", Value: tokAdmin})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("export %q: %d %s", q, res.StatusCode, raw)
	}
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF")))).ReadAll()
	if err != nil {
		t.Fatalf("invalid csv: %v\n%s", err, raw)
	}
	return res, rows
}

func TestExportCSVFiltersAndContent(t *testing.T) {
	x := seedTyped(t)
	addPaid(t, x.salary, x.salarySub, "2026-11-01", 50000, 0, riju)
	addPaid(t, x.food, x.foodSub, "2026-11-05", 1200.5, pmUPI, riju)
	addPaid(t, x.food, x.foodSub, "2026-12-05", 300, pmCash, maddy)
	r := call(t, "POST", "/api/v1/expenses", map[string]any{"date": "2026-12-09", "amount": 99.99, "categoryId": x.food, "subcategoryId": x.foodSub,
		"description": "=SUM(A1), \"quoted\"\nnewline"})
	if r.Status != 201 {
		t.Fatalf("create: %d %s", r.Status, r.Raw)
	}

	res, rows := exportCSV(t, "")
	if res.Header.Get("Content-Type") != "text/csv; charset=utf-8" || !strings.Contains(res.Header.Get("Content-Disposition"), "attachment") {
		t.Errorf("headers: %v", res.Header)
	}
	if len(rows) != 5 || rows[0][0] != "ID" || rows[0][7] != "Amount (INR)" {
		t.Fatalf("all entries expected (header + 4): %v", rows)
	}
	// default order: newest first
	if rows[1][1] != "2026-12-09" || rows[4][1] != "2026-11-01" {
		t.Errorf("order: %v", rows)
	}
	byDate := map[string][]string{}
	for _, row := range rows[1:] {
		byDate[row[1]] = row
	}
	if g := byDate["2026-11-01"]; g[2] != "Income" || g[3] != "Salary" || g[5] != "" || g[6] != "Riju" || g[7] != "50000.00" || g[9] != "No" {
		t.Errorf("income row: %q", g)
	}
	if g := byDate["2026-11-05"]; g[2] != "Expense" || g[5] != "UPI" || g[7] != "1200.50" {
		t.Errorf("expense row: %q", g)
	}
	if g := byDate["2026-12-09"]; g[7] != "99.99" || g[8] != "'=SUM(A1), \"quoted\"\nnewline" {
		t.Errorf("description must be neutralised but intact: %q", g)
	}

	// the same filters as the list narrow the export
	if _, rows := exportCSV(t, "categoryType=INCOME"); len(rows) != 2 || rows[1][3] != "Salary" {
		t.Errorf("type filter: %v", rows)
	}
	if _, rows := exportCSV(t, "dateFrom=2026-12-01&dateTo=2026-12-31"); len(rows) != 3 {
		t.Errorf("date range: %v", rows)
	}
	if _, rows := exportCSV(t, fmt.Sprintf("paidById=%d", maddy)); len(rows) != 2 || rows[1][6] != "Maddy" {
		t.Errorf("payer: %v", rows)
	}
	if _, rows := exportCSV(t, "paymentMethodId=none"); len(rows) != 3 { // salary + the described entry have no method
		t.Errorf("no payment method: %v", rows)
	}
	if _, rows := exportCSV(t, "sort=amount_desc"); rows[1][7] != "50000.00" || rows[4][7] != "99.99" {
		t.Errorf("sort: %v", rows)
	}
	if _, rows := exportCSV(t, "dateFrom=2000-01-01&dateTo=2000-01-02"); len(rows) != 1 {
		t.Errorf("empty result should be only the header: %v", rows)
	}
	// export must match what the list reports for the same filters
	q := "categoryType=EXPENSE&dateFrom=2026-11-01"
	l := call(t, "GET", "/api/v1/expenses?"+q, nil)
	if _, rows := exportCSV(t, q); float64(len(rows)-1) != l.Body["totalItems"].(float64) {
		t.Errorf("export has %d rows, list says %v", len(rows)-1, l.Body["totalItems"])
	}
	if r := call(t, "GET", "/api/v1/expenses/export?dateFrom=bad", nil); r.Status != 400 {
		t.Errorf("bad filter: %d", r.Status)
	}
	// /export must not be mistaken for an expense id
	if r := call(t, "GET", "/api/v1/expenses/export?categoryType=BOGUS", nil); r.Status != 400 {
		t.Errorf("invalid type: %d", r.Status)
	}
}

func TestExportCSVIncludesEveryPageAndRecurringFlag(t *testing.T) {
	x := seedTyped(t)
	for i := 0; i < 130; i++ { // more than one export page
		addPaid(t, x.food, x.foodSub, fmt.Sprintf("2026-%02d-%02d", i/28+1, i%28+1), float64(i+1), 0, 0)
	}
	newSeries(t, fixture{food: x.food, dining: x.foodSub}, nil)
	_, rows := exportCSV(t, "")
	l := call(t, "GET", "/api/v1/expenses?pageSize=1", nil)
	total := int(l.Body["totalItems"].(float64))
	if len(rows)-1 != total || total <= 130 {
		t.Fatalf("export has %d rows, list says %d", len(rows)-1, total)
	}
	ids, recurring := map[string]bool{}, 0
	for _, row := range rows[1:] {
		if ids[row[0]] {
			t.Fatalf("row %s exported twice across pages", row[0])
		}
		ids[row[0]] = true
		if row[9] == "Yes" {
			recurring++
		}
	}
	if recurring == 0 || recurring == total {
		t.Errorf("recurring flag: %d of %d", recurring, total)
	}
}
