package domain

import (
	"context"
	"time"
)

// Draft statuses. Only PENDING drafts are shown for review; the other two are tombstones that
// keep an (source, external id) pair taken, so a retrying app cannot bring a draft back.
const (
	DraftPending   = "PENDING"
	DraftApproved  = "APPROVED"
	DraftDiscarded = "DISCARDED"

	// MaxPendingDrafts stops a runaway (or stolen) key from filling an account's review list.
	MaxPendingDrafts = 1000
	// MaxActiveAPIKeys is the most unrevoked keys one account may have.
	MaxActiveAPIKeys = 20

	MaxSourceLen     = 64
	MaxExternalIDLen = 200
	MaxHintLen       = 200
)

// DraftHints are the names another app sent that matched nothing in the account. They are
// shown to the reviewer, who picks the right category, payment method or payer.
type DraftHints struct {
	Category      string `json:"category,omitempty"`
	Subcategory   string `json:"subcategory,omitempty"`
	PaymentMethod string `json:"paymentMethod,omitempty"`
	PaidBy        string `json:"paidBy,omitempty"`
}

// Draft is an expense waiting for review. Amounts are in paise.
type Draft struct {
	ID            int64
	Date          time.Time
	AmountPaise   int64
	Category      *Ref // nil = not set yet
	Subcategory   *Ref
	PaymentMethod *Ref
	PaidBy        *Ref
	Description   string
	Source        string
	ExternalID    string // "" = the other app did not send one
	Hints         DraftHints
	Status        string
	ExpenseID     *int64 // the expense an approved draft became
	APIKeyID      *int64 // the key that created it
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Ready reports whether the draft has what an expense needs (a category and a subcategory).
func (d *Draft) Ready() bool { return d.Category != nil && d.Subcategory != nil }

// DraftSubmission is what another app sends. Every reference may be an id or a name. A name
// that matches nothing is not an error: it is kept as a hint.
type DraftSubmission struct {
	Date            time.Time
	AmountPaise     int64
	CategoryID      *int64
	Category        string
	SubcategoryID   *int64
	Subcategory     string
	PaymentMethodID *int64
	PaymentMethod   string
	// PaymentMethodType (and, for cards, PaymentMethodLast4) is a second way to name a method when
	// the sender knows what kind it was but not what it is called, e.g. a credit card ending 1234.
	PaymentMethodType  string
	PaymentMethodLast4 string
	PaidByID           *int64
	PaidBy             string
	Description        string
	Source             string
	ExternalID         string
	APIKeyID           *int64
}

// DraftInput is a draft ready to store: references already resolved to ids.
type DraftInput struct {
	Date            time.Time
	AmountPaise     int64
	CategoryID      *int64
	SubcategoryID   *int64
	PaymentMethodID *int64
	PaidByID        *int64
	Description     string
	Source          string
	ExternalID      string
	Hints           DraftHints
	APIKeyID        *int64
}

// DraftEdit is what a reviewer changes. Category, subcategory, payment method and payer stay
// optional while a draft is being worked on.
type DraftEdit struct {
	Date            time.Time
	AmountPaise     int64
	CategoryID      *int64
	SubcategoryID   *int64
	PaymentMethodID *int64
	PaidByID        *int64
	Description     string
}

// DraftPage is one page of pending drafts.
type DraftPage struct {
	Items []Draft
	Total int
}

// DraftRepository persists drafts, always inside the account of the context.
type DraftRepository interface {
	// Create stores the draft. If the account already has one with the same source and
	// external id (any status), that one is returned and created is false.
	Create(ctx context.Context, in DraftInput) (d *Draft, created bool, err error)
	// Get returns a draft of any status.
	Get(ctx context.Context, id int64) (*Draft, error)
	// List returns pending drafts, newest date first.
	List(ctx context.Context, page, pageSize int) (*DraftPage, error)
	// Update changes a pending draft; any other draft is ErrNotFound.
	Update(ctx context.Context, id int64, in DraftEdit) (*Draft, error)
	// Discard turns a pending draft into a DISCARDED tombstone.
	Discard(ctx context.Context, id int64) error
	// Approve copies a pending draft into expenses and turns it into an APPROVED tombstone,
	// atomically. It returns the new expense id, or a ValidationError naming what is missing.
	Approve(ctx context.Context, id int64) (expenseID int64, err error)
	// CountPending is the number of pending drafts in the account.
	CountPending(ctx context.Context) (int, error)
}

// DraftService holds the draft rules.
type DraftService interface {
	// Submit creates a draft for an outside app; created is false when the app sent an
	// external id the account already knows.
	Submit(ctx context.Context, in DraftSubmission) (d *Draft, created bool, err error)
	// GetOwn returns a draft of any status, but only one created by the given key.
	GetOwn(ctx context.Context, id, apiKeyID int64) (*Draft, error)
	List(ctx context.Context, page, pageSize int) (*DraftPage, error)
	// Get returns a pending draft.
	Get(ctx context.Context, id int64) (*Draft, error)
	Update(ctx context.Context, id int64, in DraftEdit) (*Draft, error)
	Discard(ctx context.Context, id int64) error
	// Approve turns the draft into an expense and returns it.
	Approve(ctx context.Context, id int64) (*Expense, error)
}

// ---- API keys ----

// APIKey is a key as listed: never the key itself.
type APIKey struct {
	ID         int64
	Name       string
	Prefix     string
	CreatedBy  string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	// Participant is who the drafts this key sends are paid by, when the sender does not say: nil for none.
	ParticipantID   *int64
	ParticipantName string
}

// APIKeyPrincipal is who a valid key stands for.
type APIKeyPrincipal struct {
	KeyID     int64
	AccountID int64
	Name      string
	// ParticipantID is the key's participant, or nil.
	ParticipantID *int64
}

const apiKeyCtx ctxKey = 100

func WithAPIKey(ctx context.Context, p *APIKeyPrincipal) context.Context {
	return context.WithValue(ctx, apiKeyCtx, p)
}

func APIKeyFrom(ctx context.Context) (*APIKeyPrincipal, bool) {
	p, ok := ctx.Value(apiKeyCtx).(*APIKeyPrincipal)
	return p, ok && p != nil
}

// APIKeyRepository persists keys.
type APIKeyRepository interface {
	// Create, List, Revoke and CountActive work in the account of the context.
	Create(ctx context.Context, name, prefix, keyHash, createdBy string, participantID *int64) (*APIKey, error)
	List(ctx context.Context) ([]APIKey, error)
	// Revoke deletes the key: ErrNotFound for an unknown one, including one already revoked.
	Revoke(ctx context.Context, id int64) error
	CountActive(ctx context.Context) (int, error)
	// FindActive looks a key up by hash in every account (the caller is not signed in yet).
	// Revoked (deleted) or unknown keys are ErrNotFound. It also notes the time of use.
	FindActive(ctx context.Context, keyHash string) (*APIKeyPrincipal, error)
}

// APIKeyService creates keys and recognises them.
type APIKeyService interface {
	// Create returns the key itself exactly once: it cannot be read back. participantID, when given, must be
	// a participant of the account (400 on participantId otherwise).
	Create(ctx context.Context, name, createdBy string, participantID *int64) (key *APIKey, secret string, err error)
	List(ctx context.Context) ([]APIKey, error)
	Revoke(ctx context.Context, id int64) error
	// Authenticate resolves a presented key; unknown and revoked keys are ErrNotFound.
	Authenticate(ctx context.Context, secret string) (*APIKeyPrincipal, error)
}
