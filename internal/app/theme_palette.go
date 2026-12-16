package app

import (
	"sync"

	t "github.com/darrenburns/terma"
)

type IntralineStyleMode int

const (
	IntralineStyleModeBackground IntralineStyleMode = iota
	IntralineStyleModeUnderline
	IntralineStyleModeOff
)

// ThemePalette stores all styles needed by the diff renderer for one theme.
type ThemePalette struct {
	roleStyles         map[TokenRole]t.SpanStyle
	drawStyles         map[TokenRole]t.Style
	lineStyles         map[RenderedLineKind]t.Style
	gutterStyles       map[RenderedLineKind]t.Style
	changeBorderColors map[RenderedLineKind]t.Color
	moveLabelFade      t.Gradient
	moveLabelText      t.Color
	gutterHover        gutterHoverPalette
	intralineStyles    map[intralineStyleKey]t.SpanStyle
	selectionBg        t.Color
}

type intralineStyleKey struct {
	mark IntralineMarkKind
	mode IntralineStyleMode
}

type themePaletteCacheKey struct {
	name       string
	isLight    bool
	background t.Color
	primary    t.Color
	secondary  t.Color
	accent     t.Color
	text       t.Color
	surface    t.Color
}

var (
	themePaletteCacheMu sync.RWMutex
	themePaletteCache   = map[themePaletteCacheKey]ThemePalette{}
)

func NewThemePalette(theme t.ThemeData) ThemePalette {
	key := themePaletteCacheKey{
		name:       theme.Name,
		isLight:    theme.IsLight,
		background: theme.Background,
		primary:    theme.Primary,
		secondary:  theme.Secondary,
		accent:     theme.Accent,
		text:       theme.Text,
		surface:    theme.Surface,
	}
	themePaletteCacheMu.RLock()
	if cached, ok := themePaletteCache[key]; ok {
		themePaletteCacheMu.RUnlock()
		return cached
	}
	themePaletteCacheMu.RUnlock()

	const (
		gutterDarkenAmount = 0.08
		changeBorderAlpha  = 0.42
	)

	addBg := theme.Background.Blend(theme.Success, 0.14)
	removeBg := theme.Background.Blend(theme.Error, 0.14)
	// Keep moves blue even in themes whose Info colour is purple or green.
	blue := t.Hex("#2388ff")
	moveBg := theme.Background.Blend(blue, 0.18)
	activeMoveBg := theme.Background.Blend(blue, 0.30)
	moveFg := blendForegroundTowardReadability(blue, activeMoveBg, 4.5)
	moveEdge := blue.WithAlpha(0.32)
	contextGutterBg := theme.Background.Darken(gutterDarkenAmount)
	hunkBg := theme.Background.Blend(theme.Info, 0.1)
	hunkFg := theme.TextMuted.Blend(theme.InfoText, 0.35)
	headerBg := theme.Background.Blend(theme.Primary, 0.11)
	lineNumberFg := theme.TextMuted.Blend(theme.TextDisabled, 0.35)
	addIntralineBg := theme.Background.Blend(theme.Success, 0.28)
	removeIntralineBg := theme.Background.Blend(theme.Error, 0.28)

	roleStyles := map[TokenRole]t.SpanStyle{
		TokenRoleOldLineNumber:     {Foreground: lineNumberFg},
		TokenRoleNewLineNumber:     {Foreground: lineNumberFg},
		TokenRoleLineNumberAdd:     {Foreground: theme.Success},
		TokenRoleLineNumberRemove:  {Foreground: theme.Error},
		TokenRoleDiffPrefixAdd:     {Foreground: theme.Success},
		TokenRoleDiffPrefixRemove:  {Foreground: theme.Error},
		TokenRoleDiffPrefixContext: {Foreground: theme.TextMuted},
		TokenRoleDiffFileHeader:    {Foreground: theme.PrimaryText, Bold: true},
		TokenRoleDiffHunkHeader:    {Foreground: hunkFg},
		TokenRoleDiffMeta:          {Foreground: theme.WarningText, Italic: true},
		TokenRoleDiffMove:          {Foreground: moveFg},
	}
	for role, style := range defaultSyntaxRoleStyles(theme, addBg, removeBg) {
		roleStyles[role] = style
	}
	applySyntaxThemeOverrides(theme, roleStyles)
	// Convert colours to Terma's style interfaces once per palette, not for
	// every visible token. Each draw takes a value copy for local overlays.
	drawStyles := make(map[TokenRole]t.Style, len(roleStyles))
	for role, span := range roleStyles {
		drawStyles[role] = styleFromSpanStyle(span)
	}

	palette := ThemePalette{
		roleStyles:    roleStyles,
		drawStyles:    drawStyles,
		moveLabelFade: t.NewGradient(blue.WithAlpha(0), moveEdge).WithAngle(90),
		moveLabelText: blendForegroundTowardReadability(blue, moveEdge.BlendOver(activeMoveBg), 4.5),
		lineStyles: map[RenderedLineKind]t.Style{
			RenderedLineFileHeader:  {BackgroundColor: headerBg},
			RenderedLineHunkHeader:  {BackgroundColor: hunkBg},
			RenderedLineAdd:         {BackgroundColor: addBg},
			RenderedLineRemove:      {BackgroundColor: removeBg},
			renderedLineMoved:       {BackgroundColor: moveBg},
			renderedLineMovedActive: {BackgroundColor: activeMoveBg},
		},
		gutterStyles: map[RenderedLineKind]t.Style{
			RenderedLineContext:     {BackgroundColor: contextGutterBg},
			RenderedLineAdd:         {BackgroundColor: addBg.Darken(gutterDarkenAmount)},
			RenderedLineRemove:      {BackgroundColor: removeBg.Darken(gutterDarkenAmount)},
			renderedLineMoved:       {BackgroundColor: moveBg.Darken(gutterDarkenAmount)},
			renderedLineMovedActive: {BackgroundColor: activeMoveBg.Darken(gutterDarkenAmount)},
		},
		changeBorderColors: map[RenderedLineKind]t.Color{
			RenderedLineAdd:         theme.Success.WithAlpha(changeBorderAlpha),
			RenderedLineRemove:      theme.Error.WithAlpha(changeBorderAlpha),
			renderedLineMoved:       moveFg.WithAlpha(changeBorderAlpha),
			renderedLineMovedActive: moveFg,
		},
		gutterHover: newGutterHoverPalette(theme),
		intralineStyles: map[intralineStyleKey]t.SpanStyle{
			{mark: IntralineMarkAdd, mode: IntralineStyleModeBackground}:    {Background: addIntralineBg},
			{mark: IntralineMarkRemove, mode: IntralineStyleModeBackground}: {Background: removeIntralineBg},
			{mark: IntralineMarkAdd, mode: IntralineStyleModeUnderline}: {
				Underline:      t.UnderlineSingle,
				UnderlineColor: theme.Success,
			},
			{mark: IntralineMarkRemove, mode: IntralineStyleModeUnderline}: {
				Underline:      t.UnderlineSingle,
				UnderlineColor: theme.Error,
			},
		},
		selectionBg: theme.Selection,
	}
	themePaletteCacheMu.Lock()
	if len(themePaletteCache) > 64 {
		clear(themePaletteCache)
	}
	themePaletteCache[key] = palette
	themePaletteCacheMu.Unlock()
	return palette
}

func (p ThemePalette) StyleForRole(role TokenRole) (t.SpanStyle, bool) {
	style, ok := p.roleStyles[role]
	return style, ok
}

func (p ThemePalette) LineStyleForKind(kind RenderedLineKind) (t.Style, bool) {
	style, ok := p.lineStyles[kind]
	return style, ok
}

func (p ThemePalette) GutterStyleForKind(kind RenderedLineKind) (t.Style, bool) {
	style, ok := p.gutterStyles[kind]
	return style, ok
}

func (p ThemePalette) ChangeBorderColorForKind(kind RenderedLineKind) (t.Color, bool) {
	color, ok := p.changeBorderColors[kind]
	return color, ok
}

func (p ThemePalette) IntralineOverlayStyle(mark IntralineMarkKind, mode IntralineStyleMode) (t.SpanStyle, bool) {
	if mark == IntralineMarkNone {
		return t.SpanStyle{}, false
	}
	style, ok := p.intralineStyles[intralineStyleKey{mark: mark, mode: mode}]
	return style, ok
}

func (p ThemePalette) SelectionBackground() t.Color {
	return p.selectionBg
}
