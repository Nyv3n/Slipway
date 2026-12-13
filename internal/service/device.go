package service

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"slipway/internal/auth"
	"slipway/internal/domain"
)

// DeviceDecision is what a person approves for a script's device request: a deploy token of Project
// with Access (read or publish), Name and a lifetime of Days. Requested is the scope the script asked
// for; the approver may narrow it, never widen it.
type DeviceDecision struct {
	Project, Access, Name, Requested string
	Days                             int
}

// RuleDeviceAccess is the rule an approval breaks when it grants more than the script asked for.
const RuleDeviceAccess = "device.access"

// CheckDeviceApproval refuses a decision the approver may not make: only a signed-in maintainer (or
// admin) of the project approves, with valid token settings and no more access than requested. It
// returns the decision with its defaults filled in.
func (s *Access) CheckDeviceApproval(ctx context.Context, p Principal, d DeviceDecision) (DeviceDecision, error) {
	if p.Kind != PersonPrincipal || p.AccountID == 0 {
		return d, domain.Forbidden("Only a signed-in person approves a device request; sign in on the website.")
	}
	if _, err := s.authz.Project(ctx, p, d.Project, domain.ActManage); err != nil {
		var de *domain.Error
		if errors.As(err, &de) && de.Code == domain.ProblemForbidden {
			return d, &domain.Error{Code: domain.ProblemForbidden, Rule: "maintainer-required", Field: "project", Value: d.Project,
				Detail: "Only maintainers of " + d.Project + " (or admins) can give a script a deploy token of it."}
		}
		return d, err
	}
	if strings.TrimSpace(d.Name) == "" {
		d.Name = "Device token " + s.now().UTC().Format(time.DateOnly)
	}
	days, err := domain.ValidateDeployToken(d.Name, d.Access, d.Days)
	if err != nil {
		var de *domain.Error
		if errors.As(err, &de) {
			switch de.Field { // the approval form's names
			case "scope":
				de.Field = "access"
			case "expires_in_days":
				de.Field = "days"
			}
		}
		return d, err
	}
	d.Days = days
	requested := strings.Fields(d.Requested)
	if d.Access == domain.ScopePublish && !slices.Contains(requested, domain.ScopePublish) ||
		d.Access == domain.ScopeRead && !slices.Contains(requested, domain.ScopeRead) && !slices.Contains(requested, domain.ScopePublish) {
		return d, domain.Invalid(domain.ProblemInvalidInput, RuleDeviceAccess, "access", d.Access,
			"The script asked for '"+d.Requested+"'; approve that or less ('read' is the least).")
	}
	return d, nil
}

// IssueDeviceToken creates the deploy token of an approved device request inside tx. The approver's
// rights are checked again: they may have changed since the approval.
func (s *Access) IssueDeviceToken(ctx context.Context, tx *sql.Tx, p Principal, d DeviceDecision) (domain.DeployToken, string, error) {
	d, err := s.CheckDeviceApproval(ctx, p, d)
	if err != nil {
		return domain.DeployToken{}, "", err
	}
	proj, err := s.authz.Project(ctx, p, d.Project, domain.ActManage)
	if err != nil {
		return domain.DeployToken{}, "", err
	}
	plain, hash, err := auth.Tokens.New(auth.KindDeploy)
	if err != nil {
		return domain.DeployToken{}, "", err
	}
	now := s.now().UTC()
	audit := s.audit(p, "credential.issue", d.Project)
	audit.Details = map[string]any{"via": "device"}
	t, err := s.store.CreateDeployTokenIn(ctx, tx, domain.DeployToken{
		ProjectID: proj.ID, ProjectName: proj.Name, Name: d.Name, Hint: auth.Hint(plain), Scope: d.Access, CreatedBy: p.AccountID,
		CreatorName: p.Login, CreatedAt: now, ExpiresAt: now.Add(time.Duration(d.Days) * 24 * time.Hour),
	}, hash, audit)
	return t, plain, err
}
