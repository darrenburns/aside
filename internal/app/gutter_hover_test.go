package app

import (
	"fmt"
	"strings"
	"testing"

	t "github.com/darrenburns/terma"
	uv "github.com/darrenburns/ultraviolet"
	"github.com/stretchr/testify/require"
)

func renderBuffer(view DiffView, width, height int) *uv.Buffer {
	buf := uv.NewBuffer(width, height)
	view.Render(t.NewRenderContext(buf, width, height, nil, nil, t.BuildContext{}, nil))
	return buf
}

func gutterHoverFixtureDiff() *DiffFile {
	var hunk1Lines []DiffLine
	oldN, newN := 1, 1
	// 8 context lines so a hovered context row has full radius on both sides.
	for i := 0; i < 8; i++ {
		hunk1Lines = append(hunk1Lines, DiffLine{
			Kind:    DiffLineContext,
			OldLine: oldN,
			NewLine: newN,
			Content: fmt.Sprintf("contextLine%02d := %d", i+1, i+1),
		})
		oldN++
		newN++
	}
	// 6 removed lines followed by 6 added lines.
	for i := 0; i < 6; i++ {
		hunk1Lines = append(hunk1Lines, DiffLine{
			Kind:    DiffLineRemove,
			OldLine: oldN,
			Content: fmt.Sprintf("removedLine%02d := %d", i+1, i+1),
		})
		oldN++
	}
	for i := 0; i < 6; i++ {
		hunk1Lines = append(hunk1Lines, DiffLine{
			Kind:    DiffLineAdd,
			NewLine: newN,
			Content: fmt.Sprintf("addedLine%02d := %d", i+1, i+1),
		})
		newN++
	}
	// Interleaved single addition between context lines.
	hunk1Lines = append(hunk1Lines,
		DiffLine{Kind: DiffLineContext, OldLine: oldN, NewLine: newN, Content: "beforeSingle := true"},
		DiffLine{Kind: DiffLineAdd, NewLine: newN + 1, Content: "singleAdded := true"},
		DiffLine{Kind: DiffLineContext, OldLine: oldN + 1, NewLine: newN + 2, Content: "afterSingle := true"},
	)

	hunk2Lines := []DiffLine{
		{Kind: DiffLineContext, OldLine: 50, NewLine: 52, Content: "secondHunkStart := 1"},
		{Kind: DiffLineContext, OldLine: 51, NewLine: 53, Content: "secondHunkNext := 2"},
	}

	return &DiffFile{
		DisplayPath: "sample.go",
		Hunks: []DiffHunk{
			{Header: "@@ -1,16 +1,17 @@", Lines: hunk1Lines},
			{Header: "@@ -50,2 +52,2 @@", Lines: hunk2Lines},
		},
	}
}

func TestGutterHoverVerticalRailGradient_Unified(tt *testing.T) {
	theme, ok := t.GetTheme(themeLantern)
	require.True(tt, ok)
	palette := NewThemePalette(theme)
	rendered, sideBySide := buildRenderedPair(gutterHoverFixtureDiff(), false)
	state := NewDiffViewStatePair(rendered, sideBySide)
	view := DiffView{
		State:             state,
		LayoutMode:        DiffLayoutUnified,
		Palette:           palette,
		commentTheme:      theme,
		CommentAffordance: true,
	}

	const width, height = 80, 32
	restBuf := renderBuffer(view, width, height)

	tt.Run("context row radiates monotonic vertical gradient in rail only", func(tt *testing.T) {
		hoverRow := 5 // context line inside hunk 1 (row 0 is hunk header, rows 1..8 are context)
		require.Equal(tt, RenderedLineContext, rendered.Lines[hoverRow].Kind)

		view.OnPointerMove(t.MouseEvent{LocalX: 2, LocalY: hoverRow})
		buf := renderBuffer(view, width, height)

		// Contrast against Background decreases monotonically as distance grows from 0 to radius.
		prevContrast := 100.0
		for d := 0; d <= gutterHoverRailRadius; d++ {
			for _, row := range []int{hoverRow - d, hoverRow + d} {
				if row <= 0 || rendered.Lines[row].Kind != RenderedLineContext {
					continue
				}
				cell := buf.CellAt(0, row)
				require.Equal(tt, commentBoxLeftEdge, cell.Content, "row %d draws vertical rail glyph", row)
				require.NotZero(tt, cell.Style.Attrs&uv.AttrReverse, "row %d rail uses reversed tall edge", row)
				require.Equal(tt, theme.Background.Hex(), t.FromANSI(cell.Style.Bg).Hex(), "row %d outer cell stays plain bg", row)
				fg := t.FromANSI(cell.Style.Fg)
				contrast := fg.ContrastRatio(theme.Background)
				require.Greater(tt, contrast, 1.0, "row %d (dist %d) rail is illuminated", row, d)
				if d > 0 {
					require.Less(tt, contrast, prevContrast, "dist %d should be softer than dist %d", d, d-1)
				}
			}
			// Advance monotonicity ceiling using symmetric context neighbor if available.
			if hoverRow-d > 0 && rendered.Lines[hoverRow-d].Kind == RenderedLineContext {
				prevContrast = t.FromANSI(buf.CellAt(0, hoverRow-d).Style.Fg).ContrastRatio(theme.Background)
			}
		}

		// Neighboring rows must NOT change anywhere outside column 0 (effect is strictly rail-only).
		for _, neighbor := range []int{hoverRow - 1, hoverRow + 1, hoverRow - 2, hoverRow + 2} {
			for col := 1; col < width; col++ {
				require.Equal(tt, restBuf.CellAt(col, neighbor), buf.CellAt(col, neighbor),
					"neighbor row %d col %d must remain untouched outside the vertical rail", neighbor, col)
			}
		}

		// Hunk header at row 0 must never be overwritten by the rail glow.
		require.Equal(tt, restBuf.CellAt(0, 0), buf.CellAt(0, 0), "hunk header stays untouched")

		// Leaving or moving to code clears the rail gradient completely.
		view.OnHover(t.HoverEvent{Type: t.HoverLeave})
		cleared := renderBuffer(view, width, height)
		for row := 0; row < len(rendered.Lines); row++ {
			require.Equal(tt, restBuf.CellAt(0, row), cleared.CellAt(0, row), "row %d cleared on HoverLeave", row)
		}
	})

	tt.Run("added and removed blocks brighten in their semantic hues without bleaching to white", func(tt *testing.T) {
		addRow := -1
		for i, line := range rendered.Lines {
			if line.Kind == RenderedLineAdd && i+2 < len(rendered.Lines) && rendered.Lines[i+2].Kind == RenderedLineAdd && i-2 >= 0 && rendered.Lines[i-2].Kind == RenderedLineAdd {
				addRow = i
				break
			}
		}
		require.Greater(tt, addRow, 0)

		view.OnPointerMove(t.MouseEvent{LocalX: 2, LocalY: addRow})
		buf := renderBuffer(view, width, height)

		restFg := t.FromANSI(restBuf.CellAt(0, addRow).Style.Fg)
		peakFg := t.FromANSI(buf.CellAt(0, addRow).Style.Fg)
		midFg := t.FromANSI(buf.CellAt(0, addRow+1).Style.Fg)
		farFg := t.FromANSI(buf.CellAt(0, addRow+2).Style.Fg)

		// Luminance/contrast drops monotonically outward and stays above rest.
		require.Greater(tt, peakFg.ContrastRatio(theme.Background), midFg.ContrastRatio(theme.Background))
		require.Greater(tt, midFg.ContrastRatio(theme.Background), farFg.ContrastRatio(theme.Background))
		require.Greater(tt, farFg.ContrastRatio(theme.Background), restFg.ContrastRatio(theme.Background))

		// Hue stays faithful to Success and chroma increases rather than desaturating toward white.
		successH, successS, _ := theme.Success.HSL()
		peakH, peakS, peakL := peakFg.HSL()
		require.Less(tt, hueDistanceDegrees(successH, peakH), 12.0, "added rail keeps green hue")
		require.GreaterOrEqual(tt, peakS, successS-0.02, "added rail stays chromatic rather than washed to white")
		require.Less(tt, peakL, 0.85, "added rail does not bleach toward white")
		view.OnHover(t.HoverEvent{Type: t.HoverLeave})
	})

	tt.Run("gradient does not bleed across hunk headers or fire when CommentAffordance is off", func(tt *testing.T) {
		hunk2Header := -1
		for i, line := range rendered.Lines {
			if i > 0 && line.Kind == RenderedLineHunkHeader {
				hunk2Header = i
				break
			}
		}
		require.Greater(tt, hunk2Header, 1)
		hunk2First := hunk2Header + 1

		view.OnPointerMove(t.MouseEvent{LocalX: 2, LocalY: hunk2First})
		buf := renderBuffer(view, width, height)
		require.Equal(tt, restBuf.CellAt(0, hunk2Header), buf.CellAt(0, hunk2Header), "hunk header stays untouched")
		require.Equal(tt, restBuf.CellAt(0, hunk2Header-1), buf.CellAt(0, hunk2Header-1), "previous hunk across header stays untouched")
		require.Equal(tt, commentBoxLeftEdge, buf.CellAt(0, hunk2First).Content, "hovered hunk row still lights up")

		view.CommentAffordance = false
		offBuf := renderBuffer(view, width, height)
		require.Equal(tt, restBuf.CellAt(0, hunk2First), offBuf.CellAt(0, hunk2First), "disabled affordance suppresses rail glow")
		view.CommentAffordance = true
		view.OnHover(t.HoverEvent{Type: t.HoverLeave})
	})
}

func TestGutterHoverVerticalRailGradient_Split(tt *testing.T) {
	theme, ok := t.GetTheme(themeLantern)
	require.True(tt, ok)
	palette := NewThemePalette(theme)
	rendered, sideBySide := buildRenderedPair(gutterHoverFixtureDiff(), false)
	state := NewDiffViewStatePair(rendered, sideBySide)
	view := DiffView{
		State:             state,
		LayoutMode:        DiffLayoutSideBySide,
		Palette:           palette,
		commentTheme:      theme,
		CommentAffordance: true,
	}

	const width, height = 100, 30
	panes := sideBySidePaneLayout(width, sideBySide, false, state.SideBySideSplitRatio())
	restBuf := renderBuffer(view, width, height)

	hoverRow := 5 // paired context row in hunk 1
	require.NotNil(tt, sideBySide.Rows[hoverRow].Left)
	require.NotNil(tt, sideBySide.Rows[hoverRow].Right)

	// Hovering RIGHT gutter lights up DividerX only, leaving LeftPaneX untouched.
	view.OnPointerMove(t.MouseEvent{LocalX: panes.RightPaneX + 1, LocalY: hoverRow})
	rightBuf := renderBuffer(view, width, height)

	restDiv := t.FromANSI(restBuf.CellAt(panes.DividerX, hoverRow).Style.Fg)
	peakDiv := t.FromANSI(rightBuf.CellAt(panes.DividerX, hoverRow).Style.Fg)
	nearDiv := t.FromANSI(rightBuf.CellAt(panes.DividerX, hoverRow+1).Style.Fg)
	require.Greater(tt, peakDiv.ContrastRatio(theme.Background), nearDiv.ContrastRatio(theme.Background))
	require.Greater(tt, nearDiv.ContrastRatio(theme.Background), restDiv.ContrastRatio(theme.Background))
	require.Equal(tt, restBuf.CellAt(panes.LeftPaneX, hoverRow), rightBuf.CellAt(panes.LeftPaneX, hoverRow), "left rail stays quiet when right gutter hovered")
	for col := 0; col < width; col++ {
		if col == panes.DividerX {
			continue
		}
		require.Equal(tt, restBuf.CellAt(col, hoverRow+1), rightBuf.CellAt(col, hoverRow+1),
			"neighbor row col %d stays untouched outside right rail", col)
	}

	// Hovering LEFT gutter lights up LeftPaneX only, leaving DividerX untouched.
	view.OnPointerMove(t.MouseEvent{LocalX: panes.LeftPaneX + 1, LocalY: hoverRow})
	leftBuf := renderBuffer(view, width, height)

	require.Equal(tt, commentBoxLeftEdge, leftBuf.CellAt(panes.LeftPaneX, hoverRow).Content)
	require.Equal(tt, commentBoxLeftEdge, leftBuf.CellAt(panes.LeftPaneX, hoverRow+1).Content)
	peakLeft := t.FromANSI(leftBuf.CellAt(panes.LeftPaneX, hoverRow).Style.Fg)
	nearLeft := t.FromANSI(leftBuf.CellAt(panes.LeftPaneX, hoverRow+1).Style.Fg)
	require.Greater(tt, peakLeft.ContrastRatio(theme.Background), nearLeft.ContrastRatio(theme.Background))
	require.Equal(tt, restBuf.CellAt(panes.DividerX, hoverRow), leftBuf.CellAt(panes.DividerX, hoverRow), "right rail stays quiet when left gutter hovered")
	require.Equal(tt, restBuf.CellAt(panes.DividerX, hoverRow+1), leftBuf.CellAt(panes.DividerX, hoverRow+1), "right neighbor rail stays quiet when left gutter hovered")

	// Hovering an interleaved single added line on the right spills soft green into adjacent context rail, never clashing with Primary.
	washi, ok := t.GetTheme(themeWashi)
	require.True(tt, ok)
	washiView := view
	washiView.Palette = NewThemePalette(washi)
	washiView.commentTheme = washi
	singleAddRow := -1
	for i, r := range sideBySide.Rows {
		if r.Right != nil && r.Right.Kind == RenderedLineAdd && i > 0 && sideBySide.Rows[i-1].Right != nil && sideBySide.Rows[i-1].Right.Kind == RenderedLineContext {
			if i+1 < len(sideBySide.Rows) && sideBySide.Rows[i+1].Right != nil && sideBySide.Rows[i+1].Right.Kind == RenderedLineContext {
				singleAddRow = i
				break
			}
		}
	}
	require.Greater(tt, singleAddRow, 0)
	washiView.OnPointerMove(t.MouseEvent{LocalX: panes.RightPaneX + 1, LocalY: singleAddRow})
	washiBuf := renderBuffer(washiView, width, height)
	successH, _, _ := washi.Success.HSL()
	neighborFg := t.FromANSI(washiBuf.CellAt(panes.DividerX, singleAddRow-1).Style.Fg)
	neighborH, _, _ := neighborFg.HSL()
	require.Less(tt, hueDistanceDegrees(successH, neighborH), 45.0, "Washi context neighbor next to hovered + row catches cohesive green spillover instead of red Primary")

	// Dragging the split divider suppresses the gutter hover rail glow.
	state.StartSideDividerDrag(panes.DividerX, panes.DividerX)
	dragBuf := renderBuffer(view, width, height)
	require.Equal(tt, restBuf.CellAt(panes.LeftPaneX, hoverRow), dragBuf.CellAt(panes.LeftPaneX, hoverRow))
	state.StopSideDividerDrag()
}

func TestGutterHoverVerticalRailGradient_HardWrapFollowsVisualRow(tt *testing.T) {
	theme, ok := t.GetTheme(themeLantern)
	require.True(tt, ok)
	diff := &DiffFile{
		DisplayPath: "wrap.go",
		Hunks: []DiffHunk{{
			Header: "@@ -1,3 +1,3 @@",
			Lines: []DiffLine{
				{Kind: DiffLineContext, OldLine: 1, NewLine: 1, Content: "shortBefore := 1"},
				{Kind: DiffLineContext, OldLine: 2, NewLine: 2, Content: strings.Repeat("wrappedToken ", 10)},
				{Kind: DiffLineContext, OldLine: 3, NewLine: 3, Content: "shortAfter := 3"},
			},
		}},
	}
	rendered, sideBySide := buildRenderedPair(diff, false)
	state := NewDiffViewStatePair(rendered, sideBySide)
	view := DiffView{
		State:             state,
		LayoutMode:        DiffLayoutUnified,
		HardWrap:          true,
		Palette:           NewThemePalette(theme),
		commentTheme:      theme,
		CommentAffordance: true,
	}

	const width, height = 36, 12
	_ = renderBuffer(view, width, height) // initialize viewport

	// Row 0 = hunk header, Row 1 = line 1, Rows 2..N = wrapped visual rows of line 2.
	view.OnPointerMove(t.MouseEvent{LocalX: 2, LocalY: 3}) // second visual row of wrapped line 2
	buf := renderBuffer(view, width, height)

	row2Fg := t.FromANSI(buf.CellAt(0, 2).Style.Fg)
	row3Fg := t.FromANSI(buf.CellAt(0, 3).Style.Fg)
	row4Fg := t.FromANSI(buf.CellAt(0, 4).Style.Fg)
	require.Greater(tt, row3Fg.ContrastRatio(theme.Background), row2Fg.ContrastRatio(theme.Background), "peak tracks hovered visual continuation row")
	require.Greater(tt, row3Fg.ContrastRatio(theme.Background), row4Fg.ContrastRatio(theme.Background), "peak tapers below hovered visual row")
}

func TestGutterHoverPaletteTastefulAcrossAllThemes(tt *testing.T) {
	for _, name := range t.ThemeNames() {
		theme, ok := t.GetTheme(name)
		require.True(tt, ok, name)
		palette := NewThemePalette(theme)
		view := DiffView{Palette: palette, commentTheme: theme}

		// Neutral rail glow at peak must strictly increase contrast over Background
		// without washing out chroma toward white.
		neutralPeak := view.gutterHoverRailColor(gutterRailNeutral, gutterRailNeutral, theme.Background, 0, 1.0)
		require.Greater(tt, neutralPeak.ContrastRatio(theme.Background), 1.5, "%s neutral peak visible", name)
		_, pSat, _ := theme.Primary.HSL()
		_, peakSat, peakL := neutralPeak.HSL()
		if pSat > 0.15 {
			require.GreaterOrEqual(tt, peakSat, pSat-0.02, "%s neutral peak preserves saturation", name)
		}
		if !theme.IsLight {
			require.LessOrEqual(tt, peakL, max(0.85, func() float64 { _, _, l := theme.Primary.HSL(); return l }()+0.02), "%s dark peak does not bleach to white", name)
		}

		// Add & remove change rails must strictly increase contrast over their resting 42% borders.
		for _, tc := range []struct {
			kind     RenderedLineKind
			railKind gutterRailKind
			semantic t.Color
		}{
			{RenderedLineAdd, gutterRailAdd, theme.Success},
			{RenderedLineRemove, gutterRailRemove, theme.Error},
		} {
			border, ok := palette.ChangeBorderColorForKind(tc.kind)
			require.True(tt, ok, name)
			gutterStyle, ok := palette.GutterStyleForKind(tc.kind)
			require.True(tt, ok, name)
			resting := border.BlendOver(gutterStyle.BackgroundColor.ColorAt(1, 1, 0, 0))
			peak := view.gutterHoverRailColor(tc.railKind, tc.railKind, resting, 0, 1.0)
			require.Greater(tt, peak.ContrastRatio(theme.Background), resting.ContrastRatio(theme.Background),
				"%s kind %d peak should be brighter/stronger than resting change border", name, tc.kind)
			_, semS, _ := tc.semantic.HSL()
			_, pkS, _ := peak.HSL()
			if semS > 0.15 {
				require.GreaterOrEqual(tt, pkS, semS-0.02, "%s kind %d peak must not wash out saturation", name, tc.kind)
			}
		}

		// Harmonious companion never chooses a complementary hue (> 96 deg).
		if comp := harmoniousRailCompanion(theme); comp.IsSet() {
			ph, _, _ := theme.Primary.HSL()
			ch, _, _ := comp.HSL()
			require.Less(tt, hueDistanceDegrees(ph, ch), 96.0, "%s companion avoids complementary muddy hues", name)
		}
	}
}
