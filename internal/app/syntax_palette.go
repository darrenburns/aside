package app

import (
	"math"

	t "github.com/darrenburns/terma"
)

// Syntax colours are derived from the theme rather than listed per theme, so
// every theme gets a coherent set. A theme has about seven hues and code has
// about thirteen roles, and themes often place two hues close together (a warm
// accent beside the warning yellow, say), so a fixed role→hue table makes some
// roles identical in some theme. Instead the main roles take the theme's own
// colours and each remaining role takes the first of a short list of
// candidates that is readable and clearly different from the roles it sits
// beside in code.

const (
	// syntaxMinDistance is the CIE76 ΔE below which two token colours read as
	// the same colour at text size.
	syntaxMinDistance = 16.0
	// WCAG contrast targets: on the plain background, and on the tinted
	// backgrounds of added and removed lines.
	syntaxMinContrast     = 4.5
	syntaxMinDiffContrast = 3.0
)

// syntaxHues are the colours a syntax palette is derived from.
type syntaxHues struct {
	accent, primary, secondary, success, info, warning, err t.Color
	text, muted                                             t.Color
	insertedText, deletedText                               t.Color
	backgrounds                                             syntaxBackgrounds
}

type syntaxBackgrounds struct {
	plain, added, removed t.Color
}

func (b syntaxBackgrounds) readable(c t.Color) bool {
	return c.ContrastRatio(b.plain) >= syntaxMinContrast &&
		c.ContrastRatio(b.added) >= syntaxMinDiffContrast &&
		c.ContrastRatio(b.removed) >= syntaxMinDiffContrast
}

// legible moves a colour toward the background's contrasting text colour,
// only as far as needed to meet the contrast targets on all three backgrounds.
func (b syntaxBackgrounds) legible(c t.Color) t.Color {
	c = blendForegroundTowardReadability(c, b.plain, syntaxMinContrast)
	c = blendForegroundTowardReadability(c, b.added, syntaxMinDiffContrast)
	return blendForegroundTowardReadability(c, b.removed, syntaxMinDiffContrast)
}

// syntaxHuesForTheme takes the theme's colours, adjusted where one would be
// hard to read as text (which is most of them on a light background).
func syntaxHuesForTheme(theme t.ThemeData, backgrounds syntaxBackgrounds) syntaxHues {
	legible := backgrounds.legible
	hues := syntaxHues{
		accent: legible(theme.Accent), primary: legible(theme.Primary), secondary: legible(theme.Secondary),
		success: legible(theme.Success), info: legible(theme.Info), warning: legible(theme.Warning), err: legible(theme.Error),
		text: theme.Text, muted: theme.TextMuted,
		insertedText: legible(theme.SuccessText), deletedText: legible(theme.ErrorText),
		backgrounds: backgrounds,
	}
	if theme.IsLight {
		hues.muted = legible(theme.TextMuted.Blend(theme.Text, 0.4))
	}
	return hues
}

// pick returns the first candidate that is at least syntaxMinDistance from
// every colour in apart, or failing that the candidate farthest from them.
// Candidates are made legible first, so the result always is.
func (h syntaxHues) pick(candidates []t.Color, apart ...t.Color) t.Color {
	var best t.Color
	bestDistance := -1.0
	for _, candidate := range candidates {
		candidate = h.backgrounds.legible(candidate)
		distance := math.MaxFloat64
		for _, other := range apart {
			distance = math.Min(distance, colorDeltaE(candidate, other))
		}
		if distance >= syntaxMinDistance {
			return candidate
		}
		if distance > bestDistance {
			best, bestDistance = candidate, distance
		}
	}
	return best
}

// syntaxRoleStyles derives the style of every syntax role.
func (h syntaxHues) syntaxRoleStyles() map[TokenRole]t.SpanStyle {
	keyword, function, str := h.accent, h.secondary, h.success

	// Rotating a theme colour's hue gives a new colour of the same character,
	// for themes whose own colours are too alike to share between roles.
	typ := h.pick([]t.Color{
		h.primary, h.primary.Rotate(-35), h.primary.Rotate(35), h.info,
	}, keyword, function, str)
	number := h.pick([]t.Color{
		h.warning, h.info, h.warning.Rotate(-30), h.info.Rotate(40),
	}, keyword, typ, function, str)
	constant := h.pick([]t.Color{
		h.warning, number,
	}, keyword, typ, function, str)
	builtin := h.pick([]t.Color{
		h.info, h.info.Rotate(35), h.info.Rotate(-35), h.primary.Rotate(40), h.primary.Rotate(-40),
	}, keyword, typ, function, str, number)
	// Variables stay close to plain identifiers: text with a tint.
	parameter := h.pick([]t.Color{
		h.text.Blend(h.secondary, 0.5), h.text.Blend(h.info, 0.55), h.text.Blend(h.accent, 0.5), h.text.Blend(h.primary, 0.5),
	}, h.text, keyword, typ, function, str)
	// Tags and keys (HTML, JSX, YAML, JSON) share the type colour: they name
	// the structure, and sit beside strings, numbers and keywords.
	tag := h.pick([]t.Color{
		h.primary, h.primary.Rotate(30), h.primary.Rotate(-30), h.secondary,
	}, keyword, str, number, constant)
	attribute := h.pick([]t.Color{
		h.info, h.info.Rotate(35), h.info.Rotate(-35), h.accent.Rotate(35), h.accent.Rotate(-35),
	}, keyword, typ, function, str, tag)
	regex := h.pick([]t.Color{
		h.success.Blend(h.warning, 0.55), h.success.Rotate(-45), h.success.Rotate(45), h.info, h.secondary,
	}, str, number, keyword)
	escape := h.pick([]t.Color{
		h.info, h.accent, h.secondary, h.warning,
	}, str, regex)
	// Directives and annotations are metadata: quieter than code, and never the
	// error colour, which reads as a problem.
	preprocessor := h.pick([]t.Color{
		h.muted.Blend(h.info, 0.55), h.muted.Blend(h.accent, 0.55), h.muted.Blend(h.primary, 0.55),
	}, h.muted, keyword, str)

	return map[TokenRole]t.SpanStyle{
		TokenRoleSyntaxPlain:        {Foreground: h.text},
		TokenRoleSyntaxKeyword:      {Foreground: keyword, Bold: true},
		TokenRoleSyntaxType:         {Foreground: typ},
		TokenRoleSyntaxFunction:     {Foreground: function},
		TokenRoleSyntaxIdentifier:   {Foreground: h.text},
		TokenRoleSyntaxConstant:     {Foreground: constant},
		TokenRoleSyntaxBuiltin:      {Foreground: builtin},
		TokenRoleSyntaxPreprocessor: {Foreground: preprocessor},
		TokenRoleSyntaxAttribute:    {Foreground: attribute},
		TokenRoleSyntaxParameter:    {Foreground: parameter},
		TokenRoleSyntaxString:       {Foreground: str},
		TokenRoleSyntaxNumber:       {Foreground: number},
		TokenRoleSyntaxRegex:        {Foreground: regex},
		TokenRoleSyntaxStringEscape: {Foreground: escape},
		TokenRoleSyntaxTag:          {Foreground: tag},
		TokenRoleSyntaxComment:      {Foreground: h.muted, Italic: true},
		TokenRoleSyntaxOperator:     {Foreground: h.text},
		TokenRoleSyntaxPunctuation:  {Foreground: h.text},
		TokenRoleSyntaxHeading:      {Foreground: typ, Bold: true},
		TokenRoleSyntaxSubheading:   {Foreground: function, Bold: true},
		TokenRoleSyntaxEmphasis:     {Foreground: h.text, Italic: true},
		TokenRoleSyntaxStrong:       {Foreground: h.text, Bold: true},
		TokenRoleSyntaxInserted:     {Foreground: h.insertedText},
		TokenRoleSyntaxDeleted:      {Foreground: h.deletedText},
		TokenRoleSyntaxPrompt:       {Foreground: h.muted},
		TokenRoleSyntaxOutput:       {Foreground: h.muted.Blend(h.text, 0.5)},
		TokenRoleSyntaxError:        {Foreground: h.deletedText},
	}
}

func defaultSyntaxRoleStyles(theme t.ThemeData, addBg, removeBg t.Color) map[TokenRole]t.SpanStyle {
	backgrounds := syntaxBackgrounds{plain: theme.Background, added: addBg, removed: removeBg}
	return syntaxHuesForTheme(theme, backgrounds).syntaxRoleStyles()
}

// colorDeltaE is the CIE76 colour difference: Euclidean distance in L*a*b*,
// where about 2 is just noticeable and 100 is black against white.
func colorDeltaE(a, b t.Color) float64 {
	l1, a1, b1 := colorLab(a)
	l2, a2, b2 := colorLab(b)
	return math.Sqrt((l1-l2)*(l1-l2) + (a1-a2)*(a1-a2) + (b1-b2)*(b1-b2))
}

func colorLab(c t.Color) (l, a, b float64) {
	red, green, blue := c.RGB()
	linear := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	r, g, bl := linear(red), linear(green), linear(blue)
	// sRGB to XYZ, scaled by the D65 white point.
	x := (0.4124*r + 0.3576*g + 0.1805*bl) / 0.95047
	y := 0.2126*r + 0.7152*g + 0.0722*bl
	z := (0.0193*r + 0.1192*g + 0.9505*bl) / 1.08883
	f := func(v float64) float64 {
		if v > 0.008856 {
			return math.Cbrt(v)
		}
		return 7.787*v + 16.0/116
	}
	return 116*f(y) - 16, 500 * (f(x) - f(y)), 200 * (f(y) - f(z))
}
