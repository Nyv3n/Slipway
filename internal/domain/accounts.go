package domain

import "time"

// Member is a person's role in a project, or a pending invitation by email.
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

// MemberCandidate is a person on the sign-in allow-list who could be added to a project: the name is
// empty until their first sign-in.
type MemberCandidate struct {
	Email string
	Name  string
}

// Pending reports whether the membership waits for the person's first sign-in.
func (m Member) Pending() bool { return m.AccountID == 0 }

// DeployToken is a per-project token for servers and CI, stored by hash.
type DeployToken struct {
	ID          int64
	ProjectID   int64
	ProjectName string
	Name        string
	Hint        string
	Scope       string
	CreatedBy   int64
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
