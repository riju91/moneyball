package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"moneyball/backend/internal/domain"
)

// fakeRules records what the handler passes to the service.
type fakeRules struct {
	domain.CategoryRuleService
	err      error
	in       domain.CategoryRuleInput
	id       int64
	deleted  int64
	reorder  []int64
	existing []domain.CategoryRule
}

func (f *fakeRules) rule(id int64) *domain.CategoryRule {
	sub := int64(10)
	return &domain.CategoryRule{ID: id, Position: 1, Keywords: f.in.Keywords, CategoryID: 1, CategoryName: "Food", CategoryType: domain.TypeExpense,
		SubcategoryID: &sub, SubcategoryName: "Groceries", Merchant: f.in.Merchant, Anywhere: f.in.Anywhere}
}
func (f *fakeRules) List(context.Context) ([]domain.CategoryRule, error) { return f.existing, f.err }
func (f *fakeRules) Get(_ context.Context, id int64) (*domain.CategoryRule, error) {
	return f.rule(id), f.err
}
func (f *fakeRules) Create(_ context.Context, in domain.CategoryRuleInput) (*domain.CategoryRule, error) {
	f.in = in
	if f.err != nil {
		return nil, f.err
	}
	return f.rule(5), nil
}
func (f *fakeRules) Update(_ context.Context, id int64, in domain.CategoryRuleInput) (*domain.CategoryRule, error) {
	f.in, f.id = in, id
	if f.err != nil {
		return nil, f.err
	}
	return f.rule(id), nil
}
func (f *fakeRules) Delete(_ context.Context, id int64) error { f.deleted = id; return f.err }
func (f *fakeRules) Reorder(_ context.Context, ids []int64) error {
	f.reorder = ids
	return f.err
}

func rulesRouter(f *fakeRules) http.Handler {
	return NewRouter(Deps{Auth: testAuth(), Expenses: &fakeExpenses{}, Categories: refCats{}, CategoryRules: f,
		Pinger: failPinger{}, Drafts: &fakeDrafts{}, APIKeys: newFakeKeys()})
}

const ruleBody = `{"keywords":["swiggy"," zomato "],"categoryId":1,"subcategoryId":10,"merchant":"Food delivery","anywhere":true}`

func TestCategoryRulesNeedASignedInParticipant(t *testing.T) {
	h := rulesRouter(&fakeRules{})
	for _, c := range []struct{ m, p string }{{"GET", "/api/v1/category-rules"}, {"POST", "/api/v1/category-rules"},
		{"PUT", "/api/v1/category-rules/1"}, {"DELETE", "/api/v1/category-rules/1"}, {"POST", "/api/v1/category-rules/reorder"}} {
		if rec := doAs(t, h, "", c.m, c.p, ruleBody); rec.Code != 401 {
			t.Errorf("%s %s without signing in: %d", c.m, c.p, rec.Code)
		}
	}
	// a key, which works on the integration routes only, cannot touch them
	if rec := doKey(h, keySecret, "GET", "/api/v1/category-rules", ""); rec.Code != 401 {
		t.Errorf("an API key on the rules page: %d", rec.Code)
	}
}

func TestCreateCategoryRulePassesTheFieldsOn(t *testing.T) {
	f := &fakeRules{}
	rec := doAs(t, rulesRouter(f), tokUser, "POST", "/api/v1/category-rules", ruleBody)
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if strings.Join(f.in.Keywords, "|") != "swiggy| zomato " || f.in.CategoryID != 1 || f.in.SubcategoryID == nil || *f.in.SubcategoryID != 10 ||
		f.in.Merchant != "Food delivery" || !f.in.Anywhere {
		t.Errorf("input: %+v", f.in) // trimming is the service's job
	}
	var got map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got["id"] != float64(5) || got["categoryName"] != "Food" || got["subcategoryName"] != "Groceries" || got["direction"] != "SPENT" {
		t.Errorf("response: %v", got)
	}
}

func TestUpdateGetAndDeleteCategoryRule(t *testing.T) {
	f := &fakeRules{}
	h := rulesRouter(f)
	if rec := doAs(t, h, tokUser, "PUT", "/api/v1/category-rules/7", ruleBody); rec.Code != 200 || f.id != 7 {
		t.Errorf("update: %d (id %d)", rec.Code, f.id)
	}
	if rec := doAs(t, h, tokUser, "GET", "/api/v1/category-rules/7", ""); rec.Code != 200 {
		t.Errorf("get: %d", rec.Code)
	}
	if rec := doAs(t, h, tokUser, "DELETE", "/api/v1/category-rules/7", ""); rec.Code != 204 || f.deleted != 7 {
		t.Errorf("delete: %d (deleted %d)", rec.Code, f.deleted)
	}
	for _, p := range []string{"/api/v1/category-rules/0", "/api/v1/category-rules/abc"} {
		if rec := doAs(t, h, tokUser, "DELETE", p, ""); rec.Code != 400 {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}
}

func TestCategoryRuleErrorsBecomeTheRightStatus(t *testing.T) {
	ve := domain.NewValidationError()
	ve.Add("keywords", "add at least one word to look for")
	for name, c := range map[string]struct {
		err  error
		want int
	}{
		"invalid": {ve, 400}, "missing": {domain.ErrNotFound, 404}, "conflict": {&domain.ConflictError{Msg: "too many"}, 409},
	} {
		h := rulesRouter(&fakeRules{err: c.err})
		if rec := doAs(t, h, tokUser, "POST", "/api/v1/category-rules", ruleBody); rec.Code != c.want {
			t.Errorf("%s: %d (want %d)", name, rec.Code, c.want)
		}
	}
	if rec := doAs(t, rulesRouter(&fakeRules{err: errors.New("db down")}), tokUser, "GET", "/api/v1/category-rules", ""); rec.Code != 500 || strings.Contains(rec.Body.String(), "db down") {
		t.Errorf("an internal error must not leak: %d %s", rec.Code, rec.Body)
	}
	if rec := doAs(t, rulesRouter(&fakeRules{}), tokUser, "POST", "/api/v1/category-rules", "{not json"); rec.Code != 400 {
		t.Errorf("bad json: %d", rec.Code)
	}
}

func TestListingRulesShowsDirectionAndEmptyListsAsArrays(t *testing.T) {
	f := &fakeRules{existing: []domain.CategoryRule{
		{ID: 1, Position: 1, Keywords: []string{"a"}, CategoryName: "Food", CategoryType: domain.TypeExpense},
		{ID: 2, Position: 2, Keywords: nil, CategoryName: "Salary", CategoryType: domain.TypeIncome},
		{ID: 3, Position: 3, Keywords: []string{"b"}, CategoryName: "Equity", CategoryType: domain.TypeInvestment},
	}}
	rec := doAs(t, rulesRouter(f), tokUser, "GET", "/api/v1/category-rules", "")
	var out []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out) != 3 || out[0]["direction"] != "SPENT" || out[1]["direction"] != "RECEIVED" || out[2]["direction"] != "SPENT" {
		t.Errorf("directions: %v", out)
	}
	if kw, ok := out[1]["keywords"].([]any); !ok || len(kw) != 0 {
		t.Errorf("no keywords must list [] and not null: %v", out[1]["keywords"])
	}
	rec = doAs(t, rulesRouter(&fakeRules{}), tokUser, "GET", "/api/v1/category-rules", "")
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("no rules: %s", rec.Body)
	}
}

func TestReorderTakesTheIDsInOrderAndReturnsTheList(t *testing.T) {
	f := &fakeRules{existing: []domain.CategoryRule{{ID: 2, Position: 1, CategoryName: "Food", CategoryType: domain.TypeExpense}}}
	rec := doAs(t, rulesRouter(f), tokUser, "POST", "/api/v1/category-rules/reorder", `{"ids":[3,1,2]}`)
	if rec.Code != 200 || len(f.reorder) != 3 || f.reorder[0] != 3 || f.reorder[2] != 2 {
		t.Errorf("%d %v", rec.Code, f.reorder)
	}
	if !strings.Contains(rec.Body.String(), `"categoryName":"Food"`) {
		t.Errorf("the new order is returned: %s", rec.Body)
	}
}
