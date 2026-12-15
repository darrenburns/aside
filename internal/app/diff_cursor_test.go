package app

import (
	"strings"
	"testing"

	uv "github.com/darrenburns/ultraviolet"
	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

// Two hunks, each replacing lines, so a whole hunk anchors both sides.
const calcFixture = "diff --git a/calc.go b/calc.go\n" +
	"index 1111111..2222222 100644\n" +
	"--- a/calc.go\n" +
	"+++ b/calc.go\n" +
	"@@ -1,5 +1,5 @@\n" +
	" package calc\n" +
	" \n" +
	"-func Add(a, b int) int { return a - b }\n" +
	"+func Add(a, b int) int { return a + b }\n" +
	" \n" +
	" func Sub(a, b int) int { return a - b }\n" +
	"@@ -20,5 +20,6 @@ func Mul(a, b int) int {\n" +
	" func Div(a, b int) int {\n" +
	"-\treturn a / b\n" +
	"+\tif b == 0 { return 0 }\n" +
	"+\treturn a / b\n" +
	" }\n" +
	" \n" +
	" func Mod(a, b int) int { return a % b }\n"

func calcApp(tt *testing.T) *Aside {
	tt.Helper()
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/calc", "Calc review", "worktree", ReviewSnapshot{Diff: calcFixture, Base: "base", Head: "working-tree", Files: []string{"calc.go"}})
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("calc.go")
	return a
}

func selectedFileRows(tt *testing.T, a *Aside) (int, int) {
	tt.Helper()
	for _, section := range a.sections {
		if section.Code == a.view {
			start, end, ok := section.Code.SelectedRows()
			require.True(tt, ok, "expected a whole-line selection")
			return section.Start + start, section.Start + end
		}
	}
	tt.Fatal("active view is not a section")
	return 0, 0
}

func TestHunkNavigationSelectsWholeHunks(tt *testing.T) {
	a := calcApp(tt)
	a.moveCursor(1, false)
	start, end := selectedFileRows(tt, a)
	require.Equal(tt, [2]int{1, 6}, [2]int{start, end}, "the first press selects the first hunk")
	anchor, err := a.selectionAnchor()
	require.NoError(tt, err)
	require.Equal(tt, "OLD 1–5 → NEW 1–5", anchor.Label())

	a.moveCursor(1, false)
	start, end = selectedFileRows(tt, a)
	require.Equal(tt, [2]int{8, 14}, [2]int{start, end})
	anchor, err = a.selectionAnchor()
	require.NoError(tt, err)
	require.Equal(tt, "OLD 20–24 → NEW 20–25", anchor.Label())
	tt.Cleanup(func() { t.RequestFocus("") })
	t.RequestFocus(viewerScrollID)
	footer := strings.Split(t.RenderToPlainString(a, 120, 24), "\n")[23]
	require.Contains(tt, footer, "OLD 20–24 → NEW 20–25")
	require.Contains(tt, footer, "c comment")
	require.Contains(tt, footer, "Enter lines")

	// When the file tree has focus instead of the diff viewer, Enter does not
	// switch cursor modes, so the footer drops Enter lines.
	t.RequestFocus(filesTreeID)
	treeFooter := strings.Split(t.RenderToPlainString(a, 120, 24), "\n")[23]
	require.Contains(tt, treeFooter, "OLD 20–24 → NEW 20–25")
	require.Contains(tt, treeFooter, "c comment")
	require.NotContains(tt, treeFooter, "Enter lines")

	a.moveCursor(1, false)
	start, _ = selectedFileRows(tt, a)
	require.Equal(tt, 8, start, "the last hunk stays selected")
	a.moveCursor(-1, false)
	start, _ = selectedFileRows(tt, a)
	require.Equal(tt, 1, start)
}

func TestLineCursorMovesExtendsAndEscapes(tt *testing.T) {
	a := calcApp(tt)
	a.moveCursor(1, false)
	a.moveCursor(1, false)
	a.toggleCursorMode()
	start, end := selectedFileRows(tt, a)
	require.Equal(tt, [2]int{9, 9}, [2]int{start, end}, "line mode starts on the hunk's first change")

	a.moveCursor(1, false)
	start, end = selectedFileRows(tt, a)
	require.Equal(tt, [2]int{10, 10}, [2]int{start, end})
	a.moveCursor(1, true)
	start, end = selectedFileRows(tt, a)
	require.Equal(tt, [2]int{10, 11}, [2]int{start, end})
	anchor, err := a.selectionAnchor()
	require.NoError(tt, err)
	require.Equal(tt, "NEW 21–22", anchor.Label(), "added lines alone anchor the new side")

	// Moving up from the top of a hunk skips its header into the previous hunk.
	a.cursor.Anchor, a.cursor.Head = 8, 8
	a.moveCursor(-1, false)
	start, _ = selectedFileRows(tt, a)
	require.Equal(tt, 6, start)

	a.cursorEscape()
	require.False(tt, a.lineCursor)
	start, end = selectedFileRows(tt, a)
	require.Equal(tt, [2]int{1, 6}, [2]int{start, end}, "escape returns to the hunk")
	a.cursorEscape()
	require.Nil(tt, a.cursor)
	require.False(tt, a.view.HasSelection())
}

func TestCursorSurvivesACommentCardInsideTheHunk(tt *testing.T) {
	a := calcApp(tt)
	a.moveCursor(1, false)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{{Key: "add", Snapshot: a.review.Current, Path: "calc.go", Side: "new", Start: 3, End: 3, Kind: "finding", Body: "Add now adds."}}, true)
	require.NoError(tt, err)
	a.apply(r)
	require.Equal(tt, a.sections[0].Code, a.view)
	start, end := selectedFileRows(tt, a)
	require.Equal(tt, [2]int{1, 4}, [2]int{start, end}, "the card splits the hunk; its first part stays selected")

	a.moveCursor(1, false)
	start, end = selectedFileRows(tt, a)
	require.Equal(tt, [2]int{8, 14}, [2]int{start, end})
}

func TestHunkNavigationInSplitView(tt *testing.T) {
	a := calcApp(tt)
	a.mode.Set(DiffLayoutSideBySide)
	a.renderActive(false)
	a.moveCursor(1, false)
	a.moveCursor(1, false)
	anchor, err := a.selectionAnchor()
	require.NoError(tt, err)
	require.Equal(tt, "OLD 20–24 → NEW 20–25", anchor.Label())
}

func TestStoreUpdateKeepsKeyboardSelection(tt *testing.T) {
	a := calcApp(tt)
	a.moveCursor(1, false)
	a.moveCursor(1, false)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{{Key: "div", Snapshot: a.review.Current, Path: "calc.go", Side: "new", Start: 25, End: 25, Kind: "finding", Body: "Mod has the same zero case."}}, true)
	require.NoError(tt, err)
	a.receiveReview(r)
	require.Equal(tt, r.Revision, a.review.Revision, "a whole-line selection no longer blocks updates")
	start, end := selectedFileRows(tt, a)
	require.Equal(tt, [2]int{8, 14}, [2]int{start, end})
}

func TestCursorKeysBelongToTheDiffContent(tt *testing.T) {
	a := calcApp(tt)
	keys := map[string]bool{}
	for _, kb := range (reviewContent{app: a}).Keybinds() {
		keys[kb.Key] = true
	}
	for _, key := range []string{"j", "k", "down", "up", "shift+down", "shift+up", "enter", "escape"} {
		require.True(tt, keys[key], key)
	}
	a.editing.Set(true)
	require.Empty(tt, (reviewContent{app: a}).Keybinds(), "typing a comment must not move the cursor")
}

func TestSnapshotAsideHunkCursor(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	tt.Cleanup(func() { t.RequestFocus("") })
	a := calcApp(tt)
	a.moveCursor(1, false)
	a.moveCursor(1, false)
	t.RequestFocus(viewerScrollID)
	t.AssertSnapshot(tt, a, 100, 24, "Keyboard hunk mode: the second hunk is selected as whole lines")
}

func TestSnapshotAsideSplitLineCursor(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	tt.Cleanup(func() { t.RequestFocus("") })
	a := calcApp(tt)
	a.mode.Set(DiffLayoutSideBySide)
	a.renderActive(false)
	a.moveCursor(1, false)
	a.moveCursor(1, false)
	a.toggleCursorMode()
	a.moveCursor(1, true)
	t.RequestFocus(viewerScrollID)
	t.AssertSnapshot(tt, a, 110, 24, "Split view line cursor extended across a replacement, both sides tinted")
}

func renderedText(b *uv.Buffer, width, height int) string {
	var out strings.Builder
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if cell := b.CellAt(x, y); cell != nil {
				out.WriteString(cell.Content)
			}
		}
		out.WriteString("\n")
	}
	return out.String()
}

// The scroll must land in the same frame as the cursor move, not the next.
func TestHunkRevealLandsInTheSameFrame(tt *testing.T) {
	a := calcApp(tt)
	const width, height = 90, 14
	buffer := uv.NewBuffer(width, height)
	renderer := t.NewRenderer(buffer, width, height, t.NewFocusManager(), t.NewAnySignal[t.Focusable](nil), t.NewAnySignal[t.Widget](nil))
	frame := func() string { renderer.Render(a); return renderedText(buffer, width, height) }
	require.NotContains(tt, frame(), "func Mod", "the second hunk starts below the fold")
	a.moveCursor(1, false)
	frame()
	a.moveCursor(1, false)
	out := frame()
	require.Contains(tt, out, "func Div")
	require.Contains(tt, out, "func Mod")
	a.moveCursor(-1, false)
	require.Contains(tt, frame(), "func Add", "moving back reveals the first hunk in the same frame")
}

func TestLineSelectionTintsIntralineHighlights(tt *testing.T) {
	a := calcApp(tt) // "return a - b" becomes "return a + b": an intraline change
	theme, _ := t.GetTheme(t.ThemeNameObsidianTide)
	view := DiffView{State: a.view, Palette: NewThemePalette(theme), commentTheme: theme}
	const width, height = 60, 12
	render := func() *uv.Buffer {
		b := uv.NewBuffer(width, height)
		view.Render(t.NewRenderContext(b, width, height, nil, nil, t.BuildContext{}, nil))
		return b
	}
	row := rowWhere(a, func(old, new int) bool { return old == 0 && new == 3 })
	before := render()
	a.view.SelectLines(row, row)
	after := render()
	lineBg := before.CellAt(width-1, row).Style.Bg
	intraline := 0
	for x := renderedGutterWidth(a.view.Rendered.Peek(), false); x < width; x++ {
		was := before.CellAt(x, row).Style.Bg
		if was == nil || was == lineBg {
			continue // plain text inherits the row background
		}
		intraline++
		require.NotEqual(tt, was, after.CellAt(x, row).Style.Bg, "intraline cell %d keeps its unselected colour", x)
		require.NotEqual(tt, after.CellAt(width-1, row).Style.Bg, after.CellAt(x, row).Style.Bg, "the highlight stays distinguishable within the selection")
	}
	require.Positive(tt, intraline, "fixture row has intraline highlights")
}

func TestSnapshotAsideHunkCursorIntraline(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	tt.Cleanup(func() { t.RequestFocus("") })
	a := calcApp(tt)
	a.moveCursor(1, false)
	t.RequestFocus(viewerScrollID)
	t.AssertSnapshot(tt, a, 100, 16, "The selected first hunk tints its intraline change (- to +) along with the rows")
}
