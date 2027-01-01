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

type stubPeople struct {
	name  string
	email string
	err   error
}

func (s *stubPeople) List(context.Context) ([]domain.Participant, error) {
	return []domain.Participant{{ID: 1, Name: "Riju"}, {ID: 2, Name: "Maddy"}}, s.err
}
func (s *stubPeople) Get(_ context.Context, id int64) (*domain.Participant, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &domain.Participant{ID: id, Name: "Riju"}, nil
}
func (s *stubPeople) Create(_ context.Context, in domain.ParticipantInput) (*domain.Participant, error) {
	s.name, s.email = in.Name, in.Email
	if s.err != nil {
		return nil, s.err
	}
	return &domain.Participant{ID: 3, Name: in.Name, Email: in.Email}, nil
}
func (s *stubPeople) Update(_ context.Context, id int64, in domain.ParticipantInput) (*domain.Participant, error) {
	s.name, s.email = in.Name, in.Email
	if s.err != nil {
		return nil, s.err
	}
	return &domain.Participant{ID: id, Name: in.Name, Email: in.Email}, nil
}
func (s *stubPeople) Delete(context.Context, int64) error { return s.err }

type stubMethods struct {
	in         domain.PaymentMethodInput
	activeOnly bool
	err        error
}

func sampleMethod(id int64) *domain.PaymentMethod {
	exp := time.Date(2028, 8, 31, 0, 0, 0, 0, time.UTC)
	return &domain.PaymentMethod{ID: id, Type: domain.PMCreditCard, BankName: "HDFC Bank", Last4: "1234",
		BelongsTo: &domain.Ref{ID: 1, Name: "Riju"}, ExpiryDate: &exp, IsActive: true}
}

func (s *stubMethods) List(_ context.Context, active bool) ([]domain.PaymentMethod, error) {
	s.activeOnly = active
	return []domain.PaymentMethod{*sampleMethod(1), {ID: 2, Type: domain.PMUPI, IsActive: true}}, s.err
}
func (s *stubMethods) Get(_ context.Context, id int64) (*domain.PaymentMethod, error) {
	if s.err != nil {
		return nil, s.err
	}
	return sampleMethod(id), nil
}
func (s *stubMethods) Create(_ context.Context, in domain.PaymentMethodInput) (*domain.PaymentMethod, error) {
	s.in = in
	if s.err != nil {
		return nil, s.err
	}
	return sampleMethod(9), nil
}
func (s *stubMethods) Update(_ context.Context, id int64, in domain.PaymentMethodInput) (*domain.PaymentMethod, error) {
	s.in = in
	if s.err != nil {
		return nil, s.err
	}
	return sampleMethod(id), nil
}
func (s *stubMethods) Delete(context.Context, int64) error { return s.err }

func peopleRouter(p *stubPeople, m *stubMethods) http.Handler {
	return NewRouter(Deps{Auth: testAuth(), Expenses: &fakeExpenses{}, Categories: fakeCats{}, Participants: p, PaymentMethods: m})
}

func TestParticipantEndpoints(t *testing.T) {
	p := &stubPeople{}
	r := peopleRouter(p, &stubMethods{})
	if rec := do(t, r, "GET", "/api/v1/participants", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Maddy") {
		t.Errorf("list: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, r, "GET", "/api/v1/participants/1", ""); rec.Code != 200 {
		t.Errorf("get: %d", rec.Code)
	}
	if rec := do(t, r, "POST", "/api/v1/participants", `{"name":"Sam"}`); rec.Code != 201 || p.name != "Sam" ||
		!strings.Contains(rec.Body.String(), `"name":"Sam"`) {
		t.Errorf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, r, "PUT", "/api/v1/participants/3", `{"name":"Samuel"}`); rec.Code != 200 || p.name != "Samuel" {
		t.Errorf("update: %d", rec.Code)
	}
	if rec := do(t, r, "DELETE", "/api/v1/participants/3", ""); rec.Code != 204 {
		t.Errorf("delete: %d", rec.Code)
	}
	if rec := do(t, r, "POST", "/api/v1/participants", `{bad json`); rec.Code != 400 {
		t.Errorf("bad json: %d", rec.Code)
	}
	if rec := do(t, r, "GET", "/api/v1/participants/abc", ""); rec.Code != 400 {
		t.Errorf("bad id: %d", rec.Code)
	}
}

func TestParticipantErrorMapping(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{domain.ErrNotFound, 404},
		{&domain.ConflictError{Msg: "A participant with this name already exists"}, 409},
		{func() error { v := domain.NewValidationError(); v.Add("name", "name is required"); return v }(), 400},
	}
	for _, tc := range tests {
		r := peopleRouter(&stubPeople{err: tc.err}, &stubMethods{})
		if rec := do(t, r, "POST", "/api/v1/participants", `{"name":"x"}`); rec.Code != tc.want {
			t.Errorf("%v: want %d, got %d", tc.err, tc.want, rec.Code)
		}
		if rec := do(t, r, "DELETE", "/api/v1/participants/1", ""); tc.want != 400 && rec.Code != tc.want {
			t.Errorf("delete %v: want %d, got %d", tc.err, tc.want, rec.Code)
		}
	}
	rec := do(t, peopleRouter(&stubPeople{err: &domain.ConflictError{Msg: "owns payment methods"}}, &stubMethods{}), "DELETE", "/api/v1/participants/1", "")
	if !strings.Contains(rec.Body.String(), "owns payment methods") {
		t.Errorf("conflict message lost: %s", rec.Body)
	}
}

func TestPaymentMethodEndpoints(t *testing.T) {
	m := &stubMethods{}
	r := peopleRouter(&stubPeople{}, m)

	rec := do(t, r, "GET", "/api/v1/payment-methods?active=true", "")
	if rec.Code != 200 || !m.activeOnly {
		t.Fatalf("list: %d activeOnly=%v", rec.Code, m.activeOnly)
	}
	var list []paymentMethodResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 2 {
		t.Fatalf("bad list: %v %s", err, rec.Body)
	}
	if list[0].Name != "HDFC Bank Credit Card ••1234" || list[0].BelongsTo.Name != "Riju" ||
		*list[0].ExpiryDate != "2028-08-31" || list[1].Name != "UPI" || list[1].ExpiryDate != nil || list[1].BelongsTo != nil {
		t.Errorf("unexpected list: %+v", list)
	}
	if rec := do(t, r, "GET", "/api/v1/payment-methods", ""); rec.Code != 200 || m.activeOnly {
		t.Errorf("full list should not be active-only")
	}
	if rec := do(t, r, "GET", "/api/v1/payment-methods/1", ""); rec.Code != 200 {
		t.Errorf("get: %d", rec.Code)
	}

	body := `{"type":"CREDIT_CARD","bankName":"HDFC Bank","last4":"1234","nickname":"Main","belongsToId":1,"expiryDate":"2028-08-31"}`
	if rec := do(t, r, "POST", "/api/v1/payment-methods", body); rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if m.in.Type != domain.PMCreditCard || m.in.Last4 != "1234" || m.in.Nickname != "Main" || *m.in.BelongsToID != 1 ||
		m.in.ExpiryDate.Format(dateLayout) != "2028-08-31" || !m.in.IsActive {
		t.Errorf("bad input: %+v", m.in)
	}
	if rec := do(t, r, "PUT", "/api/v1/payment-methods/1", `{"type":"UPI","isActive":false}`); rec.Code != 200 || m.in.IsActive {
		t.Errorf("update: %d active=%v", rec.Code, m.in.IsActive)
	}
	if rec := do(t, r, "DELETE", "/api/v1/payment-methods/1", ""); rec.Code != 204 {
		t.Errorf("delete: %d", rec.Code)
	}
}

func TestPaymentMethodRequestErrors(t *testing.T) {
	r := peopleRouter(&stubPeople{}, &stubMethods{})
	rec := do(t, r, "POST", "/api/v1/payment-methods", `{"type":"UPI","expiryDate":"31-08-2028"}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "expiryDate") {
		t.Errorf("bad expiry: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, r, "POST", "/api/v1/payment-methods", `nope`); rec.Code != 400 {
		t.Errorf("bad json: %d", rec.Code)
	}
	for _, tc := range []struct {
		err  error
		want int
	}{{domain.ErrNotFound, 404}, {&domain.ConflictError{Msg: "in use"}, 409}} {
		r := peopleRouter(&stubPeople{}, &stubMethods{err: tc.err})
		if rec := do(t, r, "DELETE", "/api/v1/payment-methods/1", ""); rec.Code != tc.want {
			t.Errorf("%v: want %d, got %d", tc.err, tc.want, rec.Code)
		}
	}
}
