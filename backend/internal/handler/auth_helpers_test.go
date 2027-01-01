package handler

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"moneyball/backend/internal/auth"
	"moneyball/backend/internal/domain"
)

// Session tokens the fake authenticator knows.
const (
	tokUser        = "user-token"         // a participant of account 1
	tokAdmin       = "admin-token"        // an administrator working in account 1
	tokAdminNoAcct = "admin-noacct-token" // an administrator who has not picked an account
)

func i64(v int64) *int64 { return &v }

type fakeAuth struct {
	tokens     map[string]*domain.Principal
	loginErr   error
	logins     []auth.Identity
	loggedOut  []string
	selected   int64
	selectErr  error
	selectedBy string
}

func testAuth() *fakeAuth {
	return &fakeAuth{tokens: map[string]*domain.Principal{
		tokUser:        {Email: "riju@example.com", Name: "Riju", ParticipantID: i64(1), ParticipantName: "Riju", AccountID: i64(1)},
		tokAdmin:       {Email: "admin@example.com", Name: "Admin", IsAdmin: true, AccountID: i64(1)},
		tokAdminNoAcct: {Email: "admin@example.com", Name: "Admin", IsAdmin: true},
	}}
}

func (f *fakeAuth) Authenticate(_ context.Context, token string) (*domain.Principal, error) {
	if p, ok := f.tokens[token]; ok {
		cp := *p
		return &cp, nil
	}
	return nil, auth.ErrUnauthenticated
}

func (f *fakeAuth) Login(_ context.Context, id auth.Identity) (string, time.Time, error) {
	f.logins = append(f.logins, id)
	if f.loginErr != nil {
		return "", time.Time{}, f.loginErr
	}
	return "fresh-token", time.Now().Add(time.Hour), nil
}

func (f *fakeAuth) Logout(_ context.Context, token string) error {
	f.loggedOut = append(f.loggedOut, token)
	return nil
}

func (f *fakeAuth) SelectAccount(_ context.Context, token string, p *domain.Principal, id int64) error {
	if !p.IsAdmin {
		return domain.ErrForbidden
	}
	f.selected, f.selectedBy = id, token
	return f.selectErr
}

// fakeIdentity stands in for Google.
type fakeIdentity struct {
	state, nonce, verifier string
	exchangeErr            error
	who                    auth.Identity
}

func (f *fakeIdentity) AuthURL(_ context.Context, state, nonce, verifier string) (string, error) {
	f.state, f.nonce, f.verifier = state, nonce, verifier
	q := url.Values{"state": {state}, "nonce": {nonce}}
	return "https://idp.example/authorize?" + q.Encode(), nil
}

func (f *fakeIdentity) Exchange(_ context.Context, code, verifier, nonce string) (*auth.Identity, error) {
	if f.exchangeErr != nil {
		return nil, f.exchangeErr
	}
	if code != "good-code" || verifier != f.verifier || nonce != f.nonce {
		return nil, errors.New("bad exchange")
	}
	id := f.who
	return &id, nil
}

// fakeAccounts is an in-memory account service.
type fakeAccounts struct {
	accounts map[int64]*domain.Account
	deleted  []int64
	err      error
}

func newFakeAccounts() *fakeAccounts {
	return &fakeAccounts{accounts: map[int64]*domain.Account{1: {ID: 1, Name: "Home", ParticipantCount: 2}, 2: {ID: 2, Name: "Other"}}}
}

func (f *fakeAccounts) List(context.Context) ([]domain.Account, error) {
	return []domain.Account{*f.accounts[1], *f.accounts[2]}, f.err
}
func (f *fakeAccounts) Get(_ context.Context, id int64) (*domain.Account, error) {
	if a, ok := f.accounts[id]; ok {
		return a, f.err
	}
	return nil, domain.ErrNotFound
}
func (f *fakeAccounts) Create(_ context.Context, name string) (*domain.Account, error) {
	if f.err != nil {
		return nil, f.err
	}
	a := &domain.Account{ID: 3, Name: strings.TrimSpace(name)}
	f.accounts[3] = a
	return a, nil
}
func (f *fakeAccounts) Update(_ context.Context, id int64, name string) (*domain.Account, error) {
	a, err := f.Get(context.Background(), id)
	if err != nil {
		return nil, err
	}
	a.Name = name
	return a, nil
}
func (f *fakeAccounts) Delete(_ context.Context, id int64, confirm string) error {
	a, err := f.Get(context.Background(), id)
	if err != nil {
		return err
	}
	if confirm != a.Name {
		return domain.NewValidationError()
	}
	f.deleted = append(f.deleted, id)
	return f.err
}
