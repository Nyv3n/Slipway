# Versioning rules

Every published version has the form

```text
<release>.<major>.<minor>[-<channel>[.<counter>]][+<build>]
```

| Part | Rule | Example |
|---|---|---|
| `release`, `major`, `minor` | whole numbers 0–2147483647, no leading zeros, no sign, no `v` prefix; all three required | `1.4.0` |
| `channel` | one of `alpha`, `beta`, `rc`, lowercase; omit it for a final release | `-beta` |
| `counter` | optional, separated by a dot, positive (starts at 1), no leading zeros | `-beta.3` |
| `build` | optional metadata after `+`: dot-separated identifiers of letters, digits and `-` | `+3f9c2ab` |

The whole string is at most 128 characters.

## Meaning of the parts

- `release` – a new generation or line of the product; raise it for a fundamentally new product line.
- `major` – incompatible changes for users (removed features, changed configuration or behaviour that
  needs action).
- `minor` – compatible changes: new features and fixes.
- Raising a part resets the parts to its right to 0: `1.4.2` → `1.5.0` → `2.0.0`.

## Channels and ordering

Pre-releases come before the final release of the same number:

```text
1.4.0-alpha < 1.4.0-alpha.2 < 1.4.0-beta < 1.4.0-beta.1 < 1.4.0-rc.1 < 1.4.0
```

Versions are ordered by `release`, `major`, `minor`, then channel (`alpha` < `beta` < `rc` < final),
then counter (no counter sorts before `.1`). Build metadata is ignored for ordering.

## Uniqueness

A version can be published once per project. Build metadata does not make a version distinct:
after `2.0.0+abc` is published, `2.0.0+def` is rejected as already existing. Published versions
never change; publish a new version instead. Any unused version may be published, including one
lower than the latest (for example a fix for an older line).

## Examples

Valid: `1.4.0`, `1.4.0-alpha`, `2.0.0-beta.3`, `2.0.0-rc.1+3f9c2ab`, `0.1.0`, `10.0.0-rc.12`.

| Invalid | Why | Use instead |
|---|---|---|
| `1.4` | three parts required | `1.4.0` |
| `1.4.0-release` | a final release has no channel | `1.4.0` |
| `1.4.0-Beta` | channels are lowercase | `1.4.0-beta` |
| `01.4.0` | no leading zeros | `1.4.0` |
| `1.4.0-beta1` | counter needs a dot | `1.4.0-beta.1` |
| `1.4.0-beta.0` | counters start at 1 | `1.4.0-beta.1` |
| `v1.4.0` | no prefix | `1.4.0` |
| `1.4.0-snapshot` | unknown channel | `1.4.0-alpha` |

## When a version is rejected

The error names the violated rule (`version.format`, `version.number`, `version.channel`,
`version.counter`, `version.build`, `version.length`, `version.unique`), repeats the submitted value
and usually suggests the corrected version. Apply the suggestion if it matches your intent, or check
a version first with `validate_version` (REST: `POST /api/v1/preview/version`).
