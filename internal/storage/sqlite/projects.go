package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"slipway/internal/domain"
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

// ListProjectsPage returns up to f.Limit active projects scope may read (trashed ones too when
// f.IncludeTrashed), filtered and ordered by f, starting after f.After, each with its latest release
// time, its latest versions and whether f.PinsOf pinned it. The latest versions of the page come from
// one query.
func (d *DB) ListProjectsPage(ctx context.Context, scope domain.ReadScope, f domain.ProjectFilter) ([]domain.ProjectListItem, error) {
	q, args := listProjectsSQL(scope, f)
	rows, err := d.reader.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []domain.ProjectListItem
	index := make(map[int64]int)
	for rows.Next() {
		var (
			it       domain.ProjectListItem
			released sql.NullInt64
			p        domain.Project
			trashed  sql.NullInt64
			purge    sql.NullInt64
			created  int64
			updated  int64
			vis      string
		)
		if err := rows.Scan(&p.ID, &p.Name, &p.DisplayName, &p.Description, &vis, &p.State, &trashed, &purge,
			&created, &updated, &released, &it.Pinned); err != nil {
			return nil, err
		}
		p.Visibility = domain.Visibility(vis)
		p.TrashedAt, p.PurgeAt = fromNullMS(trashed), fromNullMS(purge)
		p.CreatedAt, p.UpdatedAt = fromMS(created), fromMS(updated)
		it.Project = p
		if released.Valid {
			it.ReleasedAt = &released.Int64
		}
		index[p.ID] = len(out)
		out = append(out, it)
	}
	if err := rows.Err(); err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]int64, len(out))
	for i, it := range out {
		ids[i] = it.ID
	}
	err = d.latestVersionsOf(ctx, ids, func(pid int64) *domain.ProjectSummary {
		return &out[index[pid]].ProjectSummary
	})
	return out, err
}

// listProjectsSQL builds the listing statement: the readable projects with their latest release
// time (one seek on version_release_time each), the caller's pin, the filters, the keyset position
// and the order. Every value is a bound parameter.
func listProjectsSQL(scope domain.ReadScope, f domain.ProjectFilter) (string, []any) {
	where, args := readScopeWhere(scope)
	var b strings.Builder
	b.WriteString(`WITH listed AS (
	SELECT ` + projectCols + `,
		(SELECT MAX(v.published_at) FROM version v
		 WHERE v.project_id = project.id AND v.channel_rank = 3 AND v.state = 'published') AS released_at
	FROM project WHERE ` + where)
	if !f.IncludeTrashed {
		b.WriteString(" AND state = 'active'")
	}
	if f.Query != "" {
		b.WriteString(" AND instr(lower(name || char(31) || display_name || char(31) || description), lower(?)) > 0")
		args = append(args, f.Query)
	}
	if f.Visibility != "" {
		b.WriteString(" AND visibility = ?")
		args = append(args, string(f.Visibility))
	}
	if f.MemberOf != 0 {
		b.WriteString(" AND id IN (SELECT project_id FROM project_member WHERE account_id = ?)")
		args = append(args, f.MemberOf)
	}
	if f.Prerelease {
		b.WriteString(` AND (SELECT v.channel_rank FROM version v WHERE v.project_id = project.id AND v.state = 'published'
		 ORDER BY v.rel DESC, v.maj DESC, v.min DESC, v.channel_rank DESC, v.channel_num DESC LIMIT 1) < 3`)
	}
	b.WriteString(`)
SELECT l.id, l.name, l.display_name, l.description, l.visibility, l.state, l.trashed_at, l.purge_at,
	l.created_at, l.updated_at, l.released_at, pin.project_id IS NOT NULL
FROM listed l LEFT JOIN project_pin pin ON pin.account_id = ? AND pin.project_id = l.id
WHERE 1`)
	args = append(args, f.PinsOf)
	switch f.Pinned {
	case domain.PinnedOnly:
		b.WriteString(" AND pin.project_id IS NOT NULL ORDER BY pin.pinned_at, l.id LIMIT ?")
		return b.String(), append(args, f.Limit)
	case domain.PinnedExclude:
		b.WriteString(" AND pin.project_id IS NULL")
	}
	if c := f.After; c != nil {
		switch f.Sort {
		case domain.SortName:
			b.WriteString(" AND l.name > ?")
			args = append(args, c.Name)
		case domain.SortCreated:
			b.WriteString(" AND (l.created_at < ? OR l.created_at = ? AND l.id < ?)")
			args = append(args, c.CreatedAt, c.CreatedAt, c.ID)
		default:
			if c.ReleasedAt != nil {
				b.WriteString(` AND (l.released_at IS NULL OR l.released_at < ?
					OR l.released_at = ? AND (l.created_at < ? OR l.created_at = ? AND l.id < ?))`)
				args = append(args, *c.ReleasedAt, *c.ReleasedAt, c.CreatedAt, c.CreatedAt, c.ID)
			} else {
				b.WriteString(" AND l.released_at IS NULL AND (l.created_at < ? OR l.created_at = ? AND l.id < ?)")
				args = append(args, c.CreatedAt, c.CreatedAt, c.ID)
			}
		}
	}
	switch f.Sort {
	case domain.SortName:
		b.WriteString(" ORDER BY l.name")
	case domain.SortCreated:
		b.WriteString(" ORDER BY l.created_at DESC, l.id DESC")
	default:
		b.WriteString(" ORDER BY l.released_at DESC NULLS LAST, l.created_at DESC, l.id DESC")
	}
	b.WriteString(" LIMIT ?")
	return b.String(), append(args, f.Limit)
}

// ProjectSummary returns a project with its latest release and latest version per pre-release
// channel.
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

var latestProjectQuery = fmt.Sprintf(latestVersionsQuery, "AND project_id = ?")

// latestVersions finds the latest published version per channel of one project and records each in
// the summary target returns.
func (d *DB) latestVersions(ctx context.Context, projectID int64, target func(projectID int64) *domain.ProjectSummary) error {
	return d.scanLatest(ctx, latestProjectQuery, []any{projectID}, target)
}

// latestVersionsOf does the same for the projects ids in one query.
func (d *DB) latestVersionsOf(ctx context.Context, ids []int64, target func(projectID int64) *domain.ProjectSummary) error {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	q := fmt.Sprintf(latestVersionsQuery, "AND project_id IN (?"+strings.Repeat(", ?", len(ids)-1)+")")
	return d.scanLatest(ctx, q, args, target)
}

func (d *DB) scanLatest(ctx context.Context, q string, args []any, target func(projectID int64) *domain.ProjectSummary) error {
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

// readScopeWhere is the SQL condition on project rows selecting what scope may read.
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
