package service

import (
	"context"
	"regexp"
	"strings"

	"moneyball/backend/internal/domain"
)

var colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

const DefaultColor = "#6366f1"

type categoryService struct{ repo domain.CategoryRepository }

func NewCategoryService(r domain.CategoryRepository) domain.CategoryService {
	return &categoryService{repo: r}
}

func validName(ve *domain.ValidationError, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		ve.Add("name", "name is required")
	} else if len(name) > 100 {
		ve.Add("name", "name must be at most 100 characters")
	}
	return name
}

func (s *categoryService) Get(ctx context.Context, id int64) (*domain.Category, error) {
	return s.repo.GetCategory(ctx, id)
}

func (s *categoryService) List(ctx context.Context) ([]domain.Category, error) {
	return s.repo.List(ctx)
}

func (s *categoryService) CreateCategory(ctx context.Context, name, color string) (*domain.Category, error) {
	ve := domain.NewValidationError()
	name = validName(ve, name)
	if color == "" {
		color = DefaultColor
	} else if !colorRe.MatchString(color) {
		ve.Add("color", "color must be a hex value like #aabbcc")
	}
	if ve.HasErrors() {
		return nil, ve
	}
	return s.repo.CreateCategory(ctx, name, color)
}

func (s *categoryService) UpdateCategory(ctx context.Context, id int64, name, color string) (*domain.Category, error) {
	ve := domain.NewValidationError()
	name = validName(ve, name)
	if color == "" {
		color = DefaultColor
	} else if !colorRe.MatchString(color) {
		ve.Add("color", "color must be a hex value like #aabbcc")
	}
	if ve.HasErrors() {
		return nil, ve
	}
	return s.repo.UpdateCategory(ctx, id, name, color)
}

func (s *categoryService) DeleteCategory(ctx context.Context, id int64) error {
	return s.repo.DeleteCategory(ctx, id)
}

func (s *categoryService) CreateSubcategory(ctx context.Context, categoryID int64, name string) (*domain.Subcategory, error) {
	ve := domain.NewValidationError()
	name = validName(ve, name)
	if ve.HasErrors() {
		return nil, ve
	}
	ok, err := s.repo.CategoryExists(ctx, categoryID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.ErrNotFound
	}
	return s.repo.CreateSubcategory(ctx, categoryID, name)
}

func (s *categoryService) UpdateSubcategory(ctx context.Context, id int64, name string) (*domain.Subcategory, error) {
	ve := domain.NewValidationError()
	name = validName(ve, name)
	if ve.HasErrors() {
		return nil, ve
	}
	return s.repo.UpdateSubcategory(ctx, id, name)
}

func (s *categoryService) DeleteSubcategory(ctx context.Context, id int64) error {
	return s.repo.DeleteSubcategory(ctx, id)
}
