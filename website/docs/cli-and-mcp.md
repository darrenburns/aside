---
title: CLI and MCP Reference
description: Reference for Aside's CLI commands, flags, MCP tools, anchor JSON formats, and limits.
section: Reference
order: 10
---

# CLI and MCP Reference

## `aside`

```sh
aside [options]
```

### Target and review flags

| Flag | Default | Description |
| --- | --- | --- |
| `--repo <path>` | `.` | Repository to open (read-only) |
| `--base <ref>` | `""` | Compare the merge-base of this ref against `--head` |
| `--head <ref>` | `HEAD` | Head ref for `--base` |
| `--pr <num\|url>` | `""` | GitHub PR number or URL; repeat in review order for a stack |
| `--review <id>` | `""` | Open a saved review by ID |
| `--review-set <ids>` | `""` | Comma-separated saved PR review IDs in order (used with `--review`) |
| `--open-unread` | `true` | Without target flags, open the review with the newest unread agent activity |
| `--all-files` | `false` | Include unchanged tracked files in the sidebar |

### Display and configuration flags

| Flag | Default | Description |
| --- | --- | --- |
| `--view <mode>` | `unified` | `unified` or `split` (`side-by-side`, `sidebyside`) |
| `--theme <name>` | `lantern` | Theme name (see [Configuration](./configuration.md#themes)) |
| `--sidebar` | `true` | Show the file sidebar |
| `--sidebar-gradient <val>` | `theme` | `theme`, `off`, or a theme name |
| `--show-symbols` | `true` | Show `+/-` diff signs |
| `--wrap` | `true` | Wrap long code lines |
| `-w`, `--ignore-whitespace` | `false` | Ignore whitespace changes |
| `--intraline-style <mode>` | `background` | `background` (`bg`), `underline`, or `off` |
| `--nerd-fonts <mode>` | `auto` | `auto`, `true`, or `false` |
| `--config <path>` | `""` | Explicit YAML configuration file |
| `--no-config` | `false` | Ignore configuration files |
| `--version` | `false` | Print version and exit |

### Instance and pairing flags

| Flag | Default | Description |
| --- | --- | --- |
| `--instance <id>` | `$ASIDE_INSTANCE` or `pid-<PID>` | Name this Aside UI instance |
| `--owner <endpoint>` | `""` | Terminal endpoint of the paired agent pane |
| `--owner-host <host>` | active host | Terminal host type for `--owner` (`hc`, `custom`, `none`) |

## `aside setup`

```sh
aside setup
```

Installs or updates the bundled `aside-review` skill at `~/.claude/skills/aside-review/SKILL.md` (or `$CLAUDE_CONFIG_DIR/skills/aside-review/SKILL.md` when `CLAUDE_CONFIG_DIR` is set). Leaves symlinks and MCP registrations untouched.

## `aside show`

```sh
aside show [--id review | --pr num/url ... | --repo path] [options]
```

Opens or refreshes a review and routes it to an existing or newly split Aside pane, printing JSON with `review_id`, `action` (`switched`, `already_open`, `queued`, `spawned`, or `unavailable`), `instance_id`, `host`, `endpoint`, and `focused`.

| Flag | Default | Description |
| --- | --- | --- |
| `--id <id>` | `""` | Saved review ID to display |
| `--pr <num\|url>` | `""` | PR number or URL (repeatable for an ordered set) |
| `--base <ref>` | `""` | Base ref |
| `--head <ref>` | `HEAD` | Head ref |
| `--repo <path>` | `.` | Repository path |
| `--instance <id>` | `""` | Target a specific Aside instance |
| `--focus` | `false` | Focus the Aside pane after showing |
| `--new-pane` | `false` | Split a new Aside pane instead of reusing one |
| `--force` | `false` | Switch immediately even if another open PR is active |
| `--takeover` | `false` | Claim ownership of an existing pane and switch immediately |
| `--config <path>` | `""` | Configuration file |
| `--no-config` | `false` | Ignore configuration |

## `aside review`

```sh
aside review <open|list|read|publish|feedback|wait|reply|status> [options]
```

Run inside the target repository or pass `--repo /abs/path`. Full GitHub PR URLs also work without a local checkout.

| Subcommand | Key flags | Purpose |
| --- | --- | --- |
| `open` | `--repo`, `--base`, `--head`, `--pr` (repeatable), `--show`, `--focus`, `--new-pane`, `--instance`, `--takeover` | Capture a snapshot and open or refresh a review (or PR stack) |
| `list` | `--repo` | List saved reviews for this repository, newest first |
| `read` | `--repo`, `--id`, `--snapshot` | Read submitted threads and one snapshot's diff |
| `publish` | `--repo`, `--input` (default `-` stdin) | Publish 1–100 annotations (and optional `walkthrough`) from JSON |
| `feedback` | `--repo`, `--id`, `--since` (`0`), `--format` (`json`\|`markdown`) | Read submitted, unresolved threads updated after `--since` |
| `wait` | `--repo`, `--id`, `--since` (`0`), `--timeout` (`30m`; `0` = unlimited), `--format` (`json`\|`markdown`) | Block until new user feedback arrives (`0` feedback, `2` timeout, `1` error, `130` interrupted) |
| `reply` | `--repo`, `--id`, `--thread`, `--author` (`agent`), `--body` or `--body-file` (`-` stdin) | Add a reply to a submitted thread |
| `status` | `--repo`, `--id`, `--thread`, `--status` (`open`\|`addressed`), `--author` (`agent`) | Mark a thread `open` or `addressed` (`resolved` is reserved for the user) |

## `aside mcp`

```sh
aside mcp [--repo /abs/path/to/project]
```

Runs Aside's MCP server over stdio. Without `--repo`, one server handles any repository passed via the `repo` parameter. Appending `--repo` restricts the server to that repository and its linked worktrees.

### MCP tools

| Tool | Parameters | Description |
| --- | --- | --- |
| `aside_open` | `repo`, `base`, `head`, `pr`, `prs`, `show`, `focus`, `new_pane`, `instance`, `takeover` | Open or refresh a review or ordered PR stack |
| `aside_list` | `repo` | List saved reviews for `repo`, newest first |
| `aside_read` | `repo`, `id`, `snapshot` | Read submitted threads and one snapshot's diff |
| `aside_publish` | `repo`, `id`, `author`, `walkthrough`, `annotations` | Publish 1–100 annotations (and optional ordered walkthrough) atomically |
| `aside_feedback` | `repo`, `id`, `since` | Read submitted, unresolved threads newer than `since` |
| `aside_wait` | `repo`, `id`, `since`, `timeout` (seconds: default `300`, max `3600`) | Wait for new user feedback (`timed_out: true` when none arrives) |
| `aside_reply` | `repo`, `id`, `thread`, `author`, `body` | Reply inside a submitted thread |
| `aside_status` | `repo`, `id`, `thread`, `author`, `status` (`open`\|`addressed`) | Set thread status to `open` or `addressed` |

## Anchor JSON formats

`aside_publish` and `aside review publish` take one JSON request. Each annotation provides a stable `key`, `snapshot`, repository-relative `path`, an anchor, `kind` (`finding` or `explanation`), and Markdown `body` (plus optional `title` for walkthrough stops).

### One side (`old` or `new`)

```json
{
  "id": "REVIEW_ID",
  "author": "review-agent",
  "annotations": [
    {
      "key": "blank-name-regression",
      "snapshot": "SNAPSHOT_ID",
      "path": "greeting.go",
      "side": "new",
      "start": 6,
      "end": 7,
      "kind": "finding",
      "body": "Whitespace-only names become an empty greeting. Reject blank input and add a test."
    }
  ]
}
```

### Both sides of one hunk

Prefer two-sided anchors when commenting on an edit so removed and added lines are quoted together:

```json
{
  "key": "greeting-change",
  "snapshot": "SNAPSHOT_ID",
  "path": "greeting.go",
  "old": { "start": 4, "end": 4 },
  "new": { "start": 6, "end": 7 },
  "kind": "explanation",
  "body": "Replaces string concatenation with trimmed comma-separated formatting."
}
```

### Whole file

Attach file-level remarks or architecture context without line numbers (works on changed, unchanged, deleted, and binary files):

```json
{
  "key": "greeting-file-role",
  "snapshot": "SNAPSHOT_ID",
  "path": "greeting.go",
  "side": "file",
  "kind": "explanation",
  "body": "Owns greeting normalization shared by CLI and HTTP entry points."
}
```

### Guided walkthrough

Include a top-level `walkthrough` object and list `annotations` in reading order:

```json
{
  "id": "REVIEW_ID",
  "author": "review-agent",
  "walkthrough": {
    "key": "round-1-walkthrough",
    "title": "Greeting refactor walkthrough",
    "summary": "Formatting moved into `greeting.go`; `main.go` still misses whitespace-only input."
  },
  "annotations": [
    {
      "key": "step-1",
      "title": "Shared formatting boundary",
      "snapshot": "SNAPSHOT_ID",
      "path": "greeting.go",
      "side": "file",
      "kind": "explanation",
      "body": "Centralizes greeting formatting here so every caller shares one rule."
    }
  ]
}
```

## Limits and diff budgets

| Limit | Value | Notes |
| --- | --- | --- |
| Annotations per publish | `1–100` | Validated and saved atomically |
| Anchor line span | `1–501` lines | Inclusive per side |
| Comment body | `1–16,000` bytes | Non-empty Markdown |
| Author name | `1–100` bytes | Single line; `"you"` is reserved for the Aside UI |
| Annotation / walkthrough `key` | `1–200` bytes | Retrying identical content is idempotent; reusing a key for different content fails |
| Step `title` / walkthrough `title` | `160` / `200` bytes | Optional single-line labels |
| Walkthrough `summary` | `4,000` bytes | Optional overview |
| Agent per-file diff budget | `256 KiB` | Larger diffs are listed under `omitted` so the agent can read the file directly |
| Agent total diff budget | `2 MiB` | Excess files (minified lines first) move to `omitted` |
| Snapshot full-file text limit | `2 MiB` per file | Larger files omit full-file expansion |
| MCP `aside_wait` timeout | `300s` default, `3600s` max | CLI `aside review wait` defaults to `30m` and accepts `0` (no timeout) |
