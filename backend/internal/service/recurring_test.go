package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"moneyball/backend/internal/domain"
)

func d(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }

type fakeRecurringRepo struct {
	dates   []time.Time
	created *domain.RecurringInput
	updated *domain.RecurringUpdate
	plan    *domain.ResizePlan
	current *domain.RecurringExpense // returned by Get
	err     error
}

func (f *fakeRecurringRepo) Create(_ context.Context, in domain.RecurringInput, dates []time.Time) (*domain.RecurringExpense, error) {
	f.created, f.dates = &in, dates
	return &domain.RecurringExpense{ID: 1}, f.err
}
func (f *fakeRecurringRepo) Get(context.Context, int64) (*domain.RecurringExpense, error) {
	if f.current == nil {
		return nil, domain.ErrNotFound
	}
	return f.current, nil
}
func (f *fakeRecurringRepo) Update(_ context.Context, id int64, u domain.RecurringUpdate, p domain.ResizePlan) (*domain.RecurringExpense, error) {
	f.updated, f.plan = &u, &p
	return &domain.RecurringExpense{ID: id}, f.err
}
func (f *fakeRecurringRepo) Delete(context.Context, int64) error { return f.err }

func recurringInput(freq string, n int) domain.RecurringInput {
	return domain.RecurringInput{ExpenseInput: validInput(), Frequency: freq, Occurrences: &n}
}

func withEnd(freq string, end time.Time) domain.RecurringInput {
	return domain.RecurringInput{ExpenseInput: validInput(), Frequency: freq, EndDate: &end}
}

// validInput starts on 2026-01-02.

func TestRecurringCreateByOccurrences(t *testing.T) {
	tests := []struct {
		name      string
		in        domain.RecurringInput
		belongs   bool
		wantField string
	}{
		{"weekly 2", recurringInput("WEEKLY", 2), true, ""},
		{"monthly 52 (max)", recurringInput("MONTHLY", 52), true, ""},
		{"53 rejected", recurringInput("MONTHLY", 53), true, "occurrences"},
		{"1 rejected", recurringInput("WEEKLY", 1), true, "occurrences"},
		{"0 rejected", recurringInput("WEEKLY", 0), true, "occurrences"},
		{"negative rejected", recurringInput("WEEKLY", -3), true, "occurrences"},
		{"bad frequency", recurringInput("DAILY", 5), true, "frequency"},
		{"empty frequency", recurringInput("", 5), true, "frequency"},
		{"bad subcategory", recurringInput("WEEKLY", 5), false, "subcategoryId"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRecurringRepo{}
			svc := NewRecurringService(repo, &fakeCatRepo{belongs: tc.belongs}, newMethods(), newPeople())
			_, err := svc.Create(context.Background(), tc.in)
			if tc.wantField == "" {
				if err != nil {
					t.Fatal(err)
				}
				if len(repo.dates) != *tc.in.Occurrences {
					t.Errorf("repo got %d dates, want %d", len(repo.dates), *tc.in.Occurrences)
				}
				return
			}
			if _, ok := fields(t, err)[tc.wantField]; !ok {
				t.Fatalf("expected %q error, got %v", tc.wantField, err)
			}
			if repo.created != nil {
				t.Error("repo must not be called when invalid")
			}
		})
	}
}

func TestRecurringCreateByEndDate(t *testing.T) {
	// start 2026-01-02
	ok := []struct {
		name string
		in   domain.RecurringInput
		want int
	}{
		{"monthly to June", withEnd("MONTHLY", d(2026, 6, 2)), 6},
		{"monthly day before 6th", withEnd("MONTHLY", d(2026, 6, 1)), 5},
		{"weekly 4 weeks", withEnd("WEEKLY", d(2026, 1, 30)), 5},
		{"exactly two entries", withEnd("WEEKLY", d(2026, 1, 9)), 2},
		{"monthly exactly 2 years", withEnd("MONTHLY", d(2028, 1, 2)), 25},
		{"weekly 52 entries", withEnd("WEEKLY", d(2026, 1, 2).AddDate(0, 0, 7*51)), 52},
	}
	for _, tc := range ok {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRecurringRepo{}
			_, err := NewRecurringService(repo, &fakeCatRepo{belongs: true}, newMethods(), newPeople()).Create(context.Background(), tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if len(repo.dates) != tc.want {
				t.Errorf("got %d entries want %d", len(repo.dates), tc.want)
			}
			if last := repo.dates[len(repo.dates)-1]; last.After(*tc.in.EndDate) {
				t.Errorf("last date %v is after end %v", last, tc.in.EndDate)
			}
		})
	}

	bad := []struct {
		name      string
		in        domain.RecurringInput
		wantField string
	}{
		{"more than 2 years", withEnd("MONTHLY", d(2028, 1, 3)), "endDate"},
		{"far future", withEnd("MONTHLY", d(2035, 1, 1)), "endDate"},
		{"before start", withEnd("MONTHLY", d(2025, 12, 1)), "endDate"},
		{"equal to start (only 1 entry)", withEnd("MONTHLY", d(2026, 1, 2)), "endDate"},
		{"before second occurrence", withEnd("MONTHLY", d(2026, 2, 1)), "endDate"},
		{"weekly would exceed 52", withEnd("WEEKLY", d(2026, 1, 2).AddDate(0, 0, 7*52)), "endDate"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRecurringRepo{}
			_, err := NewRecurringService(repo, &fakeCatRepo{belongs: true}, newMethods(), newPeople()).Create(context.Background(), tc.in)
			if _, ok := fields(t, err)[tc.wantField]; !ok {
				t.Fatalf("expected %q error, got %v", tc.wantField, err)
			}
			if repo.created != nil {
				t.Error("repo must not be called")
			}
		})
	}
}

func TestRecurringCreateNeedsExactlyOneOfEndOrCount(t *testing.T) {
	svc := NewRecurringService(&fakeRecurringRepo{}, &fakeCatRepo{belongs: true}, newMethods(), newPeople())
	both := recurringInput("WEEKLY", 5)
	end := d(2026, 3, 1)
	both.EndDate = &end
	if _, ok := fields(t, func() error { _, err := svc.Create(context.Background(), both); return err }())["endDate"]; !ok {
		t.Error("both supplied should fail")
	}
	neither := domain.RecurringInput{ExpenseInput: validInput(), Frequency: "WEEKLY"}
	if _, ok := fields(t, func() error { _, err := svc.Create(context.Background(), neither); return err }())["occurrences"]; !ok {
		t.Error("neither supplied should fail")
	}
}

func TestRecurringCreateReportsAllErrorsTogether(t *testing.T) {
	in := recurringInput("DAILY", 99)
	in.AmountPaise = 0
	svc := NewRecurringService(&fakeRecurringRepo{}, &fakeCatRepo{belongs: true}, newMethods(), newPeople())
	_, err := svc.Create(context.Background(), in)
	f := fields(t, err)
	for _, k := range []string{"amount", "frequency", "occurrences"} {
		if _, ok := f[k]; !ok {
			t.Errorf("missing %q in %v", k, f)
		}
	}
}

func currentSeries(freq string, n int) *domain.RecurringExpense {
	return &domain.RecurringExpense{ID: 3, Frequency: freq, StartDate: d(2026, 1, 31), Occurrences: n}
}

func baseUpdate() domain.RecurringUpdate {
	return domain.RecurringUpdate{AmountPaise: 500, CategoryID: 1, SubcategoryID: 2}
}

func TestRecurringBulkUpdate(t *testing.T) {
	repo := &fakeRecurringRepo{}
	svc := NewRecurringService(repo, &fakeCatRepo{belongs: true}, newMethods(), newPeople())
	u := baseUpdate()
	if _, err := svc.Update(context.Background(), 3, u); err != nil {
		t.Fatal(err)
	}
	if repo.plan.Occurrences != 0 || repo.plan.AddDates != nil || repo.plan.DeleteAfter != nil {
		t.Errorf("no resize expected: %+v", repo.plan)
	}
	u.AmountPaise = 0
	fields(t, func() error { _, err := svc.Update(context.Background(), 3, u); return err }())
	repo.err = domain.ErrNotFound
	u.AmountPaise = 1
	if _, err := svc.Update(context.Background(), 3, u); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

func TestRecurringUpdateIncreasesCount(t *testing.T) {
	repo := &fakeRecurringRepo{current: currentSeries("MONTHLY", 3)}
	svc := NewRecurringService(repo, &fakeCatRepo{belongs: true}, newMethods(), newPeople())
	u := baseUpdate()
	n := 6
	u.Occurrences = &n
	if _, err := svc.Update(context.Background(), 3, u); err != nil {
		t.Fatal(err)
	}
	p := repo.plan
	if p.Occurrences != 6 || p.DeleteAfter != nil || len(p.AddDates) != 3 {
		t.Fatalf("plan: %+v", p)
	}
	// start 31 Jan: existing 31 Jan, 28 Feb, 31 Mar; added 30 Apr, 31 May, 30 Jun
	want := []time.Time{d(2026, 4, 30), d(2026, 5, 31), d(2026, 6, 30)}
	for i := range want {
		if !p.AddDates[i].Equal(want[i]) {
			t.Errorf("AddDates[%d] = %v want %v", i, p.AddDates[i], want[i])
		}
	}
}

func TestRecurringUpdateDecreasesCount(t *testing.T) {
	repo := &fakeRecurringRepo{current: currentSeries("WEEKLY", 10)}
	svc := NewRecurringService(repo, &fakeCatRepo{belongs: true}, newMethods(), newPeople())
	u := baseUpdate()
	n := 4
	u.Occurrences = &n
	if _, err := svc.Update(context.Background(), 3, u); err != nil {
		t.Fatal(err)
	}
	// start 2026-01-31 weekly: 4th entry is 2026-02-21
	if p := repo.plan; p.Occurrences != 4 || len(p.AddDates) != 0 || p.DeleteAfter == nil || !p.DeleteAfter.Equal(d(2026, 2, 21)) {
		t.Errorf("plan: %+v", p)
	}
}

func TestRecurringUpdateByEndDate(t *testing.T) {
	repo := &fakeRecurringRepo{current: currentSeries("MONTHLY", 3)}
	svc := NewRecurringService(repo, &fakeCatRepo{belongs: true}, newMethods(), newPeople())
	u := baseUpdate()
	end := d(2026, 7, 15) // 31 Jan .. 30 Jun = 6 entries
	u.EndDate = &end
	if _, err := svc.Update(context.Background(), 3, u); err != nil {
		t.Fatal(err)
	}
	if repo.plan.Occurrences != 6 || len(repo.plan.AddDates) != 3 {
		t.Errorf("plan: %+v", repo.plan)
	}
	// shrinking by end date
	repo = &fakeRecurringRepo{current: currentSeries("MONTHLY", 6)}
	svc = NewRecurringService(repo, &fakeCatRepo{belongs: true}, newMethods(), newPeople())
	end = d(2026, 3, 31)
	u.EndDate = &end
	if _, err := svc.Update(context.Background(), 3, u); err != nil {
		t.Fatal(err)
	}
	if repo.plan.Occurrences != 3 || repo.plan.DeleteAfter == nil || !repo.plan.DeleteAfter.Equal(d(2026, 3, 31)) {
		t.Errorf("plan: %+v", repo.plan)
	}
}

func TestRecurringUpdateSameLengthIsNoResize(t *testing.T) {
	repo := &fakeRecurringRepo{current: currentSeries("MONTHLY", 3)}
	svc := NewRecurringService(repo, &fakeCatRepo{belongs: true}, newMethods(), newPeople())
	u := baseUpdate()
	n := 3
	u.Occurrences = &n
	if _, err := svc.Update(context.Background(), 3, u); err != nil {
		t.Fatal(err)
	}
	if repo.plan.Occurrences != 0 || repo.plan.DeleteAfter != nil || repo.plan.AddDates != nil {
		t.Errorf("plan: %+v", repo.plan)
	}
}

func TestRecurringUpdateResizeValidation(t *testing.T) {
	end := func(t time.Time) *time.Time { return &t }
	tests := []struct {
		name      string
		mod       func(*domain.RecurringUpdate)
		wantField string
	}{
		{"53 entries", func(u *domain.RecurringUpdate) { u.Occurrences = ptr(53) }, "occurrences"},
		{"1 entry", func(u *domain.RecurringUpdate) { u.Occurrences = ptr(1) }, "occurrences"},
		{"both given", func(u *domain.RecurringUpdate) { u.Occurrences = ptr(5); u.EndDate = end(d(2026, 6, 1)) }, "endDate"},
		{"end more than 2 years from start", func(u *domain.RecurringUpdate) { u.EndDate = end(d(2028, 2, 1)) }, "endDate"},
		{"end before 2nd entry", func(u *domain.RecurringUpdate) { u.EndDate = end(d(2026, 2, 27)) }, "endDate"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRecurringRepo{current: currentSeries("MONTHLY", 3)}
			u := baseUpdate()
			tc.mod(&u)
			_, err := NewRecurringService(repo, &fakeCatRepo{belongs: true}, newMethods(), newPeople()).Update(context.Background(), 3, u)
			if _, ok := fields(t, err)[tc.wantField]; !ok {
				t.Fatalf("expected %q, got %v", tc.wantField, err)
			}
			if repo.updated != nil {
				t.Error("repo must not be called when invalid")
			}
		})
	}
}

func TestRecurringUpdateResizeOfMissingSeries(t *testing.T) {
	svc := NewRecurringService(&fakeRecurringRepo{}, &fakeCatRepo{belongs: true}, newMethods(), newPeople())
	u := baseUpdate()
	u.Occurrences = ptr(5)
	if _, err := svc.Update(context.Background(), 9, u); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}
