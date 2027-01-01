package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"moneyball/backend/internal/domain"
)

// memSessions is an in-memory SessionRepository with a participant directory.
type memSessions struct {
	sessions     map[string]*domain.Session // by token hash
	participants map[string]*domain.ParticipantLink
	setAccount   map[string]int64
	deleted      []string
	expiredSwept int
	createErr    error
}

func newMem() *memSessions {
	return &memSessions{
		sessions: map[string]*domain.Session{}, setAccount: map[string]int64{},
		participants: map[string]*domain.ParticipantLink{
			"riju@example.com":  {ID: 1, Name: "Riju", AccountID: 10},
			"maddy@example.com": {ID: 2, Name: "Maddy", AccountID: 10},
			"sam@example.com":   {ID: 3, Name: "Sam", AccountID: 20},
		},
	}
}

func (m *memSessions) Create(_ context.Context, hash, email, name string, acct *int64, exp time.Time) error {
	if m.createErr != nil {
		return m.createErr
	}
	m.sessions[hash] = &domain.Session{Email: email, Name: name, AccountID: acct, ExpiresAt: exp, Participant: m.participants[email]}
	return nil
}
func (m *memSessions) Get(_ context.Context, hash string) (*domain.Session, error) {
	s, ok := m.sessions[hash]
	if !ok || !s.ExpiresAt.After(time.Now()) {
		return nil, domain.ErrNotFound
	}
	cp := *s
	cp.Participant = m.participants[s.Email] // resolved live, like the SQL join
	return &cp, nil
}
func (m *memSessions) SetAccount(_ context.Context, hash string, id int64) error {
	if _, ok := m.sessions[hash]; !ok {
		return domain.ErrNotFound
	}
	if id == 404 {
		return domain.ErrConflict // what a foreign-key violation maps to
	}
	m.sessions[hash].AccountID = &id
	m.setAccount[hash] = id
	return nil
}
func (m *memSessions) Delete(_ context.Context, hash string) error {
	delete(m.sessions, hash)
	m.deleted = append(m.deleted, hash)
	return nil
}
func (m *memSessions) DeleteByEmail(context.Context, string) error { return nil }
func (m *memSessions) DeleteExpired(context.Context) error         { m.expiredSwept++; return nil }
func (m *memSessions) FindParticipant(_ context.Context, email string) (*domain.ParticipantLink, error) {
	return m.participants[email], nil
}

func newService(m *memSessions) *Service {
	return NewService(m, []string{"Admin@Example.com", " boss@example.com "}, time.Hour)
}

func TestLoginRefusesUnknownGoogleAccounts(t *testing.T) {
	m := newMem()
	s := newService(m)
	for _, e := range []string{"stranger@gmail.com", "", "  ", "riju@example.org"} {
		if _, _, err := s.Login(context.Background(), Identity{Email: e}); !errors.Is(err, ErrNotAuthorized) {
			t.Errorf("%q must be refused: %v", e, err)
		}
	}
	if len(m.sessions) != 0 {
		t.Errorf("no session may exist: %v", m.sessions)
	}
}

func TestLoginAdmitsParticipantsAndAdminsCaseInsensitively(t *testing.T) {
	m := newMem()
	s := newService(m)
	for _, e := range []string{"riju@example.com", "  Riju@Example.COM ", "ADMIN@example.com", "boss@example.com"} {
		tok, exp, err := s.Login(context.Background(), Identity{Email: e, Name: " Someone "})
		if err != nil || len(tok) < 40 || !exp.After(time.Now().Add(59*time.Minute)) {
			t.Errorf("%q: token=%q exp=%v err=%v", e, tok, exp, err)
		}
	}
	if m.expiredSwept != 4 {
		t.Errorf("expired sessions should be swept on login: %d", m.expiredSwept)
	}
}

func TestTokensAreRandomAndOnlyTheirHashIsStored(t *testing.T) {
	m := newMem()
	s := newService(m)
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		tok, _, err := s.Login(context.Background(), Identity{Email: "riju@example.com"})
		if err != nil || seen[tok] {
			t.Fatalf("token reuse or error: %v", err)
		}
		seen[tok] = true
		if _, plain := m.sessions[tok]; plain {
			t.Fatal("the raw token must never be the stored key")
		}
		if _, ok := m.sessions[hashToken(tok)]; !ok || len(hashToken(tok)) != 64 {
			t.Fatal("session should be stored under the SHA-256 of the token")
		}
	}
}

func TestParticipantIsPinnedToTheirAccount(t *testing.T) {
	m := newMem()
	s := newService(m)
	tok, _, _ := s.Login(context.Background(), Identity{Email: "riju@example.com", Name: "Riju Mukherjee"})
	p, err := s.Authenticate(context.Background(), tok)
	if err != nil || p.IsAdmin || p.AccountID == nil || *p.AccountID != 10 || p.ParticipantID == nil || *p.ParticipantID != 1 ||
		p.Email != "riju@example.com" || p.Name != "Riju Mukherjee" {
		t.Fatalf("%+v %v", p, err)
	}
	// even a tampered session row cannot move a participant to another account
	m.sessions[hashToken(tok)].AccountID = i64(20)
	if p, _ := s.Authenticate(context.Background(), tok); *p.AccountID != 10 {
		t.Errorf("a participant's account comes from the participant, not the session: %d", *p.AccountID)
	}
	// and they cannot pick one
	p, _ = s.Authenticate(context.Background(), tok)
	if err := s.SelectAccount(context.Background(), tok, p, 20); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("participants cannot switch: %v", err)
	}
	if len(m.setAccount) != 0 {
		t.Error("nothing may be written")
	}
}

func TestAdminSelectsAccounts(t *testing.T) {
	m := newMem()
	s := newService(m)
	ctx := context.Background()
	tok, _, _ := s.Login(ctx, Identity{Email: "admin@example.com"})
	p, err := s.Authenticate(ctx, tok)
	if err != nil || !p.IsAdmin || p.AccountID != nil || p.ParticipantID != nil {
		t.Fatalf("a fresh admin has no account yet: %+v %v", p, err)
	}
	if err := s.SelectAccount(ctx, tok, p, 20); err != nil {
		t.Fatal(err)
	}
	if p, _ = s.Authenticate(ctx, tok); p.AccountID == nil || *p.AccountID != 20 {
		t.Errorf("selected account not applied: %+v", p)
	}
	if err := s.SelectAccount(ctx, tok, p, 404); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("an unknown account is not found: %v", err)
	}
}

func TestAdminWhoIsAlsoAParticipantStartsInTheirOwnAccount(t *testing.T) {
	m := newMem()
	m.participants["admin@example.com"] = &domain.ParticipantLink{ID: 7, Name: "Admin", AccountID: 20}
	s := newService(m)
	tok, _, _ := s.Login(context.Background(), Identity{Email: "admin@example.com"})
	p, _ := s.Authenticate(context.Background(), tok)
	if !p.IsAdmin || p.AccountID == nil || *p.AccountID != 20 || p.ParticipantID == nil {
		t.Errorf("%+v", p)
	}
	if err := s.SelectAccount(context.Background(), tok, p, 10); err != nil {
		t.Fatal(err)
	}
	if p, _ = s.Authenticate(context.Background(), tok); *p.AccountID != 10 {
		t.Errorf("admins may roam: %d", *p.AccountID)
	}
}

func TestAuthenticateRejectsBadTokens(t *testing.T) {
	m := newMem()
	s := newService(m)
	for _, tok := range []string{"", "nope", strings.Repeat("a", 43)} {
		if _, err := s.Authenticate(context.Background(), tok); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("%q: %v", tok, err)
		}
	}
	// an expired session is refused
	tok, _, _ := s.Login(context.Background(), Identity{Email: "riju@example.com"})
	m.sessions[hashToken(tok)].ExpiresAt = time.Now().Add(-time.Second)
	if _, err := s.Authenticate(context.Background(), tok); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("expired: %v", err)
	}
}

// Removing a participant or an admin cuts them off on their very next request.
func TestAccessIsRevokedImmediately(t *testing.T) {
	m := newMem()
	s := newService(m)
	ctx := context.Background()
	tok, _, _ := s.Login(ctx, Identity{Email: "maddy@example.com"})
	if _, err := s.Authenticate(ctx, tok); err != nil {
		t.Fatal(err)
	}
	delete(m.participants, "maddy@example.com") // the admin removed Maddy
	if _, err := s.Authenticate(ctx, tok); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("a removed participant must be locked out: %v", err)
	}
	if len(m.deleted) != 1 {
		t.Errorf("the dead session should be deleted: %v", m.deleted)
	}

	adminTok, _, _ := s.Login(ctx, Identity{Email: "boss@example.com"})
	s2 := NewService(m, []string{"admin@example.com"}, time.Hour) // boss removed from the admin list
	if _, err := s2.Authenticate(ctx, adminTok); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("a demoted admin must be locked out: %v", err)
	}
}

func TestLogout(t *testing.T) {
	m := newMem()
	s := newService(m)
	ctx := context.Background()
	tok, _, _ := s.Login(ctx, Identity{Email: "riju@example.com"})
	if err := s.Logout(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, tok); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("a logged-out token must stop working: %v", err)
	}
	if err := s.Logout(ctx, ""); err != nil {
		t.Errorf("logging out twice is fine: %v", err)
	}
}

func TestLoginPropagatesStoreFailures(t *testing.T) {
	m := newMem()
	m.createErr = errors.New("db down")
	if _, _, err := newService(m).Login(context.Background(), Identity{Email: "riju@example.com"}); err == nil || errors.Is(err, ErrNotAuthorized) {
		t.Errorf("want the store error, got %v", err)
	}
}

func TestDefaultSessionLifetime(t *testing.T) {
	if got := NewService(newMem(), nil, 0).TTL(); got != 7*24*time.Hour {
		t.Errorf("default TTL %v", got)
	}
}

func i64(v int64) *int64 { return &v }
