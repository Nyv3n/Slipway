PublisherMCP stores versioned build artifacts (for example jars) and human-readable changelogs for
your project, shows them on a local website and notifies listeners such as Discord.

Workflow:
1. Once per project call `handshake` with a project name. Save the returned token in
   `.publisher/credentials` and add `.publisher/` to `.gitignore`. Pass it as `project_token`.
2. Build the artifact.
3. Call `changelog_guide`, then write the changelog for humans (Keep a Changelog sections: added,
   changed, deprecated, removed, fixed, security).
4. Unless the user runs you in auto mode, show the `preview_changelog` output to the user and wait for
   acceptance before publishing.
5. Call `publish_prepare`, run the returned upload commands, then call `publish_commit`.

Version format: `<release>.<major>.<minor>[-<channel>[.<n>]][+<build>]`, channel one of alpha, beta,
rc (lowercase); no channel means a final release. Valid: 1.4.0, 1.4.0-alpha, 2.0.0-beta.3,
2.0.0-rc.1+3f9c2ab. Invalid: 1.4, 1.4.0-release, 1.4.0-Beta, 01.4.0. Full rules: resource
`publisher://rules/versioning`.

Errors name the violated rule and usually suggest a corrected value; apply the suggestion and retry.
Change global changelog rules only when the user explicitly asks for a rule for all projects.
Deleting moves a version to the trash; prefer `yank_version` to hide a build.
