package app

import (
	"math"

	t "github.com/darrenburns/terma"
)

// sidebarDividerColors is the sidebar border's gradient, derived from the
// active theme the way Posting derives its own: the border colour lit by the
// primary colour at the top, by the secondary colour midway, and fading
// towards the background at the bottom. Light themes keep their normal border
// at the bottom, where a fade would lose the edge.
func sidebarDividerColors(theme t.ThemeData) t.ColorProvider {
	bottom := theme.Border
	if !theme.IsLight {
		bottom = bottom.Blend(theme.Background.Blend(theme.Accent, 0.04), 0.75)
	}
	return t.NewGradient(
		theme.Border.Blend(theme.Primary, 0.25),
		theme.Border.Blend(theme.Secondary, 0.08),
		bottom,
	).WithAngle(0)
}

// dividerHoverColor lays the theme's hover tint over a divider colour, the
// same highlight Terma's SplitPane gives its divider under the pointer.
func dividerHoverColor(theme t.ThemeData, base t.Color) t.Color {
	tint := theme.Hover
	if !tint.IsSet() {
		tint = theme.Text.WithAlpha(t.DefaultHoverAlpha)
	}
	if !base.IsSet() {
		return base
	}
	if base.IsOpaque() {
		return tint.BlendOver(base)
	}
	ta, ba := tint.Alpha(), base.Alpha()
	alpha := ta + ba*(1-ta)
	if alpha <= 0 {
		return base
	}
	tr, tg, tb := tint.RGB()
	br, bg, bb := base.RGB()
	channel := func(t, b uint8) uint8 {
		return uint8(math.Round((float64(t)*ta + float64(b)*ba*(1-ta)) / alpha))
	}
	return t.RGBA(channel(tr, br), channel(tg, bg), channel(tb, bb), alpha)
}
