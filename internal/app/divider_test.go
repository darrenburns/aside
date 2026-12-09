package app

import (
	"fmt"
	"strings"
	"testing"

	t "github.com/darrenburns/terma"
	uv "github.com/darrenburns/ultraviolet"
	"github.com/stretchr/testify/require"
)

// dividerColumn finds the sidebar divider's column by its stroke.
func dividerColumn(tt *testing.T, p *t.Pilot, y int) int {
	tt.Helper()
	for x := 0; x < p.Buffer().Width(); x++ {
		if cell := p.Buffer().CellAt(x, y); cell != nil && cell.Content == "▏" {
			return x
		}
	}
	tt.Fatalf("no divider stroke on row %d", y)
	return 0
}

func cellForeground(p *t.Pilot, x, y int) string {
	return fmt.Sprint(p.Buffer().CellAt(x, y).Style.Fg)
}

func TestSidebarDividerHoverTintsItAndShowsTheResizePointer(tt *testing.T) {
	a := navigatorFixture(tt, 2)
	p := t.NewPilot(tt, a, 120, 36)
	x := dividerColumn(tt, p, 10)
	resting := cellForeground(p, x, 10)
	require.NotEqual(tt, cellForeground(p, x, 2), cellForeground(p, x, 33), "the border is lit from the top")

	p.MouseMove(x-1, 10)
	require.Equal(tt, t.PointerDefault, p.PointerShape())
	require.Equal(tt, resting, cellForeground(p, x, 10))

	p.MouseMove(x, 10)
	require.Equal(tt, t.PointerEWResize, p.PointerShape())
	require.NotEqual(tt, resting, cellForeground(p, x, 10), "hover tints the divider")

	p.MouseMove(x+1, 10)
	require.Equal(tt, t.PointerDefault, p.PointerShape())
	require.Equal(tt, resting, cellForeground(p, x, 10))
}

func TestSidebarDividerDragKeepsTheResizePointerAndFocusColour(tt *testing.T) {
	a := navigatorFixture(tt, 2)
	p := t.NewPilot(tt, a, 120, 36)
	x := dividerColumn(tt, p, 10)
	before := a.split.GetPosition()

	p.MouseDown(x, 10, uv.MouseLeft, 0)
	p.Send(uv.MouseMotionEvent{X: x + 8, Y: 12, Button: uv.MouseLeft})
	require.Greater(tt, a.split.GetPosition(), before)
	moved := dividerColumn(tt, p, 10)
	require.Equal(tt, x+8, moved)
	// The pointer is still on the divider's row but the drag is what holds
	// the shape: move it well clear of the stroke's column.
	p.Send(uv.MouseMotionEvent{X: moved, Y: 20, Button: uv.MouseLeft})
	require.Equal(tt, t.PointerEWResize, p.PointerShape())
	held := cellForeground(p, moved, 2)
	require.Equal(tt, held, cellForeground(p, moved, 33), "a held divider is one colour, not the gradient")

	p.MouseUp(moved, 20, uv.MouseLeft, 0)
	p.MouseMove(moved+5, 20)
	require.Equal(tt, t.PointerDefault, p.PointerShape())
	require.NotEqual(tt, cellForeground(p, moved, 2), cellForeground(p, moved, 33))
}

func TestSidebarDividerColorsFollowEveryAsideTheme(tt *testing.T) {
	for _, theme := range asideThemes {
		registered, ok := t.GetTheme(theme.Name)
		require.True(tt, ok)
		colors := sidebarDividerColors(registered)
		top, bottom := colors.ColorAt(1, 30, 0, 0), colors.ColorAt(1, 30, 0, 29)
		require.Equal(tt, registered.Border.Blend(registered.Primary, 0.25).Hex(), top.Hex(), theme.Name)
		// The stroke fades towards the background without vanishing into it.
		require.Greater(tt, top.ContrastRatio(registered.Background), bottom.ContrastRatio(registered.Background), theme.Name)
		require.Greater(tt, bottom.ContrastRatio(registered.Background), 1.05, theme.Name)
	}
	light, ok := t.GetTheme(t.ThemeNameRosePineDawn)
	require.True(tt, ok)
	require.Equal(tt, light.Border.Hex(), sidebarDividerColors(light).ColorAt(1, 30, 0, 29).Hex(), "light themes keep their border at the bottom")
}

func TestSplitDiffDividerDragKeepsTheResizePointer(tt *testing.T) {
	a := navigatorFixture(tt, 2)
	a.mode.Set(DiffLayoutSideBySide)
	a.renderActive(false)
	p := t.NewPilot(tt, a, 120, 36)
	sidebar := dividerColumn(tt, p, 10)
	x := 0
	for col := sidebar + 1; col < 120; col++ {
		if p.Buffer().CellAt(col, 4).Content == sideDividerRune {
			x = col
			break
		}
	}
	require.NotZero(tt, x, "split diff divider")

	p.MouseDown(x, 4, uv.MouseLeft, 0)
	p.Send(uv.MouseMotionEvent{X: x - 6, Y: 4, Button: uv.MouseLeft})
	require.Equal(tt, t.PointerEWResize, p.PointerShape())
	require.Equal(tt, sideDividerRune, p.Buffer().CellAt(x-6, 4).Content)

	p.MouseUp(x-6, 4, uv.MouseLeft, 0)
	p.MouseMove(x-12, 4)
	require.Equal(tt, t.PointerDefault, p.PointerShape())
}

func TestSplitDiffDividerHoverStateTintsTheStroke(tt *testing.T) {
	view, state, _, sideBySide := newSideBySideDragTestView(80)
	view.commentTheme, _ = t.GetTheme(themeLantern)
	view.Palette = NewThemePalette(view.commentTheme)
	row := sideBySide.Rows[0]
	resting, ok := view.sideDividerStyle(row)
	require.True(tt, ok)

	state.SetSideDividerHovered(true)
	hovered, _ := view.sideDividerStyle(row)
	require.NotEqual(tt, resting.ForegroundColor, hovered.ForegroundColor)
	require.Equal(tt, dividerHoverColor(view.commentTheme, resting.ForegroundColor.ColorAt(1, 1, 0, 0)), hovered.ForegroundColor)

	state.SetSideDividerHovered(false)
	again, _ := view.sideDividerStyle(row)
	require.Equal(tt, resting.ForegroundColor, again.ForegroundColor)
}

func TestSplitDiffDividerHoverTintsItAndShowsTheResizePointer(tt *testing.T) {
	a := navigatorFixture(tt, 2)
	a.mode.Set(DiffLayoutSideBySide)
	a.renderActive(false)
	p := t.NewPilot(tt, a, 120, 36)
	sidebar := dividerColumn(tt, p, 10)
	x := 0
	for col := sidebar + 1; col < 120; col++ {
		if p.Buffer().CellAt(col, 4).Content == sideDividerRune {
			x = col
			break
		}
	}
	require.NotZero(tt, x, "split diff divider")
	resting := cellForeground(p, x, 4)

	p.MouseMove(x, 4)
	require.Equal(tt, t.PointerEWResize, p.PointerShape())
	require.NotEqual(tt, resting, cellForeground(p, x, 4), "hover tints the divider")

	p.MouseMove(x+6, 4)
	require.Equal(tt, t.PointerDefault, p.PointerShape())
	require.Equal(tt, resting, cellForeground(p, x, 4))
}

func TestPointerOverGutterOffersCommentInTheRunningApp(tt *testing.T) {
	a := navigatorFixture(tt, 2)
	a.renderActive(false)
	p := t.NewPilot(tt, a, 120, 36)
	sidebar := dividerColumn(tt, p, 10)
	rowText := func(y int) string {
		var b strings.Builder
		for col := sidebar + 1; col < 120; col++ {
			b.WriteString(p.Buffer().CellAt(col, y).Content)
		}
		return b.String()
	}
	cellBg := func(col, y int) string {
		return fmt.Sprint(p.Buffer().CellAt(col, y).Style.Bg)
	}
	hit := -1
	for y := 2; y < 30; y++ {
		p.MouseMove(sidebar+2, y)
		if strings.Contains(rowText(y), commentAffordance) {
			hit = y
			break
		}
	}
	require.GreaterOrEqual(tt, hit, 0, "some code row offers [+] when its gutter is hovered")
	hoveredCodeBg := cellBg(sidebar+30, hit)

	p.MouseMove(sidebar+30, hit)
	require.NotContains(tt, rowText(hit), commentAffordance, "hovering the code itself hides [+]")
	require.NotEqual(tt, hoveredCodeBg, cellBg(sidebar+30, hit), "hovering the gutter subtly highlighted behind the code")

	p.MouseMove(sidebar+2, hit)
	require.Contains(tt, rowText(hit), commentAffordance)
	p.MouseMove(sidebar-3, hit)
	require.NotContains(tt, rowText(hit), commentAffordance, "it goes when the pointer leaves the diff")
}
