package domain

import (
	"context"
	"errors"
	"time"
)

// Account is the tenant every piece of data belongs to.
type Account struct {
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	ParticipantCount int       `json:"participantCount"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// ErrNoAccount is returned by repositories when the request carries no account context.
// The HTTP layer turns it into a 409 so an admin is asked to pick an account.
var ErrNoAccount = errors.New("no account selected")

// ErrForbidden is returned when the signed-in user may not do what they asked.
var ErrForbidden = errors.New("forbidden")

type ctxKey int

const (
	accountKey ctxKey = iota
	principalKey
)

// WithAccount returns a context scoped to one account. Every repository query reads it.
func WithAccount(ctx context.Context, accountID int64) context.Context {
	return context.WithValue(ctx, accountKey, accountID)
}

// AccountID returns the account the context is scoped to.
func AccountID(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(accountKey).(int64)
	return id, ok && id > 0
}

// Principal is the signed-in user behind a request.
type Principal struct {
	Email           string
	Name            string
	IsAdmin         bool
	ParticipantID   *int64 // set when the email belongs to a participant
	ParticipantName string
	// AccountID is the account the user is working in: always their own for a participant,
	// the currently selected one (possibly none yet) for an admin.
	AccountID *int64
}

func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey, p)
}

func PrincipalFrom(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(principalKey).(*Principal)
	return p, ok && p != nil
}

// Session is a stored login.
type Session struct {
	Email     string
	Name      string
	AccountID *int64 // the admin's selected account
	ExpiresAt time.Time
	// Participant is the participant whose email matches, if any.
	Participant *ParticipantLink
}

// ParticipantLink ties a login email to a participant and their account.
type ParticipantLink struct {
	ID        int64
	Name      string
	AccountID int64
}

// SessionRepository persists logins. Tokens are stored hashed.
type SessionRepository interface {
	Create(ctx context.Context, tokenHash, email, name string, accountID *int64, expires time.Time) error
	// Get returns ErrNotFound for unknown or expired sessions.
	Get(ctx context.Context, tokenHash string) (*Session, error)
	SetAccount(ctx context.Context, tokenHash string, accountID int64) error
	Delete(ctx context.Context, tokenHash string) error
	DeleteByEmail(ctx context.Context, email string) error
	DeleteExpired(ctx context.Context) error
	// FindParticipant looks a participant up by login email across all accounts.
	FindParticipant(ctx context.Context, email string) (*ParticipantLink, error)
}

// AccountRepository persists accounts. It is not scoped to an account.
type AccountRepository interface {
	List(ctx context.Context) ([]Account, error)
	Get(ctx context.Context, id int64) (*Account, error)
	Create(ctx context.Context, name string) (*Account, error)
	Update(ctx context.Context, id int64, name string) (*Account, error)
	// Delete removes the account and everything in it.
	Delete(ctx context.Context, id int64) error
}

// AccountService holds account business rules. All methods are for admins only; the
// HTTP layer enforces that.
type AccountService interface {
	List(ctx context.Context) ([]Account, error)
	Get(ctx context.Context, id int64) (*Account, error)
	Create(ctx context.Context, name string) (*Account, error)
	Update(ctx context.Context, id int64, name string) (*Account, error)
	// Delete requires confirmName to match the account's name, as a guard against
	// deleting the wrong account with a mistyped id.
	Delete(ctx context.Context, id int64, confirmName string) error
}
