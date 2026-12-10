package app

import (
	"testing"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestThemePalette_GutterTintIsDarkerForAddAndRemove(tt *testing.T) {
	theme, ok := t.GetTheme(t.CurrentThemeName())
	require.True(tt, ok)

	palette := NewThemePalette(theme)

	addLineStyle, ok := palette.LineStyleForKind(RenderedLineAdd)
	require.True(tt, ok)
	addGutterStyle, ok := palette.GutterStyleForKind(RenderedLineAdd)
	require.True(tt, ok)
	require.NotNil(tt, addLineStyle.BackgroundColor)
	require.NotNil(tt, addGutterStyle.BackgroundColor)
	addLineBg := addLineStyle.BackgroundColor.ColorAt(1, 1, 0, 0)
	addGutterBg := addGutterStyle.BackgroundColor.ColorAt(1, 1, 0, 0)
	require.Less(tt, addGutterBg.Luminance(), addLineBg.Luminance())

	removeLineStyle, ok := palette.LineStyleForKind(RenderedLineRemove)
	require.True(tt, ok)
	removeGutterStyle, ok := palette.GutterStyleForKind(RenderedLineRemove)
	require.True(tt, ok)
	require.NotNil(tt, removeLineStyle.BackgroundColor)
	require.NotNil(tt, removeGutterStyle.BackgroundColor)
	removeLineBg := removeLineStyle.BackgroundColor.ColorAt(1, 1, 0, 0)
	removeGutterBg := removeGutterStyle.BackgroundColor.ColorAt(1, 1, 0, 0)
	require.Less(tt, removeGutterBg.Luminance(), removeLineBg.Luminance())

	contextGutterStyle, ok := palette.GutterStyleForKind(RenderedLineContext)
	require.True(tt, ok)
	require.NotNil(tt, contextGutterStyle.BackgroundColor)
	contextGutterBg := contextGutterStyle.BackgroundColor.ColorAt(1, 1, 0, 0)
	require.Less(tt, contextGutterBg.Luminance(), theme.Background.Luminance())
}

func TestThemePalette_IntralineBackgroundAccentsAreStrongerThanBaseLineTint(tt *testing.T) {
	theme, ok := t.GetTheme(t.CurrentThemeName())
	require.True(tt, ok)

	palette := NewThemePalette(theme)

	addLineStyle, ok := palette.LineStyleForKind(RenderedLineAdd)
	require.True(tt, ok)
	require.NotNil(tt, addLineStyle.BackgroundColor)
	addLineBg := addLineStyle.BackgroundColor.ColorAt(1, 1, 0, 0)

	addOverlay, ok := palette.IntralineOverlayStyle(IntralineMarkAdd, IntralineStyleModeBackground)
	require.True(tt, ok)
	require.True(tt, addOverlay.Background.IsSet())
	require.Greater(
		tt,
		colorDistance(theme.Background, addOverlay.Background),
		colorDistance(theme.Background, addLineBg),
	)

	removeLineStyle, ok := palette.LineStyleForKind(RenderedLineRemove)
	require.True(tt, ok)
	require.NotNil(tt, removeLineStyle.BackgroundColor)
	removeLineBg := removeLineStyle.BackgroundColor.ColorAt(1, 1, 0, 0)

	removeOverlay, ok := palette.IntralineOverlayStyle(IntralineMarkRemove, IntralineStyleModeBackground)
	require.True(tt, ok)
	require.True(tt, removeOverlay.Background.IsSet())
	require.Greater(
		tt,
		colorDistance(theme.Background, removeOverlay.Background),
		colorDistance(theme.Background, removeLineBg),
	)
}

func TestThemePalette_IntralineUnderlineStylesUseSemanticColors(tt *testing.T) {
	theme, ok := t.GetTheme(t.CurrentThemeName())
	require.True(tt, ok)

	palette := NewThemePalette(theme)

	addUnderline, ok := palette.IntralineOverlayStyle(IntralineMarkAdd, IntralineStyleModeUnderline)
	require.True(tt, ok)
	require.Equal(tt, t.UnderlineSingle, addUnderline.Underline)
	require.Equal(tt, theme.Success, addUnderline.UnderlineColor)

	removeUnderline, ok := palette.IntralineOverlayStyle(IntralineMarkRemove, IntralineStyleModeUnderline)
	require.True(tt, ok)
	require.Equal(tt, t.UnderlineSingle, removeUnderline.Underline)
	require.Equal(tt, theme.Error, removeUnderline.UnderlineColor)
}

func TestThemePalette_SyntaxOverrides_KanagawaPartialOverride(tt *testing.T) {
	theme, ok := t.GetTheme(t.ThemeNameKanagawa)
	require.True(tt, ok)

	palette := NewThemePalette(theme)

	expected := map[TokenRole]t.Color{
		TokenRoleSyntaxKeyword:      theme.Secondary,
		TokenRoleSyntaxType:         theme.Accent,
		TokenRoleSyntaxFunction:     theme.Primary,
		TokenRoleSyntaxIdentifier:   theme.Text,
		TokenRoleSyntaxConstant:     t.Hex("#FFA066"),
		TokenRoleSyntaxBuiltin:      theme.Info,
		TokenRoleSyntaxPreprocessor: t.Hex("#938AA9"),
		TokenRoleSyntaxAttribute:    t.Hex("#FFA066"),
		TokenRoleSyntaxParameter:    t.Hex("#B8B4D0"),
		TokenRoleSyntaxString:       theme.Success,
		TokenRoleSyntaxNumber:       t.Hex("#D27E99"),
		TokenRoleSyntaxRegex:        t.Hex("#C0A36E"),
		TokenRoleSyntaxStringEscape: t.Hex("#C0A36E"),
		TokenRoleSyntaxTag:          t.Hex("#E6C384"),
		TokenRoleSyntaxComment:      theme.TextDisabled,
		TokenRoleSyntaxOperator:     t.Hex("#C0A36E"),
		TokenRoleSyntaxPunctuation:  t.Hex("#9CABCA"),
	}

	for role, want := range expected {
		style := mustRoleStyle(tt, palette, role)
		require.Equal(tt, want, style.Foreground)
	}

	plainStyle := mustRoleStyle(tt, palette, TokenRoleSyntaxPlain)
	require.Equal(tt, theme.Text, plainStyle.Foreground, "plain should fall back to the default syntax color")

	keywordStyle := mustRoleStyle(tt, palette, TokenRoleSyntaxKeyword)
	require.True(tt, keywordStyle.Bold)

	commentStyle := mustRoleStyle(tt, palette, TokenRoleSyntaxComment)
	require.True(tt, commentStyle.Italic)
}

func TestThemePalette_LightThemesUseLegibleThemeColours(tt *testing.T) {
	for _, themeName := range lightOverrideThemeNames() {
		themeName := themeName
		tt.Run(themeName, func(tt *testing.T) {
			theme, ok := t.GetTheme(themeName)
			require.True(tt, ok)
			require.True(tt, theme.IsLight)

			palette := NewThemePalette(theme)
			backgrounds := paletteBackgrounds(theme)
			// The main roles are the theme's own colours, darkened only as
			// far as legibility on a pale background needs.
			for role, want := range map[TokenRole]t.Color{
				TokenRoleSyntaxPlain:      theme.Text,
				TokenRoleSyntaxIdentifier: theme.Text,
				TokenRoleSyntaxKeyword:    backgrounds.legible(theme.Accent),
				TokenRoleSyntaxFunction:   backgrounds.legible(theme.Secondary),
				TokenRoleSyntaxString:     backgrounds.legible(theme.Success),
			} {
				require.Equalf(tt, want, mustRoleStyle(tt, palette, role).Foreground, "role %d", role)
			}

			require.True(tt, mustRoleStyle(tt, palette, TokenRoleSyntaxKeyword).Bold)
			require.True(tt, mustRoleStyle(tt, palette, TokenRoleSyntaxComment).Italic)
		})
	}
}

func TestThemePalette_SyntaxOverrides_DarkThemeStructuralSyntaxUsesSharedProfile(tt *testing.T) {
	theme, ok := t.GetTheme(t.ThemeNameObsidianTide)
	require.True(tt, ok)

	palette := NewThemePalette(theme)
	backgrounds := paletteBackgrounds(theme)
	for role, want := range map[TokenRole]t.Color{
		TokenRoleSyntaxPlain:       theme.Text,
		TokenRoleSyntaxIdentifier:  theme.Text,
		TokenRoleSyntaxKeyword:     backgrounds.legible(theme.Accent),
		TokenRoleSyntaxFunction:    backgrounds.legible(theme.Secondary),
		TokenRoleSyntaxString:      backgrounds.legible(theme.Success),
		TokenRoleSyntaxComment:     theme.TextMuted,
		TokenRoleSyntaxOperator:    expectedDarkThemeOperatorForeground(theme),
		TokenRoleSyntaxPunctuation: expectedDarkThemePunctuationForeground(theme),
	} {
		require.Equalf(tt, want, mustRoleStyle(tt, palette, role).Foreground, "role %d", role)
	}
}

func paletteBackgrounds(theme t.ThemeData) syntaxBackgrounds {
	return syntaxBackgrounds{
		plain:   theme.Background,
		added:   theme.Background.Blend(theme.Success, 0.14),
		removed: theme.Background.Blend(theme.Error, 0.14),
	}
}

// The pairs of roles that sit side by side in code and must not look alike.
var distinctSyntaxRolePairs = [][2]TokenRole{
	{TokenRoleSyntaxType, TokenRoleSyntaxBuiltin},
	{TokenRoleSyntaxFunction, TokenRoleSyntaxParameter},
	{TokenRoleSyntaxKeyword, TokenRoleSyntaxNumber},
	{TokenRoleSyntaxKeyword, TokenRoleSyntaxType},
	{TokenRoleSyntaxKeyword, TokenRoleSyntaxFunction},
	{TokenRoleSyntaxKeyword, TokenRoleSyntaxString},
	{TokenRoleSyntaxKeyword, TokenRoleSyntaxTag},
	{TokenRoleSyntaxType, TokenRoleSyntaxFunction},
	{TokenRoleSyntaxType, TokenRoleSyntaxString},
	{TokenRoleSyntaxFunction, TokenRoleSyntaxString},
	{TokenRoleSyntaxString, TokenRoleSyntaxNumber},
	{TokenRoleSyntaxString, TokenRoleSyntaxRegex},
	{TokenRoleSyntaxString, TokenRoleSyntaxStringEscape},
	{TokenRoleSyntaxString, TokenRoleSyntaxTag},
	{TokenRoleSyntaxParameter, TokenRoleSyntaxIdentifier},
	{TokenRoleSyntaxPreprocessor, TokenRoleSyntaxComment},
}

func TestThemePalette_AsideThemesKeepRolesDistinctAndLegible(tt *testing.T) {
	for _, definition := range asideThemes {
		tt.Run(definition.Name, func(tt *testing.T) {
			theme, ok := t.GetTheme(definition.Name)
			require.True(tt, ok)
			palette := NewThemePalette(theme)
			backgrounds := paletteBackgrounds(theme)

			for _, pair := range distinctSyntaxRolePairs {
				first := mustRoleStyle(tt, palette, pair[0]).Foreground
				second := mustRoleStyle(tt, palette, pair[1]).Foreground
				require.GreaterOrEqualf(tt, colorDeltaE(first, second), syntaxMinDistance,
					"roles %d (%s) and %d (%s) look alike", pair[0], first.Hex(), pair[1], second.Hex())
			}

			for role := firstSyntaxRole; role <= lastSyntaxRole; role++ {
				foreground := mustRoleStyle(tt, palette, role).Foreground
				require.GreaterOrEqualf(tt, foreground.ContrastRatio(backgrounds.plain), syntaxMinContrast, "role %d on the background", role)
				require.GreaterOrEqualf(tt, foreground.ContrastRatio(backgrounds.added), syntaxMinDiffContrast, "role %d on an added line", role)
				require.GreaterOrEqualf(tt, foreground.ContrastRatio(backgrounds.removed), syntaxMinDiffContrast, "role %d on a removed line", role)
			}

			// Directives must not borrow the error colour.
			preprocessor := mustRoleStyle(tt, palette, TokenRoleSyntaxPreprocessor).Foreground
			require.Greater(tt, colorDeltaE(preprocessor, theme.Error), syntaxMinDistance)
		})
	}
}

func TestThemePalette_PreprocessorIsNotTheErrorColour(tt *testing.T) {
	for _, name := range []string{t.ThemeNameTokyoNight, t.ThemeNameKanagawa, t.ThemeNameGalaxy, t.ThemeNameDracula, t.ThemeNameCatppuccinLatte, t.ThemeNameKanagawaLotus} {
		theme, ok := t.GetTheme(name)
		require.True(tt, ok)
		preprocessor := mustRoleStyle(tt, NewThemePalette(theme), TokenRoleSyntaxPreprocessor).Foreground
		require.Greaterf(tt, colorDeltaE(preprocessor, theme.Error), syntaxMinDistance, "theme %s", name)
		require.Greaterf(tt, colorDeltaE(preprocessor, theme.ErrorText), syntaxMinDistance, "theme %s", name)
	}
}

func TestThemePalette_LightThemesKeepKeyRolesDistinct(tt *testing.T) {
	for _, themeName := range lightOverrideThemeNames() {
		theme, ok := t.GetTheme(themeName)
		require.True(tt, ok)
		palette := NewThemePalette(theme)
		for _, pair := range [][2]TokenRole{
			{TokenRoleSyntaxType, TokenRoleSyntaxBuiltin},
			{TokenRoleSyntaxFunction, TokenRoleSyntaxParameter},
			{TokenRoleSyntaxKeyword, TokenRoleSyntaxNumber},
		} {
			first := mustRoleStyle(tt, palette, pair[0]).Foreground
			second := mustRoleStyle(tt, palette, pair[1]).Foreground
			require.NotEqualf(tt, first, second, "theme %s roles %d and %d", themeName, pair[0], pair[1])
		}
	}
}

func TestThemePalette_MarkupRolesCarryAttributes(tt *testing.T) {
	theme, ok := t.GetTheme(themeLantern)
	require.True(tt, ok)
	palette := NewThemePalette(theme)

	require.True(tt, mustRoleStyle(tt, palette, TokenRoleSyntaxHeading).Bold)
	require.True(tt, mustRoleStyle(tt, palette, TokenRoleSyntaxSubheading).Bold)
	require.True(tt, mustRoleStyle(tt, palette, TokenRoleSyntaxStrong).Bold)
	require.True(tt, mustRoleStyle(tt, palette, TokenRoleSyntaxEmphasis).Italic)
	require.Equal(tt, theme.SuccessText, mustRoleStyle(tt, palette, TokenRoleSyntaxInserted).Foreground)
	require.Equal(tt, theme.ErrorText, mustRoleStyle(tt, palette, TokenRoleSyntaxDeleted).Foreground)

	// The diff renderer draws a role's attributes, not only its colour.
	style := DiffView{Palette: palette}.styleForRole(TokenRoleSyntaxStrong)
	require.True(tt, style.Bold)
	style = DiffView{Palette: palette}.styleForRole(TokenRoleSyntaxEmphasis)
	require.True(tt, style.Italic)
}

func TestThemePalette_SyntaxOverrides_DoNotAffectNonSyntaxRoles(tt *testing.T) {
	theme, ok := t.GetTheme(t.ThemeNameKanagawa)
	require.True(tt, ok)

	palette := NewThemePalette(theme)
	expected := expectedDefaultNonSyntaxForegrounds(theme)
	for role, want := range expected {
		style := mustRoleStyle(tt, palette, role)
		require.Equal(tt, want, style.Foreground)
	}

	fileHeaderStyle := mustRoleStyle(tt, palette, TokenRoleDiffFileHeader)
	require.True(tt, fileHeaderStyle.Bold)

	diffMetaStyle := mustRoleStyle(tt, palette, TokenRoleDiffMeta)
	require.True(tt, diffMetaStyle.Italic)
}

func TestThemePalette_SyntaxOverrides_LightThemeSyntaxReadabilityFloor(tt *testing.T) {
	for _, themeName := range lightOverrideThemeNames() {
		themeName := themeName
		tt.Run(themeName, func(tt *testing.T) {
			theme, ok := t.GetTheme(themeName)
			require.True(tt, ok)

			palette := NewThemePalette(theme)
			for _, role := range syntaxOverrideRoles() {
				style := mustRoleStyle(tt, palette, role)
				ratio := style.Foreground.ContrastRatio(theme.Background)
				// Roles drawn in the theme's own text colour are as legible
				// as the theme makes them; derived colours meet the target.
				floor := syntaxMinContrast
				if style.Foreground == theme.Text {
					floor = 3.0
				}
				require.GreaterOrEqualf(tt, ratio, floor, "theme=%s role=%d", themeName, role)
			}
		})
	}
}

func mustRoleStyle(tt *testing.T, palette ThemePalette, role TokenRole) t.SpanStyle {
	tt.Helper()

	style, ok := palette.StyleForRole(role)
	require.True(tt, ok)
	require.True(tt, style.Foreground.IsSet())
	return style
}

func syntaxOverrideRoles() []TokenRole {
	return []TokenRole{
		TokenRoleSyntaxPlain,
		TokenRoleSyntaxKeyword,
		TokenRoleSyntaxType,
		TokenRoleSyntaxFunction,
		TokenRoleSyntaxIdentifier,
		TokenRoleSyntaxConstant,
		TokenRoleSyntaxBuiltin,
		TokenRoleSyntaxPreprocessor,
		TokenRoleSyntaxAttribute,
		TokenRoleSyntaxParameter,
		TokenRoleSyntaxString,
		TokenRoleSyntaxNumber,
		TokenRoleSyntaxRegex,
		TokenRoleSyntaxStringEscape,
		TokenRoleSyntaxTag,
		TokenRoleSyntaxComment,
		TokenRoleSyntaxOperator,
		TokenRoleSyntaxPunctuation,
	}
}

func lightOverrideThemeNames() []string {
	return []string{
		t.ThemeNameCatppuccinLatte,
		t.ThemeNameDraculaLight,
		t.ThemeNameGruvboxLight,
		t.ThemeNameMonokaiLight,
		t.ThemeNameNordLight,
		t.ThemeNameRosePineDawn,
		t.ThemeNameSolarizedLight,
		t.ThemeNameTokyoNightDay,
		t.ThemeNameKanagawaLotus,
	}
}

func expectedDarkThemeOperatorForeground(theme t.ThemeData) t.Color {
	switch theme.Name {
	case t.ThemeNameTokyoNight:
		return t.Hex("#89ddff")
	case t.ThemeNameKanagawa:
		return t.Hex("#C0A36E")
	default:
		return theme.Text.Blend(theme.Info, 0.35)
	}
}

func expectedDarkThemePunctuationForeground(theme t.ThemeData) t.Color {
	switch theme.Name {
	case t.ThemeNameTokyoNight:
		return theme.TextMuted.Blend(theme.Primary, 0.25)
	case t.ThemeNameKanagawa:
		return t.Hex("#9CABCA")
	default:
		return theme.TextMuted.Blend(theme.Primary, 0.25)
	}
}

func expectedDefaultNonSyntaxForegrounds(theme t.ThemeData) map[TokenRole]t.Color {
	lineNumberFg := theme.TextMuted.Blend(theme.TextDisabled, 0.35)
	hunkFg := theme.TextMuted.Blend(theme.InfoText, 0.35)
	return map[TokenRole]t.Color{
		TokenRoleOldLineNumber:     lineNumberFg,
		TokenRoleNewLineNumber:     lineNumberFg,
		TokenRoleLineNumberAdd:     theme.Success,
		TokenRoleLineNumberRemove:  theme.Error,
		TokenRoleDiffPrefixAdd:     theme.Success,
		TokenRoleDiffPrefixRemove:  theme.Error,
		TokenRoleDiffPrefixContext: theme.TextMuted,
		TokenRoleDiffFileHeader:    theme.PrimaryText,
		TokenRoleDiffHunkHeader:    hunkFg,
		TokenRoleDiffMeta:          theme.WarningText,
	}
}

func TestThemePalette_IntralineOffHasNoOverlay(tt *testing.T) {
	theme, ok := t.GetTheme(t.CurrentThemeName())
	require.True(tt, ok)

	palette := NewThemePalette(theme)

	_, ok = palette.IntralineOverlayStyle(IntralineMarkAdd, IntralineStyleModeOff)
	require.False(tt, ok)
	_, ok = palette.IntralineOverlayStyle(IntralineMarkRemove, IntralineStyleModeOff)
	require.False(tt, ok)
}

func TestThemePalette_ChangeBorderColorsSitBetweenBackgroundAndLineNumbers(tt *testing.T) {
	names := append(append([]string{}, t.DarkThemeNames()...), t.LightThemeNames()...)
	for _, name := range names {
		tt.Run(name, func(tt *testing.T) {
			theme, ok := t.GetTheme(name)
			require.True(tt, ok)

			palette := NewThemePalette(theme)

			for _, unchanged := range []RenderedLineKind{
				RenderedLineFileHeader,
				RenderedLineHunkHeader,
				RenderedLineContext,
				RenderedLineMeta,
			} {
				_, ok := palette.ChangeBorderColorForKind(unchanged)
				require.False(tt, ok)
			}

			for _, tc := range []struct {
				name   string
				kind   RenderedLineKind
				role   TokenRole
				target t.Color
			}{
				{name: "add", kind: RenderedLineAdd, role: TokenRoleLineNumberAdd, target: theme.Success},
				{name: "remove", kind: RenderedLineRemove, role: TokenRoleLineNumberRemove, target: theme.Error},
			} {
				border, ok := palette.ChangeBorderColorForKind(tc.kind)
				require.True(tt, ok, tc.name)
				require.True(tt, border.IsSet(), tc.name)

				lineStyle, ok := palette.LineStyleForKind(tc.kind)
				require.True(tt, ok, tc.name)
				lineBg := lineStyle.BackgroundColor.ColorAt(1, 1, 0, 0)

				gutterStyle, ok := palette.GutterStyleForKind(tc.kind)
				require.True(tt, ok, tc.name)
				gutterBg := gutterStyle.BackgroundColor.ColorAt(1, 1, 0, 0)

				numSpan, ok := palette.StyleForRole(tc.role)
				require.True(tt, ok, tc.name)
				numFg := numSpan.Foreground

				renderedBorder := border.BlendOver(gutterBg)
				// More intense than both the line and gutter backgrounds, but softer than the line number foreground.
				require.Less(tt, colorDistance(renderedBorder, tc.target), colorDistance(lineBg, tc.target), "%s border should be closer to target than line bg", tc.name)
				require.Less(tt, colorDistance(renderedBorder, tc.target), colorDistance(gutterBg, tc.target), "%s border should be closer to target than gutter bg", tc.name)
				require.Greater(tt, colorDistance(renderedBorder, tc.target), colorDistance(numFg, tc.target), "%s border should be softer than line number fg", tc.name)
			}
		})
	}
}

func colorDistance(a t.Color, b t.Color) float64 {
	ar, ag, ab := a.RGB()
	br, bg, bb := b.RGB()
	dr := float64(int(ar) - int(br))
	dg := float64(int(ag) - int(bg))
	db := float64(int(ab) - int(bb))
	return dr*dr + dg*dg + db*db
}
