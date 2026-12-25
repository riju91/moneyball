package domain

import (
	"testing"
	"time"
)

func d(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }

func TestOccurrenceDatesWeekly(t *testing.T) {
	got := OccurrenceDates(d(2026, 12, 28), FrequencyWeekly, 4)
	want := []time.Time{d(2026, 12, 28), d(2027, 1, 4), d(2027, 1, 11), d(2027, 1, 18)}
	for i := range want {
		if !got[i].Equal(want[i]) {
			t.Errorf("weekly[%d] = %v want %v", i, got[i], want[i])
		}
	}
}

func TestOccurrenceDatesMonthlyClampsWithoutDrift(t *testing.T) {
	got := OccurrenceDates(d(2027, 1, 31), FrequencyMonthly, 5)
	want := []time.Time{d(2027, 1, 31), d(2027, 2, 28), d(2027, 3, 31), d(2027, 4, 30), d(2027, 5, 31)}
	for i := range want {
		if !got[i].Equal(want[i]) {
			t.Errorf("monthly[%d] = %v want %v", i, got[i], want[i])
		}
	}
	got = OccurrenceDates(d(2027, 11, 30), FrequencyMonthly, 4)
	if !got[3].Equal(d(2028, 2, 29)) || !got[1].Equal(d(2027, 12, 30)) {
		t.Errorf("rollover/leap wrong: %v", got)
	}
}

func TestOccurrencesUntil(t *testing.T) {
	tests := []struct {
		name  string
		start time.Time
		freq  string
		end   time.Time
		want  int
	}{
		{"end before start", d(2026, 1, 10), FrequencyWeekly, d(2026, 1, 9), 0},
		{"end == start", d(2026, 1, 10), FrequencyWeekly, d(2026, 1, 10), 1},
		{"weekly exact", d(2026, 1, 1), FrequencyWeekly, d(2026, 1, 29), 5},
		{"weekly day before next", d(2026, 1, 1), FrequencyWeekly, d(2026, 1, 28), 4},
		{"monthly exact", d(2026, 1, 15), FrequencyMonthly, d(2026, 6, 15), 6},
		{"monthly clamped Feb", d(2027, 1, 31), FrequencyMonthly, d(2027, 2, 28), 2},
		{"monthly day before", d(2027, 1, 31), FrequencyMonthly, d(2027, 3, 30), 2},
		{"counting stops past the cap", d(2026, 1, 1), FrequencyWeekly, d(2030, 1, 1), MaxOccurrences + 1},
	}
	for _, tc := range tests {
		if got := OccurrencesUntil(tc.start, tc.freq, tc.end); got != tc.want {
			t.Errorf("%s: got %d want %d", tc.name, got, tc.want)
		}
	}
}

func TestMaxEndDate(t *testing.T) {
	if got := MaxEndDate(d(2026, 3, 15)); !got.Equal(d(2028, 3, 15)) {
		t.Errorf("got %v", got)
	}
	if got := MaxEndDate(d(2028, 2, 29)); !got.Equal(d(2030, 2, 28)) { // clamped, not rolled into March
		t.Errorf("leap day: got %v", got)
	}
}
