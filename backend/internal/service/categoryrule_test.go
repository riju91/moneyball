package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"moneyball/backend/internal/domain"
)

type fakeRuleRepo struct {
	created, updated domain.CategoryRuleInput
	count            int
	reordered        []int64
}

func (f *fakeRuleRepo) List(context.Context) ([]domain.CategoryRule, error) { return nil, nil }
func (f *fakeRuleRepo) Get(context.Context, int64) (*domain.CategoryRule, error) {
	return &domain.CategoryRule{}, nil
}
func (f *fakeRuleRepo) Create(_ context.Context, in domain.CategoryRuleInput) (*domain.CategoryRule, error) {
	f.created = in
	return &domain.CategoryRule{ID: 1}, nil
}
func (f *fakeRuleRepo) Update(_ context.Context, _ int64, in domain.CategoryRuleInput) (*domain.CategoryRule, error) {
	f.updated = in
	return &domain.CategoryRule{ID: 1}, nil
}
func (f *fakeRuleRepo) Delete(context.Context, int64) error          { return nil }
func (f *fakeRuleRepo) Count(context.Context) (int, error)           { return f.count, nil }
func (f *fakeRuleRepo) Reorder(_ context.Context, ids []int64) error { f.reordered = ids; return nil }

func ruleService(exists, belongs bool) (domain.CategoryRuleService, *fakeRuleRepo) {
	r := &fakeRuleRepo{}
	return NewCategoryRuleService(r, &fakeCatRepo{exists: exists, belongs: belongs}), r
}

func fieldsOf(t *testing.T, err error) map[string]bool {
	t.Helper()
	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want a validation error, got %v", err)
	}
	got := map[string]bool{}
	for f := range ve.Fields {
		got[f] = true
	}
	return got
}

func TestRuleWordsAreTrimmedSqueezedAndDeDuplicated(t *testing.T) {
	s, repo := ruleService(true, true)
	_, err := s.Create(context.Background(), domain.CategoryRuleInput{
		Keywords: []string{"  Swiggy  ", "swiggy", "big   basket", "", "   "}, CategoryID: 1, Merchant: "  Food   delivery "})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(repo.created.Keywords, "|"); got != "Swiggy|big basket" {
		t.Errorf("words: %q (the first spelling is kept; duplicates ignoring case go)", got)
	}
	if repo.created.Merchant != "Food delivery" {
		t.Errorf("merchant: %q", repo.created.Merchant)
	}
}

func TestRuleNeedsWordsAndACategory(t *testing.T) {
	s, _ := ruleService(true, true)
	_, err := s.Create(context.Background(), domain.CategoryRuleInput{Keywords: []string{"  ", ""}, CategoryID: 0})
	if f := fieldsOf(t, err); !f["keywords"] || !f["categoryId"] {
		t.Errorf("fields: %v", f)
	}
}

func TestRuleLimitsOnWordsAndNames(t *testing.T) {
	s, _ := ruleService(true, true)
	long := strings.Repeat("a", domain.MaxKeywordLength+1)
	_, err := s.Create(context.Background(), domain.CategoryRuleInput{Keywords: []string{long}, CategoryID: 1})
	if f := fieldsOf(t, err); !f["keywords"] {
		t.Errorf("a 61 character word: %v", f)
	}
	many := make([]string, domain.MaxRuleKeywords+1)
	for i := range many {
		many[i] = "w" + strings.Repeat("x", i)
	}
	_, err = s.Create(context.Background(), domain.CategoryRuleInput{Keywords: many, CategoryID: 1})
	if f := fieldsOf(t, err); !f["keywords"] {
		t.Errorf("21 words: %v", f)
	}
	_, err = s.Create(context.Background(), domain.CategoryRuleInput{Keywords: []string{"a"}, CategoryID: 1, Merchant: strings.Repeat("m", 101)})
	if f := fieldsOf(t, err); !f["merchant"] {
		t.Errorf("a 101 character name: %v", f)
	}
	// exactly at the limits is fine
	if _, err := s.Create(context.Background(), domain.CategoryRuleInput{Keywords: many[:domain.MaxRuleKeywords], CategoryID: 1, Merchant: strings.Repeat("m", 100)}); err != nil {
		t.Errorf("at the limits: %v", err)
	}
}

func TestRuleCategoryAndSubcategoryMustExistTogether(t *testing.T) {
	ctx := context.Background()
	s, _ := ruleService(false, true)
	_, err := s.Create(ctx, domain.CategoryRuleInput{Keywords: []string{"a"}, CategoryID: 9})
	if f := fieldsOf(t, err); !f["categoryId"] {
		t.Errorf("a category the account lacks: %v", f)
	}
	sub := int64(4)
	s, _ = ruleService(true, false)
	_, err = s.Create(ctx, domain.CategoryRuleInput{Keywords: []string{"a"}, CategoryID: 1, SubcategoryID: &sub})
	if f := fieldsOf(t, err); !f["subcategoryId"] {
		t.Errorf("a subcategory under another category: %v", f)
	}
	s, repo := ruleService(true, true)
	zero := int64(0)
	if _, err := s.Update(ctx, 3, domain.CategoryRuleInput{Keywords: []string{"a"}, CategoryID: 1, SubcategoryID: &zero}); err != nil || repo.updated.SubcategoryID != nil {
		t.Errorf("a zero subcategory means none: %v %v", err, repo.updated.SubcategoryID)
	}
}

func TestRuleLimitPerAccount(t *testing.T) {
	s, repo := ruleService(true, true)
	repo.count = domain.MaxCategoryRules
	_, err := s.Create(context.Background(), domain.CategoryRuleInput{Keywords: []string{"a"}, CategoryID: 1})
	var ce *domain.ConflictError
	if !errors.As(err, &ce) || !strings.Contains(ce.Msg, "200") {
		t.Errorf("the 201st rule: %v", err)
	}
	repo.count = domain.MaxCategoryRules - 1
	if _, err := s.Create(context.Background(), domain.CategoryRuleInput{Keywords: []string{"a"}, CategoryID: 1}); err != nil {
		t.Errorf("the 200th rule: %v", err)
	}
}

func TestReorderRejectsRepeatsAndBadIDs(t *testing.T) {
	s, repo := ruleService(true, true)
	for _, ids := range [][]int64{{1, 1}, {0, 2}, {-1}} {
		if f := fieldsOf(t, s.Reorder(context.Background(), ids)); !f["ids"] {
			t.Errorf("%v: %v", ids, f)
		}
	}
	if err := s.Reorder(context.Background(), []int64{3, 1, 2}); err != nil || len(repo.reordered) != 3 || repo.reordered[0] != 3 {
		t.Errorf("a valid order: %v %v", err, repo.reordered)
	}
}
