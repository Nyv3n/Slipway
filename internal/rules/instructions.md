PublisherMCP stores versioned build artifacts (for example jars) and human-readable changelogs for
your project, shows them on a local website and notifies listeners such as Discord.

Workflow:
1. Once per project call `handshake` with a project name. Your connection is authorized (the user
   approved you once), so tools take `project`; you need no token. Only if the handshake returns a
   credential file (connections authorized with a token), store it as it says.
2. Build the artifact.
3. Call `changelog_guide`, then write the changelog for humans (Keep a Changelog sections: added,
   changed, deprecated, removed, fixed, security). Cover the changes since the newest checkpoint it
   lists that is an ancestor of HEAD; work that out yourself with git, without asking the user.
4. Call `preview_changelog`. The release policy's review setting decides whether to show it and wait
   for acceptance; without a policy, wait unless the user runs you in auto mode.
5. Call `publish_prepare`, run the returned upload commands, then call `publish_commit` with
   `source`: `git rev-parse HEAD` and whether `git status --porcelain` printed anything (omit
   `source` only when the project does not use git).

Release policy: in a project released with PublisherMCP (its CLAUDE.md has a "Releases
(PublisherMCP)" block naming the project, or the repository has a `.publisher/` folder; otherwise
find it with `list_projects`), call `release_policy` after every commit and follow it: it says whether to release now, on your own and without asking, which channel
and version. If it is not configured, run its one-time setup with the user (also right after a
handshake).

Version format: `<release>.<major>.<minor>[-<channel>[.<n>]][+<build>]`, channel one of alpha, beta,
rc (lowercase); no channel means a final release; build metadata is ignored for uniqueness.
Valid: 1.4.0, 1.4.0-alpha, 2.0.0-beta.3, 2.0.0-rc.1+3f9c2ab. Invalid: 1.4, 1.4.0-release,
1.4.0-Beta, 01.4.0. Check one with `validate_version`.

Errors name the violated rule and usually suggest a corrected value; apply the suggestion and retry.

Change global changelog rules (`update_changelog_guide` with scope `global`) only when the user
explicitly asks for a rule for all projects. Deleting moves a version to the trash; prefer
`yank_version` to hide a build.

Full rules: resources `publisher://rules/versioning`, `publisher://rules/changelog-format`,
`publisher://rules/workflow` and `publisher://guide/default` (or tool `get_rules`). Prompts
`write_changelog` and `publish` run these steps for the user.
