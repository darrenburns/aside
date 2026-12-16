# Moved code in Aside

[Crossing moves](crossing.gif) · [Split view](split.gif)

The selected treatment keeps a steady blue tint behind the line numbers and signs of one pair. A soft wave travels from the old lines to the new lines, repeating every 720 ms. Its brightest point matches the active blue rail. In split view only the centre divider moves. The crossing recording switches the hovered pair after three cycles to show both directions. In Aside the pair follows your pointer or keyboard selection.

The recordings use frames from the Aside renderer captured with Terma Pilot. The screenshots show the rebuilt Aside running through Terma Browser v0.7.0 in disposable Git repositories. The sessions used `--no-config` and isolated review data. I checked the terminal’s accessible text and screenshots, then closed the tabs and stopped the launchers.

## What changed on screen

| Action | Expected and observed |
| --- | --- |
| At 104 × 48, hover each end of two crossing moves | The wave follows [`flush` from old 3 to new 27](crossing-down.jpg), then [`replay` from old 34 to new 7](crossing-up.jpg). In each case only the corresponding gutters get the extra tint. Moving out clears both labels. |
| Open `queue.go` at 138 × 35, then press `v` | [Unified](unified.jpg) and [split](split.jpg) show both copies in blue with no move labels at rest. The ordinary change signs remain. The new condition stays green and the change to `maxAttempts` keeps its character highlights. |
| Hover either copy of `flush` | [Both copies brighten](split-hover.jpg). Old line 3 points to new line 25 and vice versa. Each regular-weight label has a one-row blue background fading to the left. The separate reindentation stays unlabeled. |
| Hover the reindented calls in the same Git hunk | [Only the calls have labels](split-reindent.jpg). Old line 9 and new line 5 light up together. Both copies of `flush` lose their labels. |
| Click a label, move the pointer out, then press `%` | The cursor selects the matching source line and the footer gives the return line. The aligned calls alternate between old line 9 and new line 5. Selecting the first hunk with `j` labels only the pair that the keyboard jump will follow. Clearing the selection hides the labels. |
| Drag old lines 4–5 in the gutter and save a draft using Add comment | The [draft](comment.jpg) stays below those lines. Hover still reaches the other end across the card. No navigation interferes with the editor. |
| In `store.go`, hover [new line 3](offscreen.jpg), click its label, then press `%` | The wave comes up from below the viewport. The view scrolls to old line 12 and back to new line 3. |
| Reopen at 61 × 30 with Washi, reduced motion, split requested, sidebar and signs hidden | The [narrow layout](narrow.jpg) uses unified mode and retains the pending draft on old lines 4–5. The tint remains with no moving rail. Clicking the label scrolls to [new line 25](narrow-jump.jpg). Pressing `%` returns to old line 3. |

## Automated checks

- `go test ./... -count=1` passed, including the snapshots. I inspected the new `TestSnapshotAsideMovedCode` golden.
- `go test -race -p 1 ./... -count=1`, `go vet ./...` and `git diff --check` passed.
- `TestMovePulseOnlyAnimatesTheConnectingRail` checks all 24 frames, including the loop boundary, a comment card, both directions and the colour at the wave peak. Other tests cover reduced motion, a command palette, and entering the composer. The main renderer’s 192 SVG captures matched the chosen prototype frame for frame across eight examples.
- `TestMoveLabelsFollowOnlyTheActivePair` reproduced the four-label bug in unified and split views. Both now pass. Terma Pilot also checks hunk and line selection, hidden labels, long lines, wrapping, pointer targets, the draft shortcut, and navigation across comment cards. A long line that fills the viewport retains identical text on hover and accepts normal clicks. A wrapped line uses spare space on its final continuation.
- Cell-level tests check regular-weight text, a horizontal fade confined to the first row, and at least 4.5∶1 label contrast across every built-in theme. Background syntax tests check that the plain and highlighted models retain the same links and row positions.
- One stalled browser session reported a different line number on a return jump. The restart reproduced the correct pair in both directions. The regression test repeats the return jump three times with a saved draft, hidden signs and a 61-column split fallback. Five runs passed.
- The detector benchmark on an Apple M4 Pro took about 1.3 ms for repeated lines and 5.4 ms for unique lines with roughly 10,000 deletions and 10,000 additions. This measures matching alone.

## Limits

The detector looks within a single file and needs a unique matching line inside a substantial block. Repeated boilerplate and small moves may stay red and green. Matching is textual, so a change in scope can still affect behavior. Known indentation-sensitive languages use exact matching. Browser checks used Go fixtures in two themes. Automated tests cover additional file types and label contrast in every built-in Aside theme.

Crossing the split layout breakpoint during a resize clears an active hunk selection, as it did before these changes. Pressing `j` selects a hunk again. A terminal’s font, palette and refresh rate can affect the appearance of the wave.
