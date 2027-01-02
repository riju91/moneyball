package service

import (
	"context"
	"testing"
	"time"

	"moneyball/backend/internal/domain"
)

func spendRow(cat int64, catName string, sub int64, subName string, period time.Time, paise int64) domain.PeriodSpend {
	return domain.PeriodSpend{CategoryID: cat, CategoryName: catName, CategoryColor: "#111111",
		SubcategoryID: sub, SubcategoryName: subName, Period: period, Amount: paise}
}

func newSeriesSvc(rows ...domain.PeriodSpend) (domain.ExpenseService, *fakeExpenseRepo) {
	repo := &fakeExpenseRepo{spend: rows}
	return NewExpenseService(repo, &fakeCatRepo{}, newMethods(), newPeople()), repo
}

func TestPeriodStartIsMondayForWeeksAndFirstForMonths(t *testing.T) {
	cases := []struct {
		in   time.Time
		g    domain.Granularity
		want time.Time
	}{
		{d(2026, 12, 28), domain.GranularityWeek, d(2026, 12, 28)}, // a Monday stays
		{d(2027, 1, 3), domain.GranularityWeek, d(2026, 12, 28)},   // Sunday goes back six days
		{d(2027, 1, 1), domain.GranularityWeek, d(2026, 12, 28)},   // across the year end
		{d(2026, 2, 28), domain.GranularityMonth, d(2026, 2, 1)},
		{d(2026, 12, 31), domain.GranularityMonth, d(2026, 12, 1)},
		{d(2026, 5, 9), domain.GranularityDay, d(2026, 5, 9)},
	}
	for _, c := range cases {
		if got := periodStart(c.in, c.g); !got.Equal(c.want) {
			t.Errorf("%s %s: got %s want %s", c.g, c.in.Format("2006-01-02"), got.Format("2006-01-02"), c.want.Format("2006-01-02"))
		}
	}
}

func TestSpendSeriesValidatesGranularityAndFilters(t *testing.T) {
	svc, _ := newSeriesSvc()
	if _, err := svc.SpendSeries(context.Background(), domain.ExpenseFilter{}, "hourly"); err == nil {
		t.Error("an unknown granularity must be rejected")
	}
	if _, err := svc.SpendSeries(context.Background(), domain.ExpenseFilter{CategoryType: "bogus"}, domain.GranularityDay); err == nil {
		t.Error("an invalid category type must be rejected")
	}
	from, to := d(2026, 6, 1), d(2026, 1, 1)
	if _, err := svc.SpendSeries(context.Background(), domain.ExpenseFilter{DateFrom: &from, DateTo: &to}, domain.GranularityDay); err == nil {
		t.Error("an inverted date range must be rejected")
	}
}

func TestSpendSeriesDefaultsToExpensesAndDay(t *testing.T) {
	svc, repo := newSeriesSvc()
	got, err := svc.SpendSeries(context.Background(), domain.ExpenseFilter{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.BreakdownType != domain.TypeExpense || repo.spendFilter.CategoryType != domain.TypeExpense {
		t.Errorf("want EXPENSE, got %q and %q", got.BreakdownType, repo.spendFilter.CategoryType)
	}
	if got.Granularity != domain.GranularityDay || repo.spendGranularity != domain.GranularityDay {
		t.Errorf("want day, got %q and %q", got.Granularity, repo.spendGranularity)
	}
	if len(got.Periods) != 0 || len(got.Categories) != 0 {
		t.Error("no entries and no dates must give an empty series")
	}
	svc, repo = newSeriesSvc()
	if got, _ := svc.SpendSeries(context.Background(), domain.ExpenseFilter{CategoryType: domain.TypeIncome}, domain.GranularityMonth); got.BreakdownType != domain.TypeIncome || repo.spendFilter.CategoryType != domain.TypeIncome {
		t.Error("the type filter must be kept")
	}
}

func TestSpendSeriesDenseAxisTotalsAndOrder(t *testing.T) {
	svc, _ := newSeriesSvc(
		spendRow(1, "Food", 10, "Groceries", d(2026, 12, 1), 30000),
		spendRow(1, "Food", 11, "Dining", d(2026, 12, 1), 50000),
		spendRow(1, "Food", 11, "Dining", d(2026, 12, 4), 20000),
		spendRow(2, "Travel", 20, "Flights", d(2026, 12, 3), 900000),
	)
	got, err := svc.SpendSeries(context.Background(), domain.ExpenseFilter{}, domain.GranularityDay)
	if err != nil {
		t.Fatal(err)
	}
	// no date filter: the axis runs from the first to the last period with spend, gaps included
	if len(got.Periods) != 4 || !got.Periods[0].Equal(d(2026, 12, 1)) || !got.Periods[3].Equal(d(2026, 12, 4)) || got.Truncated {
		t.Fatalf("periods %v truncated=%v", got.Periods, got.Truncated)
	}
	if len(got.Categories) != 2 || got.Categories[0].Name != "Travel" || got.Categories[1].Name != "Food" {
		t.Fatalf("categories must be largest first: %+v", got.Categories)
	}
	food := got.Categories[1]
	if food.Total != 100000 || food.Color != "#111111" {
		t.Errorf("food total/colour: %+v", food)
	}
	wantFood := []int64{80000, 0, 0, 20000}
	for i, v := range wantFood {
		if food.Series[i] != v {
			t.Errorf("food series %v want %v", food.Series, wantFood)
			break
		}
	}
	if len(food.Subcategories) != 2 || food.Subcategories[0].Name != "Dining" || food.Subcategories[0].Total != 70000 ||
		food.Subcategories[1].Name != "Groceries" || food.Subcategories[1].Series[0] != 30000 {
		t.Errorf("subcategories must be largest first with their own series: %+v", food.Subcategories)
	}
}

func TestSpendSeriesAxisFollowsTheDateFilter(t *testing.T) {
	svc, _ := newSeriesSvc(spendRow(1, "Food", 10, "Groceries", d(2026, 12, 10), 10000))
	from, to := d(2026, 12, 8), d(2026, 12, 12)
	got, err := svc.SpendSeries(context.Background(), domain.ExpenseFilter{DateFrom: &from, DateTo: &to}, domain.GranularityDay)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Periods) != 5 || !got.Periods[0].Equal(from) || !got.Periods[4].Equal(to) {
		t.Errorf("empty edge days must still be on the axis: %v", got.Periods)
	}
	if got.Categories[0].Series[2] != 10000 {
		t.Errorf("spend must land on its own day: %v", got.Categories[0].Series)
	}
}

func TestSpendSeriesWeeksAndMonthsStartOnTheirFirstDay(t *testing.T) {
	from, to := d(2027, 1, 1), d(2027, 1, 20) // a Friday to a Wednesday
	svc, _ := newSeriesSvc(spendRow(1, "Food", 10, "Groceries", d(2026, 12, 28), 10000))
	got, _ := svc.SpendSeries(context.Background(), domain.ExpenseFilter{DateFrom: &from, DateTo: &to}, domain.GranularityWeek)
	if len(got.Periods) != 4 || !got.Periods[0].Equal(d(2026, 12, 28)) || !got.Periods[3].Equal(d(2027, 1, 18)) {
		t.Errorf("weeks must be Mondays, the first reaching back before the filter: %v", got.Periods)
	}
	svc, _ = newSeriesSvc(spendRow(1, "Food", 10, "Groceries", d(2026, 11, 1), 10000))
	from, to = d(2026, 11, 15), d(2027, 1, 31)
	got, _ = svc.SpendSeries(context.Background(), domain.ExpenseFilter{DateFrom: &from, DateTo: &to}, domain.GranularityMonth)
	if len(got.Periods) != 3 || !got.Periods[0].Equal(d(2026, 11, 1)) || !got.Periods[2].Equal(d(2027, 1, 1)) {
		t.Errorf("months must start on the first: %v", got.Periods)
	}
}

func TestSpendSeriesKeepsOnlyTheLatestPeriods(t *testing.T) {
	// 100 days of data; a day series holds the latest 92, and a category seen only earlier disappears
	svc, _ := newSeriesSvc(
		spendRow(1, "Old", 5, "Gone", d(2026, 1, 1), 99900),
		spendRow(2, "Food", 10, "Groceries", d(2026, 1, 1).AddDate(0, 0, 99), 10000),
		spendRow(2, "Food", 10, "Groceries", d(2026, 1, 1).AddDate(0, 0, 50), 20000),
	)
	got, err := svc.SpendSeries(context.Background(), domain.ExpenseFilter{}, domain.GranularityDay)
	if err != nil {
		t.Fatal(err)
	}
	max := domain.MaxSeriesPeriods[domain.GranularityDay]
	if len(got.Periods) != max || !got.Truncated {
		t.Fatalf("want %d periods, truncated; got %d truncated=%v", max, len(got.Periods), got.Truncated)
	}
	if !got.Periods[max-1].Equal(d(2026, 1, 1).AddDate(0, 0, 99)) || !got.Periods[0].Equal(d(2026, 1, 1).AddDate(0, 0, 8)) {
		t.Errorf("must keep the most recent days: %s .. %s", got.Periods[0], got.Periods[max-1])
	}
	if len(got.Categories) != 1 || got.Categories[0].Name != "Food" || got.Categories[0].Total != 30000 {
		t.Errorf("only spend inside the shown periods counts: %+v", got.Categories)
	}
}

func TestSpendSeriesHugeRangeIsCheap(t *testing.T) {
	svc, _ := newSeriesSvc(spendRow(1, "Food", 10, "Groceries", d(2026, 1, 2), 100))
	from, to := d(1900, 1, 1), d(2026, 1, 3)
	got, err := svc.SpendSeries(context.Background(), domain.ExpenseFilter{DateFrom: &from, DateTo: &to}, domain.GranularityDay)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Periods) != 92 || !got.Truncated || got.Categories[0].Total != 100 {
		t.Errorf("periods %d truncated %v cats %+v", len(got.Periods), got.Truncated, got.Categories)
	}
}
