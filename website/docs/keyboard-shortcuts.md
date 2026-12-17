---
title: Keyboard Shortcuts
description: Every keyboard shortcut in Aside, grouped by task.
section: Reference
order: 9
---

# Keyboard Shortcuts

Press `Ctrl+P` at any time to open the command palette and search every action.

## Navigation and files

| Key | Action |
| --- | --- |
| `j` / `k` or `Down` / `Up` | Next / previous hunk (or line in line mode; row in sidebar lists) |
| `Enter` | Toggle hunk cursor and line cursor; expand folded diff or directory |
| `Shift+Down` / `Shift+Up` | Enter line cursor mode and extend selection |
| `Esc` | Step back from line cursor to hunk mode; clear selection; close bar |
| `J` / `K` | Scroll diff down / up 10 lines |
| `Left` / `Right` | Scroll horizontally when line wrap is off |
| `h` / `l` | Collapse / expand directories in tree; switch Walkthrough / Comments tab |
| `%` | Jump to matching lines in a moved or reindented block (press again to return) |
| `n` / `p` or `Ctrl+J` / `Ctrl+K` | Next / previous file |
| `u` | Next unseen file |
| `m` | Mark current file (or selected directory) seen / unseen |
| `M` | Clear all seen marks in the review |
| `/` | Filter files in sidebar (`Up`/`Down` step matches, `Enter` focus tree, `Esc` clear) |
| `a` | Toggle changed files vs. all tracked, unignored files |
| `y` | Copy selected code, or current file path, PR URL, or repo path |

## Diff view and rounds

| Key | Action |
| --- | --- |
| `v` | Toggle unified and side-by-side split view |
| `Ctrl+H` / `Ctrl+L` | Shift split divider left / right by 5% |
| `z` | Toggle whole-file view vs. changed hunks |
| `w` | Toggle line wrapping |
| `W` | Ignore or show whitespace changes (`-w`) |
| `i` | Cycle inline change highlight (`background` → `underline` → `off`) |
| `Ctrl+R` | Recapture changes |
| `s` | Compare current snapshot against the previous round |

## Comments and walkthroughs

| Key | Action |
| --- | --- |
| `c` | Comment on selected lines (or whole file on a binary file) |
| `C` | Comment on the whole file |
| `[` / `]` | Previous / next thread (or walkthrough stop when Walkthrough tab is active) |
| `o` | Focus the thread / walkthrough list in the sidebar |
| `T` | Switch between Walkthrough and Comments tabs |
| `e` | Reply to thread, or edit an unsent draft |
| `x` | Resolve / reopen thread; mark walkthrough stop done; discard draft (press twice) |
| `f` | Submit all pending comments and replies (and wake agent or copy Markdown) |
| `H` | Hide or show resolved comments |
| `O` | Show or hide original quoted code on an outdated comment |
| `Enter` / `Space` | Expand a collapsed resolved thread |

## Comment editor

| Key | Action |
| --- | --- |
| `Ctrl+S` | Save private draft |
| `Ctrl+Enter` | Save and submit all pending feedback immediately |
| `Ctrl+U` / `Ctrl+D` | Scroll diff up / down while typing |
| `PgUp` / `PgDn` | Scroll diff up / down while typing |
| `Esc` | Close editor (or return focus to an open editor) |

## Search, go to line, and jump mode

| Key | Action |
| --- | --- |
| `Ctrl+F` | Find in file (`Enter` / `Ctrl+N` next, `Shift+Enter` / `Ctrl+P` previous, `Esc` close) |
| `Ctrl+G` or `:` | Go to line (`42`, `new:42`, `+42`, `old:42`, `-42`) |
| `Ctrl+O` | Jump mode (`1` tree, `2` diff, `3` threads, `0` sidebar, `4`–`9` header prompts) |

## Review sets and switching

| Key | Action |
| --- | --- |
| `Ctrl+T` | Switch reviews (saved PRs, worktrees, branches, active review set) |
| `P` / `N` | Previous / next PR in the active review set |
| `G` | Open current PR on GitHub in your browser |

## Layout, themes, and app

| Key | Action |
| --- | --- |
| `Ctrl+P` | Command palette |
| `t` | Theme picker with live preview |
| `b` | Show or hide sidebar |
| `d` | Focus sidebar divider to resize with arrow keys |
| `q` | Quit Aside |
