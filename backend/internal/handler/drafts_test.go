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

// ---- fakes ----

const keySecret = "mb_testkeytestkeytestkeytestkeytestkeytestkey"

type fakeKeys struct {
	valid      map[string]*domain.APIKeyPrincipal // secret -> who
	authCalls  []string
	created    []string // names
	createdBy  string
	createdFor *int64 // the participant asked for
	revoked    int64
	list       []domain.APIKey
	err        error
}

func newFakeKeys() *fakeKeys {
	return &fakeKeys{valid: map[string]*domain.APIKeyPrincipal{keySecret: {KeyID: 7, AccountID: 1, Name: "sms-bot"}}}
}

func (f *fakeKeys) Authenticate(_ context.Context, s string) (*domain.APIKeyPrincipal, error) {
	f.authCalls = append(f.authCalls, s)
	if p, ok := f.valid[s]; ok {
		return p, nil
	}
	return nil, domain.ErrNotFound
}
func (f *fakeKeys) Create(_ context.Context, name, by string, person *int64) (*domain.APIKey, string, error) {
	if f.err != nil {
		return nil, "", f.err
	}
	f.created, f.createdBy, f.createdFor = append(f.created, name), by, person
	k := &domain.APIKey{ID: 3, Name: name, Prefix: "mb_abcde", CreatedBy: by, CreatedAt: time.Unix(0, 0).UTC(), ParticipantID: person}
	if person != nil {
		k.ParticipantName = "Maddy"
	}
	return k, "mb_the-one-time-secret", nil
}
func (f *fakeKeys) List(context.Context) ([]domain.APIKey, error) { return f.list, f.err }
func (f *fakeKeys) Revoke(_ context.Context, id int64) error      { f.revoked = id; return f.err }

type fakeDrafts struct {
	submitted   *domain.DraftSubmission
	duplicate   bool
	ctxAccount  int64
	ownFor      int64
	updated     *domain.DraftEdit
	updatedID   int64
	discarded   int64
	approved    int64
	list        *domain.DraftPage
	listPage    [2]int
	get         *domain.Draft
	err         error
	approvedExp *domain.Expense
}

func sampleDraft() *domain.Draft {
	return &domain.Draft{ID: 5, Date: time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC), AmountPaise: 45050, Status: domain.DraftPending,
		Hints: domain.DraftHints{Category: "Groceries & Stuff"}, Source: "sms-bot", ExternalID: "t-1"}
}

func (f *fakeDrafts) Submit(ctx context.Context, in domain.DraftSubmission) (*domain.Draft, bool, error) {
	f.submitted = &in
	f.ctxAccount, _ = domain.AccountID(ctx)
	if f.err != nil {
		return nil, false, f.err
	}
	return sampleDraft(), !f.duplicate, nil
}
func (f *fakeDrafts) GetOwn(_ context.Context, id, key int64) (*domain.Draft, error) {
	f.ownFor = key
	if f.err != nil {
		return nil, f.err
	}
	return sampleDraft(), nil
}
func (f *fakeDrafts) List(_ context.Context, page, size int) (*domain.DraftPage, error) {
	f.listPage = [2]int{page, size}
	if f.list != nil {
		return f.list, nil
	}
	return &domain.DraftPage{Items: []domain.Draft{*sampleDraft()}, Total: 1}, f.err
}
func (f *fakeDrafts) Get(context.Context, int64) (*domain.Draft, error) {
	if f.err != nil {
		return nil, f.err
	}
	return sampleDraft(), nil
}
func (f *fakeDrafts) Update(_ context.Context, id int64, in domain.DraftEdit) (*domain.Draft, error) {
	f.updated, f.updatedID = &in, id
	if f.err != nil {
		return nil, f.err
	}
	return sampleDraft(), nil
}
func (f *fakeDrafts) Discard(_ context.Context, id int64) error { f.discarded = id; return f.err }
func (f *fakeDrafts) Approve(_ context.Context, id int64) (*domain.Expense, error) {
	f.approved = id
	if f.err != nil {
		return nil, f.err
	}
	if f.approvedExp != nil {
		return f.approvedExp, nil
	}
	return &domain.Expense{ID: 42, AmountPaise: 45050, Date: time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC),
		Category: domain.Ref{ID: 1, Name: "Food"}, Subcategory: domain.Ref{ID: 2, Name: "Groceries"}}, nil
}

func draftRouter(d *fakeDrafts, k *fakeKeys) http.Handler {
	return NewRouter(Deps{Auth: testAuth(), Expenses: &fakeExpenses{}, Categories: fakeCats{}, Pinger: failPinger{},
		Drafts: d, APIKeys: k})
}

// doKey sends a request the way another app would: Bearer key, no cookie, no CSRF header.
func doKey(h http.Handler, key, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const goodDraftBody = `{"date":"2027-01-05","amount":450.5,"category":"Food","description":"lunch","externalId":"t-1"}`

// ---- other apps: the integration routes ----

func TestIntegrationCreatesADraft(t *testing.T) {
	d, k := &fakeDrafts{}, newFakeKeys()
	rec := doKey(draftRouter(d, k), keySecret, "POST", "/api/v1/integrations/drafts", goodDraftBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	in := d.submitted
	if in == nil || in.AmountPaise != 45050 || in.Category != "Food" || in.ExternalID != "t-1" {
		t.Fatalf("submission: %+v", in)
	}
	if in.APIKeyID == nil || *in.APIKeyID != 7 {
		t.Errorf("the draft must record the key that made it: %+v", in.APIKeyID)
	}
	if in.Source != "sms-bot" {
		t.Errorf("with no source given, the key's name is the source, got %q", in.Source)
	}
	if d.ctxAccount != 1 {
		t.Errorf("the service must run in the key's account, got %d", d.ctxAccount)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["amount"] != 450.5 || body["duplicate"] != false || body["status"] != "PENDING" || body["ready"] != false {
		t.Errorf("body %v", body)
	}
	if h, _ := body["hints"].(map[string]any); h["category"] != "Groceries & Stuff" {
		t.Errorf("hints %v", body["hints"])
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("API responses must not be cached")
	}
}

func TestIntegrationExplicitSourceIsKept(t *testing.T) {
	d := &fakeDrafts{}
	doKey(draftRouter(d, newFakeKeys()), keySecret, "POST", "/api/v1/integrations/drafts",
		`{"date":"2027-01-05","amount":1,"source":"  bank-feed "}`)
	if d.submitted == nil || d.submitted.Source != "  bank-feed " { // the service trims it
		t.Errorf("source %+v", d.submitted)
	}
}

func TestIntegrationPassesTheMethodTypeAndDigits(t *testing.T) {
	d := &fakeDrafts{}
	rec := doKey(draftRouter(d, newFakeKeys()), keySecret, "POST", "/api/v1/integrations/drafts",
		`{"date":"2027-01-05","amount":5,"paymentMethodType":"CREDIT_CARD","paymentMethodLast4":"1234"}`)
	if rec.Code != 201 || d.submitted == nil || d.submitted.PaymentMethodType != "CREDIT_CARD" || d.submitted.PaymentMethodLast4 != "1234" {
		t.Errorf("status %d, submission %+v", rec.Code, d.submitted)
	}
}

func TestIntegrationRepeatIsOKNotCreated(t *testing.T) {
	d := &fakeDrafts{duplicate: true}
	rec := doKey(draftRouter(d, newFakeKeys()), keySecret, "POST", "/api/v1/integrations/drafts", goodDraftBody)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"duplicate":true`) {
		t.Errorf("status %d: %s", rec.Code, rec.Body)
	}
}

func TestIntegrationNeedsAValidKey(t *testing.T) {
	d, k := &fakeDrafts{}, newFakeKeys()
	h := draftRouter(d, k)
	cases := map[string]*httptest.ResponseRecorder{
		"no header":      doKey(h, "", "POST", "/api/v1/integrations/drafts", goodDraftBody),
		"unknown key":    doKey(h, "mb_unknown", "POST", "/api/v1/integrations/drafts", goodDraftBody),
		"read with none": doKey(h, "", "GET", "/api/v1/integrations/drafts/5", ""),
	}
	for name, rec := range cases {
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d", name, rec.Code)
		}
		if rec.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("%s: a 401 should say how to authenticate", name)
		}
	}
	if d.submitted != nil {
		t.Error("nothing may be created without a valid key")
	}

	// other schemes and shapes are refused before the key is even looked up
	before := len(k.authCalls)
	for _, hdr := range []string{"Basic bWI6a2V5", "Bearer", "Bearer   ", keySecret, "Token " + keySecret} {
		req := httptest.NewRequest("POST", "/api/v1/integrations/drafts", strings.NewReader(goodDraftBody))
		req.Header.Set("Authorization", hdr)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 401 {
			t.Errorf("Authorization %q: status %d", hdr, rec.Code)
		}
	}
	if len(k.authCalls) != before {
		t.Error("a malformed Authorization header must not reach the key lookup")
	}
}

func TestIntegrationSchemeIsCaseInsensitive(t *testing.T) {
	req := httptest.NewRequest("POST", "/api/v1/integrations/drafts", strings.NewReader(goodDraftBody))
	req.Header.Set("Authorization", "bearer "+keySecret)
	rec := httptest.NewRecorder()
	draftRouter(&fakeDrafts{}, newFakeKeys()).ServeHTTP(rec, req)
	if rec.Code != 201 {
		t.Errorf("status %d", rec.Code)
	}
}

func TestASessionIsNotAKeyAndAKeyIsNotASession(t *testing.T) {
	d, k := &fakeDrafts{}, newFakeKeys()
	h := draftRouter(d, k)

	// a signed-in browser cannot use the integration routes
	if rec := doAs(t, h, tokAdmin, "POST", "/api/v1/integrations/drafts", goodDraftBody); rec.Code != 401 {
		t.Errorf("session on the integration route: %d", rec.Code)
	}
	// and a key opens nothing else
	for _, route := range [][2]string{
		{"GET", "/api/v1/drafts"}, {"GET", "/api/v1/expenses"}, {"GET", "/api/v1/categories"},
		{"GET", "/api/v1/api-keys"}, {"GET", "/api/v1/summary"}, {"GET", "/api/v1/auth/me"},
	} {
		if rec := doKey(h, keySecret, route[0], route[1], ""); rec.Code != 401 {
			t.Errorf("a key on %s %s: %d (want 401)", route[0], route[1], rec.Code)
		}
	}
	if rec := doKey(h, keySecret, "POST", "/api/v1/drafts/5/approve", ""); rec.Code == 201 || rec.Code == 200 {
		t.Errorf("a key must not approve drafts: %d", rec.Code)
	}
	if d.approved != 0 {
		t.Error("approve ran")
	}
}

func TestIntegrationValidatesThePayload(t *testing.T) {
	h := draftRouter(&fakeDrafts{}, newFakeKeys())
	for name, body := range map[string]string{
		"no date":        `{"amount":5}`,
		"bad date":       `{"date":"05/01/2027","amount":5}`,
		"no amount":      `{"date":"2027-01-05"}`,
		"bad amount":     `{"date":"2027-01-05","amount":"abc"}`,
		"three decimals": `{"date":"2027-01-05","amount":5.123}`,
		"negative id":    `{"date":"2027-01-05","amount":5,"categoryId":-1}`,
		"not json":       `nope`,
	} {
		rec := doKey(h, keySecret, "POST", "/api/v1/integrations/drafts", body)
		if rec.Code != 400 {
			t.Errorf("%s: status %d: %s", name, rec.Code, rec.Body)
		}
	}
}

func TestIntegrationServiceErrorsPassThrough(t *testing.T) {
	ve := domain.NewValidationError()
	ve.Add("categoryId", "category does not exist")
	d := &fakeDrafts{err: ve}
	rec := doKey(draftRouter(d, newFakeKeys()), keySecret, "POST", "/api/v1/integrations/drafts", goodDraftBody)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "category does not exist") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	d.err = &domain.ConflictError{Msg: "too many drafts"}
	if rec := doKey(draftRouter(d, newFakeKeys()), keySecret, "POST", "/api/v1/integrations/drafts", goodDraftBody); rec.Code != 409 {
		t.Errorf("conflict: %d", rec.Code)
	}
}

func TestIntegrationReadsOnlyItsOwnDrafts(t *testing.T) {
	d := &fakeDrafts{}
	h := draftRouter(d, newFakeKeys())
	if rec := doKey(h, keySecret, "GET", "/api/v1/integrations/drafts/5", ""); rec.Code != 200 || d.ownFor != 7 {
		t.Errorf("status %d, asked as key %d", rec.Code, d.ownFor)
	}
	d.err = domain.ErrNotFound
	if rec := doKey(h, keySecret, "GET", "/api/v1/integrations/drafts/5", ""); rec.Code != 404 {
		t.Errorf("not found: %d", rec.Code)
	}
	if rec := doKey(h, keySecret, "GET", "/api/v1/integrations/drafts/abc", ""); rec.Code != 400 {
		t.Errorf("bad id: %d", rec.Code)
	}
}

func TestIntegrationIsRateLimited(t *testing.T) {
	h := NewRouter(Deps{Auth: testAuth(), Expenses: &fakeExpenses{}, Categories: fakeCats{}, Drafts: &fakeDrafts{},
		APIKeys: newFakeKeys(), Limits: Limits{APIPerMinute: 6}})
	for i := 0; i < 5; i++ {
		if rec := doKey(h, keySecret, "POST", "/api/v1/integrations/drafts", goodDraftBody); rec.Code != 201 {
			t.Fatalf("call %d: %d", i+1, rec.Code)
		}
	}
	if rec := doKey(h, keySecret, "POST", "/api/v1/integrations/drafts", goodDraftBody); rec.Code != 429 {
		t.Errorf("the sixth call: %d (want 429)", rec.Code)
	}
}

// ---- people: reviewing ----

func TestReviewRoutesNeedASession(t *testing.T) {
	h := draftRouter(&fakeDrafts{}, newFakeKeys())
	for _, route := range [][2]string{
		{"GET", "/api/v1/drafts"}, {"GET", "/api/v1/drafts/5"}, {"PUT", "/api/v1/drafts/5"},
		{"DELETE", "/api/v1/drafts/5"}, {"POST", "/api/v1/drafts/5/approve"},
	} {
		if rec := doAs(t, h, "", route[0], route[1], `{}`); rec.Code != 401 {
			t.Errorf("%s %s: %d", route[0], route[1], rec.Code)
		}
	}
}

func TestReviewWritesNeedTheCSRFHeader(t *testing.T) {
	d := &fakeDrafts{}
	h := draftRouter(d, newFakeKeys())
	for _, route := range [][2]string{{"PUT", "/api/v1/drafts/5"}, {"DELETE", "/api/v1/drafts/5"}, {"POST", "/api/v1/drafts/5/approve"}} {
		req := httptest.NewRequest(route[0], route[1], strings.NewReader(`{}`))
		req.AddCookie(&http.Cookie{Name: "mb_session", Value: tokUser})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Errorf("%s %s without the header: %d", route[0], route[1], rec.Code)
		}
	}
	if d.approved != 0 || d.discarded != 0 || d.updated != nil {
		t.Error("nothing may run without the header")
	}
}

func TestListDrafts(t *testing.T) {
	d := &fakeDrafts{list: &domain.DraftPage{Items: []domain.Draft{*sampleDraft()}, Total: 45}}
	rec := doAs(t, draftRouter(d, newFakeKeys()), tokUser, "GET", "/api/v1/drafts?page=2&pageSize=20", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if d.listPage != [2]int{2, 20} {
		t.Errorf("paging %v", d.listPage)
	}
	var body struct {
		Items                                  []map[string]any
		Page, PageSize, TotalItems, TotalPages int
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 1 || body.Page != 2 || body.TotalItems != 45 || body.TotalPages != 3 {
		t.Errorf("body %+v", body)
	}
	if rec := doAs(t, draftRouter(d, newFakeKeys()), tokUser, "GET", "/api/v1/drafts?page=0", ""); rec.Code != 400 {
		t.Errorf("page 0: %d", rec.Code)
	}
}

func TestEditDraftKeepsItPartial(t *testing.T) {
	d := &fakeDrafts{}
	rec := doAs(t, draftRouter(d, newFakeKeys()), tokUser, "PUT", "/api/v1/drafts/5",
		`{"date":"2027-01-06","amount":99.5,"categoryId":1,"subcategoryId":null,"paymentMethodId":null,"description":"edited"}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	in := d.updated
	if d.updatedID != 5 || in.AmountPaise != 9950 || in.CategoryID == nil || *in.CategoryID != 1 ||
		in.SubcategoryID != nil || in.PaymentMethodID != nil || in.Description != "edited" {
		t.Errorf("edit %+v (id %d)", in, d.updatedID)
	}
	if rec := doAs(t, draftRouter(d, newFakeKeys()), tokUser, "PUT", "/api/v1/drafts/5", `{"date":"x","amount":1}`); rec.Code != 400 {
		t.Errorf("bad date: %d", rec.Code)
	}
}

func TestDiscardDraft(t *testing.T) {
	d := &fakeDrafts{}
	if rec := doAs(t, draftRouter(d, newFakeKeys()), tokUser, "DELETE", "/api/v1/drafts/5", ""); rec.Code != 204 || d.discarded != 5 {
		t.Errorf("%d (discarded %d)", rec.Code, d.discarded)
	}
	d.err = domain.ErrNotFound
	if rec := doAs(t, draftRouter(d, newFakeKeys()), tokUser, "DELETE", "/api/v1/drafts/5", ""); rec.Code != 404 {
		t.Errorf("already gone: %d", rec.Code)
	}
}

func TestApproveDraftReturnsTheNewExpense(t *testing.T) {
	d := &fakeDrafts{}
	rec := doAs(t, draftRouter(d, newFakeKeys()), tokUser, "POST", "/api/v1/drafts/5/approve", "")
	if rec.Code != 201 || d.approved != 5 {
		t.Fatalf("%d %s (approved %d)", rec.Code, rec.Body, d.approved)
	}
	if !strings.Contains(rec.Body.String(), `"id":42`) || !strings.Contains(rec.Body.String(), `"amount":450.50`) {
		t.Errorf("body %s", rec.Body)
	}
}

func TestApproveSaysWhatIsMissing(t *testing.T) {
	ve := domain.NewValidationError()
	ve.Add("categoryId", "choose a category before adding this to your expenses")
	d := &fakeDrafts{err: ve}
	rec := doAs(t, draftRouter(d, newFakeKeys()), tokUser, "POST", "/api/v1/drafts/5/approve", "")
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "categoryId") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestDraftsNeedAnAccount(t *testing.T) {
	rec := doAs(t, draftRouter(&fakeDrafts{}, newFakeKeys()), tokAdminNoAcct, "GET", "/api/v1/drafts", "")
	if rec.Code != 409 {
		t.Errorf("an admin with no account chosen: %d", rec.Code)
	}
}

// ---- administrators: API keys ----

func TestOnlyAdministratorsManageKeys(t *testing.T) {
	k := newFakeKeys()
	h := draftRouter(&fakeDrafts{}, k)
	for _, route := range [][3]string{{"GET", "/api/v1/api-keys", ""}, {"POST", "/api/v1/api-keys", `{"name":"x"}`}, {"DELETE", "/api/v1/api-keys/3", ""}} {
		if rec := doAs(t, h, tokUser, route[0], route[1], route[2]); rec.Code != 403 {
			t.Errorf("participant %s %s: %d", route[0], route[1], rec.Code)
		}
		if rec := doAs(t, h, "", route[0], route[1], route[2]); rec.Code != 401 {
			t.Errorf("nobody %s %s: %d", route[0], route[1], rec.Code)
		}
	}
	if len(k.created) != 0 || k.revoked != 0 {
		t.Error("a participant changed keys")
	}
}

func TestCreateKeyShowsTheSecretOnceAndRecordsWhoMadeIt(t *testing.T) {
	k := newFakeKeys()
	h := draftRouter(&fakeDrafts{}, k)
	rec := doAs(t, h, tokAdmin, "POST", "/api/v1/api-keys", `{"name":"sms bot"}`)
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["secret"] != "mb_the-one-time-secret" || body["name"] != "sms bot" || body["prefix"] != "mb_abcde" {
		t.Errorf("body %v", body)
	}
	if k.createdBy != "admin@example.com" {
		t.Errorf("created by %q", k.createdBy)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("a response holding a secret must not be cached")
	}
}

func TestListingKeysNeverReturnsSecrets(t *testing.T) {
	k := newFakeKeys()
	now := time.Now()
	k.list = []domain.APIKey{{ID: 1, Name: "a", Prefix: "mb_aaaaa", CreatedBy: "admin@example.com", CreatedAt: now, LastUsedAt: &now},
		{ID: 2, Name: "b", Prefix: "mb_bbbbb", CreatedAt: now}}
	rec := doAs(t, draftRouter(&fakeDrafts{}, k), tokAdmin, "GET", "/api/v1/api-keys", "")
	if rec.Code != 200 {
		t.Fatalf("%d", rec.Code)
	}
	raw := strings.ToLower(rec.Body.String())
	for _, banned := range []string{"secret", "hash", keySecret} {
		if strings.Contains(raw, banned) {
			t.Errorf("the list must not contain %q: %s", banned, raw)
		}
	}
	var out []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out) != 2 || out[0]["lastUsedAt"] == nil {
		t.Errorf("list %v", out)
	}
	if _, has := out[1]["revokedAt"]; has {
		t.Errorf("a key no longer has a revoked state: %v", out[1])
	}
}

func TestCreateKeyErrorsAndRevoke(t *testing.T) {
	k := newFakeKeys()
	k.err = domain.NewValidationError()
	k.err.(*domain.ValidationError).Add("name", "name is required")
	h := draftRouter(&fakeDrafts{}, k)
	if rec := doAs(t, h, tokAdmin, "POST", "/api/v1/api-keys", `{"name":""}`); rec.Code != 400 {
		t.Errorf("validation: %d", rec.Code)
	}
	k.err = nil
	if rec := doAs(t, h, tokAdmin, "DELETE", "/api/v1/api-keys/3", ""); rec.Code != 204 || k.revoked != 3 {
		t.Errorf("revoke: %d (revoked %d)", rec.Code, k.revoked)
	}
	k.err = domain.ErrNotFound
	if rec := doAs(t, h, tokAdmin, "DELETE", "/api/v1/api-keys/9", ""); rec.Code != 404 {
		t.Errorf("unknown key: %d", rec.Code)
	}
	if rec := doAs(t, h, tokAdminNoAcct, "GET", "/api/v1/api-keys", ""); rec.Code != 409 {
		t.Errorf("no account chosen: %d", rec.Code)
	}
}

// ---- the key's participant ----

func TestCreateKeyCarriesTheParticipantAndLists(t *testing.T) {
	k := newFakeKeys()
	h := draftRouter(&fakeDrafts{}, k)
	rec := doAs(t, h, tokAdmin, "POST", "/api/v1/api-keys", `{"name":"maddy phone","participantId":2}`)
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if k.createdFor == nil || *k.createdFor != 2 {
		t.Errorf("the participant must reach the service: %v", k.createdFor)
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["participantId"] != float64(2) || body["participantName"] != "Maddy" {
		t.Errorf("response %v", body)
	}
	// a key with none says so
	rec = doAs(t, h, tokAdmin, "POST", "/api/v1/api-keys", `{"name":"shared"}`)
	body = map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if v, has := body["participantId"]; !has || v != nil || body["participantName"] != "" {
		t.Errorf("a key with no participant must show null and an empty name: %v", body)
	}
}

func TestIntegrationDraftIsPaidByTheKeysParticipant(t *testing.T) {
	d, k := &fakeDrafts{}, newFakeKeys()
	two := int64(2)
	k.valid[keySecret].ParticipantID = &two
	rec := doKey(draftRouter(d, k), keySecret, "POST", "/api/v1/integrations/drafts", goodDraftBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if d.submitted.PaidByID == nil || *d.submitted.PaidByID != 2 {
		t.Errorf("the key's participant must be the payer: %v", d.submitted.PaidByID)
	}
}

func TestIntegrationSenderNamingAPayerWins(t *testing.T) {
	two := int64(2)
	for name, body := range map[string]string{
		"by id":   `{"date":"2027-01-05","amount":10,"paidById":1}`,
		"by name": `{"date":"2027-01-05","amount":10,"paidBy":"Riju"}`,
	} {
		d, k := &fakeDrafts{}, newFakeKeys()
		k.valid[keySecret].ParticipantID = &two
		if rec := doKey(draftRouter(d, k), keySecret, "POST", "/api/v1/integrations/drafts", body); rec.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
		if name == "by id" && (d.submitted.PaidByID == nil || *d.submitted.PaidByID != 1) {
			t.Errorf("an id the sender gave must stay: %v", d.submitted.PaidByID)
		}
		if name == "by name" && (d.submitted.PaidByID != nil || d.submitted.PaidBy != "Riju") {
			t.Errorf("a name the sender gave must be left for the service to match, not replaced: %v %q", d.submitted.PaidByID, d.submitted.PaidBy)
		}
	}
}

func TestIntegrationKeyWithNoParticipantLeavesThePayerAlone(t *testing.T) {
	d, k := &fakeDrafts{}, newFakeKeys()
	doKey(draftRouter(d, k), keySecret, "POST", "/api/v1/integrations/drafts", goodDraftBody)
	if d.submitted.PaidByID != nil {
		t.Errorf("no participant on the key, none on the draft: %v", d.submitted.PaidByID)
	}
}
