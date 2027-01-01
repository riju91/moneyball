package domain

import (
	"context"
	"strings"
	"time"
)

// Payment method types.
const (
	PMUPI        = "UPI"
	PMCash       = "CASH"
	PMNetBanking = "NET_BANKING"
	PMCreditCard = "CREDIT_CARD"
	PMDebitCard  = "DEBIT_CARD"
	PMWallet     = "WALLET"
	PMOther      = "OTHER"
)

// PaymentMethodTypes lists the valid payment method types, in display order.
var PaymentMethodTypes = []string{PMUPI, PMCash, PMNetBanking, PMCreditCard, PMDebitCard, PMWallet, PMOther}

func IsValidPaymentMethodType(t string) bool {
	for _, p := range PaymentMethodTypes {
		if p == t {
			return true
		}
	}
	return false
}

// IsCardType reports whether the type is a credit or debit card (needs bank and last 4 digits).
func IsCardType(t string) bool { return t == PMCreditCard || t == PMDebitCard }

var typeLabels = map[string]string{
	PMUPI: "UPI", PMCash: "Cash", PMNetBanking: "Net Banking", PMCreditCard: "Credit Card",
	PMDebitCard: "Debit Card", PMWallet: "Wallet", PMOther: "Other",
}

// PaymentMethodLabel builds the display name: the nickname, or "<bank> <type>",
// followed by "••<last4>" when the last four digits are known.
func PaymentMethodLabel(typ, nickname, bank, last4 string) string {
	base := strings.TrimSpace(nickname)
	if base == "" {
		base = strings.TrimSpace(strings.TrimSpace(bank) + " " + typeLabels[typ])
	}
	if last4 != "" {
		base += " ••" + last4
	}
	return base
}

// Participant is a person who can pay for expenses or own a payment method.
type Participant struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Email is the Google account the participant signs in with ("" = not linked yet).
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// PaymentMethod is a way of paying. Empty BankName/Last4/Nickname mean "not set".
// BelongsTo is nil for shared methods (cash, UPI, ...).
type PaymentMethod struct {
	ID         int64
	Type       string
	BankName   string
	Last4      string
	Nickname   string
	BelongsTo  *Ref
	ExpiryDate *time.Time
	IsActive   bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Label is the display name of the method.
func (p PaymentMethod) Label() string {
	return PaymentMethodLabel(p.Type, p.Nickname, p.BankName, p.Last4)
}

// PaymentMethodInput is the validated payload for create/update.
type PaymentMethodInput struct {
	Type        string
	BankName    string
	Last4       string
	Nickname    string
	BelongsToID *int64
	ExpiryDate  *time.Time
	IsActive    bool
}

// ParticipantInput is the validated payload for create/update. Email is lower-case, or "".
type ParticipantInput struct {
	Name  string
	Email string
}

// ParticipantRepository persists participants.
type ParticipantRepository interface {
	List(ctx context.Context) ([]Participant, error)
	Get(ctx context.Context, id int64) (*Participant, error)
	Create(ctx context.Context, in ParticipantInput) (*Participant, error)
	Update(ctx context.Context, id int64, in ParticipantInput) (*Participant, error)
	// Delete fails with a ConflictError while the participant owns payment methods, paid expenses or is an API key's payer.
	// It also ends the participant's login sessions.
	Delete(ctx context.Context, id int64) error
}

// ParticipantService holds participant business rules.
type ParticipantService interface {
	List(ctx context.Context) ([]Participant, error)
	Get(ctx context.Context, id int64) (*Participant, error)
	Create(ctx context.Context, in ParticipantInput) (*Participant, error)
	Update(ctx context.Context, id int64, in ParticipantInput) (*Participant, error)
	Delete(ctx context.Context, id int64) error
}

// PaymentMethodRepository persists payment methods.
type PaymentMethodRepository interface {
	// List returns all methods, or only active ones.
	List(ctx context.Context, activeOnly bool) ([]PaymentMethod, error)
	Get(ctx context.Context, id int64) (*PaymentMethod, error)
	Create(ctx context.Context, in PaymentMethodInput) (*PaymentMethod, error)
	Update(ctx context.Context, id int64, in PaymentMethodInput) (*PaymentMethod, error)
	// Delete fails with a ConflictError while expenses or series use the method.
	Delete(ctx context.Context, id int64) error
}

// PaymentMethodService holds payment method business rules.
type PaymentMethodService interface {
	List(ctx context.Context, activeOnly bool) ([]PaymentMethod, error)
	Get(ctx context.Context, id int64) (*PaymentMethod, error)
	Create(ctx context.Context, in PaymentMethodInput) (*PaymentMethod, error)
	Update(ctx context.Context, id int64, in PaymentMethodInput) (*PaymentMethod, error)
	Delete(ctx context.Context, id int64) error
}
