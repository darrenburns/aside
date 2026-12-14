package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestSubmitReplacesToastWithInlineSignalDispatch(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "")
	a := appFixture(tt)
	a.copyFeedback = func(string) error { return nil }
	p := t.NewPilot(tt, a, 110, 26)

	// Create a pending draft so the footer shows f Submit (1).
	selectNewLine(a)
	p.Press("c")
	p.Type("Tighten retry budget handling.")
	p.Click("aside-save-comment")
	p.Advance(800 * time.Millisecond)

	footerLine := func() string {
		lines := strings.Split(p.ScreenText(), "\n")
		return lines[len(lines)-1]
	}
	require.Contains(tt, footerLine(), "f Submit (1)")
	require.Equal(tt, 0, a.toasts.Len())

	// Click the submit button itself!
	p.Click("aside-submit-cta")
	require.Equal(tt, 0, a.toasts.Len(), "submit must not spawn a toast")
	require.Contains(tt, a.status.Peek(), "Feedback submitted")
	require.NotNil(tt, a.activeSubmitFeedback())

	// Early & mid decode frames animate repaint-only (no rebuild) with Braille
	// still visibly decoding past 150ms (50% slower cadence).
	frame0 := p.Buffer().Clone()
	verBefore := a.version.Peek()

	p.Advance(180 * time.Millisecond)
	frameEarly := p.Buffer().Clone()
	require.Greater(tt, t.CompareBuffers(frame0, frameEarly, 110, 26).MismatchedCells, 2,
		"expected active Braille decode and carrier motion at 180ms")
	require.Equal(tt, verBefore, a.version.Peek(), "animation ticks must be repaint-only")

	p.Advance(240 * time.Millisecond)
	frameMid := p.Buffer().Clone()
	require.Greater(tt, t.CompareBuffers(frameEarly, frameMid, 110, 26).MismatchedCells, 2,
		"expected continued Braille decode and footer carrier wave at 420ms")
	require.Equal(tt, verBefore, a.version.Peek(), "animation ticks must stay repaint-only")

	// Once decode finishes (~750ms), the pill shows the concise confirmation label.
	p.Advance(500 * time.Millisecond)
	fl := footerLine()
	require.NotContains(tt, fl, "f Submit (1)")
	require.Contains(tt, fl, "▎✓ Copied")
	require.Equal(tt, 0, a.toasts.Len())

	// After full lifecycle completes (~3.65s), the inline confirmation unmounts cleanly.
	p.Advance(3000 * time.Millisecond)
	require.Nil(tt, a.activeSubmitFeedback())
	fl = footerLine()
	require.NotContains(tt, fl, "Copied")
	require.True(tt, strings.HasSuffix(fl, "^p Commands "), "footer should settle cleanly: %q", fl)
}

func TestSubmitOutcomesNarrowLayoutAndInterruption(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "")

	tt.Run("waiter woke shows Sent to agent on wide and Sent on narrow", func(tt *testing.T) {
		a := appFixture(tt)
		a.copyFeedback = func(string) error { return nil }
		unregister := a.store.registerWaiter(a.review.ID)
		defer unregister()

		p := t.NewPilot(tt, a, 110, 24)
		p.Press("f")
		p.Advance(900 * time.Millisecond)

		require.Equal(tt, 0, a.toasts.Len())
		require.Contains(tt, a.status.Peek(), "woke waiting agent")
		lines := strings.Split(p.ScreenText(), "\n")
		require.Contains(tt, lines[len(lines)-1], "▎✓ Sent to agent")

		// Narrow width uses compact "Sent".
		p.Resize(68, 24)
		p.Advance(50 * time.Millisecond)
		lines = strings.Split(p.ScreenText(), "\n")
		require.Contains(tt, lines[len(lines)-1], "▎✓ Sent ")
	})

	tt.Run("host send shows Sent to agent", func(tt *testing.T) {
		a := appFixture(tt)
		a.copyFeedback = func(string) error { return nil }
		a.selfEndpoint = HostEndpoint{Host: "hc", Endpoint: "t1"}
		a.host = &fakeTerminalHost{name: "hc", self: "t1", siblings: []string{"t4", "t1"}}

		p := t.NewPilot(tt, a, 110, 24)
		p.Press("f")
		p.Advance(900 * time.Millisecond)

		require.Equal(tt, 0, a.toasts.Len())
		require.Contains(tt, a.status.Peek(), "sent to hc:t4")
		lines := strings.Split(p.ScreenText(), "\n")
		require.Contains(tt, lines[len(lines)-1], "▎✓ Sent to agent")
	})

	tt.Run("clipboard error renders inline Copy failed warning without toast", func(tt *testing.T) {
		a := appFixture(tt)
		a.copyFeedback = func(string) error { return errors.New("clipboard unavailable") }

		p := t.NewPilot(tt, a, 110, 24)
		p.Press("f")
		p.Advance(900 * time.Millisecond)

		require.Equal(tt, 0, a.toasts.Len())
		require.Contains(tt, a.status.Peek(), "clipboard unavailable")
		lines := strings.Split(p.ScreenText(), "\n")
		require.Contains(tt, lines[len(lines)-1], "▎! Copy failed")
	})

	tt.Run("new draft interrupts active confirmation", func(tt *testing.T) {
		a := appFixture(tt)
		a.copyFeedback = func(string) error { return nil }
		p := t.NewPilot(tt, a, 110, 26)

		p.Press("f")
		p.Advance(400 * time.Millisecond)
		require.NotNil(tt, a.activeSubmitFeedback())

		selectNewLine(a)
		p.Press("c")
		p.Type("Another thought.")
		p.Click("aside-save-comment")
		p.Advance(50 * time.Millisecond)

		require.Nil(tt, a.activeSubmitFeedback(), "new draft must clear active submit confirmation")
		lines := strings.Split(p.ScreenText(), "\n")
		require.Contains(tt, lines[len(lines)-1], "f Submit (1)")
	})

	tt.Run("clicking confirmation pill dismisses early", func(tt *testing.T) {
		a := appFixture(tt)
		a.copyFeedback = func(string) error { return nil }
		p := t.NewPilot(tt, a, 110, 26)

		p.Press("f")
		p.Advance(900 * time.Millisecond)
		require.NotNil(tt, a.activeSubmitFeedback())

		p.Click("aside-submit-cta")
		require.Nil(tt, a.activeSubmitFeedback())
	})
}

func TestSubmitReducedMotionSkipsAnimationAndStillShowsInlineMessage(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "1")
	a := appFixture(tt)
	a.copyFeedback = func(string) error { return nil }
	p := t.NewPilot(tt, a, 110, 24)

	p.Press("f")
	require.Equal(tt, 0, a.toasts.Len())
	fb := a.activeSubmitFeedback()
	require.NotNil(tt, fb)
	require.True(tt, fb.reduced)

	lines := strings.Split(p.ScreenText(), "\n")
	require.Contains(tt, lines[len(lines)-1], "▎✓ Copied")

	frame0 := p.Buffer().Clone()
	p.Advance(300 * time.Millisecond)
	require.Zero(tt, t.CompareBuffers(frame0, p.Buffer(), 110, 24).MismatchedCells,
		"reduced motion should hold a static frame with zero animation flicker")

	p.Advance(2600 * time.Millisecond)
	require.Nil(tt, a.activeSubmitFeedback())
}

func TestSubmitSignalDispatchLightTheme(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "")
	prev := t.CurrentThemeName()
	tt.Cleanup(func() { t.SetTheme(prev) })
	t.SetTheme(themeWashi)

	a := appFixture(tt)
	a.copyFeedback = func(string) error { return nil }
	unregister := a.store.registerWaiter(a.review.ID)
	defer unregister()

	p := t.NewPilot(tt, a, 100, 24)
	p.Press("f")
	p.Advance(300 * time.Millisecond)
	p.Advance(650 * time.Millisecond)
	lines := strings.Split(p.ScreenText(), "\n")
	require.Contains(tt, lines[len(lines)-1], "▎✓ Sent to agent")
}
