package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"moneyball/backend/internal/domain"
)

type fakeAccountRepo struct {
	accounts map[int64]*domain.Account
	created  string
	updated  string
	deleted  []int64
	err      error
}

func newAccountRepo() *fakeAccountRepo {
	return &fakeAccountRepo{accounts: map[int64]*domain.Account{1: {ID: 1, Name: "Home"}}}
}

func (f *fakeAccountRepo) List(context.Context) ([]domain.Account, error) {
	return []domain.Account{*f.accounts[1]}, f.err
}
func (f *fakeAccountRepo) Get(_ context.Context, id int64) (*domain.Account, error) {
	if a, ok := f.accounts[id]; ok {
		return a, nil
	}
	return nil, domain.ErrNotFound
}
func (f *fakeAccountRepo) Create(_ context.Context, name string) (*domain.Account, error) {
	f.created = name
	return &domain.Account{ID: 5, Name: name}, f.err
}
func (f *fakeAccountRepo) Update(_ context.Context, id int64, name string) (*domain.Account, error) {
	f.updated = name
	return &domain.Account{ID: id, Name: name}, f.err
}
func (f *fakeAccountRepo) Delete(_ context.Context, id int64) error {
	f.deleted = append(f.deleted, id)
	return f.err
}

func TestAccountNameValidation(t *testing.T) {
	repo := newAccountRepo()
	svc := NewAccountService(repo)
	ctx := context.Background()
	if _, err := svc.Create(ctx, "  Sharma family "); err != nil || repo.created != "Sharma family" {
		t.Fatalf("trim: %q %v", repo.created, err)
	}
	for _, bad := range []string{"", "  ", strings.Repeat("a", MaxNameLen+1)} {
		if _, err := svc.Create(ctx, bad); err == nil {
			t.Errorf("create %q should fail", bad)
		} else if _, ok := fields(t, err)["name"]; !ok {
			t.Errorf("want a name error: %v", err)
		}
		if _, err := svc.Update(ctx, 1, bad); err == nil {
			t.Errorf("update %q should fail", bad)
		}
	}
	if _, err := svc.Update(ctx, 1, " Renamed "); err != nil || repo.updated != "Renamed" {
		t.Errorf("update: %q %v", repo.updated, err)
	}
	repo.err = &domain.ConflictError{Msg: "An account with this name already exists"}
	if _, err := svc.Create(ctx, "Dup"); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("conflict should propagate: %v", err)
	}
}

func TestAccountDeleteNeedsTheExactName(t *testing.T) {
	repo := newAccountRepo()
	svc := NewAccountService(repo)
	ctx := context.Background()
	for _, wrong := range []string{"", "home", "Hom", "Home2"} {
		err := svc.Delete(ctx, 1, wrong)
		if _, ok := fields(t, err)["confirmName"]; !ok || len(repo.deleted) != 0 {
			t.Errorf("confirmation %q must not delete: %v deleted=%v", wrong, err, repo.deleted)
		}
	}
	if err := svc.Delete(ctx, 99, "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown account: %v", err)
	}
	if err := svc.Delete(ctx, 1, " Home "); err != nil || len(repo.deleted) != 1 {
		t.Errorf("confirmed delete: %v %v", err, repo.deleted)
	}
}
