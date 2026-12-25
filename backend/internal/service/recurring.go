package service

import (
	"context"
	"fmt"
	"time"

	"moneyball/backend/internal/domain"
)

type recurringService struct {
	repo       domain.RecurringRepository
	categories domain.CategoryRepository
}

func NewRecurringService(r domain.RecurringRepository, c domain.CategoryRepository) domain.RecurringService {
	return &recurringService{repo: r, categories: c}
}

// OccurrenceDates returns n dates starting at start. Weekly steps 7 days; monthly
// steps whole months from the start date, clamping the day to the month length
// (31 Jan -> 28 Feb -> 31 Mar), so drift never accumulates.
func OccurrenceDates(start time.Time, frequency string, n int) []time.Time {
	dates := make([]time.Time, 0, n)
	for i := 0; i < n; i++ {
		switch frequency {
		case domain.FrequencyWeekly:
			dates = append(dates, start.AddDate(0, 0, 7*i))
		default:
			first := time.Date(start.Year(), start.Month()+time.Month(i), 1, 0, 0, 0, 0, time.UTC)
			last := first.AddDate(0, 1, -1).Day()
			day := start.Day()
			if day > last {
				day = last
			}
			dates = append(dates, time.Date(first.Year(), first.Month(), day, 0, 0, 0, 0, time.UTC))
		}
	}
	return dates
}

func (s *recurringService) Create(ctx context.Context, in domain.RecurringInput) (*domain.RecurringExpense, error) {
	err := validateExpenseInput(ctx, s.categories, &in.ExpenseInput, true)
	ve, _ := err.(*domain.ValidationError)
	if err != nil && ve == nil {
		return nil, err
	}
	if ve == nil {
		ve = domain.NewValidationError()
	}
	if in.Frequency != domain.FrequencyWeekly && in.Frequency != domain.FrequencyMonthly {
		ve.Add("frequency", "must be WEEKLY or MONTHLY")
	}
	if in.Occurrences < domain.MinOccurrences || in.Occurrences > domain.MaxOccurrences {
		ve.Add("occurrences", fmt.Sprintf("must be between %d and %d", domain.MinOccurrences, domain.MaxOccurrences))
	}
	if ve.HasErrors() {
		return nil, ve
	}
	return s.repo.Create(ctx, in, OccurrenceDates(in.Date, in.Frequency, in.Occurrences))
}

func (s *recurringService) Get(ctx context.Context, id int64) (*domain.RecurringExpense, error) {
	return s.repo.Get(ctx, id)
}

func (s *recurringService) Update(ctx context.Context, id int64, u domain.RecurringUpdate) (*domain.RecurringExpense, error) {
	in := domain.ExpenseInput{PaymentMethod: u.PaymentMethod, AmountPaise: u.AmountPaise,
		CategoryID: u.CategoryID, SubcategoryID: u.SubcategoryID, Description: u.Description}
	if err := validateExpenseInput(ctx, s.categories, &in, false); err != nil {
		return nil, err
	}
	u.PaymentMethod = in.PaymentMethod // normalised (blank -> nil)
	return s.repo.Update(ctx, id, u)
}

func (s *recurringService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}
