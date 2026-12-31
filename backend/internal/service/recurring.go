package service

import (
	"context"
	"fmt"
	"time"

	"moneyball/backend/internal/domain"
)

type recurringService struct {
	repo domain.RecurringRepository
	refRepos
}

func NewRecurringService(r domain.RecurringRepository, c domain.CategoryRepository,
	m domain.PaymentMethodRepository, p domain.ParticipantRepository) domain.RecurringService {
	return &recurringService{repo: r, refRepos: refRepos{categories: c, methods: m, people: p}}
}

// resolveCount turns "occurrences or end date" into an entry count, recording any
// problems on ve. It returns 0 when nothing valid could be resolved.
func resolveCount(ve *domain.ValidationError, start time.Time, frequency string, occ *int, end *time.Time) int {
	switch {
	case occ != nil && end != nil:
		ve.Add("endDate", "provide either the number of entries or an end date, not both")
		return 0
	case occ == nil && end == nil:
		ve.Add("occurrences", "provide either the number of entries or an end date")
		return 0
	case occ != nil:
		if *occ < domain.MinOccurrences || *occ > domain.MaxOccurrences {
			ve.Add("occurrences", fmt.Sprintf("must be between %d and %d", domain.MinOccurrences, domain.MaxOccurrences))
			return 0
		}
		return *occ
	}
	// end date
	if maxEnd := domain.MaxEndDate(start); end.After(maxEnd) {
		ve.Add("endDate", fmt.Sprintf("must be within %d years of the start date (latest %s)", domain.MaxSeriesYears, maxEnd.Format("2006-01-02")))
		return 0
	}
	n := domain.OccurrencesUntil(start, frequency, *end)
	switch {
	case n < domain.MinOccurrences:
		second := domain.OccurrenceDate(start, frequency, 1)
		ve.Add("endDate", fmt.Sprintf("must be on or after %s so the series has at least %d entries", second.Format("2006-01-02"), domain.MinOccurrences))
		return 0
	case n > domain.MaxOccurrences:
		ve.Add("endDate", fmt.Sprintf("would create more than %d entries; choose an earlier end date", domain.MaxOccurrences))
		return 0
	}
	return n
}

// merge folds a validation error from validateExpenseInput into ve; other errors pass through.
func merge(ve *domain.ValidationError, err error) error {
	if err == nil {
		return nil
	}
	other, ok := err.(*domain.ValidationError)
	if !ok {
		return err
	}
	for k, v := range other.Fields {
		ve.Fields[k] = v
	}
	return nil
}

func (s *recurringService) Create(ctx context.Context, in domain.RecurringInput) (*domain.RecurringExpense, error) {
	ve := domain.NewValidationError()
	if err := merge(ve, validateExpenseInput(ctx, s.refRepos, &in.ExpenseInput, true, nil)); err != nil {
		return nil, err
	}
	if in.Frequency != domain.FrequencyWeekly && in.Frequency != domain.FrequencyMonthly {
		ve.Add("frequency", "must be WEEKLY or MONTHLY")
	}
	n := 0
	if _, dateInvalid := ve.Fields["date"]; !dateInvalid && !in.Date.IsZero() && ve.Fields["frequency"] == "" {
		n = resolveCount(ve, in.Date, in.Frequency, in.Occurrences, in.EndDate)
	} else if in.Occurrences != nil && (*in.Occurrences < domain.MinOccurrences || *in.Occurrences > domain.MaxOccurrences) {
		ve.Add("occurrences", fmt.Sprintf("must be between %d and %d", domain.MinOccurrences, domain.MaxOccurrences))
	}
	if ve.HasErrors() {
		return nil, ve
	}
	return s.repo.Create(ctx, in, domain.OccurrenceDates(in.Date, in.Frequency, n))
}

func (s *recurringService) Get(ctx context.Context, id int64) (*domain.RecurringExpense, error) {
	return s.repo.Get(ctx, id)
}

func (s *recurringService) Update(ctx context.Context, id int64, u domain.RecurringUpdate) (*domain.RecurringExpense, error) {
	ve := domain.NewValidationError()
	in := domain.ExpenseInput{PaymentMethodID: u.PaymentMethodID, PaidByID: u.PaidByID, AmountPaise: u.AmountPaise,
		CategoryID: u.CategoryID, SubcategoryID: u.SubcategoryID, Description: u.Description}
	var cur *domain.RecurringExpense
	if u.PaymentMethodID != nil || u.Occurrences != nil || u.EndDate != nil {
		var err error
		if cur, err = s.repo.Get(ctx, id); err != nil {
			return nil, err
		}
	}
	var keep *int64 // a series may keep its (now inactive) payment method
	if cur != nil && cur.PaymentMethod != nil {
		keep = &cur.PaymentMethod.ID
	}
	if err := merge(ve, validateExpenseInput(ctx, s.refRepos, &in, false, keep)); err != nil {
		return nil, err
	}

	var plan domain.ResizePlan
	if u.Occurrences != nil || u.EndDate != nil {
		if n := resolveCount(ve, cur.StartDate, cur.Frequency, u.Occurrences, u.EndDate); n != 0 && n != cur.Occurrences {
			dates := domain.OccurrenceDates(cur.StartDate, cur.Frequency, n)
			plan.Occurrences = n
			if n > cur.Occurrences {
				plan.AddDates = dates[cur.Occurrences:]
			} else {
				last := dates[n-1]
				plan.DeleteAfter = &last
			}
		}
	}
	if ve.HasErrors() {
		return nil, ve
	}
	return s.repo.Update(ctx, id, u, plan)
}

func (s *recurringService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}
