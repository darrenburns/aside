package app

import (
	"fmt"
	"strings"
	"testing"

	uv "github.com/darrenburns/ultraviolet"
	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

// rowWhere returns the first diff row in the active layout matching pred.
func rowWhere(a *Aside, pred func(old, new int) bool) int {
	if a.mode.Peek() == DiffLayoutSideBySide {
		for i, row := range a.view.SideBySide.Peek().Rows {
			old, new := 0, 0
			if row.Left != nil {
				old = row.Left.LineNumber
			}
			if row.Right != nil {
				new = row.Right.LineNumber
			}
			if pred(old, new) {
				return i
			}
		}
		return -1
	}
	for i, line := range a.view.Rendered.Peek().Lines {
		if pred(line.OldLine, line.NewLine) {
			return i
		}
	}
	return -1
}

func TestGutterDragSelectsWholeLinesAcrossBothSides(tt *testing.T) {
	for _, mode := range []DiffLayoutMode{DiffLayoutUnified, DiffLayoutSideBySide} {
		a := appFixture(tt)
		a.mode.Set(mode)
		a.renderActive(false)
		a.view.SetViewport(120, 30, 0)
		view := DiffView{State: a.view, LayoutMode: mode, Embedded: true, OnSelectionStart: func() { a.selectCode(a.view) }}

		removed := rowWhere(a, func(old, _ int) bool { return old == 4 })
		added := rowWhere(a, func(_, new int) bool { return new == 5 })
		require.GreaterOrEqual(tt, removed, 0)
		require.Greater(tt, added, removed)

		gutterX := 0
		if mode == DiffLayoutSideBySide {
			// The right-hand gutter starts a line selection too.
			panes := sideBySidePaneLayout(120, a.view.SideBySide.Peek(), false, .5)
			gutterX = panes.RightPaneX
		}
		view.OnMouseDown(t.MouseEvent{LocalX: gutterX, LocalY: removed, Button: uv.MouseLeft})
		require.Equal(tt, DiffSelectionTrackLines, a.view.SelectionTrack())
		view.OnMouseMove(t.MouseEvent{LocalX: gutterX + 40, LocalY: added})
		view.OnMouseUp(t.MouseEvent{LocalX: gutterX + 40, LocalY: added})
		require.True(tt, a.view.LineSelected(removed))
		require.True(tt, a.view.LineSelected(added))

		anchor, err := a.selectionAnchor()
		require.NoError(tt, err)
		require.Equal(tt, "both", anchor.Side, "mode %v", mode)
		require.Equal(tt, LineRange{4, 4}, anchor.Old)
		require.Equal(tt, LineRange{4, 5}, anchor.New)
	}
}

func TestGutterDragPastSectionClampsToLastRow(tt *testing.T) {
	a := appFixture(tt)
	a.view.SetViewport(120, 30, 0)
	view := DiffView{State: a.view, Embedded: true}
	first := rowWhere(a, func(_, new int) bool { return new == 5 })
	view.OnMouseDown(t.MouseEvent{LocalX: 0, LocalY: first, Button: uv.MouseLeft})
	view.OnMouseMove(t.MouseEvent{LocalX: 0, LocalY: 500})
	start, end, ok := a.view.SelectedRows()
	require.True(tt, ok)
	require.Equal(tt, first, start)
	require.Equal(tt, len(a.view.Rendered.Peek().Lines)-1, end)
}

func TestContextAndRemovedLinesAnchorTheOldSide(tt *testing.T) {
	a := appFixture(tt)
	context := rowWhere(a, func(old, _ int) bool { return old == 3 })
	removed := rowWhere(a, func(old, new int) bool { return old == 4 && new == 0 })
	a.view.SelectLines(context, removed)
	anchor, err := a.selectionAnchor()
	require.NoError(tt, err)
	require.Equal(tt, "old", anchor.Side)
	require.Equal(tt, 3, anchor.Start)
	require.Equal(tt, 4, anchor.End)
}

func TestLineSelectionCopiesWholeLines(tt *testing.T) {
	a := appFixture(tt)
	a.view.SelectLines(rowWhere(a, func(_, new int) bool { return new == 4 }), rowWhere(a, func(_, new int) bool { return new == 5 }))
	require.Equal(tt, "    // Welcome everyone.\n    return \"Hello, 世界\"", a.view.SelectedText())
}

// screenRowForLine finds the screen Y coordinate showing "row NNN" in a
// longAddedApp fixture.
func screenRowForLine(tt *testing.T, p *t.Pilot, line int) int {
	tt.Helper()
	want := fmt.Sprintf("row %03d", line)
	rows := strings.Split(p.ScreenText(), "\n")
	for y, r := range rows {
		if strings.Contains(r, want) {
			return y
		}
	}
	tt.Fatalf("line %q not visible on screen:\n%s", want, p.ScreenText())
	return -1
}

// TestDragOverCommentBoxSelectsAcrossSections verifies that clicking and
// dragging in the gutter or across code text smoothly crosses both expanded
// and collapsed/resolved comment boxes, downward and upward, in unified and
// split views, without including comment text in the selection.
func TestDragOverCommentBoxSelectsAcrossSections(tt *testing.T) {
	for _, mode := range []DiffLayoutMode{DiffLayoutUnified, DiffLayoutSideBySide} {
		modeName := "unified"
		if mode == DiffLayoutSideBySide {
			modeName = "split"
		}
		for _, collapsed := range []bool{false, true} {
			cardState := "expanded"
			if collapsed {
				cardState = "resolved-collapsed"
			}
			for _, direction := range []string{"down", "up"} {
				tt.Run(fmt.Sprintf("%s/%s/%s/gutter", modeName, cardState, direction), func(tt *testing.T) {
					a := longAddedApp(tt, 25)
					r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{{
						Key:      "mid",
						Snapshot: a.review.Current,
						Path:     "long.txt",
						Side:     "new",
						Start:    6,
						End:      6,
						Kind:     "finding",
						Body:     "Comment body that must never enter code selection.",
					}}, true)
					require.NoError(tt, err)
					if collapsed {
						r, err = a.store.SetStatus(r.ID, r.Threads[0].ID, "resolved", localUser)
						require.NoError(tt, err)
					}
					a.apply(r)
					a.mode.Set(mode)
					a.renderActive(false)
					require.Equal(tt, collapsed, a.isThreadCollapsed(a.review.Threads[0]))

					p := t.NewPilot(tt, a, 120, 40)
					view, ok := p.Bounds(viewerScrollID)
					require.True(tt, ok)

					y3 := screenRowForLine(tt, p, 3)
					y6 := screenRowForLine(tt, p, 6)
					y9 := screenRowForLine(tt, p, 9)
					require.Greater(tt, y9, y6+1, "comment box sits between row 6 and row 9")
					cardY := y6 + 1

					gutterX := view.X + 1
					if mode == DiffLayoutSideBySide {
						panes := sideBySidePaneLayout(view.Width, a.fileSplit, false, a.diffRatio.Peek())
						gutterX = view.X + panes.RightPaneX + 1
					}

					startY, endY := y3, y9
					if direction == "up" {
						startY, endY = y9, y3
					}

					p.MouseDown(gutterX, startY, uv.MouseLeft, 0)
					// Drag onto the comment box first: selection holds at the section edge
					// facing the pointer until the pointer enters the code on the other side.
					p.MouseMove(gutterX, cardY)
					midAnchor, err := a.selectionAnchor()
					require.NoError(tt, err)
					if direction == "down" {
						require.Equal(tt, [2]int{3, 6}, [2]int{midAnchor.Start, midAnchor.End})
					} else {
						require.Equal(tt, [2]int{7, 9}, [2]int{midAnchor.Start, midAnchor.End})
					}

					// Now cross into the code section on the other side of the comment box.
					p.MouseMove(gutterX, endY)

					anchor, err := a.selectionAnchor()
					require.NoError(tt, err)
					require.Equal(tt, "new", anchor.Side)
					require.Equal(tt, 3, anchor.Start)
					require.Equal(tt, 9, anchor.End)
					require.Contains(tt, p.ScreenText(), "NEW L3–9", "status bar reflects full cross-section range during drag")

					p.MouseUp(gutterX, endY, uv.MouseLeft, 0)
					require.True(tt, a.editing.Peek(), "releasing a gutter drag across a comment box opens the composer")
					require.Equal(tt, 3, a.pending.Start)
					require.Equal(tt, 9, a.pending.End)
					if collapsed {
						require.True(tt, a.isThreadCollapsed(a.review.Threads[0]), "dragging across a resolved bar must not expand it")
					}
				})

				tt.Run(fmt.Sprintf("%s/%s/%s/code", modeName, cardState, direction), func(tt *testing.T) {
					a := longAddedApp(tt, 25)
					r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{{
						Key:      "mid",
						Snapshot: a.review.Current,
						Path:     "long.txt",
						Side:     "new",
						Start:    6,
						End:      6,
						Kind:     "finding",
						Body:     "Comment body that must never enter code selection.",
					}}, true)
					require.NoError(tt, err)
					if collapsed {
						r, err = a.store.SetStatus(r.ID, r.Threads[0].ID, "resolved", localUser)
						require.NoError(tt, err)
					}
					a.apply(r)
					a.mode.Set(mode)
					a.renderActive(false)

					var copied string
					a.copyFeedback = func(s string) error { copied = s; return nil }

					p := t.NewPilot(tt, a, 120, 40)
					view, ok := p.Bounds(viewerScrollID)
					require.True(tt, ok)

					y4 := screenRowForLine(tt, p, 4)
					y6 := screenRowForLine(tt, p, 6)
					y8 := screenRowForLine(tt, p, 8)
					cardY := y6 + 1

					codeX := view.X + renderedGutterWidth(a.fileUnified, false) + 2
					if mode == DiffLayoutSideBySide {
						panes := sideBySidePaneLayout(view.Width, a.fileSplit, false, a.diffRatio.Peek())
						codeX = view.X + panes.RightPaneX + panes.RightGutterWidth + 2
					}

					startY, endY := y4, y8
					startX, endX := codeX, codeX+5
					if direction == "up" {
						startY, endY = y8, y4
						startX, endX = codeX+5, codeX
					}

					p.MouseDown(startX, startY, uv.MouseLeft, 0)
					p.MouseMove(codeX+2, cardY)
					p.MouseMove(endX, endY)
					p.MouseUp(endX, endY, uv.MouseLeft, 0)

					require.False(tt, a.editing.Peek(), "code text drag must not auto-open composer")
					anchor, err := a.selectionAnchor()
					require.NoError(tt, err)
					require.Equal(tt, 4, anchor.Start)
					require.Equal(tt, 8, anchor.End)

					// Copying spans both code sections and excludes comment text.
					a.copySelectionOrPath()
					require.Contains(tt, copied, "005")
					require.Contains(tt, copied, "006")
					require.Contains(tt, copied, "007")
					require.NotContains(tt, copied, "Comment body")

					// Pressing c comments on the full cross-section range; Esc clears all sections.
					p.Press("escape")
					for _, sec := range a.sections {
						if sec.Code != nil {
							require.False(tt, sec.Code.HasSelection(), "escape clears selection in every section")
						}
					}
				})
			}
		}
	}
}

// TestDragReversingAcrossMultipleCommentBoxes verifies dragging down past one
// comment box and then reversing upward past another comment box cleanly clears
// the abandoned section and preserves the true press anchor.
func TestDragReversingAcrossMultipleCommentBoxes(tt *testing.T) {
	a := longAddedApp(tt, 25)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{
		{Key: "c1", Snapshot: a.review.Current, Path: "long.txt", Side: "new", Start: 4, End: 4, Kind: "finding", Body: "First comment."},
		{Key: "c2", Snapshot: a.review.Current, Path: "long.txt", Side: "new", Start: 8, End: 8, Kind: "finding", Body: "Second comment."},
	}, true)
	require.NoError(tt, err)
	r, err = a.store.SetStatus(r.ID, r.Threads[0].ID, "resolved", localUser)
	require.NoError(tt, err)
	r, err = a.store.SetStatus(r.ID, r.Threads[1].ID, "resolved", localUser)
	require.NoError(tt, err)
	a.apply(r)

	p := t.NewPilot(tt, a, 120, 40)
	view, ok := p.Bounds(viewerScrollID)
	require.True(tt, ok)
	gutterX := view.X + 1

	y2 := screenRowForLine(tt, p, 2)
	y6 := screenRowForLine(tt, p, 6)
	y10 := screenRowForLine(tt, p, 10)

	// Start in the middle section (line 6), drag down across c2 to line 10.
	p.MouseDown(gutterX, y6, uv.MouseLeft, 0)
	p.MouseMove(gutterX, y10)
	anchor, err := a.selectionAnchor()
	require.NoError(tt, err)
	require.Equal(tt, [2]int{6, 10}, [2]int{anchor.Start, anchor.End})

	// Without releasing, reverse upward across c1 to line 2.
	p.MouseMove(gutterX, y2)
	anchor, err = a.selectionAnchor()
	require.NoError(tt, err)
	require.Equal(tt, [2]int{2, 6}, [2]int{anchor.Start, anchor.End})

	// The third code section (after c2) must no longer be selected.
	lastCode := a.sections[len(a.sections)-1].Code
	require.NotNil(tt, lastCode)
	require.False(tt, lastCode.HasSelection())

	p.MouseUp(gutterX, y2, uv.MouseLeft, 0)
	require.True(tt, a.editing.Peek())
	require.Equal(tt, [2]int{2, 6}, [2]int{a.pending.Start, a.pending.End})
}

// TestDragOverCommentBoxWithHardWrap verifies cross-section line dragging when
// hard wrapping makes code sections taller than their logical line count.
func TestDragOverCommentBoxWithHardWrap(tt *testing.T) {
	var diff strings.Builder
	diff.WriteString("diff --git a/wrap.txt b/wrap.txt\nnew file mode 100644\n--- /dev/null\n+++ b/wrap.txt\n@@ -0,0 +1,10 @@\n")
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(&diff, "+row %03d %s\n", i, strings.Repeat("abcdefghij ", 8))
	}
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/wrap", "Wrap review", "worktree", ReviewSnapshot{Diff: diff.String(), Base: "base", Head: "working-tree", Files: []string{"wrap.txt"}})
	require.NoError(tt, err)
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{{
		Key: "w1", Snapshot: r.Current, Path: "wrap.txt", Side: "new", Start: 4, End: 4, Kind: "finding", Body: "Wrapped comment.",
	}}, true)
	require.NoError(tt, err)
	r, err = store.SetStatus(r.ID, r.Threads[0].ID, "resolved", localUser)
	require.NoError(tt, err)

	a := NewAside(store, r, DefaultAsideInitialState())
	a.hardWrap.Set(true)
	a.selectFile("wrap.txt")

	p := t.NewPilot(tt, a, 70, 40)
	view, ok := p.Bounds(viewerScrollID)
	require.True(tt, ok)
	gutterX := view.X + 1

	y2 := screenRowForLine(tt, p, 2)
	y7 := screenRowForLine(tt, p, 7)
	p.MouseDown(gutterX, y2, uv.MouseLeft, 0)
	p.MouseMove(gutterX, y7)
	p.MouseUp(gutterX, y7, uv.MouseLeft, 0)

	require.True(tt, a.editing.Peek())
	require.Equal(tt, [2]int{2, 7}, [2]int{a.pending.Start, a.pending.End})
}

// TestKeyboardLineExtendAcrossCommentBox verifies Shift+Down extends a line
// selection across a comment box and produces the full multi-section anchor.
func TestKeyboardLineExtendAcrossCommentBox(tt *testing.T) {
	a := longAddedApp(tt, 15)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{{
		Key: "kb", Snapshot: a.review.Current, Path: "long.txt", Side: "new", Start: 4, End: 4, Kind: "finding", Body: "Inline note.",
	}}, true)
	require.NoError(tt, err)
	r, err = a.store.SetStatus(r.ID, r.Threads[0].ID, "resolved", localUser)
	require.NoError(tt, err)
	a.apply(r)

	a.lineCursor = true
	a.setCursor(3, 3) // line 3 (row 0 is hunk header)
	a.moveCursor(1, true)
	a.moveCursor(1, true)
	a.moveCursor(1, true) // line 6, past the resolved comment on line 4

	anchor, err := a.selectionAnchor()
	require.NoError(tt, err)
	require.Equal(tt, [2]int{3, 6}, [2]int{anchor.Start, anchor.End})
	require.Equal(tt, "row 003\nrow 004\nrow 005\nrow 006", a.selectedText())
}
