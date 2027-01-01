package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"moneyball/backend/internal/domain"
)

func ptr64(v int64) *int64 { return &v }

// ---- fakes ----

type fakeMethodRepo struct {
	byID    map[int64]domain.PaymentMethod
	created *domain.PaymentMethodInput
	updated *domain.PaymentMethodInput
	deleted int64
	err     error
}

// newMethods has an active UPI method (1) and an inactive cash method (2).
func newMethods() *fakeMethodRepo {
	return &fakeMethodRepo{byID: map[int64]domain.PaymentMethod{
		1: {ID: 1, Type: domain.PMUPI, IsActive: true},
		2: {ID: 2, Type: domain.PMCash, IsActive: false},
	}}
}

func (f *fakeMethodRepo) List(_ context.Context, activeOnly bool) ([]domain.PaymentMethod, error) {
	var out []domain.PaymentMethod
	for _, m := range f.byID {
		if !activeOnly || m.IsActive {
			out = append(out, m)
		}
	}
	return out, f.err
}
func (f *fakeMethodRepo) Get(_ context.Context, id int64) (*domain.PaymentMethod, error) {
	m, ok := f.byID[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return &m, nil
}
func (f *fakeMethodRepo) Create(_ context.Context, in domain.PaymentMethodInput) (*domain.PaymentMethod, error) {
	f.created = &in
	return &domain.PaymentMethod{ID: 10, Type: in.Type}, f.err
}
func (f *fakeMethodRepo) Update(_ context.Context, id int64, in domain.PaymentMethodInput) (*domain.PaymentMethod, error) {
	f.updated = &in
	return &domain.PaymentMethod{ID: id, Type: in.Type}, f.err
}
func (f *fakeMethodRepo) Delete(_ context.Context, id int64) error { f.deleted = id; return f.err }

type fakePeopleRepo struct {
	byID    map[int64]string
	created string
	updated string
	in      domain.ParticipantInput // the last create/update payload
	err     error
}

// newPeople has participants 1 and 2.
func newPeople() *fakePeopleRepo {
	return &fakePeopleRepo{byID: map[int64]string{1: "Riju", 2: "Maddy"}}
}

func (f *fakePeopleRepo) List(context.Context) ([]domain.Participant, error) {
	return []domain.Participant{{ID: 1, Name: "Riju"}}, f.err
}
func (f *fakePeopleRepo) Get(_ context.Context, id int64) (*domain.Participant, error) {
	n, ok := f.byID[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return &domain.Participant{ID: id, Name: n}, nil
}
func (f *fakePeopleRepo) Create(_ context.Context, in domain.ParticipantInput) (*domain.Participant, error) {
	f.created, f.in = in.Name, in
	return &domain.Participant{ID: 9, Name: in.Name, Email: in.Email}, f.err
}
func (f *fakePeopleRepo) Update(_ context.Context, id int64, in domain.ParticipantInput) (*domain.Participant, error) {
	f.updated, f.in = in.Name, in
	return &domain.Participant{ID: id, Name: in.Name, Email: in.Email}, f.err
}
func (f *fakePeopleRepo) Delete(context.Context, int64) error { return f.err }

// ---- expense references ----

func TestExpenseKeepsItsInactivePaymentMethodOnUpdate(t *testing.T) {
	repo := &fakeExpenseRepo{existing: &domain.Expense{ID: 5, PaymentMethod: &domain.Ref{ID: 2}}}
	svc := NewExpenseService(repo, &fakeCatRepo{belongs: true}, newMethods(), newPeople())
	in := validInput()
	in.PaymentMethodID = ptr64(2) // inactive, but already used by this expense
	if _, err := svc.Update(context.Background(), 5, in); err != nil {
		t.Fatalf("keeping the existing inactive method must be allowed: %v", err)
	}
	// switching a different expense to the inactive method is refused
	repo.existing = &domain.Expense{ID: 6, PaymentMethod: &domain.Ref{ID: 1}}
	_, err := svc.Update(context.Background(), 6, in)
	if _, ok := fields(t, err)["paymentMethodId"]; !ok {
		t.Fatalf("expected paymentMethodId error, got %v", err)
	}
}

func TestRecurringChecksReferences(t *testing.T) {
	repo := &fakeRecurringRepo{current: &domain.RecurringExpense{ID: 3, Frequency: domain.FrequencyMonthly,
		StartDate: d(2026, 1, 2), Occurrences: 3, PaymentMethod: &domain.Ref{ID: 2}}}
	svc := NewRecurringService(repo, &fakeCatRepo{belongs: true}, newMethods(), newPeople())

	in := recurringInput(domain.FrequencyMonthly, 3)
	in.PaymentMethodID = ptr64(2) // inactive: refused on create
	if _, err := svc.Create(context.Background(), in); err == nil {
		t.Fatal("inactive method must be refused when creating a series")
	} else if _, ok := fields(t, err)["paymentMethodId"]; !ok {
		t.Fatalf("got %v", err)
	}
	in.PaymentMethodID, in.PaidByID = ptr64(1), ptr64(1)
	if _, err := svc.Create(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if repo.created.PaymentMethodID == nil || *repo.created.PaidByID != 1 {
		t.Errorf("references not passed to repo: %+v", repo.created)
	}

	// the series may keep its (inactive) method on a bulk edit, but a payer must exist
	u := baseUpdate()
	u.PaymentMethodID = ptr64(2)
	if _, err := svc.Update(context.Background(), 3, u); err != nil {
		t.Fatalf("keeping the series' method must be allowed: %v", err)
	}
	u.PaidByID = ptr64(77)
	if _, ok := fields(t, func() error { _, err := svc.Update(context.Background(), 3, u); return err }())["paidById"]; !ok {
		t.Error("unknown payer should be rejected")
	}
}

// ---- participants ----

func TestParticipantService(t *testing.T) {
	repo := newPeople()
	svc := NewParticipantService(repo)
	ctx := context.Background()

	if _, err := svc.Create(ctx, domain.ParticipantInput{Name: "  Sam  "}); err != nil || repo.created != "Sam" {
		t.Fatalf("name should be trimmed: %q, %v", repo.created, err)
	}
	for _, bad := range []string{"", "   ", strings.Repeat("x", MaxNameLen+1)} {
		if _, err := svc.Create(ctx, domain.ParticipantInput{Name: bad}); err == nil {
			t.Errorf("name %q should be rejected", bad)
		} else if _, ok := fields(t, err)["name"]; !ok {
			t.Errorf("want name error, got %v", err)
		}
		if _, err := svc.Update(ctx, 1, domain.ParticipantInput{Name: bad}); err == nil {
			t.Errorf("update with %q should be rejected", bad)
		}
	}
	if _, err := svc.Update(ctx, 1, domain.ParticipantInput{Name: "Riju S"}); err != nil || repo.updated != "Riju S" {
		t.Fatalf("update: %v", err)
	}
	repo.err = &domain.ConflictError{Msg: "in use"}
	if err := svc.Delete(ctx, 1); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("conflict should propagate, got %v", err)
	}
}

func TestParticipantEmail(t *testing.T) {
	ctx := context.Background()
	repo := newPeople()
	svc := NewParticipantService(repo)

	// stored lower-case and trimmed; optional
	for in, want := range map[string]string{
		"Sam@Example.COM":     "sam@example.com",
		"  sam@gmail.com ":    "sam@gmail.com",
		"first.last+tag@x.io": "first.last+tag@x.io",
		"":                    "",
		"   ":                 "",
	} {
		if _, err := svc.Create(ctx, domain.ParticipantInput{Name: "Sam", Email: in}); err != nil || repo.in.Email != want {
			t.Errorf("email %q: stored %q (want %q), err %v", in, repo.in.Email, want, err)
		}
		if _, err := svc.Update(ctx, 1, domain.ParticipantInput{Name: "Sam", Email: in}); err != nil || repo.in.Email != want {
			t.Errorf("update email %q: stored %q (want %q), err %v", in, repo.in.Email, want, err)
		}
	}
	for _, bad := range []string{"sam", "sam@", "@example.com", "Sam <sam@example.com>", "a b@example.com",
		"sam@example.com, other@example.com", "<sam@example.com>", strings.Repeat("x", 250) + "@example.com"} {
		_, err := svc.Create(ctx, domain.ParticipantInput{Name: "Sam", Email: bad})
		if _, ok := fields(t, err)["email"]; !ok {
			t.Errorf("email %q should be rejected, got %v", bad, err)
		}
	}
	// name and email problems are reported together
	_, err := svc.Create(ctx, domain.ParticipantInput{Name: "", Email: "nope"})
	if f := fields(t, err); f["name"] == "" || f["email"] == "" {
		t.Errorf("both fields should be reported: %v", f)
	}
}

// ---- payment methods ----

func TestPaymentMethodValidation(t *testing.T) {
	soon := time.Now().AddDate(2, 0, 0)
	far := time.Now().AddDate(60, 0, 0)
	card := func() domain.PaymentMethodInput {
		return domain.PaymentMethodInput{Type: domain.PMCreditCard, BankName: "HDFC", Last4: "1234", IsActive: true}
	}
	tests := []struct {
		name      string
		in        func() domain.PaymentMethodInput
		wantField string
	}{
		{"valid credit card", card, ""},
		{"valid card with owner and expiry", func() domain.PaymentMethodInput {
			in := card()
			in.BelongsToID, in.ExpiryDate = ptr64(1), &soon
			return in
		}, ""},
		{"valid UPI without details", func() domain.PaymentMethodInput { return domain.PaymentMethodInput{Type: domain.PMUPI, IsActive: true} }, ""},
		{"net banking with bank", func() domain.PaymentMethodInput {
			return domain.PaymentMethodInput{Type: domain.PMNetBanking, BankName: "ICICI"}
		}, ""},
		{"bad type", func() domain.PaymentMethodInput { return domain.PaymentMethodInput{Type: "BITCOIN"} }, "type"},
		{"card needs bank", func() domain.PaymentMethodInput { in := card(); in.BankName = " "; return in }, "bankName"},
		{"card without last4 is fine", func() domain.PaymentMethodInput { in := card(); in.Last4 = ""; return in }, ""},
		{"card with blank last4 is fine", func() domain.PaymentMethodInput { in := card(); in.Last4 = "  "; return in }, ""},
		{"last4 too short", func() domain.PaymentMethodInput { in := card(); in.Last4 = "123"; return in }, "last4"},
		{"last4 must be 4 digits", func() domain.PaymentMethodInput { in := card(); in.Last4 = "12a4"; return in }, "last4"},
		{"last4 too long", func() domain.PaymentMethodInput { in := card(); in.Last4 = "12345"; return in }, "last4"},
		{"last4 on non-card", func() domain.PaymentMethodInput {
			return domain.PaymentMethodInput{Type: domain.PMUPI, Last4: "1234"}
		}, "last4"},
		{"unknown owner", func() domain.PaymentMethodInput { in := card(); in.BelongsToID = ptr64(99); return in }, "belongsToId"},
		{"bad owner id", func() domain.PaymentMethodInput { in := card(); in.BelongsToID = ptr64(0); return in }, "belongsToId"},
		{"expiry far away", func() domain.PaymentMethodInput { in := card(); in.ExpiryDate = &far; return in }, "expiryDate"},
		{"long nickname", func() domain.PaymentMethodInput {
			in := card()
			in.Nickname = strings.Repeat("n", MaxNameLen+1)
			return in
		}, "nickname"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMethods()
			svc := NewPaymentMethodService(repo, newPeople())
			_, err := svc.Create(context.Background(), tc.in())
			if tc.wantField == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if repo.created == nil {
					t.Fatal("repo not called")
				}
				return
			}
			if _, ok := fields(t, err)[tc.wantField]; !ok {
				t.Fatalf("expected error on %q, got %v", tc.wantField, err)
			}
			if repo.created != nil {
				t.Error("repository must not be called on validation failure")
			}
			if _, err := svc.Update(context.Background(), 1, tc.in()); err == nil {
				t.Error("update should apply the same validation")
			}
		})
	}
}

func TestPaymentMethodServiceTrimsAndDelegates(t *testing.T) {
	repo := newMethods()
	svc := NewPaymentMethodService(repo, newPeople())
	ctx := context.Background()
	in := domain.PaymentMethodInput{Type: domain.PMDebitCard, BankName: " SBI ", Last4: " 5678 ", Nickname: " Maddy ", IsActive: true}
	if _, err := svc.Create(ctx, in); err != nil {
		t.Fatal(err)
	}
	if repo.created.BankName != "SBI" || repo.created.Last4 != "5678" || repo.created.Nickname != "Maddy" {
		t.Errorf("fields not trimmed: %+v", repo.created)
	}
	if ms, err := svc.List(ctx, true); err != nil || len(ms) != 1 {
		t.Errorf("active list: %v %v", ms, err)
	}
	if ms, _ := svc.List(ctx, false); len(ms) != 2 {
		t.Errorf("full list: %v", ms)
	}
	if err := svc.Delete(ctx, 1); err != nil || repo.deleted != 1 {
		t.Errorf("delete: %v", err)
	}
	if _, err := svc.Get(ctx, 404); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

func TestPaymentMethodLabel(t *testing.T) {
	tests := []struct{ typ, nick, bank, l4, want string }{
		{domain.PMUPI, "", "", "", "UPI"},
		{domain.PMCash, "", "", "", "Cash"},
		{domain.PMNetBanking, "", "ICICI", "", "ICICI Net Banking"},
		{domain.PMCreditCard, "", "HDFC Bank", "1234", "HDFC Bank Credit Card ••1234"},
		{domain.PMDebitCard, "Maddy's card", "SBI", "5678", "Maddy's card ••5678"},
	}
	for _, tc := range tests {
		if got := domain.PaymentMethodLabel(tc.typ, tc.nick, tc.bank, tc.l4); got != tc.want {
			t.Errorf("label = %q, want %q", got, tc.want)
		}
	}
}
