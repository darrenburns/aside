# Moved code in Aside

The screenshots show the rebuilt Aside running through Terma Browser v0.7.0 in a disposable Git repository. Both sessions used `--no-config` and the same isolated `ASIDE_DATA_DIR`. I checked the terminal’s accessible text and screenshots, then closed the tabs and stopped the launchers.

## What changed on screen

| Action | Expected and observed |
| --- | --- |
| Open `queue.go` at 138 × 35, then press `v` | [Unified](unified.jpg) and [split](split.jpg) show both copies in blue with no move labels at rest. The ordinary change signs remain. The new condition stays green and the change to `maxAttempts` keeps its character highlights. |
| Hover the destination of `flush` | [Both copies brighten](split-hover.jpg). Old line 3 points to new line 25 and vice versa. Each regular-weight label has a one-row blue background fading to the left. The separate reindentation stays unlabeled. |
| Hover the reindented calls in the first hunk | [The first hunk shows both pairs](split-reindent.jpg). Its three calls line up across the panes, with the new condition above them. Only the hovered pair brightens. |
| Click a label, move the pointer out, then press `%` | The cursor selects the matching source line and the footer gives the return line. The labels follow the selected hunk. Clearing the cursor hides them. |
| Drag old lines 4–5 in the gutter and save a draft using Add comment | The [draft](comment.jpg) stays below those lines. Hover still reaches the other end across the card. No navigation interferes with the editor. |
| Open `store.go`, follow a link from new line 3, press `j`, then `%` | The view scrolls several screens to old line 12. Moving to old line 13 and jumping back selects new line 4. |
| Reopen at 61 × 30 with Washi, split requested, sidebar and signs hidden | The [narrow layout](narrow.jpg) uses unified mode and retains the pending draft on old lines 4–5. Clicking the label scrolls to [new line 25](narrow-jump.jpg). Pressing `%` returns to old line 3. |

## Automated checks

- `go test ./... -count=1` passed, including the snapshots. I inspected the new `TestSnapshotAsideMovedCode` golden.
- `go test -race ./... -count=1`, `go vet ./...` and `git diff --check` passed.
- Terma Pilot checks cover hunk and line selection, hidden labels, long lines, wrapping, pointer targets, the draft shortcut, and navigation across comment cards. A long line that fills the viewport retains identical text on hover and accepts normal clicks. A wrapped line uses spare space on its final continuation.
- Cell-level tests check regular-weight text, a horizontal fade confined to the first row, and at least 4.5∶1 label contrast across every built-in theme. Background syntax tests check that the plain and highlighted models retain the same links and row positions.
- One stalled browser session reported a different line number on a return jump. The restart reproduced the correct pair in both directions. The regression test repeats the return jump three times with a saved draft, hidden signs and a 61-column split fallback. Five runs passed.
- The detector benchmark on an Apple M4 Pro took about 1.3 ms for repeated lines and 5.4 ms for unique lines with roughly 10,000 deletions and 10,000 additions. This measures matching alone.

## Limits

The detector looks within a single file and needs a unique matching line inside a substantial block. Repeated boilerplate and small moves may stay red and green. Matching is textual, so a change in scope can still affect behavior. Known indentation-sensitive languages use exact matching. Browser checks used a Go fixture in two themes. Automated tests cover additional file types and label contrast in every built-in Aside theme.
