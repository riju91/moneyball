package handler

import (
	"encoding/json"
	"testing"
)

func TestSummaryEndpoint(t *testing.T) {
	f := &fakeExpenses{}
	rec := do(t, newRouter(f), "GET", "/api/v1/summary?today=2026-12-26&categoryId=3&dateFrom=2026-12-01", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if f.summaryToday.Format(dateLayout) != "2026-12-26" || *f.summaryFilter.CategoryID != 3 || f.summaryFilter.DateFrom.Format(dateLayout) != "2026-12-01" {
		t.Errorf("params not passed: %v %+v", f.summaryToday, f.summaryFilter)
	}
	var resp map[string]map[string]float64
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["ytd"]["income"] != 10000 || resp["ytd"]["expense"] != 2500.5 || resp["ytd"]["investment"] != 1000 || resp["ytd"]["savings"] != 7499.5 {
		t.Errorf("ytd: %v", resp["ytd"])
	}
	if resp["month"]["savings"] != -1000 { // 5000 - 6000: negative savings
		t.Errorf("month: %v", resp["month"])
	}
	if resp["filtered"]["savings"] != -123.45 {
		t.Errorf("filtered: %v", resp["filtered"])
	}
}

func TestSummaryBadParams(t *testing.T) {
	for _, q := range []string{"today=nope", "dateFrom=bad", "categoryId=-1"} {
		if rec := do(t, newRouter(&fakeExpenses{}), "GET", "/api/v1/summary?"+q, ""); rec.Code != 400 {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
}

func TestSummaryDefaultsTodayToNow(t *testing.T) {
	f := &fakeExpenses{}
	if rec := do(t, newRouter(f), "GET", "/api/v1/summary", ""); rec.Code != 200 || f.summaryToday.IsZero() {
		t.Errorf("%d %v", rec.Code, f.summaryToday)
	}
}
