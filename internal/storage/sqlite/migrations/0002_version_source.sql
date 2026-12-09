-- Source commit checkpoints (FR-057, FR-058): the commit a version was built from.

ALTER TABLE version ADD COLUMN source_commit TEXT
    CHECK (source_commit IS NULL OR (length(source_commit) IN (40, 64) AND source_commit NOT GLOB '*[^0-9a-f]*'));
ALTER TABLE version ADD COLUMN source_dirty INTEGER NOT NULL DEFAULT 0
    CHECK (source_dirty IN (0, 1) AND (source_dirty = 0 OR source_commit IS NOT NULL));

CREATE INDEX version_checkpoint ON version (project_id, published_at DESC) WHERE source_commit IS NOT NULL;

-- The source is part of the immutable published content.
DROP TRIGGER version_immutable;
CREATE TRIGGER version_immutable BEFORE UPDATE ON version
WHEN NEW.project_id IS NOT OLD.project_id OR NEW.version IS NOT OLD.version
  OR NEW.rel IS NOT OLD.rel OR NEW.maj IS NOT OLD.maj OR NEW.min IS NOT OLD.min
  OR NEW.channel_rank IS NOT OLD.channel_rank OR NEW.channel_num IS NOT OLD.channel_num
  OR NEW.build IS NOT OLD.build OR NEW.published_at IS NOT OLD.published_at
  OR NEW.published_by IS NOT OLD.published_by OR NEW.changelog_json IS NOT OLD.changelog_json
  OR NEW.changelog_md IS NOT OLD.changelog_md OR NEW.changelog_text IS NOT OLD.changelog_text
  OR NEW.changelog_html IS NOT OLD.changelog_html
  OR NEW.source_commit IS NOT OLD.source_commit OR NEW.source_dirty IS NOT OLD.source_dirty
BEGIN
    SELECT RAISE(ABORT, 'published version content is immutable');
END;
