# Two-sided comments, gutter and keyboard selection, review panel

## What changed

- A selection containing both removed and added lines anchors **both sides of the change** (`side: "both"` with `old` and `new` ranges in one hunk). Its quote is the stretch of the hunk with ` `, `-`, and `+` markers. Selections of only removed or only added lines (with any context) still anchor one side, in the original `side`/`start`/`end` form, so earlier builds can read those reviews.
- Agents publish two-sided anchors through MCP or the CLI with `"old": {"start", "end"}` and `"new": {"start", "end"}`. Feedback Markdown describes them as `old lines A–B → new lines C–D (the change across both sides)`.
- Pressing in a line-number gutter starts a whole-line selection; in split view it spans both panes.
- The diff has focus on launch. `j`/`k` (or Down/Up) select whole hunks; Enter switches to a line cursor that Shift+Down/Up extends; Escape steps back to hunks, then clears. `c` comments on whatever is selected. The keys are bound on the focused review content, ahead of the scroll container, which still handles paging, `g`/`G`, and horizontal scrolling.
- The review panel follows the file list: a `Comments` header with coloured open and draft counts, two-line entries with a status coloured like the card badges, the file list's cursor colours, and ellipses instead of clipped text.

## Automated checks

`go vet ./...` and `go test -race -count=1 ./...` pass. New tests cover anchor publication, reading, validation, idempotent retry, legacy serialisation, MCP publication, gutter drags in both layouts, drag clamping, keyboard hunk and line navigation, cursor survival across comment cards and store updates, and key ownership. New goldens: `TestSnapshotAsideTwoSidedExplanation_{Unified,Split}`, `TestSnapshotAsideHunkCursor`, `TestSnapshotAsideSplitLineCursor`. Changed goldens were compared cell by cell with the previous versions: outside the review panel, the only differences are the idle status hint, the composer's range label, and the command palette's new hunk entries. Each changed golden was rendered and inspected.

## Live run

The real binary ran in a PTY (tmux, 110×30, SGR mouse) against a disposable repository with an isolated review store.

| Action | Expected | Observed |
| --- | --- | --- |
| Launch, press `j` | First hunk selected without clicking | `Hunk 1 of 1`; hunk rows tinted |
| `c`, type, Ctrl+S, `f` | Composer and card labelled with both ranges | `New comment · OLD 1–5 → NEW 1–8`; card `OPEN` after submit |
| `n`, `j`, `j`, Enter, Shift+Down, `c` | Line cursor on the first change, extended over the replacement | `OLD 61 → NEW 61` comment |
| Split view, drag in the left gutter from the step007 row down one row | Whole rows on both sides | `New comment · OLD 11–12 → NEW 11–12`, rails in both panes |
| `o` | Review panel focused | `Comments · 1  1 draft`, entry `OLD 61 → NEW 61  draft` |
| 12-row terminal, `j` ×4 then `k` ×3 | Each selected hunk visible in the same frame | Hunks 1→2→3 and back each shown on the keypress that selects them (previously one keypress late) |
| `j`, comment, Ctrl+S, `j`, `j` | Reveal still works after sections are rebuilt | Hunks 2 and 3 revealed |
| `aside mcp`: `aside_publish` with `old`/`new` | Accepted; feedback quotes the diff | Two-sided threads exported with `-`/`+` quotes |

Screenshots: `snapshot-output/evidence/two-sided-hunk-composer.png`, `line-cursor-replacement-comment.png`, `split-gutter-drag-composer.png`, `review-panel.png`.

## Limits

- The live run used a PTY and a terminal emulator, not the terma-browser computer-use flow; no browser tooling was available in that session.
- A comment card inside a hunk divides it; hunk mode then selects the part of the hunk before the card, and `j` continues from there.
- Switching between unified and split view resets the keyboard cursor.
- Builds before this change cannot read a review that contains a two-sided comment.
