package app

import (
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

// Each move crosses one end of the other. In split view the two left
// blocks and the two right blocks must stay independently addressable.
const crossingMoves = `diff --git a/queue.go b/queue.go
--- a/queue.go
+++ b/queue.go
@@ -1,7 +1,7 @@
 package queue

-func flush(q *Queue) {
-    q.drain()
-    q.reset()
-}
 const capacity = 64
+func replay(q *Queue) {
+    q.restore()
+    q.resume()
+}
@@ -40,5 +40,5 @@
+func flush(q *Queue) {
+    q.drain()
+    q.reset()
+}
 const maxAttempts = 3
-func replay(q *Queue) {
-    q.restore()
-    q.resume()
-}
`

func TestMovePulseOnlyAnimatesTheConnectingRail(tt *testing.T) {
	const width, height = 132, 39
	for name, mode := range map[string]DiffLayoutMode{"unified": DiffLayoutUnified, "split": DiffLayoutSideBySide} {
		tt.Run(name, func(tt *testing.T) {
			a := movedAppWithDiff(tt, mode, crossingMoves)
			a.reducedMotion = false
			a.sidebarVisible.Set(false)
			review, err := a.store.Publish(a.review.ID, "you", []AnnotationInput{{
				Snapshot: a.review.Current, Path: "queue.go", Side: "old", Start: 4, End: 5,
				Key: "order", Kind: "feedback", Body: "Check the drain order.",
			}}, false)
			require.NoError(tt, err)
			a.apply(review)
			p := t.NewPilot(tt, a, width, height)
			p.Advance(time.Second)
			require.Nil(tt, a.movePulse.clock)
			rail := 0
			if mode == DiffLayoutSideBySide {
				rail = sideBySidePaneLayout(a.codeBounds[a.view].Width, a.fileSplit, false, a.diffRatio.Peek()).DividerX
			}
			theme, ok := t.GetTheme(t.CurrentThemeName())
			require.True(tt, ok)
			peak, ok := NewThemePalette(theme).ChangeBorderColorForKind(renderedLineMovedActive)
			require.True(tt, ok)
			crest := func(y int) t.Color { return t.FromANSI(p.Buffer().CellAt(rail, y).Style.Fg) }
			x, source, ok := findScreenText(p, "func flush", 0, width)
			require.True(tt, ok)
			replayX, other, ok := findScreenText(p, "func replay", 0, width)
			require.True(tt, ok)
			_, card, ok := findScreenText(p, "Check the drain order.", 0, width)
			require.True(tt, ok)
			rest := p.Buffer().Clone()
			p.MouseMove(x, source)
			_, dest, ok := findScreenText(p, "Moved from L3", 0, width)
			require.True(tt, ok, p.ScreenText())
			require.Less(tt, card, dest)
			require.Equal(tt, 2, strings.Count(p.ScreenText(), "Moved "))
			first := p.Buffer().Clone()
			require.NotEqual(tt, rest.CellAt(1, source).Style.Bg, first.CellAt(1, source).Style.Bg)
			require.NotEqual(tt, rest.CellAt(rail+1, dest).Style.Bg, first.CellAt(rail+1, dest).Style.Bg)
			require.Equal(tt, rest.CellAt(rail+1, other), first.CellAt(rail+1, other))
			require.Equal(tt, peak, crest(source))

			clock := a.movePulse.clock
			require.NotNil(tt, clock)
			version := a.version.Peek()
			for frame := 1; frame <= moveWaveFrames; frame++ {
				p.Advance(moveWaveStep)
				if frame == 3 {
					require.Equal(tt, peak, crest(source+1))
					require.NotEqual(tt, peak, crest(source))
				}
				buf := p.Buffer()
				for y := range height {
					for x := range width {
						before, after := first.CellAt(x, y), buf.CellAt(x, y)
						if before.Equal(after) {
							continue
						}
						if x != rail || y < source || y > dest+3 || y >= card-3 && y <= card+3 || frame == moveWaveFrames {
							tt.Fatalf("unexpected motion at (%d,%d) in frame %d", x, y, frame)
						}
						require.Equal(tt, before.Style.Bg, after.Style.Bg)
						require.Equal(tt, commentBoxLeftEdge, after.Content)
					}
				}
			}
			require.Equal(tt, version, a.version.Peek())

			// Hover the destination of the upward move. Travel still
			// starts at the bottom of its source in the old file.
			p.MouseMove(replayX, other)
			require.False(tt, clock.IsRunning())
			_, oldY, ok := findScreenText(p, "Moved to L4", 0, width)
			require.True(tt, ok, p.ScreenText())
			require.Equal(tt, peak, crest(oldY+3))
			p.Advance(3 * moveWaveStep)
			require.Equal(tt, peak, crest(oldY+2))
			p.MouseMove(0, 0)
			require.Nil(tt, a.movePulse.clock)
			require.NotContains(tt, p.ScreenText(), "Moved ")
		})
	}
}

func TestMoveTintWithReducedMotion(tt *testing.T) {
	a := movedApp(tt, DiffLayoutSideBySide)
	a.sidebarVisible.Set(false)
	p := t.NewPilot(tt, a, 130, 32)
	t.RequestFocus(viewerScrollID)
	p.Advance(time.Second)
	_, source, ok := findScreenText(p, "func flush", 0, 130)
	require.True(tt, ok)
	left := p.Buffer().CellAt(1, source).Style.Bg
	p.Press("j")
	require.Nil(tt, a.movePulse.clock)
	require.NotEqual(tt, left, p.Buffer().CellAt(1, source).Style.Bg)
	require.Contains(tt, p.ScreenText(), "Moved to L41")
	p.Press("%")
	require.Equal(tt, 41, a.cursor.headLine.new)
	require.Nil(tt, a.movePulse.clock)
	p.Press("%")
	require.Equal(tt, 3, a.cursor.headLine.old)
}

func TestMovePulsePausesOutsideTheDiff(tt *testing.T) {
	a := movedApp(tt, DiffLayoutSideBySide)
	a.reducedMotion = false
	p := t.NewPilot(tt, a, 138, 35)
	t.RequestFocus(viewerScrollID)
	p.Advance(time.Millisecond)
	p.Press("j")
	clock := a.movePulse.clock
	require.NotNil(tt, clock)
	p.Press("ctrl+p")
	require.True(tt, a.palette.Visible.Peek())
	require.False(tt, clock.IsRunning())
	require.Nil(tt, a.movePulse.clock)
	p.Press("escape")
	require.NotNil(tt, a.movePulse.clock)
	p.Press("c")
	require.True(tt, a.editing.Peek())
	require.Nil(tt, a.movePulse.clock)
	require.NotContains(tt, p.ScreenText(), "Moved to")
}
