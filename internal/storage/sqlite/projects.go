package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"publishermcp/internal/domain"
)

const projectCols = "id, name, display_name, description, token_hint, state, trashed_at, purge_at, created_at, updated_at"

type rowScanner interface{ Scan(dest ...any) error }

func scanProject(r rowScanner) (domain.Project, error) {
	var (
		p                domain.Project
		trashed, purge   sql.NullInt64
		created, updated int64
	)
	err := r.Scan(&p.ID, &p.Name, &p.DisplayName, &p.Description, &p.TokenHint, &p.State, &trashed, &purge, &created, &updated)
	p.TrashedAt, p.PurgeAt = fromNullMS(trashed), fromNullMS(purge)
	p.CreatedAt, p.UpdatedAt = fromMS(created), fromMS(updated)
	return p, err
}

// CreateProject inserts an active project with its token hash and the audit entry in one
// transaction. A taken name (including a trashed project's) yields a project-exists conflict.
func (d *DB) CreateProject(ctx context.Context, p domain.Project, tokenHash [32]byte, audit domain.AuditEntry) (domain.Project, error) {
	p.State = domain.ProjectActive
	err := d.WithTx(ctx, func(tx Tx) error {
		err := tx.QueryRowContext(ctx, `INSERT INTO project
			(name, display_name, description, token_hash, token_hint, state, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			p.Name, p.DisplayName, p.Description, tokenHash[:], p.TokenHint, p.State, ms(p.CreatedAt), ms(p.UpdatedAt)).Scan(&p.ID)
		if isUniqueViolation(err) {
			return domain.Conflict(domain.ProblemProjectExists, fmt.Sprintf(
				"Project %q is already registered. Use the token in .publisher/credentials, or ask the admin "+
					"to rotate the project token if it was lost.", p.Name))
		}
		if err != nil {
			return fmt.Errorf("insert project: %w", err)
		}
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

// ProjectByTokenHash resolves an active project's token (rest.ProjectTokenResolver).
func (d *DB) ProjectByTokenHash(ctx context.Context, hash [32]byte) (id int64, name string, ok bool, err error) {
	err = d.reader.QueryRowContext(ctx,
		"SELECT id, name FROM project WHERE token_hash = ? AND state = 'active'", hash[:]).Scan(&id, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, nil
	}
	return id, name, err == nil, err
}

// ListProjects returns projects ordered by name with their latest published (not yanked or
// trashed) release and latest version per pre-release channel.
func (d *DB) ListProjects(ctx context.Context, includeTrashed bool) ([]domain.ProjectSummary, error) {
	q := "SELECT " + projectCols + " FROM project"
	if !includeTrashed {
		q += " WHERE state = 'active'"
	}
	out, index, err := d.queryProjects(ctx, q+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}

	// Latest published version per (project, channel); served by the version_order index.
	latest, err := d.reader.QueryContext(ctx, `SELECT project_id, rel, maj, min, channel_rank, channel_num, build, published_at
		FROM (SELECT project_id, rel, maj, min, channel_rank, channel_num, build, published_at,
		             ROW_NUMBER() OVER (PARTITION BY project_id, channel_rank
		                                ORDER BY rel DESC, maj DESC, min DESC, channel_num DESC) AS rn
		      FROM version WHERE state = 'published')
		WHERE rn = 1`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = latest.Close() }()
	for latest.Next() {
		var (
			pid, at int64
			v       domain.Version
			rank    uint8
		)
		if err := latest.Scan(&pid, &v.Release, &v.Major, &v.Minor, &rank, &v.Counter, &v.Build, &at); err != nil {
			return nil, err
		}
		i, ok := index[pid]
		if !ok {
			continue // trashed project not requested
		}
		v.Channel = domain.Channel(rank)
		ref := domain.VersionRef{Version: v, PublishedAt: fromMS(at)}
		if v.Channel == domain.ChannelRelease {
			out[i].LatestRelease = &ref
			continue
		}
		if out[i].LatestPre == nil {
			out[i].LatestPre = make(map[domain.Channel]domain.VersionRef, 3)
		}
		out[i].LatestPre[v.Channel] = ref
	}
	return out, latest.Err()
}

func (d *DB) queryProjects(ctx context.Context, q string) ([]domain.ProjectSummary, map[int64]int, error) {
	rows, err := d.reader.QueryContext(ctx, q)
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
