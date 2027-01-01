package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"moneyball/backend/internal/domain"
)

// ---- fakes (embedding the interface leaves unused methods nil: calling one is a test bug) ----

type dCats struct {
	domain.CategoryRepository
	cats []domain.Category
}

func (f *dCats) List(context.Context) ([]domain.Category, error) { return f.cats, nil }
func (f *dCats) GetCategory(_ context.Context, id int64) (*domain.Category, error) {
	for i := range f.cats {
		if f.cats[i].ID == id {
			return &f.cats[i], nil
		}
	}
	return nil, domain.ErrNotFound
}
func (f *dCats) SubcategoryBelongs(_ context.Context, sub, cat int64) (bool, error) {
	for _, c := range f.cats {
		for _, s := range c.Subcategories {
			if s.ID == sub && c.ID == cat {
				return true, nil
			}
		}
	}
	return false, nil
}

type dMethods struct {
	domain.PaymentMethodRepository
	ms []domain.PaymentMethod
}

func (f *dMethods) List(_ context.Context, activeOnly bool) ([]domain.PaymentMethod, error) {
	var out []domain.PaymentMethod
	for _, m := range f.ms {
		if !activeOnly || m.IsActive {
			out = append(out, m)
		}
	}
	return out, nil
}
func (f *dMethods) Get(_ context.Context, id int64) (*domain.PaymentMethod, error) {
	for i := range f.ms {
		if f.ms[i].ID == id {
			return &f.ms[i], nil
		}
	}
	return nil, domain.ErrNotFound
}

type dPeople struct {
	domain.ParticipantRepository
	ps []domain.Participant
}

func (f *dPeople) List(context.Context) ([]domain.Participant, error) { return f.ps, nil }
func (f *dPeople) Get(_ context.Context, id int64) (*domain.Participant, error) {
	for i := range f.ps {
		if f.ps[i].ID == id {
			return &f.ps[i], nil
		}
	}
	return nil, domain.ErrNotFound
}

type dDrafts struct {
	created    []domain.DraftInput
	existing   *domain.Draft // what Create returns as an already-known draft
	pending    int
	stored     *domain.Draft // Get
	updated    *domain.DraftEdit
	approveErr error
	approvedID int64
	discarded  bool
}

func (f *dDrafts) Create(_ context.Context, in domain.DraftInput) (*domain.Draft, bool, error) {
	if f.existing != nil {
		return f.existing, false, nil
	}
	f.created = append(f.created, in)
	return &domain.Draft{ID: 7, Status: domain.DraftPending}, true, nil
}
func (f *dDrafts) Get(context.Context, int64) (*domain.Draft, error) {
	if f.stored == nil {
		return nil, domain.ErrNotFound
	}
	return f.stored, nil
}
func (f *dDrafts) List(_ context.Context, page, size int) (*domain.DraftPage, error) {
	f.updated = &domain.DraftEdit{AmountPaise: int64(page*1000 + size)} // smuggle the paging out
	return &domain.DraftPage{}, nil
}
func (f *dDrafts) Update(_ context.Context, id int64, in domain.DraftEdit) (*domain.Draft, error) {
	f.updated = &in
	return &domain.Draft{ID: id}, nil
}
func (f *dDrafts) Discard(context.Context, int64) error { f.discarded = true; return nil }
func (f *dDrafts) Approve(_ context.Context, id int64) (int64, error) {
	f.approvedID = id
	return 99, f.approveErr
}
func (f *dDrafts) CountPending(context.Context) (int, error) { return f.pending, nil }

func draftCats() []domain.Category {
	return []domain.Category{
		{ID: 1, Name: "Food & Dining", Type: domain.TypeExpense, Subcategories: []domain.Subcategory{
			{ID: 11, CategoryID: 1, Name: "Groceries"}, {ID: 12, CategoryID: 1, Name: "Restaurants"}, {ID: 13, CategoryID: 1, Name: "Other"}}},
		{ID: 2, Name: "Housing", Type: domain.TypeExpense, Subcategories: []domain.Subcategory{
			{ID: 21, CategoryID: 2, Name: "Rent"}, {ID: 22, CategoryID: 2, Name: "Other"}}},
	}
}

type draftEnv struct {
	svc    domain.DraftService
	drafts *dDrafts
	exp    *fakeExpenseRepo
}

func newDraftEnv() draftEnv { return newDraftEnvWith() }

// newDraftEnvWith is newDraftEnv plus some extra payment methods.
func newDraftEnvWith(extra ...domain.PaymentMethod) draftEnv {
	d := &dDrafts{}
	e := &fakeExpenseRepo{existing: &domain.Expense{ID: 99, AmountPaise: 4500}}
	methods := &dMethods{ms: []domain.PaymentMethod{
		{ID: 1, Type: domain.PMUPI, Nickname: "GPay UPI", IsActive: true},
		{ID: 2, Type: domain.PMCreditCard, BankName: "HDFC", Last4: "4321", Nickname: "HDFC Regalia", IsActive: true},
		{ID: 3, Type: domain.PMCreditCard, BankName: "Axis", Last4: "7754", Nickname: "Old Axis", IsActive: false},
		{ID: 4, Type: domain.PMCash, Nickname: "Wallet", IsActive: true},
		{ID: 5, Type: domain.PMWallet, Nickname: "Wallet", IsActive: true}, // same nickname twice: ambiguous
	}}
	methods.ms = append(methods.ms, extra...)
	people := &dPeople{ps: []domain.Participant{{ID: 1, Name: "Riju"}, {ID: 2, Name: "Maddy"}}}
	return draftEnv{NewDraftService(d, e, &dCats{cats: draftCats()}, methods, people), d, e}
}

func goodSubmission() domain.DraftSubmission {
	return domain.DraftSubmission{Date: time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC), AmountPaise: 45000}
}

func submit(t *testing.T, env draftEnv, in domain.DraftSubmission) domain.DraftInput {
	t.Helper()
	if _, _, err := env.svc.Submit(context.Background(), in); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if len(env.drafts.created) != 1 {
		t.Fatalf("created %d drafts", len(env.drafts.created))
	}
	return env.drafts.created[0]
}

func fieldErr(t *testing.T, err error, field string) {
	t.Helper()
	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want a validation error, got %v", err)
	}
	if _, ok := ve.Fields[field]; !ok {
		t.Errorf("want an error on %q, got %v", field, ve.Fields)
	}
}

// ---- Submit ----

func TestSubmitNeedsOnlyDateAndAmount(t *testing.T) {
	env := newDraftEnv()
	out := submit(t, env, goodSubmission())
	if out.CategoryID != nil || out.SubcategoryID != nil || out.PaymentMethodID != nil || out.PaidByID != nil {
		t.Errorf("nothing else was sent, nothing should be set: %+v", out)
	}
	if out.Hints != (domain.DraftHints{}) {
		t.Errorf("no hints expected: %+v", out.Hints)
	}
}

func TestSubmitValidation(t *testing.T) {
	env := newDraftEnv()
	ctx := context.Background()
	bad := goodSubmission()
	bad.Date = time.Time{}
	bad.AmountPaise = 0
	_, _, err := env.svc.Submit(ctx, bad)
	fieldErr(t, err, "date")
	fieldErr(t, err, "amount")

	for name, mutate := range map[string]func(*domain.DraftSubmission){
		"amount":      func(s *domain.DraftSubmission) { s.AmountPaise = MaxAmountPaise + 1 },
		"description": func(s *domain.DraftSubmission) { s.Description = strings.Repeat("x", MaxDescription+1) },
		"source":      func(s *domain.DraftSubmission) { s.Source = strings.Repeat("x", domain.MaxSourceLen+1) },
		"externalId":  func(s *domain.DraftSubmission) { s.ExternalID = strings.Repeat("x", domain.MaxExternalIDLen+1) },
		"category":    func(s *domain.DraftSubmission) { s.Category = strings.Repeat("x", domain.MaxHintLen+1) },
	} {
		in := goodSubmission()
		mutate(&in)
		_, _, err := env.svc.Submit(ctx, in)
		fieldErr(t, err, name)
	}
	if len(env.drafts.created) != 0 {
		t.Error("nothing invalid may be stored")
	}
}

func TestSubmitResolvesNamesIgnoringCaseAndSpaces(t *testing.T) {
	env := newDraftEnv()
	in := goodSubmission()
	in.Category, in.Subcategory = "  food & DINING ", "groceries"
	in.PaymentMethod, in.PaidBy = "gpay upi", " riju"
	out := submit(t, env, in)
	if out.CategoryID == nil || *out.CategoryID != 1 || out.SubcategoryID == nil || *out.SubcategoryID != 11 {
		t.Errorf("category/subcategory: %+v", out)
	}
	if out.PaymentMethodID == nil || *out.PaymentMethodID != 1 || out.PaidByID == nil || *out.PaidByID != 1 {
		t.Errorf("payment method/payer: %+v", out)
	}
	if out.Hints != (domain.DraftHints{}) {
		t.Errorf("resolved names leave no hints: %+v", out.Hints)
	}
}

func TestSubmitKeepsUnmatchedNamesAsHints(t *testing.T) {
	env := newDraftEnv()
	in := goodSubmission()
	in.Category, in.Subcategory = "Groceries & Stuff", "Veg"
	in.PaymentMethod, in.PaidBy = "Amex Gold", "Somebody"
	out := submit(t, env, in)
	if out.CategoryID != nil || out.SubcategoryID != nil || out.PaymentMethodID != nil || out.PaidByID != nil {
		t.Errorf("nothing matched: %+v", out)
	}
	want := domain.DraftHints{Category: "Groceries & Stuff", Subcategory: "Veg", PaymentMethod: "Amex Gold", PaidBy: "Somebody"}
	if out.Hints != want {
		t.Errorf("hints %+v, want %+v", out.Hints, want)
	}
}

func TestSubmitCategoryMatchesButSubcategoryDoesNot(t *testing.T) {
	env := newDraftEnv()
	in := goodSubmission()
	in.Category, in.Subcategory = "Housing", "Groceries" // Groceries exists, but under Food, not Housing
	out := submit(t, env, in)
	if out.CategoryID == nil || *out.CategoryID != 2 || out.SubcategoryID != nil {
		t.Errorf("category set, subcategory not: %+v", out)
	}
	if out.Hints.Subcategory != "Groceries" || out.Hints.Category != "" {
		t.Errorf("hints %+v", out.Hints)
	}
}

func TestSubmitSubcategoryAloneFindsItsCategoryIfUnique(t *testing.T) {
	env := newDraftEnv()
	in := goodSubmission()
	in.Subcategory = "Rent"
	out := submit(t, env, in)
	if out.CategoryID == nil || *out.CategoryID != 2 || out.SubcategoryID == nil || *out.SubcategoryID != 21 {
		t.Errorf("Rent is only under Housing: %+v", out)
	}

	env = newDraftEnv()
	in = goodSubmission()
	in.Subcategory = "Other" // under both categories: too ambiguous to guess
	out = submit(t, env, in)
	if out.CategoryID != nil || out.SubcategoryID != nil || out.Hints.Subcategory != "Other" {
		t.Errorf("ambiguous name must stay a hint: %+v", out)
	}

	env = newDraftEnv()
	in = goodSubmission()
	in.Category, in.Subcategory = "Nope", "Rent" // a category was named (and unknown): do not guess past it
	out = submit(t, env, in)
	if out.CategoryID != nil || out.SubcategoryID != nil || out.Hints.Category != "Nope" || out.Hints.Subcategory != "Rent" {
		t.Errorf("no guessing when a category was named: %+v", out)
	}
}

func TestSubmitIdsMustExistAndAgree(t *testing.T) {
	ctx := context.Background()
	cases := map[string]struct {
		mutate func(*domain.DraftSubmission)
		field  string
	}{
		"unknown category":       {func(s *domain.DraftSubmission) { s.CategoryID = ptr64(99) }, "categoryId"},
		"unknown subcategory":    {func(s *domain.DraftSubmission) { s.SubcategoryID = ptr64(99) }, "subcategoryId"},
		"subcategory of another": {func(s *domain.DraftSubmission) { s.CategoryID, s.SubcategoryID = ptr64(1), ptr64(21) }, "subcategoryId"},
		"unknown method":         {func(s *domain.DraftSubmission) { s.PaymentMethodID = ptr64(99) }, "paymentMethodId"},
		"inactive method":        {func(s *domain.DraftSubmission) { s.PaymentMethodID = ptr64(3) }, "paymentMethodId"},
		"unknown payer":          {func(s *domain.DraftSubmission) { s.PaidByID = ptr64(99) }, "paidById"},
	}
	for name, c := range cases {
		env := newDraftEnv()
		in := goodSubmission()
		c.mutate(&in)
		_, _, err := env.svc.Submit(ctx, in)
		t.Run(name, func(t *testing.T) { fieldErr(t, err, c.field) })
		if len(env.drafts.created) != 0 {
			t.Errorf("%s: stored anyway", name)
		}
	}
}

func TestSubmitSubcategoryIdImpliesItsCategory(t *testing.T) {
	env := newDraftEnv()
	in := goodSubmission()
	in.SubcategoryID = ptr64(21)
	out := submit(t, env, in)
	if out.CategoryID == nil || *out.CategoryID != 2 {
		t.Errorf("category should follow from the subcategory id: %+v", out)
	}
}

func TestSubmitIdBeatsName(t *testing.T) {
	env := newDraftEnv()
	in := goodSubmission()
	in.PaymentMethodID, in.PaymentMethod = ptr64(2), "GPay UPI"
	out := submit(t, env, in)
	if out.PaymentMethodID == nil || *out.PaymentMethodID != 2 {
		t.Errorf("the id must win over the name: %+v", out)
	}
}

func TestSubmitPaymentMethodNameRules(t *testing.T) {
	cases := map[string]struct {
		name   string
		wantID int64 // 0 = a hint
	}{
		"by nickname":                  {"HDFC Regalia", 2},
		"by full label":                {"HDFC Regalia ••4321", 2},
		"inactive methods never match": {"Old Axis", 0},
		"two methods with that name":   {"Wallet", 0},
	}
	for name, c := range cases {
		env := newDraftEnv()
		in := goodSubmission()
		in.PaymentMethod = c.name
		out := submit(t, env, in)
		switch {
		case c.wantID == 0 && (out.PaymentMethodID != nil || out.Hints.PaymentMethod != c.name):
			t.Errorf("%s: want a hint, got %+v", name, out)
		case c.wantID != 0 && (out.PaymentMethodID == nil || *out.PaymentMethodID != c.wantID):
			t.Errorf("%s: got %+v", name, out)
		}
	}
}

func TestSubmitPaymentMethodByTypeAndLastDigits(t *testing.T) {
	second := domain.PaymentMethod{ID: 6, Type: domain.PMCreditCard, BankName: "ICICI", Last4: "9001", IsActive: true}
	cases := map[string]struct {
		name, typ, last4 string
		wantID           int64  // 0 = not resolved
		wantHint         string // expected hint when not resolved
	}{
		"card type and its digits":                      {"", "CREDIT_CARD", "4321", 2, ""},
		"the other card by its digits":                  {"", "CREDIT_CARD", "9001", 6, ""},
		"type is case-insensitive":                      {"", "credit_card", "4321", 2, ""},
		"two active cards, no digits":                   {"", "CREDIT_CARD", "", 0, "Credit Card"},
		"digits that no card has":                       {"", "CREDIT_CARD", "1111", 0, "Credit Card ••1111"},
		"an inactive card is never matched":             {"", "CREDIT_CARD", "7754", 0, "Credit Card ••7754"},
		"a debit card that does not exist":              {"", "DEBIT_CARD", "4321", 0, "Debit Card ••4321"},
		"the only UPI method":                           {"", "UPI", "", 1, ""},
		"digits are ignored for non-cards":              {"", "UPI", "1234", 1, ""},
		"the only cash method":                          {"", "CASH", "", 4, ""},
		"the only wallet":                               {"", "WALLET", "", 5, ""},
		"no method of that type":                        {"", "NET_BANKING", "", 0, "Net Banking"},
		"a name that matches nothing, a type that does": {"Amex Gold", "CREDIT_CARD", "4321", 2, ""},
		"a name that matches beats the type":            {"GPay UPI", "CREDIT_CARD", "4321", 1, ""},
		"an unmatched name stays the hint":              {"Amex Gold", "CREDIT_CARD", "1111", 0, "Amex Gold"},
	}
	for name, c := range cases {
		env := newDraftEnvWith(second)
		in := goodSubmission()
		in.PaymentMethod, in.PaymentMethodType, in.PaymentMethodLast4 = c.name, c.typ, c.last4
		out := submit(t, env, in)
		switch {
		case c.wantID == 0 && (out.PaymentMethodID != nil || out.Hints.PaymentMethod != c.wantHint):
			t.Errorf("%s: want hint %q, got id=%v hint=%q", name, c.wantHint, out.PaymentMethodID, out.Hints.PaymentMethod)
		case c.wantID != 0 && (out.PaymentMethodID == nil || *out.PaymentMethodID != c.wantID || out.Hints.PaymentMethod != ""):
			t.Errorf("%s: got %+v", name, out)
		}
	}
}

func TestSubmitOnlyOneCardMeansTheTypeIsEnough(t *testing.T) {
	env := newDraftEnv() // one active credit card (the Axis one is inactive)
	in := goodSubmission()
	in.PaymentMethodType = "CREDIT_CARD"
	out := submit(t, env, in)
	if out.PaymentMethodID == nil || *out.PaymentMethodID != 2 {
		t.Errorf("got %+v", out)
	}
}

func TestSubmitPaymentMethodIDBeatsTheType(t *testing.T) {
	env := newDraftEnv()
	id := int64(1)
	in := goodSubmission()
	in.PaymentMethodID, in.PaymentMethodType, in.PaymentMethodLast4 = &id, "CREDIT_CARD", "4321"
	out := submit(t, env, in)
	if out.PaymentMethodID == nil || *out.PaymentMethodID != 1 {
		t.Errorf("got %+v", out)
	}
}

func TestSubmitRefusesAnUnknownTypeOrBadDigits(t *testing.T) {
	for field, in := range map[string]domain.DraftSubmission{
		"paymentMethodType":  {PaymentMethodType: "BITCOIN"},
		"paymentMethodLast4": {PaymentMethodType: "CREDIT_CARD", PaymentMethodLast4: "12a4"},
	} {
		in.Date, in.AmountPaise = goodSubmission().Date, goodSubmission().AmountPaise
		_, _, err := newDraftEnv().svc.Submit(context.Background(), in)
		fieldErr(t, err, field)
	}
	for _, digits := range []string{"123", "12345", "١٢٣٤"} {
		in := goodSubmission()
		in.PaymentMethodLast4 = digits
		if _, _, err := newDraftEnv().svc.Submit(context.Background(), in); err == nil {
			t.Errorf("digits %q were accepted", digits)
		}
	}
}

func TestSubmitDuplicateExternalIDReturnsTheExistingDraft(t *testing.T) {
	env := newDraftEnv()
	env.drafts.existing = &domain.Draft{ID: 3, Status: domain.DraftApproved}
	in := goodSubmission()
	in.ExternalID = "txn-1"
	d, created, err := env.svc.Submit(context.Background(), in)
	if err != nil || created || d.ID != 3 {
		t.Errorf("got %v created=%v err=%v", d, created, err)
	}
}

func TestSubmitRefusesPastTheCap(t *testing.T) {
	env := newDraftEnv()
	env.drafts.pending = domain.MaxPendingDrafts
	_, _, err := env.svc.Submit(context.Background(), goodSubmission())
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("want a conflict, got %v", err)
	}
	env.drafts.pending = domain.MaxPendingDrafts - 1
	if _, _, err := env.svc.Submit(context.Background(), goodSubmission()); err != nil {
		t.Errorf("just under the cap must work: %v", err)
	}
}

func TestSubmitTrimsTextFields(t *testing.T) {
	env := newDraftEnv()
	in := goodSubmission()
	in.Description, in.Source, in.ExternalID = "  coffee  ", " sms-bot ", " t-9 "
	out := submit(t, env, in)
	if out.Description != "coffee" || out.Source != "sms-bot" || out.ExternalID != "t-9" {
		t.Errorf("not trimmed: %+v", out)
	}
}

// ---- reading and reviewing ----

func TestGetOwnHidesOtherKeysDrafts(t *testing.T) {
	env := newDraftEnv()
	key := int64(5)
	env.drafts.stored = &domain.Draft{ID: 1, APIKeyID: &key}
	ctx := context.Background()
	if _, err := env.svc.GetOwn(ctx, 1, 5); err != nil {
		t.Errorf("own draft: %v", err)
	}
	if _, err := env.svc.GetOwn(ctx, 1, 6); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("another key's draft must look missing, got %v", err)
	}
	env.drafts.stored = &domain.Draft{ID: 1} // created by a person, not a key
	if _, err := env.svc.GetOwn(ctx, 1, 5); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a draft with no key must look missing, got %v", err)
	}
}

func TestReviewingOnlyAppliesToPendingDrafts(t *testing.T) {
	env := newDraftEnv()
	ctx := context.Background()
	env.drafts.stored = &domain.Draft{ID: 1, Status: domain.DraftApproved}
	if _, err := env.svc.Get(ctx, 1); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	edit := domain.DraftEdit{Date: time.Now(), AmountPaise: 100}
	if _, err := env.svc.Update(ctx, 1, edit); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("update: %v", err)
	}
}

func pendingDraft() *domain.Draft { return &domain.Draft{ID: 1, Status: domain.DraftPending} }

func TestUpdateValidation(t *testing.T) {
	ctx := context.Background()
	base := domain.DraftEdit{Date: time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC), AmountPaise: 500}
	cases := map[string]struct {
		mutate func(*domain.DraftEdit)
		field  string
	}{
		"no date":                  {func(e *domain.DraftEdit) { e.Date = time.Time{} }, "date"},
		"no amount":                {func(e *domain.DraftEdit) { e.AmountPaise = 0 }, "amount"},
		"subcategory w/o category": {func(e *domain.DraftEdit) { e.SubcategoryID = ptr64(11) }, "categoryId"},
		"unknown category":         {func(e *domain.DraftEdit) { e.CategoryID = ptr64(99) }, "categoryId"},
		"wrong subcategory":        {func(e *domain.DraftEdit) { e.CategoryID, e.SubcategoryID = ptr64(1), ptr64(21) }, "subcategoryId"},
		"inactive method":          {func(e *domain.DraftEdit) { e.PaymentMethodID = ptr64(3) }, "paymentMethodId"},
		"unknown payer":            {func(e *domain.DraftEdit) { e.PaidByID = ptr64(99) }, "paidById"},
	}
	for name, c := range cases {
		env := newDraftEnv()
		env.drafts.stored = pendingDraft()
		in := base
		c.mutate(&in)
		_, err := env.svc.Update(ctx, 1, in)
		t.Run(name, func(t *testing.T) { fieldErr(t, err, c.field) })
		if env.drafts.updated != nil {
			t.Errorf("%s: saved anyway", name)
		}
	}
}

func TestUpdateAllowsAPartialDraftAndAnInactiveMethodItAlreadyHas(t *testing.T) {
	env := newDraftEnv()
	env.drafts.stored = &domain.Draft{ID: 1, Status: domain.DraftPending, PaymentMethod: &domain.Ref{ID: 3}}
	in := domain.DraftEdit{Date: time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC), AmountPaise: 500, Description: "  lunch ",
		PaymentMethodID: ptr64(3)}
	if _, err := env.svc.Update(context.Background(), 1, in); err != nil {
		t.Fatalf("a partial draft (no category) with the method it already has must save: %v", err)
	}
	if env.drafts.updated == nil || env.drafts.updated.Description != "lunch" {
		t.Errorf("saved %+v", env.drafts.updated)
	}
}

func TestApproveReturnsTheNewExpense(t *testing.T) {
	env := newDraftEnv()
	e, err := env.svc.Approve(context.Background(), 4)
	if err != nil || e.ID != 99 || env.drafts.approvedID != 4 {
		t.Errorf("got %v %v (approved %d)", e, err, env.drafts.approvedID)
	}
}

func TestApproveSurfacesWhatIsMissing(t *testing.T) {
	env := newDraftEnv()
	ve := domain.NewValidationError()
	ve.Add("categoryId", "choose a category")
	env.drafts.approveErr = ve
	_, err := env.svc.Approve(context.Background(), 4)
	fieldErr(t, err, "categoryId")
}

func TestListClampsPaging(t *testing.T) {
	env := newDraftEnv()
	ctx := context.Background()
	for _, c := range []struct{ page, size, wantPage, wantSize int }{
		{0, 0, 1, DefaultPageSize}, {3, 50, 3, 50}, {2, 5000, 2, MaxPageSize},
	} {
		if _, err := env.svc.List(ctx, c.page, c.size); err != nil {
			t.Fatal(err)
		}
		if got := env.drafts.updated.AmountPaise; got != int64(c.wantPage*1000+c.wantSize) {
			t.Errorf("paging %d/%d: repository saw %d", c.page, c.size, got)
		}
	}
}
