package service

import (
	"context"
	"strings"
	"unicode/utf8"

	"moneyball/backend/internal/domain"
)

type categoryRuleService struct {
	repo domain.CategoryRuleRepository
	cats domain.CategoryRepository
}

func NewCategoryRuleService(r domain.CategoryRuleRepository, cats domain.CategoryRepository) domain.CategoryRuleService {
	return &categoryRuleService{repo: r, cats: cats}
}

func (s *categoryRuleService) List(ctx context.Context) ([]domain.CategoryRule, error) {
	return s.repo.List(ctx)
}

func (s *categoryRuleService) Get(ctx context.Context, id int64) (*domain.CategoryRule, error) {
	return s.repo.Get(ctx, id)
}

// clean trims and checks the input; the category and subcategory are checked against the account.
func (s *categoryRuleService) clean(ctx context.Context, in domain.CategoryRuleInput) (domain.CategoryRuleInput, error) {
	ve := domain.NewValidationError()
	seen := map[string]bool{}
	words := make([]string, 0, len(in.Keywords))
	for _, w := range in.Keywords {
		w = strings.Join(strings.Fields(w), " ") // trim and squeeze inner spaces
		if w == "" {
			continue
		}
		if utf8.RuneCountInString(w) > domain.MaxKeywordLength {
			ve.Add("keywords", "each word must be at most 60 characters")
			continue
		}
		if k := strings.ToLower(w); !seen[k] {
			seen[k] = true
			words = append(words, w)
		}
	}
	switch {
	case len(words) == 0:
		ve.Add("keywords", "add at least one word to look for")
	case len(words) > domain.MaxRuleKeywords:
		ve.Add("keywords", "a rule can have at most 20 words")
	}
	in.Keywords = words
	in.Merchant = strings.Join(strings.Fields(in.Merchant), " ")
	if utf8.RuneCountInString(in.Merchant) > 100 {
		ve.Add("merchant", "the name to show must be at most 100 characters")
	}
	if in.CategoryID <= 0 {
		ve.Add("categoryId", "choose a category")
	}
	if in.SubcategoryID != nil && *in.SubcategoryID <= 0 {
		in.SubcategoryID = nil
	}
	if ve.HasErrors() {
		return in, ve
	}
	ok, err := s.cats.CategoryExists(ctx, in.CategoryID)
	if err != nil {
		return in, err
	}
	if !ok {
		ve.Add("categoryId", "that category does not exist")
		return in, ve
	}
	if in.SubcategoryID != nil {
		ok, err := s.cats.SubcategoryBelongs(ctx, *in.SubcategoryID, in.CategoryID)
		if err != nil {
			return in, err
		}
		if !ok {
			ve.Add("subcategoryId", "that subcategory is not under the chosen category")
			return in, ve
		}
	}
	return in, nil
}

func (s *categoryRuleService) Create(ctx context.Context, in domain.CategoryRuleInput) (*domain.CategoryRule, error) {
	in, err := s.clean(ctx, in)
	if err != nil {
		return nil, err
	}
	n, err := s.repo.Count(ctx)
	if err != nil {
		return nil, err
	}
	if n >= domain.MaxCategoryRules {
		return nil, &domain.ConflictError{Msg: "this account already has the most rules allowed (200): delete one first"}
	}
	return s.repo.Create(ctx, in)
}

func (s *categoryRuleService) Update(ctx context.Context, id int64, in domain.CategoryRuleInput) (*domain.CategoryRule, error) {
	in, err := s.clean(ctx, in)
	if err != nil {
		return nil, err
	}
	return s.repo.Update(ctx, id, in)
}

func (s *categoryRuleService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

func (s *categoryRuleService) Reorder(ctx context.Context, ids []int64) error {
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			ve := domain.NewValidationError()
			ve.Add("ids", "list every rule exactly once")
			return ve
		}
		seen[id] = true
	}
	return s.repo.Reorder(ctx, ids)
}
