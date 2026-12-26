---
title: Reviewing Diffs
description: Browse changed files, track what you have read, switch between unified and split views, and follow moved code.
section: Using Aside
order: 4
---

# Reviewing Diffs

Aside starts with focus in the diff so `j` and `k` move across hunks right away.

## File tree and filtering

The sidebar lists changed files with change counts and thread badges (`●N` active, `○N` resolved).

- `n` / `p` (or `Ctrl+J` / `Ctrl+K`): Next or previous file.
- `/`: Fuzzy-filter files. Use `Up`/`Down` to step through matches, `Enter` to focus the tree, or `Esc` to clear.
- `a`: Toggle between changed files and all tracked, unignored files in the snapshot—handy for inspecting callers or leaving comments on untouched files.
- `b`: Show or hide the sidebar (or click **Aside** in the top-left corner).
- `d`: Focus the sidebar divider to resize it with arrow keys, or drag it with the mouse. Aside remembers the width.
- `y`: Copy selected code, or—when nothing is selected—copy the active file path, directory path, PR URL, or repository path.

When focus is inside the file tree, `j`/`k` move across rows, `h`/`l` collapse or expand directories, and `Enter` opens the selected entry.

### Tracking what you have read

Mark files as you finish reading them:

- `m`: Mark the current file (or every file in a selected directory) seen or unseen.
- `u`: Jump to the next unseen file.
- `M`: Clear all seen marks in the review.

If a file's diff changes in a later round, Aside clears its seen mark automatically so you know to look at the new edits.

## Navigating hunks and lines

The diff viewer has two cursor modes:

1. **Hunk mode (default)**: `j` and `k` (or `Down`/`Up`) step from hunk to hunk and select the whole hunk.
2. **Line mode**: Press `Enter` to drop into a single-line cursor on the hunk's first changed line. Move line by line with `j`/`k`, or hold `Shift+Down`/`Shift+Up` to select a range.

Press `Enter` again to return to hunk mode, or press `Esc` once to return to hunk mode and twice to clear selection. `J` and `K` scroll 10 lines down or up without moving the selection.

### Mouse controls

- **Gutter**: Hovering a line number reveals `[+]`. Click a line number—or drag across several—to select those lines and open a comment box immediately.
- **Code**: Drag across code text to select characters for copying (`y`) or commenting (`c`).
- **Scrolling past file edges**: Continuing to scroll past the top or bottom of a file steps into the previous or next file.

## Layout and view options

### Unified and split views

Press `v` to toggle between unified and side-by-side split view. In split view, `Ctrl+H` and `Ctrl+L` nudge the center divider by 5% (**Reset pane split** in `Ctrl+P` restores 50:50).

On narrow terminals, split view gets out of the way automatically:

- Below **104 columns**, entering split view hides the sidebar and brings it back when you return to unified view.
- In terminals narrower than **80 columns**, Aside falls back to unified view so lines stay readable.

### Expanding context and whole files

Unchanged lines between hunks fold into `↕ Show N lines` dividers.

- Click any `↕ Show N lines` divider to reveal that gap.
- Press `z` to toggle the whole file. Turning whole-file mode off refolds any expanded gaps.

### Large diffs

Files with **2,000+ changed lines** start collapsed so stepping past lockfiles or generated code stays instant. Press `Enter` (or click **Show diff**) to expand the file for the session.

### Wrapping, whitespace, and inline edits

- `w`: Toggle line wrapping (enabled by default). When wrap is off, `Left` and `Right` scroll horizontally.
- `W`: Ignore or show whitespace-only changes (`-w`).
- `i`: Cycle character-level change highlights through `background`, `underline`, and `off`.
- `+/-` markers: Toggle from `Ctrl+P` (**Toggle +/- symbols**) or `--show-symbols=false`.

## Moved and reindented code

Blue highlights mark blocks of code moved within the same file. Select or hover either end to see its partner label (`Moved to L42` / `Moved from L18`), a steady blue tint behind both line-number ranges, and a soft wave connecting old lines to new lines along the gutter rail (or center divider in split view).

- Press `%` on a moved hunk or line—or click the label—to jump to the matching lines. Press `%` again to jump back.
- Consistent changes in leading spaces or tabs are marked **Reindented**.
- Aside matches runs of at least two word-bearing lines (20+ letters or digits total) and skips ambiguous duplicates. In indentation-sensitive languages such as Python, YAML, and Makefiles, only exact matches count.
- Set `ASIDE_REDUCED_MOTION=1` to keep the tint and jump labels without the wave animation.

## Find, go to line, and jump mode

### Find in file (`Ctrl+F`)

Press `Ctrl+F` for a case-insensitive search in the current file:

- `Enter`, `Down`, or `Ctrl+N`: Next match.
- `Shift+Enter`, `Up`, or `Ctrl+P`: Previous match.
- `Esc`: Close search.

### Go to line (`Ctrl+G` or `:`)

Press `Ctrl+G` or `:` and type a line number:

- `42`, `new:42`, or `+42` jumps to line 42 on the new side.
- `old:42` or `-42` jumps to line 42 on the old side.

Jumping to a line inside a folded context gap expands that gap automatically.

### Jump mode (`Ctrl+O`)

Press `Ctrl+O` to show single-key badges across panes and active header prompts:

| Key | Target |
| --- | --- |
| `1` | File tree |
| `2` | Diff viewer |
| `3` | Review navigator (Comments / Walkthrough) |
| `0` | Toggle sidebar |
| `4` | Open queued incoming PR (when shown) |
| `5` | Refresh stale review (when shown) |
| `6` | Open switcher for unread reviews (when shown) |
| `7` / `8` | Toggle round diff / dismiss round banner (when shown) |
| `9` | Toggle resolved comments (when shown) |
| `/`, `?`, `:` | File filter, find bar, or go-to-line prompt |
| `e`, `s`, `c` | Focus editor, save draft, or cancel comment (while editing) |

## Binary and image files

Binary files display a compact summary card with status, format, old and new sizes, file modes, and hashes. PNG, JPEG, and GIF files (up to 4 MiB) also render an inline color preview in the terminal.

Line comments do not apply to binary files—press `C` (or `c` / `Enter`) to attach a whole-file comment instead.
