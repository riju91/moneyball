//go:build integration

package integration

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

const rulesPath = "/api/v1/category-rules"

func ruleBody(words []string, cat int64, sub any, extra map[string]any) map[string]any {
	b := map[string]any{"keywords": words, "categoryId": cat, "subcategoryId": sub}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

func addRule(t *testing.T, token string, body map[string]any) int64 {
	t.Helper()
	r := callAs(t, token, "POST", rulesPath, body)
	if r.Status != 201 {
		t.Fatalf("create rule: %d %s", r.Status, r.Raw)
	}
	return id(r.Body["id"])
}

func ruleIDs(t *testing.T, token string) []int64 {
	t.Helper()
	var out []int64
	for _, v := range listAs(t, token, rulesPath) {
		out = append(out, id(v.(map[string]any)["id"]))
	}
	return out
}

func TestCategoryRuleCRUD(t *testing.T) {
	f := seed(t)
	r := callAs(t, tokRiju, "POST", rulesPath, ruleBody([]string{"  Swiggy ", "zomato", "SWIGGY"}, f.food, f.dining, map[string]any{"merchant": " Food  delivery ", "anywhere": true}))
	if r.Status != 201 {
		t.Fatalf("create: %d %s", r.Status, r.Raw)
	}
	rid := id(r.Body["id"])
	if got := fmt.Sprint(r.Body["keywords"]); got != "[Swiggy zomato]" {
		t.Errorf("keywords are trimmed and de-duplicated ignoring case: %s", got)
	}
	if r.Body["categoryName"] != "Food" || r.Body["subcategoryName"] != "Dining" || r.Body["merchant"] != "Food delivery" ||
		r.Body["anywhere"] != true || r.Body["direction"] != "SPENT" || id(r.Body["position"]) != 1 {
		t.Errorf("created: %s", r.Raw)
	}

	// read it back, as a different participant of the same account
	if g := callAs(t, tokMaddy, "GET", fmt.Sprintf("%s/%d", rulesPath, rid), nil); g.Status != 200 || g.Body["categoryName"] != "Food" {
		t.Errorf("get: %d %s", g.Status, g.Raw)
	}

	// change the category, drop the subcategory and the name
	u := callAs(t, tokMaddy, "PUT", fmt.Sprintf("%s/%d", rulesPath, rid), ruleBody([]string{"petrol"}, f.transport, nil, nil))
	if u.Status != 200 || u.Body["categoryName"] != "Transport" || u.Body["subcategoryId"] != nil || u.Body["subcategoryName"] != "" || u.Body["merchant"] != "" || u.Body["anywhere"] != false {
		t.Errorf("update: %d %s", u.Status, u.Raw)
	}
	if fmt.Sprint(u.Body["keywords"]) != "[petrol]" {
		t.Errorf("keywords after update: %v", u.Body["keywords"])
	}

	if d := callAs(t, tokRiju, "DELETE", fmt.Sprintf("%s/%d", rulesPath, rid), nil); d.Status != 204 {
		t.Errorf("delete: %d", d.Status)
	}
	if d := callAs(t, tokRiju, "DELETE", fmt.Sprintf("%s/%d", rulesPath, rid), nil); d.Status != 404 {
		t.Errorf("delete again: %d (want 404)", d.Status)
	}
	if list := listAs(t, tokRiju, rulesPath); len(list) != 0 {
		t.Errorf("list %v", list)
	}
}

func TestCategoryRuleValidation(t *testing.T) {
	f := seed(t)
	other := seedBravo(t)
	for name, c := range map[string]struct {
		body  map[string]any
		field string
	}{
		"no words":              {ruleBody([]string{" ", ""}, f.food, nil, nil), "keywords"},
		"no category":           {ruleBody([]string{"a"}, 0, nil, nil), "categoryId"},
		"unknown category":      {ruleBody([]string{"a"}, 9999, nil, nil), "categoryId"},
		"another account's cat": {ruleBody([]string{"a"}, other.cat, nil, nil), "categoryId"},
		"subcategory elsewhere": {ruleBody([]string{"a"}, f.food, f.fuel, nil), "subcategoryId"},
		"another account's sub": {ruleBody([]string{"a"}, f.food, other.sub, nil), "subcategoryId"},
		"a word over 60":        {ruleBody([]string{strings.Repeat("x", 61)}, f.food, nil, nil), "keywords"},
		"a name over 100":       {ruleBody([]string{"a"}, f.food, nil, map[string]any{"merchant": strings.Repeat("m", 101)}), "merchant"},
	} {
		r := call(t, "POST", rulesPath, c.body)
		if r.Status != 400 || errFields(r)[c.field] == nil {
			t.Errorf("%s: %d %s", name, r.Status, r.Raw)
		}
	}
	if r := call(t, "POST", rulesPath, nil); r.Status != 400 {
		t.Errorf("an empty body: %d", r.Status)
	}
	if list := listAs(t, tokAdmin, rulesPath); len(list) != 0 {
		t.Errorf("nothing invalid may be stored: %v", list)
	}
}

func TestCategoryRulesAreOrderedAndReorderable(t *testing.T) {
	f := seed(t)
	a := addRule(t, tokRiju, ruleBody([]string{"a"}, f.food, nil, nil))
	b := addRule(t, tokRiju, ruleBody([]string{"b"}, f.food, f.dining, nil))
	c := addRule(t, tokRiju, ruleBody([]string{"c"}, f.transport, f.fuel, nil))
	if got := ruleIDs(t, tokRiju); fmt.Sprint(got) != fmt.Sprint([]int64{a, b, c}) {
		t.Fatalf("a new rule goes last: %v", got)
	}
	r := callAs(t, tokMaddy, "POST", rulesPath+"/reorder", map[string]any{"ids": []int64{c, a, b}})
	if r.Status != 200 {
		t.Fatalf("reorder: %d %s", r.Status, r.Raw)
	}
	if got := ruleIDs(t, tokRiju); fmt.Sprint(got) != fmt.Sprint([]int64{c, a, b}) {
		t.Errorf("after reorder: %v", got)
	}
	// deleting the middle one leaves the order of the rest, and a new rule still goes last
	callAs(t, tokRiju, "DELETE", fmt.Sprintf("%s/%d", rulesPath, a), nil)
	d := addRule(t, tokRiju, ruleBody([]string{"d"}, f.food, nil, nil))
	if got := ruleIDs(t, tokRiju); fmt.Sprint(got) != fmt.Sprint([]int64{c, b, d}) {
		t.Errorf("after delete and add: %v", got)
	}

	// it must list every rule once: a missing, repeated, foreign or stale id changes nothing
	other := seedBravo(t)
	foreign := addRule(t, tokSam, ruleBody([]string{"x"}, other.cat, other.sub, nil))
	for name, ids := range map[string][]int64{"missing": {c, b}, "repeated": {c, c, b, d}, "foreign": {c, b, foreign}, "extra": {c, b, d, 9999}} {
		st := callAs(t, tokRiju, "POST", rulesPath+"/reorder", map[string]any{"ids": ids}).Status
		if st != 400 && st != 409 {
			t.Errorf("%s: %d (want 400 or 409)", name, st)
		}
	}
	if got := ruleIDs(t, tokRiju); fmt.Sprint(got) != fmt.Sprint([]int64{c, b, d}) {
		t.Errorf("a refused reorder changed the order: %v", got)
	}
	if got := ruleIDs(t, tokSam); fmt.Sprint(got) != fmt.Sprint([]int64{foreign}) {
		t.Errorf("the other account's order: %v", got)
	}
}

func TestCategoryRuleDirectionFollowsTheCategoryType(t *testing.T) {
	f := seed(t)
	salary := id(call(t, "POST", "/api/v1/categories", map[string]any{"name": "Salary", "type": "INCOME"}).Body["id"])
	equity := id(call(t, "POST", "/api/v1/categories", map[string]any{"name": "Equity", "type": "INVESTMENT"}).Body["id"])
	addRule(t, tokRiju, ruleBody([]string{"acme"}, salary, nil, nil))
	addRule(t, tokRiju, ruleBody([]string{"zerodha"}, equity, nil, nil))
	addRule(t, tokRiju, ruleBody([]string{"bigbasket"}, f.food, nil, nil))
	var dirs []string
	for _, v := range listAs(t, tokRiju, rulesPath) {
		dirs = append(dirs, v.(map[string]any)["direction"].(string))
	}
	if strings.Join(dirs, ",") != "RECEIVED,SPENT,SPENT" {
		t.Errorf("directions: %v", dirs)
	}
}

func TestCategoryRulesStayInTheirAccount(t *testing.T) {
	f := seed(t)
	other := seedBravo(t)
	mine := addRule(t, tokRiju, ruleBody([]string{"mine"}, f.food, nil, nil))
	theirs := addRule(t, tokSam, ruleBody([]string{"theirs"}, other.cat, other.sub, nil))
	if got := ruleIDs(t, tokRiju); fmt.Sprint(got) != fmt.Sprint([]int64{mine}) {
		t.Errorf("riju sees %v", got)
	}
	if got := ruleIDs(t, tokSam); fmt.Sprint(got) != fmt.Sprint([]int64{theirs}) {
		t.Errorf("sam sees %v", got)
	}
	p := fmt.Sprintf("%s/%d", rulesPath, theirs)
	if r := callAs(t, tokRiju, "GET", p, nil); r.Status != 404 {
		t.Errorf("reading another account's rule: %d", r.Status)
	}
	if r := callAs(t, tokRiju, "PUT", p, ruleBody([]string{"hijack"}, f.food, nil, nil)); r.Status != 404 {
		t.Errorf("editing another account's rule: %d", r.Status)
	}
	if r := callAs(t, tokRiju, "DELETE", p, nil); r.Status != 404 {
		t.Errorf("deleting another account's rule: %d", r.Status)
	}
	if got := ruleIDs(t, tokSam); len(got) != 1 {
		t.Errorf("sam's rule must survive: %v", got)
	}
	// not signed in, or signed in with no account chosen (an administrator before picking one)
	if r := callAs(t, "", "GET", rulesPath, nil); r.Status != 401 {
		t.Errorf("signed out: %d", r.Status)
	}
}

func TestDeletingACategoryDeletesItsRulesAndASubcategoryOnlyWidensThem(t *testing.T) {
	f := seed(t)
	both := addRule(t, tokRiju, ruleBody([]string{"a"}, f.food, f.dining, nil))
	other := addRule(t, tokRiju, ruleBody([]string{"b"}, f.transport, f.fuel, nil))

	// removing the subcategory keeps the rule, now filing into the category alone
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/subcategories/%d", f.dining), nil); r.Status != 204 {
		t.Fatalf("delete subcategory: %d %s", r.Status, r.Raw)
	}
	g := call(t, "GET", fmt.Sprintf("%s/%d", rulesPath, both), nil)
	if g.Status != 200 || g.Body["subcategoryId"] != nil || g.Body["subcategoryName"] != "" || g.Body["categoryName"] != "Food" {
		t.Errorf("after the subcategory went: %d %s", g.Status, g.Raw)
	}

	// removing a category (after its subcategories) takes its rules with it
	call(t, "DELETE", fmt.Sprintf("/api/v1/subcategories/%d", f.groceries), nil)
	if r := call(t, "DELETE", fmt.Sprintf("/api/v1/categories/%d", f.food), nil); r.Status != 204 {
		t.Fatalf("delete category: %d %s", r.Status, r.Raw)
	}
	if got := ruleIDs(t, tokRiju); fmt.Sprint(got) != fmt.Sprint([]int64{other}) {
		t.Errorf("rules left: %v", got)
	}
}

func TestCategoryRuleLimit(t *testing.T) {
	f := seed(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO category_rules (account_id, position, keywords, category_id)
		SELECT 1, g, ARRAY['w' || g], $1 FROM generate_series(1, 200) g`, f.food); err != nil {
		t.Fatal(err)
	}
	r := call(t, "POST", rulesPath, ruleBody([]string{"one-too-many"}, f.food, nil, nil))
	if r.Status != 409 || !strings.Contains(errMessage(r), "200") {
		t.Errorf("the 201st rule: %d %s", r.Status, r.Raw)
	}
}

func TestReferenceCarriesTheRulesByName(t *testing.T) {
	f := seed(t)
	other := seedBravo(t)
	salary := id(call(t, "POST", "/api/v1/categories", map[string]any{"name": "Salary", "type": "INCOME"}).Body["id"])
	addRule(t, tokRiju, ruleBody([]string{"swiggy", "zomato"}, f.food, f.dining, map[string]any{"merchant": "Food delivery"}))
	addRule(t, tokRiju, ruleBody([]string{"acme payroll"}, salary, nil, map[string]any{"anywhere": true}))
	addRule(t, tokSam, ruleBody([]string{"bravo only"}, other.cat, other.sub, nil))
	_, secret := newKey(t, "sms-app")

	r := callKey(t, secret, "GET", referencePath, nil)
	if r.Status != 200 {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	rules, _ := r.Body["categoryRules"].([]any)
	if len(rules) != 2 {
		t.Fatalf("rules: %s", r.Raw)
	}
	a, b := rules[0].(map[string]any), rules[1].(map[string]any)
	if fmt.Sprint(a["keywords"]) != "[swiggy zomato]" || a["category"] != "Food" || a["subcategory"] != "Dining" || a["merchant"] != "Food delivery" || a["anywhere"] != false || a["direction"] != "SPENT" {
		t.Errorf("first: %v", a)
	}
	if b["category"] != "Salary" || b["subcategory"] != "" || b["anywhere"] != true || b["direction"] != "RECEIVED" {
		t.Errorf("second: %v", b)
	}
	if strings.Contains(string(r.Raw), "bravo only") {
		t.Error("another account's rule is listed")
	}

	// the order on the wire is the order they are tried in
	ids := ruleIDs(t, tokRiju)
	callAs(t, tokRiju, "POST", rulesPath+"/reorder", map[string]any{"ids": []int64{ids[1], ids[0]}})
	r = callKey(t, secret, "GET", referencePath, nil)
	if first := r.Body["categoryRules"].([]any)[0].(map[string]any); first["category"] != "Salary" {
		t.Errorf("after reorder: %v", first)
	}

	// an account with no rules says so with an empty list
	callAs(t, tokRiju, "DELETE", fmt.Sprintf("%s/%d", rulesPath, ids[0]), nil)
	callAs(t, tokRiju, "DELETE", fmt.Sprintf("%s/%d", rulesPath, ids[1]), nil)
	r = callKey(t, secret, "GET", referencePath, nil)
	if !strings.Contains(string(r.Raw), `"categoryRules":[]`) {
		t.Errorf("no rules: %s", r.Raw)
	}
}
