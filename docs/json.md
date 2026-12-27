# Use `punch` in scripts

With `--json`, four commands print JSON instead of text:

```sh
punch list --json
punch search json --json
punch info ripgrep --json
punch outdated --json
```

For example, this prints the name of every tool that has an upgrade:

```sh
punch outdated --json | jq -r '.[].name'
```

## What you can rely on

- A field is never renamed or removed, and its type and meaning never change.
- Every field listed here is always there. It is `null` if it has no value.
- New fields may be added, and so may new values of `catalogue`. Ignore what you don't
  know.

The order of fields, the whitespace, and the wording of `problem` and `notes` may change.

## When something goes wrong

Warnings and errors go to standard error, and exit codes are the same as without
`--json`. `list`, `search` and `outdated` print an array, and `info` prints one object.

- An empty array, `[]`, means that there is nothing to list. For `search`, the exit code
  is then 1.
- If a command fails before it has a result, it prints nothing on standard output, and
  the exit code is not 0.
- If `outdated` cannot check some tools, it leaves them out and exits with 1. Look at the
  exit code before you conclude that all is up to date.

## `punch list`

| Field | Type | Meaning |
| --- | --- | --- |
| `name` | string | The tool's name |
| `version` | string | The installed version |
| `track` | string or null | The versions that it follows, as you would write them after `@`: `latest`, `22` or `22.3.0`. `null` if `punch.toml` has none that is valid |

## `punch search`

| Field | Type | Meaning |
| --- | --- | --- |
| `name` | string | The tool's name |
| `description` | string or null | What it is |
| `newestVersion` | string or null | The version that `punch install` would pick. `null` if that is not known, as for your own recipes |
| `catalogue` | string or null | Where its recipe is: `shared`, or `personal` for your own. `null` if `PUNCH_CATALOGUE` is set |
| `isOverride` | boolean | Whether your own recipe takes the place of a shared one |
| `problem` | string or null | Why it cannot be installed here. `null` if no reason is known |

## `punch outdated`

| Field | Type | Meaning |
| --- | --- | --- |
| `name` | string | The tool's name |
| `version` | string | The installed version |
| `newVersion` | string | The version that `punch upgrade` would install |
| `track` | string or null | As for `list` |
| `catalogue` | string or null | Where the recipe for the new version is, as for `search` |
| `hasMoved` | boolean | Whether the installed version is from elsewhere than the recipe now says, because you added or removed a recipe of your own. `newVersion` may then be the same version or an older one |

## `punch info`

| Field | Type | Meaning |
| --- | --- | --- |
| `name` | string | The tool's name |
| `description` | string or null | What it is |
| `upstream` | string or null | Where its author publishes it |
| `catalogue` | string or null | As for `search`. Also `null` if there is no recipe |
| `isOverride` | boolean | As for `search` |
| `newestVersion` | string or null | The version that `punch install` would pick, or `null` if that is not known |
| `commands` | array of strings, or null | The commands that it provides, or `null` if they are not known |
| `version` | string or null | The installed version, or `null` if it is not installed |
| `isWanted` | boolean or null | Whether it is listed in `punch.toml`, or `null` if that cannot be read |
| `track` | string or null | As for `list` |
| `hasMoved` | boolean | As for `outdated`. `false` if that is not known |
| `previousVersion` | string or null | The version that `punch rollback` would return to |
| `skippedVersion` | string or null | The version that you rolled back from, which upgrades skip |
| `isOutdated` | boolean or null | Whether `punch upgrade` would change it. `null` if it is not installed or could not be checked |
| `newVersion` | string or null | The version that `punch upgrade` would install, if `isOutdated` is `true` |
| `notes` | array of strings | What is missing above and why, and other remarks. Also on standard error |
