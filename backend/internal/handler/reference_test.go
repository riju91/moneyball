package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"moneyball/backend/internal/domain"
)

type refCats struct {
	domain.CategoryService
	err error
}

func (c refCats) List(context.Context) ([]domain.Category, error) {
	return []domain.Category{
		{ID: 1, Name: "Food", Color: "#f00", Type: domain.TypeExpense,
			Subcategories: []domain.Subcategory{{ID: 10, CategoryID: 1, Name: "Groceries"}, {ID: 11, CategoryID: 1, Name: "Dining"}}},
		{ID: 2, Name: "Salary", Color: "#0f0", Type: domain.TypeIncome, Subcategories: nil},
	}, c.err
}

type refMethods struct {
	domain.PaymentMethodService
	activeOnly bool
	err        error
}

func (m *refMethods) List(_ context.Context, activeOnly bool) ([]domain.PaymentMethod, error) {
	m.activeOnly = activeOnly
	exp := time.Date(2028, 8, 31, 0, 0, 0, 0, time.UTC)
	return []domain.PaymentMethod{
		{ID: 5, Type: domain.PMCreditCard, BankName: "HDFC Bank", Last4: "1234", BelongsTo: &domain.Ref{ID: 1, Name: "Riju"}, ExpiryDate: &exp, IsActive: true},
		{ID: 6, Type: domain.PMUPI, Nickname: "GPay", IsActive: true},
	}, m.err
}

func referenceRouter(c domain.CategoryService, m domain.PaymentMethodService) http.Handler {
	return NewRouter(Deps{Auth: testAuth(), Expenses: &fakeExpenses{}, Categories: c, PaymentMethods: m,
		Pinger: failPinger{}, Drafts: &fakeDrafts{}, APIKeys: newFakeKeys()})
}

func TestReferenceListsCategoriesAndActiveMethodsForAKey(t *testing.T) {
	m := &refMethods{}
	rec := doKey(referenceRouter(refCats{}, m), keySecret, "GET", "/api/v1/integrations/reference", "")
	if rec.Code != 200 {
		t.Fatalf("status %d %s", rec.Code, rec.Body)
	}
	if !m.activeOnly {
		t.Error("only active payment methods may be offered to a sender")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("the list is per account and must not be cached by a proxy")
	}
	var got referenceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Categories) != 2 || got.Categories[0].Name != "Food" || got.Categories[0].Type != "EXPENSE" ||
		len(got.Categories[0].Subcategories) != 2 || got.Categories[0].Subcategories[1].ID != 11 {
		t.Errorf("categories: %+v", got.Categories)
	}
	if got.Categories[1].Subcategories == nil || len(got.Categories[1].Subcategories) != 0 {
		t.Error("a category without subcategories must list [] and not null")
	}
	if len(got.PaymentMethods) != 2 || got.PaymentMethods[0].Name != "HDFC Bank Credit Card ••1234" ||
		got.PaymentMethods[0].Last4 != "1234" || got.PaymentMethods[1].Nickname != "GPay" {
		t.Errorf("methods: %+v", got.PaymentMethods)
	}
}

func TestReferenceLeaksNoPersonalDetail(t *testing.T) {
	rec := doKey(referenceRouter(refCats{}, &refMethods{}), keySecret, "GET", "/api/v1/integrations/reference", "")
	for _, secret := range []string{"Riju", "belongsTo", "expiry", "2028", "color", "#f00", "createdAt"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("the reference list exposes %q: %s", secret, rec.Body)
		}
	}
}

func TestReferenceNeedsAValidKeyAndNotASession(t *testing.T) {
	h := referenceRouter(refCats{}, &refMethods{})
	if rec := doKey(h, "", "GET", "/api/v1/integrations/reference", ""); rec.Code != 401 || rec.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("no key: %d", rec.Code)
	}
	if rec := doKey(h, "mb_unknown", "GET", "/api/v1/integrations/reference", ""); rec.Code != 401 {
		t.Errorf("unknown key: %d", rec.Code)
	}
	// a signed-in administrator's session does not open the key route
	if rec := do(t, h, "GET", "/api/v1/integrations/reference", ""); rec.Code != 401 {
		t.Errorf("a session on the key route: %d", rec.Code)
	}
	// and it is read only
	if rec := doKey(h, keySecret, "POST", "/api/v1/integrations/reference", "{}"); rec.Code == 200 || rec.Code == 201 {
		t.Errorf("POST was accepted: %d", rec.Code)
	}
}

func TestReferenceServiceErrorsPassThrough(t *testing.T) {
	boom := errors.New("db down")
	if rec := doKey(referenceRouter(refCats{err: boom}, &refMethods{}), keySecret, "GET", "/api/v1/integrations/reference", ""); rec.Code != 500 {
		t.Errorf("category failure: %d", rec.Code)
	}
	if rec := doKey(referenceRouter(refCats{}, &refMethods{err: boom}), keySecret, "GET", "/api/v1/integrations/reference", ""); rec.Code != 500 {
		t.Errorf("payment method failure: %d", rec.Code)
	}
}
