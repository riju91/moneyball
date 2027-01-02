package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"moneyball/backend/internal/domain"
)

type fakeExpenses struct {
	summaryToday      time.Time
	summaryFilter     domain.ExpenseFilter
	analyticsFilter   domain.ExpenseFilter
	series            *domain.SpendSeries
	seriesFilter      domain.ExpenseFilter
	seriesGranularity domain.Granularity
	in                domain.ExpenseInput
	filter            domain.ExpenseFilter
	err               error
}

func (f *fakeExpenses) Create(_ context.Context, in domain.ExpenseInput) (*domain.Expense, error) {
	f.in = in
	if f.err != nil {
		return nil, f.err
	}
	return &domain.Expense{ID: 7, Date: in.Date, AmountPaise: in.AmountPaise,
		Category: domain.Ref{ID: 1, Name: "Food"}, Subcategory: domain.Ref{ID: 2, Name: "Dining"}}, nil
}
func (f *fakeExpenses) Get(_ context.Context, id int64) (*domain.Expense, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &domain.Expense{ID: id, Date: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), AmountPaise: 45050}, nil
}
func (f *fakeExpenses) Update(ctx context.Context, id int64, in domain.ExpenseInput) (*domain.Expense, error) {
	return f.Create(ctx, in)
}
func (f *fakeExpenses) Summary(_ context.Context, fl domain.ExpenseFilter, today time.Time) (*domain.Summary, error) {
	f.summaryFilter, f.summaryToday = fl, today
	if f.err != nil {
		return nil, f.err
	}
	return &domain.Summary{
		YTD:      domain.Totals{Income: 1000000, Expense: 250050, Investment: 100000},
		Month:    domain.Totals{Income: 500000, Expense: 600000},
		Filtered: domain.Totals{Expense: 12345},
	}, nil
}
func (f *fakeExpenses) SpendSeries(_ context.Context, fl domain.ExpenseFilter, g domain.Granularity) (*domain.SpendSeries, error) {
	f.seriesFilter, f.seriesGranularity = fl, g
	if f.err != nil {
		return nil, f.err
	}
	return f.series, nil
}
func (f *fakeExpenses) Analytics(_ context.Context, fl domain.ExpenseFilter) (*domain.Analytics, error) {
	f.analyticsFilter = fl
	if f.err != nil {
		return nil, f.err
	}
	id := int64(3)
	return &domain.Analytics{
		BreakdownType: domain.TypeExpense,
		ByCategory:    []domain.BreakdownItem{{ID: &id, Name: "Food", Color: "#f97316", Amount: 123450, Count: 4}},
		ByPaidBy:      []domain.BreakdownItem{{Name: "", Amount: 500, Count: 1}},
		Monthly:       []domain.MonthTotals{{Month: "2026-11", Income: 1000000, Expense: 250050}},
	}, nil
}
func (f *fakeExpenses) Delete(context.Context, int64) error { return f.err }
func (f *fakeExpenses) List(_ context.Context, fl domain.ExpenseFilter) (*domain.ExpensePage, error) {
	f.filter = fl
	return &domain.ExpensePage{Items: []domain.Expense{{ID: 1}}, Total: 45, TotalAmountPaise: 123456}, f.err
}

type fakeCats struct{ domain.CategoryService }

func (fakeCats) List(context.Context) ([]domain.Category, error) {
	return []domain.Category{{ID: 1, Name: "Food", Subcategories: []domain.Subcategory{}}}, nil
}

type failPinger struct{}

func (failPinger) Ping(context.Context) error { return context.DeadlineExceeded }

// do sends a request as an administrator working in account 1, which can do everything.
func do(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return doAs(t, h, tokAdmin, method, path, body)
}

// doAs sends a request with the given session token (empty = not signed in).
func doAs(t *testing.T, h http.Handler, token, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "mb_session", Value: token})
	}
	if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
		req.Header.Set(csrfHeader, csrfValue)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func newRouter(f *fakeExpenses) http.Handler {
	return NewRouter(Deps{Auth: testAuth(), Expenses: f, Categories: fakeCats{}, Pinger: failPinger{}})
}

func TestCreateExpense(t *testing.T) {
	f := &fakeExpenses{}
	rec := do(t, newRouter(f), "POST", "/api/v1/expenses",
		`{"date":"2026-03-04","amount":450.5,"categoryId":1,"subcategoryId":2}`)
	if rec.Code != 201 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if f.in.AmountPaise != 45050 || f.in.PaymentMethodID != nil || f.in.PaidByID != nil {
		t.Errorf("bad input: %+v", f.in)
	}
	if !strings.Contains(rec.Body.String(), `"amount":450.50`) || !strings.Contains(rec.Body.String(), `"paymentMethod":null`) ||
		!strings.Contains(rec.Body.String(), `"paidBy":null`) {
		t.Errorf("unexpected body: %s", rec.Body)
	}
}

func TestCreateExpenseValidationErrors(t *testing.T) {
	tests := []struct{ name, body, field string }{
		{"missing date", `{"amount":10,"categoryId":1,"subcategoryId":2}`, "date"},
		{"bad date", `{"date":"04-03-2026","amount":10}`, "date"},
		{"missing amount", `{"date":"2026-03-04"}`, "amount"},
		{"three decimals", `{"date":"2026-03-04","amount":10.123}`, "amount"},
		{"exponent", `{"date":"2026-03-04","amount":1e3}`, "amount"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, newRouter(&fakeExpenses{}), "POST", "/api/v1/expenses", tc.body)
			if rec.Code != 400 {
				t.Fatalf("status %d", rec.Code)
			}
			var b errorBody
			_ = json.Unmarshal(rec.Body.Bytes(), &b)
			if _, ok := b.Error.Fields[tc.field]; !ok || b.Error.Code != "VALIDATION_ERROR" {
				t.Errorf("want field %q in %+v", tc.field, b)
			}
		})
	}
}

func TestInvalidJSON(t *testing.T) {
	if rec := do(t, newRouter(&fakeExpenses{}), "POST", "/api/v1/expenses", `{`); rec.Code != 400 {
		t.Errorf("status %d", rec.Code)
	}
}

func TestErrorMapping(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{{domain.ErrNotFound, 404}, {domain.ErrConflict, 409}, {context.Canceled, 500}}
	for _, tc := range tests {
		rec := do(t, newRouter(&fakeExpenses{err: tc.err}), "GET", "/api/v1/expenses/3", "")
		if rec.Code != tc.want {
			t.Errorf("%v: got %d want %d", tc.err, rec.Code, tc.want)
		}
	}
	if rec := do(t, newRouter(&fakeExpenses{}), "GET", "/api/v1/expenses/abc", ""); rec.Code != 400 {
		t.Errorf("bad id: %d", rec.Code)
	}
}

func TestDelete(t *testing.T) {
	if rec := do(t, newRouter(&fakeExpenses{}), "DELETE", "/api/v1/expenses/3", ""); rec.Code != 204 {
		t.Errorf("status %d", rec.Code)
	}
}

func TestListParsesFiltersAndPaginates(t *testing.T) {
	f := &fakeExpenses{}
	rec := do(t, newRouter(f), "GET",
		"/api/v1/expenses?categoryId=2&subcategoryId=5&dateFrom=2026-01-01&dateTo=2026-01-31&page=2&pageSize=10&paymentMethodId=none&paidById=2&sort=amount_asc", "")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if *f.filter.CategoryID != 2 || *f.filter.SubcategoryID != 5 || f.filter.Page != 2 || f.filter.PageSize != 10 ||
		f.filter.DateFrom.Format(dateLayout) != "2026-01-01" || f.filter.DateTo.Format(dateLayout) != "2026-01-31" ||
		!f.filter.NoPaymentMethod || *f.filter.PaidByID != 2 || f.filter.Sort != "amount_asc" {
		t.Errorf("filter not parsed: %+v", f.filter)
	}
	var resp expenseListResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.TotalItems != 45 || resp.TotalPages != 5 || resp.Page != 2 || resp.PageSize != 10 {
		t.Errorf("bad pagination: %+v", resp)
	}
	if !strings.Contains(rec.Body.String(), `"totalAmount":1234.56`) {
		t.Errorf("bad total amount: %s", rec.Body)
	}
}

func TestListBadParams(t *testing.T) {
	for _, q := range []string{"page=0", "pageSize=x", "categoryId=-1", "dateFrom=nope", "dateTo=2026-13-01"} {
		if rec := do(t, newRouter(&fakeExpenses{}), "GET", "/api/v1/expenses?"+q, ""); rec.Code != 400 {
			t.Errorf("%s: status %d", q, rec.Code)
		}
	}
}

func TestParseRupees(t *testing.T) {
	ok := map[string]int64{"0": 0, "1": 100, "1.5": 150, "450.50": 45050, "0.07": 7, "100000": 10000000}
	for in, want := range ok {
		got, err := parseRupees(in)
		if err != nil || got != want {
			t.Errorf("%s => %d, %v (want %d)", in, got, err, want)
		}
	}
	for _, in := range []string{"", "abc", "1.234", "1e2", ".5", "1."} {
		if _, err := parseRupees(in); err == nil {
			t.Errorf("%q should fail", in)
		}
	}
}

func TestReadyAndHealth(t *testing.T) {
	r := newRouter(&fakeExpenses{})
	if rec := do(t, r, "GET", "/healthz", ""); rec.Code != 200 {
		t.Errorf("healthz %d", rec.Code)
	}
	if rec := do(t, r, "GET", "/readyz", ""); rec.Code != 503 {
		t.Errorf("readyz %d", rec.Code)
	}
}

func TestCORS(t *testing.T) {
	r := NewRouter(Deps{Auth: testAuth(), Expenses: &fakeExpenses{}, Categories: fakeCats{}, AllowedOrigins: []string{"http://localhost:5173"}})
	req := httptest.NewRequest("OPTIONS", "/api/v1/expenses", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Errorf("cors preflight failed: %d %v", rec.Code, rec.Header())
	}
	// the UI sends the CSRF header on writes, so the preflight must allow it
	if h := rec.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(h, csrfHeader) || !strings.Contains(h, "Content-Type") {
		t.Errorf("preflight must allow %s: %q", csrfHeader, h)
	}
	req.Header.Set("Origin", "http://evil.example")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("unexpected CORS header for unknown origin")
	}
}

func TestCategoriesAndPaymentMethodTypes(t *testing.T) {
	r := newRouter(&fakeExpenses{})
	if rec := do(t, r, "GET", "/api/v1/categories", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Food") {
		t.Errorf("categories: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, r, "GET", "/api/v1/payment-method-types", ""); !strings.Contains(rec.Body.String(), "CREDIT_CARD") {
		t.Errorf("payment method types: %s", rec.Body)
	}
}

func TestListFilterByPaymentMethodAndPayer(t *testing.T) {
	f := &fakeExpenses{}
	if rec := do(t, newRouter(f), "GET", "/api/v1/expenses?paymentMethodId=3&paidById=1", ""); rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	if *f.filter.PaymentMethodID != 3 || f.filter.NoPaymentMethod || *f.filter.PaidByID != 1 {
		t.Errorf("filter not parsed: %+v", f.filter)
	}
	for _, q := range []string{"paymentMethodId=abc", "paymentMethodId=0", "paidById=-4"} {
		if rec := do(t, newRouter(&fakeExpenses{}), "GET", "/api/v1/expenses?"+q, ""); rec.Code != 400 {
			t.Errorf("%s: want 400, got %d", q, rec.Code)
		}
	}
}

func TestListParsesCategoryType(t *testing.T) {
	f := &fakeExpenses{}
	if rec := do(t, newRouter(f), "GET", "/api/v1/expenses?categoryType=income", ""); rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if f.filter.CategoryType != "INCOME" {
		t.Errorf("category type not parsed (case-insensitive): %q", f.filter.CategoryType)
	}
	if rec := do(t, newRouter(f), "GET", "/api/v1/summary?categoryType=investment&today=2026-01-05", ""); rec.Code != 200 {
		t.Fatalf("summary status %d", rec.Code)
	}
	if f.summaryFilter.CategoryType != "INVESTMENT" {
		t.Errorf("summary filter: %q", f.summaryFilter.CategoryType)
	}
}

func TestCreateExpenseWithPaymentMethodAndPayer(t *testing.T) {
	f := &fakeExpenses{}
	rec := do(t, newRouter(f), "POST", "/api/v1/expenses",
		`{"date":"2026-03-04","amount":10,"categoryId":1,"subcategoryId":2,"paymentMethodId":3,"paidById":2}`)
	if rec.Code != 201 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if *f.in.PaymentMethodID != 3 || *f.in.PaidByID != 2 {
		t.Errorf("ids not passed through: %+v", f.in)
	}
}

func TestAnalyticsEndpoint(t *testing.T) {
	fe := &fakeExpenses{}
	r := NewRouter(Deps{Auth: testAuth(), Expenses: fe, Categories: fakeCats{}})
	rec := do(t, r, "GET", "/api/v1/analytics?categoryType=income&categoryId=2&dateFrom=2026-01-01&paidById=1&paymentMethodId=none", "")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var got struct {
		BreakdownType string
		ByCategory    []struct {
			ID     *int64
			Name   string
			Color  string
			Amount float64
			Count  int
		}
		ByPaidBy []struct {
			ID   *int64
			Name string
		}
		ByPaymentMethod []any
		Monthly         []struct {
			Month   string
			Income  float64
			Expense float64
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.BreakdownType != "EXPENSE" || len(got.ByCategory) != 1 || got.ByCategory[0].Amount != 1234.50 || got.ByCategory[0].Color != "#f97316" {
		t.Errorf("breakdown: %+v", got)
	}
	if got.ByPaidBy[0].ID != nil {
		t.Errorf("an unspecified payer must serialise with a null id: %+v", got.ByPaidBy)
	}
	if got.ByPaymentMethod == nil || len(got.Monthly) != 1 || got.Monthly[0].Month != "2026-11" || got.Monthly[0].Income != 10000 {
		t.Errorf("monthly/payment methods: %+v", got)
	}
	f := fe.analyticsFilter
	if f.CategoryType != "INCOME" || f.CategoryID == nil || *f.CategoryID != 2 || f.DateFrom == nil || f.PaidByID == nil || !f.NoPaymentMethod {
		t.Errorf("filters not parsed: %+v", f)
	}
	if rec = do(t, r, "GET", "/api/v1/analytics?dateFrom=nope", ""); rec.Code != 400 {
		t.Errorf("bad filter: %d", rec.Code)
	}
	fe.err = domain.ErrNotFound
	if rec = do(t, r, "GET", "/api/v1/analytics", ""); rec.Code != 404 {
		t.Errorf("service error should map: %d", rec.Code)
	}
}

func TestAnalyticsSeriesEndpoint(t *testing.T) {
	fe := &fakeExpenses{series: &domain.SpendSeries{
		BreakdownType: domain.TypeExpense, Granularity: domain.GranularityWeek, Truncated: true,
		Periods: []time.Time{time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)},
		Categories: []domain.SeriesNode{{ID: 3, Name: "Food", Color: "#f97316", Total: 123450, Series: []int64{100050, 23400},
			Subcategories: []domain.SeriesNode{{ID: 9, Name: "Dining", Total: 123450, Series: []int64{100050, 23400}}}}},
	}}
	r := NewRouter(Deps{Auth: testAuth(), Expenses: fe, Categories: fakeCats{}})
	rec := do(t, r, "GET", "/api/v1/analytics/series?granularity=week&categoryType=expense&categoryId=3&dateFrom=2026-12-01&paidById=1", "")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var got struct {
		BreakdownType string
		Granularity   string
		Periods       []string
		Truncated     bool
		Categories    []struct {
			ID            int64
			Name          string
			Color         string
			Total         float64
			Series        []float64
			Subcategories []struct {
				Name   string
				Total  float64
				Series []float64
			}
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Granularity != "week" || !got.Truncated || len(got.Periods) != 2 || got.Periods[0] != "2026-12-28" || got.Periods[1] != "2027-01-04" {
		t.Errorf("periods/granularity: %+v", got)
	}
	c := got.Categories[0]
	if c.Name != "Food" || c.Color != "#f97316" || c.Total != 1234.50 || c.Series[0] != 1000.50 || c.Series[1] != 234 ||
		len(c.Subcategories) != 1 || c.Subcategories[0].Name != "Dining" || c.Subcategories[0].Series[0] != 1000.50 {
		t.Errorf("category in rupees: %+v", c)
	}
	if fe.seriesGranularity != domain.GranularityWeek || fe.seriesFilter.CategoryType != "EXPENSE" ||
		fe.seriesFilter.CategoryID == nil || *fe.seriesFilter.CategoryID != 3 || fe.seriesFilter.PaidByID == nil || fe.seriesFilter.DateFrom == nil {
		t.Errorf("filters and granularity must reach the service: %+v %q", fe.seriesFilter, fe.seriesGranularity)
	}
}

func TestAnalyticsSeriesEmptyIsEmptyListsNotNull(t *testing.T) {
	fe := &fakeExpenses{series: &domain.SpendSeries{BreakdownType: domain.TypeExpense, Granularity: domain.GranularityDay,
		Periods: []time.Time{}, Categories: []domain.SeriesNode{}}}
	r := NewRouter(Deps{Auth: testAuth(), Expenses: fe, Categories: fakeCats{}})
	rec := do(t, r, "GET", "/api/v1/analytics/series", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"periods":[]`) || !strings.Contains(rec.Body.String(), `"categories":[]`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestAnalyticsSeriesErrors(t *testing.T) {
	r := NewRouter(Deps{Auth: testAuth(), Expenses: &fakeExpenses{err: domain.ErrNotFound}, Categories: fakeCats{}})
	if rec := do(t, r, "GET", "/api/v1/analytics/series?dateFrom=nope", ""); rec.Code != 400 {
		t.Errorf("a bad filter must be a 400, got %d", rec.Code)
	}
	rec := do(t, r, "GET", "/api/v1/analytics/series?granularity=week", "")
	if rec.Code == 200 {
		t.Errorf("a service error must not be a 200")
	}
}
