# Aside

A read-only terminal diff browser for reviewing what your coding agent wrote. Comment inline on diffs, trade replies with your agent, and keep everything in a local store — nothing is posted to GitHub and Aside never changes your checkout.

![Aside showing a syntax-highlighted Go diff with an open human-agent thread and a pending comment](docs/assets/aside.png)

## Quickstart

Requires Go 1.25.5+.

```sh
# 1. Install Aside and its Claude Code skill
go install github.com/darrenburns/aside/cmd/aside@latest
aside setup

# 2. Register the MCP server once for all projects
claude mcp add --scope user --transport stdio aside -- "$(command -v aside)" mcp

# 3. Open in a project
cd /path/to/project && aside
```

Start a review in that pane.

1. Select lines (or click/drag the gutter) and press `c` to comment — or press `C` to comment on the whole file. `Ctrl+S` saves a pending draft; `Ctrl+Enter` adds and submits.
2. Press `f` to submit your pending comments. Aside wakes a waiting agent or prompts the paired terminal.
3. If nobody is listening, the feedback is still saved. Tell the agent “Address my Aside feedback.” It can read the comments and reply inline.
4. Press `Ctrl+R` to recapture, then `s` to compare against the previous snapshot.

You can also ask the agent to start: “Use `aside-review` to review PR 123 and publish findings inline.”

### Updating Claude Code

After upgrading Aside, run `aside setup` again. Each binary includes the matching [aside-review skill](skills/aside-review/SKILL.md), so setup works offline and outside a checkout.

Setup installs `~/.claude/skills/aside-review/SKILL.md`. If you set `CLAUDE_CONFIG_DIR`, it uses that directory in place of `~/.claude`. It skips an identical file and replaces a differing copy, including local edits. If you symlinked the skill to a clone, setup leaves the link intact. Update that clone or move the link aside and rerun `aside setup` to switch to the bundled copy.

Restart Claude Code so it launches the new Aside MCP server. Check `/skills` for `aside-review` and `/mcp` for `aside`. Setup leaves MCP registration alone, so you only need to register again if the binary moves.

## What to open

```sh
aside                               # waiting session, newest unread review, or current directory
aside --session catalog             # resume a stack or reserve a pane for this agent
aside --repo /path/to/project       # a specific checkout
aside --base main --head feature    # branch diff from merge base
aside --pr 123                      # GitHub PR via authenticated gh (no checkout)
aside --pr 123 --pr 124 --pr 125    # a stack in review order
aside --review REVIEW_ID            # a saved review
```

A main checkout shows working changes (staged, unstaged, untracked); a linked worktree shows all branch changes since the default branch. Click the title or press `Ctrl+T` to search saved PRs, worktrees and branches across projects. Saved PRs are available while Aside discovers local worktrees.

### Review sets

Ask your agent to load a stack in one pane. For example, to review #123 first, followed by #124 and #125, run this from the repository.

```sh
aside review open --pr 123 --pr 124 --pr 125 --show
```

The same order works with `aside show` or MCP `aside_open` using `{"repo":"/abs/path","prs":["123","124","125"],"show":true}`. Full PR URLs also work. An explicit set replaces the pane’s list. Individual PRs sent to that pane join the end, and refreshing a member keeps its position. Other saved reviews stay in the switcher. Named agent sessions remember their stack across restarts. A manually assembled set lives for the lifetime of its pane. Snapshots, saved drafts and conversations remain in the local store.

Use **P / N** or **‹ / ›** to cycle through the set, including merged PRs. Click the counter or press `Ctrl+T` to pick a PR directly. Each keeps its own position and editor. If you’re already reading an open PR or composing, a new request can queue without moving you.

Aside reads up to three PRs at once and saves them in the order you gave. If a PR fails, earlier captures remain available locally and the pane keeps its current set. Fix the failed request and retry the full set.

Click the PR state in the header to see the GitHub description, branch, review decision, merge status and checks. **✓** counts successful checks, **◷** pending and **✗** failed. A full page of 100 checks is marked partial. Aside uses authenticated `gh` to check the active PR about once a minute and other open set members less often. It skips closed and merged PRs. A newer head is flagged without replacing the displayed diff. Press `Ctrl+R` to recapture it.

Panes using the same review store can reuse successful status checks for up to a minute. Aside verifies the account with `gh api user` on GitHub.com or the host selected by `GH_HOST`. Each pane remembers the result for up to five minutes, rechecking when the login file changes. Environment tokens and unverified accounts skip sharing. When a host is unreachable, automatic checks for that host pause for a minute. `Ctrl+R` always requests a fresh capture.

## Keys

`Ctrl+P` opens the command palette with every action.

| Keys | Action |
| --- | --- |
| `j` / `k`, `Enter` / `Esc` | Next/prev hunk; toggle line cursor (`Shift+↑/↓` extends selection) |
| `%` | Jump between matching lines in a moved block |
| `P` / `N` | Previous / next PR in the pane’s review set |
| `n` / `p` / `u`, `/`, `a` | Next/prev/unseen file, filter files, toggle all/changed files |
| `c` / `C`, `[` / `]`, `T`, `e`, `x` | Comment on lines / whole file, prev/next thread or step, Walkthrough/Comments tab, reply/edit, resolve/done/discard |
| `f`, `Ctrl+R`, `s` | Submit feedback, recapture changes, compare with previous snapshot |
| `v`, `z`, `w` / `W` | Split/unified, whole file, wrap / ignore whitespace |
| `m` / `M`, `y`, `t`, `G` | Mark seen / clear, copy selection or path, themes, open PR in GitHub |
| `Ctrl+O`, `Ctrl+F` / `Ctrl+G`, `Ctrl+T`, `q` | Jump mode, find / go to line, switch reviews, quit |

Blue highlights show where a block moved within the file. Hover or select either copy to reveal both line labels. A steady blue tint behind the line numbers marks the two ends. A soft wave travels from the old lines to the new ones along the gutter rail, or the centre divider in split view. Set `ASIDE_REDUCED_MOTION=1` to keep the tint and labels without the animation.

Click a label to jump, or press `%` on a selected line or hunk. Press `%` again to return. When a hunk contains several moves, keyboard selection labels only the pair that `%` follows. Labels shorten or disappear when space is tight so the code stays visible.

Aside looks for matching runs of at least two lines containing words and 20 letters or digits in total. It skips ambiguous matches and marks a consistent change in leading spaces or tabs as **Reindented**. For indentation-sensitive languages such as Python, YAML and Makefiles, only exact matches count.

Comments stay private until submitted, render Markdown with highlighted code blocks, and keep their original quote if later snapshots make them outdated. Agents mark threads addressed; only you resolve them.

If you leave a file while writing a reply, Aside saves the text as a pending reply. Return to the thread and press `e` to resume it, or press `x` twice to discard just that reply. Submitting a reply to a resolved thread reopens it. Save or cancel an open editor before submitting from another card.

## Agent sessions

### Ghostty and other plain terminals

Ask Claude Code to “Load PRs 123, 124 and 125 into Aside.” The [bundled skill](skills/aside-review/SKILL.md) uses a stable ID for the conversation. Once the agent has a pane, its later updates go there even when you browse another checkout. Agents working in the same repo can keep separate stacks.

- **Already running Aside?** The first request can claim a single matching free pane. A new PR queues while you read an open PR, select code or write a comment.
- **No matching pane?** Open a split and run `aside` in the checkout. It loads the waiting stack, or offers a choice by PR title if several are waiting. The agent can also give you a direct command such as `aside --session catalog`. Aside leaves splitting and focus to the terminal.
- **Sharing one pane?** Click the session name on a wide screen or press `Ctrl+T` for the current stack and recent sessions. Press `Enter` or double-click a session to switch. Returning to a session in that pane restores your place. `Ctrl+P` → **Agent sessions…** searches all saved sessions. **Disconnect agent session** frees the pane for another agent.

Press `f` to submit feedback. In Claude Code the skill runs one background wait for the session in each checkout. The wait follows changes to the stack and returns the first review with unanswered user feedback. Two sessions can include the same PR. A submission made in a session wakes its own session wait, and explicit reads of the underlying review still share submitted conversations. Drafts stay private. If the wait has ended, feedback is saved locally and Aside tries to copy it as Markdown.

### Herdr and custom hosts

Herdr keeps its tab-aware pairing, right splits and focus controls. `f` prompts the paired agent directly when no wait is active. Use `Ctrl+P` → **Pair with agent…** to choose another terminal. For another multiplexer set `launcher: custom` with `open-command`, `send-command`, `siblings-command` and `focus-command`, and export `ASIDE_ENDPOINT`.

### CLI and MCP

```sh
aside show --session catalog --pr 123 --pr 124
aside review wait --session catalog
aside review wait --id REVIEW_ID --since REVISION
```

For a show request, the CLI and MCP first use `--session` or MCP `session`, then `ASIDE_SESSION`, `CLAUDE_CODE_SESSION_ID` or `CODEX_THREAD_ID` in that order. Use one ID per conversation. Session IDs allow 1–128 letters, digits, dots, underscores or hyphens and start with a letter or digit. `--instance NAME` and `ASIDE_INSTANCE` require that exact running UI. A missing target returns `unavailable` without falling back to another pane.

Inspect the result of `aside show` or the `show` field from `aside review open --show` and MCP `aside_open`. A `pending` result includes an `open_command` to resume the saved reviews. When `feedback_mode` is `wait`, start `wait_command` in the background. With `host` the terminal handles notification. A wait exits `0` on feedback or `2` on timeout (default `30m`). Use `--since` only with the corresponding review ID, since revisions belong to individual reviews.

`aside mcp` exposes `aside_open`, `aside_list`, `aside_read`, `aside_publish`, `aside_feedback`, `aside_wait`, `aside_reply` and `aside_status`. One server handles every repo. Append `--repo /path/to/project` to restrict it. Read, feedback and wait without a review ID use the session's reviews in the selected checkout when available.

## Configuration

Settings live in `aside/config.yaml` under the XDG config directory (`~/Library/Application Support` on macOS unless `XDG_CONFIG_HOME` is set). Flags override the file; `--no-config` ignores it.

- **Keys**: `view` (`unified`, `split`), `theme` (`lantern`, `moonstone`, `bonsai`, `garnet`, `kintsugi`, `amethyst`, `patina`, `washi`, `alpenglow`, `dotonbori`, `night-city`, `skyline`, …), `sidebar-gradient` (`theme`, `off`, or any theme name), `intraline-style` (`background`, `underline`, `off`), `nerd-fonts` (`auto`, `true`, `false`), `sidebar`, `wrap`, `show-symbols`, `ignore-whitespace`, `open-unread`, `launcher` (`auto`, `hc`, `custom`, `none`), `reuse-scope` (`tab`, `global`).
- **Store**: reviews live under `aside/reviews` in the XDG data directory. `ASIDE_DATA_DIR` overrides the location for the UI, CLI, and MCP server.

### Large repositories

To skip background `git status` checks, run `aside --git-status-interval=0` or add this to `aside/config.yaml` on that machine.

```yaml
git-status-interval: 0
```

Opening or refreshing a local diff still runs `git status` to include untracked files. With polling off, press `Ctrl+R` to pick up local edits. Agent updates, the review switcher, and GitHub PR status keep working.

By default, Aside checks only the active local checkout, at least **30 seconds** after capture or the last check. Slow or failed checks wait longer. Panes sharing the same review store reuse the result. To check less often, set `git-status-interval: 2m`. PRs, committed ranges, and inactive checkouts never trigger background `git status`.

You can keep navigating while Aside lists files, fetches missing Git objects, inspects a binary or compares rounds. In a partial clone, opening an unchanged file can still make Git fetch its contents. The switcher keeps a small, rebuildable index of large reviews in `ui/index` under the review store. It omits code, PR descriptions and conversation text.

While **Saving…** is visible, the draft stays in its editor. You can switch reviews and come back. A failed save leaves the text editable, and a normal quit waits for pending writes. `Ctrl+S` keeps a draft private until you submit it.

Run `aside --help` for every flag.

## Development

```sh
go build -o aside ./cmd/aside
go test ./...
```

Regenerate intentional snapshot changes with `UPDATE_SNAPSHOTS=1 go test ./...` and inspect them. See [AGENTS.md](AGENTS.md) for invariants and browser verification.
