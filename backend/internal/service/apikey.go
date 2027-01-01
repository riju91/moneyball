package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"moneyball/backend/internal/domain"
)

const (
	// APIKeyPrefix starts every key, so it can be spotted in logs and secret scanners.
	APIKeyPrefix = "mb_"
	maxKeyLen    = 200
	listedPrefix = 8 // how much of a key the list shows to tell keys apart
)

type apiKeyService struct {
	repo   domain.APIKeyRepository
	people domain.ParticipantRepository
}

func NewAPIKeyService(r domain.APIKeyRepository, people domain.ParticipantRepository) domain.APIKeyService {
	return &apiKeyService{repo: r, people: people}
}

func hashKey(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func (s *apiKeyService) Create(ctx context.Context, name, createdBy string, participantID *int64) (*domain.APIKey, string, error) {
	name = strings.TrimSpace(name)
	ve := domain.NewValidationError()
	switch {
	case name == "":
		ve.Add("name", "name is required")
	case len([]rune(name)) > MaxNameLen:
		ve.Add("name", fmt.Sprintf("must be at most %d characters", MaxNameLen))
	}
	if participantID != nil {
		// a participant of this account (the repository is scoped to it), so a key can never name somebody else's
		if *participantID <= 0 {
			ve.Add("participantId", "choose a participant")
		} else if _, err := s.people.Get(ctx, *participantID); errors.Is(err, domain.ErrNotFound) {
			ve.Add("participantId", "participant does not exist")
		} else if err != nil {
			return nil, "", err
		}
	}
	if ve.HasErrors() {
		return nil, "", ve
	}
	n, err := s.repo.CountActive(ctx)
	if err != nil {
		return nil, "", err
	}
	if n >= domain.MaxActiveAPIKeys {
		return nil, "", &domain.ConflictError{Msg: fmt.Sprintf(
			"this account already has %d active API keys: revoke one you no longer use first", domain.MaxActiveAPIKeys)}
	}
	raw := make([]byte, 32) // 256 bits from the system's secure random source
	if _, err := rand.Read(raw); err != nil {
		return nil, "", err
	}
	secret := APIKeyPrefix + base64.RawURLEncoding.EncodeToString(raw)
	key, err := s.repo.Create(ctx, name, secret[:listedPrefix], hashKey(secret), createdBy, participantID)
	if err != nil {
		return nil, "", err
	}
	return key, secret, nil
}

func (s *apiKeyService) List(ctx context.Context) ([]domain.APIKey, error) { return s.repo.List(ctx) }

func (s *apiKeyService) Revoke(ctx context.Context, id int64) error { return s.repo.Revoke(ctx, id) }

func (s *apiKeyService) Authenticate(ctx context.Context, secret string) (*domain.APIKeyPrincipal, error) {
	if !strings.HasPrefix(secret, APIKeyPrefix) || len(secret) > maxKeyLen {
		return nil, domain.ErrNotFound
	}
	return s.repo.FindActive(ctx, hashKey(secret))
}
