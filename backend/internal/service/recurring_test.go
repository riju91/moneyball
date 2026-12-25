package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"moneyball/backend/internal/domain"
)

func d(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }

func TestOccurrenceDatesWeekly(t *testing.T) {
	got := OccurrenceDates(d(2026, 12, 28), domain.FrequencyWeekly, 4)
	want := []time.Time{d(2026, 12, 28), d(2027, 1, 4), d(2027, 1, 11), d(2027, 1, 18)}
	for i := range want {
		if !got[i].Equal(want[i]) {
			t.Errorf("weekly[%d] = %v want %v", i, got[i], want[i])
		}
	}
}

func TestOccurrenceDatesMonthlyClampsWithoutDrift(t *testing.T) {
	got := OccurrenceDates(d(2027, 1, 31), domain.FrequencyMonthly, 5)
	want := []time.Time{d(2027, 1, 31), d(2027, 2, 28), d(2027, 3, 31), d(2027, 4, 30), d(2027, 5, 31)}
	for i := range want {
		if !got[i].Equal(want[i]) {
			t.Errorf("monthly[%d] = %v want %v", i, got[i], want[i])
		}
	}
	// leap year and year rollover
	got = OccurrenceDates(d(2027, 11, 30), domain.FrequencyMonthly, 4)
	if !got[3].Equal(d(2028, 2, 29)) || !got[1].Equal(d(2027, 12, 30)) {
		t.Errorf("rollover/leap wrong: %v", got)
	}
}

func TestOccurrenceDatesCount(t *testing.T) {
	if n := len(OccurrenceDates(d(2026, 1, 1), domain.FrequencyMonthly, 52)); n != 52 {
		t.Errorf("got %d dates", n)
	}
}

type fakeRecurringRepo struct {
	dates   []time.Time
	created *domain.RecurringInput
	updated *domain.RecurringUpdate
	err     error
}

func (f *fakeRecurringRepo) Create(_ context.Context, in domain.RecurringInput, dates []time.Time) (*domain.RecurringExpense, error) {
	f.created, f.dates = &in, dates
	return &domain.RecurringExpense{ID: 1}, f.err
}
func (f *fakeRecurringRepo) Get(context.Context, int64) (*domain.RecurringExpense, error) {
	return nil, domain.ErrNotFound
}
func (f *fakeRecurringRepo) Update(_ context.Context, id int64, u domain.RecurringUpdate) (*domain.RecurringExpense, error) {
	f.updated = &u
	return &domain.RecurringExpense{ID: id}, f.err
}
func (f *fakeRecurringRepo) Delete(context.Context, int64) error { return f.err }

func recurringInput(freq string, n int) domain.RecurringInput {
	return domain.RecurringInput{ExpenseInput: validInput(), Frequency: freq, Occurrences: n}
}

func TestRecurringCreate(t *testing.T) {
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
			svc := NewRecurringService(repo, &fakeCatRepo{belongs: tc.belongs})
			_, err := svc.Create(context.Background(), tc.in)
			if tc.wantField == "" {
				if err != nil {
					t.Fatal(err)
				}
				if len(repo.dates) != tc.in.Occurrences {
					t.Errorf("repo got %d dates, want %d", len(repo.dates), tc.in.Occurrences)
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

func TestRecurringCreateReportsAllErrorsTogether(t *testing.T) {
	in := recurringInput("DAILY", 99)
	in.AmountPaise = 0
	svc := NewRecurringService(&fakeRecurringRepo{}, &fakeCatRepo{belongs: true})
	_, err := svc.Create(context.Background(), in)
	f := fields(t, err)
	for _, k := range []string{"amount", "frequency", "occurrences"} {
		if _, ok := f[k]; !ok {
			t.Errorf("missing %q in %v", k, f)
		}
	}
}

func TestRecurringBulkUpdate(t *testing.T) {
	repo := &fakeRecurringRepo{}
	svc := NewRecurringService(repo, &fakeCatRepo{belongs: true})
	u := domain.RecurringUpdate{AmountPaise: 500, CategoryID: 1, SubcategoryID: 2, PaymentMethod: ptr("")}
	if _, err := svc.Update(context.Background(), 3, u); err != nil {
		t.Fatal(err)
	}
	if repo.updated.PaymentMethod != nil {
		t.Error("blank payment method should be normalised to nil")
	}
	u.AmountPaise = 0
	fields(t, func() error { _, err := svc.Update(context.Background(), 3, u); return err }())
	repo.err = domain.ErrNotFound
	u.AmountPaise = 1
	if _, err := svc.Update(context.Background(), 3, u); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}
