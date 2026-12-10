package domain

import (
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Access rules of the hosted service (FR-102-FR-111, research D15). Everything here is pure: the
// service loads who the caller is and their role in the project, then asks Allowed.

// Role is a person's role in one project (FR-106).
type Role string

// Roles. RoleNone means no membership.
const (
	RoleNone       Role = ""
	RoleViewer     Role = "viewer"
	RoleMaintainer Role = "maintainer"
)

// Visibility says who may read a project (FR-105).
type Visibility string

// Visibilities.
const (
	VisibilityInternal Visibility = "internal" // every signed-in person
	VisibilityPrivate  Visibility = "private"  // members and admins only
)

// ScopeRead is the read-only scope of agents and deploy tokens (ScopePublish includes it).
const ScopeRead = "read"

// Rules named in access problems.
const (
	RuleAccess      = "access"
	RuleMembers     = "members"
	RuleDeployToken = "deploy-token"
	RuleAccount     = "account"
)

// Lifetimes and limits.
const (
	SessionIdle        = 12 * time.Hour
	SessionMax         = 7 * 24 * time.Hour
	PendingMemberTTL   = 30 * 24 * time.Hour
	MigratedTokenTTL   = 90 * 24 * time.Hour
	DefaultDeployDays  = 90
	MaxDeployDays      = 365
	maxDeployTokenName = 60
	maxEmailLen        = 254
)

// ActorSystem is the audit actor of automatic changes such as the accounts migration.
const ActorSystem = "system"

// ValidRole reports whether r is a member role.
func ValidRole(r Role) bool { return r == RoleViewer || r == RoleMaintainer }

// ValidVisibility reports whether v is a known visibility.
func ValidVisibility(v Visibility) bool { return v == VisibilityInternal || v == VisibilityPrivate }

// ValidAccessScope reports whether s is an agent or deploy-token scope.
func ValidAccessScope(s string) bool { return s == ScopeRead || s == ScopePublish }

// SubjectKind says what kind of caller a Subject is.
type SubjectKind uint8

// Subject kinds. SubjectNone is an unauthenticated caller.
const (
	SubjectNone SubjectKind = iota
	SubjectPerson
	SubjectAgent       // acts for the person who approved it, capped by its scope (FR-107)
	SubjectDeployToken // one project, capped by its scope (FR-108)
	SubjectBreakGlass  // the configured admin token (FR-109)
)

// Subject is the caller as far as access decisions need it.
type Subject struct {
	Kind SubjectKind
	// Admin is set for an admin person and for agents approved by one.
	Admin bool
	// Scope caps agents and deploy tokens.
	Scope string
	// ProjectID is the deploy token's project.
	ProjectID int64
}

// Action is something a caller wants to do with a project or the service.
type Action uint8

// Actions, from least to most powerful.
const (
	// ActRead reads a project: versions, files, changelogs, events, policy, guide rules.
	ActRead Action = iota
	// ActPublish publishes and runs lifecycle actions (yank, trash, restore).
	ActPublish
	// ActConfigure changes the project's release policy and guide rules.
	ActConfigure
	// ActManage manages members, deploy tokens, visibility and project listeners (people only).
	ActManage
	// ActAdmin is service administration (accounts, global settings, global listeners, purge).
	ActAdmin
)

// ReadScope selects the projects a caller may read in listings and event streams (FR-105). The zero
// value selects nothing.
type ReadScope struct {
	All       bool  // admins, agents approved by one, and the break-glass token
	AccountID int64 // a person, or the person behind an agent: internal projects and memberships
	ProjectID int64 // a deploy token: its own project
}

// ProjectAccess is what Allowed needs to know about the project and the caller's place in it.
type ProjectAccess struct {
	ID         int64
	Visibility Visibility
	// Role is the role of the caller's person (agents: the approving person); RoleNone otherwise.
	Role Role
}

// CanRead reports whether s may read the project.
func (s Subject) CanRead(p ProjectAccess) bool {
	switch s.Kind {
	case SubjectBreakGlass:
		return true
	case SubjectPerson, SubjectAgent:
		return s.Admin || p.Visibility != VisibilityPrivate || p.Role != RoleNone
	case SubjectDeployToken:
		return p.ID == s.ProjectID
	default:
		return false
	}
}

// Allowed decides whether s may do a on the project p. ActAdmin ignores p.
func Allowed(s Subject, a Action, p ProjectAccess) bool {
	if a == ActAdmin {
		return s.Kind == SubjectBreakGlass || s.Kind == SubjectPerson && s.Admin
	}
	if !s.CanRead(p) {
		return false
	}
	if a == ActRead {
		return true
	}
	switch s.Kind {
	case SubjectBreakGlass:
		return true
	case SubjectPerson:
		return s.Admin || p.Role == RoleMaintainer
	case SubjectAgent:
		return a != ActManage && s.Scope == ScopePublish && (s.Admin || p.Role == RoleMaintainer)
	case SubjectDeployToken:
		return a == ActPublish && s.Scope == ScopePublish
	default:
		return false
	}
}

// CanCreateProject reports whether s may register a project (FR-002, FR-106).
func (s Subject) CanCreateProject() bool {
	switch s.Kind {
	case SubjectPerson, SubjectBreakGlass:
		return true
	case SubjectAgent:
		return s.Scope == ScopePublish
	default:
		return false
	}
}

// CanEditGlobalGuide reports whether s may change the global guide rules (FR-042).
func (s Subject) CanEditGlobalGuide() bool {
	switch s.Kind {
	case SubjectBreakGlass:
		return true
	case SubjectPerson:
		return s.Admin
	case SubjectAgent:
		return s.Admin && s.Scope == ScopePublish
	default:
		return false
	}
}

// AllowList decides who may sign in (FR-103). Emails and domains are compared case-insensitively.
type AllowList struct {
	Emails  []string
	Domains []string
	Group   string
}

// Empty reports whether nothing is allowed.
func (l AllowList) Empty() bool { return len(l.Emails) == 0 && len(l.Domains) == 0 && l.Group == "" }

// Allows reports whether an identity may sign in. Email rules require an email the provider did not
// mark as unverified.
func (l AllowList) Allows(email string, emailVerified bool, groups []string) bool {
	if l.Group != "" && slices.Contains(groups, l.Group) {
		return true
	}
	email = NormalizeEmail(email)
	if email == "" || !emailVerified {
		return false
	}
	for _, e := range l.Emails {
		if NormalizeEmail(e) == email {
			return true
		}
	}
	_, domain, _ := strings.Cut(email, "@")
	for _, d := range l.Domains {
		if strings.EqualFold(strings.TrimPrefix(d, "@"), domain) {
			return true
		}
	}
	return false
}

// NormalizeEmail lowercases and trims an email address.
func NormalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// ValidateEmail checks a member email (FR-106) and returns it normalized.
func ValidateEmail(field, s string) (string, error) {
	e := NormalizeEmail(s)
	a, err := mail.ParseAddress(e)
	if err != nil || a.Address != e || len(e) > maxEmailLen || !strings.Contains(e, "@") {
		return "", Invalid(ProblemInvalidInput, RuleMembers, field, s, "Must be a plain email address such as alice@example.com.")
	}
	return e, nil
}

// ValidateDeployToken checks a deploy token request (FR-108); days 0 means the default.
func ValidateDeployToken(name, scope string, days int) (int, error) {
	n := strings.TrimSpace(name)
	if n == "" || utf8.RuneCountInString(n) > maxDeployTokenName || strings.ContainsAny(n, "\r\n") {
		return 0, Invalid(ProblemInvalidInput, RuleDeployToken, "name", name, "Give the token a one-line name of 1-60 characters, for example 'game server'.")
	}
	if !ValidAccessScope(scope) {
		return 0, Invalid(ProblemInvalidInput, RuleDeployToken, "scope", scope, "Scope must be 'read' (download only) or 'publish'.")
	}
	if days == 0 {
		days = DefaultDeployDays
	}
	if days < 1 || days > MaxDeployDays {
		return 0, Invalid(ProblemInvalidInput, RuleDeployToken, "expires_in_days", strconv.Itoa(days), "Expiry must be 1-365 days.")
	}
	return days, nil
}

// AgentActor is the audit actor of an agent acting for a person (FR-107).
func AgentActor(client, login string) string { return "agent:" + client + " (user:" + login + ")" }

// PersonActor is the audit actor of a signed-in person.
func PersonActor(login string) string { return "user:" + login }

// DeployTokenActor is the audit actor of a deploy token.
func DeployTokenActor(project, name string) string { return "deploy:" + project + "/" + name }
