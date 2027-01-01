package handler

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"moneyball/backend/internal/domain"
)

// stubCats is a complete CategoryService fake with configurable error.
type stubCats struct {
	err      error
	gotName  string
	gotColor string
	gotType  string
}

func (s *stubCats) Get(_ context.Context, id int64) (*domain.Category, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &domain.Category{ID: id, Name: "Food", Subcategories: []domain.Subcategory{}}, nil
}
func (s *stubCats) List(context.Context) ([]domain.Category, error) { return nil, s.err }
func (s *stubCats) CreateCategory(_ context.Context, n, c, t string) (*domain.Category, error) {
	s.gotName, s.gotColor, s.gotType = n, c, t
	if s.err != nil {
		return nil, s.err
	}
	return &domain.Category{ID: 1, Name: n, Color: c, Subcategories: []domain.Subcategory{}}, nil
}
func (s *stubCats) UpdateCategory(_ context.Context, id int64, n, c, t string) (*domain.Category, error) {
	s.gotName, s.gotColor, s.gotType = n, c, t
	if s.err != nil {
		return nil, s.err
	}
	return &domain.Category{ID: id, Name: n, Color: c}, nil
}
func (s *stubCats) DeleteCategory(context.Context, int64) error { return s.err }
func (s *stubCats) CreateSubcategory(_ context.Context, cid int64, n string) (*domain.Subcategory, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &domain.Subcategory{ID: 5, CategoryID: cid, Name: n}, nil
}
func (s *stubCats) UpdateSubcategory(_ context.Context, id int64, n string) (*domain.Subcategory, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &domain.Subcategory{ID: id, Name: n}, nil
}
func (s *stubCats) DeleteSubcategory(context.Context, int64) error { return s.err }

func catRouter(s *stubCats) http.Handler {
	return NewRouter(Deps{Auth: testAuth(), Expenses: &fakeExpenses{}, Categories: s})
}

func TestCategoryEndpointsSuccess(t *testing.T) {
	s := &stubCats{}
	r := catRouter(s)
	tests := []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/api/v1/categories/1", "", 200},
		{"POST", "/api/v1/categories", `{"name":"Pets","color":"#112233"}`, 201},
		{"PUT", "/api/v1/categories/1", `{"name":"Pets","color":"#112233"}`, 200},
		{"DELETE", "/api/v1/categories/1", "", 204},
		{"POST", "/api/v1/categories/1/subcategories", `{"name":"Vet"}`, 201},
		{"PUT", "/api/v1/subcategories/5", `{"name":"Vet2"}`, 200},
		{"DELETE", "/api/v1/subcategories/5", "", 204},
	}
	for _, tc := range tests {
		if rec := do(t, r, tc.method, tc.path, tc.body); rec.Code != tc.want {
			t.Errorf("%s %s: got %d want %d (%s)", tc.method, tc.path, rec.Code, tc.want, rec.Body)
		}
	}
	do(t, r, "POST", "/api/v1/categories", `{"name":"Pets","color":"#112233"}`)
	if s.gotName != "Pets" || s.gotColor != "#112233" {
		t.Errorf("body not passed through: %q %q", s.gotName, s.gotColor)
	}
}

func TestCategoryEndpointsErrorMapping(t *testing.T) {
	endpoints := []struct{ method, path, body string }{
		{"GET", "/api/v1/categories/1", ""},
		{"POST", "/api/v1/categories", `{"name":"x"}`},
		{"PUT", "/api/v1/categories/1", `{"name":"x"}`},
		{"DELETE", "/api/v1/categories/1", ""},
		{"POST", "/api/v1/categories/1/subcategories", `{"name":"x"}`},
		{"PUT", "/api/v1/subcategories/1", `{"name":"x"}`},
		{"DELETE", "/api/v1/subcategories/1", ""},
	}
	errs := map[int]error{404: domain.ErrNotFound, 409: domain.ErrConflict}
	for code, err := range errs {
		r := catRouter(&stubCats{err: err})
		for _, e := range endpoints {
			if rec := do(t, r, e.method, e.path, e.body); rec.Code != code {
				t.Errorf("%s %s with %v: got %d want %d", e.method, e.path, err, rec.Code, code)
			}
		}
	}
}

func TestCategoryEndpointsBadInput(t *testing.T) {
	r := catRouter(&stubCats{})
	for _, e := range []struct{ method, path, body string }{
		{"POST", "/api/v1/categories", `{`},
		{"PUT", "/api/v1/categories/abc", `{"name":"x"}`},
		{"GET", "/api/v1/categories/0", ""},
		{"DELETE", "/api/v1/subcategories/-1", ""},
		{"POST", "/api/v1/categories/1/subcategories", `nope`},
	} {
		if rec := do(t, r, e.method, e.path, e.body); rec.Code != 400 || !strings.Contains(rec.Body.String(), "BAD_REQUEST") {
			t.Errorf("%s %s: %d %s", e.method, e.path, rec.Code, rec.Body)
		}
	}
}

func TestCategoryTypePassedThrough(t *testing.T) {
	s := &stubCats{}
	r := catRouter(s)
	do(t, r, "POST", "/api/v1/categories", `{"name":"Salary","type":"INCOME"}`)
	if s.gotType != "INCOME" {
		t.Errorf("create type %q", s.gotType)
	}
	do(t, r, "PUT", "/api/v1/categories/1", `{"name":"Salary","type":"INVESTMENT"}`)
	if s.gotType != "INVESTMENT" {
		t.Errorf("update type %q", s.gotType)
	}
	do(t, r, "PUT", "/api/v1/categories/1", `{"name":"Salary"}`)
	if s.gotType != "" {
		t.Errorf("omitted type should be passed as empty, got %q", s.gotType)
	}
}

func TestConflictMessageIsReturned(t *testing.T) {
	r := catRouter(&stubCats{err: &domain.ConflictError{Msg: "cannot change the type of a category that has expenses"}})
	rec := do(t, r, "PUT", "/api/v1/categories/1", `{"name":"x","type":"INCOME"}`)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "cannot change the type") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
