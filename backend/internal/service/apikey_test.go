package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"moneyball/backend/internal/domain"
)

type fakeKeyRepo struct {
	created    []struct{ name, prefix, hash, by string }
	withPerson []*int64
	active     int
	foundHash  string
	findErr    error
	revoked    int64
}

func (f *fakeKeyRepo) Create(_ context.Context, name, prefix, hash, by string, person *int64) (*domain.APIKey, error) {
	f.created = append(f.created, struct{ name, prefix, hash, by string }{name, prefix, hash, by})
	f.withPerson = append(f.withPerson, person)
	return &domain.APIKey{ID: 1, Name: name, Prefix: prefix, CreatedBy: by}, nil
}
func (f *fakeKeyRepo) List(context.Context) ([]domain.APIKey, error) { return nil, nil }
func (f *fakeKeyRepo) Revoke(_ context.Context, id int64) error      { f.revoked = id; return nil }
func (f *fakeKeyRepo) CountActive(context.Context) (int, error)      { return f.active, nil }
func (f *fakeKeyRepo) FindActive(_ context.Context, hash string) (*domain.APIKeyPrincipal, error) {
	f.foundHash = hash
	if f.findErr != nil {
		return nil, f.findErr
	}
	return &domain.APIKeyPrincipal{KeyID: 1, AccountID: 2, Name: "bot"}, nil
}

func TestCreateKeyStoresOnlyTheHash(t *testing.T) {
	repo := &fakeKeyRepo{}
	svc := NewAPIKeyService(repo, newPeople())
	key, secret, err := svc.Create(context.Background(), "  sms bot ", "admin@example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, "mb_") || len(secret) < 40 {
		t.Errorf("unexpected key shape %q", secret)
	}
	got := repo.created[0]
	if got.name != "sms bot" || got.by != "admin@example.com" {
		t.Errorf("stored %+v", got)
	}
	if got.hash != hashKey(secret) || got.hash == secret || strings.Contains(got.hash, secret) {
		t.Error("only the hash may be stored")
	}
	if got.prefix != secret[:8] || key.Prefix != got.prefix {
		t.Errorf("prefix %q", got.prefix)
	}
	if len(got.hash) != 64 {
		t.Errorf("want a SHA-256 hex digest, got %q", got.hash)
	}
}

func TestEveryKeyIsDifferent(t *testing.T) {
	svc := NewAPIKeyService(&fakeKeyRepo{}, newPeople())
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		_, secret, err := svc.Create(context.Background(), "k", "a@example.com", nil)
		if err != nil || seen[secret] {
			t.Fatalf("duplicate or failed key: %v", err)
		}
		seen[secret] = true
	}
}

func TestCreateKeyValidation(t *testing.T) {
	svc := NewAPIKeyService(&fakeKeyRepo{}, newPeople())
	for _, name := range []string{"", "   ", strings.Repeat("x", MaxNameLen+1)} {
		_, _, err := svc.Create(context.Background(), name, "a@example.com", nil)
		var ve *domain.ValidationError
		if !errors.As(err, &ve) {
			t.Errorf("name %q: want a validation error, got %v", name, err)
		}
	}
}

func TestCreateKeyRefusesPastTheLimit(t *testing.T) {
	repo := &fakeKeyRepo{active: domain.MaxActiveAPIKeys}
	_, _, err := NewAPIKeyService(repo, newPeople()).Create(context.Background(), "one more", "a@example.com", nil)
	if !errors.Is(err, domain.ErrConflict) || len(repo.created) != 0 {
		t.Errorf("want a conflict and nothing stored, got %v", err)
	}
}

func TestAuthenticateLooksUpByHash(t *testing.T) {
	repo := &fakeKeyRepo{}
	svc := NewAPIKeyService(repo, newPeople())
	p, err := svc.Authenticate(context.Background(), "mb_abcdef")
	if err != nil || p.AccountID != 2 || repo.foundHash != hashKey("mb_abcdef") {
		t.Errorf("got %v %v (looked up %q)", p, err, repo.foundHash)
	}
}

func TestAuthenticateRejectsWhatIsNotAKeyWithoutTouchingTheDatabase(t *testing.T) {
	repo := &fakeKeyRepo{}
	svc := NewAPIKeyService(repo, newPeople())
	for _, s := range []string{"", "Bearer", "session-token", "MB_upper", "mb_" + strings.Repeat("a", 300)} {
		if _, err := svc.Authenticate(context.Background(), s); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%q: want not found, got %v", s, err)
		}
	}
	if repo.foundHash != "" {
		t.Error("the repository must not be asked about things that cannot be keys")
	}
}

func TestAuthenticateRevokedOrUnknownIsNotFound(t *testing.T) {
	repo := &fakeKeyRepo{findErr: domain.ErrNotFound}
	if _, err := NewAPIKeyService(repo, nil).Authenticate(context.Background(), "mb_gone"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestCreateKeyRecordsTheParticipant(t *testing.T) {
	repo := &fakeKeyRepo{}
	svc := NewAPIKeyService(repo, newPeople())
	if _, _, err := svc.Create(context.Background(), "maddy phone", "a@example.com", ptr64(2)); err != nil {
		t.Fatal(err)
	}
	if len(repo.withPerson) != 1 || repo.withPerson[0] == nil || *repo.withPerson[0] != 2 {
		t.Errorf("the participant must reach the repository, got %v", repo.withPerson)
	}
	// none is fine too
	if _, _, err := svc.Create(context.Background(), "shared", "a@example.com", nil); err != nil || repo.withPerson[1] != nil {
		t.Errorf("a key needs no participant: %v %v", err, repo.withPerson)
	}
}

func TestCreateKeyRefusesAParticipantOfAnotherAccountOrNone(t *testing.T) {
	for name, id := range map[string]int64{"unknown": 99, "zero": 0, "negative": -3} {
		repo := &fakeKeyRepo{}
		_, _, err := NewAPIKeyService(repo, newPeople()).Create(context.Background(), "k", "a@example.com", ptr64(id))
		var ve *domain.ValidationError
		if !errors.As(err, &ve) || ve.Fields["participantId"] == "" || len(repo.created) != 0 {
			t.Errorf("%s: want a participantId error and nothing stored, got %v", name, err)
		}
	}
}
