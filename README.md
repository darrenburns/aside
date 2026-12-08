# Aside

A terminal diff browser for reviewing what your coding agent wrote. You comment inline on the diff, the agent reads your comments and replies, and everything stays in a local review store. Nothing is posted to GitHub and Aside never changes your checkout.

## Quickstart

Aside needs Go 1.25.5 or newer.

```sh
# 1. Install
go install github.com/darrenburns/aside/cmd/aside@latest

# 2. Connect Claude Code (once, for every project)
claude mcp add --scope user --transport stdio aside -- "$(which aside)" mcp

# 3. Install the agent skill from a clone of this repository
ln -s "$PWD/skills/aside-review" ~/.claude/skills/aside-review

# 4. Open Aside in a project
cd /path/to/project && aside
```

Then:

1. Select lines in the diff and press `c` to comment. `Ctrl+S` adds the comment.
2. Press `f` to submit your comments.
3. Tell the agent: “Address my Aside feedback.” It reads your comments, makes the changes, and replies in each thread.
4. Press `r` to capture the new changes, then `s` to see only what changed since your last review.

You can also ask the agent to start: “Use aside-review to review PR 123 and publish findings inline.”

Without MCP or the skill, `f` still copies your feedback as Markdown to paste into any agent.

## What to open

```sh
aside                                   # the review that most needs you, or the current directory
aside --repo /path/to/project           # a specific checkout
aside --base main --head feature        # a branch, compared at the merge base
aside --pr 123                          # a GitHub PR (needs an authenticated gh; nothing is checked out)
aside --review REVIEW_ID                # a saved review
```

A main checkout shows its working changes: staged, unstaged, and untracked. A linked worktree shows everything its branch changed since the default branch, including uncommitted files.

`Ctrl+R` switches between projects, worktrees, your branches, and PR reviews. Those with unread agent comments come first.

## Keys

`Ctrl+P` opens the command palette, which lists every action.

| Key | Action |
| --- | --- |
| `j` / `k` | Next / previous hunk |
| Enter / Escape | Switch between hunk and line cursor |
| Shift+Down / Shift+Up | Extend the line selection |
| `n` / `p` | Next / previous file |
| `u` | Next unseen file |
| `/` | Filter files |
| `a` | Show all files / changed files |
| `v` | Split / unified view |
| `z` | Whole file / changes only |
| `w` / `W` | Toggle line wrap / ignore whitespace |
| `Ctrl+F` / `Ctrl+G` | Find in file / go to line |
| `m` / `M` | Mark file seen / clear seen marks |
| `y` | Copy the selection, or the file path |
| `c` | Comment on the selection |
| `[` / `]` | Previous / next comment |
| `e` | Reply, or edit a pending comment |
| `x` | Resolve or reopen a thread, or discard a pending comment |
| `f` | Submit feedback |
| `r` | Capture the current changes |
| `s` | Compare with the previous snapshot |
| `G` | Open the PR in GitHub |
| `t` | Themes |
| `q` | Quit |

You can also select by dragging across code or the line-number gutter, or click the gutter to comment on one line.

## Reviewing

- **Pending comments** are private until you submit them with `f`. `Ctrl+Enter` in the editor adds a comment and submits in one step.
- **Submitted comments** cannot be edited, because the agent may have read them. Reply with a correction instead.
- **Threads**: the agent marks a thread addressed; only you resolve it.
- **Snapshots**: each capture stores the full text of both sides, so a review does not depend on the working tree. Comments on code that later changed are marked outdated and keep their original quote.
- **Markdown**: comment text is rendered as Markdown, with highlighted code blocks.

## Working with agents

The MCP server gives agents these tools: `aside_open`, `aside_list`, `aside_read`, `aside_publish`, `aside_feedback`, `aside_wait`, `aside_reply`, and `aside_status`. The same operations are available as `aside review <operation>` for agents without MCP. [The skill](skills/aside-review/SKILL.md) documents both, along with the publication schema.

One registration serves every project: agents pass their working directory on each call. To restrict a server to one repository, append `--repo /path/to/project` to the `claude mcp add` command.

### Waiting for feedback

An agent can block until you respond instead of stopping:

```sh
aside review wait --id REVIEW_ID --since REVISION
```

It exits 0 when you submit, reply to, or reopen feedback, and 2 after `--timeout` (default 30m).

### Pairing panes

Inside a supported terminal host, Aside and the agent work side by side:

- `aside show --pr 123` (or `aside_open` with `show: true`) brings a review up in the Aside pane beside the agent, opening one to the right if there is none.
- Submitting feedback with `f` prompts the agent to read it.
- **Pair with agent…** in `Ctrl+P` links an Aside pane you opened yourself to an agent pane in the same tab.

Herder is detected automatically. For another multiplexer, set `launcher: custom` in the config file, give shell templates for `open-command`, `send-command`, `siblings-command`, and `focus-command`, and export `ASIDE_ENDPOINT` in each pane. In a plain terminal, `f` copies the feedback instead.

## Configuration

Settings live in `aside/config.yaml` in the XDG config directory (`~/Library/Application Support` on macOS unless `XDG_CONFIG_HOME` is set). Flags override the file; `--no-config` ignores it.

| Key | Values |
| --- | --- |
| `view` | `unified`, `split` |
| `theme` | A theme name, such as `moonstone`, `bonsai`, `garnet`, `kintsugi`, `amethyst`, or `lantern` |
| `intraline-style` | `background`, `underline`, `off` |
| `sidebar`, `wrap`, `show-symbols`, `ignore-whitespace` | `true`, `false` |
| `open-unread` | `false` makes plain `aside` always open the current directory |
| `launcher` | `auto`, `hc`, `custom`, `none` |
| `reuse-scope` | `tab`, `global` |

Reviews are stored under `aside/reviews` in the XDG data directory (`~/Library/Application Support` on macOS). `ASIDE_DATA_DIR` overrides the location; the UI, CLI, and MCP server must all use the same one.

Run `aside --help` for every flag.

## Development

```sh
go build -o aside ./cmd/aside
go test ./...
```

Regenerate intentional snapshot changes with `UPDATE_SNAPSHOTS=1 go test ./...` and inspect them. See [AGENTS.md](AGENTS.md) for the implementation invariants and the browser verification workflow.
