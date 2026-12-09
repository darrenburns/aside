package app

import (
	"strings"
	"testing"

	uv "github.com/darrenburns/ultraviolet"
	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestCommentRangeDecorationsPreserveSourceAndSelection(tt *testing.T) {
	for _, side := range []string{"old", "new"} {
		tt.Run(side, func(tt *testing.T) {
			a := appFixture(tt)
			a.mode.Set(DiffLayoutSideBySide)
			a.renderActive(false)
			theme, _ := t.GetTheme(t.ThemeNameObsidianTide)
			view := DiffView{State: a.view, LayoutMode: DiffLayoutSideBySide, HardWrap: true, Palette: NewThemePalette(theme), commentTheme: theme}
			const width, height = 26, 80 // Forces wrapping on both sides.
			render := func() *uv.Buffer {
				b := uv.NewBuffer(width, height)
				view.Render(t.NewRenderContext(b, width, height, nil, nil, t.BuildContext{}, nil))
				return b
			}
			before := render()
			focused := DiffCommentRange{New: LineRange{4, 4}, Focused: true}
			if side == "old" {
				focused = DiffCommentRange{Old: LineRange{4, 4}, Focused: true}
			}
			view.CommentRanges = []DiffCommentRange{focused}
			after := render()
			split := a.view.SideBySide.Peek()
			panes := sideBySidePaneLayout(width, split, false, .5)
			x, n := panes.LeftPaneX, split.LeftNumWidth
			if side == "new" {
				x, n = panes.RightPaneX, split.RightNumWidth
			}
			rails := 0
			for y := 0; y < height; y++ {
				for col := 0; col < width; col++ {
					if col >= x && col <= x+n {
						continue
					}
					require.Equal(tt, before.CellAt(col, y).Content, after.CellAt(col, y).Content, "code or opposite pane changed at %d,%d", col, y)
				}
				mark := after.CellAt(x+n, y).Content
				if mark == "▊" {
					rails++
				}
			}
			require.Greater(tt, rails, 1, "range rail must continue through wrapped rows")
			for i, row := range split.Rows {
				cell, track, lane := row.Left, DiffSelectionTrackLeft, DiffSelectionLaneLeft
				if side == "new" {
					cell, track, lane = row.Right, DiffSelectionTrackRight, DiffSelectionLaneRight
				}
				if cell != nil && cell.LineNumber == 4 {
					a.view.StartSelection(track, DiffSelectionPoint{Row: i, Lane: lane})
					a.view.StopSelectionDrag()
					anchor, err := a.selectionAnchor()
					require.NoError(tt, err)
					require.Equal(tt, side, anchor.Side)
					require.Equal(tt, 4, anchor.Start)
					require.NotContains(tt, anchor.Quote, "╭")
					break
				}
			}
		})
	}
}

func TestCommentFocusDistinguishesOverlappingRanges(tt *testing.T) {
	a := appFixture(tt)
	first, second := annotation(a.review, "first"), annotation(a.review, "second")
	second.Start, second.End = 5, 6
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{first, second}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.focusComment(r.Threads[1].ID)
	view := DiffView{CommentRanges: a.commentRanges()}
	for _, tc := range []struct {
		line    int
		focused bool
	}{{4, false}, {5, true}, {6, true}} {
		mark, ok := view.commentRange("new", tc.line)
		require.True(tt, ok)
		require.Equal(tt, tc.focused, mark.Focused)
	}
	_, ok := view.commentRange("old", 5)
	require.False(tt, ok)
	_, ok = view.commentRange("new", 7)
	require.False(tt, ok)
	// Reply editing must not be switched to another conversation by a click.
	a.beginReply()
	a.focusComment(r.Threads[0].ID)
	require.Equal(tt, r.Threads[1].ID, a.activeThread)
}

func TestCommentAnchorsNeverConnectOutdatedOrStackedCards(tt *testing.T) {
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "first"), annotation(a.review, "same-end")}, true)
	require.NoError(tt, err)
	a.apply(r)
	for _, mode := range []DiffLayoutMode{DiffLayoutUnified, DiffLayoutSideBySide} {
		a.mode.Set(mode)
		a.renderActive(false)
		connected := 0
		for i, section := range a.sections {
			if section.Thread != nil && i > 0 && a.sectionEndsAt(a.sections[i-1], section.Thread.Anchor) {
				connected++
			}
		}
		require.Equal(tt, 1, connected, "only the first card touches the source")
	}
	r, err = a.store.Open(r.Repo, r.Title, r.Source, ReviewSnapshot{Diff: strings.ReplaceAll(reviewFixture, "Hello, 世界", "Greetings"), Base: "changed", Head: "worktree"})
	require.NoError(tt, err)
	a.apply(r)
	require.Empty(tt, a.commentRanges(), "old snapshot must not highlight new code at reused line numbers")
	for _, section := range a.sections {
		require.False(tt, a.sectionEndsAt(section, r.Threads[0].Anchor))
	}
}

func TestCommentAnchorLabelMouseFocus(tt *testing.T) {
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "mouse")}, true)
	require.NoError(tt, err)
	a.apply(r)
	renderer := t.NewRenderer(uv.NewBuffer(120, 40), 120, 40, t.NewFocusManager(), t.NewAnySignal[t.Focusable](nil), t.NewAnySignal[t.Widget](nil))
	renderer.Render(a)
	for y := 0; y < 40; y++ {
		for x := 0; x < 120; x++ {
			entry := renderer.WidgetAt(x, y)
			if entry != nil && entry.ID == "anchor-"+r.Threads[0].ID {
				entry.EventWidget.(t.Clickable).OnClick(t.MouseEvent{Button: uv.MouseLeft})
				require.Equal(tt, r.Threads[0].ID, a.activeThread)
				renderer.Render(a)
				return
			}
		}
	}
	tt.Fatal("anchor label has no mouse target")
}

func TestSnapshotAsideSplitOldAnchor(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := appFixture(tt)
	input := annotation(a.review, "old")
	input.Side = "old"
	input.Start = 3
	input.End = 4
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{input}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.mode.Set(DiffLayoutSideBySide)
	a.renderActive(false)
	a.focusComment(r.Threads[0].ID)
	t.AssertSnapshot(tt, a, 110, 32, "Old-side range rail connects to the full-width review card")
}
func TestSnapshotAsideSplitAnchorReplyNarrow(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "new")}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.mode.Set(DiffLayoutSideBySide)
	a.hideSigns.Set(true)
	a.diffRatio.Set(.35)
	a.renderActive(false)
	a.focusComment(r.Threads[0].ID)
	a.beginReply()
	a.editor.SetText("Please cover empty names too.")
	t.AssertSnapshot(tt, a, 80, 40, "Wrapped new-side anchor and nested reply follow a resized divider with change signs hidden")
}
func TestSnapshotAsideOverlappingAnchors(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := appFixture(tt)
	one, two := annotation(a.review, "one"), annotation(a.review, "two")
	two.Start = 5
	two.End = 6
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{one, two}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.focusComment(r.Threads[1].ID)
	t.AssertSnapshot(tt, a, 110, 42, "The selected range remains distinct where conversations overlap")
}

func TestNewCommentHighlightsOnlyItsPendingRange(tt *testing.T) {
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "existing")}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.focusComment(r.Threads[0].ID)
	selectNewLine(a)
	a.beginComment()
	view := DiffView{CommentRanges: a.commentRanges()}
	mark, ok := view.commentRange("new", 4)
	require.True(tt, ok)
	require.False(tt, mark.Focused)
	mark, ok = view.commentRange("new", 5)
	require.True(tt, ok)
	require.True(tt, mark.Focused)
	a.cancelComment()
	a.active = "README.md"
	require.Empty(tt, a.commentRanges(), "a different file must never inherit range marks")
}

func TestFocusedCommentHighlightsFullGutterIncludingChangeSigns(tt *testing.T) {
	theme, _ := t.GetTheme(t.ThemeNameObsidianTide)
	palette := NewThemePalette(theme)
	for _, mode := range []DiffLayoutMode{DiffLayoutUnified, DiffLayoutSideBySide} {
		for _, hideSigns := range []bool{false, true} {
			name := map[DiffLayoutMode]string{DiffLayoutUnified: "unified", DiffLayoutSideBySide: "split"}[mode]
			if hideSigns {
				name += "-no-signs"
			} else {
				name += "-signs"
			}
			tt.Run(name, func(tt *testing.T) {
				a := appFixture(tt)
				a.mode.Set(mode)
				a.hideSigns.Set(hideSigns)
				a.renderActive(false)
				// Two-sided focused comment covering deleted old L4 and added new L4-5.
				view := DiffView{
					State:           a.view,
					LayoutMode:      mode,
					HideChangeSigns: hideSigns,
					Palette:         palette,
					commentTheme:    theme,
					CommentRanges:   []DiffCommentRange{{Old: LineRange{4, 4}, New: LineRange{4, 5}, Focused: true}},
				}
				const width, height = 100, 30
				buf := uv.NewBuffer(width, height)
				view.Render(t.NewRenderContext(buf, width, height, nil, nil, t.BuildContext{}, nil))

				if mode == DiffLayoutUnified {
					rendered := a.view.Rendered.Peek()
					gutterW := renderedGutterWidth(rendered, hideSigns)
					for row, line := range rendered.Lines {
						if line.OldLine != 4 && line.NewLine != 4 {
							continue
						}
						wantGutter := view.focusedCommentGutterBackground(line.Kind).Hex()
						wantCode := view.focusedCommentLineBackground(line.Kind).Hex()
						for col := 0; col < gutterW; col++ {
							cell := buf.CellAt(col, row)
							require.Equal(tt, wantGutter, t.FromANSI(cell.Style.Bg).Hex(), "unified row %d col %d (%q) missing focused gutter highlight", row, col, cell.Content)
						}
						require.Equal(tt, wantCode, t.FromANSI(buf.CellAt(width-1, row).Style.Bg).Hex(), "unified row %d missing focused code highlight", row)
						if !hideSigns {
							signCol := rendered.OldNumWidth + 1 + rendered.NewNumWidth + 1
							signCell := buf.CellAt(signCol, row)
							wantRole := TokenRoleDiffPrefixAdd
							if line.Kind == RenderedLineRemove {
								wantRole = TokenRoleDiffPrefixRemove
							}
							span, ok := palette.StyleForRole(wantRole)
							require.True(tt, ok)
							require.Equal(tt, span.Foreground.Hex(), t.FromANSI(signCell.Style.Fg).Hex(), "sign fg lost diff color on row %d", row)
						}
					}
				} else {
					split := a.view.SideBySide.Peek()
					panes := sideBySidePaneLayout(width, split, hideSigns, .5)
					for row, r := range split.Rows {
						if r.Left != nil && r.Left.LineNumber == 4 {
							wantGutter := view.focusedCommentGutterBackground(r.Left.Kind).Hex()
							for col := panes.LeftPaneX; col < panes.LeftPaneX+panes.LeftGutterWidth; col++ {
								cell := buf.CellAt(col, row)
								require.Equal(tt, wantGutter, t.FromANSI(cell.Style.Bg).Hex(), "left split row %d col %d (%q) missing focused gutter highlight", row, col, cell.Content)
							}
						}
						if r.Right != nil && r.Right.LineNumber == 4 {
							wantGutter := view.focusedCommentGutterBackground(r.Right.Kind).Hex()
							for col := panes.RightPaneX; col < panes.RightPaneX+panes.RightGutterWidth; col++ {
								cell := buf.CellAt(col, row)
								require.Equal(tt, wantGutter, t.FromANSI(cell.Style.Bg).Hex(), "right split row %d col %d (%q) missing focused gutter highlight", row, col, cell.Content)
							}
							require.Equal(tt, wantGutter, t.FromANSI(buf.CellAt(panes.DividerX, row).Style.Bg).Hex(), "split divider should share right focused gutter highlight")
						}
					}
				}
			})
		}
	}
}

func TestUnfocusedCommentPreservesDiffGutterColors(tt *testing.T) {
	theme, _ := t.GetTheme(t.ThemeNameObsidianTide)
	palette := NewThemePalette(theme)
	removeNum, ok := palette.StyleForRole(TokenRoleLineNumberRemove)
	require.True(tt, ok)
	addNum, ok := palette.StyleForRole(TokenRoleLineNumberAdd)
	require.True(tt, ok)

	for _, mode := range []DiffLayoutMode{DiffLayoutUnified, DiffLayoutSideBySide} {
		for _, tc := range []struct {
			name   string
			ranges []DiffCommentRange
		}{
			{"one-sided-old-and-new", []DiffCommentRange{{Old: LineRange{4, 4}, Focused: false}, {New: LineRange{4, 5}, Focused: false}}},
			{"two-sided-both", []DiffCommentRange{{Old: LineRange{4, 4}, New: LineRange{4, 5}, Focused: false}}},
		} {
			tt.Run(map[DiffLayoutMode]string{DiffLayoutUnified: "unified", DiffLayoutSideBySide: "split"}[mode]+"/"+tc.name, func(tt *testing.T) {
				a := appFixture(tt)
				a.mode.Set(mode)
				a.renderActive(false)
				render := func(ranges []DiffCommentRange) *uv.Buffer {
					view := DiffView{State: a.view, LayoutMode: mode, Palette: palette, commentTheme: theme, CommentRanges: ranges}
					b := uv.NewBuffer(100, 30)
					view.Render(t.NewRenderContext(b, 100, 30, nil, nil, t.BuildContext{}, nil))
					return b
				}
				before := render(nil)
				after := render(tc.ranges)

				if mode == DiffLayoutUnified {
					rendered := a.view.Rendered.Peek()
					for row, line := range rendered.Lines {
						if line.Kind == RenderedLineRemove && line.OldLine == 4 {
							numCell := after.CellAt(rendered.OldNumWidth-1, row)
							require.Equal(tt, "4", numCell.Content)
							require.Equal(tt, removeNum.Foreground.Hex(), t.FromANSI(numCell.Style.Fg).Hex(), "unfocused deleted line number must stay red")
							require.Equal(tt, before.CellAt(rendered.OldNumWidth-1, row).Style.Bg, numCell.Style.Bg, "unfocused deleted gutter bg must stay normal red")
							require.Equal(tt, before.CellAt(99, row).Style.Bg, after.CellAt(99, row).Style.Bg, "unfocused code bg must stay untouched")
							signCol := rendered.OldNumWidth + 1 + rendered.NewNumWidth + 1
							require.Equal(tt, before.CellAt(signCol, row).Style, after.CellAt(signCol, row).Style, "unfocused '-' symbol must stay red on normal gutter bg")
						}
						if line.Kind == RenderedLineAdd && line.NewLine == 4 {
							numCol := rendered.OldNumWidth + 1 + rendered.NewNumWidth - 1
							numCell := after.CellAt(numCol, row)
							require.Equal(tt, "4", numCell.Content)
							require.Equal(tt, addNum.Foreground.Hex(), t.FromANSI(numCell.Style.Fg).Hex(), "unfocused added line number must stay green")
							require.Equal(tt, before.CellAt(numCol, row).Style.Bg, numCell.Style.Bg, "unfocused added gutter bg must stay normal green")
							require.Equal(tt, before.CellAt(99, row).Style.Bg, after.CellAt(99, row).Style.Bg, "unfocused code bg must stay untouched")
						}
					}
				} else {
					split := a.view.SideBySide.Peek()
					panes := sideBySidePaneLayout(100, split, false, .5)
					for row, r := range split.Rows {
						if r.Left != nil && r.Left.Kind == RenderedLineRemove && r.Left.LineNumber == 4 {
							numCol := panes.LeftPaneX + split.LeftNumWidth - 1
							numCell := after.CellAt(numCol, row)
							require.Equal(tt, removeNum.Foreground.Hex(), t.FromANSI(numCell.Style.Fg).Hex(), "split unfocused deleted line number must stay red")
							require.Equal(tt, before.CellAt(numCol, row).Style.Bg, numCell.Style.Bg)
							require.Equal(tt, commentBoxLeftEdge, after.CellAt(panes.LeftPaneX+split.LeftNumWidth, row).Content)
							require.Equal(tt, before.CellAt(numCol, row).Style.Bg, after.CellAt(panes.LeftPaneX+split.LeftNumWidth, row).Style.Bg, "rail cell must use normal red gutter bg")
						}
						if r.Right != nil && r.Right.Kind == RenderedLineAdd && r.Right.LineNumber == 4 {
							numCol := panes.RightPaneX + split.RightNumWidth - 1
							numCell := after.CellAt(numCol, row)
							require.Equal(tt, addNum.Foreground.Hex(), t.FromANSI(numCell.Style.Fg).Hex(), "split unfocused added line number must stay green")
							require.Equal(tt, before.CellAt(numCol, row).Style.Bg, numCell.Style.Bg)
						}
					}
				}
			})
		}
	}
}

func TestSwitchingFocusedCommentClearsPreviousHighlight(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := calcApp(tt)
	// Create feedback #1 via keyboard cursor (hunk 1), then save it.
	a.moveCursor(1, false)
	a.beginComment()
	a.editor.SetText("First piece of feedback.")
	a.saveComment()
	firstID := a.activeThread
	require.NotEmpty(tt, firstID)
	require.Nil(tt, a.cursor, "saving feedback must clear the keyboard cursor")

	// Publish feedback #2 on hunk 2 in the same file.
	r, err := a.store.Publish(a.review.ID, localUser, []AnnotationInput{{
		Key: "second", Snapshot: a.review.Current, Path: "calc.go",
		Side: "new", Start: 21, End: 22, Kind: "feedback", Body: "Second piece of feedback.",
	}}, false)
	require.NoError(tt, err)
	a.apply(r)
	secondID := r.Threads[len(r.Threads)-1].ID

	// Also test with a lingering keyboard cursor on hunk 1 before switching.
	a.focusComment(firstID)
	a.moveCursor(1, false)
	require.NotNil(tt, a.cursor)

	// Render frame and click directly on Comment 2's body text (not just border).
	const width, height = 110, 40
	buf := uv.NewBuffer(width, height)
	renderer := t.NewRenderer(buf, width, height, t.NewFocusManager(), t.NewAnySignal[t.Focusable](nil), t.NewAnySignal[t.Widget](nil))
	renderer.Render(a)

	findCellRun := func(y int, needle string) int {
		runes := []rune(needle)
		for x := 0; x+len(runes) <= width; x++ {
			match := true
			for i, r := range runes {
				if buf.CellAt(x+i, y).Content != string(r) {
					match = false
					break
				}
			}
			if match {
				return x
			}
		}
		return -1
	}

	clicked := false
	for y := 0; y < height && !clicked; y++ {
		if col := findCellRun(y, "Second piece of feedback."); col >= 0 {
			entry := renderer.WidgetAt(col+2, y)
			require.NotNil(tt, entry)
			clickable, ok := entry.EventWidget.(t.Clickable)
			require.True(tt, ok, "comment body text must be clickable")
			clickable.OnClick(t.MouseEvent{Button: uv.MouseLeft})
			clicked = true
		}
	}
	require.True(tt, clicked, "could not locate second comment body on screen")
	require.Equal(tt, secondID, a.activeThread)
	require.Nil(tt, a.cursor, "focusing another comment must clear any keyboard cursor")
	for _, section := range a.sections {
		if section.Code != nil {
			require.False(tt, section.Code.HasSelection(), "no code section may keep a stale selection after focusing another comment")
		}
	}

	// Render again and verify hunk 1 (Comment 1) no longer has any focused/selection highlight.
	renderer.Render(a)
	theme, _ := t.GetTheme(t.ThemeNameObsidianTide)
	palette := NewThemePalette(theme)
	removeLineBg, _ := palette.LineStyleForKind(RenderedLineRemove)
	removeGutterBg, _ := palette.GutterStyleForKind(RenderedLineRemove)
	addLineBg, _ := palette.LineStyleForKind(RenderedLineAdd)
	wantRemoveCode := removeLineBg.BackgroundColor.ColorAt(1, 1, 0, 0).Hex()
	wantRemoveGutter := removeGutterBg.BackgroundColor.ColorAt(1, 1, 0, 0).Hex()
	wantAddFocused := addLineBg.BackgroundColor.ColorAt(1, 1, 0, 0).Blend(theme.Primary, focusedCommentTint).Hex()
	addGutterBg, _ := palette.GutterStyleForKind(RenderedLineAdd)
	wantAddGutter := addGutterBg.BackgroundColor.ColorAt(1, 1, 0, 0).Blend(theme.Primary, focusedCommentTint).Hex()

	foundFirst, foundSecond := false, false
	for y := 0; y < height; y++ {
		if col := findCellRun(y, "- func Add"); col >= 0 {
			foundFirst = true
			// Code and gutter on Comment 1's deleted line must be plain diff red, not highlighted.
			require.Equal(tt, wantRemoveCode, t.FromANSI(buf.CellAt(col+2, y).Style.Bg).Hex(), "previously focused comment's code kept highlight")
			require.Equal(tt, wantRemoveGutter, t.FromANSI(buf.CellAt(col, y).Style.Bg).Hex(), "previously focused comment's gutter kept highlight")
		}
		if col := findCellRun(y, "+ \tif b == 0"); col >= 0 || findCellRun(y, "if b == 0") >= 0 {
			foundSecond = true
			codeCol := findCellRun(y, "if b == 0")
			plusCol := findCellRun(y, "+ ")
			require.Equal(tt, wantAddFocused, t.FromANSI(buf.CellAt(codeCol, y).Style.Bg).Hex(), "newly focused comment's code missing highlight")
			require.GreaterOrEqual(tt, plusCol, 0)
			require.Equal(tt, wantAddGutter, t.FromANSI(buf.CellAt(plusCol, y).Style.Bg).Hex(), "newly focused comment's '+' gutter cell missing highlight")
		}
	}
	require.True(tt, foundFirst, "first comment's code not found on screen")
	require.True(tt, foundSecond, "second comment's code not found on screen")
}
