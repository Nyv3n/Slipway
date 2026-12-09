package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"publishermcp/internal/domain"
)

// Actors of automatic lifecycle changes.
const (
	actorPrune   = domain.ActorPrune
	actorSweeper = domain.ActorSweeper
)

func versionTarget(project string, v domain.Version) string { return project + "@" + v.String() }

func optPurge(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

// versionEvent appends a visibility-change event for a version.
func versionEvent(ctx context.Context, tx Tx, typ, project string, v domain.Version, actor, prev, next string,
	purgeAt, now time.Time) (domain.Event, error) {
	return AppendEvent(ctx, tx, domain.Event{Type: typ, Project: project, Version: v.String(), OccurredAt: now,
		Payload: domain.LifecycleData{Version: v.String(), Actor: actor, PreviousState: prev, NewState: next,
			PurgeAt: optPurge(purgeAt)}.Payload()})
}

// trashVersionTx moves a version to the trash, remembering its state; it returns the purge time.
func trashVersionTx(ctx context.Context, tx Tx, id int64, state string, now time.Time, period time.Duration) (time.Time, error) {
	purgeAt := now.Add(period)
	_, err := tx.ExecContext(ctx, `UPDATE version SET state = 'trashed', prior_state = ?, trashed_at = ?, purge_at = ?
		WHERE id = ?`, state, ms(now), ms(purgeAt), id)
	return fromMS(ms(purgeAt)), err
}

// ChangeVersionState applies a yank, unyank, trash or restore and records event and audit entry
// together. A change to the state the version already has is a no-op: no event, nil *Event.
func (d *DB) ChangeVersionState(ctx context.Context, a domain.VersionAction) (domain.VersionRecord, *domain.Event, error) {
	var (
		rec domain.VersionRecord
		ev  *domain.Event
	)
	err := d.WithTx(ctx, func(tx Tx) error {
		var (
			id           int64
			state        string
			prior        sql.NullString
			restorableAt sql.NullInt64
		)
		err := tx.QueryRowContext(ctx, "SELECT v.id, v.state, v.prior_state, v.purge_at FROM version v WHERE v.project_id = ? AND "+
			versionKeyWhere, append([]any{a.ProjectID}, keyArgs(a.Key)...)...).Scan(&id, &state, &prior, &restorableAt)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NotFound("Version " + a.Key.String() + " of " + a.Project + " does not exist.")
		}
		if err != nil {
			return err
		}
		next, changed, err := domain.Transition(state, prior.String, a.Action)
		if err != nil {
			return err
		}
		if changed {
			var purgeAt time.Time
			switch a.Action {
			case domain.ActionTrash:
				s, err := effectiveSettings(ctx, tx, a.Project)
				if err != nil {
					return err
				}
				if purgeAt, err = trashVersionTx(ctx, tx, id, state, a.Now, s.TrashPeriod()); err != nil {
					return err
				}
			case domain.ActionRestore:
				if _, err := tx.ExecContext(ctx, `UPDATE version SET state = ?, prior_state = NULL, trashed_at = NULL,
					purge_at = NULL WHERE id = ?`, next, id); err != nil {
					return err
				}
			default:
				if _, err := tx.ExecContext(ctx, "UPDATE version SET state = ? WHERE id = ?", next, id); err != nil {
					return err
				}
			}
			r, err := getVersion(ctx, tx, a.ProjectID, a.Key)
			if err != nil {
				return err
			}
			e, err := versionEvent(ctx, tx, domain.EventTypeFor(a.Action), a.Project, r.Version, a.Actor, state, next, purgeAt, a.Now)
			if err != nil {
				return err
			}
			ev = &e
			if err := AppendAudit(ctx, tx, domain.AuditEntry{At: a.Now, Actor: a.Actor, Action: "version." + a.Action,
				Target: versionTarget(a.Project, r.Version), Details: map[string]any{"from": state, "to": next}}); err != nil {
				return err
			}
		}
		rec, err = getVersion(ctx, tx, a.ProjectID, a.Key)
		return err
	})
	return rec, ev, err
}

// PurgeVersion deletes a version permanently (any state) with its files; content no longer
// referenced is reclaimed later by blob GC.
func (d *DB) PurgeVersion(ctx context.Context, a domain.VersionAction) (domain.Event, error) {
	var ev domain.Event
	err := d.WithTx(ctx, func(tx Tx) error {
		r, err := getVersion(ctx, tx, a.ProjectID, a.Key)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NotFound("Version " + a.Key.String() + " of " + a.Project + " does not exist.")
		}
		if err != nil {
			return err
		}
		ev, err = purgeVersionTx(ctx, tx, r.ID, a.Project, r.Version, r.State, a.Actor, a.Now)
		return err
	})
	return ev, err
}

func purgeVersionTx(ctx context.Context, tx Tx, id int64, project string, v domain.Version, state, actor string,
	now time.Time) (domain.Event, error) {
	if _, err := tx.ExecContext(ctx, "DELETE FROM version WHERE id = ?", id); err != nil {
		return domain.Event{}, fmt.Errorf("delete version: %w", err)
	}
	ev, err := versionEvent(ctx, tx, domain.EventVersionDeleted, project, v, actor, state, "deleted", time.Time{}, now)
	if err != nil {
		return ev, err
	}
	return ev, AppendAudit(ctx, tx, domain.AuditEntry{At: now, Actor: actor, Action: "version.purge",
		Target: versionTarget(project, v), Details: map[string]any{"from": state}})
}

// autoPruneTx trashes the oldest versions of a channel beyond the project's keep_last limit when
// auto_prune is on (FR-081). It runs inside the publish commit.
func autoPruneTx(ctx context.Context, tx Tx, projectID int64, project string, channel domain.Channel, now time.Time) error {
	s, err := effectiveSettings(ctx, tx, project)
	if err != nil || !s.AutoPrune || s.KeepLast[channel] <= 0 {
		return err
	}
	var cands []domain.PruneCandidate
	err = scanRows(ctx, tx, func(r rowScanner) error {
		c := domain.PruneCandidate{Version: domain.Version{Channel: channel}}
		err := r.Scan(&c.ID, &c.Version.Release, &c.Version.Major, &c.Version.Minor, &c.Version.Counter, &c.Version.Build, &c.State)
		cands = append(cands, c)
		return err
	}, `SELECT id, rel, maj, min, channel_num, build, state FROM version
		WHERE project_id = ? AND channel_rank = ? AND state != 'trashed'`, projectID, uint8(channel))
	if err != nil {
		return err
	}
	byID := make(map[int64]domain.PruneCandidate, len(cands))
	for _, c := range cands {
		byID[c.ID] = c
	}
	for _, id := range domain.SelectPrune(cands, channel, s.KeepLast[channel]) {
		c := byID[id]
		purgeAt, err := trashVersionTx(ctx, tx, id, c.State, now, s.TrashPeriod())
		if err != nil {
			return err
		}
		if _, err := versionEvent(ctx, tx, domain.EventVersionTrashed, project, c.Version, actorPrune, c.State,
			domain.VersionTrashed, purgeAt, now); err != nil {
			return err
		}
		if err := AppendAudit(ctx, tx, domain.AuditEntry{At: now, Actor: actorPrune, Action: "version.trash",
			Target: versionTarget(project, c.Version), Details: map[string]any{"reason": "auto_prune",
				"keep_last": s.KeepLast[channel], "from": c.State}}); err != nil {
			return err
		}
	}
	return nil
}

func projectEvent(ctx context.Context, tx Tx, typ, project, actor, prev, next string, purgeAt, now time.Time) error {
	_, err := AppendEvent(ctx, tx, domain.Event{Type: typ, Project: project, OccurredAt: now,
		Payload: domain.LifecycleData{Actor: actor, PreviousState: prev, NewState: next, PurgeAt: optPurge(purgeAt)}.Payload()})
	return err
}

func activeProjectTx(ctx context.Context, tx Tx, name string) (domain.Project, error) {
	p, err := scanProject(tx.QueryRowContext(ctx, "SELECT "+projectCols+" FROM project WHERE name = ?", name))
	if errors.Is(err, sql.ErrNoRows) {
		return p, domain.NotFound("Project " + name + " does not exist.")
	}
	return p, err
}

// UpdateProject changes a project's display name and description.
func (d *DB) UpdateProject(ctx context.Context, name, display, description string, now time.Time, audit domain.AuditEntry) (domain.Project, error) {
	var p domain.Project
	err := d.WithTx(ctx, func(tx Tx) error {
		if _, err := activeProjectTx(ctx, tx, name); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE project SET display_name = ?, description = ?, updated_at = ? WHERE name = ?",
			display, description, ms(now), name); err != nil {
			return err
		}
		if err := AppendAudit(ctx, tx, audit); err != nil {
			return err
		}
		var err error
		p, err = activeProjectTx(ctx, tx, name)
		return err
	})
	return p, err
}

// TrashProject moves a project (and so all its versions) to the trash and revokes its token at once
// (FR-009a). The name stays reserved until the project is purged.
func (d *DB) TrashProject(ctx context.Context, name, actor string, now time.Time) (domain.Project, error) {
	var p domain.Project
	err := d.WithTx(ctx, func(tx Tx) error {
		cur, err := activeProjectTx(ctx, tx, name)
		if err != nil {
			return err
		}
		if cur.State == domain.ProjectTrashed {
			p = cur
			return nil
		}
		s, err := effectiveSettings(ctx, tx, name)
		if err != nil {
			return err
		}
		purgeAt := fromMS(ms(now.Add(s.TrashPeriod())))
		if _, err := tx.ExecContext(ctx, `UPDATE project SET state = 'trashed', token_hash = NULL, token_hint = '',
			trashed_at = ?, purge_at = ?, updated_at = ? WHERE id = ?`, ms(now), ms(purgeAt), ms(now), cur.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE upload_session SET state = 'aborted' WHERE project_id = ? AND state = 'open'", cur.ID); err != nil {
			return err
		}
		if err := projectEvent(ctx, tx, domain.EventProjectTrashed, name, actor, domain.ProjectActive, domain.ProjectTrashed, purgeAt, now); err != nil {
			return err
		}
		if err := AppendAudit(ctx, tx, domain.AuditEntry{At: now, Actor: actor, Action: "project.trash", Target: name,
			Details: map[string]any{"purge_at": purgeAt}}); err != nil {
			return err
		}
		p, err = activeProjectTx(ctx, tx, name)
		return err
	})
	return p, err
}

// RestoreProject brings a trashed project back with a new token.
func (d *DB) RestoreProject(ctx context.Context, name string, tokenHash [32]byte, hint, actor string, now time.Time) (domain.Project, error) {
	var p domain.Project
	err := d.WithTx(ctx, func(tx Tx) error {
		cur, err := activeProjectTx(ctx, tx, name)
		if err != nil {
			return err
		}
		if cur.State != domain.ProjectTrashed {
			return domain.Conflict(domain.ProblemConflict, "Project "+name+" is not in the trash.")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE project SET state = 'active', token_hash = ?, token_hint = ?,
			trashed_at = NULL, purge_at = NULL, updated_at = ? WHERE id = ?`, tokenHash[:], hint, ms(now), cur.ID); err != nil {
			return err
		}
		if err := projectEvent(ctx, tx, domain.EventProjectRestored, name, actor, domain.ProjectTrashed, domain.ProjectActive, time.Time{}, now); err != nil {
			return err
		}
		if err := AppendAudit(ctx, tx, domain.AuditEntry{At: now, Actor: actor, Action: "project.restore", Target: name}); err != nil {
			return err
		}
		p, err = activeProjectTx(ctx, tx, name)
		return err
	})
	return p, err
}

// SetProjectToken rotates (hash set) or revokes (hash nil) an active project's token; the old token
// stops working with this commit (FR-007).
func (d *DB) SetProjectToken(ctx context.Context, name string, tokenHash *[32]byte, hint, actor string, now time.Time) (domain.Project, error) {
	var p domain.Project
	err := d.WithTx(ctx, func(tx Tx) error {
		cur, err := activeProjectTx(ctx, tx, name)
		if err != nil {
			return err
		}
		if cur.State != domain.ProjectActive {
			return domain.Conflict(domain.ProblemConflict, "Project "+name+" is in the trash; restore it to issue a new token.")
		}
		var hash any
		action := "token.revoke"
		if tokenHash != nil {
			hash, action = tokenHash[:], "token.rotate"
		}
		if _, err := tx.ExecContext(ctx, "UPDATE project SET token_hash = ?, token_hint = ?, updated_at = ? WHERE id = ?",
			hash, hint, ms(now), cur.ID); err != nil {
			return err
		}
		if err := AppendAudit(ctx, tx, domain.AuditEntry{At: now, Actor: actor, Action: action, Target: name}); err != nil {
			return err
		}
		p, err = activeProjectTx(ctx, tx, name)
		return err
	})
	return p, err
}

// scanRows runs a query and calls scan for each row; rows are always closed.
func scanRows(ctx context.Context, q querier, scan func(rowScanner) error, query string, args ...any) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ListTrash returns trashed projects and versions, soonest purge first.
func (d *DB) ListTrash(ctx context.Context) (domain.Trash, error) {
	var t domain.Trash
	err := scanRows(ctx, d.reader, func(r rowScanner) error {
		p, err := scanProject(r)
		t.Projects = append(t.Projects, p)
		return err
	}, "SELECT "+projectCols+" FROM project WHERE state = 'trashed' ORDER BY purge_at, name")
	if err != nil {
		return t, err
	}
	err = scanRows(ctx, d.reader, func(r rowScanner) error {
		var (
			v              domain.TrashedVersion
			trashed, purge int64
		)
		err := r.Scan(&v.Project, &v.Version, &v.PriorState, &trashed, &purge)
		v.TrashedAt, v.PurgeAt = fromMS(trashed), fromMS(purge)
		t.Versions = append(t.Versions, v)
		return err
	}, `SELECT p.name, v.version, COALESCE(v.prior_state, ''), v.trashed_at, v.purge_at
		FROM version v JOIN project p ON p.id = v.project_id
		WHERE v.state = 'trashed' ORDER BY v.purge_at, p.name, v.id`)
	return t, err
}

// PurgeExpired permanently removes up to limit trashed versions and projects whose purge time has
// passed (FR-084). A purged project releases its name: its versions, settings and guide revisions go
// with it.
func (d *DB) PurgeExpired(ctx context.Context, now time.Time, limit int) (versions, projects int, err error) {
	err = d.WithTx(ctx, func(tx Tx) error {
		type item struct {
			id      int64
			project string
			v       domain.Version
		}
		var items []item
		err := scanRows(ctx, tx, func(r rowScanner) error {
			var (
				it   item
				rank uint8
			)
			err := r.Scan(&it.id, &it.project, &it.v.Release, &it.v.Major, &it.v.Minor, &rank, &it.v.Counter, &it.v.Build)
			it.v.Channel = domain.Channel(rank)
			items = append(items, it)
			return err
		}, `SELECT v.id, p.name, v.rel, v.maj, v.min, v.channel_rank, v.channel_num, v.build
			FROM version v JOIN project p ON p.id = v.project_id
			WHERE v.state = 'trashed' AND v.purge_at <= ? AND p.state = 'active' ORDER BY v.purge_at LIMIT ?`, ms(now), limit)
		if err != nil {
			return err
		}
		for _, it := range items {
			if _, err := purgeVersionTx(ctx, tx, it.id, it.project, it.v, domain.VersionTrashed, actorSweeper, now); err != nil {
				return err
			}
		}
		versions = len(items)

		type proj struct {
			id   int64
			name string
		}
		var ps []proj
		err = scanRows(ctx, tx, func(r rowScanner) error {
			var p proj
			err := r.Scan(&p.id, &p.name)
			ps = append(ps, p)
			return err
		}, "SELECT id, name FROM project WHERE state = 'trashed' AND purge_at <= ? ORDER BY purge_at LIMIT ?",
			ms(now), max(limit-versions, 1))
		if err != nil {
			return err
		}
		for _, p := range ps {
			if err := purgeProjectTx(ctx, tx, p.id, p.name, now); err != nil {
				return err
			}
		}
		projects = len(ps)
		return nil
	})
	return versions, projects, err
}

func purgeProjectTx(ctx context.Context, tx Tx, id int64, name string, now time.Time) error {
	scope := "project:" + name
	if _, err := tx.ExecContext(ctx, "DELETE FROM project WHERE id = ?", id); err != nil {
		return fmt.Errorf("purge project %s: %w", name, err)
	}
	for _, q := range []string{"DELETE FROM setting WHERE scope = ?", "DELETE FROM guide_revision WHERE scope = ?"} {
		if _, err := tx.ExecContext(ctx, q, scope); err != nil {
			return fmt.Errorf("purge project %s: %w", name, err)
		}
	}
	if err := projectEvent(ctx, tx, domain.EventProjectDeleted, name, actorSweeper, domain.ProjectTrashed, "deleted", time.Time{}, now); err != nil {
		return err
	}
	return AppendAudit(ctx, tx, domain.AuditEntry{At: now, Actor: actorSweeper, Action: "project.purge", Target: name})
}

// CollectBlobs deletes up to limit blobs that no file and no staged file references and that are
// older than createdBefore. remove deletes the content on disk; it runs while the write lock is
// held, so an upload of the same content either commits its reference first (and the blob is kept)
// or commits after the content is gone and sees that (FR-086).
func (d *DB) CollectBlobs(ctx context.Context, createdBefore time.Time, limit int, remove func([32]byte) error) (int, error) {
	n := 0
	err := d.WithTx(ctx, func(tx Tx) error {
		var sums [][32]byte
		err := scanRows(ctx, tx, func(r rowScanner) error {
			var b []byte
			err := r.Scan(&b)
			sums = append(sums, toHash(b))
			return err
		}, `SELECT b.sha256 FROM blob b
			WHERE b.created_at < ?
			  AND NOT EXISTS (SELECT 1 FROM file f WHERE f.sha256 = b.sha256)
			  AND NOT EXISTS (SELECT 1 FROM staged_file s WHERE s.sha256 = b.sha256)
			LIMIT ?`, ms(createdBefore), limit)
		if err != nil {
			return err
		}
		for _, sum := range sums {
			if _, err := tx.ExecContext(ctx, "DELETE FROM blob WHERE sha256 = ?", sum[:]); err != nil {
				return err
			}
			if err := remove(sum); err != nil {
				return fmt.Errorf("remove blob content: %w", err)
			}
			n++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}
