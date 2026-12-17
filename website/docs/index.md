---
title: Overview
description: Your agent publishes walkthroughs, findings, and replies directly onto the diff. You comment inline and send feedback back from the same terminal—without touching your checkout or posting to GitHub.
section: Start
order: 1
annotations:
  - id: 1
    x: 19.4
    y: 4.8
    pointer: left
    side: right
    short: File tree & seen
    title: File tree & seen progress
    body: Mark files read with `m` to track review coverage across the branch.
  - id: 2
    x: 81.3
    y: 11.2
    pair_x: 81.3
    pair_y: 65.7
    pointer: right
    side: left
    short: Moved code
    title: Moved code detection
    body: Relocated hunks highlight together with a gutter rail—press `%` to jump between source and destination.
  - id: 3
    x: 87.9
    y: 32.7
    pointer: right
    side: left
    short: Inline threads
    title: Open human–agent threads
    body: Questions and agent replies stay anchored right beneath the exact lines they discuss.
  - id: 4
    x: 85.3
    y: 82.1
    pointer: right
    side: left
    short: Pending drafts
    title: Private pending drafts
    body: Draft Markdown and syntax-highlighted code privately; drafts stay hidden from agents until submitted.
  - id: 5
    x: 6.6
    y: 51.0
    pointer: down
    side: right
    short: Thread index
    title: Thread index
    body: See open and pending counts at a glance and hop between threads with `[` / `]`.
  - id: 6
    x: 81.6
    y: 93.8
    pointer: down
    side: top-left
    short: Batch submit
    title: Batch submit & commands
    body: Press `f` to send all pending drafts to your agent at once, or `Ctrl+P` to search every command.
---

# Overview

Aside gives you and your coding agent a shared place to talk about code. Instead of trading file names and line numbers in chat—or opening a pull request just to get line comments—both of you read and write inline threads on the same local diff.

Your agent can also publish guided [walkthroughs](./walkthroughs.md) directly onto the diff—turning a large branch or pull request into an ordered tour of the lines that matter, where you step through each stop and reply inline.

![Annotated Aside terminal interface showing a moved Go hunk, file tree with seen progress, an open human-agent thread, and a private pending draft](./assets/aside.png)

## How the loop works

1. **Open a diff** — working changes, a worktree, a branch, or a GitHub PR.
2. **Comment inline** — draft private notes on lines, hunks, or whole files, or reply directly on your agent's walkthrough notes and findings.
3. **Send feedback (`f`)** — submit your batch to wake a paired or waiting agent, or copy clean Markdown to your clipboard.
4. **Review the update** — your agent edits the code and replies inline; compare against the previous round (`s`) and resolve verified threads (`x`).

## Local and read-only

Aside never stages, commits, pushes, checks out branches, or posts comments to GitHub. Your working tree stays untouched, and every snapshot, draft, and conversation stays on your machine.

## Quickstart

Requires Go 1.25.5+ and Git.

```sh
go install github.com/darrenburns/aside/cmd/aside@latest
aside setup
claude mcp add --scope user --transport stdio aside -- "$(command -v aside)" mcp
cd /path/to/project && aside
```

## Documentation

| Page | Covers |
| --- | --- |
| [Getting Started](./getting-started.md) | Installation, Claude Code skill & MCP setup, and your first back-and-forth review |
| [Opening Reviews](./opening-reviews.md) | Working trees, worktrees, branch diffs, GitHub PRs, stacked PR sets, and `Ctrl+T` |
| [Reviewing Diffs](./reviewing-diffs.md) | File tree, tracking what you have read, split/unified view, moved code, search, and jump mode |
| [Comments and Threads](./comments-and-threads.md) | Line, hunk, and file comments, private drafts, submitting (`f`), replies, and comparing rounds |
| [Guided Walkthroughs](./walkthroughs.md) | Stepping through ordered agent explanations and replying inline |
| [Agent Workflows](./agent-workflows.md) | Paired terminal panes, background `wait` loops, PR-author reviews, and hooks |
| [Configuration](./configuration.md) | `config.yaml` settings, built-in themes, environment variables, and storage paths |
| [Keyboard Shortcuts](./keyboard-shortcuts.md) | Every shortcut grouped by task |
| [CLI and MCP Reference](./cli-and-mcp.md) | Flags, subcommands, MCP tools, anchor JSON formats, and limits |
| [How Aside Works](./how-it-works.md) | Snapshots, line anchors, draft privacy, and concurrent local storage |
