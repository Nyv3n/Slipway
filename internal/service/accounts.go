package service

import (
	"context"
	"slices"
	"time"

	"publishermcp/internal/auth"
	"publishermcp/internal/domain"
)

// AccountStore persists accounts and sessions.
type AccountStore interface {
	SignIn(ctx context.Context, a domain.Account, makeAdmin bool, now time.Time) (domain.Account, bool, error)
	Account(ctx context.Context, id int64) (domain.Account, bool, error)
	ListAccounts(ctx context.Context) ([]domain.Account, error)
	UpdateAccount(ctx context.Context, id int64, admin, disabled *bool, now time.Time, audit domain.AuditEntry) (domain.Account, error)
	OrphanedProjects(ctx context.Context) ([]domain.ProjectRef, error)
	AccountRoles(ctx context.Context, accountID int64) (map[string]domain.Role, error)
	CreateSession(ctx context.Context, s domain.Session) error
	SessionAccount(ctx context.Context, hash [32]byte, now time.Time) (domain.Session, domain.Account, bool, error)
	TouchSession(ctx context.Context, hash [32]byte, seen, expires time.Time) error
	DeleteSession(ctx context.Context, hash [32]byte) error
	AdoptSingleUserData(ctx context.Context, email string, now time.Time) (int, error)
}

// Identity is a verified sign-in from the identity provider.
type Identity struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Groups        []string
}

// AccountsConfig is the sign-in policy (FR-103, FR-104).
type AccountsConfig struct {
	Allow       domain.AllowList
	AdminEmails []string
	// SessionIdle and SessionMax default to domain.SessionIdle and domain.SessionMax.
	SessionIdle, SessionMax time.Duration
}

// Accounts signs people in and manages accounts.
type Accounts struct {
	store  AccountStore
	cfg    AccountsConfig
	admins []string
	now    func() time.Time
}

// sessionTouchEvery throttles last-seen writes so reads stay write-free (research D14).
const sessionTouchEvery = time.Minute

// NewAccounts creates the accounts service.
func NewAccounts(store AccountStore, cfg AccountsConfig, now func() time.Time) *Accounts {
	if cfg.SessionIdle == 0 {
		cfg.SessionIdle = domain.SessionIdle
	}
	if cfg.SessionMax == 0 {
		cfg.SessionMax = domain.SessionMax
	}
	admins := make([]string, 0, len(cfg.AdminEmails))
	for _, e := range cfg.AdminEmails {
		admins = append(admins, domain.NormalizeEmail(e))
	}
	return &Accounts{store: store, cfg: cfg, admins: admins, now: nowFunc(now)}
}

// AdoptSingleUserData hands the projects of a single-user data directory to the first configured
// admin email (T172); it does nothing once done. It returns how many projects were adopted (-1:
// nothing to do).
func (s *Accounts) AdoptSingleUserData(ctx context.Context) (int, error) {
	if len(s.admins) == 0 {
		return -1, nil
	}
	return s.store.AdoptSingleUserData(ctx, s.admins[0], s.now().UTC())
}

// SignIn checks the allow-list, creates or updates the account and starts a session. It returns
// the session token for the cookie.
func (s *Accounts) SignIn(ctx context.Context, id Identity) (string, domain.Account, error) {
	email := domain.NormalizeEmail(id.Email)
	if !s.cfg.Allow.Allows(email, id.EmailVerified, id.Groups) {
		return "", domain.Account{}, domain.Forbidden("This account may not sign in. Ask an admin to add it to the sign-in allow-list.")
	}
	now := s.now().UTC()
	makeAdmin := id.EmailVerified && slices.Contains(s.admins, email)
	a, _, err := s.store.SignIn(ctx, domain.Account{Subject: id.Subject, Email: email, Name: id.Name}, makeAdmin, now)
	if err != nil {
		return "", a, err
	}
	if a.Disabled() {
		return "", a, domain.Forbidden("This account is disabled. Ask an admin to enable it.")
	}
	token, hash, err := auth.NewToken(auth.KindSession)
	if err != nil {
		return "", a, err
	}
	err = s.store.CreateSession(ctx, domain.Session{Hash: hash, AccountID: a.ID, CreatedAt: now, LastSeenAt: now,
		ExpiresAt: domain.SessionExpiry(now, now, s.cfg.SessionIdle, s.cfg.SessionMax)})
	return token, a, err
}

// Session resolves a session cookie to its person; ok is false for unknown, expired or disabled.
func (s *Accounts) Session(ctx context.Context, token string) (Principal, bool, error) {
	hash, ok := tokenHash(token, auth.KindSession)
	if !ok {
		return Principal{}, false, nil
	}
	now := s.now().UTC()
	sess, a, ok, err := s.store.SessionAccount(ctx, hash, now)
	if err != nil || !ok {
		return Principal{}, false, err
	}
	if now.Sub(sess.LastSeenAt) >= sessionTouchEvery {
		exp := domain.SessionExpiry(sess.CreatedAt, now, s.cfg.SessionIdle, s.cfg.SessionMax)
		if err := s.store.TouchSession(ctx, hash, now, exp); err != nil {
			return Principal{}, false, err
		}
	}
	return Principal{Kind: PersonPrincipal, AccountID: a.ID, Login: a.Email, Admin: a.Admin}, true, nil
}

// SignOut ends a session; unknown tokens are ignored.
func (s *Accounts) SignOut(ctx context.Context, token string) error {
	hash, ok := tokenHash(token, auth.KindSession)
	if !ok {
		return nil
	}
	return s.store.DeleteSession(ctx, hash)
}

// Me is the signed-in person with their project roles.
type Me struct {
	Account domain.Account
	Roles   map[string]domain.Role
}

// Me returns the caller's account and roles; only for people and their agents.
func (s *Accounts) Me(ctx context.Context, p Principal) (Me, error) {
	if p.AccountID == 0 {
		return Me{}, domain.Unauthorized("Sign in to see your account.")
	}
	a, ok, err := s.store.Account(ctx, p.AccountID)
	if err != nil {
		return Me{}, err
	}
	if !ok {
		return Me{}, domain.Unauthorized("Your account no longer exists.")
	}
	roles, err := s.store.AccountRoles(ctx, a.ID)
	return Me{Account: a, Roles: roles}, err
}

// List returns all accounts (admins).
func (s *Accounts) List(ctx context.Context, p Principal) ([]domain.Account, error) {
	if err := p.RequireAdmin(); err != nil {
		return nil, err
	}
	return s.store.ListAccounts(ctx)
}

// Update grants or removes the admin role and disables or enables an account (admins).
func (s *Accounts) Update(ctx context.Context, p Principal, id int64, admin, disabled *bool) (domain.Account, error) {
	if err := p.RequireAdmin(); err != nil {
		return domain.Account{}, err
	}
	if admin == nil && disabled == nil {
		return domain.Account{}, domain.Invalid(domain.ProblemInvalidInput, domain.RuleAccount, "body", "", "Send 'admin' and/or 'disabled'.")
	}
	details := map[string]any{}
	if admin != nil {
		details["admin"] = *admin
	}
	if disabled != nil {
		details["disabled"] = *disabled
	}
	now := s.now().UTC()
	return s.store.UpdateAccount(ctx, id, admin, disabled, now,
		domain.AuditEntry{At: now, Actor: p.Actor(), Action: "account.update", Details: details})
}

// Orphaned returns projects without an active maintainer (admins).
func (s *Accounts) Orphaned(ctx context.Context, p Principal) ([]domain.ProjectRef, error) {
	if err := p.RequireAdmin(); err != nil {
		return nil, err
	}
	return s.store.OrphanedProjects(ctx)
}

// tokenHash returns the hash of a well-formed token of the wanted kind.
func tokenHash(plain string, kind auth.TokenKind) ([32]byte, bool) {
	h, err := auth.RequireKind(plain, kind)
	return h, err == nil
}

// nowFunc defaults a nil clock to time.Now.
func nowFunc(now func() time.Time) func() time.Time {
	if now == nil {
		return time.Now
	}
	return now
}
