package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"publishermcp/internal/domain"
)

const projectCols = "id, name, display_name, description, visibility, state, trashed_at, purge_at, created_at, updated_at"

type rowScanner interface{ Scan(dest ...any) error }

func scanProject(r rowScanner) (domain.Project, error) {
	var (
		p                domain.Project
		trashed, purge   sql.NullInt64
		created, updated int64
		vis              string
	)
	err := r.Scan(&p.ID, &p.Name, &p.DisplayName, &p.Description, &vis, &p.State, &trashed, &purge, &created, &updated)
	p.Visibility = domain.Visibility(vis)
	p.TrashedAt, p.PurgeAt = fromNullMS(trashed), fromNullMS(purge)
	p.CreatedAt, p.UpdatedAt = fromMS(created), fromMS(updated)
	return p, err
}

// CreateProject inserts an active project with its creator (an account id) as maintainer and the
// audit entry in one transaction. A taken name (including a trashed project's) yields a
// project-exists conflict.
func (d *DB) CreateProject(ctx context.Context, p domain.Project, creator int64, audit domain.AuditEntry) (domain.Project, error) {
	p.State = domain.ProjectActive
	if p.Visibility == "" {
		p.Visibility = domain.VisibilityInternal
	}
	err := d.WithTx(ctx, func(tx Tx) error {
		err := tx.QueryRowContext(ctx, `INSERT INTO project
			(name, display_name, description, visibility, state, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			p.Name, p.DisplayName, p.Description, p.Visibility, p.State, ms(p.CreatedAt), ms(p.UpdatedAt)).Scan(&p.ID)
		if isUniqueViolation(err) {
			return domain.Conflict(domain.ProblemProjectExists, fmt.Sprintf(
				"Project %q is already registered. Ask one of its maintainers to add you as a member, or pick another name.", p.Name))
		}
		if err != nil {
			return fmt.Errorf("insert project: %w", err)
		}
		if creator != 0 { // 0 only in storage tests
			if err := insertMaintainer(ctx, tx, p.ID, creator, audit.Actor, p.CreatedAt); err != nil {
				return err
			}
		}
		audit.ProjectID = p.ID
		return AppendAudit(ctx, tx, audit)
	})
	return p, err
}

// ProjectByName returns a project (active or trashed).
func (d *DB) ProjectByName(ctx context.Context, name string) (domain.Project, bool, error) {
	p, err := scanProject(d.reader.QueryRowContext(ctx, "SELECT "+projectCols+" FROM project WHERE name = ?", name))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Project{}, false, nil
	}
	return p, err == nil, err
}

// ListProjects returns projects ordered by name with their latest published (not yanked or
// trashed) release and latest version per pre-release channel.
func (d *DB) ListProjects(ctx context.Context, includeTrashed bool, scope domain.ReadScope) ([]domain.ProjectSummary, error) {
	where, args := readScopeWhere(scope)
	q := "SELECT " + projectCols + " FROM project WHERE " + where
	if !includeTrashed {
		q += " AND state = 'active'"
	}
	out, index, err := d.queryProjects(ctx, q+" ORDER BY name", args...)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}

	err = d.latestVersions(ctx, 0, func(pid int64) *domain.ProjectSummary {
		if i, ok := index[pid]; ok {
			return &out[i]
		}
		return nil // trashed project not requested
	})
	return out, err
}

// ProjectSummary returns a project with its latest release and latest version per pre-release
// channel (FR-061).
func (d *DB) ProjectSummary(ctx context.Context, p domain.Project) (domain.ProjectSummary, error) {
	s := domain.ProjectSummary{Project: p}
	err := d.latestVersions(ctx, p.ID, func(int64) *domain.ProjectSummary { return &s })
	return s, err
}

// Latest published version per (project, channel); served by the version_order index.
const latestVersionsQuery = `SELECT project_id, rel, maj, min, channel_rank, channel_num, build, published_at
	FROM (SELECT project_id, rel, maj, min, channel_rank, channel_num, build, published_at,
	             ROW_NUMBER() OVER (PARTITION BY project_id, channel_rank
	                                ORDER BY rel DESC, maj DESC, min DESC, channel_num DESC) AS rn
	      FROM version WHERE state = 'published' %s)
	WHERE rn = 1`

var (
	latestAllQuery     = fmt.Sprintf(latestVersionsQuery, "")
	latestProjectQuery = fmt.Sprintf(latestVersionsQuery, "AND project_id = ?")
)

// latestVersions finds the latest published version per (project, channel) of one project (or of
// all, when projectID is 0) and records each in the summary target returns (nil skips the row).
func (d *DB) latestVersions(ctx context.Context, projectID int64, target func(projectID int64) *domain.ProjectSummary) error {
	q, args := latestAllQuery, []any(nil)
	if projectID != 0 {
		q, args = latestProjectQuery, []any{projectID}
	}
	rows, err := d.reader.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			pid, at int64
			v       domain.Version
			rank    uint8
		)
		if err := rows.Scan(&pid, &v.Release, &v.Major, &v.Minor, &rank, &v.Counter, &v.Build, &at); err != nil {
			return err
		}
		s := target(pid)
		if s == nil {
			continue
		}
		v.Channel = domain.Channel(rank)
		ref := domain.VersionRef{Version: v, PublishedAt: fromMS(at)}
		if v.Channel == domain.ChannelRelease {
			s.LatestRelease = &ref
			continue
		}
		if s.LatestPre == nil {
			s.LatestPre = make(map[domain.Channel]domain.VersionRef, 3)
		}
		s.LatestPre[v.Channel] = ref
	}
	return rows.Err()
}

// readScopeWhere is the SQL condition on project rows selecting what scope may read (FR-105).
func readScopeWhere(s domain.ReadScope) (string, []any) {
	switch {
	case s.All:
		return "1", nil
	case s.AccountID != 0:
		return "(visibility = 'internal' OR id IN (SELECT project_id FROM project_member WHERE account_id = ?))", []any{s.AccountID}
	case s.ProjectID != 0:
		return "id = ?", []any{s.ProjectID}
	default:
		return "0", nil
	}
}

// ReadableProjects returns the names of the active projects scope may read; all is true when it
// may read every project (names is nil then).
func (d *DB) ReadableProjects(ctx context.Context, scope domain.ReadScope) (names map[string]struct{}, all bool, err error) {
	if scope.All {
		return nil, true, nil
	}
	where, args := readScopeWhere(scope)
	names = map[string]struct{}{}
	err = scanRows(ctx, d.reader, func(r rowScanner) error {
		var n string
		if err := r.Scan(&n); err != nil {
			return err
		}
		names[n] = struct{}{}
		return nil
	}, "SELECT name FROM project WHERE state = 'active' AND "+where, args...)
	return names, false, err
}

func (d *DB) queryProjects(ctx context.Context, q string, args ...any) ([]domain.ProjectSummary, map[int64]int, error) {
	rows, err := d.reader.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []domain.ProjectSummary
	index := make(map[int64]int)
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, nil, err
		}
		index[p.ID] = len(out)
		out = append(out, domain.ProjectSummary{Project: p})
	}
	return out, index, rows.Err()
}
