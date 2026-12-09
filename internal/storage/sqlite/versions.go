package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"publishermcp/internal/domain"
)

const versionKeyWhere = "v.rel = ? AND v.maj = ? AND v.min = ? AND v.channel_rank = ? AND v.channel_num = ?"

func keyArgs(k domain.VersionKey) []any {
	return []any{k.Release, k.Major, k.Minor, uint8(k.Channel), k.Counter}
}

// ListVersions lists a project's versions newest first (data-model ordering). Changelogs carry the
// summary only; files are not loaded.
func (d *DB) ListVersions(ctx context.Context, projectID int64, f domain.VersionFilter) ([]domain.VersionRecord, error) {
	var (
		q    strings.Builder
		args = []any{projectID}
	)
	q.WriteString(`SELECT v.id, p.name, v.rel, v.maj, v.min, v.channel_rank, v.channel_num, v.build, v.state,
		v.published_at, v.published_by, v.trashed_at, v.purge_at,
		coalesce(json_extract(v.changelog_json, '$.summary'), ''), coalesce(v.source_commit, ''), v.source_dirty
		FROM version v JOIN project p ON p.id = v.project_id
		WHERE v.project_id = ? AND v.state IN ('published'`)
	if f.IncludeYanked {
		q.WriteString(", 'yanked'")
	}
	if f.IncludeTrashed {
		q.WriteString(", 'trashed'")
	}
	q.WriteString(")")
	if len(f.Channels) > 0 {
		q.WriteString(" AND v.channel_rank IN (?" + strings.Repeat(", ?", len(f.Channels)-1) + ")")
		for _, c := range f.Channels {
			args = append(args, uint8(c))
		}
	}
	if f.After != nil {
		q.WriteString(" AND (v.rel, v.maj, v.min, v.channel_rank, v.channel_num) < (?, ?, ?, ?, ?)")
		args = append(args, keyArgs(*f.After)...)
	}
	q.WriteString(" ORDER BY v.rel DESC, v.maj DESC, v.min DESC, v.channel_rank DESC, v.channel_num DESC LIMIT ?")
	args = append(args, f.Limit)

	rows, err := d.reader.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.VersionRecord, 0, f.Limit)
	for rows.Next() {
		var (
			r              domain.VersionRecord
			rank           uint8
			at             int64
			trashed, purge sql.NullInt64
		)
		if err := rows.Scan(&r.ID, &r.Project, &r.Version.Release, &r.Version.Major, &r.Version.Minor, &rank,
			&r.Version.Counter, &r.Version.Build, &r.State, &at, &r.PublishedBy, &trashed, &purge, &r.Changelog.Summary,
			&r.Source.Commit, &r.Source.Dirty); err != nil {
			return nil, err
		}
		r.ProjectID = projectID
		r.Version.Channel = domain.Channel(rank)
		r.PublishedAt, r.TrashedAt, r.PurgeAt = fromMS(at), fromNullMS(trashed), fromNullMS(purge)
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetVersion returns a version with its full changelog and files, looked up by identity key (build
// metadata ignored), in any state.
func (d *DB) GetVersion(ctx context.Context, projectID int64, key domain.VersionKey) (domain.VersionRecord, bool, error) {
	r, err := getVersion(ctx, d.reader, projectID, key)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.VersionRecord{}, false, nil
	}
	return r, err == nil, err
}

func getVersion(ctx context.Context, q querier, projectID int64, key domain.VersionKey) (domain.VersionRecord, error) {
	var (
		r              domain.VersionRecord
		rank           uint8
		at             int64
		trashed, purge sql.NullInt64
		clJSON         string
		commit         sql.NullString
	)
	err := q.QueryRowContext(ctx, `SELECT v.id, p.name, v.rel, v.maj, v.min, v.channel_rank, v.channel_num, v.build,
		v.state, v.published_at, v.published_by, v.trashed_at, v.purge_at,
		v.changelog_json, v.changelog_md, v.changelog_text, v.changelog_html, v.source_commit, v.source_dirty
		FROM version v JOIN project p ON p.id = v.project_id
		WHERE v.project_id = ? AND `+versionKeyWhere,
		append([]any{projectID}, keyArgs(key)...)...).Scan(
		&r.ID, &r.Project, &r.Version.Release, &r.Version.Major, &r.Version.Minor, &rank, &r.Version.Counter,
		&r.Version.Build, &r.State, &at, &r.PublishedBy, &trashed, &purge,
		&clJSON, &r.Rendered.Markdown, &r.Rendered.Text, &r.Rendered.HTML, &commit, &r.Source.Dirty)
	if err != nil {
		return r, err
	}
	r.ProjectID = projectID
	r.Version.Channel = domain.Channel(rank)
	r.PublishedAt, r.TrashedAt, r.PurgeAt = fromMS(at), fromNullMS(trashed), fromNullMS(purge)
	r.Source.Commit = commit.String
	if r.Changelog, err = domain.ParseChangelog([]byte(clJSON)); err != nil {
		return r, fmt.Errorf("stored changelog of version %d: %w", r.ID, err)
	}
	r.Files, err = versionFiles(ctx, q, r.ID)
	return r, err
}

func versionFiles(ctx context.Context, q querier, versionID int64) ([]domain.File, error) {
	rows, err := q.QueryContext(ctx,
		"SELECT name, role, sha256, size, content_type FROM file WHERE version_id = ? ORDER BY ordinal", versionID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var files []domain.File
	for rows.Next() {
		var (
			f    domain.File
			role string
			sum  []byte
		)
		if err := rows.Scan(&f.Name, &role, &sum, &f.Size, &f.ContentType); err != nil {
			return nil, err
		}
		f.Role, f.SHA256 = domain.FileRole(role), toHash(sum)
		files = append(files, f)
	}
	return files, rows.Err()
}

// SourceCheckpoints returns the recorded sources of a project's most recent non-trashed versions,
// newest first (FR-058). Yanked versions count: their changes were released and described.
func (d *DB) SourceCheckpoints(ctx context.Context, projectID int64, limit int) ([]domain.Checkpoint, error) {
	var out []domain.Checkpoint
	err := scanRows(ctx, d.reader, func(r rowScanner) error {
		var (
			c  domain.Checkpoint
			at int64
		)
		err := r.Scan(&c.Version, &c.Source.Commit, &c.Source.Dirty, &at)
		c.PublishedAt = fromMS(at)
		out = append(out, c)
		return err
	}, `SELECT version, source_commit, source_dirty, published_at FROM version
		WHERE project_id = ? AND source_commit IS NOT NULL AND state <> 'trashed'
		ORDER BY published_at DESC, id DESC LIMIT ?`, projectID, limit)
	return out, err
}
