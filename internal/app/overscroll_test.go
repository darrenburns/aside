package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	uv "github.com/darrenburns/ultraviolet"
	"github.com/stretchr/testify/require"
)

// multiFileOverscrollApp creates a 3-file review in tree order:
//   - alpha.go (long: 80 added lines)
//   - beta.go  (short: 5 added lines)
//   - gamma.go (long: 80 added lines)
func multiFileOverscrollApp(tt *testing.T) *Aside {
	tt.Helper()
	var diff strings.Builder
	writeAdded := func(path string, lines int) {
		fmt.Fprintf(&diff, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", path, path, path, lines)
		for i := 1; i <= lines; i++ {
			fmt.Fprintf(&diff, "+%s line %03d\n", path, i)
		}
	}
	writeAdded("alpha.go", 80)
	writeAdded("beta.go", 5)
	writeAdded("gamma.go", 80)

	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/multi", "Multi-file review", "worktree", ReviewSnapshot{
		Diff:  diff.String(),
		Base:  "base",
		Head:  "working-tree",
		Files: []string{"alpha.go", "beta.go", "gamma.go"},
	})
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	require.Equal(tt, []string{"alpha.go", "beta.go", "gamma.go"}, a.paths)
	a.selectFile("alpha.go")
	return a
}

func TestOverscrollDownSwitchesToNextFileAtTop(tt *testing.T) {
	a := multiFileOverscrollApp(tt)
	// Seed a remembered scroll position on beta.go and gamma.go so we verify
	// overscrolling down always lands cleanly at the top of the next file.
	a.selectFile("gamma.go")
	a.scroll.Offset.Set(40)
	a.selectFile("alpha.go")

	p := t.NewPilot(tt, a, 120, 30)
	view, ok := p.Bounds(viewerScrollViewID)
	require.True(tt, ok)
	wx, wy := view.X+10, view.Y+5

	// Mid-file scrolling does not show any overscroll indicator.
	p.Scroll(wx, wy, 10)
	require.Greater(tt, a.scroll.GetOffset(), 0)
	require.False(tt, a.scroll.IsAtBottom())
	require.Equal(tt, overscrollNone, a.overscroll.activeEdge())
	_, hasBottom := p.Bounds(overscrollBottomID)
	require.False(tt, hasBottom)

	// Scroll to the bottom of alpha.go.
	a.scroll.ScrollToBottom()
	p.Advance(20 * time.Millisecond)
	require.True(tt, a.scroll.IsAtBottom())

	// Partial overscroll (halfway) shows the bottom indicator for beta.go.
	p.Scroll(wx, wy, overscrollSteps/2)
	p.Advance(100 * time.Millisecond)
	require.Equal(tt, "alpha.go", a.active)
	require.Equal(tt, overscrollBottom, a.overscroll.activeEdge())
	require.InDelta(tt, 0.5, a.overscroll.progress.Peek(), 0.02)

	banner, ok := p.Bounds(overscrollBottomID)
	require.True(tt, ok)
	require.Equal(tt, overscrollBannerHeight, banner.Height)
	screen := p.ScreenText()
	require.Contains(tt, screen, "Next")
	require.Contains(tt, screen, "beta.go")
	require.Contains(tt, screen, "2/3")

	// Remaining ticks complete the overscroll and switch to beta.go at offset 0.
	p.Scroll(wx, wy, overscrollSteps-overscrollSteps/2)
	require.Equal(tt, "beta.go", a.active)
	require.Equal(tt, 0, a.scroll.GetOffset())
	require.Equal(tt, overscrollNone, a.overscroll.activeEdge())
	_, hasBottom = p.Bounds(overscrollBottomID)
	require.False(tt, hasBottom)

	// Wait out cooldown, then overscroll down from short beta.go into gamma.go:
	// gamma.go must open at the top (0), overriding its earlier remembered offset (40).
	p.Advance(overscrollCooldownDuration + 50*time.Millisecond)
	p.Scroll(wx, wy, overscrollSteps)
	require.Equal(tt, "gamma.go", a.active)
	require.Equal(tt, 0, a.scroll.GetOffset())
	require.Contains(tt, p.ScreenText(), "gamma.go line 001")
}

func TestOverscrollUpSwitchesToPreviousFileAtBottom(tt *testing.T) {
	a := multiFileOverscrollApp(tt)
	a.selectFile("beta.go")

	p := t.NewPilot(tt, a, 120, 30)
	view, ok := p.Bounds(viewerScrollViewID)
	require.True(tt, ok)
	wx, wy := view.X+10, view.Y+2

	// Partial upward overscroll shows the top indicator for alpha.go.
	p.Scroll(wx, wy, -3)
	p.Advance(100 * time.Millisecond)
	require.Equal(tt, "beta.go", a.active)
	require.Equal(tt, overscrollTop, a.overscroll.activeEdge())
	_, ok = p.Bounds(overscrollTopID)
	require.True(tt, ok)
	screen := p.ScreenText()
	require.Contains(tt, screen, "Previous")
	require.Contains(tt, screen, "alpha.go")
	require.Contains(tt, screen, "1/3")

	// Completing upward overscroll switches to alpha.go and lands at its bottom.
	p.Scroll(wx, wy, -(overscrollSteps - 3))
	require.Equal(tt, "alpha.go", a.active)
	require.True(tt, a.scroll.IsAtBottom(), "previous file should open at its bottom")
	require.Greater(tt, a.scroll.GetOffset(), 0)
	require.Contains(tt, p.ScreenText(), "alpha.go line 080")
	require.NotContains(tt, p.ScreenText(), "alpha.go line 001")
}

func TestOverscrollStopsAtFirstAndLastFiles(tt *testing.T) {
	a := multiFileOverscrollApp(tt)
	p := t.NewPilot(tt, a, 120, 30)
	view, ok := p.Bounds(viewerScrollViewID)
	require.True(tt, ok)
	wx, wy := view.X+10, view.Y+5

	// First file at top: scrolling up must not wrap or show an indicator.
	p.Scroll(wx, wy, -(overscrollSteps + 4))
	require.Equal(tt, "alpha.go", a.active)
	require.Equal(tt, overscrollNone, a.overscroll.activeEdge())
	_, hasTop := p.Bounds(overscrollTopID)
	require.False(tt, hasTop)

	// Last file at bottom: scrolling down must not wrap or show an indicator.
	a.selectFile("gamma.go")
	p.Advance(20 * time.Millisecond)
	a.scroll.ScrollToBottom()
	p.Advance(20 * time.Millisecond)
	require.True(tt, a.scroll.IsAtBottom())

	p.Scroll(wx, wy, overscrollSteps+4)
	require.Equal(tt, "gamma.go", a.active)
	require.Equal(tt, overscrollNone, a.overscroll.activeEdge())
	_, hasBottom := p.Bounds(overscrollBottomID)
	require.False(tt, hasBottom)
}

func TestOverscrollRetractsWhenIdleAndResumesSmoothly(tt *testing.T) {
	a := multiFileOverscrollApp(tt)
	a.selectFile("beta.go")
	p := t.NewPilot(tt, a, 120, 30)
	view, ok := p.Bounds(viewerScrollViewID)
	require.True(tt, ok)
	wx, wy := view.X+10, view.Y+2

	// Build up to 50% progress.
	p.Scroll(wx, wy, overscrollSteps/2)
	p.Advance(overscrollAdvanceDuration + 10*time.Millisecond)
	require.InDelta(tt, 0.5, a.overscroll.progress.Peek(), 0.02)

	// During the hold window it stays steady.
	p.Advance(overscrollHoldDuration - 60*time.Millisecond)
	require.Equal(tt, overscrollBottom, a.overscroll.activeEdge())
	require.InDelta(tt, 0.5, a.overscroll.progress.Peek(), 0.02)

	// Past the hold delay it retracts partway toward 0.
	p.Advance(140 * time.Millisecond)
	retracted := a.overscroll.progress.Peek()
	require.Greater(tt, retracted, 0.0)
	require.Less(tt, retracted, 0.5)

	// Scrolling again mid-retraction resumes cleanly instead of disappearing.
	p.Scroll(wx, wy, 1)
	p.Advance(overscrollAdvanceDuration + 10*time.Millisecond)
	require.Equal(tt, overscrollBottom, a.overscroll.activeEdge())
	require.Greater(tt, a.overscroll.progress.Peek(), retracted)

	// Letting hold + retract finish hides the indicator completely.
	p.Advance(overscrollHoldDuration + overscrollRetractDuration + 50*time.Millisecond)
	require.Equal(tt, overscrollNone, a.overscroll.activeEdge())
	require.Equal(tt, 0.0, a.overscroll.progress.Peek())
	_, hasBottom := p.Bounds(overscrollBottomID)
	require.False(tt, hasBottom)
}

func TestOverscrollReverseScrollCancelsImmediately(tt *testing.T) {
	tt.Run("scrollable file scrolls back immediately", func(tt *testing.T) {
		a := multiFileOverscrollApp(tt)
		p := t.NewPilot(tt, a, 120, 30)
		a.scroll.ScrollToBottom()
		p.Advance(20 * time.Millisecond)
		bottomOffset := a.scroll.GetOffset()
		require.Greater(tt, bottomOffset, 0)

		view, ok := p.Bounds(viewerScrollViewID)
		require.True(tt, ok)

		// Build bottom overscroll, then wheel up over the diff.
		p.Scroll(view.X+10, view.Y+5, 4)
		require.Equal(tt, overscrollBottom, a.overscroll.activeEdge())
		p.Scroll(view.X+10, view.Y+5, -1)
		require.Equal(tt, overscrollNone, a.overscroll.activeEdge())
		require.Equal(tt, bottomOffset-1, a.scroll.GetOffset())

		// Also verify scrolling up while the pointer rests directly over the banner itself.
		a.scroll.ScrollToBottom()
		p.Advance(20 * time.Millisecond)
		p.Scroll(view.X+10, view.Y+5, 4)
		banner, ok := p.Bounds(overscrollBottomID)
		require.True(tt, ok)
		p.Scroll(banner.X+5, banner.Y, -1)
		require.Equal(tt, overscrollNone, a.overscroll.activeEdge())
		require.Equal(tt, bottomOffset-1, a.scroll.GetOffset())
	})

	tt.Run("short unscrollable file cancels before flipping edges", func(tt *testing.T) {
		a := multiFileOverscrollApp(tt)
		a.selectFile("beta.go")
		p := t.NewPilot(tt, a, 120, 30)
		view, ok := p.Bounds(viewerScrollViewID)
		require.True(tt, ok)

		p.Scroll(view.X+10, view.Y+2, 4)
		require.Equal(tt, overscrollBottom, a.overscroll.activeEdge())

		// First reverse tick cancels bottom overscroll without flashing top overscroll.
		p.Scroll(view.X+10, view.Y+2, -1)
		require.Equal(tt, overscrollNone, a.overscroll.activeEdge())

		// Next upward tick starts upward overscroll cleanly.
		p.Scroll(view.X+10, view.Y+2, -1)
		require.Equal(tt, overscrollTop, a.overscroll.activeEdge())
	})
}

func TestOverscrollCooldownAbsorbsResidualMomentum(tt *testing.T) {
	a := multiFileOverscrollApp(tt)
	a.selectFile("beta.go")
	p := t.NewPilot(tt, a, 120, 30)
	view, ok := p.Bounds(viewerScrollViewID)
	require.True(tt, ok)
	wx, wy := view.X+10, view.Y+2

	// Overscroll down into gamma.go (a long file).
	p.Scroll(wx, wy, overscrollSteps)
	require.Equal(tt, "gamma.go", a.active)
	require.Equal(tt, 0, a.scroll.GetOffset())

	// Immediate residual momentum ticks must be absorbed so gamma.go stays at line 1.
	p.Scroll(wx, wy, 10)
	require.Equal(tt, "gamma.go", a.active)
	require.Equal(tt, 0, a.scroll.GetOffset())

	// After the cooldown expires, normal scrolling resumes.
	p.Advance(overscrollCooldownDuration + 50*time.Millisecond)
	p.Scroll(wx, wy, 3)
	require.Equal(tt, 3, a.scroll.GetOffset())
}

func TestOverscrollShortFileSpacerAndClickCommits(tt *testing.T) {
	a := multiFileOverscrollApp(tt)
	a.selectFile("beta.go")
	p := t.NewPilot(tt, a, 120, 30)
	view, ok := p.Bounds(viewerScrollViewID)
	require.True(tt, ok)

	// Scroll below beta.go's short code (over the Spacer area).
	spacerY := view.Y + view.Height + 5
	require.Less(tt, spacerY, 28)
	p.Scroll(view.X+15, spacerY, 3)
	require.Equal(tt, overscrollBottom, a.overscroll.activeEdge())

	// Clicking the visible indicator commits immediately to gamma.go.
	p.Click(overscrollBottomID)
	require.Equal(tt, "gamma.go", a.active)
	require.Equal(tt, 0, a.scroll.GetOffset())
	require.Equal(tt, overscrollNone, a.overscroll.activeEdge())
}

func TestOverscrollDisabledWhileComposing(tt *testing.T) {
	a := multiFileOverscrollApp(tt)
	a.selectFile("beta.go")
	p := t.NewPilot(tt, a, 120, 30)
	view, ok := p.Bounds(viewerScrollViewID)
	require.True(tt, ok)

	// Click line-number gutter to open a new comment composer.
	p.ClickAt(view.X+1, view.Y+1)
	require.True(tt, a.editing.Peek())

	p.Scroll(view.X+20, view.Y+1, overscrollSteps+4)
	require.Equal(tt, "beta.go", a.active)
	require.Equal(tt, overscrollNone, a.overscroll.activeEdge())
}

func TestOverscrollSideBySideAndFilteredFiles(tt *testing.T) {
	tt.Run("side-by-side lands at bottom when overscrolling up", func(tt *testing.T) {
		a := multiFileOverscrollApp(tt)
		a.mode.Set(DiffLayoutSideBySide)
		a.selectFile("beta.go")

		p := t.NewPilot(tt, a, 140, 30)
		view, ok := p.Bounds(viewerScrollViewID)
		require.True(tt, ok)

		p.Scroll(view.X+15, view.Y+2, -overscrollSteps)
		require.Equal(tt, "alpha.go", a.active)
		require.True(tt, a.scroll.IsAtBottom())
		require.Greater(tt, a.scroll.GetOffset(), 0)
		require.Contains(tt, p.ScreenText(), "alpha.go line 080")
	})

	tt.Run("filtered file list defines overscroll neighbors", func(tt *testing.T) {
		a := multiFileOverscrollApp(tt)
		a.filter.SetText("a.go") // matches alpha.go, beta.go, gamma.go; narrow further:
		a.filter.SetText("ta.go")
		a.onFilterChange()
		require.Equal(tt, []string{"beta.go"}, a.paths)

		p := t.NewPilot(tt, a, 120, 30)
		view, ok := p.Bounds(viewerScrollViewID)
		require.True(tt, ok)

		p.Scroll(view.X+10, view.Y+2, overscrollSteps+2)
		require.Equal(tt, "beta.go", a.active)
		require.Equal(tt, overscrollNone, a.overscroll.activeEdge())
	})
}

func TestOverscrollIndicatorSymmetryGradientAndNarrowWidth(tt *testing.T) {
	for _, tc := range []struct {
		name      string
		themeName string
		width     int
	}{
		{"lantern even", themeLantern, 80},
		{"lantern odd", themeLantern, 81},
		{"moonstone narrow", themeMoonstone, 36},
		{"light theme", t.ThemeNameSolarizedLight, 64},
	} {
		tt.Run(tc.name, func(tt *testing.T) {
			a := multiFileOverscrollApp(tt)
			a.overscroll.edge.Set(overscrollBottom)
			a.overscroll.target.Set(overscrollTarget{Path: "internal/app/very/deep/nested/review.go", Index: 1, Total: 3})
			a.overscroll.progress.Set(0.5)

			theme, ok := t.GetTheme(tc.themeName)
			require.True(tt, ok)
			widget := overscrollIndicator{id: overscrollBottomID, app: a, edge: overscrollBottom, theme: theme}

			buf := uv.NewBuffer(tc.width, overscrollBannerHeight)
			widget.Render(t.NewRenderContext(buf, tc.width, overscrollBannerHeight, nil, nil, t.BuildContext{}, nil))

			// Row 0 contains the filename tail cleanly even at narrow widths.
			var row0 strings.Builder
			for x := 0; x < tc.width; x++ {
				if cell := buf.CellAt(x, 0); cell != nil && cell.Content != "" {
					row0.WriteString(cell.Content)
				} else {
					row0.WriteString(" ")
				}
			}
			require.Contains(tt, row0.String(), "review.go")

			// Row 1 renders a symmetric center-outward gradient bar.
			for x := 0; x < tc.width/2; x++ {
				left := buf.CellAt(x, 1)
				right := buf.CellAt(tc.width-1-x, 1)
				require.NotNil(tt, left)
				require.NotNil(tt, right)
				require.Equal(tt, "▄", left.Content)
				require.Equal(tt, "▄", right.Content)
				require.Equal(tt, left.Style.Fg, right.Style.Fg, "gradient bar should be horizontally symmetric at col %d", x)
				require.Equal(tt, left.Style.Bg, right.Style.Bg)
			}

			// Verify center cell, filled outer tip cell, and unfilled edge track all differ in color.
			centerCell := buf.CellAt(tc.width/2, 1)
			edgeCell := buf.CellAt(0, 1)
			tipX := tc.width/4 + 1
			tipCell := buf.CellAt(tipX, 1)
			require.NotEqual(tt, centerCell.Style.Fg, edgeCell.Style.Fg, "filled bar center should contrast with unfilled track")
			require.NotEqual(tt, centerCell.Style.Fg, tipCell.Style.Fg, "bar should render a gradient from center to outer tips")
		})
	}
}
