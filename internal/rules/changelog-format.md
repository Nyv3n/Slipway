# Changelog format

Every version carries a structured changelog. It is written for **humans who use the artifact**
(server admins, players, other developers using a library), not for the developers who made it.

```json
{
  "summary": "Optional short summary of the release.",
  "sections": {
    "added": ["Support for X."],
    "changed": [],
    "deprecated": [],
    "removed": [],
    "fixed": ["Crash when Y."],
    "security": []
  }
}
```

## Sections (Keep a Changelog)

| Key | Use for |
|---|---|
| `added` | new features |
| `changed` | changes in existing behaviour or configuration |
| `deprecated` | features that will be removed later |
| `removed` | features removed now |
| `fixed` | bug fixes |
| `security` | vulnerability fixes |

Keys are lowercase; other keys are rejected (rule `changelog.section`, with a suggestion such as
`features` → `added`). Empty sections may be omitted and are not shown.

## Limits

- At least one entry in total (rule `changelog.empty`).
- Each entry 1–2000 characters (rule `changelog.entry`); summary at most 500 characters
  (`changelog.summary`); the whole changelog at most 64 KiB (`changelog.size`).
- Valid text only: no control characters other than line breaks and tabs.

## Formatting

Entries are Markdown: `**bold**`, `_italic_`, `` `code` ``, `~~strikethrough~~`, links to `http`,
`https` or `mailto` addresses and fenced code blocks (for configuration examples). Raw HTML is shown
as text, images are shown as their description, and other link targets are removed.

The service renders each changelog once, at publish, as Markdown, plain text and HTML; the website,
copy buttons and listeners (e.g. Discord) all use these renderings.

## Writing good entries

- One change per entry, starting with what the user notices: "Added a `/home` command" rather than
  "Refactored CommandRegistry".
- Mention required actions explicitly, for example a configuration key that changed, with an example.
- Leave out internal changes (refactorings, tests, CI) unless they affect users.
- Follow the project's own rules from `changelog_guide`; they take precedence over this document.
- Check the result with `preview_changelog` (REST: `POST /api/v1/preview/changelog`) before
  publishing.
