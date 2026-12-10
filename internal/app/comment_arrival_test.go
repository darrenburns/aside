package app

import (
	"math"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	uv "github.com/darrenburns/ultraviolet"
	"github.com/stretchr/testify/require"
)

func renderAsideBuffer(a *Aside, width, height int) (*uv.Buffer, *t.Renderer) {
	buf := uv.NewBuffer(width, height)
	focusManager := t.NewFocusManager()
	focusManager.SetRootWidget(a)
	focusedSignal := t.NewAnySignal[t.Focusable](nil)
	hoveredSignal := t.NewAnySignal[t.Widget](nil)
	renderer := t.NewRenderer(buf, width, height, focusManager, focusedSignal, hoveredSignal)
	focusables := renderer.Render(a)
	focusManager.SetFocusables(focusables)
	focusedSignal.Set(focusManager.Focused())
	buf.Clear()
	renderer.RenderWithSize(a)
	return buf, renderer
}

func arrivalColorDist(a, b t.Color) float64 {
	ar, ag, ab := a.RGB()
	br, bg, bb := b.RGB()
	dr := float64(ar) - float64(br)
	dg := float64(ag) - float64(bg)
	db := float64(ab) - float64(bb)
	return math.Sqrt(dr*dr + dg*dg + db*db)
}

func TestCommentArrivalStartsOnIncomingThreadAndFadesWithoutFirstFrameFlicker(tt *testing.T) {
	previous := t.CurrentThemeName()
	tt.Cleanup(func() { t.SetTheme(previous) })
	t.SetTheme(themeLantern)
	theme, ok := t.GetTheme(themeLantern)
	require.True(tt, ok)

	a := navigatorFixture(tt, 1)
	a.mode.Set(DiffLayoutSideBySide)
	a.renderActive(false)
	existingID := a.review.Threads[0].ID
	a.focusComment(existingID)
	a.reviewSplit.SetPosition(.40)
	require.Nil(tt, a.arrivalFor(existingID), "initial threads must not animate on open")

	// Publish a brand-new comment from review-agent and deliver via receiveReview.
	newInput := annotation(a.review, "arriving")
	newInput.Kind = "explanation"
	newInput.Body = "Normalize whitespace cleanly."
	r2, err := a.store.Publish(a.review.ID, "review-agent", []AnnotationInput{newInput}, true)
	require.NoError(tt, err)
	a.receiveReview(r2)

	newID := r2.Threads[len(r2.Threads)-1].ID
	require.Nil(tt, a.arrivalFor(existingID), "untouched existing thread must not animate")
	arrival := a.arrivalFor(newID)
	require.NotNil(tt, arrival, "newly arrived thread must start an arrival animation")
	require.Equal(tt, 0, arrival.firstNewMessage)
	require.False(tt, arrival.fadeDone)

	// Frame 0 (p == 0): card interior content MUST start fully veiled at Surface
	// so there is zero first-frame flash before the fade-in begins.
	buf0, renderer0 := renderAsideBuffer(a, 120, 36)
	cardEntry := renderer0.WidgetByID("anchor-" + newID)
	require.NotNil(tt, cardEntry)
	navEntry := renderer0.WidgetByID("review-entry-" + newID)
	require.NotNil(tt, navEntry)

	findTextCell := func(buf *uv.Buffer, rect t.Rect, ch string) (t.Color, bool) {
		for y := rect.Y + 1; y < rect.Y+rect.Height-1; y++ {
			for x := rect.X + 1; x < rect.X+rect.Width-1; x++ {
				if cell := buf.CellAt(x, y); cell != nil && cell.Content == ch {
					return t.FromANSI(cell.Style.Fg), true
				}
			}
		}
		return t.Color{}, false
	}

	fg0, found := findTextCell(buf0, cardEntry.Bounds, "N")
	require.True(tt, found, "must find new comment text cell")
	require.Equal(tt, theme.Surface.Hex(), fg0.Hex(), "frame 0 content must start fully blended into Surface (zero flicker)")

	// Advance halfway through fade-in (180ms): content must be partially visible
	// AND border & sidebar must show Prism Horizon Ripple tinting.
	arrival.anim.Advance(180 * time.Millisecond)
	bufMid, _ := renderAsideBuffer(a, 120, 36)
	fgMid, found := findTextCell(bufMid, cardEntry.Bounds, "N")
	require.True(tt, found)
	require.Greater(tt, arrivalColorDist(fgMid, theme.Surface), 20.0, "content must fade in away from Surface")
	require.Greater(tt, arrivalColorDist(fgMid, theme.Text), 10.0, "content must still be mid-fade at 180ms")

	// Verify sidebar list item has a glowing non-Background gradient tint mid-ripple.
	navHasGlow := false
	for x := navEntry.Bounds.X; x < navEntry.Bounds.X+navEntry.Bounds.Width; x++ {
		if cell := bufMid.CellAt(x, navEntry.Bounds.Y); cell != nil {
			if arrivalColorDist(t.FromANSI(cell.Style.Bg), theme.Background) > 12.0 {
				navHasGlow = true
				break
			}
		}
	}
	require.True(tt, navHasGlow, "sidebar item must display Prism Horizon Ripple gradient background")

	// Verify comment box interior background stays calm Surface (border-only effect).
	for y := cardEntry.Bounds.Y + 1; y < cardEntry.Bounds.Y+cardEntry.Bounds.Height-1; y++ {
		for x := cardEntry.Bounds.X + 1; x < cardEntry.Bounds.X+cardEntry.Bounds.Width-1; x++ {
			cell := bufMid.CellAt(x, y)
			require.NotNil(tt, cell)
			require.Equal(tt, theme.Surface.Hex(), t.FromANSI(cell.Style.Bg).Hex(), "comment box interior background must stay calm Surface")
		}
	}

	// Verify comment box border glows away from resting border mid-ripple.
	restingBorder := commentAnchorColor(theme, false)
	borderHasGlow := false
	for x := cardEntry.Bounds.X; x < cardEntry.Bounds.X+cardEntry.Bounds.Width; x++ {
		cell := bufMid.CellAt(x, cardEntry.Bounds.Y+cardEntry.Bounds.Height-1)
		if cell != nil && arrivalColorDist(t.FromANSI(cell.Style.Fg), restingBorder) > 15.0 {
			borderHasGlow = true
			break
		}
	}
	require.True(tt, borderHasGlow, "comment box border must display Prism Horizon Ripple highlight")

	// Advance past fade-in completion (total 500ms): veil unmounts, ripple continues.
	arrival.anim.Advance(320 * time.Millisecond)
	require.True(tt, arrival.fadeDone, "fade veil must mark done once fade-in completes")
	bufFaded, _ := renderAsideBuffer(a, 120, 36)
	fgFaded, found := findTextCell(bufFaded, cardEntry.Bounds, "N")
	require.True(tt, found)
	require.Equal(tt, theme.Text.Hex(), fgFaded.Hex(), "content must reach full theme.Text contrast after fade-in")

	// Advance to full completion (total 1800ms): animation cleans up cleanly.
	arrival.anim.Advance(1350 * time.Millisecond)
	require.Nil(tt, a.arrivalFor(newID), "arrival entry must clean up on completion")
}

func TestCommentArrivalReplyFadesOnlyNewMessage(tt *testing.T) {
	previous := t.CurrentThemeName()
	tt.Cleanup(func() { t.SetTheme(previous) })
	t.SetTheme(themeLantern)
	theme, ok := t.GetTheme(themeLantern)
	require.True(tt, ok)

	a := navigatorFixture(tt, 1)
	r, err := a.store.Update(a.review.ID, nil, func(r *Review) error {
		r.Threads[0].Messages[0].Body = "Original message stays solid."
		return nil
	})
	require.NoError(tt, err)
	a.apply(r)
	a.mode.Set(DiffLayoutSideBySide)
	a.renderActive(false)
	tid := a.review.Threads[0].ID

	r2, err := a.store.Reply(a.review.ID, tid, "review-agent", "Zooming in on the reply.")
	require.NoError(tt, err)
	a.receiveReview(r2)

	arrival := a.arrivalFor(tid)
	require.NotNil(tt, arrival)
	require.Equal(tt, 1, arrival.firstNewMessage, "reply must only fade starting at the new message index")

	// At frame 0, original message 'O' stays at full theme.Text while new reply 'Z' starts veiled at Surface.
	buf0, renderer0 := renderAsideBuffer(a, 120, 36)
	cardEntry := renderer0.WidgetByID("anchor-" + tid)
	require.NotNil(tt, cardEntry)

	var origFg, replyFg t.Color
	for y := cardEntry.Bounds.Y + 1; y < cardEntry.Bounds.Y+cardEntry.Bounds.Height-1; y++ {
		for x := cardEntry.Bounds.X + 1; x < cardEntry.Bounds.X+cardEntry.Bounds.Width-1; x++ {
			cell := buf0.CellAt(x, y)
			if cell == nil {
				continue
			}
			if cell.Content == "O" && !origFg.IsSet() {
				origFg = t.FromANSI(cell.Style.Fg)
			}
			if cell.Content == "Z" && !replyFg.IsSet() {
				replyFg = t.FromANSI(cell.Style.Fg)
			}
		}
	}
	require.Equal(tt, theme.Text.Hex(), origFg.Hex(), "existing message must stay solid when a reply arrives")
	require.Equal(tt, theme.Surface.Hex(), replyFg.Hex(), "new reply must fade in from Surface without flicker")
}

func TestCommentArrivalProvidersReturnRestingAtBoundariesAcrossThemes(tt *testing.T) {
	themeNames := make([]string, 0, len(asideThemes)+1)
	for _, theme := range asideThemes {
		themeNames = append(themeNames, theme.Name)
	}
	if light := t.LightThemeNames(); len(light) > 0 {
		themeNames = append(themeNames, light[0])
	}
	for _, name := range themeNames {
		theme, ok := t.GetTheme(name)
		require.True(tt, ok, name)
		restingBorder := commentAnchorColor(theme, false)
		arrival := &threadArrival{
			anim: t.NewAnimation(t.AnimationConfig[float64]{From: 0, To: 1, Duration: commentArrivalDuration}),
		}
		arrival.anim.Start()
		bp := prismBorderProvider{arrival: arrival, theme: theme, resting: restingBorder}
		np := prismNavBgProvider{arrival: arrival, theme: theme, base: theme.Background}

		// At p=0, border and nav start smoothly at resting colors.
		require.Equal(tt, restingBorder.Hex(), bp.ColorAt(70, 10, 10, 0).Hex(), name)
		require.Equal(tt, theme.Background.Hex(), np.ColorAt(30, 2, 5, 0).Hex(), name)

		// At mid-animation, both visibly deviate from resting colors.
		arrival.anim.Advance(450 * time.Millisecond)
		require.NotEqual(tt, restingBorder.Hex(), bp.ColorAt(70, 10, 14, 0).Hex(), name)
		require.NotEqual(tt, theme.Background.Hex(), np.ColorAt(30, 2, 8, 0).Hex(), name)

		// At completion, both return identically to resting colors.
		arrival.anim.Advance(commentArrivalDuration)
		require.Equal(tt, restingBorder.Hex(), bp.ColorAt(70, 10, 14, 0).Hex(), name)
		require.Equal(tt, theme.Background.Hex(), np.ColorAt(30, 2, 8, 0).Hex(), name)
	}
}

func TestCommentArrivalRetainedRendererMultiFrameMonotonicFadeIn(tt *testing.T) {
	previous := t.CurrentThemeName()
	tt.Cleanup(func() { t.SetTheme(previous) })
	t.SetTheme(themeLantern)
	theme, ok := t.GetTheme(themeLantern)
	require.True(tt, ok)

	a := navigatorFixture(tt, 1)
	a.mode.Set(DiffLayoutSideBySide)
	a.renderActive(false)
	a.focusComment(a.review.Threads[0].ID)
	a.reviewSplit.SetPosition(.40)

	// One persistent retained renderer, just like a live Terma app session.
	buf := uv.NewBuffer(120, 36)
	focusManager := t.NewFocusManager()
	focusManager.SetRootWidget(a)
	focusedSignal := t.NewAnySignal[t.Focusable](nil)
	hoveredSignal := t.NewAnySignal[t.Widget](nil)
	renderer := t.NewRenderer(buf, 120, 36, focusManager, focusedSignal, hoveredSignal)
	focusables := renderer.Render(a)
	focusManager.SetFocusables(focusables)
	focusedSignal.Set(focusManager.Focused())
	renderer.Render(a)

	// Deliver a new incoming comment while the retained renderer is live.
	newInput := annotation(a.review, "retained-arrival")
	newInput.Kind = "explanation"
	newInput.Body = "Monotonic retained fade check."
	r2, err := a.store.Publish(a.review.ID, "review-agent", []AnnotationInput{newInput}, true)
	require.NoError(tt, err)
	a.receiveReview(r2)

	newID := r2.Threads[len(r2.Threads)-1].ID
	arrival := a.arrivalFor(newID)
	require.NotNil(tt, arrival)

	// Frame 0 on retained renderer: veiled cleanly at Surface.
	renderer.Render(a)
	cardEntry := renderer.WidgetByID("anchor-" + newID)
	require.NotNil(tt, cardEntry)
	navEntry := renderer.WidgetByID("review-entry-" + newID)
	require.NotNil(tt, navEntry)

	findM := func() t.Color {
		for y := cardEntry.Bounds.Y + 1; y < cardEntry.Bounds.Y+cardEntry.Bounds.Height-1; y++ {
			for x := cardEntry.Bounds.X + 1; x < cardEntry.Bounds.X+cardEntry.Bounds.Width-1; x++ {
				if cell := buf.CellAt(x, y); cell != nil && cell.Content == "M" {
					return t.FromANSI(cell.Style.Fg)
				}
			}
		}
		tt.Fatalf("could not find 'M' in comment card")
		return t.Color{}
	}

	d0 := arrivalColorDist(findM(), theme.Surface)
	require.Zero(tt, d0, "frame 0 must start fully veiled at Surface")

	// Advance through 25 retained partial-repaint ticks (400ms total): contrast
	// against Surface must grow monotonically (no double-blending, no flicker).
	prevDist := d0
	for frame := 1; frame <= 25; frame++ {
		arrival.anim.Advance(16 * time.Millisecond)
		renderer.Render(a)
		dist := arrivalColorDist(findM(), theme.Surface)
		require.GreaterOrEqual(tt, dist, prevDist-0.5, "frame %d must not flicker darker", frame)
		prevDist = dist
	}
	require.Greater(tt, prevDist, 100.0, "text must reach near-full brightness by 400ms")

	// Finish fade-in + ripple cleanly.
	arrival.anim.Advance(200 * time.Millisecond)
	renderer.Render(a)
	require.True(tt, arrival.fadeDone)
	require.Equal(tt, theme.Text.Hex(), findM().Hex())

	arrival.anim.Advance(1400 * time.Millisecond)
	renderer.Render(a)
	require.Nil(tt, a.arrivalFor(newID))
}
