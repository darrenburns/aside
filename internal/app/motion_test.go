package app

import (
	"strconv"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestLocalMotionRepaintsAndSettles(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "")
	for _, width := range []int{110, 65} {
		tt.Run(strconv.Itoa(width), func(tt *testing.T) {
			a := appFixture(tt)
			a.copyFeedback = func(string) error { return nil }
			p := t.NewPilot(tt, a, width, 32)
			check := func(kind cueKind, label string) {
				tt.Helper()
				require.Equal(tt, kind, a.cue.kind)
				require.Contains(tt, p.ScreenText(), label)
				before := p.Buffer().Clone()
				focus := p.FocusedID()
				version := a.version.Peek()
				p.Advance(180 * time.Millisecond)
				require.Greater(tt, t.CompareBuffers(before, p.Buffer(), width, 32).MismatchedCells, 3, "expected visible motion for %s", label)
				p.Advance(650 * time.Millisecond)
				require.False(tt, a.cue.clock.IsRunning())
				require.Equal(tt, focus, p.FocusedID())
				require.Equal(tt, version, a.version.Peek())
				require.Zero(tt, t.CompareBuffers(before, p.Buffer(), width, 32).MismatchedCells, "resting frame changed for %s", label)
			}
			p.Press("m")
			check(seenCue, "✓")
			selectNewLine(a)
			p.Press("c")
			check(composerCue, "New comment")
			require.Equal(tt, editorID, p.FocusedID())
			p.Type("Check both endpoints.")
			p.Click("aside-save-comment")
			check(draftCue, "pending")
			require.False(tt, a.review.Threads[0].Submitted)
			a.exportFeedback()
			p.Advance(4 * time.Second)
			id := a.review.Threads[0].ID
			p.Click("resolve-" + id)
			check(resolveCue, "RESOLVED")
			require.Equal(tt, "resolved", a.review.Threads[0].Status)
		})
	}
}

func TestLocalMotionInterruption(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "")
	a := appFixture(tt)
	a.markSeen()
	first := a.cue.clock
	selectNewLine(a)
	a.beginComment()
	require.False(tt, first.IsRunning())
	a.saveComment()
	require.True(tt, a.editing.Peek())
	require.False(tt, a.cue.active(draftCue, ""))
	a.editor.SetText("Still private.")
	a.saveComment()
	require.True(tt, a.cue.active(draftCue, a.activeThread))
	require.False(tt, a.cue.active(draftCue, "other"))
}

func TestReducedMotionSkipsLocalAndArrivalEffects(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "1")
	a := appFixture(tt)
	a.markSeen()
	require.True(tt, a.isSeen(a.active))
	require.Nil(tt, a.cue.clock)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "quiet")}, true)
	require.NoError(tt, err)
	a.receiveReview(r)
	require.Nil(tt, a.arrivalFor(r.Threads[0].ID))
	require.Len(tt, a.review.Threads, 1)
}

func TestLocalMotionDuringScrollAndResize(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "")
	a := multiFileOverscrollApp(tt)
	p := t.NewPilot(tt, a, 110, 30)
	p.Press("m")
	p.Advance(80 * time.Millisecond)
	view, ok := p.Bounds(viewerScrollViewID)
	require.True(tt, ok)
	p.Scroll(view.X+10, view.Y+5, 4)
	require.Positive(tt, a.scroll.GetOffset())
	p.Resize(65, 30)
	p.Advance(80 * time.Millisecond)
	require.True(tt, a.cue.active(seenCue, "alpha.go"))
	a.selectFile("beta.go")
	require.False(tt, a.cue.active(seenCue, a.active))
	require.NotContains(tt, p.ScreenText(), "✓ beta.go")
	p.Advance(time.Second)
	require.False(tt, a.cue.clock.IsRunning())
}
