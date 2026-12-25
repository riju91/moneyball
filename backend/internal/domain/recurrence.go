package domain

import "time"

// MaxSeriesYears is how far past the start date a series' end date may be.
const MaxSeriesYears = 2

func daysIn(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// addMonthsClamped adds m months to d, clamping the day to the target month's length.
func addMonthsClamped(d time.Time, m int) time.Time {
	first := time.Date(d.Year(), d.Month()+time.Month(m), 1, 0, 0, 0, 0, time.UTC)
	day := d.Day()
	if l := daysIn(first.Year(), first.Month()); day > l {
		day = l
	}
	return time.Date(first.Year(), first.Month(), day, 0, 0, 0, 0, time.UTC)
}

// OccurrenceDate returns the i-th (0-based) scheduled date of a series. Weekly steps
// 7 days; monthly steps whole months from the start, clamping the day to the month
// length (31 Jan -> 28 Feb -> 31 Mar), so drift never accumulates.
func OccurrenceDate(start time.Time, frequency string, i int) time.Time {
	if frequency == FrequencyWeekly {
		return start.AddDate(0, 0, 7*i)
	}
	return addMonthsClamped(start, i)
}

// OccurrenceDates returns the first n scheduled dates.
func OccurrenceDates(start time.Time, frequency string, n int) []time.Time {
	dates := make([]time.Time, 0, n)
	for i := 0; i < n; i++ {
		dates = append(dates, OccurrenceDate(start, frequency, i))
	}
	return dates
}

// OccurrencesUntil counts scheduled dates on or before end. Counting stops once it
// exceeds MaxOccurrences, so the result is at most MaxOccurrences+1.
func OccurrencesUntil(start time.Time, frequency string, end time.Time) int {
	n := 0
	for n <= MaxOccurrences && !OccurrenceDate(start, frequency, n).After(end) {
		n++
	}
	return n
}

// MaxEndDate is the latest allowed end date for a series starting at start.
func MaxEndDate(start time.Time) time.Time { return addMonthsClamped(start, 12*MaxSeriesYears) }
