package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	t "github.com/darrenburns/terma"
	uv "github.com/darrenburns/ultraviolet"
)

type overscrollEdge int

const (
	overscrollNone   overscrollEdge = iota
	overscrollTop                   // Overscrolling up at the top of a file -> previous file.
	overscrollBottom                // Overscrolling down at the bottom of a file -> next file.
)

const (
	overscrollTopID    = "aside-overscroll-top"
	overscrollBottomID = "aside-overscroll-bottom"

	// Number of wheel ticks beyond a file boundary to trigger the switch.
	overscrollSteps = 30

	// Smoothly glide each tick's progress, hold briefly so discrete mouse-wheel
	// clicks chain cleanly, then retract back into the center when idle.
	overscrollAdvanceDuration  = 85 * time.Millisecond
	overscrollHoldDuration     = 340 * time.Millisecond
	overscrollRetractDuration  = 220 * time.Millisecond
	overscrollCooldownDuration = 400 * time.Millisecond

	// Fraction of the post-switch cooldown during which residual same-direction
	// flick momentum is absorbed so the newly opened file stays cleanly framed
	// at its top or bottom line.
	overscrollSettleFraction = 0.55

	overscrollBannerHeight = 2
)

type overscrollTarget struct {
	Path  string
	Index int // 0-based index in a.paths
	Total int
}

// fileOverscroll manages edge-overscroll accumulation, animated progress,
// idle retraction, and post-switch inertia cooldown for one-handed mouse reading.
type fileOverscroll struct {
	edge     t.Signal[overscrollEdge]
	progress t.Signal[float64]
	target   t.AnySignal[overscrollTarget]

	steps       int
	display     float64
	retracting  bool
	advanceAnim *t.Animation[float64]
	retractAnim *t.Animation[float64]

	cooldownAnim *t.Animation[float64]
	cooldownDir  int // -1 up, +1 down
}

func newFileOverscroll() *fileOverscroll {
	return &fileOverscroll{
		edge:     t.NewSignal(overscrollNone),
		progress: t.NewSignal(0.0),
		target:   t.NewAnySignal(overscrollTarget{}),
	}
}

func (o *fileOverscroll) activeEdge() overscrollEdge {
	if o == nil {
		return overscrollNone
	}
	return o.edge.Peek()
}

func (o *fileOverscroll) activeTarget() overscrollTarget {
	if o == nil {
		return overscrollTarget{}
	}
	return o.target.Peek()
}

func (o *fileOverscroll) step(edge overscrollEdge, target overscrollTarget) bool {
	if o == nil || edge == overscrollNone || target.Path == "" {
		return false
	}
	if o.edge.Peek() != edge {
		o.stopProgressAnims()
		o.steps = 0
		o.display = 0
		o.retracting = false
		o.target.Set(target)
		o.edge.Set(edge)
	} else {
		o.target.Set(target)
		if o.retracting {
			// Resume smoothly from wherever the retracting bar currently is.
			o.steps = int(math.Floor(o.display * float64(overscrollSteps)))
			o.retracting = false
		}
	}
	o.stopProgressAnims()
	o.steps++
	if o.steps >= overscrollSteps {
		o.clear()
		return true
	}

	goal := float64(o.steps) / float64(overscrollSteps)
	// Give immediate tactile response on the wheel frame, then glide to the goal.
	start := o.display + (goal-o.display)*0.35
	o.display = start
	o.progress.Set(start)

	var anim *t.Animation[float64]
	anim = t.NewAnimation(t.AnimationConfig[float64]{
		From:     start,
		To:       goal,
		Duration: overscrollAdvanceDuration,
		Easing:   t.EaseOutCubic,
		OnUpdate: func(v float64) {
			if o.advanceAnim != anim {
				return
			}
			o.display = v
			o.progress.Set(v)
		},
		OnComplete: func() {
			if o.advanceAnim != anim {
				return
			}
			o.advanceAnim = nil
			o.display = goal
			o.progress.Set(goal)
			o.startRetract()
		},
	})
	o.advanceAnim = anim
	anim.Start()
	return false
}

func (o *fileOverscroll) startRetract() {
	if o == nil {
		return
	}
	if o.retractAnim != nil {
		o.retractAnim.Stop()
		o.retractAnim = nil
	}
	if o.edge.Peek() == overscrollNone || o.display <= 0 {
		o.clear()
		return
	}
	from := o.display
	var anim *t.Animation[float64]
	anim = t.NewAnimation(t.AnimationConfig[float64]{
		From:     from,
		To:       0,
		Delay:    overscrollHoldDuration,
		Duration: overscrollRetractDuration,
		Easing:   t.EaseInOutQuad,
		OnUpdate: func(v float64) {
			if o.retractAnim != anim {
				return
			}
			o.retracting = true
			o.display = v
			o.progress.Set(v)
		},
		OnComplete: func() {
			if o.retractAnim != anim {
				return
			}
			o.retractAnim = nil
			o.clear()
		},
	})
	o.retractAnim = anim
	anim.Start()
}

func (o *fileOverscroll) stopProgressAnims() {
	if o.advanceAnim != nil {
		anim := o.advanceAnim
		o.advanceAnim = nil
		anim.Stop()
	}
	if o.retractAnim != nil {
		anim := o.retractAnim
		o.retractAnim = nil
		anim.Stop()
	}
}

func (o *fileOverscroll) clear() {
	if o == nil {
		return
	}
	o.stopProgressAnims()
	o.steps = 0
	o.display = 0
	o.retracting = false
	o.progress.Set(0)
	if o.edge.Peek() != overscrollNone {
		o.edge.Set(overscrollNone)
	}
}

func (o *fileOverscroll) startCooldown(dir int) {
	if o == nil {
		return
	}
	o.stopCooldown()
	o.cooldownDir = dir
	var anim *t.Animation[float64]
	anim = t.NewAnimation(t.AnimationConfig[float64]{
		From:     0,
		To:       1,
		Duration: overscrollCooldownDuration,
		Easing:   t.EaseLinear,
		OnComplete: func() {
			if o.cooldownAnim == anim {
				o.cooldownAnim = nil
				o.cooldownDir = 0
			}
		},
	})
	o.cooldownAnim = anim
	anim.Start()
}

func (o *fileOverscroll) stopCooldown() {
	if o == nil {
		return
	}
	if o.cooldownAnim != nil {
		anim := o.cooldownAnim
		o.cooldownAnim = nil
		anim.Stop()
	}
	o.cooldownDir = 0
}

func (o *fileOverscroll) inCooldown() bool {
	return o != nil && o.cooldownAnim != nil && o.cooldownAnim.IsRunning()
}

func (o *fileOverscroll) inSettle(dir int) bool {
	return o.inCooldown() && o.cooldownDir == dir && o.cooldownAnim.Progress() < overscrollSettleFraction
}

func (o *fileOverscroll) resetAll() {
	if o == nil {
		return
	}
	o.clear()
	o.stopCooldown()
}

func (a *Aside) resetOverscroll() {
	if a.overscroll != nil {
		a.overscroll.resetAll()
	}
}

func (a *Aside) clearOverscroll() {
	if a.overscroll != nil {
		a.overscroll.clear()
	}
}

func (a *Aside) canOverscroll() bool {
	if a.overscroll == nil || a.standby() || a.showingOverview() {
		return false
	}
	if a.editing.Peek() || a.palette.Visible.Peek() || a.switcher.Visible.Peek() {
		return false
	}
	for _, section := range a.sections {
		if section.Code != nil && (section.Code.SelectionDragging() || section.Code.SideDividerDragging()) {
			return false
		}
	}
	return len(a.paths) > 1
}

// adjacentFile returns the next (+1) or previous (-1) file in sidebar order,
// stopping at the first and last files without wrapping around.
func (a *Aside) adjacentFile(delta int) (overscrollTarget, bool) {
	if delta == 0 || a.active == "" || len(a.paths) < 2 {
		return overscrollTarget{}, false
	}
	for i, p := range a.paths {
		if p != a.active {
			continue
		}
		next := i + delta
		if next < 0 || next >= len(a.paths) {
			return overscrollTarget{}, false
		}
		return overscrollTarget{Path: a.paths[next], Index: next, Total: len(a.paths)}, true
	}
	return overscrollTarget{}, false
}

func (a *Aside) viewerCanScrollIn(dir int) bool {
	if a.scroll == nil {
		return false
	}
	if dir < 0 {
		return a.scroll.GetOffset() > 0
	}
	if dir > 0 {
		return !a.scroll.IsAtBottom()
	}
	return false
}

func wheelDirection(button uv.MouseButton) (dir int, edge overscrollEdge, ok bool) {
	switch button {
	case uv.MouseWheelUp:
		return -1, overscrollTop, true
	case uv.MouseWheelDown:
		return 1, overscrollBottom, true
	default:
		return 0, overscrollNone, false
	}
}

// handleViewerScrollableWheel runs on the viewer's Scrollable before normal
// vertical scrolling. It absorbs residual post-switch momentum and clears an
// active overscroll indicator immediately when the user scrolls back into the file.
func (a *Aside) handleViewerScrollableWheel(event t.MouseEvent) bool {
	dir, edge, ok := wheelDirection(event.Button)
	if !ok {
		return false
	}
	if !a.canOverscroll() {
		a.clearOverscroll()
		return false
	}
	if a.overscroll.inSettle(dir) {
		return true
	}
	if active := a.overscroll.activeEdge(); active != overscrollNone && active != edge {
		a.clearOverscroll()
		// On a scrollable file let the reverse wheel scroll back into the file
		// immediately; on a short unscrollable file consume this tick so the
		// reverse cancels the indicator instead of flipping straight to the
		// opposite edge.
		return !a.viewerCanScrollIn(dir)
	}
	return false
}

// handleViewerOverscrollWheel runs on the viewer Stack after Scrollable declines
// a wheel event (at the top/bottom of a file, on a short file, or over the
// spacer / overscroll banner itself).
func (a *Aside) handleViewerOverscrollWheel(event t.MouseEvent) bool {
	dir, edge, ok := wheelDirection(event.Button)
	if !ok {
		return false
	}
	if !a.canOverscroll() {
		a.clearOverscroll()
		return false
	}
	if a.overscroll.inCooldown() {
		if a.overscroll.inSettle(dir) {
			return true
		}
		if a.viewerCanScrollIn(dir) {
			a.scrollViewerOneLine(dir)
			return true
		}
		return true
	}
	if active := a.overscroll.activeEdge(); active != overscrollNone && active != edge {
		a.clearOverscroll()
		if a.viewerCanScrollIn(dir) {
			a.scrollViewerOneLine(dir)
		}
		return true
	}
	// If the pointer is hovering over the banner itself on a scrollable file that
	// is no longer at its boundary, scroll the file instead of overscrolling.
	if a.viewerCanScrollIn(dir) {
		a.clearOverscroll()
		a.scrollViewerOneLine(dir)
		return true
	}
	target, hasTarget := a.adjacentFile(dir)
	if !hasTarget {
		return false
	}
	if a.overscroll.step(edge, target) {
		a.selectFileFromOverscroll(target.Path, dir < 0)
		a.overscroll.startCooldown(dir)
	}
	return true
}

func (a *Aside) scrollViewerOneLine(dir int) {
	if a.scroll == nil {
		return
	}
	if dir < 0 {
		a.scroll.ScrollUp(1)
	} else if dir > 0 {
		a.scroll.ScrollDown(1)
	}
}

// commitOverscroll jumps immediately to the currently shown overscroll target
// (for example, when clicking the indicator banner).
func (a *Aside) commitOverscroll() {
	if !a.canOverscroll() {
		a.clearOverscroll()
		return
	}
	edge := a.overscroll.activeEdge()
	target := a.overscroll.activeTarget()
	if edge == overscrollNone || target.Path == "" {
		return
	}
	dir := 1
	if edge == overscrollTop {
		dir = -1
	}
	a.clearOverscroll()
	a.selectFileFromOverscroll(target.Path, dir < 0)
	a.overscroll.startCooldown(dir)
}

// selectFileFromOverscroll opens path from an overscroll boundary transition.
// Moving forward (overscrolling down) lands at the top of the next file;
// moving backward (overscrolling up) lands at the bottom of the previous file
// once layout measures its height.
func (a *Aside) selectFileFromOverscroll(path string, landAtBottom bool) {
	if path == "" || path == a.active {
		return
	}
	if !a.stashComposer(func() { a.selectFileFromOverscroll(path, landAtBottom) }) {
		if p, ok := a.treePaths[a.active]; ok {
			a.tree.CursorPath.Set(p)
		}
		return
	}
	a.rememberPosition()
	a.active = path
	a.activeDir = ""
	a.activeThread = ""
	a.cursor = nil
	a.pendingScroll = ""
	a.pendingAnchorScroll = nil
	a.pendingScrollToBottom = landAtBottom
	if p, ok := a.treePaths[path]; ok {
		a.tree.CursorPath.Set(p)
	}
	a.renderActive(false)
	a.bump()
}

// overscrollSlot mounts the overscroll indicator only while its edge is active,
// keeping the stack hit-test layer empty during normal reading.
type overscrollSlot struct {
	app  *Aside
	edge overscrollEdge
}

func (s overscrollSlot) Build(ctx t.BuildContext) t.Widget {
	if s.app.overscroll == nil || s.app.overscroll.edge.Get() != s.edge {
		return t.EmptyWidget{}
	}
	id := overscrollBottomID
	if s.edge == overscrollTop {
		id = overscrollTopID
	}
	return t.Column{
		Style: t.Style{Width: t.Flex(1), Height: t.Cells(overscrollBannerHeight)},
		Children: []t.Widget{
			overscrollIndicator{
				id:    id,
				app:   s.app,
				edge:  s.edge,
				theme: ctx.Theme(),
			},
		},
	}
}

type overscrollIndicator struct {
	id    string
	app   *Aside
	edge  overscrollEdge
	theme t.ThemeData
}

func (w overscrollIndicator) WidgetID() string              { return w.id }
func (w overscrollIndicator) Build(t.BuildContext) t.Widget { return w }
func (w overscrollIndicator) GetStyle() t.Style {
	return t.Style{
		Width:   t.Flex(1),
		Height:  t.Cells(overscrollBannerHeight),
		Pointer: t.PointerPointer,
	}
}
func (w overscrollIndicator) GetContentDimensions() (t.Dimension, t.Dimension) {
	return t.Flex(1), t.Cells(overscrollBannerHeight)
}
func (w overscrollIndicator) OnClick(t.MouseEvent) {
	w.app.commitOverscroll()
}

func overscrollGradient(theme t.ThemeData, progress float64) t.Gradient {
	outer := theme.Accent
	if !outer.IsSet() || outer == theme.Primary {
		outer = theme.Secondary
	}
	if !outer.IsSet() {
		outer = theme.Primary
	}
	// Core brightens gently as the bar nears full width.
	core := theme.Primary.Blend(theme.Text, 0.22*clampFloat(progress, 0, 1))
	return t.NewGradient(core, theme.Primary, outer)
}

func (w overscrollIndicator) Render(ctx *t.RenderContext) {
	if ctx.Width <= 0 || ctx.Height <= 0 || w.app.overscroll == nil {
		return
	}
	progress := clampFloat(w.app.overscroll.progress.Get(), 0, 1)
	target := w.app.overscroll.target.Get()
	if target.Path == "" {
		return
	}
	theme := w.theme
	// Smoothly fade the banner in/out near zero so retraction dissolves cleanly.
	fade := clampFloat(progress/0.12, 0, 1)

	tint := 0.08 + 0.08*progress
	if theme.IsLight {
		tint = 0.06 + 0.07*progress
	}
	elevated := theme.Surface.Blend(theme.Primary, tint)
	bannerBg := theme.Background.Blend(elevated, fade)

	// Row 0: centered filename and context.
	ctx.FillRect(0, 0, ctx.Width, 1, bannerBg)
	spans := w.labelSpans(target, ctx.Width)
	totalW := 0
	for _, sp := range spans {
		totalW += ansi.StringWidth(sp.Text)
	}
	x := max(1, (ctx.Width-totalW)/2)
	for _, sp := range spans {
		if x >= ctx.Width {
			break
		}
		fg := sp.Style.Foreground
		if !fg.IsSet() {
			fg = theme.Text
		}
		fg = bannerBg.Blend(fg, fade)
		text := sp.Text
		if avail := ctx.Width - x; ansi.StringWidth(text) > avail {
			text = ansi.Truncate(text, avail, "")
		}
		if text == "" {
			continue
		}
		ctx.DrawStyledText(x, 0, text, t.Style{
			ForegroundColor: fg,
			BackgroundColor: bannerBg,
			Bold:            sp.Style.Bold,
		})
		x += ansi.StringWidth(text)
	}

	if ctx.Height < 2 {
		return
	}

	// Row 1: center-outward symmetric gradient bar in the lower half of the row
	// (leaving the upper half as breathing space beneath the filename).
	trackBase := theme.Background.Blend(theme.Surface, 0.35)
	if theme.IsLight {
		trackBase = theme.Surface.Blend(theme.Border, 0.25)
	}
	trackColor := bannerBg.Blend(trackBase, fade)
	grad := overscrollGradient(theme, progress)

	halfW := float64(ctx.Width) / 2.0
	center := halfW
	halfFill := progress * halfW
	fillLeft := center - halfFill
	fillRight := center + halfFill

	for col := 0; col < ctx.Width; col++ {
		overlap := min(float64(col+1), fillRight) - max(float64(col), fillLeft)
		coverage := clampFloat(overlap, 0, 1)
		fg := trackColor
		if coverage > 0 && halfFill > 0 {
			cx := float64(col) + 0.5
			tipT := clampFloat(math.Abs(cx-center)/halfFill, 0, 1)
			barColor := grad.At(tipT)
			fg = trackColor.Blend(barColor, coverage*fade)
		}
		ctx.DrawStyledText(col, 1, "▄", t.Style{
			ForegroundColor: fg,
			BackgroundColor: bannerBg,
		})
	}
}

func (w overscrollIndicator) labelSpans(target overscrollTarget, width int) []t.Span {
	theme := w.theme
	arrow, word := "↓", "Next"
	if w.edge == overscrollTop {
		arrow, word = "↑", "Previous"
	}

	var prefix []t.Span
	prefix = append(prefix, t.StyledSpan(arrow, t.SpanStyle{Foreground: theme.Primary, Bold: true}))
	if width >= 34 {
		prefix = append(prefix,
			t.ColorSpan(" "+word+" ", theme.TextMuted),
			t.ColorSpan("· ", theme.TextDisabled),
		)
	} else {
		prefix = append(prefix, t.PlainSpan(" "))
	}

	var suffix []t.Span
	if w.app.isSeen(target.Path) && width >= 28 {
		suffix = append(suffix, t.ColorSpan(" ✓", theme.Success))
	}
	if file := w.app.files[target.Path]; file != nil && width >= 54 {
		if stats := changeStatSpans(file.Additions, file.Deletions, theme); len(stats) > 0 {
			suffix = append(suffix, t.PlainSpan("  "))
			suffix = append(suffix, stats...)
		}
	}
	if target.Total > 0 && width >= 26 {
		suffix = append(suffix, t.ColorSpan(fmt.Sprintf("  %d/%d", target.Index+1, target.Total), theme.TextMuted))
	}

	fixedW := 2 // Leave at least 1 cell breathing margin on left and right.
	for _, sp := range prefix {
		fixedW += ansi.StringWidth(sp.Text)
	}
	for _, sp := range suffix {
		fixedW += ansi.StringWidth(sp.Text)
	}
	pathBudget := max(4, width-fixedW)
	compacted := compactPathMiddle(singleLine(target.Path), pathBudget)

	spans := make([]t.Span, 0, len(prefix)+len(suffix)+2)
	spans = append(spans, prefix...)
	if sep := strings.LastIndex(compacted, "/"); sep >= 0 && sep < len(compacted)-1 {
		spans = append(spans,
			t.ColorSpan(compacted[:sep+1], theme.TextMuted),
			t.StyledSpan(compacted[sep+1:], t.SpanStyle{Foreground: theme.Text, Bold: true}),
		)
	} else {
		spans = append(spans, t.StyledSpan(compacted, t.SpanStyle{Foreground: theme.Text, Bold: true}))
	}
	spans = append(spans, suffix...)
	return spans
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
