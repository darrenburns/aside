package app

import (
	"math"

	t "github.com/darrenburns/terma"
)

const (
	sidebarGradientTheme = "theme"
	sidebarGradientOff   = "off"
)

// sidebarBackgroundColors derives the sidebar's background gradient the way
// Posting does: blending the chosen palette's primary, secondary and accent
// hues into the active theme's background so text contrast is preserved even
// across light/dark pairings.
func sidebarBackgroundColors(theme, palette t.ThemeData) t.ColorProvider {
	bg := theme.Background
	return t.NewGradient(
		bg.Blend(palette.Primary, 0.20),
		bg.Blend(palette.Secondary, 0.10),
		bg.Blend(palette.Accent, 0.04),
	).WithAngle(25)
}

// sidebarDividerColors is the sidebar border's gradient, derived from the
// active theme the way Posting derives its own: the border colour lit by the
// primary colour at the top, by the secondary colour midway, and fading
// towards the background at the bottom. Light themes keep their normal border
// at the bottom, where a fade would lose the edge.
func sidebarDividerColors(theme t.ThemeData) t.ColorProvider {
	return sidebarDividerColorsForPalette(theme, theme)
}

func sidebarDividerColorsForPalette(theme, palette t.ThemeData) t.ColorProvider {
	bottom := theme.Border
	if !theme.IsLight {
		bottom = bottom.Blend(theme.Background.Blend(palette.Accent, 0.04), 0.75)
	}
	return t.NewGradient(
		theme.Border.Blend(palette.Primary, 0.25),
		theme.Border.Blend(palette.Secondary, 0.08),
		bottom,
	).WithAngle(0)
}

// sidebarColors lights the sidebar background and divider with the selected
// palette's hues, or returns nil when the gradient is turned off. The active
// theme supplies the background and border bases so contrast stays intact
// across light/dark pairings without recolouring sidebar text or controls.
func (a *Aside) sidebarColors(theme t.ThemeData) (background, divider t.ColorProvider) {
	name := a.sidebarGradient.Get()
	if preview := a.sidebarGradientPreview.Get(); preview != "" {
		name = preview
	}
	if name == sidebarGradientOff {
		return nil, nil
	}
	palette := theme
	if name != "" && name != sidebarGradientTheme {
		if selected, ok := t.GetTheme(name); ok {
			palette = selected
		}
	}
	return sidebarBackgroundColors(theme, palette), sidebarDividerColorsForPalette(theme, palette)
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
