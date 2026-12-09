package domain

import "time"

// Account is a person who signed in through the identity provider (FR-103).
type Account struct {
	ID          int64
	Subject     string // issuer + " " + sub
	Email       string
	Name        string
	Admin       bool
	CreatedAt   time.Time
	LastLoginAt time.Time
	DisabledAt  time.Time // zero while active
}

// Disabled reports whether the account was disabled.
func (a Account) Disabled() bool { return !a.DisabledAt.IsZero() }

// Login is the audit name of the account.
func (a Account) Login() string { return a.Email }

// Session is a signed-in browser session (FR-104), stored by hash.
type Session struct {
	Hash       [32]byte
	AccountID  int64
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

// SessionExpiry returns when a session created at created and last seen at seen ends.
func SessionExpiry(created, seen time.Time, idle, maxAge time.Duration) time.Time {
	e := seen.Add(idle)
	if m := created.Add(maxAge); m.Before(e) {
		return m
	}
	return e
}

// Member is a person's role in a project, or a pending invitation by email (FR-106).
type Member struct {
	ID        int64
	ProjectID int64
	AccountID int64 // 0 while pending
	Email     string
	Name      string
	Role      Role
	Disabled  bool // the account is disabled
	AddedBy   string
	AddedAt   time.Time
	ExpiresAt time.Time // pending invitations only
}

// Pending reports whether the membership waits for the person's first sign-in.
func (m Member) Pending() bool { return m.AccountID == 0 }

// DeployToken is a per-project token for servers and CI (FR-108), stored by hash.
type DeployToken struct {
	ID          int64
	ProjectID   int64
	ProjectName string
	Name        string
	Hint        string
	Scope       string
	CreatedBy   int64 // 0 for migrated project tokens
	CreatorName string
	CreatedAt   time.Time
	ExpiresAt   time.Time
	LastUsedAt  time.Time
	RevokedAt   time.Time
}

// ProjectRef identifies a project in access lists.
type ProjectRef struct {
	ID          int64
	Name        string
	DisplayName string
}
