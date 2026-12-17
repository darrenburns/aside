package app

import (
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	uv "github.com/darrenburns/ultraviolet"
	"github.com/stretchr/testify/require"
)

func movedApp(tt *testing.T, mode DiffLayoutMode) *Aside {
	tt.Helper()
	return movedAppWithDiff(tt, mode, moveDiff)
}

func movedAppWithDiff(tt *testing.T, mode DiffLayoutMode, diff string) *Aside {
	tt.Helper()
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/parcel", "Queue review", "worktree", ReviewSnapshot{Diff: diff, Base: "base", Head: "working-tree", Files: []string{"queue.go"}})
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.reducedMotion = true
	a.mode.Set(mode)
	a.selectFile("queue.go")
	return a
}

func TestMoveNavigation(tt *testing.T) {
	for name, mode := range map[string]DiffLayoutMode{"unified": DiffLayoutUnified, "split": DiffLayoutSideBySide} {
		tt.Run(name, func(tt *testing.T) {
			a := movedApp(tt, mode)
			a.hideSigns.Set(true)
			p := t.NewPilot(tt, a, 140, 38)
			x, y, ok := findScreenText(p, "func flush", 0, 140)
			require.True(tt, ok, p.ScreenText())
			require.NotContains(tt, p.ScreenText(), "Moved ")
			require.NotContains(tt, p.ScreenText(), "Reindented ")
			// Unchanged code shares a Git hunk with the destination but
			// doesn't identify either end of the move.
			stopX, stopY, ok := findScreenText(p, "func stop", 0, 140)
			require.True(tt, ok, p.ScreenText())
			p.MouseMove(stopX, stopY)
			require.NotContains(tt, p.ScreenText(), "Moved ")
			p.MouseMove(x, y)
			require.NotContains(tt, p.ScreenText(), "Reindented ")
			labelX, destY, ok := findScreenText(p, "Moved from L3", 0, 140)
			require.True(tt, ok, p.ScreenText())
			toX, _, ok := findScreenText(p, "Moved to L41", 0, 140)
			require.True(tt, ok)
			// Only the top row fades toward the edge. The second row has
			// the ordinary blue background all the way across.
			bg := func(x, y int) t.Color { return t.FromANSI(p.Buffer().CellAt(x, y).Style.Bg) }
			base := bg(toX, y+1)
			require.Equal(tt, base, bg(toX+11, y+1))
			require.NotEqual(tt, base, bg(toX, y))
			require.Greater(tt, colorDistance(base, bg(toX+11, y)), colorDistance(base, bg(toX, y)))
			require.Zero(tt, p.Buffer().CellAt(toX, y).Style.Attrs&uv.AttrBold)
			p.MouseMove(stopX, stopY)
			rest := p.Buffer().CellAt(labelX-1, destY).Style.Bg
			p.MouseMove(toX, y)
			require.NotEqual(tt, rest, p.Buffer().CellAt(labelX-1, destY).Style.Bg)
			require.NotContains(tt, p.ScreenText(), "Reindented ")
			require.NotContains(tt, p.ScreenText(), "[+]")
			p.ClickAt(toX, y)
			p.MouseMove(0, 0)
			require.False(tt, a.editing.Peek())
			require.True(tt, a.cursorValid())
			require.Equal(tt, cursorLine{new: 41}, a.cursor.headLine)
			require.Contains(tt, p.ScreenText(), "% jump to old L3")
			require.Contains(tt, p.ScreenText(), "Moved to L41")
			require.Contains(tt, p.ScreenText(), "Moved from L3")
			require.NotContains(tt, p.ScreenText(), "Reindented ")
			require.Equal(tt, "func flush(q *Queue) {", a.view.SelectedText())
			p.Press("%")
			require.Equal(tt, cursorLine{old: 3}, a.cursor.headLine)
			require.NotContains(tt, p.ScreenText(), "Reindented ")
			p.Press("j", "%")
			require.Equal(tt, cursorLine{new: 42}, a.cursor.headLine)
			p.ClickAt(labelX, destY)
			require.Equal(tt, cursorLine{old: 3}, a.cursor.headLine)
			p.ClickAt(x-2, y)
			require.True(tt, a.editing.Peek(), p.ScreenText())
			require.Equal(tt, "old", a.pending.Side)
			require.Equal(tt, 3, a.pending.Start)
			require.Equal(tt, "func flush(q *Queue) {", a.pending.Quote)
			a.editor.SetText("Look at the flush order.")
			p.Press("ctrl+s")
			require.Contains(tt, p.ScreenText(), "Look at the flush order.")
			// The two ends now belong to separate code widgets.
			p.MouseMove(x, y)
			labelX, destY, ok = findScreenText(p, "Moved from L3", 0, 140)
			require.True(tt, ok, p.ScreenText())
			p.MouseMove(labelX, destY)
			require.Equal(tt, a.sections[0].Code.moveHover.Peek(), a.sections[len(a.sections)-1].Code.moveHover.Peek())
			require.NotNil(tt, a.sections[0].Code.moveHover.Peek())
			p.ClickAt(labelX, destY)
			require.Equal(tt, cursorLine{old: 3}, a.cursor.headLine)
		})
	}
}

func TestMoveLabelsFollowOnlyTheActivePair(tt *testing.T) {
	for name, mode := range map[string]DiffLayoutMode{"unified": DiffLayoutUnified, "split": DiffLayoutSideBySide} {
		tt.Run(name, func(tt *testing.T) {
			a := movedApp(tt, mode)
			p := t.NewPilot(tt, a, 155, 38)
			t.RequestFocus(viewerScrollID)
			p.Advance(time.Millisecond)
			checkPair := func(to, from, other string) {
				tt.Helper()
				screen := p.ScreenText()
				require.Equal(tt, 1, strings.Count(screen, to), screen)
				require.Equal(tt, 1, strings.Count(screen, from), screen)
				require.NotContains(tt, screen, other)
			}
			flush := func() { checkPair("Moved to L41", "Moved from L3", "Reindented ") }
			collect := func() { checkPair("Reindented to L5", "Reindented from L9", "Moved ") }
			x, y, ok := findScreenText(p, "q.collect", 0, 155)
			require.True(tt, ok)
			p.MouseMove(x, y)
			collect()
			// The first Git hunk contains both blocks. The keyboard picks
			// the same pair as the jump command, even with a parked pointer.
			p.Press("j")
			flush()
			p.MouseMove(x+1, y)
			collect()
			p.MouseMove(0, 0)
			flush()
			p.Press("escape")
			require.NotContains(tt, p.ScreenText(), "Moved ")
			require.NotContains(tt, p.ScreenText(), "Reindented ")
			p.MouseMove(x, y)
			labelX, labelY, ok := findScreenText(p, "Reindented to L5", 0, 155)
			require.True(tt, ok)
			p.ClickAt(labelX, labelY)
			p.MouseMove(0, 0)
			require.Equal(tt, 5, a.cursor.headLine.new)
			collect()
			p.Press("%")
			require.Equal(tt, 9, a.cursor.headLine.old)
			collect()
		})
	}
}

func TestMoveSplitPairing(tt *testing.T) {
	a := movedApp(tt, DiffLayoutSideBySide)
	// Run jump focus requests inside a live session.
	t.NewPilot(tt, a, 140, 38)
	for i := 0; i < 3; i++ {
		row, ok := a.findFileRowForLine("old", 9+i)
		require.True(tt, ok)
		require.Equal(tt, cursorLine{old: 9 + i, new: 5 + i}, a.cursorLineAt(row))
	}
	a.moveCursor(1, false)
	a.followMove()
	require.Equal(tt, cursorLine{new: 41}, a.cursor.headLine)
	a.followMove()
	require.Equal(tt, cursorLine{old: 3}, a.cursor.headLine)
	// A selection on an aligned replacement must follow the chosen pane.
	row, _ := a.findFileRowForLine("new", 6)
	a.view.StartSelection(DiffSelectionTrackRight, DiffSelectionPoint{Row: row, Lane: DiffSelectionLaneRight})
	a.view.StopSelectionDrag()
	a.followMove()
	require.Equal(tt, "old", a.cursor.moveSide)
	a.followMove()
	require.Equal(tt, "new", a.cursor.moveSide)
}

func TestMoveJumpPastWrappedRows(tt *testing.T) {
	diff := strings.ReplaceAll(moveDiff, "func flush", "func flush"+strings.Repeat("LongName", 4))
	a := movedAppWithDiff(tt, DiffLayoutUnified, diff)
	a.hardWrap.Set(true)
	p := t.NewPilot(tt, a, 65, 14)
	firstX, firstY, ok := findScreenText(p, "func flush", 0, 65)
	require.True(tt, ok, p.ScreenText())
	p.MouseMove(firstX, firstY)
	x, y, ok := findScreenText(p, "L41", 0, 65)
	require.True(tt, ok, p.ScreenText())
	require.Greater(tt, y, firstY)
	p.ClickAt(x, y)
	require.Greater(tt, a.scroll.Offset.Peek(), 0)
	require.Equal(tt, cursorLine{new: 41}, a.cursor.headLine)
	require.Contains(tt, p.ScreenText(), "func flush")
	p.Press("%")
	require.Equal(tt, cursorLine{old: 3}, a.cursor.headLine)
	require.Contains(tt, p.ScreenText(), "func flush")
}

func TestMoveLabelNeverObscuresSource(tt *testing.T) {
	diff := strings.ReplaceAll(moveDiff, "func flush", "func flush"+strings.Repeat("LongName", 10))
	a := movedAppWithDiff(tt, DiffLayoutUnified, diff)
	a.hardWrap.Set(false)
	p := t.NewPilot(tt, a, 65, 14)
	x, y, ok := findScreenText(p, "func flush", 0, 65)
	require.True(tt, ok, p.ScreenText())
	row := strings.Split(p.ScreenText(), "\n")[y]
	p.MouseMove(x, y)
	require.Equal(tt, row, strings.Split(p.ScreenText(), "\n")[y])
	require.NotContains(tt, p.ScreenText(), "L41")
	p.ClickAt(60, y)
	require.False(tt, a.cursorValid(), "no invisible click target over the code")
	p.Press("%")
	require.Equal(tt, cursorLine{new: 41}, a.cursor.headLine)
}

func TestMoveLabelsFollowHunkCursor(tt *testing.T) {
	a := movedApp(tt, DiffLayoutSideBySide)
	p := t.NewPilot(tt, a, 155, 38)
	t.RequestFocus(viewerScrollID)
	p.Advance(time.Millisecond)
	require.Equal(tt, viewerScrollID, p.FocusedID())
	p.Press("j")
	require.NotContains(tt, p.ScreenText(), "Reindented ")
	require.Contains(tt, p.ScreenText(), "Moved from L3")
	p.Press("j")
	require.NotContains(tt, p.ScreenText(), "Reindented ")
	require.Contains(tt, p.ScreenText(), "Moved to L41")
	require.Contains(tt, p.ScreenText(), "Moved from L3")
	p.Press("escape")
	require.NotContains(tt, p.ScreenText(), "Moved ")
}

func TestMoveJumpWithDraftInNarrowSplitFallback(tt *testing.T) {
	a := movedApp(tt, DiffLayoutSideBySide)
	a.hideSigns.Set(true)
	a.sidebarVisible.Set(false)
	a.hardWrap.Set(true)
	r, err := a.store.Publish(a.review.ID, "you", []AnnotationInput{{
		Snapshot: a.review.Current, Path: "queue.go", Side: "old", Start: 4, End: 5,
		Key: "drain-order", Kind: "feedback", Body: "Keep drain before reset, even on a partial batch.",
	}}, false)
	require.NoError(tt, err)
	a.apply(r)
	p := t.NewPilot(tt, a, 61, 30)
	require.Equal(tt, DiffLayoutUnified, a.displayMode())
	require.Contains(tt, p.ScreenText(), "old L4–5")
	x, y, ok := findScreenText(p, "func flush", 0, 61)
	require.True(tt, ok)
	p.MouseMove(x, y)
	x, y, ok = findScreenText(p, "Moved to L41", 0, 61)
	require.True(tt, ok, p.ScreenText())
	p.ClickAt(x, y)
	p.MouseMove(0, 0)
	for range 3 {
		p.Advance(2 * time.Second)
		require.Contains(tt, p.ScreenText(), "NEW L41")
		require.Equal(tt, cursorLine{new: 41}, a.cursor.headLine)
		p.Press("%")
		require.Equal(tt, cursorLine{old: 3}, a.cursor.headLine)
		require.Contains(tt, p.ScreenText(), "OLD L3")
		require.Contains(tt, p.ScreenText(), "old L4–5")
		p.Press("%")
	}
}

func TestMoveLabelContrast(tt *testing.T) {
	for _, def := range asideThemes {
		tt.Run(def.Name, func(tt *testing.T) {
			theme, ok := t.GetTheme(def.Name)
			require.True(tt, ok)
			palette := NewThemePalette(theme)
			fg := mustRoleStyle(tt, palette, TokenRoleDiffMove).Foreground
			for _, kind := range []RenderedLineKind{renderedLineMoved, renderedLineMovedActive} {
				style, ok := palette.LineStyleForKind(kind)
				require.True(tt, ok)
				bg := style.BackgroundColor.ColorAt(1, 1, 0, 0)
				require.GreaterOrEqual(tt, fg.ContrastRatio(bg), 4.5)
				for _, color := range palette.moveLabelFade.Steps(24) {
					require.GreaterOrEqual(tt, palette.moveLabelText.ContrastRatio(color.BlendOver(bg)), 4.5)
				}
			}
		})
	}
}

func TestMovedBlocksSurviveBackgroundSyntax(tt *testing.T) {
	for _, path := range []string{"queue.go", "queue.py"} {
		tt.Run(path, func(tt *testing.T) {
			diff := strings.ReplaceAll(moveDiff, "queue.go", path)
			diff = strings.Replace(diff, "package queue", strings.Repeat("x", backgroundSyntaxBytes), 1)
			store := ReviewStore{Dir: tt.TempDir()}
			r, err := store.Open("/parcel", "Queue review", "worktree", ReviewSnapshot{Diff: diff, Base: "base", Head: "working-tree"})
			require.NoError(tt, err)
			initial := DefaultAsideInitialState()
			initial.LayoutMode = DiffLayoutSideBySide
			a := newAside(store, store.preparePane(r), initial, true)
			a.selectFile(path)
			require.NotNil(tt, a.pendingSyntax)
			before := a.fileSplit
			flush, ok := a.findFileRowForLine("old", 3)
			require.True(tt, ok)
			require.NotNil(tt, before.Rows[flush].Left.Move)
			collect, ok := a.findFileRowForLine("old", 9)
			require.True(tt, ok)
			require.Equal(tt, path == "queue.go", before.Rows[collect].Left.Move != nil)
			p := t.NewPilot(tt, a, 155, 38)
			p.WaitUntil(func() bool { return a.pendingSyntax == nil }, 10*time.Second)
			require.Len(tt, a.fileSplit.Rows, len(before.Rows))
			require.Same(tt, before.Rows[flush].Left.Move, a.fileSplit.Rows[flush].Left.Move)
			require.Same(tt, before.Rows[collect].Left.Move, a.fileSplit.Rows[collect].Left.Move)
		})
	}
}

func TestSplitMovedCodeDoesNotDisplaceIntralineEdits(tt *testing.T) {
	diff := strings.Replace(moveDiff, "@@ -40,3 +37,8 @@", "@@ -40,4 +37,9 @@", 1)
	diff = strings.Replace(diff, "+\n+func flush", "-const timeout = 3\n+func flush", 1)
	diff += "+\n+const timeout = 5\n"
	doc, err := parseUnifiedDiff(diff)
	require.NoError(tt, err)
	u, s := buildRenderedPair(doc.Files[0], true)
	for _, row := range s.Rows {
		if row.Right != nil && row.Right.Move != nil && !row.Right.Move.reindented {
			require.Nil(tt, row.Left)
		}
	}
	last := s.Rows[len(s.Rows)-1]
	require.Equal(tt, "const timeout = 3", diffCellText(last.Left))
	require.Equal(tt, "const timeout = 5", diffCellText(last.Right))
	require.NotEmpty(tt, markedIndicesForSideCell(last.Left, IntralineMarkRemove))
	require.NotEmpty(tt, markedIndicesForSideCell(last.Right, IntralineMarkAdd))
	require.Equal(tt, "const timeout = 3", lineText(u.Lines[len(u.Lines)-7]))
}

func TestSnapshotAsideMovedCode(tt *testing.T) {
	prev := t.CurrentThemeName()
	tt.Cleanup(func() { t.SetTheme(prev) })
	t.SetTheme(themeLantern)
	t.RequestFocus(viewerScrollID)
	t.AssertSnapshot(tt, movedApp(tt, DiffLayoutSideBySide), 132, 30, "Moved function across hunks and reindented statements aligned under a new condition")
}
