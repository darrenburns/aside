package app

import (
	"strconv"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/darrenburns/terma/fx"
	"github.com/stretchr/testify/require"
)

func TestLocalMotionRepaintsAndSettles(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "")
	tt.Setenv("TERMA_REDUCED_MOTION", "")
	tt.Setenv("REDUCED_MOTION", "")
	fx.SetReducedMotion(false)

	for _, width := range []int{110, 65} {
		tt.Run(strconv.Itoa(width), func(tt *testing.T) {
			a := appFixture(tt)
			a.copyFeedback = func(string) error { return nil }
			p := t.NewPilot(tt, a, width, 32)

			checkLocal := func(kind cueKind, label string, midAt, settleAt time.Duration) {
				tt.Helper()
				require.Equal(tt, kind, a.cue.kind)
				require.Contains(tt, p.ScreenText(), label)
				before := p.Buffer().Clone()
				focus := p.FocusedID()
				version := a.version.Peek()
				p.Advance(midAt)
				require.Greater(tt, t.CompareBuffers(before, p.Buffer(), width, 32).MismatchedCells, 3, "expected visible motion for %s", label)
				p.Advance(settleAt)
				require.False(tt, a.cue.cue.IsRunning())
				require.Equal(tt, focus, p.FocusedID())
				require.Equal(tt, version, a.version.Peek())
				require.Zero(tt, t.CompareBuffers(before, p.Buffer(), width, 32).MismatchedCells, "resting frame changed for %s", label)
			}

			// 3. Glint on mark file seen (m).
			p.Press("m")
			checkLocal(seenCue, "✓", 180*time.Millisecond, 650*time.Millisecond)

			// 4. HorizonEdge on open composer (c).
			selectNewLine(a)
			p.Press("c")
			checkLocal(composerCue, "New comment", 160*time.Millisecond, 550*time.Millisecond)
			require.Equal(tt, editorID, p.FocusedID())

			// Subtle amber HorizonEdge on saving private draft.
			p.Type("Check both endpoints.")
			p.Click("aside-save-comment")
			checkLocal(draftCue, "pending", 160*time.Millisecond, 550*time.Millisecond)
			require.False(tt, a.review.Threads[0].Submitted)
			// 2. Ascent (Warning -> Info) on submitting pending feedback (f).
			id := a.review.Threads[0].ID
			p.Press("f")
			dispatch := a.dispatchCue(id)
			require.NotNil(tt, dispatch, "submitting a draft must start Ascent dispatch cue")
			require.True(tt, dispatch.IsRunning())
			// Keep awaiting shimmer quiet during buffer diff comparison.
			a.awaitingShimmer.Stop()
			beforeSubmit := p.Buffer().Clone()
			p.Advance(240 * time.Millisecond)
			require.Greater(tt, t.CompareBuffers(beforeSubmit, p.Buffer(), width, 32).MismatchedCells, 5, "expected visible Ascent border & wash on submit")
			p.Advance(700 * time.Millisecond)
			require.Nil(tt, a.dispatchCue(id), "Ascent cue must clean up after settling")
			// Let the inline Signal Dispatch footer confirmation settle before checking resolve glint.
			p.Advance(3 * time.Second)

			// 3. Glint on resolving a submitted thread (click Resolve).
			p.Click("resolve-" + id)
			checkLocal(resolveCue, "RESOLVED", 180*time.Millisecond, 650*time.Millisecond)
			require.Equal(tt, "resolved", a.review.Threads[0].Status)
		})
	}
}

func TestBeaconLandingOnJumpToLineAndThreadJump(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "")
	tt.Setenv("TERMA_REDUCED_MOTION", "")
	tt.Setenv("REDUCED_MOTION", "")
	fx.SetReducedMotion(false)

	for _, mode := range []DiffLayoutMode{DiffLayoutUnified, DiffLayoutSideBySide} {
		name := "unified"
		if mode == DiffLayoutSideBySide {
			name = "split"
		}
		tt.Run(name, func(tt *testing.T) {
			a := navigatorFixture(tt, 2)
			a.mode.Set(mode)
			a.renderActive(false)
			p := t.NewPilot(tt, a, 110, 32)

			// Jump to line 2 with Go-to-line -> Beacon illuminates landed diff row.
			a.executeJumpToLine("2")
			require.NotNil(tt, a.beacon.cue)
			require.True(tt, a.beacon.cue.IsRunning())
			p.Advance(0)
			before := p.Buffer().Clone()
			p.Advance(140 * time.Millisecond)
			require.Greater(tt, t.CompareBuffers(before, p.Buffer(), 110, 32).MismatchedCells, 5, "Beacon must visibly illuminate jumped line")
			p.Advance(650 * time.Millisecond)
			require.False(tt, a.beacon.cue.IsRunning())
			require.Zero(tt, t.CompareBuffers(before, p.Buffer(), 110, 32).MismatchedCells, "Beacon must return cleanly to exact resting diff colors")

			// Jumping to a comment thread also illuminates its anchored code lines.
			a.nextThread(1)
			require.NotNil(tt, a.beacon.cue)
			require.True(tt, a.beacon.cue.IsRunning())
			p.Advance(140 * time.Millisecond)
			p.Advance(650 * time.Millisecond)
			require.False(tt, a.beacon.cue.IsRunning())
		})
	}
}

func TestUnveilOnRoundUpdateBanner(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "")
	tt.Setenv("TERMA_REDUCED_MOTION", "")
	tt.Setenv("REDUCED_MOTION", "")
	fx.SetReducedMotion(false)

	a := appFixture(tt)
	p := t.NewPilot(tt, a, 110, 32)

	// Deliver a newer snapshot so recordIncomingUpdate mounts aside-round-banner with Unveil.
	r2, err := a.store.Open(a.review.Repo, a.review.Title, a.review.Source, ReviewSnapshot{
		Diff: a.review.Snapshots[a.review.Current].Diff + "\n",
		Base: "base",
		Head: "head2",
	})
	require.NoError(tt, err)
	a.receiveReview(r2)
	require.NotNil(tt, a.roundBanner)
	require.True(tt, a.cue.active(roundBannerCue, r2.Current))

	// Frame 0 is veiled; advancing settles cleanly into the full round banner.
	p.Advance(0)
	frame0 := p.Buffer().Clone()
	p.Advance(180 * time.Millisecond)
	mid := p.Buffer().Clone()
	require.Greater(tt, t.CompareBuffers(frame0, mid, 110, 32).MismatchedCells, 5)
	p.Advance(400 * time.Millisecond)
	require.False(tt, a.cue.cue.IsRunning())
	require.Contains(tt, p.ScreenText(), "Updated to Round")
}

func TestLocalMotionInterruption(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "")
	tt.Setenv("TERMA_REDUCED_MOTION", "")
	tt.Setenv("REDUCED_MOTION", "")
	fx.SetReducedMotion(false)

	a := appFixture(tt)
	a.markSeen()
	first := a.cue.cue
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
	a.copyFeedback = func(string) error { return nil }
	a.markSeen()
	require.True(tt, a.isSeen(a.active))
	require.Nil(tt, a.cue.cue)

	a.executeJumpToLine("2")
	require.Nil(tt, a.beacon.cue)

	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "quiet")}, true)
	require.NoError(tt, err)
	a.receiveReview(r)
	require.Nil(tt, a.arrivalFor(r.Threads[0].ID))
	require.Len(tt, a.review.Threads, 1)

	selectNewLine(a)
	a.beginComment()
	a.editor.SetText("Quiet submit.")
	a.saveAndSubmitComment()
	require.Nil(tt, a.dispatchCue(a.activeThread))
}

func TestLocalMotionDuringScrollAndResize(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "")
	tt.Setenv("TERMA_REDUCED_MOTION", "")
	tt.Setenv("REDUCED_MOTION", "")
	fx.SetReducedMotion(false)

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
	require.False(tt, a.cue.cue.IsRunning())
}
