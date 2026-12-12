package motion

import (
	"math"

	t "github.com/darrenburns/terma"
)

// Prism is a multicolor radial highlight for borders, starting near the top left.
func Prism(clock *t.Animation[float64], base t.ColorProvider, theme t.ThemeData) Effect {
	e := effect(prism, clock, base, theme.Primary)
	e.accent, e.crest, e.light = theme.Accent, theme.Secondary, theme.IsLight
	if !theme.IsLight {
		e.crest = e.crest.Blend(theme.Text, .18)
	}
	return e
}

// PrismWash is Prism's softer companion for backgrounds behind text.
func PrismWash(clock *t.Animation[float64], base t.ColorProvider, theme t.ThemeData) Effect {
	e := effect(prismWash, clock, base, theme.Primary)
	e.accent, e.crest, e.light = theme.Accent, theme.Secondary, theme.IsLight
	return e
}

// Normalize both axes by width, compensating for tall terminal cells.
func radial(w, h, x, y int, cx, cy float64) float64 {
	fw, fh := float64(max(1, w-1)), float64(max(1, h-1))
	return math.Hypot((float64(x)-cx*fw)/fw, (float64(y)-cy*fh)*(2.15*.52)/fw)
}

func (e Effect) ripple(base t.Color, p float64, w, h, x, y int) t.Color {
	if e.kind == prism {
		d := radial(w, h, x, y, .06, .20)
		radius := easeOut(p/.82) * 1.36
		ring := bell(d-radius, .13*e.width)
		env := smooth(0, .06, p) * math.Pow(1-clamp((p-.12)/.88), 1.50)
		inside := 1 - smooth(radius-.14, radius+.10, d)
		core := e.tint.Blend(e.accent, clamp(d*.95))
		return base.Blend(core, inside*env*.78).Blend(e.crest, ring*env*.98)
	}

	d := radial(w, h, x, y, .07, .35)
	wave := clamp(p / .80)
	radius := easeOut(wave) * 1.34
	ring := bell(d-radius, (.11+.06*wave)*e.width)
	ringEnv := smooth(0, .06, p) * math.Pow(1-clamp((p-.12)/.88), 1.65)
	ringColor := e.crest.Blend(e.accent, .28*(1-wave))
	inside := 1 - smooth(radius-.16, radius+.08, d)
	coreEnv := smooth(0, .09, p) * math.Pow(1-clamp((p-.16)/.84), 1.65)
	core := e.tint.Blend(e.accent, clamp(d*1.15))
	peakCore, peakRing := .42, .41
	if e.light {
		peakCore, peakRing = .30, .30
	}
	return base.Blend(core, inside*bell(d, .65)*coreEnv*peakCore).Blend(ringColor, ring*ringEnv*peakRing)
}
