package app

import (
	"testing"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestSidebarGradientRenderingAndOffMode(tt *testing.T) {
	previous := t.CurrentThemeName()
	tt.Cleanup(func() { t.SetTheme(previous) })
	t.SetTheme(themeLantern)
	theme, ok := t.GetTheme(themeLantern)
	require.True(tt, ok)

	a := navigatorFixture(tt, 2)
	p := t.NewPilot(tt, a, 120, 36)

	// Row 1 is the first row inside the sidebar (row 0 is the app header);
	// row 34 is the last row above the footer (row 35).
	sidebarCellBg := func(x, y int) string {
		return t.FromANSI(p.Buffer().CellAt(x, y).Style.Bg).Hex()
	}

	topDefault := sidebarCellBg(0, 1)
	bottomDefault := sidebarCellBg(0, 34)
	require.NotEqual(tt, theme.Background.Hex(), topDefault, "default sidebar gradient tints the top of the sidebar")
	require.NotEqual(tt, topDefault, bottomDefault, "sidebar gradient transitions from top to bottom")

	divX := dividerColumn(tt, p, 10)
	require.NotEqual(tt, cellForeground(p, divX, 2), cellForeground(p, divX, 33), "divider follows the gradient when enabled")

	// Turning the gradient off restores the plain app background and flat border.
	a.sidebarGradient.Set(sidebarGradientOff)
	p.Advance(0)
	require.Equal(tt, theme.Background.Hex(), sidebarCellBg(0, 1), "gradient off uses plain app background at top")
	require.Equal(tt, theme.Background.Hex(), sidebarCellBg(0, 34), "gradient off uses plain app background at bottom")
	require.Equal(tt, theme.Border.Hex(), t.FromANSI(p.Buffer().CellAt(divX, 2).Style.Fg).Hex(), "gradient off uses plain border color")
	require.Equal(tt, cellForeground(p, divX, 2), cellForeground(p, divX, 33), "gradient off removes divider gradient")

	// Choosing another theme's gradient borrows its hues while keeping the app theme.
	dracula, ok := t.GetTheme(t.ThemeNameDracula)
	require.True(tt, ok)
	a.sidebarGradient.Set(t.ThemeNameDracula)
	p.Advance(0)
	require.Equal(tt, themeLantern, t.CurrentThemeName(), "changing sidebar gradient does not change the app theme")
	topDracula := sidebarCellBg(0, 1)
	require.NotEqual(tt, topDefault, topDracula, "borrowing another theme's palette changes the sidebar gradient")
	require.Equal(tt, theme.Background.Blend(dracula.Primary, 0.20).Hex(), topDracula, "top-left corner matches Posting's Primary blend")
}

func TestSidebarGradientPalettePreviewCommitAndCancel(tt *testing.T) {
	previous := t.CurrentThemeName()
	tt.Cleanup(func() { t.SetTheme(previous) })
	t.SetTheme(themeLantern)
	theme, ok := t.GetTheme(themeLantern)
	require.True(tt, ok)

	a := navigatorFixture(tt, 2)
	p := t.NewPilot(tt, a, 120, 36)

	sidebarTopBg := func() string {
		return t.FromANSI(p.Buffer().CellAt(0, 1).Style.Bg).Hex()
	}
	initialTop := sidebarTopBg()
	require.NotEqual(tt, theme.Background.Hex(), initialTop)

	openGradientSubmenu := func() {
		tt.Helper()
		a.openPalette()
		p.Advance(0)
		level := a.palette.CurrentLevel()
		for i, item := range level.Items {
			if item.ChildrenTitle == sidebarGradientsTitle {
				level.ListState.SelectIndex(i)
				p.Press("enter")
				require.Equal(tt, sidebarGradientsTitle, a.palette.CurrentLevel().Title)
				return
			}
		}
		tt.Fatalf("palette item for %q not found", sidebarGradientsTitle)
	}

	// Open the gradient submenu, move to "Sidebar gradient off" to preview it,
	// then Escape back to the root palette — the preview must revert.
	// While the palette is open its 5% black backdrop tints cells behind it.
	backdrop := t.Black.WithAlpha(.05)
	openGradientSubmenu()
	require.Equal(tt, sidebarGradientTheme, a.sidebarGradient.Peek())
	p.Press("down")
	require.Equal(tt, sidebarGradientOff, a.sidebarGradientPreview.Peek(), "moving to Sidebar gradient off previews it")
	require.Equal(tt, backdrop.BlendOver(theme.Background).Hex(), sidebarTopBg(), "preview immediately shows plain app background")

	p.Press("escape")
	require.Equal(tt, "Commands", a.palette.CurrentLevel().Title)
	require.Empty(tt, a.sidebarGradientPreview.Peek(), "leaving the gradient picker clears preview")
	p.Press("escape")
	require.False(tt, a.palette.Visible.Peek())
	require.Equal(tt, initialTop, sidebarTopBg(), "cancelling preview restores the previous gradient")

	// Re-open, select "Sidebar gradient off", and press Enter to commit.
	openGradientSubmenu()
	p.Press("down")
	p.Press("enter")
	require.False(tt, a.palette.Visible.Peek())
	require.Equal(tt, sidebarGradientOff, a.sidebarGradient.Peek())
	require.Empty(tt, a.sidebarGradientPreview.Peek())
	require.Equal(tt, theme.Background.Hex(), sidebarTopBg())

	// Re-opening selects the current choice ("Sidebar gradient off").
	openGradientSubmenu()
	currentItem, ok := a.palette.CurrentItem()
	require.True(tt, ok)
	require.Equal(tt, sidebarGradientOff, currentItem.Data)
	require.True(tt, currentItem.Current)

	// Move to a named theme (Dracula), commit it, and verify persistence of choice.
	level := a.palette.CurrentLevel()
	draculaIdx := -1
	for i, item := range level.Items {
		if item.Data == t.ThemeNameDracula {
			draculaIdx = i
			break
		}
	}
	require.GreaterOrEqual(tt, draculaIdx, 0, "dracula should be listed in sidebar gradient picker")
	level.ListState.SelectIndex(draculaIdx)
	p.Press("enter")
	require.Equal(tt, t.ThemeNameDracula, a.sidebarGradient.Peek())
	require.Equal(tt, themeLantern, t.CurrentThemeName())
	require.NotEqual(tt, initialTop, sidebarTopBg())
	require.NotEqual(tt, theme.Background.Hex(), sidebarTopBg())
}

func TestSidebarFilterAndReviewDividerStayTransparentOverGradient(tt *testing.T) {
	previous := t.CurrentThemeName()
	tt.Cleanup(func() { t.SetTheme(previous) })
	t.SetTheme(themeLantern)
	theme, ok := t.GetTheme(themeLantern)
	require.True(tt, ok)

	a := navigatorFixture(tt, 2)
	a.openFilter()
	p := t.NewPilot(tt, a, 120, 36)

	// The filter input sits right under the "Changes · ..." header (row 2) and
	// should let the gradient show through rather than painting opaque Surface.
	filterRowBg := t.FromANSI(p.Buffer().CellAt(1, 2).Style.Bg).Hex()
	require.NotEqual(tt, theme.Surface.Hex(), filterRowBg, "filter input must not paint opaque Surface over the sidebar gradient")
	require.NotEqual(tt, theme.Background.Hex(), filterRowBg, "filter input must show the gradient background")

	// The horizontal divider between the file tree and review navigator must
	// also sit transparently over the gradient rather than painting Background.
	divX := dividerColumn(tt, p, 10)
	foundReviewDivider := false
	for y := 3; y < 34; y++ {
		if cell := p.Buffer().CellAt(2, y); cell != nil && cell.Content == "─" {
			foundReviewDivider = true
			divBg := t.FromANSI(cell.Style.Bg).Hex()
			require.NotEqual(tt, theme.Background.Hex(), divBg, "review split divider at row %d must stay transparent over the sidebar gradient", y)
			require.Less(tt, 2, divX)
			break
		}
	}
	require.True(tt, foundReviewDivider, "expected horizontal review split divider in sidebar")
}

func TestSnapshotAsideSidebarGradientOff(tt *testing.T) {
	previous := t.CurrentThemeName()
	tt.Cleanup(func() { t.SetTheme(previous) })
	t.SetTheme(themeLantern)
	a := navigatorFixture(tt, 2)
	a.sidebarGradient.Set(sidebarGradientOff)
	a.mode.Set(DiffLayoutSideBySide)
	a.renderActive(false)
	a.reviewSplit.SetPosition(.4)
	t.AssertSnapshot(tt, a, 120, 36, "Sidebar gradient switched off: plain app background and flat border")
}

