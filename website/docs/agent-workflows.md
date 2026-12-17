---
title: Agent Workflows
description: Pair Aside beside your coding agent so it can open diffs, publish findings and walkthroughs, and wake automatically when you submit feedback.
section: Agents
order: 7
---

# Agent Workflows

Aside connects to coding agents through `aside mcp` (`aside_*` tools) and the matching `aside review` CLI subcommands. Both read and write the same local store as the Aside terminal UI, giving you and your agent a two-way loop over the exact same diff.

One `aside mcp` server handles all your repositories and worktrees—the agent passes its working directory as `repo` on each call so Aside always targets the right checkout.

## Two directions on one surface

### Agent → Aside: publishing reviews and walkthroughs

Ask your agent to review local changes, a branch, or a pull request, or to explain unfamiliar code:

1. The agent opens or refreshes the target with `aside_open` (passing `repo`, plus optional `base`/`head`, `pr`, or `prs`).
2. It reads the captured snapshot diff alongside relevant source files and tests.
3. It publishes inline findings or an ordered [walkthrough](./walkthroughs.md) with `aside_publish`, anchoring each note to a file, line range, or two-sided hunk.
4. Passing `show: true` on `aside_open` displays the annotated review right beside the agent's terminal pane (or prints `aside --review REVIEW_ID` if you run Aside separately).

### Aside → Agent: addressing your feedback

When you comment on code or reply to an agent's note and press `f`:

1. Your agent calls `aside_feedback` (or wakes automatically from `aside review wait` / a paired pane prompt). When no review ID is given, Aside picks the repository's review with the newest unanswered feedback.
2. Only submitted, unresolved threads are returned—your unsent drafts stay private.
3. The agent reads each comment and its quoted code, makes the requested edits, replies inside each thread with `aside_reply`, and marks threads `addressed` with `aside_status`.
4. You recapture (`Ctrl+R`) and press `s` to inspect just that round's changes, resolving verified threads with `x` or replying again for another pass.

When scripting replies via the CLI, pass Markdown with `--body-file` (or pipe a quoted heredoc to `--body-file -`) rather than `--body` so backticks are not mangled by shell quoting.

## Waiting in the background (`aside review wait`)

To keep an agent listening for your next round of feedback without polling, have it run `aside review wait` as a background command:

```sh
aside review wait --id REVIEW_ID --since REVISION --format markdown
```

Omit `--since` to return immediately if submitted feedback is already waiting.

| Exit code | Meaning |
| --- | --- |
| `0` | You submitted, replied to, or reopened feedback; threads print to stdout (`json` or `markdown`) |
| `2` | Timed out with no new feedback (`--timeout` defaults to `30m`; `0` waits indefinitely) |
| `1` | Error (such as an unknown review ID) |
| `130` | Interrupted (`SIGINT` / `SIGTERM`) |

The agent's own replies and `addressed` updates never wake a wait, and neither do private drafts or resolved threads.

MCP also exposes `aside_wait` (`timeout` in seconds, default `300`, max `3600`), which blocks the active tool call. In clients that support background shell tasks (like Claude Code), prefer `aside review wait` in the background so your chat stays responsive.

## Reviewing PRs your agent opens

When an agent opens or updates a GitHub pull request and you want to review it locally before anything is discussed on GitHub:

1. Right after `gh pr create` or pushing commits, the agent runs `aside_open` with `{"repo": "/abs/path", "pr": "123", "show": true}` (or `aside review open --pr 123 --show`). Aside displays the PR beside the agent without checking out branches.
2. You leave inline comments in Aside and press `f`.
3. The agent reads `aside_feedback`, updates the code, replies inline in Aside, pushes the branch, and calls `aside_open` with `show: true` again so Aside advances to the new round.

All review threads stay local to Aside—nothing is posted to GitHub unless you explicitly ask your agent to publish something there.

For stacked PRs, the agent sends the stack in base-to-tip review order:

```sh
aside review open --repo /abs/path --pr 123 --pr 124 --pr 125 --show
```

When pushing fixes to one PR in the stack, sending just that single `pr` with `show: true` refreshes it in place without disturbing the rest of the set.

### Auto-open Aside on `gh pr create` (Claude Code hook)

To pop open Aside automatically whenever Claude Code creates a pull request, add a `PostToolUse` hook in `~/.claude/settings.json`:

```json
{
  "hooks": {
    "PostToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "jq -r '.tool_response.stdout // empty' | grep -Eo 'https://github\\.com/[^/]+/[^/]+/pull/[0-9]+' | head -n 1 | xargs -r -I{} aside show --pr {}"
          }
        ]
      }
    ]
  }
}
```

## Paired terminal panes (`aside show`)

`aside show` (or `aside_open` with `show: true`) sends a review to an existing Aside pane in your current tab—or splits a new Aside pane to the right—and pairs the two panes so pressing `f` prompts the agent directly.

```sh
aside show --pr 123
aside show --id REVIEW_ID --focus
aside show --pr 123 --new-pane
aside show --pr 123 --force
aside show --pr 123 --takeover
```

Each call prints JSON with `action` set to `switched`, `already_open`, `queued`, `spawned`, or `unavailable`.

### Terminal multiplexers

- **Herder**: Detected automatically—no configuration needed.
- **tmux, WezTerm, Kitty, Zellij, and others**: Export `ASIDE_ENDPOINT` in each pane with that pane's multiplexer ID (such as `$TMUX_PANE` in tmux) and set `launcher: custom` in `aside/config.yaml`:

```yaml
launcher: custom
reuse-scope: tab
open-command: tmux split-window -h -P -F '#{pane_id}' -c {{repo}} {{command}}
focus-command: tmux select-pane -t {{endpoint}}
send-command: tmux send-keys -t {{endpoint}} -l {{text}} && tmux send-keys -t {{endpoint}} Enter
siblings-command: tmux list-panes -F '#{pane_id}'
```

Template variables are shell-quoted automatically (`{{command}}` is pre-quoted per argument and preserves `ASIDE_DATA_DIR` when set):

| Config key | Template variables | Expected stdout |
| --- | --- | --- |
| `open-command` | `{{aside}}`, `{{review_id}}`, `{{repo}}`, `{{owner}}`, `{{instance}}`, `{{self}}`, `{{command}}` | New pane endpoint ID |
| `focus-command` | `{{endpoint}}`, `{{pane_id}}` | Ignored |
| `send-command` | `{{endpoint}}`, `{{pane_id}}`, `{{text}}` | Ignored |
| `siblings-command` | `{{self}}`, `{{endpoint}}` | One sibling endpoint ID per line |

### Pairing two open panes manually

If you opened your agent and Aside in side-by-side panes yourself, press `Ctrl+P` in Aside and select **Pair with agent…** to bind Aside to a sibling pane in the current tab.
