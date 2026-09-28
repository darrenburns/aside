package app

import (
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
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
