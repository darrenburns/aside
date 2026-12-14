package app

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	uv "github.com/darrenburns/ultraviolet"
	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

// longAddedApp opens a review of one new file, lines "row 001".."row NNN", so
// a screen row names the line it shows.
func longAddedApp(tt *testing.T, lines int) *Aside {
	tt.Helper()
	var diff strings.Builder
	fmt.Fprintf(&diff, "diff --git a/long.txt b/long.txt\nnew file mode 100644\n--- /dev/null\n+++ b/long.txt\n@@ -0,0 +1,%d @@\n", lines)
	for i := 1; i <= lines; i++ {
		fmt.Fprintf(&diff, "+row %03d\n", i)
	}
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/long", "Long review", "worktree", ReviewSnapshot{Diff: diff.String(), Base: "base", Head: "working-tree", Files: []string{"long.txt"}})
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("long.txt")
	return a
}

// screenLine is the fixture line shown on screen row y, or 0.
func screenLine(p *t.Pilot, y int) int {
	rows := strings.Split(p.ScreenText(), "\n")
	if y < 0 || y >= len(rows) {
		return 0
	}
	_, after, ok := strings.Cut(rows[y], "row ")
	if !ok || len(after) < 3 {
		return 0
	}
	n, _ := strconv.Atoi(after[:3])
	return n
}

func hasKeybind(p *t.Pilot, key string) bool {
	for _, bind := range p.Keybinds() {
		if bind.Key == key {
			return true
		}
	}
	return false
}

// Dragging in a scrolled diff selects the rows under the pointer. The drag's
// moving end used to be clamped to the number of visible rows, so past the
// first screenful it snapped back to a row near the top of the file.
func TestDragSelectsRowsUnderPointerWhenScrolled(tt *testing.T) {
	for _, gesture := range []string{"gutter", "code"} {
		tt.Run(gesture, func(tt *testing.T) {
			a := longAddedApp(tt, 200)
			p := t.NewPilot(tt, a, 120, 30)
			view, ok := p.Bounds(viewerScrollID)
			require.True(tt, ok)
			p.Scroll(view.X+20, view.Y+10, 40)

			x := view.X + 1 // a line number
			if gesture == "code" {
				x = view.X + 20
			}
			fromY, toY := view.Y+8, view.Y+11
			from, to := screenLine(p, fromY), screenLine(p, toY)
			require.Greater(tt, from, 30, "the diff is scrolled")
			require.Equal(tt, from+3, to)

			p.MouseDown(x, fromY, uv.MouseLeft, 0)
			p.MouseMove(x, fromY+1)
			p.MouseMove(x, toY)
			require.Equal(tt, from, screenLine(p, fromY), "a drag inside the viewport does not scroll it")
			if gesture == "code" {
				// A text drag: the moving end is the row under the pointer.
				_, _, end, ok := a.view.normalizedSelection()
				require.True(tt, ok)
				line := a.view.Rendered.Peek().Lines[end.Row]
				require.Equal(tt, to, line.NewLine)
				p.MouseUp(x, toY, uv.MouseLeft, 0)
				require.False(tt, a.editing.Peek(), "selecting text does not open the composer")
				return
			}
			p.MouseUp(x, toY, uv.MouseLeft, 0)
			require.True(tt, a.editing.Peek(), "releasing a gutter drag opens the composer")
			require.Equal(tt, [2]int{from, to}, [2]int{a.pending.Start, a.pending.End})
		})
	}
}

// A prompt (filter, find, jump to line) holds the global keys only while it
// has focus. A click or Tab that takes focus elsewhere used to leave the
// prompt's mode on with nothing able to clear it, and every global key dead.
func TestPromptLosingFocusDoesNotStrandKeys(tt *testing.T) {
	prompts := []struct {
		name, key, id string
		open          func(a *Aside) bool
	}{
		{"filter", "/", filterID, func(a *Aside) bool { return a.filtering.Peek() }},
		{"find", "ctrl+f", diffSearchID, func(a *Aside) bool { return a.searching.Peek() }},
		{"jump", "ctrl+g", jumpLineID, func(a *Aside) bool { return a.jumping.Peek() }},
	}
	for _, prompt := range prompts {
		for _, leave := range []string{"click", "tab"} {
			tt.Run(prompt.name+"/"+leave, func(tt *testing.T) {
				a := appFixture(tt)
				p := t.NewPilot(tt, a, 120, 30)
				view, ok := p.Bounds(viewerScrollID)
				require.True(tt, ok)
				p.ClickAt(view.X+30, view.Y+3)
				require.True(tt, hasKeybind(p, "ctrl+p"))

				p.Press(prompt.key)
				require.Equal(tt, prompt.id, p.FocusedID())
				require.True(tt, prompt.open(a))
				require.False(tt, hasKeybind(p, "q"), "the prompt takes plain keys while it has focus")

				if leave == "click" {
					p.ClickAt(view.X+30, view.Y+3)
				} else {
					p.Press("tab")
				}
				if p.FocusedID() != prompt.id {
					require.False(tt, prompt.open(a), "a prompt without focus is closed")
				}
				if !prompt.open(a) {
					require.True(tt, hasKeybind(p, "ctrl+p"), "global keys return with the prompt closed")
					require.True(tt, hasKeybind(p, "q"))
					p.Press("ctrl+p")
					require.True(tt, a.palette.Visible.Peek(), "the command palette opens")
				}
				require.NotEmpty(tt, p.FocusedID(), "something is always focused")
			})
		}
	}
}

// Whatever is focused, either the app's keys work or the focused prompt owns
// them: the mode flags alone never switch the keys off.
func TestKeysFollowFocusNotModeFlags(tt *testing.T) {
	a := appFixture(tt)
	p := t.NewPilot(tt, a, 120, 30)
	view, ok := p.Bounds(viewerScrollID)
	require.True(tt, ok)
	p.ClickAt(view.X+30, view.Y+3)
	// The state the bug left behind: a mode flag on, focus somewhere else.
	a.filtering.Set(true)
	a.searching.Set(true)
	a.jumping.Set(true)
	p.Press("down")
	require.NotContains(tt, []string{filterID, diffSearchID, jumpLineID}, p.FocusedID())
	require.True(tt, hasKeybind(p, "ctrl+p"))
	p.Press("escape")
	p.Press("escape")
	p.Press("escape")
	require.False(tt, a.searching.Peek() || a.jumping.Peek() || a.filtering.Peek(), "Esc closes a prompt left open")
}

func hoverView(a *Aside, mode DiffLayoutMode) DiffView {
	theme, _ := t.GetTheme(t.ThemeNameObsidianTide)
	return DiffView{State: a.view, LayoutMode: mode, Palette: NewThemePalette(theme), commentTheme: theme, CommentAffordance: true, OnExpandGap: func(int) {}}
}

func renderRow(view DiffView, width, height, row int) (string, *uv.Buffer) {
	b := uv.NewBuffer(width, height)
	view.Render(t.NewRenderContext(b, width, height, nil, nil, t.BuildContext{}, nil))
	var s strings.Builder
	for x := 0; x < width; x++ {
		if c := b.CellAt(x, row); c != nil && c.Content != "" {
			s.WriteString(c.Content)
		} else {
			s.WriteString(" ")
		}
	}
	return s.String(), b
}

// Hovering a commentable line's gutter shows [+] there (without moving the
// code) and lays a subtle highlight across the entire line, more faded than
// line selection. Hovering the code itself does neither.
func TestHoveredGutterShowsCommentAffordanceAndSubtleHighlight(tt *testing.T) {
	const width, height = 100, 30
	tt.Run("unified", func(tt *testing.T) {
		a := appFixture(tt)
		a.renderActive(false)
		view := hoverView(a, DiffLayoutUnified)
		row := rowWhere(a, func(_, new int) bool { return new == 4 })
		gutter := renderedGutterWidth(a.view.Rendered.Peek(), false)
		before, beforeBuf := renderRow(view, width, height, row)
		require.NotContains(tt, before, commentAffordance)

		// Hovering over the code does not show [+] or highlight the row.
		view.OnPointerMove(t.MouseEvent{LocalX: 30, LocalY: row})
		overCode, overCodeBuf := renderRow(view, width, height, row)
		require.Equal(tt, before, overCode)
		require.Equal(tt, beforeBuf.CellAt(gutter+2, row).Style.Bg, overCodeBuf.CellAt(gutter+2, row).Style.Bg)
		require.Equal(tt, beforeBuf.CellAt(width-1, row).Style.Bg, overCodeBuf.CellAt(width-1, row).Style.Bg)

		// The exact boundary: first code column stays quiet.
		view.OnPointerMove(t.MouseEvent{LocalX: gutter, LocalY: row})
		atBoundary, atBoundaryBuf := renderRow(view, width, height, row)
		require.Equal(tt, before, atBoundary)
		require.Equal(tt, beforeBuf.CellAt(width-1, row).Style.Bg, atBoundaryBuf.CellAt(width-1, row).Style.Bg)

		// Hovering inside the gutter shows [+] and subtly highlights the entire line.
		view.OnPointerMove(t.MouseEvent{LocalX: gutter - 1, LocalY: row})
		after, afterBuf := renderRow(view, width, height, row)
		require.Contains(tt, after, commentAffordance)
		require.Less(tt, strings.Index(after, commentAffordance), gutter, "drawn inside the gutter")
		require.Equal(tt, []rune(before)[gutter:], []rune(after)[gutter:], "the code does not move")
		require.NotEqual(tt, beforeBuf.CellAt(1, row).Style.Bg, afterBuf.CellAt(1, row).Style.Bg, "gutter is subtly highlighted")
		require.NotEqual(tt, beforeBuf.CellAt(gutter+2, row).Style.Bg, afterBuf.CellAt(gutter+2, row).Style.Bg, "code background is subtly highlighted")
		require.NotEqual(tt, beforeBuf.CellAt(width-1, row).Style.Bg, afterBuf.CellAt(width-1, row).Style.Bg, "highlight spans the full row width")

		other, otherBuf := renderRow(view, width, height, row+1)
		require.NotContains(tt, other, commentAffordance)
		require.Equal(tt, beforeBuf.CellAt(width-1, row+1).Style.Bg, otherBuf.CellAt(width-1, row+1).Style.Bg)

		// The gutter hover highlight is more faded than both line selection and hunk focus.
		require.Less(tt, gutterHoverTint, hunkFocusTint)
		require.Less(tt, hunkFocusTint, lineSelectionTint)
		a.view.SelectLines(row, row)
		_, selectedBuf := renderRow(view, width, height, row)
		require.NotEqual(tt, afterBuf.CellAt(width-1, row).Style.Bg, selectedBuf.CellAt(width-1, row).Style.Bg)
		a.view.ClearSelection()

		// Moving from the gutter onto the code clears both [+] and the highlight.
		view.OnPointerMove(t.MouseEvent{LocalX: gutter + 5, LocalY: row})
		backOnCode, backOnCodeBuf := renderRow(view, width, height, row)
		require.Equal(tt, before, backOnCode)
		require.Equal(tt, beforeBuf.CellAt(width-1, row).Style.Bg, backOnCodeBuf.CellAt(width-1, row).Style.Bg)

		// HoverLeave clears both too.
		view.OnPointerMove(t.MouseEvent{LocalX: 1, LocalY: row})
		view.OnHover(t.HoverEvent{Type: t.HoverLeave})
		gone, goneBuf := renderRow(view, width, height, row)
		require.Equal(tt, before, gone)
		require.Equal(tt, beforeBuf.CellAt(width-1, row).Style.Bg, goneBuf.CellAt(width-1, row).Style.Bg)

		// CommentAffordance=false suppresses [+] and the gutter hover highlight.
		view.OnPointerMove(t.MouseEvent{LocalX: 1, LocalY: row})
		view.CommentAffordance = false
		off, offBuf := renderRow(view, width, height, row)
		require.Equal(tt, before, off, "no affordance while a comment is being written")
		require.Equal(tt, beforeBuf.CellAt(width-1, row).Style.Bg, offBuf.CellAt(width-1, row).Style.Bg)

		// Hiding change signs narrows the gutter boundary accordingly.
		view.CommentAffordance = true
		view.HideChangeSigns = true
		narrowGutter := renderedGutterWidth(a.view.Rendered.Peek(), true)
		require.Less(tt, narrowGutter, gutter)
		view.OnPointerMove(t.MouseEvent{LocalX: narrowGutter, LocalY: row})
		narrowCode, _ := renderRow(view, width, height, row)
		require.NotContains(tt, narrowCode, commentAffordance)
		view.OnPointerMove(t.MouseEvent{LocalX: narrowGutter - 1, LocalY: row})
		narrowHit, _ := renderRow(view, width, height, row)
		require.Contains(tt, narrowHit, commentAffordance)
	})
	tt.Run("split", func(tt *testing.T) {
		a := appFixture(tt)
		a.mode.Set(DiffLayoutSideBySide)
		a.renderActive(false)
		view := hoverView(a, DiffLayoutSideBySide)
		split := a.view.SideBySide.Peek()
		panes := sideBySidePaneLayout(width, split, false, .5)
		row := -1
		addedOnly := -1
		for i, r := range split.Rows {
			if row < 0 && r.Left != nil && r.Right != nil && r.Left.LineNumber > 0 && r.Right.LineNumber > 0 {
				row = i
			}
			if addedOnly < 0 && r.Left == nil && r.Right != nil && r.Right.LineNumber > 0 {
				addedOnly = i
			}
		}
		require.GreaterOrEqual(tt, row, 0)
		require.GreaterOrEqual(tt, addedOnly, 0)

		before, beforeBuf := renderRow(view, width, height, row)
		require.NotContains(tt, before, commentAffordance)

		// Hovering code in either pane shows neither [+] nor a row highlight.
		view.OnPointerMove(t.MouseEvent{LocalX: panes.RightPaneX + panes.RightGutterWidth, LocalY: row})
		rightCode, rightCodeBuf := renderRow(view, width, height, row)
		require.Equal(tt, before, rightCode)
		require.Equal(tt, beforeBuf.CellAt(panes.RightPaneX+20, row).Style.Bg, rightCodeBuf.CellAt(panes.RightPaneX+20, row).Style.Bg)

		view.OnPointerMove(t.MouseEvent{LocalX: panes.LeftPaneX + panes.LeftGutterWidth, LocalY: row})
		leftCode, leftCodeBuf := renderRow(view, width, height, row)
		require.Equal(tt, before, leftCode)
		require.Equal(tt, beforeBuf.CellAt(panes.LeftPaneX+20, row).Style.Bg, leftCodeBuf.CellAt(panes.LeftPaneX+20, row).Style.Bg)

		// Hovering the right gutter shows [+] there and highlights across both panes.
		view.OnPointerMove(t.MouseEvent{LocalX: panes.RightPaneX + 1, LocalY: row})
		right, rightBuf := renderRow(view, width, height, row)
		require.Equal(tt, 1, strings.Count(right, commentAffordance))
		require.GreaterOrEqual(tt, len([]rune(right[:strings.Index(right, commentAffordance)])), panes.RightPaneX, "in the new pane's gutter")
		require.NotEqual(tt, beforeBuf.CellAt(panes.LeftPaneX+20, row).Style.Bg, rightBuf.CellAt(panes.LeftPaneX+20, row).Style.Bg, "left code is highlighted")
		require.NotEqual(tt, beforeBuf.CellAt(panes.RightPaneX+1, row).Style.Bg, rightBuf.CellAt(panes.RightPaneX+1, row).Style.Bg, "right gutter is highlighted")
		require.NotEqual(tt, beforeBuf.CellAt(panes.RightPaneX+20, row).Style.Bg, rightBuf.CellAt(panes.RightPaneX+20, row).Style.Bg, "right code is highlighted")

		// Hovering the left gutter shows [+] there and highlights across both panes.
		view.OnPointerMove(t.MouseEvent{LocalX: panes.LeftPaneX + 1, LocalY: row})
		left, leftBuf := renderRow(view, width, height, row)
		require.Equal(tt, 1, strings.Count(left, commentAffordance))
		require.Less(tt, len([]rune(left[:strings.Index(left, commentAffordance)])), panes.RightPaneX, "in the old pane's gutter")
		require.NotEqual(tt, beforeBuf.CellAt(panes.LeftPaneX+20, row).Style.Bg, leftBuf.CellAt(panes.LeftPaneX+20, row).Style.Bg)
		require.NotEqual(tt, beforeBuf.CellAt(panes.RightPaneX+20, row).Style.Bg, leftBuf.CellAt(panes.RightPaneX+20, row).Style.Bg)

		// On an added-only row, hovering the blank left side does not teleport [+]
		// to the right pane or highlight the row; hovering the right gutter does both.
		view.OnHover(t.HoverEvent{Type: t.HoverLeave})
		addedBefore, addedBeforeBuf := renderRow(view, width, height, addedOnly)
		view.OnPointerMove(t.MouseEvent{LocalX: panes.LeftPaneX + 1, LocalY: addedOnly})
		addedBlank, addedBlankBuf := renderRow(view, width, height, addedOnly)
		require.Equal(tt, addedBefore, addedBlank)
		require.Equal(tt, addedBeforeBuf.CellAt(panes.RightPaneX+20, addedOnly).Style.Bg, addedBlankBuf.CellAt(panes.RightPaneX+20, addedOnly).Style.Bg)

		view.OnPointerMove(t.MouseEvent{LocalX: panes.RightPaneX + 1, LocalY: addedOnly})
		addedHit, addedHitBuf := renderRow(view, width, height, addedOnly)
		require.Equal(tt, 1, strings.Count(addedHit, commentAffordance))
		require.GreaterOrEqual(tt, len([]rune(addedHit[:strings.Index(addedHit, commentAffordance)])), panes.RightPaneX)
		require.NotEqual(tt, addedBeforeBuf.CellAt(panes.LeftPaneX+10, addedOnly).Style.Bg, addedHitBuf.CellAt(panes.LeftPaneX+10, addedOnly).Style.Bg, "empty left half is subtly highlighted too")
		require.NotEqual(tt, addedBeforeBuf.CellAt(panes.RightPaneX+20, addedOnly).Style.Bg, addedHitBuf.CellAt(panes.RightPaneX+20, addedOnly).Style.Bg)
	})
}

// Clicking "Aside" in the header toggles the sidebar and shows the hand pointer.
func TestHeaderAsideLabelTogglesSidebar(tt *testing.T) {
	a := appFixture(tt)
	p := t.NewPilot(tt, a, 120, 30)
	require.True(tt, a.sidebarVisible.Peek())

	p.Hover("aside-brand")
	require.Equal(tt, t.PointerPointer, p.PointerShape())

	p.Click("aside-brand")
	require.False(tt, a.sidebarVisible.Peek(), "first click hides the sidebar")

	p.Click("aside-brand")
	require.True(tt, a.sidebarVisible.Peek(), "second click shows the sidebar again")

	// Toggling the sidebar off while composing keeps focus in the editor.
	selectNewLine(a)
	a.beginComment()
	require.True(tt, a.editing.Peek())
	p.Click("aside-brand")
	require.False(tt, a.sidebarVisible.Peek())
	require.Equal(tt, editorID, p.FocusedID())
}

// "Show N lines" rows take the hover tint that buttons and list rows use.
func TestHoveredGapRowTakesHoverTint(tt *testing.T) {
	const width, height = 100, 30
	a := appFixture(tt)
	a.renderActive(false)
	gap := -1
	rendered := a.view.Rendered.Peek()
	for i, line := range rendered.Lines {
		if line.Kind == RenderedLineHunkHeader {
			rendered.Lines[i].Gap = 1 // lines hidden above this hunk
			gap = i
			break
		}
	}
	require.GreaterOrEqual(tt, gap, 0)
	view := hoverView(a, DiffLayoutUnified)
	_, before := renderRow(view, width, height, gap)
	view.OnPointerMove(t.MouseEvent{LocalX: 30, LocalY: gap})
	_, after := renderRow(view, width, height, gap)
	require.NotEqual(tt, before.CellAt(40, gap).Style.Bg, after.CellAt(40, gap).Style.Bg)
	view.OnExpandGap = nil
	_, inert := renderRow(view, width, height, gap)
	require.Equal(tt, before.CellAt(40, gap).Style.Bg, inert.CellAt(40, gap).Style.Bg, "only rows that can be clicked respond")
}

// A focused hunk and selected lines are both marked by the comment box's left
// edge at the gutter's left, and tint only the code, the hunk more faintly.
func TestSelectionBarAndTint(tt *testing.T) {
	const width, height = 60, 12
	a := calcApp(tt)
	theme, _ := t.GetTheme(t.ThemeNameObsidianTide)
	view := DiffView{State: a.view, Palette: NewThemePalette(theme), commentTheme: theme}
	row := rowWhere(a, func(old, new int) bool { return old == 0 && new == 3 })
	gutter := renderedGutterWidth(a.view.Rendered.Peek(), false)
	_, plain := renderRow(view, width, height, row)

	a.view.SelectHunk(row, row)
	_, hunk := renderRow(view, width, height, row)
	a.view.SelectLines(row, row)
	_, lines := renderRow(view, width, height, row)

	for name, b := range map[string]*uv.Buffer{"hunk": hunk, "lines": lines} {
		require.Equal(tt, commentBoxLeftEdge, b.CellAt(0, row).Content, name)
		require.NotEqual(tt, commentBoxLeftEdge, b.CellAt(0, row+1).Content, name)
		for x := 1; x < gutter; x++ {
			require.Equal(tt, plain.CellAt(x, row).Style.Bg, b.CellAt(x, row).Style.Bg, "%s: gutter cell %d is not highlighted", name, x)
		}
		require.NotEqual(tt, plain.CellAt(width-1, row).Style.Bg, b.CellAt(width-1, row).Style.Bg, "%s: code is tinted", name)
	}
	require.NotEqual(tt, hunk.CellAt(width-1, row).Style.Bg, lines.CellAt(width-1, row).Style.Bg, "hunk focus and line selection differ")
	require.Less(tt, hunkFocusTint, lineSelectionTint)
}
