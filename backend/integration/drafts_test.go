//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// callKey sends a request the way another app would: a Bearer key, no cookie, no CSRF header.
func callKey(t *testing.T, secret, method, path string, body any) resp {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, server.URL+path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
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

// newKey has the administrator (working in account 1) create a key and returns its id and secret.
func newKey(t *testing.T, name string) (int64, string) {
	t.Helper()
	r := call(t, "POST", "/api/v1/api-keys", map[string]any{"name": name})
	if r.Status != 201 {
		t.Fatalf("create key: %d %s", r.Status, r.Raw)
	}
	return id(r.Body["id"]), r.Body["secret"].(string)
}

const draftsPath = "/api/v1/integrations/drafts"

func submitDraft(t *testing.T, secret string, body map[string]any) resp {
	t.Helper()
	return callKey(t, secret, "POST", draftsPath, body)
}

func pendingDrafts(t *testing.T, token string) []any {
	t.Helper()
	r := callAs(t, token, "GET", "/api/v1/drafts?pageSize=100", nil)
	if r.Status != 200 {
		t.Fatalf("list drafts: %d %s", r.Status, r.Raw)
	}
	return r.Body["items"].([]any)
}

func expenseCount(t *testing.T, token string) int {
	t.Helper()
	r := callAs(t, token, "GET", "/api/v1/expenses?pageSize=100", nil)
	if r.Status != 200 {
		t.Fatalf("list expenses: %d %s", r.Status, r.Raw)
	}
	return int(r.Body["totalItems"].(float64))
}

// ---- the whole journey ----

func TestDraftJourneyFromAppToExpense(t *testing.T) {
	f := seed(t)
	_, secret := newKey(t, "sms-bot")

	r := submitDraft(t, secret, map[string]any{
		"date": "2027-01-05", "amount": 450.5, "category": "food", "subcategory": "GROCERIES",
		"paymentMethod": "UPI", "paidBy": "riju", "description": "weekly shop", "externalId": "sms-1",
	})
	if r.Status != 201 {
		t.Fatalf("submit: %d %s", r.Status, r.Raw)
	}
	draftID := id(r.Body["id"])
	if r.Body["ready"] != true || r.Body["status"] != "PENDING" || r.Body["duplicate"] != false || r.Body["source"] != "sms-bot" {
		t.Errorf("draft %v", r.Body)
	}
	if refID(r.Body["category"]) != f.food || refID(r.Body["subcategory"]) != f.groceries ||
		refID(r.Body["paymentMethod"]) != pmUPI || refID(r.Body["paidBy"]) != riju {
		t.Errorf("names were not resolved: %v", r.Body)
	}
	if expenseCount(t, tokRiju) != 0 {
		t.Fatal("a draft must not be an expense yet")
	}

	// a participant sees it in the review list
	items := pendingDrafts(t, tokRiju)
	if len(items) != 1 || id(items[0].(map[string]any)["id"]) != draftID {
		t.Fatalf("review list: %v", items)
	}
	// the other app can read it back
	if g := callKey(t, secret, "GET", fmt.Sprintf("%s/%d", draftsPath, draftID), nil); g.Status != 200 || g.Body["status"] != "PENDING" {
		t.Errorf("read back: %d %s", g.Status, g.Raw)
	}

	// approve it
	a := callAs(t, tokMaddy, "POST", fmt.Sprintf("/api/v1/drafts/%d/approve", draftID), nil)
	if a.Status != 201 {
		t.Fatalf("approve: %d %s", a.Status, a.Raw)
	}
	if a.Body["amount"] != 450.5 || a.Body["date"] != "2027-01-05" || a.Body["description"] != "weekly shop" ||
		refID(a.Body["category"]) != f.food || refID(a.Body["subcategory"]) != f.groceries ||
		refID(a.Body["paymentMethod"]) != pmUPI || refID(a.Body["paidBy"]) != riju {
		t.Errorf("expense %v", a.Body)
	}
	if expenseCount(t, tokRiju) != 1 {
		t.Error("the expense must exist now")
	}
	if len(pendingDrafts(t, tokRiju)) != 0 {
		t.Error("an approved draft leaves the review list")
	}
	if g := callAs(t, tokRiju, "GET", fmt.Sprintf("/api/v1/drafts/%d", draftID), nil); g.Status != 404 {
		t.Errorf("an approved draft cannot be opened for review: %d", g.Status)
	}
	// the app can see what became of it
	g := callKey(t, secret, "GET", fmt.Sprintf("%s/%d", draftsPath, draftID), nil)
	if g.Status != 200 || g.Body["status"] != "APPROVED" || id(g.Body["expenseId"]) != id(a.Body["id"]) {
		t.Errorf("after approval: %d %s", g.Status, g.Raw)
	}
	// approving again does nothing
	if again := callAs(t, tokRiju, "POST", fmt.Sprintf("/api/v1/drafts/%d/approve", draftID), nil); again.Status != 404 {
		t.Errorf("second approval: %d", again.Status)
	}
	if expenseCount(t, tokRiju) != 1 {
		t.Error("approving twice must not add a second expense")
	}
}

func TestPaymentMethodCanBeFoundByTypeAndLastDigits(t *testing.T) {
	seed(t) // account 1 has UPI, Cash, Net Banking, an HDFC credit card ••1234 and an SBI debit card ••5678
	_, secret := newKey(t, "sms-app")
	cases := map[string]struct {
		body   map[string]any
		wantID int64
		hint   string
	}{
		"credit card by digits":       {map[string]any{"paymentMethodType": "CREDIT_CARD", "paymentMethodLast4": "1234"}, pmCredit, ""},
		"debit card by digits":        {map[string]any{"paymentMethodType": "DEBIT_CARD", "paymentMethodLast4": "5678"}, pmDebit, ""},
		"the only credit card":        {map[string]any{"paymentMethodType": "CREDIT_CARD"}, pmCredit, ""},
		"UPI":                         {map[string]any{"paymentMethodType": "UPI"}, pmUPI, ""},
		"type in lower case":          {map[string]any{"paymentMethodType": "upi"}, pmUPI, ""},
		"the wrong digits are a hint": {map[string]any{"paymentMethodType": "CREDIT_CARD", "paymentMethodLast4": "9999"}, 0, "Credit Card ••9999"},
		"no such method is a hint":    {map[string]any{"paymentMethodType": "WALLET"}, 0, "Wallet"},
		"a name that fits wins":       {map[string]any{"paymentMethod": "Cash", "paymentMethodType": "UPI"}, pmCash, ""},
	}
	n := 0
	for name, c := range cases {
		n++
		body := map[string]any{"date": "2027-01-05", "amount": 10, "externalId": fmt.Sprintf("m-%d", n)}
		for k, v := range c.body {
			body[k] = v
		}
		r := submitDraft(t, secret, body)
		if r.Status != 201 {
			t.Errorf("%s: %d %s", name, r.Status, r.Raw)
			continue
		}
		if got := refID(r.Body["paymentMethod"]); got != c.wantID {
			t.Errorf("%s: method %d, want %d (%s)", name, got, c.wantID, r.Raw)
		}
		if h, _ := r.Body["hints"].(map[string]any)["paymentMethod"].(string); h != c.hint {
			t.Errorf("%s: hint %q, want %q", name, h, c.hint)
		}
	}
	// a typo in the type is the sender's bug, not imperfect data
	for name, body := range map[string]map[string]any{
		"unknown type": {"paymentMethodType": "BITCOIN"},
		"bad digits":   {"paymentMethodType": "CREDIT_CARD", "paymentMethodLast4": "12"},
	} {
		body["date"], body["amount"] = "2027-01-05", 10
		if r := submitDraft(t, secret, body); r.Status != 400 {
			t.Errorf("%s: %d %s", name, r.Status, r.Raw)
		}
	}
	// a card in another account is never matched
	seedBravo(t)
	if r := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 10, "paymentMethodType": "UPI", "externalId": "iso"}); refID(r.Body["paymentMethod"]) != pmUPI {
		t.Errorf("isolation: %s", r.Raw)
	}
}

func TestDraftWithMissingPiecesIsFixedDuringReview(t *testing.T) {
	f := seed(t)
	_, secret := newKey(t, "bank-feed")
	r := submitDraft(t, secret, map[string]any{
		"date": "2027-01-06", "amount": 120, "category": "Groceries & Stuff", "paymentMethod": "Amex Gold", "paidBy": "Someone",
	})
	if r.Status != 201 || r.Body["ready"] != false {
		t.Fatalf("submit: %d %s", r.Status, r.Raw)
	}
	draftID := id(r.Body["id"])
	hints := r.Body["hints"].(map[string]any)
	if hints["category"] != "Groceries & Stuff" || hints["paymentMethod"] != "Amex Gold" || hints["paidBy"] != "Someone" {
		t.Errorf("hints %v", hints)
	}

	// it cannot become an expense yet, and nothing is lost by trying
	a := callAs(t, tokRiju, "POST", fmt.Sprintf("/api/v1/drafts/%d/approve", draftID), nil)
	if a.Status != 400 || !strings.Contains(string(a.Raw), "categoryId") || !strings.Contains(string(a.Raw), "subcategoryId") {
		t.Errorf("approve while incomplete: %d %s", a.Status, a.Raw)
	}
	if expenseCount(t, tokRiju) != 0 || len(pendingDrafts(t, tokRiju)) != 1 {
		t.Error("a refused approval must change nothing")
	}

	// review: choose the category, subcategory and payer; leave the payment method for later
	e := callAs(t, tokRiju, "PUT", fmt.Sprintf("/api/v1/drafts/%d", draftID), map[string]any{
		"date": "2027-01-07", "amount": 125.25, "categoryId": f.food, "subcategoryId": f.groceries, "paidById": maddy, "description": "checked"})
	if e.Status != 200 || e.Body["ready"] != true || e.Body["date"] != "2027-01-07" || e.Body["amount"] != 125.25 {
		t.Fatalf("edit: %d %s", e.Status, e.Raw)
	}
	left := e.Body["hints"].(map[string]any)
	if left["category"] != nil || left["paidBy"] != nil {
		t.Errorf("a hint is dropped once its field is chosen: %v", left)
	}
	if left["paymentMethod"] != "Amex Gold" {
		t.Errorf("a hint for a field still empty stays: %v", left)
	}

	a = callAs(t, tokRiju, "POST", fmt.Sprintf("/api/v1/drafts/%d/approve", draftID), nil)
	if a.Status != 201 || a.Body["amount"] != 125.25 || a.Body["paymentMethod"] != nil || refID(a.Body["paidBy"]) != maddy {
		t.Errorf("approve after review: %d %s", a.Status, a.Raw)
	}
}

func TestEditRejectsWhatAnExpenseWouldReject(t *testing.T) {
	f := seed(t)
	_, secret := newKey(t, "bot")
	d := submitDraft(t, secret, map[string]any{"date": "2027-01-06", "amount": 10})
	path := fmt.Sprintf("/api/v1/drafts/%d", id(d.Body["id"]))
	ok := map[string]any{"date": "2027-01-06", "amount": 10}
	cases := map[string]map[string]any{
		"amount zero":            {"date": "2027-01-06", "amount": 0},
		"no date":                {"amount": 10},
		"unknown category":       {"date": "2027-01-06", "amount": 10, "categoryId": 999},
		"subcategory alone":      {"date": "2027-01-06", "amount": 10, "subcategoryId": f.groceries},
		"subcategory of another": {"date": "2027-01-06", "amount": 10, "categoryId": f.food, "subcategoryId": f.fuel},
		"unknown payment method": {"date": "2027-01-06", "amount": 10, "paymentMethodId": 999},
		"unknown payer":          {"date": "2027-01-06", "amount": 10, "paidById": 999},
		"category of the others": {"date": "2027-01-06", "amount": 10, "categoryId": 0},
	}
	for name, body := range cases {
		if r := callAs(t, tokRiju, "PUT", path, body); r.Status != 400 {
			t.Errorf("%s: status %d %s", name, r.Status, r.Raw)
		}
	}
	if r := callAs(t, tokRiju, "PUT", path, ok); r.Status != 200 {
		t.Errorf("a valid partial draft must save: %d %s", r.Status, r.Raw)
	}
}

// ---- repeating a request ----

func TestExternalIDMakesSubmittingRepeatable(t *testing.T) {
	seed(t)
	_, secret := newKey(t, "bot")
	body := map[string]any{"date": "2027-01-05", "amount": 99, "externalId": "txn-42"}
	first := submitDraft(t, secret, body)
	if first.Status != 201 || first.Body["duplicate"] != false {
		t.Fatalf("first: %d %s", first.Status, first.Raw)
	}
	again := submitDraft(t, secret, body)
	if again.Status != 200 || again.Body["duplicate"] != true || id(again.Body["id"]) != id(first.Body["id"]) {
		t.Errorf("repeat: %d %s", again.Status, again.Raw)
	}
	if n := len(pendingDrafts(t, tokRiju)); n != 1 {
		t.Errorf("%d drafts after a repeat", n)
	}
	// with no external id there is nothing to compare: every call is a new draft
	submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 99})
	submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 99})
	if n := len(pendingDrafts(t, tokRiju)); n != 3 {
		t.Errorf("%d drafts, want 3", n)
	}
	// the same external id from another source is a different thing
	other := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 99, "externalId": "txn-42", "source": "receipts"})
	if other.Status != 201 {
		t.Errorf("other source: %d %s", other.Status, other.Raw)
	}
}

func TestADealtWithDraftDoesNotComeBack(t *testing.T) {
	f := seed(t)
	_, secret := newKey(t, "bot")
	body := map[string]any{"date": "2027-01-05", "amount": 99, "externalId": "txn-1", "categoryId": f.food, "subcategoryId": f.dining}
	d := submitDraft(t, secret, body)
	path := fmt.Sprintf("/api/v1/drafts/%d", id(d.Body["id"]))

	if r := callAs(t, tokRiju, "DELETE", path, nil); r.Status != 204 {
		t.Fatalf("discard: %d", r.Status)
	}
	if len(pendingDrafts(t, tokRiju)) != 0 {
		t.Error("a discarded draft leaves the list")
	}
	retry := submitDraft(t, secret, body) // the app retries
	if retry.Status != 200 || retry.Body["duplicate"] != true || retry.Body["status"] != "DISCARDED" {
		t.Errorf("retry after discard: %d %s", retry.Status, retry.Raw)
	}
	if len(pendingDrafts(t, tokRiju)) != 0 {
		t.Error("a retry must not bring a discarded draft back")
	}
	if r := callAs(t, tokRiju, "DELETE", path, nil); r.Status != 404 {
		t.Errorf("discarding twice: %d", r.Status)
	}
	if r := callAs(t, tokRiju, "PUT", path, map[string]any{"date": "2027-01-05", "amount": 1}); r.Status != 404 {
		t.Errorf("editing a discarded draft: %d", r.Status)
	}
	if r := callAs(t, tokRiju, "POST", path+"/approve", nil); r.Status != 404 {
		t.Errorf("approving a discarded draft: %d", r.Status)
	}

	// and the same for an approved one
	body["externalId"] = "txn-2"
	d2 := submitDraft(t, secret, body)
	callAs(t, tokRiju, "POST", fmt.Sprintf("/api/v1/drafts/%d/approve", id(d2.Body["id"])), nil)
	r2 := submitDraft(t, secret, body)
	if r2.Status != 200 || r2.Body["status"] != "APPROVED" || len(pendingDrafts(t, tokRiju)) != 0 || expenseCount(t, tokRiju) != 1 {
		t.Errorf("retry after approval: %d %s (expenses %d)", r2.Status, r2.Raw, expenseCount(t, tokRiju))
	}
}

func TestReviewedDraftsKeepNoPersonalText(t *testing.T) {
	f := seed(t)
	_, secret := newKey(t, "bot")
	mk := func(ext string) int64 {
		d := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 5, "externalId": ext, "description": "secret note",
			"categoryId": f.food, "subcategoryId": f.dining, "paymentMethod": "Unknown card", "paidBy": "Unknown person"})
		return id(d.Body["id"])
	}
	approved, discarded := mk("a"), mk("b")
	callAs(t, tokRiju, "POST", fmt.Sprintf("/api/v1/drafts/%d/approve", approved), nil)
	callAs(t, tokRiju, "DELETE", fmt.Sprintf("/api/v1/drafts/%d", discarded), nil)
	for _, draftID := range []int64{approved, discarded} {
		var desc, h1, h2, h3, h4 string
		var cat, sub, pm, payer *int64
		err := pool.QueryRow(context.Background(), `SELECT description, hint_category, hint_subcategory, hint_payment_method, hint_paid_by,
			category_id, subcategory_id, payment_method_id, paid_by_id FROM draft_expenses WHERE id=$1`, draftID).
			Scan(&desc, &h1, &h2, &h3, &h4, &cat, &sub, &pm, &payer)
		if err != nil {
			t.Fatal(err)
		}
		if desc != "" || h1 != "" || h2 != "" || h3 != "" || h4 != "" || cat != nil || sub != nil || pm != nil || payer != nil {
			t.Errorf("draft %d still holds data after review: %q %q %q %q %q %v %v %v %v", draftID, desc, h1, h2, h3, h4, cat, sub, pm, payer)
		}
	}
	// the expense itself keeps its description
	var desc string
	if err := pool.QueryRow(context.Background(), `SELECT description FROM expenses LIMIT 1`).Scan(&desc); err != nil || desc != "secret note" {
		t.Errorf("expense description %q (%v)", desc, err)
	}
}

// ---- who can see and touch what ----

func TestDraftsStayInTheirAccount(t *testing.T) {
	f := seed(t)
	seedBravo(t) // Sam's account has "Food" too, but no "Transport"
	_, alphaKey := newKey(t, "alpha-bot")
	d := submitDraft(t, alphaKey, map[string]any{"date": "2027-01-05", "amount": 77, "categoryId": f.food, "subcategoryId": f.dining})
	path := fmt.Sprintf("/api/v1/drafts/%d", id(d.Body["id"]))

	// Sam (account 2) sees none of it
	samExpenses := expenseCount(t, tokSam) // seedBravo gave Sam one
	if n := len(pendingDrafts(t, tokSam)); n != 0 {
		t.Errorf("Sam sees %d of Alpha's drafts", n)
	}
	for _, c := range []struct{ method, p string }{{"GET", path}, {"PUT", path}, {"DELETE", path}, {"POST", path + "/approve"}} {
		var body any
		if c.method == "PUT" {
			body = map[string]any{"date": "2027-01-05", "amount": 1}
		}
		if r := callAs(t, tokSam, c.method, c.p, body); r.Status != 404 {
			t.Errorf("Sam %s %s: %d (want 404)", c.method, c.p, r.Status)
		}
	}
	if len(pendingDrafts(t, tokRiju)) != 1 || expenseCount(t, tokSam) != samExpenses || expenseCount(t, tokRiju) != 0 {
		t.Error("Sam's attempts must change nothing")
	}

	// a key made in account 2 cannot read alpha's draft, nor use alpha's ids or names
	bravoAdmin := login(t, emailAdmin)
	if err := selectAccountFor(t, bravoAdmin, bravo); err != nil {
		t.Fatal(err)
	}
	mk := callAs(t, bravoAdmin, "POST", "/api/v1/api-keys", map[string]any{"name": "bravo-bot"})
	if mk.Status != 201 {
		t.Fatalf("bravo key: %d %s", mk.Status, mk.Raw)
	}
	bravoKey := mk.Body["secret"].(string)
	if r := callKey(t, bravoKey, "GET", fmt.Sprintf("%s/%d", draftsPath, id(d.Body["id"])), nil); r.Status != 404 {
		t.Errorf("another account's key reading a draft: %d", r.Status)
	}
	if r := submitDraft(t, bravoKey, map[string]any{"date": "2027-01-05", "amount": 5, "categoryId": f.food}); r.Status != 400 {
		t.Errorf("another account's category id: %d %s", r.Status, r.Raw)
	}
	if r := submitDraft(t, bravoKey, map[string]any{"date": "2027-01-05", "amount": 5, "paymentMethodId": pmUPI}); r.Status != 400 {
		t.Errorf("another account's payment method id: %d %s", r.Status, r.Raw)
	}
	if r := submitDraft(t, bravoKey, map[string]any{"date": "2027-01-05", "amount": 5, "paidById": riju}); r.Status != 400 {
		t.Errorf("another account's participant id: %d %s", r.Status, r.Raw)
	}
	named := submitDraft(t, bravoKey, map[string]any{"date": "2027-01-05", "amount": 5, "category": "Transport", "paidBy": "Riju"})
	if named.Status != 201 || named.Body["category"] != nil || named.Body["paidBy"] != nil {
		t.Errorf("names are looked up in the key's own account only: %d %s", named.Status, named.Raw)
	}
	if len(pendingDrafts(t, tokRiju)) != 1 {
		t.Error("alpha's review list must still hold only its own draft")
	}
	if n := len(pendingDrafts(t, tokSam)); n != 1 {
		t.Errorf("Sam should see bravo's one draft, got %d", n)
	}
}

func selectAccountFor(t *testing.T, token string, account int64) error {
	t.Helper()
	ctx := context.Background()
	p, err := authSvc.Authenticate(ctx, token)
	if err != nil {
		return err
	}
	return authSvc.SelectAccount(ctx, token, p, account)
}

func TestAKeyOnlySeesDraftsItCreated(t *testing.T) {
	seed(t)
	_, k1 := newKey(t, "one")
	_, k2 := newKey(t, "two")
	d := submitDraft(t, k1, map[string]any{"date": "2027-01-05", "amount": 5})
	path := fmt.Sprintf("%s/%d", draftsPath, id(d.Body["id"]))
	if r := callKey(t, k1, "GET", path, nil); r.Status != 200 {
		t.Errorf("own: %d", r.Status)
	}
	if r := callKey(t, k2, "GET", path, nil); r.Status != 404 {
		t.Errorf("another key of the same account: %d (want 404)", r.Status)
	}
	// external ids are per source, and a key is its own source by default
	a := submitDraft(t, k1, map[string]any{"date": "2027-01-05", "amount": 5, "externalId": "x"})
	b := submitDraft(t, k2, map[string]any{"date": "2027-01-05", "amount": 5, "externalId": "x"})
	if a.Status != 201 || b.Status != 201 {
		t.Errorf("same external id from two keys: %d and %d", a.Status, b.Status)
	}
}

func TestKeysAndSessionsDoNotMix(t *testing.T) {
	seed(t)
	_, secret := newKey(t, "bot")
	for _, p := range []string{"/api/v1/expenses", "/api/v1/drafts", "/api/v1/categories", "/api/v1/api-keys", "/api/v1/summary",
		"/api/v1/participants", "/api/v1/auth/me", "/api/v1/expenses/export"} {
		if r := callKey(t, secret, "GET", p, nil); r.Status != 401 {
			t.Errorf("a key on GET %s: %d (want 401)", p, r.Status)
		}
	}
	if r := callKey(t, secret, "POST", "/api/v1/expenses", map[string]any{"date": "2027-01-05", "amount": 1}); r.Status == 201 {
		t.Error("a key must not create expenses")
	}
	if expenseCount(t, tokRiju) != 0 {
		t.Error("expenses appeared")
	}
	// sessions do not open the integration route, and neither does a made-up key
	if r := callAs(t, tokAdmin, "POST", draftsPath, map[string]any{"date": "2027-01-05", "amount": 1}); r.Status != 401 {
		t.Errorf("a session on the integration route: %d", r.Status)
	}
	if r := submitDraft(t, "mb_"+strings.Repeat("A", 43), map[string]any{"date": "2027-01-05", "amount": 1}); r.Status != 401 {
		t.Errorf("a made-up key: %d", r.Status)
	}
	if r := submitDraft(t, tokAdmin, map[string]any{"date": "2027-01-05", "amount": 1}); r.Status != 401 {
		t.Errorf("a session token as a key: %d", r.Status)
	}
}

// ---- managing keys ----

func TestOnlyAdministratorsManageKeysAndTheyAreScopedToTheAccount(t *testing.T) {
	seed(t)
	for _, tok := range []string{tokRiju, tokMaddy, tokSam} {
		if r := callAs(t, tok, "POST", "/api/v1/api-keys", map[string]any{"name": "x"}); r.Status != 403 {
			t.Errorf("a participant creating a key: %d", r.Status)
		}
		if r := callAs(t, tok, "GET", "/api/v1/api-keys", nil); r.Status != 403 {
			t.Errorf("a participant listing keys: %d", r.Status)
		}
	}
	keyID, secret := newKey(t, "alpha-bot")
	// an administrator working in another account neither sees nor revokes it
	other := login(t, emailAdmin)
	if err := selectAccountFor(t, other, bravo); err != nil {
		t.Fatal(err)
	}
	if r := callAs(t, other, "GET", "/api/v1/api-keys", nil); r.Status != 200 || strings.Contains(string(r.Raw), "alpha-bot") {
		t.Errorf("bravo's key list: %d %s", r.Status, r.Raw)
	}
	if r := callAs(t, other, "DELETE", fmt.Sprintf("/api/v1/api-keys/%d", keyID), nil); r.Status != 404 {
		t.Errorf("revoking another account's key: %d (want 404)", r.Status)
	}
	if r := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 1}); r.Status != 201 {
		t.Errorf("the key must still work: %d", r.Status)
	}
}

func TestRevokingAKeyStopsItAtOnce(t *testing.T) {
	seed(t)
	keyID, secret := newKey(t, "bot")
	if r := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 1}); r.Status != 201 {
		t.Fatalf("before: %d", r.Status)
	}
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/api-keys/%d", keyID), nil); r.Status != 204 {
		t.Fatalf("revoke: %d", r.Status)
	}
	if r := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 1}); r.Status != 401 {
		t.Errorf("after revoking: %d (want 401)", r.Status)
	}
	if r := callKey(t, secret, "GET", draftsPath+"/1", nil); r.Status != 401 {
		t.Errorf("reading after revoking: %d", r.Status)
	}
	// the key is gone from the list and from the table, and revoking it again says so
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/api-keys/%d", keyID), nil); r.Status != 404 {
		t.Errorf("second revoke: %d (want 404)", r.Status)
	}
	if list := listAs(t, tokAdmin, "/api/v1/api-keys"); len(list) != 0 {
		t.Errorf("list %v", list)
	}
	var rows int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM api_keys`).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("rows left in api_keys: %d (%v)", rows, err)
	}
	// the draft made while the key worked is still there for review
	if n := len(pendingDrafts(t, tokRiju)); n != 1 {
		t.Errorf("%d drafts", n)
	}
}

// Keys revoked before keys were deleted are still in some databases: they must stay unusable, unlisted and uncounted.
func TestOldRevokedRowsStayHiddenAndDoNotCount(t *testing.T) {
	seed(t)
	_, secret := newKey(t, "old-bot")
	if _, err := pool.Exec(context.Background(), `UPDATE api_keys SET revoked_at = now()`); err != nil {
		t.Fatal(err)
	}
	if r := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 1}); r.Status != 401 {
		t.Errorf("an old revoked key: %d (want 401)", r.Status)
	}
	if list := listAs(t, tokAdmin, "/api/v1/api-keys"); len(list) != 0 {
		t.Errorf("an old revoked key is listed: %v", list)
	}
	// the limit (20) counts live keys only: an old revoked row does not take a place
	for i := 0; i < 20; i++ {
		if r := call(t, "POST", "/api/v1/api-keys", map[string]any{"name": fmt.Sprintf("bot-%d", i)}); r.Status != 201 {
			t.Fatalf("key %d: %d %s", i+1, r.Status, r.Raw)
		}
	}
	if r := call(t, "POST", "/api/v1/api-keys", map[string]any{"name": "one-too-many"}); r.Status != 409 {
		t.Errorf("the 21st live key: %d (want 409)", r.Status)
	}
}

func TestRevokingKeepsTheDraftsItSent(t *testing.T) {
	seed(t)
	keyID, secret := newKey(t, "bot")
	submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 1})
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/api-keys/%d", keyID), nil); r.Status != 204 {
		t.Fatalf("revoke: %d", r.Status)
	}
	var drafts, unlinked int
	if err := pool.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE api_key_id IS NULL) FROM draft_expenses`).Scan(&drafts, &unlinked); err != nil || drafts != 1 || unlinked != 1 {
		t.Errorf("drafts %d, unlinked %d (%v)", drafts, unlinked, err)
	}
}

func TestKeyListNeverExposesSecretsAndStoresOnlyAHash(t *testing.T) {
	seed(t)
	_, secret := newKey(t, "bot")
	submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 1}) // marks it used
	raw := call(t, "GET", "/api/v1/api-keys", nil).Raw
	if strings.Contains(string(raw), secret) || strings.Contains(strings.ToLower(string(raw)), "hash") || strings.Contains(strings.ToLower(string(raw)), "secret") {
		t.Errorf("the list leaks: %s", raw)
	}
	list := listAs(t, tokAdmin, "/api/v1/api-keys")
	k := list[0].(map[string]any)
	if k["lastUsedAt"] == nil || k["prefix"] != secret[:8] || k["createdBy"] != emailAdmin {
		t.Errorf("key %v", k)
	}
	var stored string
	if err := pool.QueryRow(context.Background(), `SELECT key_hash FROM api_keys`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == secret || strings.Contains(stored, secret[3:]) || len(stored) != 64 {
		t.Errorf("stored %q", stored)
	}
}

func TestKeyLimitPerAccount(t *testing.T) {
	seed(t)
	ids := make([]int64, 0, 20)
	for i := 0; i < 20; i++ {
		keyID, _ := newKey(t, fmt.Sprintf("k%d", i))
		ids = append(ids, keyID)
	}
	if r := call(t, "POST", "/api/v1/api-keys", map[string]any{"name": "one too many"}); r.Status != 409 {
		t.Errorf("21st key: %d %s", r.Status, r.Raw)
	}
	call(t, "DELETE", fmt.Sprintf("/api/v1/api-keys/%d", ids[0]), nil)
	if r := call(t, "POST", "/api/v1/api-keys", map[string]any{"name": "fits now"}); r.Status != 201 {
		t.Errorf("after revoking one: %d", r.Status)
	}
	if r := call(t, "POST", "/api/v1/api-keys", map[string]any{"name": "  "}); r.Status != 400 {
		t.Errorf("blank name: %d", r.Status)
	}
}

// ---- input rules ----

func TestSubmitValidation(t *testing.T) {
	seed(t)
	_, secret := newKey(t, "bot")
	call(t, "PUT", fmt.Sprintf("/api/v1/payment-methods/%d", pmNetBanking), map[string]any{"type": "NET_BANKING", "isActive": false})
	cases := map[string]map[string]any{
		"no date":            {"amount": 5},
		"bad date":           {"date": "yesterday", "amount": 5},
		"no amount":          {"date": "2027-01-05"},
		"zero amount":        {"date": "2027-01-05", "amount": 0},
		"negative amount":    {"date": "2027-01-05", "amount": -4},
		"huge amount":        {"date": "2027-01-05", "amount": 999999999},
		"long description":   {"date": "2027-01-05", "amount": 5, "description": strings.Repeat("x", 501)},
		"long external id":   {"date": "2027-01-05", "amount": 5, "externalId": strings.Repeat("x", 201)},
		"long source":        {"date": "2027-01-05", "amount": 5, "source": strings.Repeat("x", 65)},
		"unknown category":   {"date": "2027-01-05", "amount": 5, "categoryId": 999},
		"inactive method id": {"date": "2027-01-05", "amount": 5, "paymentMethodId": pmNetBanking},
	}
	for name, body := range cases {
		if r := submitDraft(t, secret, body); r.Status != 400 {
			t.Errorf("%s: %d %s", name, r.Status, r.Raw)
		}
	}
	if n := len(pendingDrafts(t, tokRiju)); n != 0 {
		t.Errorf("%d invalid drafts were stored", n)
	}
	// a name that matches only an inactive method is a hint, not an error
	r := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 5, "paymentMethod": "Net Banking"})
	if r.Status != 201 || r.Body["paymentMethod"] != nil || r.Body["hints"].(map[string]any)["paymentMethod"] != "Net Banking" {
		t.Errorf("inactive method by name: %d %s", r.Status, r.Raw)
	}
}

func TestApprovingWithAnInactivePaymentMethodAsksForAnother(t *testing.T) {
	f := seed(t)
	_, secret := newKey(t, "bot")
	d := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 5, "categoryId": f.food, "subcategoryId": f.dining, "paymentMethodId": pmCash})
	if d.Status != 201 {
		t.Fatalf("%d %s", d.Status, d.Raw)
	}
	call(t, "PUT", fmt.Sprintf("/api/v1/payment-methods/%d", pmCash), map[string]any{"type": "CASH", "isActive": false})
	a := callAs(t, tokRiju, "POST", fmt.Sprintf("/api/v1/drafts/%d/approve", id(d.Body["id"])), nil)
	if a.Status != 400 || !strings.Contains(string(a.Raw), "paymentMethodId") || expenseCount(t, tokRiju) != 0 {
		t.Errorf("%d %s", a.Status, a.Raw)
	}
}

// ---- deleting things a draft points at ----

func TestDeletingWhatADraftPointsAtIsNotBlocked(t *testing.T) {
	f := seed(t)
	_, secret := newKey(t, "bot")
	extra := call(t, "POST", "/api/v1/participants", map[string]any{"name": "Guest"})
	guest := id(extra.Body["id"])
	d := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 5, "paymentMethodId": pmCash, "paidById": guest,
		"categoryId": f.transport})
	if d.Status != 201 {
		t.Fatalf("%d %s", d.Status, d.Raw)
	}
	path := fmt.Sprintf("/api/v1/drafts/%d", id(d.Body["id"]))
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/payment-methods/%d", pmCash), nil); r.Status != 204 {
		t.Errorf("deleting a payment method a draft uses: %d %s", r.Status, r.Raw)
	}
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/participants/%d", guest), nil); r.Status != 204 {
		t.Errorf("deleting a payer a draft names: %d %s", r.Status, r.Raw)
	}
	got := callAs(t, tokRiju, "GET", path, nil)
	if got.Status != 200 || got.Body["paymentMethod"] != nil || got.Body["paidBy"] != nil || refID(got.Body["category"]) != f.transport {
		t.Errorf("the draft should lose only what was deleted: %d %s", got.Status, got.Raw)
	}
}

func TestReviewedDraftsDoNotBlockDeletingACategory(t *testing.T) {
	f := seed(t)
	_, secret := newKey(t, "bot")
	d := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 5, "categoryId": f.transport, "subcategoryId": f.fuel})
	callAs(t, tokRiju, "DELETE", fmt.Sprintf("/api/v1/drafts/%d", id(d.Body["id"])), nil) // discarded
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/subcategories/%d", f.fuel), nil); r.Status != 204 {
		t.Fatalf("subcategory: %d %s", r.Status, r.Raw)
	}
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/categories/%d", f.transport), nil); r.Status != 204 {
		t.Errorf("a discarded draft must not keep a category alive: %d %s", r.Status, r.Raw)
	}
}

func TestDeletingAnAccountRemovesItsDraftsAndKeys(t *testing.T) {
	seed(t)
	mk := call(t, "POST", "/api/v1/accounts", map[string]any{"name": "Temp"})
	if mk.Status != 201 {
		t.Fatalf("account: %d %s", mk.Status, mk.Raw)
	}
	tempID := id(mk.Body["id"])
	adm := login(t, emailAdmin)
	if err := selectAccountFor(t, adm, tempID); err != nil {
		t.Fatal(err)
	}
	k := callAs(t, adm, "POST", "/api/v1/api-keys", map[string]any{"name": "temp-bot"})
	if k.Status != 201 {
		t.Fatalf("key: %d %s", k.Status, k.Raw)
	}
	secret := k.Body["secret"].(string)
	cat := callAs(t, adm, "POST", "/api/v1/categories", map[string]any{"name": "Misc"})
	if d := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 5, "categoryId": id(cat.Body["id"]), "externalId": "e"}); d.Status != 201 {
		t.Fatalf("draft: %d %s", d.Status, d.Raw)
	}
	if r := callAs(t, adm, "DELETE", fmt.Sprintf("/api/v1/accounts/%d?confirmName=Temp", tempID), nil); r.Status != 204 {
		t.Fatalf("delete account: %d %s", r.Status, r.Raw)
	}
	for _, table := range []string{"draft_expenses", "api_keys"} {
		var n int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM `+table+` WHERE account_id=$1`, tempID).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d rows left (%v)", table, n, err)
		}
	}
	if r := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 5}); r.Status != 401 {
		t.Errorf("a deleted account's key: %d (want 401)", r.Status)
	}
}

// ---- lists, limits and races ----

func TestDraftListIsPagedNewestFirst(t *testing.T) {
	seed(t)
	_, secret := newKey(t, "bot")
	for i := 1; i <= 25; i++ {
		submitDraft(t, secret, map[string]any{"date": fmt.Sprintf("2027-01-%02d", i), "amount": i})
	}
	r := callAs(t, tokRiju, "GET", "/api/v1/drafts?page=1&pageSize=10", nil)
	items := r.Body["items"].([]any)
	if len(items) != 10 || r.Body["totalItems"].(float64) != 25 || r.Body["totalPages"].(float64) != 3 {
		t.Fatalf("page 1: %d %s", len(items), r.Raw)
	}
	if items[0].(map[string]any)["date"] != "2027-01-25" || items[9].(map[string]any)["date"] != "2027-01-16" {
		t.Errorf("order: %v … %v", items[0].(map[string]any)["date"], items[9].(map[string]any)["date"])
	}
	last := callAs(t, tokRiju, "GET", "/api/v1/drafts?page=3&pageSize=10", nil).Body["items"].([]any)
	if len(last) != 5 || last[4].(map[string]any)["date"] != "2027-01-01" {
		t.Errorf("page 3: %v", last)
	}
}

func TestPendingDraftCap(t *testing.T) {
	seed(t)
	_, secret := newKey(t, "bot")
	if _, err := pool.Exec(context.Background(), `
INSERT INTO draft_expenses (account_id, expense_date, amount_paise, source, external_id)
SELECT 1, DATE '2027-01-01', 100, 'bulk', g::text FROM generate_series(1, 1000) g`); err != nil {
		t.Fatal(err)
	}
	if r := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 5}); r.Status != 409 {
		t.Errorf("past the cap: %d %s", r.Status, r.Raw)
	}
	// another account is not affected
	if _, err := pool.Exec(context.Background(), `INSERT INTO categories (account_id, name) VALUES (2, 'X')`); err != nil {
		t.Fatal(err)
	}
	adm := login(t, emailAdmin)
	if err := selectAccountFor(t, adm, bravo); err != nil {
		t.Fatal(err)
	}
	k := callAs(t, adm, "POST", "/api/v1/api-keys", map[string]any{"name": "b"})
	if r := submitDraft(t, k.Body["secret"].(string), map[string]any{"date": "2027-01-05", "amount": 5}); r.Status != 201 {
		t.Errorf("other account: %d %s", r.Status, r.Raw)
	}
}

func TestTwoApprovalsAtOnceMakeOneExpense(t *testing.T) {
	f := seed(t)
	_, secret := newKey(t, "bot")
	d := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 5, "categoryId": f.food, "subcategoryId": f.dining})
	path := fmt.Sprintf("/api/v1/drafts/%d/approve", id(d.Body["id"]))
	var wg sync.WaitGroup
	statuses := make(chan int, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, _ := http.NewRequest("POST", server.URL+path, nil)
			req.AddCookie(&http.Cookie{Name: "mb_session", Value: tokRiju})
			req.Header.Set("X-Requested-With", "moneyball")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			res.Body.Close()
			statuses <- res.StatusCode
		}()
	}
	wg.Wait()
	close(statuses)
	created, gone := 0, 0
	for s := range statuses {
		switch s {
		case 201:
			created++
		case 404:
			gone++
		default:
			t.Errorf("unexpected status %d", s)
		}
	}
	if created != 1 || gone != 7 || expenseCount(t, tokRiju) != 1 {
		t.Errorf("created %d, refused %d, expenses %d", created, gone, expenseCount(t, tokRiju))
	}
}

func TestTwoIdenticalSubmissionsAtOnceMakeOneDraft(t *testing.T) {
	seed(t)
	_, secret := newKey(t, "bot")
	var wg sync.WaitGroup
	statuses := make(chan int, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, _ := json.Marshal(map[string]any{"date": "2027-01-05", "amount": 5, "externalId": "same"})
			req, _ := http.NewRequest("POST", server.URL+draftsPath, bytes.NewReader(b))
			req.Header.Set("Authorization", "Bearer "+secret)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			res.Body.Close()
			statuses <- res.StatusCode
		}()
	}
	wg.Wait()
	close(statuses)
	created, repeated := 0, 0
	for s := range statuses {
		switch s {
		case 201:
			created++
		case 200:
			repeated++
		default:
			t.Errorf("unexpected status %d", s)
		}
	}
	if created != 1 || repeated != 9 || len(pendingDrafts(t, tokRiju)) != 1 {
		t.Errorf("created %d, repeated %d, drafts %d", created, repeated, len(pendingDrafts(t, tokRiju)))
	}
}

func TestDraftNeedsAnAccountSelected(t *testing.T) {
	seed(t)
	noAccount := login(t, emailAdmin) // an administrator who has not picked an account
	if r := callAs(t, noAccount, "GET", "/api/v1/drafts", nil); r.Status != 409 {
		t.Errorf("drafts with no account: %d", r.Status)
	}
	if r := callAs(t, noAccount, "GET", "/api/v1/api-keys", nil); r.Status != 409 {
		t.Errorf("keys with no account: %d", r.Status)
	}
}

// ---- the reference list a sending app uses to guess ----

const referencePath = "/api/v1/integrations/reference"

func TestReferenceListsTheKeysOwnAccountOnly(t *testing.T) {
	f := seed(t)
	bravo := seedBravo(t)
	_, secret := newKey(t, "sms-app")

	r := callKey(t, secret, "GET", referencePath, nil)
	if r.Status != 200 {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	cats := r.Body["categories"].([]any)
	var food map[string]any
	for _, c := range cats {
		if c.(map[string]any)["name"] == "Food" {
			food = c.(map[string]any)
		}
	}
	if food == nil || id(food["id"]) != f.food || food["type"] != "EXPENSE" {
		t.Fatalf("Food missing or wrong: %s", r.Raw)
	}
	subs := map[string]int64{}
	for _, s := range food["subcategories"].([]any) {
		subs[s.(map[string]any)["name"].(string)] = id(s.(map[string]any)["id"])
	}
	if subs["Dining"] != f.dining || subs["Groceries"] != f.groceries {
		t.Errorf("subcategories %v", subs)
	}
	methods := map[int64]map[string]any{}
	for _, m := range r.Body["paymentMethods"].([]any) {
		methods[id(m.(map[string]any)["id"])] = m.(map[string]any)
	}
	if len(methods) != 5 || methods[pmCredit]["last4"] != "1234" || methods[pmCredit]["type"] != "CREDIT_CARD" {
		t.Errorf("payment methods %s", r.Raw)
	}

	// nothing of the other account shows: its ids, its method, its text
	if _, leaked := methods[bravo.pm]; leaked {
		t.Errorf("another account's payment method is listed")
	}
	for _, c := range cats {
		if id(c.(map[string]any)["id"]) == bravo.cat {
			t.Errorf("another account's category is listed: %s", r.Raw)
		}
	}
	// no personal detail: owner names, expiry dates, amounts, descriptions
	for _, bad := range []string{"belongsTo", "expiryDate", "Riju", "Maddy", "bravo secret", "amount"} {
		if strings.Contains(string(r.Raw), bad) {
			t.Errorf("the list exposes %q", bad)
		}
	}
}

func TestReferenceOffersOnlyActivePaymentMethodsAndFollowsChanges(t *testing.T) {
	seed(t)
	_, secret := newKey(t, "sms-app")
	call(t, "PUT", fmt.Sprintf("/api/v1/payment-methods/%d", pmCash), map[string]any{"type": "CASH", "isActive": false})
	r := callKey(t, secret, "GET", referencePath, nil)
	for _, m := range r.Body["paymentMethods"].([]any) {
		if id(m.(map[string]any)["id"]) == pmCash {
			t.Errorf("an inactive method is offered: %s", r.Raw)
		}
	}
	// a category added later shows on the next call: the list is live, never cached
	call(t, "POST", "/api/v1/categories", map[string]any{"name": "Pets", "type": "EXPENSE"})
	r = callKey(t, secret, "GET", referencePath, nil)
	found := false
	for _, c := range r.Body["categories"].([]any) {
		found = found || c.(map[string]any)["name"] == "Pets"
	}
	if !found {
		t.Errorf("a new category is missing: %s", r.Raw)
	}
}

func TestReferenceNeedsALiveKey(t *testing.T) {
	seed(t)
	keyID, secret := newKey(t, "sms-app")
	for name, tok := range map[string]string{"none": "", "made up": "mb_" + strings.Repeat("A", 43)} {
		if r := callKey(t, tok, "GET", referencePath, nil); r.Status != 401 {
			t.Errorf("%s: %d", name, r.Status)
		}
	}
	if r := callAs(t, tokAdmin, "GET", referencePath, nil); r.Status != 401 {
		t.Errorf("a session on the key route: %d", r.Status)
	}
	call(t, "DELETE", fmt.Sprintf("/api/v1/api-keys/%d", keyID), nil)
	if r := callKey(t, secret, "GET", referencePath, nil); r.Status != 401 {
		t.Errorf("a revoked key: %d", r.Status)
	}
}

// ---- the key's participant: who the drafts it sends are paid by ----

func newKeyFor(t *testing.T, name string, participant int64) (int64, string) {
	t.Helper()
	r := call(t, "POST", "/api/v1/api-keys", map[string]any{"name": name, "participantId": participant})
	if r.Status != 201 {
		t.Fatalf("create key for %d: %d %s", participant, r.Status, r.Raw)
	}
	return id(r.Body["id"]), r.Body["secret"].(string)
}

func TestKeyParticipantIsThePayerOfItsDrafts(t *testing.T) {
	f := seed(t)
	keyID, secret := newKeyFor(t, "maddy-phone", maddy)

	// the key lists its participant, by id and name
	var listed map[string]any
	for _, k := range listAs(t, tokAdmin, "/api/v1/api-keys") {
		if id(k.(map[string]any)["id"]) == keyID {
			listed = k.(map[string]any)
		}
	}
	if listed == nil || id(listed["participantId"]) != maddy || listed["participantName"] != "Maddy" {
		t.Fatalf("the list must show the participant: %v", listed)
	}

	// a draft that names no payer is paid by the key's participant
	r := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 80, "categoryId": f.food, "subcategoryId": f.dining, "externalId": "p-1"})
	if r.Status != 201 || refID(r.Body["paidBy"]) != maddy {
		t.Fatalf("paid by the key's participant: %d %s", r.Status, r.Raw)
	}
	// approving it keeps the payer
	a := callAs(t, tokRiju, "POST", fmt.Sprintf("/api/v1/drafts/%d/approve", id(r.Body["id"])), nil)
	if a.Status != 201 || refID(a.Body["paidBy"]) != maddy {
		t.Errorf("the expense must be paid by Maddy: %d %s", a.Status, a.Raw)
	}

	// a payer the sender names itself wins, by id or by name
	byID := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 81, "paidById": riju, "externalId": "p-2"})
	byName := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 82, "paidBy": "Riju", "externalId": "p-3"})
	if refID(byID.Body["paidBy"]) != riju || refID(byName.Body["paidBy"]) != riju {
		t.Errorf("a payer the sender names must win: %v %v", byID.Body["paidBy"], byName.Body["paidBy"])
	}
	// a name that matches nobody is a hint, and the key's participant does not replace it
	unknown := submitDraft(t, secret, map[string]any{"date": "2027-01-05", "amount": 83, "paidBy": "Someone", "externalId": "p-4"})
	if unknown.Body["paidBy"] != nil || unknown.Body["hints"].(map[string]any)["paidBy"] != "Someone" {
		t.Errorf("an unknown name stays a hint: %s", unknown.Raw)
	}

	// a key with no participant leaves the payer empty, as before
	_, plain := newKey(t, "shared-bot")
	p := submitDraft(t, plain, map[string]any{"date": "2027-01-05", "amount": 84, "externalId": "p-5"})
	if p.Status != 201 || p.Body["paidBy"] != nil {
		t.Errorf("no participant, no payer: %s", p.Raw)
	}
}

func TestKeyParticipantMustBelongToTheAccount(t *testing.T) {
	seed(t)
	b := seedBravo(t)
	for name, pid := range map[string]any{"another account's participant": b.payer, "unknown": 9999, "zero": 0} {
		r := call(t, "POST", "/api/v1/api-keys", map[string]any{"name": "k", "participantId": pid})
		if r.Status != 400 || !strings.Contains(string(r.Raw), "participantId") {
			t.Errorf("%s: %d %s", name, r.Status, r.Raw)
		}
	}
	if n := len(listAs(t, tokAdmin, "/api/v1/api-keys")); n != 0 {
		t.Errorf("a refused key must not be stored, %d exist", n)
	}
}

func TestAParticipantWithAKeyCannotBeRemovedUntilTheKeyIs(t *testing.T) {
	seed(t)
	tmp := call(t, "POST", "/api/v1/participants", map[string]any{"name": "Guest"})
	guest := id(tmp.Body["id"])
	keyID, _ := newKeyFor(t, "guest-phone", guest)
	r := call(t, "DELETE", fmt.Sprintf("/api/v1/participants/%d", guest), nil)
	if r.Status != 409 || !strings.Contains(string(r.Raw), "API key") {
		t.Fatalf("a participant with a key: %d %s", r.Status, r.Raw)
	}
	if call(t, "DELETE", fmt.Sprintf("/api/v1/api-keys/%d", keyID), nil).Status != 204 {
		t.Fatal("revoke")
	}
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/participants/%d", guest), nil); r.Status != 204 {
		t.Errorf("once the key is gone the participant can go: %d %s", r.Status, r.Raw)
	}
}
