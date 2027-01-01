package service

import (
	"context"
	"fmt"
	"strings"

	"moneyball/backend/internal/domain"
)

type accountService struct{ repo domain.AccountRepository }

func NewAccountService(r domain.AccountRepository) domain.AccountService {
	return &accountService{repo: r}
}

func cleanAccountName(name string) (string, error) {
	name = strings.TrimSpace(name)
	ve := domain.NewValidationError()
	switch {
	case name == "":
		ve.Add("name", "name is required")
	case len([]rune(name)) > MaxNameLen:
		ve.Add("name", fmt.Sprintf("must be at most %d characters", MaxNameLen))
	default:
		return name, nil
	}
	return "", ve
}

func (s *accountService) List(ctx context.Context) ([]domain.Account, error) { return s.repo.List(ctx) }

func (s *accountService) Get(ctx context.Context, id int64) (*domain.Account, error) {
	return s.repo.Get(ctx, id)
}

func (s *accountService) Create(ctx context.Context, name string) (*domain.Account, error) {
	name, err := cleanAccountName(name)
	if err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, name)
}

func (s *accountService) Update(ctx context.Context, id int64, name string) (*domain.Account, error) {
	name, err := cleanAccountName(name)
	if err != nil {
		return nil, err
	}
	return s.repo.Update(ctx, id, name)
}

func (s *accountService) Delete(ctx context.Context, id int64, confirmName string) error {
	a, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(confirmName) != a.Name {
		ve := domain.NewValidationError()
		ve.Add("confirmName", "type the account's exact name to confirm deleting it and all of its data")
		return ve
	}
	return s.repo.Delete(ctx, id)
}
