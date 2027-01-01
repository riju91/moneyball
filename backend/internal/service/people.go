package service

import (
	"context"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"moneyball/backend/internal/domain"
)

const (
	MaxNameLen = 100
	// MaxFutureExpiryYears bounds a card expiry date to something plausible.
	maxExpiryYears = 30
)

type participantService struct{ repo domain.ParticipantRepository }

func NewParticipantService(r domain.ParticipantRepository) domain.ParticipantService {
	return &participantService{repo: r}
}

func cleanName(name string) (string, error) {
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

func (s *participantService) List(ctx context.Context) ([]domain.Participant, error) {
	return s.repo.List(ctx)
}

func (s *participantService) Get(ctx context.Context, id int64) (*domain.Participant, error) {
	return s.repo.Get(ctx, id)
}

// cleanParticipant validates a participant payload. The email is the Google account the
// person signs in with: optional, normalised to lower case, and a bare address.
func cleanParticipant(in domain.ParticipantInput) (domain.ParticipantInput, error) {
	name, nameErr := cleanName(in.Name)
	ve := domain.NewValidationError()
	if nameErr != nil {
		if v, ok := nameErr.(*domain.ValidationError); ok {
			for k, m := range v.Fields {
				ve.Add(k, m)
			}
		}
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email != "" {
		addr, err := mail.ParseAddress(email)
		if err != nil || addr.Address != email || !strings.Contains(email, "@") || len(email) > 254 {
			ve.Add("email", "enter a valid email address, e.g. name@gmail.com")
		}
	}
	if len(ve.Fields) > 0 {
		return domain.ParticipantInput{}, ve
	}
	return domain.ParticipantInput{Name: name, Email: email}, nil
}

func (s *participantService) Create(ctx context.Context, in domain.ParticipantInput) (*domain.Participant, error) {
	in, err := cleanParticipant(in)
	if err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, in)
}

func (s *participantService) Update(ctx context.Context, id int64, in domain.ParticipantInput) (*domain.Participant, error) {
	in, err := cleanParticipant(in)
	if err != nil {
		return nil, err
	}
	return s.repo.Update(ctx, id, in)
}

func (s *participantService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

type paymentMethodService struct {
	repo   domain.PaymentMethodRepository
	people domain.ParticipantRepository
}

func NewPaymentMethodService(r domain.PaymentMethodRepository, p domain.ParticipantRepository) domain.PaymentMethodService {
	return &paymentMethodService{repo: r, people: p}
}

var last4Re = regexp.MustCompile(`^\d{4}$`)

func (s *paymentMethodService) validate(ctx context.Context, in *domain.PaymentMethodInput) error {
	ve := domain.NewValidationError()
	in.BankName = strings.TrimSpace(in.BankName)
	in.Nickname = strings.TrimSpace(in.Nickname)
	in.Last4 = strings.TrimSpace(in.Last4)

	if !domain.IsValidPaymentMethodType(in.Type) {
		ve.Add("type", fmt.Sprintf("must be one of %v", domain.PaymentMethodTypes))
	}
	if domain.IsCardType(in.Type) {
		if in.BankName == "" {
			ve.Add("bankName", "bank name is required for cards")
		}
		// the last four digits are optional; when given they must be exactly four digits
		if in.Last4 != "" && !last4Re.MatchString(in.Last4) {
			ve.Add("last4", "must be exactly 4 digits")
		}
	} else if in.Last4 != "" {
		ve.Add("last4", "last 4 digits apply to cards only")
	}
	if len([]rune(in.BankName)) > MaxNameLen {
		ve.Add("bankName", fmt.Sprintf("must be at most %d characters", MaxNameLen))
	}
	if len([]rune(in.Nickname)) > MaxNameLen {
		ve.Add("nickname", fmt.Sprintf("must be at most %d characters", MaxNameLen))
	}
	if in.ExpiryDate != nil && in.ExpiryDate.After(time.Now().AddDate(maxExpiryYears, 0, 0)) {
		ve.Add("expiryDate", "expiry date is too far in the future")
	}
	if in.BelongsToID != nil {
		if *in.BelongsToID <= 0 {
			ve.Add("belongsToId", "invalid participant")
		} else if _, err := s.people.Get(ctx, *in.BelongsToID); err != nil {
			if err != domain.ErrNotFound {
				return err
			}
			ve.Add("belongsToId", "participant does not exist")
		}
	}
	if ve.HasErrors() {
		return ve
	}
	return nil
}

func (s *paymentMethodService) List(ctx context.Context, activeOnly bool) ([]domain.PaymentMethod, error) {
	return s.repo.List(ctx, activeOnly)
}

func (s *paymentMethodService) Get(ctx context.Context, id int64) (*domain.PaymentMethod, error) {
	return s.repo.Get(ctx, id)
}

func (s *paymentMethodService) Create(ctx context.Context, in domain.PaymentMethodInput) (*domain.PaymentMethod, error) {
	if err := s.validate(ctx, &in); err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, in)
}

func (s *paymentMethodService) Update(ctx context.Context, id int64, in domain.PaymentMethodInput) (*domain.PaymentMethod, error) {
	if err := s.validate(ctx, &in); err != nil {
		return nil, err
	}
	return s.repo.Update(ctx, id, in)
}

func (s *paymentMethodService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}
