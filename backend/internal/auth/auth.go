// Package auth signs people in with Google (OpenID Connect) and keeps server-side sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"moneyball/backend/internal/domain"
)

var (
	// ErrNotAuthorized: the Google account is valid but is neither an admin nor a participant.
	ErrNotAuthorized = errors.New("this Google account has not been added to Moneyball")
	// ErrUnauthenticated: no valid session.
	ErrUnauthenticated = errors.New("not signed in")
)

// Identity is a verified Google account.
type Identity struct {
	Email string
	Name  string
}

// IdentityProvider talks to the identity provider (Google).
type IdentityProvider interface {
	// AuthURL returns where to send the browser to sign in. verifier is the PKCE secret.
	AuthURL(ctx context.Context, state, nonce, verifier string) (string, error)
	// Exchange trades the authorization code for a verified identity.
	Exchange(ctx context.Context, code, verifier, nonce string) (*Identity, error)
}

// Service decides who may sign in and manages their sessions.
type Service struct {
	sessions domain.SessionRepository
	admins   map[string]bool
	ttl      time.Duration
	now      func() time.Time
}

// NewService builds the service. adminEmails are matched case-insensitively.
func NewService(sessions domain.SessionRepository, adminEmails []string, ttl time.Duration) *Service {
	admins := map[string]bool{}
	for _, e := range adminEmails {
		if e = normEmail(e); e != "" {
			admins[e] = true
		}
	}
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	return &Service{sessions: sessions, admins: admins, ttl: ttl, now: time.Now}
}

func normEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// TTL is how long a session lasts.
func (s *Service) TTL() time.Duration { return s.ttl }

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Login creates a session for a verified Google identity, or refuses with ErrNotAuthorized
// when the address is neither an admin's nor a participant's. The returned token goes into
// the cookie; only its hash is stored.
func (s *Service) Login(ctx context.Context, id Identity) (string, time.Time, error) {
	email := normEmail(id.Email)
	if email == "" {
		return "", time.Time{}, ErrNotAuthorized
	}
	link, err := s.sessions.FindParticipant(ctx, email)
	if err != nil {
		return "", time.Time{}, err
	}
	if !s.admins[email] && link == nil {
		return "", time.Time{}, ErrNotAuthorized
	}
	var account *int64
	if link != nil { // an admin who is also a participant starts in their own account
		a := link.AccountID
		account = &a
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires := s.now().Add(s.ttl)
	if err := s.sessions.Create(ctx, hashToken(token), email, strings.TrimSpace(id.Name), account, expires); err != nil {
		return "", time.Time{}, err
	}
	_ = s.sessions.DeleteExpired(ctx) // housekeeping; a failure here must not block a login
	return token, expires, nil
}

// Authenticate resolves a cookie token to the signed-in user. Access is re-evaluated on every
// request, so removing a participant or an admin takes effect immediately.
func (s *Service) Authenticate(ctx context.Context, token string) (*domain.Principal, error) {
	if token == "" {
		return nil, ErrUnauthenticated
	}
	sess, err := s.sessions.Get(ctx, hashToken(token))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, ErrUnauthenticated
		}
		return nil, err
	}
	p := &domain.Principal{Email: sess.Email, Name: sess.Name, IsAdmin: s.admins[sess.Email]}
	if sess.Participant != nil {
		id := sess.Participant.ID
		p.ParticipantID, p.ParticipantName = &id, sess.Participant.Name
	}
	switch {
	case p.IsAdmin:
		p.AccountID = sess.AccountID
		if p.AccountID == nil && sess.Participant != nil {
			a := sess.Participant.AccountID
			p.AccountID = &a
		}
	case sess.Participant != nil:
		a := sess.Participant.AccountID
		p.AccountID = &a
	default:
		// no longer an admin and no longer a participant: the session is dead
		_ = s.sessions.Delete(ctx, hashToken(token))
		return nil, ErrUnauthenticated
	}
	return p, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.sessions.Delete(ctx, hashToken(token))
}

// SelectAccount sets the account an admin is working in.
func (s *Service) SelectAccount(ctx context.Context, token string, p *domain.Principal, accountID int64) error {
	if !p.IsAdmin {
		return domain.ErrForbidden
	}
	err := s.sessions.SetAccount(ctx, hashToken(token), accountID)
	if errors.Is(err, domain.ErrConflict) { // unknown account
		return domain.ErrNotFound
	}
	return err
}
