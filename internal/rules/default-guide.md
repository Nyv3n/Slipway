## Audience and tone

- Write for the people who use the artifact (players, server owners, integrators), in plain
  language. Assume they have not seen the code or the commits.
- Describe what changed for them, not how it was implemented. Prefer "You can now …" and
  "Fixed … when …" over technical internals.
- Be specific and brief: one change per entry, one or two sentences.

## What to include

- Put each change in its Keep a Changelog section: `added`, `changed`, `deprecated`, `removed`,
  `fixed`, `security`. Most important changes first within each section.
- If users must act (change a configuration, run a migration, update a dependency, regenerate a
  file), say exactly what to do and show an example in a fenced code block.
- Name commands, permissions, configuration keys and file names in `code` formatting, with their
  default values when new.
- Mark breaking changes with **Breaking:** at the start of the entry and mention them in the
  summary.
- Use the summary for a one-sentence overview when the release has a theme or a breaking change;
  omit it otherwise.

## What to leave out

- Internal work (refactoring, tests, build or CI changes, dependency bumps) unless users notice it.
- Issue numbers, commit hashes and developer names, unless the project rules ask for them.
- Vague entries such as "Bug fixes", "Improvements" or "Various changes".

## Template

```json
{
  "summary": "Optional one sentence about the release.",
  "sections": {
    "added": ["You can now …"],
    "changed": ["… now …"],
    "fixed": ["Fixed … when …"]
  }
}
```

## Example

```json
{
  "summary": "Homes can now be shared, and teleport delays are configurable.",
  "sections": {
    "added": [
      "`/home share <player>` lets another player use one of your homes.",
      "New option `teleport.delay-seconds` (default `3`) sets the wait before a teleport:\n```yaml\nteleport:\n  delay-seconds: 5\n```"
    ],
    "changed": ["**Breaking:** the permission `homes.use` is now `homes.home`; update your permission plugin."],
    "fixed": ["Fixed homes in the Nether being lost after a server restart."]
  }
}
```
