package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	kitaudit "github.com/Nyv3n/webmcp-kit/audit"
	"github.com/Nyv3n/webmcp-kit/auth/allowlist"
	"github.com/Nyv3n/webmcp-kit/sqlitex/store"

	"slipway/internal/domain"
)

// KitStores are the kit's store implementations over this database, with Slipway's additions: the
// allow-list store binds pending project invitations when a person is admitted, and the audit store
// links entries to their project.
type KitStores struct {
	*store.Stores
	AllowList *AllowListStore
	Audit     *AuditStore
}

// KitStores returns the kit stores over d.
func (d *DB) KitStores() KitStores {
	st := store.New(d.kit)
	return KitStores{Stores: st, AllowList: &AllowListStore{AllowList: st.AllowList}, Audit: &AuditStore{d: d, kit: st.Audit}}
}

// AllowListStore is the kit's allow-list store; admitting a person also binds the pending invitations
// for their email (unless they already are a member of that project), in the admission's transaction.
type AllowListStore struct {
	*store.AllowList
}

var _ allowlist.Store = (*AllowListStore)(nil)

// UpsertAccount stores the account, then binds its pending invitations.
func (s *AllowListStore) UpsertAccount(ctx context.Context, tx *sql.Tx, a allowlist.Account) (allowlist.Account, error) {
	a, err := s.AllowList.UpsertAccount(ctx, tx, a)
	if err != nil || a.DisabledAt != nil {
		return a, err
	}
	now := time.Now().UnixMilli()
	if a.LastLoginAt != nil {
		now = a.LastLoginAt.UnixMilli()
	}
	if _, err := tx.ExecContext(ctx, `UPDATE project_member SET account_id = ?, email = NULL, expires_at = NULL
		WHERE email = ? AND expires_at > ? AND NOT EXISTS (
			SELECT 1 FROM project_member m WHERE m.account_id = ? AND m.project_id = project_member.project_id)`,
		a.ID, a.Email, now, a.ID); err != nil {
		return a, err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM project_member WHERE email = ?", a.Email)
	return a, err
}

// AuditStore is the kit's audit store; entries about a project are linked to it (the project audit
// view), by the same rule as domain.AuditProject.
type AuditStore struct {
	d   *DB
	kit *store.Audit
}

var _ kitaudit.Store = (*AuditStore)(nil)

// Append inserts an entry.
func (s *AuditStore) Append(ctx context.Context, tx *sql.Tx, e kitaudit.Entry) error {
	detail, err := json.Marshal(domain.RedactDetails(e.Detail))
	if err != nil {
		return err
	}
	if string(detail) == "null" {
		detail = []byte("{}")
	}
	var q interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	} = s.d.writer
	if tx != nil {
		q = tx
	}
	target := e.Target
	if e.TargetType != "" && e.TargetType != "path" {
		target = e.TargetType + ":" + e.Target
	}
	_, err = q.ExecContext(ctx, `INSERT INTO audit_entry (at, actor_id, actor, action, target_type, target, outcome, remote_addr, request_id, detail, project_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, (SELECT id FROM project WHERE name = ?))`,
		ms(e.At), e.ActorID, e.Actor, e.Action, e.TargetType, e.Target, string(e.Outcome), e.RemoteAddr, e.RequestID, string(detail),
		domain.AuditProject(e.Action, target))
	return err
}

// List returns entries newest first (the kit's audit REST).
func (s *AuditStore) List(ctx context.Context, f kitaudit.Filter) ([]kitaudit.Entry, string, error) {
	return s.kit.List(ctx, f)
}

// DeleteBefore removes entries older than t (retention).
func (s *AuditStore) DeleteBefore(ctx context.Context, t time.Time) (int64, error) {
	return s.kit.DeleteBefore(ctx, t)
}

// DeployTokenHook revokes the deploy tokens a person created when their access ends (removal from
// the allow-list or disabling), in the cascade's transaction.
func (d *DB) DeployTokenHook(now func() time.Time) allowlist.RevokeHook {
	return deployTokenHook{d: d, now: now}
}

type deployTokenHook struct {
	d   *DB
	now func() time.Time
}

func (deployTokenHook) Kind() string  { return "deploy_tokens" }
func (deployTokenHook) Label() string { return "Deploy tokens" }

func (h deployTokenHook) Count(ctx context.Context, accountID int64) (int, []allowlist.Item, error) {
	var items []allowlist.Item
	err := scanRows(ctx, h.d.reader, func(r rowScanner) error {
		var it allowlist.Item
		var project, name string
		err := r.Scan(&project, &name, &it.Hint)
		it.Name = project + ": " + name
		items = append(items, it)
		return err
	}, `SELECT p.name, t.name, t.hint FROM deploy_token t JOIN project p ON p.id = t.project_id
		WHERE t.created_by = ? AND t.revoked_at IS NULL AND t.expires_at > ? ORDER BY p.name, t.name`, accountID, ms(h.now()))
	return len(items), items, err
}

func (h deployTokenHook) Revoke(ctx context.Context, tx *sql.Tx, accountID int64) (int, error) {
	now := ms(h.now())
	res, err := tx.ExecContext(ctx, `UPDATE deploy_token SET revoked_at = ? WHERE created_by = ? AND revoked_at IS NULL AND expires_at > ?`,
		now, accountID, now)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
