package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"moneyball/backend/internal/domain"
)

type draftService struct {
	drafts   domain.DraftRepository
	expenses domain.ExpenseRepository
	refRepos
}

func NewDraftService(d domain.DraftRepository, e domain.ExpenseRepository, c domain.CategoryRepository,
	m domain.PaymentMethodRepository, p domain.ParticipantRepository) domain.DraftService {
	return &draftService{drafts: d, expenses: e, refRepos: refRepos{categories: c, methods: m, people: p}}
}

func sameName(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

func checkAmount(paise int64, ve *domain.ValidationError) {
	if paise <= 0 {
		ve.Add("amount", "amount must be greater than 0")
	} else if paise > MaxAmountPaise {
		ve.Add("amount", "amount is too large")
	}
}

func checkLen(ve *domain.ValidationError, field, v string, max int) {
	if len([]rune(v)) > max {
		ve.Add(field, fmt.Sprintf("must be at most %d characters", max))
	}
}

// Submit creates a draft for an outside app. The app may name things or give ids; names that
// match nothing are kept as hints rather than refused, because the source data is often
// imperfect and a person reviews every draft anyway. Ids that do not exist are refused: that
// is a bug in the caller, not imperfect data.
func (s *draftService) Submit(ctx context.Context, in domain.DraftSubmission) (*domain.Draft, bool, error) {
	ve := domain.NewValidationError()
	if in.Date.IsZero() {
		ve.Add("date", "date is required")
	}
	checkAmount(in.AmountPaise, ve)
	in.Description = strings.TrimSpace(in.Description)
	in.Source = strings.TrimSpace(in.Source)
	in.ExternalID = strings.TrimSpace(in.ExternalID)
	checkLen(ve, "description", in.Description, MaxDescription)
	checkLen(ve, "source", in.Source, domain.MaxSourceLen)
	checkLen(ve, "externalId", in.ExternalID, domain.MaxExternalIDLen)
	in.PaymentMethodType = strings.ToUpper(strings.TrimSpace(in.PaymentMethodType))
	in.PaymentMethodLast4 = strings.TrimSpace(in.PaymentMethodLast4)
	if in.PaymentMethodType != "" && !domain.IsValidPaymentMethodType(in.PaymentMethodType) {
		ve.Add("paymentMethodType", "must be one of "+strings.Join(domain.PaymentMethodTypes, ", "))
	}
	if in.PaymentMethodLast4 != "" && !isFourDigits(in.PaymentMethodLast4) {
		ve.Add("paymentMethodLast4", "must be exactly 4 digits")
	}
	for field, v := range map[string]string{"category": in.Category, "subcategory": in.Subcategory,
		"paymentMethod": in.PaymentMethod, "paidBy": in.PaidBy} {
		checkLen(ve, field, strings.TrimSpace(v), domain.MaxHintLen)
	}
	if ve.HasErrors() {
		return nil, false, ve
	}

	cats, err := s.categories.List(ctx)
	if err != nil {
		return nil, false, err
	}
	methods, err := s.methods.List(ctx, false)
	if err != nil {
		return nil, false, err
	}
	people, err := s.people.List(ctx)
	if err != nil {
		return nil, false, err
	}

	out := domain.DraftInput{Date: in.Date, AmountPaise: in.AmountPaise, Description: in.Description,
		Source: in.Source, ExternalID: in.ExternalID, APIKeyID: in.APIKeyID}
	s.resolveCategory(cats, in, &out, ve)
	s.resolveMethod(methods, in, &out, ve)
	s.resolvePayer(people, in, &out, ve)
	if ve.HasErrors() {
		return nil, false, ve
	}

	n, err := s.drafts.CountPending(ctx)
	if err != nil {
		return nil, false, err
	}
	if n >= domain.MaxPendingDrafts {
		return nil, false, &domain.ConflictError{Msg: fmt.Sprintf(
			"%d drafts are already waiting for review: approve or discard some before adding more", domain.MaxPendingDrafts)}
	}
	return s.drafts.Create(ctx, out)
}

func findCategory(cats []domain.Category, id int64) *domain.Category {
	for i := range cats {
		if cats[i].ID == id {
			return &cats[i]
		}
	}
	return nil
}

func findSubcategory(cats []domain.Category, id int64) (*domain.Category, *domain.Subcategory) {
	for i := range cats {
		for j := range cats[i].Subcategories {
			if cats[i].Subcategories[j].ID == id {
				return &cats[i], &cats[i].Subcategories[j]
			}
		}
	}
	return nil, nil
}

func (s *draftService) resolveCategory(cats []domain.Category, in domain.DraftSubmission, out *domain.DraftInput, ve *domain.ValidationError) {
	var cat *domain.Category
	var sub *domain.Subcategory
	catName, subName := strings.TrimSpace(in.Category), strings.TrimSpace(in.Subcategory)

	if in.CategoryID != nil {
		if cat = findCategory(cats, *in.CategoryID); cat == nil {
			ve.Add("categoryId", "category does not exist")
		}
	} else if catName != "" {
		for i := range cats {
			if sameName(cats[i].Name, catName) {
				cat = &cats[i]
				break
			}
		}
		if cat == nil {
			out.Hints.Category = catName
		}
	}

	switch {
	case in.SubcategoryID != nil:
		owner, found := findSubcategory(cats, *in.SubcategoryID)
		switch {
		case found == nil:
			ve.Add("subcategoryId", "subcategory does not exist")
		case cat != nil && owner.ID != cat.ID:
			ve.Add("subcategoryId", "subcategory does not belong to that category")
		default:
			sub, cat = found, owner // a subcategory id is enough to know its category
		}
	case subName != "":
		switch {
		case cat != nil:
			for i := range cat.Subcategories {
				if sameName(cat.Subcategories[i].Name, subName) {
					sub = &cat.Subcategories[i]
					break
				}
			}
		case in.CategoryID == nil && catName == "":
			// no category given at all: take the subcategory name if it is unambiguous
			var owners []*domain.Category
			var subs []*domain.Subcategory
			for i := range cats {
				for j := range cats[i].Subcategories {
					if sameName(cats[i].Subcategories[j].Name, subName) {
						owners, subs = append(owners, &cats[i]), append(subs, &cats[i].Subcategories[j])
					}
				}
			}
			if len(subs) == 1 {
				cat, sub = owners[0], subs[0]
			}
		}
		if sub == nil {
			out.Hints.Subcategory = subName
		}
	}

	if cat != nil {
		id := cat.ID
		out.CategoryID, out.Hints.Category = &id, ""
	}
	if sub != nil {
		id := sub.ID
		out.SubcategoryID, out.Hints.Subcategory = &id, ""
	}
}

func (s *draftService) resolveMethod(methods []domain.PaymentMethod, in domain.DraftSubmission, out *domain.DraftInput, ve *domain.ValidationError) {
	if in.PaymentMethodID != nil {
		for i := range methods {
			if methods[i].ID == *in.PaymentMethodID {
				if !methods[i].IsActive {
					ve.Add("paymentMethodId", "payment method is inactive")
					return
				}
				id := methods[i].ID
				out.PaymentMethodID = &id
				return
			}
		}
		ve.Add("paymentMethodId", "payment method does not exist")
		return
	}
	name := strings.TrimSpace(in.PaymentMethod)
	if name != "" {
		var match *domain.PaymentMethod
		count := 0
		for i := range methods {
			m := &methods[i]
			if m.IsActive && (sameName(m.Nickname, name) || sameName(m.Label(), name)) {
				match, count = m, count+1
			}
		}
		if count == 1 {
			id := match.ID
			out.PaymentMethodID = &id
			return
		}
	}
	// the name did not settle it (or there was none): try the kind of method, and a card's last digits
	if m := methodByType(methods, in.PaymentMethodType, in.PaymentMethodLast4); m != nil {
		id := m.ID
		out.PaymentMethodID = &id
		return
	}
	switch {
	case name != "":
		out.Hints.PaymentMethod = name // none, or too many, to be sure which
	case in.PaymentMethodType != "":
		out.Hints.PaymentMethod = domain.PaymentMethodLabel(in.PaymentMethodType, "", "", in.PaymentMethodLast4)
	}
}

// methodByType finds the one active method of the given type (and, for cards, ending in last4).
// It answers nil unless exactly one fits, so a guess is never made between two cards.
func methodByType(methods []domain.PaymentMethod, typ, last4 string) *domain.PaymentMethod {
	if typ == "" {
		return nil
	}
	if !domain.IsCardType(typ) {
		last4 = "" // only cards have digits; a sender that adds some anyway is not wrong
	}
	var match *domain.PaymentMethod
	count := 0
	for i := range methods {
		m := &methods[i]
		if m.IsActive && m.Type == typ && (last4 == "" || m.Last4 == last4) {
			match, count = m, count+1
		}
	}
	if count == 1 {
		return match
	}
	return nil
}

func isFourDigits(s string) bool {
	if len(s) != 4 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (s *draftService) resolvePayer(people []domain.Participant, in domain.DraftSubmission, out *domain.DraftInput, ve *domain.ValidationError) {
	if in.PaidByID != nil {
		for i := range people {
			if people[i].ID == *in.PaidByID {
				id := people[i].ID
				out.PaidByID = &id
				return
			}
		}
		ve.Add("paidById", "participant does not exist")
		return
	}
	name := strings.TrimSpace(in.PaidBy)
	if name == "" {
		return
	}
	var match *domain.Participant
	count := 0
	for i := range people {
		if sameName(people[i].Name, name) {
			match, count = &people[i], count+1
		}
	}
	if count == 1 {
		id := match.ID
		out.PaidByID = &id
		return
	}
	out.Hints.PaidBy = name
}

func (s *draftService) GetOwn(ctx context.Context, id, apiKeyID int64) (*domain.Draft, error) {
	d, err := s.drafts.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.APIKeyID == nil || *d.APIKeyID != apiKeyID {
		return nil, domain.ErrNotFound // another key's draft looks the same as a missing one
	}
	return d, nil
}

func (s *draftService) List(ctx context.Context, page, pageSize int) (*domain.DraftPage, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = DefaultPageSize
	}
	if pageSize > MaxPageSize {
		pageSize = MaxPageSize
	}
	return s.drafts.List(ctx, page, pageSize)
}

func (s *draftService) Get(ctx context.Context, id int64) (*domain.Draft, error) {
	d, err := s.drafts.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.Status != domain.DraftPending {
		return nil, domain.ErrNotFound
	}
	return d, nil
}

func (s *draftService) Update(ctx context.Context, id int64, in domain.DraftEdit) (*domain.Draft, error) {
	cur, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	in.Description = strings.TrimSpace(in.Description)
	ve := domain.NewValidationError()
	if in.Date.IsZero() {
		ve.Add("date", "date is required")
	}
	checkAmount(in.AmountPaise, ve)
	checkLen(ve, "description", in.Description, MaxDescription)

	switch {
	case in.CategoryID == nil && in.SubcategoryID != nil:
		ve.Add("categoryId", "choose a category for the subcategory")
	case in.CategoryID != nil:
		if _, err := s.categories.GetCategory(ctx, *in.CategoryID); errors.Is(err, domain.ErrNotFound) {
			ve.Add("categoryId", "category does not exist")
		} else if err != nil {
			return nil, err
		} else if in.SubcategoryID != nil {
			ok, err := s.categories.SubcategoryBelongs(ctx, *in.SubcategoryID, *in.CategoryID)
			if err != nil {
				return nil, err
			}
			if !ok {
				ve.Add("subcategoryId", "subcategory does not exist under the selected category")
			}
		}
	}
	// an inactive payment method is only tolerated where the draft already has it
	var keep *int64
	if cur.PaymentMethod != nil {
		keep = &cur.PaymentMethod.ID
	}
	refs := domain.ExpenseInput{PaymentMethodID: in.PaymentMethodID, PaidByID: in.PaidByID}
	if err := checkRefs(ctx, s.refRepos, &refs, keep, ve); err != nil {
		return nil, err
	}
	if ve.HasErrors() {
		return nil, ve
	}
	return s.drafts.Update(ctx, id, in)
}

func (s *draftService) Discard(ctx context.Context, id int64) error {
	return s.drafts.Discard(ctx, id)
}

func (s *draftService) Approve(ctx context.Context, id int64) (*domain.Expense, error) {
	expenseID, err := s.drafts.Approve(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.expenses.Get(ctx, expenseID)
}
