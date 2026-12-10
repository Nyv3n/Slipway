-- Link existing audit entries to their project for the project audit view (FR-105), with the same
-- rule as domain.AuditProject: targets "project:<name>" and "<name>@<version>", or a bare project
-- name for project, version, member and deploy-token actions. New entries are linked on insert.
UPDATE audit_entry SET project_id = (
    SELECT p.id FROM project p WHERE p.name = CASE
        WHEN audit_entry.target LIKE 'project:%' THEN substr(audit_entry.target, 9)
        WHEN instr(audit_entry.target, '@') > 0 THEN substr(audit_entry.target, 1, instr(audit_entry.target, '@') - 1)
        WHEN audit_entry.action LIKE 'project.%' OR audit_entry.action LIKE 'version.%'
          OR audit_entry.action LIKE 'member.%' OR audit_entry.action LIKE 'deploy-token.%' THEN audit_entry.target
    END)
WHERE project_id IS NULL;
