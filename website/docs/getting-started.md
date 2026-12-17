---
title: Getting Started
description: Install Aside, connect Claude Code over MCP, and run your first inline conversation on a diff.
section: Start
order: 2
---

# Getting Started

## Requirements

- **Go 1.25.5+** (to install with `go install` or build from source)
- **Git**
- **GitHub CLI (`gh`)** (optional; used only when opening GitHub pull requests with `--pr`)

## Installation

### With `go install`

```sh
go install github.com/darrenburns/aside/cmd/aside@latest
```

Make sure `$(go env GOPATH)/bin` is on your `PATH`, then check the binary:

```sh
aside --version
```

### Prebuilt binaries

Download a release archive for macOS, Linux, or Windows (`amd64` or `arm64`) from [GitHub Releases](https://github.com/darrenburns/aside/releases), extract `aside`, and put it on your `PATH`.

### From source

```sh
git clone https://github.com/darrenburns/aside.git
cd aside
go build -o aside ./cmd/aside
```

## Connect Claude Code

Aside pairs with Claude Code through a bundled skill and an MCP server. Both talk to the same local review store as the terminal UI.

### 1. Install the skill

```sh
aside setup
```

This writes `~/.claude/skills/aside-review/SKILL.md` directly from the `aside` binary, so it works offline and outside a checkout (honoring `CLAUDE_CONFIG_DIR` if set). If you previously symlinked the skill to a local clone, `aside setup` leaves your symlink alone.

### 2. Register the MCP server

Register `aside mcp` once at user scope so Claude Code can read and write Aside reviews in any project:

```sh
claude mcp add --scope user --transport stdio aside -- "$(command -v aside)" mcp
```

Restart Claude Code after registering. Check `/skills` for `aside-review` and `/mcp` for `aside`.

### Upgrading Aside

After upgrading the binary, run `aside setup` again to refresh the bundled skill and restart Claude Code so it picks up the new `aside mcp` binary. You only need to rerun `claude mcp add` if the binary path changes.

## Your first review

Open Aside inside any Git repository with changes:

```sh
cd /path/to/project
aside
```

### Commenting on code your agent wrote

1. **Move to a change**: Press `j` and `k` to step between hunks. Press `Enter` for a line cursor (`Shift+Up`/`Shift+Down` extends a selection), or click and drag in the line-number gutter.
2. **Draft a comment**: Press `c` to comment on the selected lines, or `C` to comment on the whole file. Press `Ctrl+S` to keep a private draft, or `Ctrl+Enter` to save and submit at once.
3. **Send feedback (`f`)**: Press `f` to submit all pending comments. If an agent pane is paired or waiting, Aside wakes it automatically; otherwise Aside copies formatted Markdown to your clipboard.
4. **Let the agent reply inline**: Ask your agent: *"Address my Aside feedback."* It reads your comments with their quoted code, edits the files, and posts replies directly inside your threads.
5. **Check the next round**: Press `Ctrl+R` to recapture, then press `s` to see only what changed since the previous round. Press `x` to resolve threads you are happy with.

### Having your agent write on the diff first

You can also ask your agent to annotate the diff before you read it:

- *"Walk me through my current changes in Aside."*
- *"Use aside-review to review PR 123 and publish findings inline."*

When you open the review, press `]` to step through your agent's notes in order and `e` to reply on any thread without leaving the code.

Next: [Opening Reviews](./opening-reviews.md) or [Agent Workflows](./agent-workflows.md).
