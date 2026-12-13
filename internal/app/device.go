package app

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/Nyv3n/webmcp-kit/auth/oauthas"

	"slipway/internal/domain"
	"slipway/internal/service"
	"slipway/internal/transport/rest"
)

// DeviceClient is the static OAuth client of Slipway's scripts for the device grant.
var DeviceClient = oauthas.StaticClient{ID: "slipway-cli", Name: "Slipway command line", Scopes: []string{domain.ScopeRead, domain.ScopePublish}}

// device are Slipway's settings of the kit's device grant: a script asks for a deploy token (optionally
// naming a project), and a maintainer of a project approves it on the website, choosing project,
// access, token name and lifetime. account resolves the approver at issue time.
func device(access *service.Access, account func(ctx context.Context, id int64) (service.Principal, error),
	result func(w http.ResponseWriter, status int, title, message string)) *oauthas.DeviceOptions {
	return &oauthas.DeviceOptions{
		Hints: oauthas.Schema{{Name: "project", Label: "Project", Type: "string", Max: 64}},
		Form: oauthas.Schema{
			{Name: "project", Label: "Project", Type: "string", Required: true, Max: 64},
			{Name: "access", Label: "Access", Type: "enum", Required: true, Enum: []string{domain.ScopeRead, domain.ScopePublish}},
			{Name: "name", Label: "Token name", Type: "string", Max: 60},
			{Name: "days", Label: "Lifetime in days", Type: "int", Min: 1, Max: domain.MaxDeployDays},
		},
		Approve: func(ctx context.Context, c oauthas.Caller, req oauthas.DeviceRequest, form map[string]any) error {
			p := service.Principal{Kind: service.PersonPrincipal, AccountID: c.AccountID, Login: c.Email, Admin: c.Admin}
			if !c.Person {
				p = service.Principal{}
			}
			_, err := access.CheckDeviceApproval(ctx, p, deviceDecision(req, form))
			return rest.KitError(err)
		},
		Issue: func(ctx context.Context, tx *sql.Tx, req oauthas.DeviceRequest) (string, time.Duration, map[string]any, error) {
			if req.ApprovedBy == nil {
				return "", 0, nil, errors.New("device: approved request without approver")
			}
			p, err := account(ctx, *req.ApprovedBy)
			if err != nil {
				return "", 0, nil, err
			}
			t, plain, err := access.IssueDeviceToken(ctx, tx, p, deviceDecision(req, req.Decision))
			if err != nil {
				return "", 0, nil, err
			}
			return plain, t.ExpiresAt.Sub(t.CreatedAt), map[string]any{"scope": t.Scope, "project": t.ProjectName}, nil
		},
		ResultPage: result,
	}
}

func deviceDecision(req oauthas.DeviceRequest, form map[string]any) service.DeviceDecision {
	str := func(k string) string { s, _ := form[k].(string); return s }
	d := service.DeviceDecision{Project: str("project"), Access: str("access"), Name: str("name")}
	d.Requested, _ = req.Hints["scope"].(string)
	switch n := form["days"].(type) {
	case int64:
		d.Days = int(n)
	case float64:
		d.Days = int(n)
	}
	return d
}
