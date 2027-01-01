//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func errMessage(r resp) string {
	e, _ := r.Body["error"].(map[string]any)
	m, _ := e["message"].(string)
	return m
}

func errFields(r resp) map[string]any {
	e, _ := r.Body["error"].(map[string]any)
	f, _ := e["fields"].(map[string]any)
	return f
}

func listJSON(t *testing.T, path string) []map[string]any {
	t.Helper()
	r := call(t, "GET", path, nil)
	if r.Status != 200 {
		t.Fatalf("GET %s: %d %s", path, r.Status, r.Raw)
	}
	var raw []any
	if err := json.Unmarshal(r.Raw, &raw); err != nil {
		t.Fatalf("not a list: %s", r.Raw)
	}
	out := make([]map[string]any, len(raw))
	for i, v := range raw {
		out[i] = v.(map[string]any)
	}
	return out
}

// ---------- participants ----------

func TestParticipantCRUD(t *testing.T) {
	seed(t)
	ps := listJSON(t, "/api/v1/participants")
	if len(ps) != 2 || ps[0]["name"] != "Maddy" || ps[1]["name"] != "Riju" { // sorted by name
		t.Fatalf("seeded participants: %v", ps)
	}

	r := call(t, "POST", "/api/v1/participants", map[string]any{"name": "  Sam  "})
	if r.Status != 201 || r.Body["name"] != "Sam" {
		t.Fatalf("create: %d %s", r.Status, r.Raw)
	}
	sam := id(r.Body["id"])

	if r = call(t, "GET", fmt.Sprintf("/api/v1/participants/%d", sam), nil); r.Status != 200 || r.Body["name"] != "Sam" {
		t.Errorf("get: %d %s", r.Status, r.Raw)
	}
	if r = call(t, "PUT", fmt.Sprintf("/api/v1/participants/%d", sam), map[string]any{"name": "Samuel"}); r.Status != 200 || r.Body["name"] != "Samuel" {
		t.Errorf("update: %d %s", r.Status, r.Raw)
	}

	// validation
	for _, name := range []string{"", "   ", strings.Repeat("x", 101)} {
		if r = call(t, "POST", "/api/v1/participants", map[string]any{"name": name}); r.Status != 400 || errFields(r)["name"] == nil {
			t.Errorf("name %q: %d %s", name, r.Status, r.Raw)
		}
	}
	// duplicate names are rejected, ignoring case
	if r = call(t, "POST", "/api/v1/participants", map[string]any{"name": "riju"}); r.Status != 409 || !strings.Contains(errMessage(r), "already exists") {
		t.Errorf("duplicate create: %d %s", r.Status, r.Raw)
	}
	if r = call(t, "PUT", fmt.Sprintf("/api/v1/participants/%d", sam), map[string]any{"name": "MADDY"}); r.Status != 409 {
		t.Errorf("duplicate rename: %d %s", r.Status, r.Raw)
	}
	// renaming to itself with different case is fine
	if r = call(t, "PUT", fmt.Sprintf("/api/v1/participants/%d", sam), map[string]any{"name": "SAMUEL"}); r.Status != 200 {
		t.Errorf("recase own name: %d %s", r.Status, r.Raw)
	}

	// missing / malformed
	if r = call(t, "GET", "/api/v1/participants/9999", nil); r.Status != 404 {
		t.Errorf("get missing: %d", r.Status)
	}
	if r = call(t, "PUT", "/api/v1/participants/9999", map[string]any{"name": "Ghost"}); r.Status != 404 {
		t.Errorf("update missing: %d", r.Status)
	}
	if r = call(t, "DELETE", "/api/v1/participants/9999", nil); r.Status != 404 {
		t.Errorf("delete missing: %d", r.Status)
	}
	if r = call(t, "GET", "/api/v1/participants/abc", nil); r.Status != 400 {
		t.Errorf("bad id: %d", r.Status)
	}

	// delete
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/participants/%d", sam), nil); r.Status != 204 {
		t.Errorf("delete: %d", r.Status)
	}
	if r = call(t, "GET", fmt.Sprintf("/api/v1/participants/%d", sam), nil); r.Status != 404 {
		t.Errorf("get after delete: %d", r.Status)
	}
}

func TestParticipantDeleteBlockedWhenInUse(t *testing.T) {
	f := seed(t)
	// Riju owns the seeded credit card
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/participants/%d", riju), nil); r.Status != 409 ||
		!strings.Contains(errMessage(r), "payment methods, has paid expenses or is the payer of an API key") {
		t.Errorf("owner delete: %d %s", r.Status, r.Raw)
	}
	// a participant with no cards but a paid expense is also protected
	sam := id(call(t, "POST", "/api/v1/participants", map[string]any{"name": "Sam"}).Body["id"])
	r := call(t, "POST", "/api/v1/expenses", map[string]any{"date": "2026-01-01", "amount": 5,
		"categoryId": f.food, "subcategoryId": f.dining, "paidById": sam})
	if r.Status != 201 {
		t.Fatalf("create: %d %s", r.Status, r.Raw)
	}
	eid := id(r.Body["id"])
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/participants/%d", sam), nil); r.Status != 409 {
		t.Errorf("payer delete: %d %s", r.Status, r.Raw)
	}
	// once the expense is gone the participant can be deleted
	call(t, "DELETE", fmt.Sprintf("/api/v1/expenses/%d", eid), nil)
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/participants/%d", sam), nil); r.Status != 204 {
		t.Errorf("delete after expense removed: %d %s", r.Status, r.Raw)
	}
	// a recurring series that references the participant also blocks deletion
	sam = id(call(t, "POST", "/api/v1/participants", map[string]any{"name": "Pat"}).Body["id"])
	if s := newSeries(t, f, map[string]any{"paidById": sam}); s.Status != 201 {
		t.Fatalf("series: %d %s", s.Status, s.Raw)
	}
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/participants/%d", sam), nil); r.Status != 409 {
		t.Errorf("series payer delete: %d", r.Status)
	}
}

// ---------- payment methods ----------

func TestSeededPaymentMethods(t *testing.T) {
	seed(t)
	ms := listJSON(t, "/api/v1/payment-methods")
	if len(ms) != 5 {
		t.Fatalf("want 5 seeded methods, got %d", len(ms))
	}
	names := map[string]bool{}
	for _, m := range ms {
		names[m["name"].(string)] = true
	}
	for _, want := range []string{"UPI", "Cash", "Net Banking", "HDFC Bank Credit Card ••1234", "SBI Debit Card ••5678"} {
		if !names[want] {
			t.Errorf("missing %q in %v", want, names)
		}
	}
	cc := call(t, "GET", fmt.Sprintf("/api/v1/payment-methods/%d", pmCredit), nil)
	if cc.Status != 200 || cc.Body["type"] != "CREDIT_CARD" || cc.Body["last4"] != "1234" || cc.Body["bankName"] != "HDFC Bank" ||
		refName(cc.Body["belongsTo"]) != "Riju" || cc.Body["expiryDate"] != "2028-08-31" || cc.Body["isActive"] != true {
		t.Errorf("credit card: %d %s", cc.Status, cc.Raw)
	}
	up := call(t, "GET", fmt.Sprintf("/api/v1/payment-methods/%d", pmUPI), nil)
	if up.Body["belongsTo"] != nil || up.Body["expiryDate"] != nil || up.Body["last4"] != "" {
		t.Errorf("UPI should have no owner, expiry or digits: %s", up.Raw)
	}
}

func TestPaymentMethodCRUD(t *testing.T) {
	seed(t)
	r := call(t, "POST", "/api/v1/payment-methods", map[string]any{
		"type": "CREDIT_CARD", "bankName": " Axis Bank ", "last4": "9999", "nickname": "Travel card",
		"belongsToId": maddy, "expiryDate": "2029-01-31"})
	if r.Status != 201 {
		t.Fatalf("create: %d %s", r.Status, r.Raw)
	}
	mid := id(r.Body["id"])
	if r.Body["bankName"] != "Axis Bank" || r.Body["name"] != "Travel card ••9999" || r.Body["isActive"] != true ||
		refName(r.Body["belongsTo"]) != "Maddy" || r.Body["expiryDate"] != "2029-01-31" {
		t.Errorf("created: %s", r.Raw)
	}

	// update: reassign owner, drop expiry and nickname, deactivate
	r = call(t, "PUT", fmt.Sprintf("/api/v1/payment-methods/%d", mid), map[string]any{
		"type": "DEBIT_CARD", "bankName": "Axis Bank", "last4": "8888", "belongsToId": riju, "isActive": false})
	if r.Status != 200 || r.Body["type"] != "DEBIT_CARD" || r.Body["last4"] != "8888" || refName(r.Body["belongsTo"]) != "Riju" ||
		r.Body["expiryDate"] != nil || r.Body["nickname"] != "" || r.Body["isActive"] != false || r.Body["name"] != "Axis Bank Debit Card ••8888" {
		t.Errorf("updated: %d %s", r.Status, r.Raw)
	}

	// active filter hides it
	if n := len(listJSON(t, "/api/v1/payment-methods?active=true")); n != 5 {
		t.Errorf("active list should have the 5 seeded methods, got %d", n)
	}
	if n := len(listJSON(t, "/api/v1/payment-methods")); n != 6 {
		t.Errorf("full list should have 6, got %d", n)
	}

	// shared method without owner
	r = call(t, "POST", "/api/v1/payment-methods", map[string]any{"type": "WALLET", "nickname": "Paytm"})
	if r.Status != 201 || r.Body["belongsTo"] != nil || r.Body["name"] != "Paytm" {
		t.Errorf("wallet: %d %s", r.Status, r.Raw)
	}

	// missing / malformed
	if r = call(t, "GET", "/api/v1/payment-methods/9999", nil); r.Status != 404 {
		t.Errorf("get missing: %d", r.Status)
	}
	if r = call(t, "PUT", "/api/v1/payment-methods/9999", map[string]any{"type": "UPI"}); r.Status != 404 {
		t.Errorf("update missing: %d", r.Status)
	}
	if r = call(t, "DELETE", "/api/v1/payment-methods/9999", nil); r.Status != 404 {
		t.Errorf("delete missing: %d", r.Status)
	}

	// delete the unused one
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/payment-methods/%d", mid), nil); r.Status != 204 {
		t.Errorf("delete: %d", r.Status)
	}
	if r = call(t, "GET", fmt.Sprintf("/api/v1/payment-methods/%d", mid), nil); r.Status != 404 {
		t.Errorf("get after delete: %d", r.Status)
	}
}

func TestPaymentMethodValidation(t *testing.T) {
	seed(t)
	card := func() map[string]any {
		return map[string]any{"type": "CREDIT_CARD", "bankName": "HDFC", "last4": "1234"}
	}
	tests := []struct {
		name  string
		mod   func(map[string]any)
		field string
	}{
		{"missing type", func(m map[string]any) { delete(m, "type") }, "type"},
		{"unknown type", func(m map[string]any) { m["type"] = "CHEQUE" }, "type"},
		{"card without bank", func(m map[string]any) { delete(m, "bankName") }, "bankName"},
		{"last4 too short", func(m map[string]any) { m["last4"] = "123" }, "last4"},
		{"last4 not digits", func(m map[string]any) { m["last4"] = "12ab" }, "last4"},
		{"last4 on UPI", func(m map[string]any) { m["type"] = "UPI" }, "last4"},
		{"unknown owner", func(m map[string]any) { m["belongsToId"] = 9999 }, "belongsToId"},
		{"bad expiry format", func(m map[string]any) { m["expiryDate"] = "12/28" }, "expiryDate"},
		{"expiry absurdly far", func(m map[string]any) { m["expiryDate"] = "2999-01-01" }, "expiryDate"},
		{"nickname too long", func(m map[string]any) { m["nickname"] = strings.Repeat("n", 101) }, "nickname"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := card()
			tc.mod(m)
			for _, req := range []struct{ method, path string }{
				{"POST", "/api/v1/payment-methods"},
				{"PUT", fmt.Sprintf("/api/v1/payment-methods/%d", pmCredit)},
			} {
				r := call(t, req.method, req.path, m)
				if r.Status != 400 || errFields(r)[tc.field] == nil {
					t.Errorf("%s: status %d, want error on %q: %s", req.method, r.Status, tc.field, r.Raw)
				}
			}
		})
	}
	if r := call(t, "POST", "/api/v1/payment-methods", map[string]any{"type": "UPI"}); r.Status != 201 {
		t.Errorf("a bare UPI method is valid: %d %s", r.Status, r.Raw)
	}
}

func TestCardLast4IsOptional(t *testing.T) {
	seed(t)
	// created without digits (missing, empty and blank all count as "not set")
	for i, body := range []map[string]any{
		{"type": "CREDIT_CARD", "bankName": "Amex"},
		{"type": "CREDIT_CARD", "bankName": "Amex", "last4": ""},
		{"type": "CREDIT_CARD", "bankName": "Amex", "last4": "   "},
	} {
		r := call(t, "POST", "/api/v1/payment-methods", body)
		if r.Status != 201 || r.Body["last4"] != "" || r.Body["name"] != "Amex Credit Card" {
			t.Fatalf("case %d: card without last4: %d %s", i, r.Status, r.Raw)
		}
	}
	// the card is usable on an expense and shown without the "••" part
	x := seed(t)
	cid := id(call(t, "POST", "/api/v1/payment-methods", map[string]any{"type": "DEBIT_CARD", "bankName": "SBI", "nickname": "Daily"}).Body["id"])
	r := call(t, "POST", "/api/v1/expenses", map[string]any{"date": "2026-03-01", "amount": 10, "categoryId": x.food, "subcategoryId": x.dining, "paymentMethodId": cid})
	if r.Status != 201 || refName(r.Body["paymentMethod"]) != "Daily" {
		t.Errorf("expense with a digits-less card: %d %s", r.Status, r.Raw)
	}
	// digits can be added later and removed again
	up := call(t, "PUT", fmt.Sprintf("/api/v1/payment-methods/%d", cid), map[string]any{"type": "DEBIT_CARD", "bankName": "SBI", "last4": "4321"})
	if up.Status != 200 || up.Body["last4"] != "4321" || up.Body["name"] != "SBI Debit Card ••4321" {
		t.Errorf("add digits: %d %s", up.Status, up.Raw)
	}
	down := call(t, "PUT", fmt.Sprintf("/api/v1/payment-methods/%d", cid), map[string]any{"type": "DEBIT_CARD", "bankName": "SBI"})
	if down.Status != 200 || down.Body["last4"] != "" || down.Body["name"] != "SBI Debit Card" {
		t.Errorf("remove digits: %d %s", down.Status, down.Raw)
	}
	// when given they must still be exactly four digits, and only cards take them
	for _, l4 := range []string{"1", "12345", "12a4"} {
		if r := call(t, "POST", "/api/v1/payment-methods", map[string]any{"type": "CREDIT_CARD", "bankName": "Amex", "last4": l4}); r.Status != 400 || errFields(r)["last4"] == nil {
			t.Errorf("last4 %q: %d", l4, r.Status)
		}
	}
	if r := call(t, "POST", "/api/v1/payment-methods", map[string]any{"type": "NET_BANKING", "last4": "1234"}); r.Status != 400 {
		t.Errorf("last4 on net banking: %d", r.Status)
	}
}

func TestPaymentMethodDeleteBlockedWhenInUse(t *testing.T) {
	f := seed(t)
	r := call(t, "POST", "/api/v1/expenses", map[string]any{"date": "2026-01-01", "amount": 5,
		"categoryId": f.food, "subcategoryId": f.dining, "paymentMethodId": pmDebit})
	eid := id(r.Body["id"])
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/payment-methods/%d", pmDebit), nil); r.Status != 409 ||
		!strings.Contains(errMessage(r), "inactive") {
		t.Errorf("used method delete: %d %s", r.Status, r.Raw)
	}
	call(t, "DELETE", fmt.Sprintf("/api/v1/expenses/%d", eid), nil)
	// a series that uses it blocks deletion too
	s := newSeries(t, f, map[string]any{"paymentMethodId": pmNetBanking})
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/payment-methods/%d", pmNetBanking), nil); r.Status != 409 {
		t.Errorf("series method delete: %d", r.Status)
	}
	call(t, "DELETE", fmt.Sprintf("/api/v1/recurring-expenses/%d", id(s.Body["id"])), nil)
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/payment-methods/%d", pmNetBanking), nil); r.Status != 204 {
		t.Errorf("delete once unused: %d %s", r.Status, r.Raw)
	}
	if r = call(t, "DELETE", fmt.Sprintf("/api/v1/payment-methods/%d", pmDebit), nil); r.Status != 204 {
		t.Errorf("delete once expense removed: %d %s", r.Status, r.Raw)
	}
}

func TestInactivePaymentMethodRules(t *testing.T) {
	f := seed(t)
	body := func(pm int) map[string]any {
		return map[string]any{"date": "2026-01-01", "amount": 5, "categoryId": f.food, "subcategoryId": f.dining, "paymentMethodId": pm}
	}
	r := call(t, "POST", "/api/v1/expenses", body(pmCredit))
	withCard := id(r.Body["id"])
	other := id(call(t, "POST", "/api/v1/expenses", body(pmUPI)).Body["id"])
	series := newSeries(t, f, map[string]any{"paymentMethodId": pmCredit})
	rid := id(series.Body["id"])

	deactivate := func(mid int, typ string, extra map[string]any) {
		m := map[string]any{"type": typ, "isActive": false}
		for k, v := range extra {
			m[k] = v
		}
		if r := call(t, "PUT", fmt.Sprintf("/api/v1/payment-methods/%d", mid), m); r.Status != 200 {
			t.Fatalf("deactivate: %d %s", r.Status, r.Raw)
		}
	}
	deactivate(pmCredit, "CREDIT_CARD", map[string]any{"bankName": "HDFC Bank", "last4": "1234"})

	// new entries cannot pick an inactive method
	if r = call(t, "POST", "/api/v1/expenses", body(pmCredit)); r.Status != 400 || errFields(r)["paymentMethodId"] == nil {
		t.Errorf("create with inactive method: %d %s", r.Status, r.Raw)
	}
	if r = call(t, "PUT", fmt.Sprintf("/api/v1/expenses/%d", other), body(pmCredit)); r.Status != 400 {
		t.Errorf("switch to inactive method: %d %s", r.Status, r.Raw)
	}
	if r = newSeries(t, f, map[string]any{"paymentMethodId": pmCredit}); r.Status != 400 {
		t.Errorf("new series with inactive method: %d %s", r.Status, r.Raw)
	}
	// ...but entries that already use it can still be edited without changing it
	upd := body(pmCredit)
	upd["amount"] = 77
	if r = call(t, "PUT", fmt.Sprintf("/api/v1/expenses/%d", withCard), upd); r.Status != 200 || r.Body["amount"].(float64) != 77 {
		t.Errorf("edit keeping inactive method: %d %s", r.Status, r.Raw)
	}
	if r = putSeries(t, rid, f, map[string]any{"paymentMethodId": pmCredit, "amount": 300}); r.Status != 200 {
		t.Errorf("bulk edit keeping inactive method: %d %s", r.Status, r.Raw)
	}
	// they are still listed with the method, and it can be reactivated
	if r = call(t, "GET", fmt.Sprintf("/api/v1/expenses/%d", withCard), nil); refID(r.Body["paymentMethod"]) != pmCredit {
		t.Errorf("method lost: %s", r.Raw)
	}
	if r = call(t, "PUT", fmt.Sprintf("/api/v1/payment-methods/%d", pmCredit), map[string]any{
		"type": "CREDIT_CARD", "bankName": "HDFC Bank", "last4": "1234", "isActive": true}); r.Status != 200 {
		t.Fatalf("reactivate: %d", r.Status)
	}
	if r = call(t, "POST", "/api/v1/expenses", body(pmCredit)); r.Status != 201 {
		t.Errorf("create after reactivation: %d %s", r.Status, r.Raw)
	}
}

func TestListAndSummaryFilterByPayerAndMethod(t *testing.T) {
	f := seed(t)
	add := func(date string, amount float64, pm, payer any) {
		body := map[string]any{"date": date, "amount": amount, "categoryId": f.food, "subcategoryId": f.dining}
		if pm != nil {
			body["paymentMethodId"] = pm
		}
		if payer != nil {
			body["paidById"] = payer
		}
		if r := call(t, "POST", "/api/v1/expenses", body); r.Status != 201 {
			t.Fatalf("create: %d %s", r.Status, r.Raw)
		}
	}
	add("2026-05-01", 100, pmCredit, riju)
	add("2026-05-02", 200, pmCredit, maddy)
	add("2026-05-03", 400, pmUPI, maddy)
	add("2026-05-04", 800, nil, nil)

	list := func(q string) map[string]any {
		r := call(t, "GET", "/api/v1/expenses?"+q, nil)
		if r.Status != 200 {
			t.Fatalf("%s: %d %s", q, r.Status, r.Raw)
		}
		return r.Body
	}
	cases := []struct {
		q     string
		count float64
		total float64
	}{
		{fmt.Sprintf("paidById=%d", maddy), 2, 600},
		{fmt.Sprintf("paidById=%d", riju), 1, 100},
		{fmt.Sprintf("paymentMethodId=%d", pmCredit), 2, 300},
		{fmt.Sprintf("paymentMethodId=%d&paidById=%d", pmCredit, maddy), 1, 200},
		{"paymentMethodId=none", 1, 800},
		{fmt.Sprintf("paymentMethodId=%d", pmDebit), 0, 0},
	}
	for _, c := range cases {
		b := list(c.q)
		if b["totalItems"].(float64) != c.count || b["totalAmount"].(float64) != c.total {
			t.Errorf("%s: got %v items / %v, want %v / %v", c.q, b["totalItems"], b["totalAmount"], c.count, c.total)
		}
	}
	// list rows carry the nested refs
	b := list(fmt.Sprintf("paidById=%d&sort=date_asc&pageSize=1", maddy))
	row := b["items"].([]any)[0].(map[string]any)
	if refName(row["paidBy"]) != "Maddy" || refName(row["paymentMethod"]) != "HDFC Bank Credit Card ••1234" ||
		row["paymentMethod"].(map[string]any)["type"] != "CREDIT_CARD" {
		t.Errorf("row refs: %v", row)
	}

	// the summary's filtered scope honours the same filters
	s := summary(t, fmt.Sprintf("today=2026-05-31&paidById=%d", maddy))
	if s["filtered"]["expense"] != 600 || s["ytd"]["expense"] != 1500 {
		t.Errorf("summary by payer: filtered=%v ytd=%v", s["filtered"], s["ytd"])
	}
	s = summary(t, fmt.Sprintf("today=2026-05-31&paymentMethodId=%d", pmUPI))
	if s["filtered"]["expense"] != 400 {
		t.Errorf("summary by method: %v", s["filtered"])
	}
	s = summary(t, "today=2026-05-31&paymentMethodId=none")
	if s["filtered"]["expense"] != 800 {
		t.Errorf("summary by no method: %v", s["filtered"])
	}
}

func TestRecurringSeriesCarriesPayerAndMethodToEntries(t *testing.T) {
	f := seed(t)
	s := newSeries(t, f, map[string]any{"paymentMethodId": pmDebit, "paidById": maddy})
	rid := id(s.Body["id"])
	for _, e := range s.Body["expenses"].([]any) {
		m := e.(map[string]any)
		if refID(m["paymentMethod"]) != pmDebit || refID(m["paidBy"]) != maddy {
			t.Fatalf("entry refs: %v", m)
		}
	}
	// extending the series gives new entries the updated payer and method
	r := putSeries(t, rid, f, map[string]any{"occurrences": 6, "paymentMethodId": pmUPI, "paidById": riju})
	if r.Status != 200 || len(dates(r)) != 6 {
		t.Fatalf("extend: %d %s", r.Status, r.Raw)
	}
	for _, e := range r.Body["expenses"].([]any) {
		m := e.(map[string]any)
		if refID(m["paymentMethod"]) != pmUPI || refID(m["paidBy"]) != riju {
			t.Fatalf("entry refs after bulk edit: %v", m)
		}
	}
	// clearing both
	r = putSeries(t, rid, f, map[string]any{"paymentMethodId": nil, "paidById": nil})
	if r.Status != 200 || r.Body["paymentMethod"] != nil || r.Body["paidBy"] != nil {
		t.Errorf("clear: %d %s", r.Status, r.Raw)
	}
}
