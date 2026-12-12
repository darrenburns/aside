// Package motion provides one-shot, paint-only color effects for Terma.
// Start a clock in an event handler and share it across any number of providers.
// A nil clock paints the resting color, including gradients.
package motion

import (
	"math"
	"time"

	t "github.com/darrenburns/terma"
)

// Play starts a linear 0..1 clock on Terma's animation controller.
// Pass a nonpositive duration to disable motion.
func Play(duration time.Duration) *t.Animation[float64] {
	if duration <= 0 {
		return nil
	}
	a := t.NewAnimation(t.AnimationConfig[float64]{To: 1, Duration: duration})
	a.Start()
	return a
}

type pattern uint8

const (
	trace pattern = iota
	bloom
	gather
	tide
	prism
	prismWash
)

// Effect is an immutable Terma ColorProvider. Its zero value is unset.
type Effect struct {
	clock               *t.Animation[float64]
	base                t.ColorProvider
	kind                pattern
	tint, accent, crest t.Color
	light               bool
	strength, width     float64
}

func effect(kind pattern, clock *t.Animation[float64], base t.ColorProvider, tint t.Color) Effect {
	return Effect{kind: kind, clock: clock, base: base, tint: tint, strength: 1, width: 1}
}

// Trace sends two fine highlights along the top and bottom of a border.
func Trace(clock *t.Animation[float64], base t.ColorProvider, tint t.Color) Effect {
	return effect(trace, clock, base, tint)
}

// Bloom diffuses a pool of color from the upper right corner.
func Bloom(clock *t.Animation[float64], base t.ColorProvider, tint t.Color) Effect {
	return effect(bloom, clock, base, tint)
}

// Gather brings two highlights together in the middle of a label or row.
func Gather(clock *t.Animation[float64], base t.ColorProvider, tint t.Color) Effect {
	return effect(gather, clock, base, tint)
}

// Tide sweeps a soft leading edge across a surface, leaving a fading wake.
func Tide(clock *t.Animation[float64], base t.ColorProvider, tint t.Color) Effect {
	return effect(tide, clock, base, tint)
}

// WithStrength scales the entire effect from 0 (rest) to 1 (full).
func (e Effect) WithStrength(amount float64) Effect {
	e.strength = clamp(amount)
	return e
}

// WithWidth scales the highlight width relative to the preset. Default is 1.
func (e Effect) WithWidth(scale float64) Effect {
	if scale > 0 {
		e.width = scale
	}
	return e
}

func (e Effect) IsSet() bool { return e.base != nil && e.base.IsSet() }

func (e Effect) ColorAt(w, h, x, y int) t.Color {
	if !e.IsSet() {
		return t.Color{}
	}
	base := e.base.ColorAt(w, h, x, y)
	if e.clock == nil || e.strength == 0 || e.clock.IsComplete() {
		return base
	}
	p := e.clock.Value().Get()
	if p <= 0 || p >= 1 {
		return base
	}
	if e.kind == prism || e.kind == prismWash {
		c := e.ripple(base, p, w, h, x, y)
		if e.strength == 1 {
			return c
		}
		return base.Blend(c, e.strength)
	}

	u := float64(x) / float64(max(1, w-1))
	v := float64(y) / float64(max(1, h-1))
	var alpha float64
	switch e.kind {
	case trace:
		// Stagger the lower stroke by the time it takes to round the left edge.
		d := u + .12*v - (1.36*(1-(1-p)*(1-p)) - .10)
		alpha = bell(d, .085*e.width) * smooth(0, .08, p) * (1 - smooth(.56, 1, p))
	case bloom:
		dx := float64(w-1-x) / min(32., float64(max(1, w)))
		dy := float64(y) / 4
		spread := (.10 + .51*easeOut(p)) * e.width
		alpha = bell(math.Hypot(dx, dy), spread) * smooth(0, .19, p) * (1 - smooth(.19, 1, p))
	case gather:
		d := math.Abs(2*u-1) - (1 - smooth(0, .67, p))
		alpha = bell(d, (.24+.15*p)*e.width) * smooth(0, .13, p) * (1 - smooth(.48, 1, p))
	case tide:
		d := u - (1.38*(1-(1-p)*(1-p)) - .08)
		alpha = (.70*bell(d, .079*e.width) + .30*bell(d+.18, .25*e.width)) * smooth(0, .09, p) * (1 - smooth(.42, 1, p))
	}
	return base.Blend(e.tint, alpha*e.strength)
}

func bell(d, sigma float64) float64 { return math.Exp(-(d * d) / (2 * sigma * sigma)) }
func clamp(x float64) float64       { return min(1, max(0, x)) }
func smooth(lo, hi, x float64) float64 {
	u := clamp((x - lo) / (hi - lo))
	return u * u * (3 - 2*u)
}
func easeOut(x float64) float64 {
	u := 1 - clamp(x)
	return 1 - u*u*u
}
