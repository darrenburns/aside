package app

import (
	"math"
	"time"

	"github.com/charmbracelet/x/ansi"
	t "github.com/darrenburns/terma"
)

const (
	submitFeedbackDuration        = 3650 * time.Millisecond
	submitFeedbackReducedDuration = 2800 * time.Millisecond
)

// submitFeedback tracks the active inline submit confirmation and Signal Dispatch
// effect that replaces the submit CTA pill in the footer (eliminating the submit toast).
type submitFeedback struct {
	seq      uint64
	message  string
	shortMsg string
	warning  bool
	reduced  bool
	duration time.Duration
	anim     *t.Animation[float64]
}

func (fb *submitFeedback) active() bool {
	if fb == nil || fb.anim == nil {
		return false
	}
	return !fb.anim.IsComplete()
}

// elapsedSeconds subscribes the painting widget to the animation signal
// (repaint-only) and returns elapsed time in seconds. Under reduced motion it
// does not subscribe and returns a calm mid-hold timestamp so no animation
// frames repaint.
func (fb *submitFeedback) elapsedSeconds() float64 {
	if fb == nil {
		return 0
	}
	if fb.reduced {
		return 1.5
	}
	if fb.anim == nil || fb.anim.IsComplete() {
		return fb.duration.Seconds()
	}
	return fb.anim.Value().Get() * fb.duration.Seconds()
}

func (a *Aside) activeSubmitFeedback() *submitFeedback {
	if a.workspace == nil || a.submit == nil || !a.submit.active() {
		return nil
	}
	return a.submit
}

func (a *Aside) clearSubmitFeedback() {
	if a.workspace == nil {
		return
	}
	a.lastSubmit = 0
	a.delivery = nil
	if a.submit == nil {
		return
	}
	if a.submit.anim != nil && a.submit.anim.IsRunning() {
		a.submit.anim.Stop()
	}
	a.submit = nil
}

func (a *Aside) startSubmitFeedback(msg, shortMsg string, warning bool) uint64 {
	if a.workspace == nil {
		return 0
	}
	a.clearSubmitFeedback()
	a.submitSeq++
	seq := a.submitSeq
	a.lastSubmit = seq
	w := a.workspace
	dur := submitFeedbackDuration
	if a.reducedMotion {
		dur = submitFeedbackReducedDuration
	}
	fb := &submitFeedback{
		seq:      seq,
		message:  msg,
		shortMsg: shortMsg,
		warning:  warning,
		reduced:  a.reducedMotion,
		duration: dur,
	}
	fb.anim = t.NewAnimation(t.AnimationConfig[float64]{
		From:     0,
		To:       1,
		Duration: dur,
		Easing:   t.EaseLinear,
		OnComplete: func() {
			if w.submit != fb {
				return
			}
			w.submit = nil
			if a.workspace == w {
				a.bump()
			}
		},
	})
	w.submit = fb
	fb.anim.Start()
	a.bump()
	return seq
}

func (a *Aside) updateSubmitFeedback(w *workspace, seq uint64, msg, shortMsg string, warning bool) {
	if w == nil || w.submit == nil || w.submit.seq != seq {
		return
	}
	if w.submit.message == msg && w.submit.shortMsg == shortMsg && w.submit.warning == warning {
		return
	}
	w.submit.message = msg
	w.submit.shortMsg = shortMsg
	w.submit.warning = warning
	if a.workspace == w {
		a.bump()
	}
}

// --- Inline confirmation pill widget (Signal Dispatch) ---

var dispatchBraille = [...]string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧"}

type submitFeedbackPill struct {
	t.Text
	fb     *submitFeedback
	theme  t.ThemeData
	narrow bool
}

func newSubmitFeedbackPill(a *Aside, fb *submitFeedback, theme t.ThemeData, narrow bool) submitFeedbackPill {
	msg := fb.displayMessage(narrow)
	w := max(8, ansi.StringWidth("▎"+fb.iconChar()+" "+msg+" "))
	return submitFeedbackPill{
		Text: t.Text{
			ID: "aside-submit-cta",
			Style: t.Style{
				Width:   t.Cells(w),
				Height:  t.Cells(1),
				Pointer: t.PointerPointer,
			},
			Click: func(t.MouseEvent) {
				a.clearSubmitFeedback()
				a.bump()
			},
		},
		fb:     fb,
		theme:  theme,
		narrow: narrow,
	}
}

func (fb *submitFeedback) displayMessage(narrow bool) string {
	if narrow && fb.shortMsg != "" {
		return fb.shortMsg
	}
	if fb.message != "" {
		return fb.message
	}
	return "Submitted"
}

func (fb *submitFeedback) iconChar() string {
	if fb.warning {
		return "!"
	}
	return "✓"
}

func (p submitFeedbackPill) Build(t.BuildContext) t.Widget { return p }

func (p submitFeedbackPill) Render(ctx *t.RenderContext) {
	if ctx.Width <= 0 || ctx.Height <= 0 || p.fb == nil {
		return
	}
	sec := p.fb.elapsedSeconds()
	dur := p.fb.duration.Seconds()
	if dur <= 0 {
		dur = submitFeedbackDuration.Seconds()
	}
	msg := p.fb.displayMessage(p.narrow)
	w := ctx.Width
	theme := p.theme

	accent := theme.Success
	bgBase := theme.SuccessBg
	fgText := theme.SuccessText
	if p.fb.warning {
		accent = theme.Warning
		bgBase = theme.WarningBg
		fgText = theme.WarningText
	}
	fade := exitFadeFactor(sec, dur, 0.55)

	cells := stringToCells("▎"+p.fb.iconChar()+" "+msg+" ", w, false)

	// Braille teleprinter decode: 0.75s eased left-to-right sweep at 16Hz cycle
	// (50% slower than the initial 0.50s / 24Hz prototype for legible lock-in).
	decodeDur := 0.75
	scanCol := 1.0 + easeOutCubic(clamp01(sec/decodeDur))*float64(max(1, w))
	tick := int(sec * 16)

	// Subtle resting breath on the checkmark after lock-in.
	breath := 0.5 + 0.5*math.Sin((sec-decodeDur)*4.0)

	for x := 0; x < w; x++ {
		u := float64(x) / float64(max(1, w-1))
		baseBg := theme.Surface3.Blend(bgBase, 0.72).Blend(theme.Secondary, 0.08*u)
		bg := baseBg
		ch := cells[x]
		fg := fgText
		bold := true

		if x == 0 {
			// Crisp left accent bar transitions Secondary -> Success (or Warning).
			barT := smoothstep(0.0, 0.45, sec)
			fg = theme.Secondary.Blend(accent, barT)
			if sec < 0.30 {
				fg = fg.Blend(theme.Text, (1-sec/0.30)*0.55)
			}
		} else if sec < decodeDur+0.24 {
			dist := float64(x) - scanCol
			spot := gaussianBell(dist, 2.2) * (1 - smoothstep(decodeDur*0.80, decodeDur+0.22, sec))
			spotColor := theme.Secondary.Blend(accent, clamp01(sec/decodeDur))
			spotStrength := 0.42
			if theme.IsLight {
				spotStrength = 0.24
			}
			bg = bg.Blend(spotColor, spot*spotStrength)

			switch {
			case dist > 1.2 && sec < decodeDur:
				if ch != " " {
					ch = dispatchBraille[(x*3+tick)%len(dispatchBraille)]
					fg = theme.TextMuted.Blend(theme.Secondary, 0.45)
					bold = false
				}
			case dist >= -0.6 && dist <= 1.2 && sec < decodeDur:
				if dist > 0.25 {
					ch = "▸"
				}
				fg = theme.Text
				if theme.IsLight {
					fg = theme.Primary
				}
			default:
				lockAge := clamp01((-dist) / 5.5)
				if x == 1 {
					fg = accent.Blend(theme.Text, (1-lockAge)*0.65)
				} else {
					fg = fgText.Blend(theme.Text, (1-lockAge)*0.70)
				}
			}
		} else if x == 1 {
			fg = accent
			if !theme.IsLight {
				fg = fg.Blend(theme.Text, 0.12+0.22*breath)
			}
		}

		// Clean right-to-left wipe curtain on exit.
		if fade > 0 {
			localFade := clamp01(fade*1.35 - (1-u)*0.35)
			bg = bg.Blend(theme.Surface2, localFade)
			fg = fg.Blend(theme.Surface2, localFade)
		}

		ctx.DrawStyledText(x, 0, ch, t.Style{
			ForegroundColor: fg,
			BackgroundColor: bg,
			Bold:            bold,
		})
	}
}

// paintSubmitFooterBg paints the Signal Dispatch telemetry carrier packet racing
// right-to-left across the footer hints bar underneath the hints.
func paintSubmitFooterBg(ctx *t.RenderContext, theme t.ThemeData, fb *submitFeedback) {
	if fb == nil || fb.reduced || !fb.active() || ctx.Width <= 0 {
		return
	}
	sec := fb.elapsedSeconds()
	if sec < 0.08 || sec >= 1.12 {
		return
	}
	q := (sec - 0.08) / 1.04
	head := float64(ctx.Width+2) - easeOutCubic(q)*float64(ctx.Width+14)
	env := smoothstep(0, 0.08, q) * (1 - smoothstep(0.76, 1.0, q))
	accent := theme.Success
	if fb.warning {
		accent = theme.Warning
	}
	maxStrength := 0.44
	if theme.IsLight {
		maxStrength = 0.24
	}
	for x := 0; x < ctx.Width; x++ {
		dx := float64(x) - head
		var intensity float64
		if dx >= 0 {
			intensity = math.Exp(-dx/7.0) * env
		} else {
			intensity = gaussianBell(dx, 1.3) * env
		}
		if intensity < 0.02 {
			continue
		}
		tint := theme.Secondary.Blend(accent, clamp01(dx/12.0))
		if dx >= -1.0 && dx <= 1.5 {
			tint = tint.Blend(theme.Text, 0.25)
		}
		ctx.FillRect(x, 0, 1, 1, theme.Surface2.Blend(tint, intensity*maxStrength))
	}
}

// --- Math & cell helpers ---

func exitFadeFactor(sec, dur, fadeDur float64) float64 {
	if fadeDur <= 0 || sec <= dur-fadeDur {
		return 0
	}
	u := clamp01((sec - (dur - fadeDur)) / fadeDur)
	return u * u
}

func clamp01(x float64) float64 {
	if x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}

func smoothstep(lo, hi, x float64) float64 {
	if hi <= lo {
		if x >= hi {
			return 1
		}
		return 0
	}
	u := clamp01((x - lo) / (hi - lo))
	return u * u * (3 - 2*u)
}

func easeOutCubic(x float64) float64 {
	u := 1 - clamp01(x)
	return 1 - u*u*u
}

func gaussianBell(d, sigma float64) float64 {
	if sigma <= 0 {
		return 0
	}
	return math.Exp(-(d * d) / (2 * sigma * sigma))
}

func stringToCells(s string, width int, rightAlign bool) []string {
	cells := make([]string, width)
	for i := range cells {
		cells[i] = " "
	}
	var glyphs []string
	for rest := s; len(rest) > 0; {
		g, gw := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		if g == "" {
			break
		}
		rest = rest[len(g):]
		if gw <= 0 {
			continue
		}
		glyphs = append(glyphs, g)
		for k := 1; k < gw; k++ {
			glyphs = append(glyphs, " ")
		}
	}
	if len(glyphs) > width {
		glyphs = glyphs[:width]
	}
	offset := 0
	if rightAlign && len(glyphs) < width {
		offset = width - len(glyphs)
	}
	for i, g := range glyphs {
		cells[offset+i] = g
	}
	return cells
}
