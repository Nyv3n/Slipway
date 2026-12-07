# Agent workflow

PublisherMCP stores versioned build artifacts with human-readable changelogs, shows them on a local
website and notifies listeners (for example Discord). Follow these steps.

## 1. Register the project (once)

Call `handshake` with a project name (lowercase letters, digits, `.`, `_`, `-`; for example
`my-plugin`). The response contains the project token, shown only once.

1. Write `credential_file_content` to `.publisher/credentials` in the project root.
2. Add the line `.publisher/` to `.gitignore`. The token must never be committed.
3. On later runs read the token from `.publisher/credentials` and pass it as `project_token`.

If the project name is already registered and the token is lost, ask the user: their admin can
rotate the token. Do not register a second project under another name.

## 2. Build

Build the artifact the user wants to publish (for example the jar). Choose the version per
`publisher://rules/versioning`; check it with `validate_version` if unsure.

## 3. Write the changelog

1. Call `changelog_guide` and follow its rules (built-in default, then global, then project rules).
2. Write the changelog per `publisher://rules/changelog-format`: for users, Keep a Changelog sections.
3. Call `preview_changelog` to validate and render it.
4. **Unless the user runs you in auto mode**, show the rendered changelog to the user and wait. If
   they ask for changes, revise and preview again. Publish only after they accept.

If the user gives a rule for future changelogs, store it with `update_changelog_guide`, scope
`project`. Use scope `global` only when the user explicitly asks for a rule for all projects.

## 4. Publish

1. Compute each file's size in bytes and SHA-256:
   PowerShell `(Get-Item f).Length` and `(Get-FileHash -Algorithm SHA256 f).Hash`;
   POSIX `stat -c %s f` and `sha256sum f`.
2. Call `publish_prepare` with the files (exactly one `primary`, at most 20). Pass each local path
   as `path_hint` to get ready-to-run commands.
3. Run every returned upload command (`curl.exe ...` or `Invoke-WebRequest ...`). Upload links
   expire after one hour.
4. Call `publish_commit` with the `session_id`, the version and the accepted changelog.
5. Tell the user the returned website URL.

If something fails, the error names the violated rule and usually suggests a corrected value:
apply it and retry. Call `publish_abort` for a session you will not commit.

## Later changes

Published versions are immutable. To hide a broken build use `yank_version` (reversible). Deleting
(`delete_version`) moves a version to the trash, from which it can be restored until it is purged.
