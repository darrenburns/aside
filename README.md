# Aside

A terminal file and diff browser with inline conversations for humans and coding agents. Based on dv's `dvdev` branch, with staging, committing, pushing, and PR creation removed.

Aside reads your repository. Feedback, captured diffs, and agent findings live in a separate local review store. Nothing is posted to GitHub.

## Build and run

Aside needs Go 1.25.5 or newer. Its UI toolkit, [Terma](https://github.com/darrenburns/terma), is an ordinary module dependency (v0.18.0), so no sibling checkout is required:

```sh
go install github.com/darrenburns/aside/cmd/aside@latest   # or, from a clone:
go build -o aside ./cmd/aside
./aside --repo /path/to/project
./aside --repo /path/to/project --base main --head feature
./aside --repo /path/to/project --pr 123
./aside --review REVIEW_ID
```

PRs require an authenticated `gh`. Aside captures the diff without checking out a branch; it rejects a PR that changes while being read. Branch comparisons use the merge base. Working changes combine staged, unstaged, and untracked changes relative to HEAD.

The sidebar defaults to changed files; `a` includes all tracked and unignored working-tree files. Unchanged files show “No text changes”. A file with 2,000 or more changed lines stays collapsed until you press Enter or click Show diff (`z` and comment navigation also open it), so stepping past it stays quick. PR and branch reviews list their changed files. `/` filters paths; Enter keeps the filter and Escape clears it. `n`/`p` visit visible files. `v` switches unified/split views. Drag the sidebar divider to resize it. `r` captures current working changes; saved branch/PR views stay pinned. Reopen the same source to capture a newer branch/PR snapshot.

## Browsing controls

`Ctrl+P` opens the searchable command palette. `t` opens the theme picker with live previews; Escape cancels the preview and Enter accepts it. The palette also exposes the viewing controls and review actions.

Six Aside dark themes are available in the picker or through `--theme`:

| Theme | Palette |
| --- | --- |
| `moonstone` | Slate blue, lavender, sea glass, and peach |
| `bonsai` | Forest charcoal, sage, jade, and copper |
| `garnet` | Dark burgundy, rose, lavender, and champagne |
| `kintsugi` | Glazed charcoal, gold, indigo glaze, and persimmon |
| `amethyst` | Violet dusk, amethyst, clear sky, and butter yellow |
| `lantern` | Indigo night, lantern amber, river cyan, and blossom pink |

For example: `aside --theme garnet`. See [theme previews and verification](docs/themes-verification.md).

| Key | Action |
| --- | --- |
| `b` / `d` | Toggle the sidebar / resize its divider with the keyboard |
| `w` | Toggle line wrapping; left/right scroll horizontally when the diff has focus |
| `v` / `Ctrl+H` / `Ctrl+L` | Toggle unified/split view / shift the split left or right |
| `i` | Cycle intraline highlighting: background, underline, off |
| `y` | Copy selected code, or the active file path when no text is selected |
| `m` / `M` | Mark a file seen / clear seen marks |
| `n` / `p` or `Ctrl+J` / `Ctrl+K` | Next / previous file |
| `j` / `k` or Down / Up | Jump to the next / previous hunk; move the line cursor in line mode |
| Enter / Escape | Switch between hunk and line cursor modes |
| Shift+Down / Shift+Up | Extend the line cursor |
| `J` / `K` | Scroll ten lines down / up |
| `o` | Focus the current file’s review navigator |
| `z` | Show the whole file / only the changes |
| `s` | Compare with the previous snapshot / stop comparing |
| `Ctrl+R` | Switch project or worktree |

The sidebar shows coloured change totals and seen-file progress. Seen marks and per-file scroll positions last for the current session. A file's seen mark stops applying when its captured content changes. Scroll positions are remembered separately for unified/split and wrapped/unwrapped views. File filtering is fuzzy and highlights matching filename characters; Escape clears a retained filter.

When the review has comments, the bottom of the sidebar becomes a review navigator listing every comment in the review, styled like the file list above it. Comments are grouped under their file (in sidebar order, the open file emphasised), then ordered by line; `[`/`]` follow the same order across files. Its header counts open comments and drafts. Each entry shows its line range with a status coloured like the comment card's badge, then the comment type and a one-line preview, marked when outdated. Choosing a comment in another file opens that file. Click anywhere on an entry, or press `o` and use Up/Down (or `j`/`k`), to show that comment beside its highlighted code. Enter returns focus to the diff. The navigator follows `[`/`]` comment navigation too.

Drag the horizontal divider to allocate space between files and comments; each pane scrolls independently. For keyboard resizing, choose **Resize review navigator** from Ctrl+P, use Up/Down, then Escape. Files without comments use the full sidebar height. The divider position lasts for the session.

See the [dvdev comparison and polish verification](docs/polish-verification.md) for what was restored and what still differs.

## Projects and worktrees

Aside follows every worktree of every project it knows about, so you can watch agents working in parallel from one window. It knows a project once you open it or an agent opens a review in it, and it finds new worktrees as agents create them.

Run `aside` without `--repo` and it opens the worktree whose agent most recently wrote something you haven't seen, wherever you launched it; with nothing unread, it opens the current directory. Opening a worktree, at launch or with `Ctrl+R`, goes straight to its newest unread comment; with nothing new, you return to where you left off. Pass `--repo` to open a specific checkout, or turn this off with `--open-unread=false` or `open-unread: false` in the config file.

`Ctrl+R` opens the worktree switcher, following editors' Open Recent. Worktrees with unread agent comments come first, newest message first, then the rest by most recent activity (commits, file edits, or review updates). `Ctrl+R` then Enter goes straight to the next worktree that needs you. Type to fuzzy-match project, worktree, or branch names. `●` marks unread agent activity; `◌ changed` marks a worktree whose files moved on since you captured it, and `r` recaptures. Worktrees removed during the session stay readable at the bottom.

The switcher also lists branches you created that no worktree has checked out, newest first, after the worktrees. A branch counts as yours when it isn't merged into the default branch and has commits authored with your email, so a teammate's branch you checked out to review stays out. Opening one shows what its commits changed since it left the default branch, read from Git alone, so nothing is checked out and your main checkout's edits stay out of it. When you add a worktree for the branch, the worktree's row replaces it.

The header shows `project ▸ worktree`, the branch, and what the diff compares against, plus unread activity elsewhere. A linked worktree shows everything its branch changed since the default branch (`origin`'s default branch, or `main`/`master`), including uncommitted and untracked files. The main checkout shows its working changes. Each worktree keeps its own file, scroll position, filter, seen marks, and any half-written comment while you look elsewhere.

## Inline feedback

1. Select lines, then press `c`. The editor opens immediately below the selected lines. Select in any of three ways:
   - drag across code to select text on one side;
   - drag in the line-number gutter to select whole lines, across both panes in split view;
   - use the keyboard: the diff has focus on launch, `j`/`k` select whole hunks, and Enter switches to a line cursor that Shift+Up/Down extends.

   A selection that includes both removed and added lines anchors **both sides of the change** (shown as `OLD 4 → NEW 4–5`), so an explanation or finding can discuss the change itself. Selections of only removed (or only added) lines, with any context, anchor one side as before.
2. Save with Ctrl+S or **Save draft**. Escape or **Cancel** closes the editor. Drafts persist locally and remain hidden from the agent interfaces.
3. Revise a draft before sending it: select it with `[`/`]` (or click it), then press `e` or **Edit** to change its text in place. `x` or **Discard** asks for confirmation; press `x` again to delete the draft, or Escape to keep it. Both are also in the command palette.
4. Press `f` or **Submit feedback** to submit drafts and copy the open conversations with their exact code references and quoted lines. Paste into your agent, or ask it to read Aside feedback.
5. Use **Reply**, or `[`/`]` then `e`, to reply inside a submitted thread. Replies are immediately available to the agent. **Resolve** / `x` resolves or reopens a thread. Submitted messages cannot be edited or discarded, because an agent may already have read them; reply with a correction instead.

Comment text is Markdown (CommonMark with GitHub tables, task lists and strikethrough). Cards render emphasis, inline code, lists, quotes, links with their targets, and fenced code blocks highlighted by language; editors, clipboard exports and agent interfaces keep the original source. Nothing is fetched or executed: images are described, raw HTML and terminal escape sequences are shown as inert text.

Native clipboard helpers are used where available. Remote terminals fall back to OSC 52 and report delivery as unconfirmed. You can always export Markdown:

```sh
./aside review feedback --repo /path/to/project --id REVIEW_ID --format markdown
```

Comments are attached to a captured snapshot, a repository-relative path, and inclusive line numbers on the old side, the new side, or both sides of one hunk. A two-sided comment quotes its stretch of the hunk with ` `, `-`, and `+` markers. Refreshing changed code marks earlier comments **OUTDATED** and retains their original code quote. Aside does not silently move comments to different lines. Binary files have no line comments. Select ranges within one uninterrupted code section; existing comment cards divide sections.

## Context and snapshot comparison

Each snapshot stores the full text of both sides of every changed file, so the review never depends on the working tree staying put. Unchanged lines between hunks appear as **↕ Show N lines** headers: click one to open that gap, or press `z` for the whole file. You (and agents) can comment on any line of a captured file, including unchanged context and unchanged files; a comment in a hidden run keeps two lines around it visible. With `a`, unchanged files show their text instead of “No text changes”.

After an agent responds and you press `r`, press `s` to see only what changed since the previous snapshot. The earlier snapshot is the old side, so comments written against it appear beside the code they were about, and comments you add attach to the current version. **Compare with an earlier snapshot…** in Ctrl+P picks any earlier round.

Text is checked against the diff when captured; a file edited mid-capture, a binary file, a symlink, or a file over 2 MiB stays diff-only and says why. PR reviews use the PR’s commits when they exist in your clone (Aside never fetches). Reviews captured by earlier versions stay diff-only until you press `r` on working changes.

## Claude Code and other agents

The clipboard workflow needs no MCP setup. For a shared local review store, register Aside once as a user-scoped stdio MCP server:

```sh
claude mcp add --scope user --transport stdio aside -- /absolute/path/to/aside mcp
```

Agents pass their working directory as `repo` on each call, so one registration serves every project and worktree. To restrict a server to one repository and its worktrees, add `--repo /absolute/path/to/project`.

Copy `skills/aside-review` into the target project's `.claude/skills/aside-review` (or your agent's skill directory), or symlink it (`ln -s "$PWD/skills/aside-review" ~/.claude/skills/aside-review`) so it keeps up with the binary. Then ask: “Use aside-review to review PR 123 and publish findings inline.” For feedback, “Address my Aside feedback” is enough: without a review ID, agents read the checkout's review with the newest pending feedback. The skill also works through the CLI when MCP is unavailable.

Agent responses stay small whatever the review holds. `list` returns summaries, and `read` carries only the requested snapshot's diff, naming any file diff too large to send (such as regenerated goldens) instead of including it.

This setup follows Claude Code's [local MCP server documentation](https://code.claude.com/docs/en/mcp#option-3-add-a-local-stdio-server) and [skills documentation](https://code.claude.com/docs/en/skills). The package does not change your global Claude configuration.

Tools: `aside_open`, `aside_list`, `aside_read`, `aside_publish`, `aside_feedback`, `aside_wait`, `aside_reply`, `aside_status`. Each call acts on the checkout named by `repo`, and a review is only reachable through its own checkout. Publishing validates the whole batch and uses stable annotation keys to make retries idempotent. Agents can mark threads **addressed**; MCP reserves **resolved** for the user. The UI notices stored updates automatically, deferring them while you compose or select code. Press Escape to clear a selection and receive pending updates.

An agent can sleep until you respond instead of polling or stopping:

```sh
aside review wait --repo /path/to/project --id REVIEW_ID --since REVISION --format markdown
```

It exits 0 as soon as you submit feedback, reply to a thread, or reopen one in Aside, printing just those threads (JSON by default). It exits 2 after `--timeout` (default 30m, `0` for no limit) and 130 if interrupted. The agent's own replies and status changes, drafts, and resolved threads never end the wait. Omit `--since` to return immediately when submitted feedback is still unanswered. Claude Code can run it as a background command and is notified when it exits; MCP clients can call `aside_wait`, which blocks for up to `timeout` seconds and reports `timed_out` instead of failing.

Without a running wait, submit feedback and then prompt the agent to read it. Ordered walkthrough chapters are a future feature; inline explanations are supported now.

See [the agent skill](skills/aside-review/SKILL.md) for command examples and the publication schema.

## Storage and configuration

Reviews use the XDG data directory under `aside/reviews` (on macOS, usually `~/Library/Application Support/aside/reviews`). `ASIDE_DATA_DIR` overrides this location. The UI, CLI, and MCP process must use the same data directory. Review JSON is written atomically under an advisory lock; invalid batches and corrupt files are not overwritten. Captured file text lives beside the reviews in `blobs/`, named by its SHA-256 and verified on every read. Draft privacy applies to the agent interfaces, not to another program with access to your account's files.

Configuration lives in the XDG config directory under `aside/config.yaml`. Supported keys are `view`, `theme`, `intraline-style`, `sidebar`, `show-symbols`, and `wrap`. The corresponding flags override these values. Use `--no-config` for repeatable tests. Run `./aside --help` for options.

## Verification

Run `go test ./...`, `go test -race ./...`, and `go vet ./...`. Visual goldens are under `internal/app/testdata/`; intentional changes use `UPDATE_SNAPSHOTS=1 go test ./...` and require visual inspection.

Browser verification runs the real native app through a PTY:

```sh
GOBIN=/tmp go install github.com/darrenburns/terma/cmd/terma-browser@v0.7.0
go build -o /tmp/aside ./cmd/aside
ASIDE_DATA_DIR=/tmp/aside-test-reviews /tmp/terma-browser -- /tmp/aside --repo /path/to/disposable-fixture --no-config
```

Read [the review navigator checks](docs/review-navigator-verification.md) and [the original verification report](docs/verification.md) for recorded results, screenshots, edge cases, and limits.
