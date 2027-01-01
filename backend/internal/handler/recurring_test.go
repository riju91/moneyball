package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"moneyball/backend/internal/domain"
)

type fakeRecurring struct {
	created *domain.RecurringInput
	updated *domain.RecurringUpdate
	err     error
}

func (f *fakeRecurring) Create(_ context.Context, in domain.RecurringInput) (*domain.RecurringExpense, error) {
	f.created = &in
	if f.err != nil {
		return nil, f.err
	}
	rid := int64(4)
	occ := 12
	if in.Occurrences != nil {
		occ = *in.Occurrences
	}
	return &domain.RecurringExpense{ID: rid, Frequency: in.Frequency, StartDate: in.Date, Occurrences: occ,
		AmountPaise: in.AmountPaise, Expenses: []domain.Expense{{ID: 1, Date: in.Date, RecurringExpenseID: &rid}}}, nil
}
func (f *fakeRecurring) Get(_ context.Context, id int64) (*domain.RecurringExpense, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &domain.RecurringExpense{ID: id, Frequency: "MONTHLY", Occurrences: 2, StartDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}, nil
}
func (f *fakeRecurring) Update(_ context.Context, id int64, u domain.RecurringUpdate) (*domain.RecurringExpense, error) {
	f.updated = &u
	return f.Get(context.Background(), id)
}
func (f *fakeRecurring) Delete(context.Context, int64) error { return f.err }

func recRouter(f *fakeRecurring) http.Handler {
	return NewRouter(Deps{Auth: testAuth(), Expenses: &fakeExpenses{}, Categories: fakeCats{}, Recurring: f})
}

func TestCreateRecurring(t *testing.T) {
	f := &fakeRecurring{}
	rec := do(t, recRouter(f), "POST", "/api/v1/recurring-expenses",
		`{"startDate":"2026-01-31","frequency":"MONTHLY","occurrences":12,"amount":100.25,"categoryId":1,"subcategoryId":2}`)
	if rec.Code != 201 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if f.created.Frequency != "MONTHLY" || *f.created.Occurrences != 12 || f.created.AmountPaise != 10025 ||
		f.created.Date.Format(dateLayout) != "2026-01-31" {
		t.Errorf("bad input %+v", f.created)
	}
	var resp recurringResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.EndDate != "2026-12-31" || resp.Occurrences != 12 {
		t.Errorf("derived end date wrong: %+v", resp)
	}
	if resp.StartDate != "2026-01-31" || len(resp.Expenses) != 1 || resp.Expenses[0].RecurringExpenseID == nil {
		t.Errorf("bad response: %s", rec.Body)
	}
}

func TestCreateRecurringWithEndDate(t *testing.T) {
	f := &fakeRecurring{}
	rec := do(t, recRouter(f), "POST", "/api/v1/recurring-expenses",
		`{"startDate":"2026-01-01","frequency":"WEEKLY","endDate":"2026-03-01","amount":5,"categoryId":1,"subcategoryId":2}`)
	if rec.Code != 201 || f.created.Occurrences != nil || f.created.EndDate.Format(dateLayout) != "2026-03-01" {
		t.Errorf("%d %s %+v", rec.Code, rec.Body, f.created)
	}
	rec = do(t, recRouter(&fakeRecurring{}), "POST", "/api/v1/recurring-expenses",
		`{"startDate":"2026-01-01","frequency":"WEEKLY","endDate":"01-03-2026","amount":5,"categoryId":1,"subcategoryId":2}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "endDate") {
		t.Errorf("bad end date: %d %s", rec.Code, rec.Body)
	}
}

func TestRecurringUpdatePassesResizeFields(t *testing.T) {
	f := &fakeRecurring{}
	r := recRouter(f)
	rec := do(t, r, "PUT", "/api/v1/recurring-expenses/4", `{"amount":5,"categoryId":1,"subcategoryId":2,"occurrences":20}`)
	if rec.Code != 200 || *f.updated.Occurrences != 20 || f.updated.EndDate != nil {
		t.Errorf("%d %+v", rec.Code, f.updated)
	}
	rec = do(t, r, "PUT", "/api/v1/recurring-expenses/4", `{"amount":5,"categoryId":1,"subcategoryId":2,"endDate":"2026-09-01"}`)
	if rec.Code != 200 || f.updated.Occurrences != nil || f.updated.EndDate.Format(dateLayout) != "2026-09-01" {
		t.Errorf("%d %+v", rec.Code, f.updated)
	}
	if rec = do(t, r, "PUT", "/api/v1/recurring-expenses/4", `{"amount":5,"categoryId":1,"subcategoryId":2,"endDate":"nope"}`); rec.Code != 400 {
		t.Errorf("bad end date: %d", rec.Code)
	}
}

func TestCreateRecurringFormatErrors(t *testing.T) {
	rec := do(t, recRouter(&fakeRecurring{}), "POST", "/api/v1/recurring-expenses", `{"startDate":"x","amount":1.234}`)
	var b errorBody
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	if rec.Code != 400 || b.Error.Fields["startDate"] == "" || b.Error.Fields["amount"] == "" {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestRecurringServiceErrorsMapped(t *testing.T) {
	body := `{"startDate":"2026-01-01","frequency":"WEEKLY","occurrences":5,"amount":1,"categoryId":1,"subcategoryId":2}`
	ve := domain.NewValidationError()
	ve.Add("occurrences", "too many")
	rec := do(t, recRouter(&fakeRecurring{err: ve}), "POST", "/api/v1/recurring-expenses", body)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "occurrences") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestRecurringGetUpdateDelete(t *testing.T) {
	f := &fakeRecurring{}
	r := recRouter(f)
	if rec := do(t, r, "GET", "/api/v1/recurring-expenses/4", ""); rec.Code != 200 {
		t.Errorf("get %d", rec.Code)
	}
	rec := do(t, r, "PUT", "/api/v1/recurring-expenses/4", `{"amount":75,"categoryId":1,"subcategoryId":2,"paymentMethodId":5,"paidById":2}`)
	if rec.Code != 200 || f.updated.AmountPaise != 7500 || *f.updated.PaymentMethodID != 5 || *f.updated.PaidByID != 2 {
		t.Errorf("update %d %+v", rec.Code, f.updated)
	}
	if rec := do(t, r, "PUT", "/api/v1/recurring-expenses/4", `{"categoryId":1}`); rec.Code != 400 {
		t.Errorf("update without amount: %d", rec.Code)
	}
	if rec := do(t, r, "DELETE", "/api/v1/recurring-expenses/4", ""); rec.Code != 204 {
		t.Errorf("delete %d", rec.Code)
	}
	nf := recRouter(&fakeRecurring{err: domain.ErrNotFound})
	if rec := do(t, nf, "GET", "/api/v1/recurring-expenses/9", ""); rec.Code != 404 {
		t.Errorf("get missing %d", rec.Code)
	}
	if rec := do(t, nf, "DELETE", "/api/v1/recurring-expenses/9", ""); rec.Code != 404 {
		t.Errorf("delete missing %d", rec.Code)
	}
	if rec := do(t, r, "GET", "/api/v1/recurring-expenses/abc", ""); rec.Code != 400 {
		t.Errorf("bad id %d", rec.Code)
	}
}
