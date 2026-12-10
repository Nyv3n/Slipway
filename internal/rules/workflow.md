# Agent workflow

PublisherMCP stores versioned build artifacts with human-readable changelogs, shows them on your
team's website and notifies listeners (for example Discord). Follow these steps.

## 1. Register the project (once)

Call `handshake` with a project name (lowercase letters, digits, `.`, `_`, `-`; for example
`my-plugin`). Your MCP connection is authorized (the user approved you once with OAuth), so every
tool takes the project name as `project` and you never handle a token. The user who approved you
becomes the project's maintainer, and you act with their rights: you can publish where they are a
maintainer, and a project they may not see does not exist for you.

If the project name is already registered, ask the user: a maintainer of that project can add them
as a member. Do not register a second project under another name. Servers and CI that download
builds use deploy tokens, which a maintainer creates on the project page; never ask for one.

Then run the release setup (below).

## Release policy (when to release)

The user decides once per project how and when it is released; agents then release on their own.

- After every commit in a project released with PublisherMCP, call `release_policy` with
  `project` and follow it. The project's CLAUDE.md release block names the project; otherwise find
  it with `list_projects` (match the repository) and confirm it during the setup. When it says to release, do steps 2-4 without asking the user; choose the channel and version
  as it says.
- If it is not configured, run the setup it describes once: ask the user its four questions, store
  the answers with `set_release_policy` and add the returned `agent_instructions` to the project's
  CLAUDE.md (or AGENTS.md), then commit. If no one can answer, do not release on your own.
- The "when" answer is a trigger from the shared catalog (`list_release_triggers`). If none fits the
  user's rule, never store the closest one and keep the real rule elsewhere: propose a new trigger
  (short snake_case name, one sentence saying when to release), confirm it with the user, add it
  with `add_release_trigger` and use it. Other agents and projects can use it afterwards.
- Change the policy only when the user asks.

## 2. Build

Build the artifact the user wants to publish (for example the jar). Choose the version per
`publisher://rules/versioning`; check it with `validate_version` if unsure.

## 3. Write the changelog

1. Call `changelog_guide` and follow its rules (built-in default, then global, then project rules).
2. Find what changed since the last release, yourself and without asking the user. `changelog_guide`
   lists the project's checkpoints: published versions with the commit each was built from, newest
   first.
   - Take the first checkpoint whose commit is an ancestor of HEAD
     (`git merge-base --is-ancestor <commit> HEAD` exits 0) and read `git log --no-merges <commit>..HEAD`,
     plus uncommitted changes (`git status --porcelain`, `git diff HEAD`). If that checkpoint was built
     with uncommitted changes, leave out what it already shipped.
   - If no checkpoint is an ancestor (rewritten history, another branch), use the commits since the
     newest checkpoint's publish time (`git log --since=<time>`).
   - Without checkpoints: for the first release describe what the project offers; otherwise the
     changes since the latest published version's date.
   - Without git: use what you know about the changes from this session and the project files.
3. Write the changelog per `publisher://rules/changelog-format`: for users, Keep a Changelog sections.
   Translate commits into what users notice; leave out internal work.
4. Call `preview_changelog` to validate and render it.
5. **If the release policy has review on** (or, without a policy, unless the user runs you in auto
   mode), show the rendered changelog to the user and wait. If they ask for changes, revise and preview
   again. Publish only after they accept. With review off, publish directly.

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
4. Call `publish_commit` with the `session_id`, the version, the accepted changelog and `source`:
   `commit` = `git rev-parse HEAD`, `dirty` = true if `git status --porcelain` printed anything. This
   becomes the checkpoint the next changelog starts from. Omit `source` only without git.
5. Tell the user the returned website URL.

If something fails, the error names the violated rule and usually suggests a corrected value:
apply it and retry. Call `publish_abort` for a session you will not commit.

## Later changes

Published versions are immutable. To hide a broken build use `yank_version` (reversible). Deleting
(`delete_version`) moves a version to the trash, from which it can be restored until it is purged.
