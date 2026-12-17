package app

import t "github.com/darrenburns/terma"

const (
	themeMoonstone = "moonstone"
	themeBonsai    = "bonsai"
	themeGarnet    = "garnet"
	themeKintsugi  = "kintsugi"
	themeAmethyst  = "amethyst"
	themeLantern   = "lantern"
	themePatina    = "patina"
	themeWashi     = "washi"
	themeAlpenglow = "alpenglow"
	themeDotonbori = "dotonbori"
	themeNightCity = "night-city"
	themeSkyline   = "skyline"

	// defaultThemeName applies when neither --theme nor the config names one.
	defaultThemeName = themeLantern
)

// Aside-specific palettes use Terma's registry, so the picker, live preview,
// configuration and command-line theme selection all share the same source.
var asideThemes = []t.ThemeData{
	{
		Name: themeMoonstone,
		// Blue slate, moonlit lavender, sea glass and warm peach.
		Primary: t.Hex("#a7b8ff"), Secondary: t.Hex("#83d5ce"), Accent: t.Hex("#efbd93"),
		Background: t.Hex("#171c2b"), Surface: t.Hex("#20283b"), SurfaceHover: t.Hex("#2c384d"),
		Surface2: t.Hex("#283248"), Surface3: t.Hex("#343f55"),
		Text: t.Hex("#cfd7e5"), TextMuted: t.Hex("#92a2b9"), TextDisabled: t.Hex("#65758f"),
		Border: t.Hex("#46516b"),
		Error:  t.Hex("#f18f9b"), Warning: t.Hex("#e9cc87"), Success: t.Hex("#a6d49a"), Info: t.Hex("#8fcaed"),
	},
	{
		Name: themeBonsai,
		// Forest charcoal, fresh sage, jade and fired copper.
		Primary: t.Hex("#b8ce83"), Secondary: t.Hex("#80c6b2"), Accent: t.Hex("#eca982"),
		Background: t.Hex("#181e1b"), Surface: t.Hex("#212b25"), SurfaceHover: t.Hex("#2f3b32"),
		Surface2: t.Hex("#2a352d"), Surface3: t.Hex("#374238"),
		Text: t.Hex("#d6d7c5"), TextMuted: t.Hex("#9aa692"), TextDisabled: t.Hex("#677768"),
		Border: t.Hex("#475849"),
		Error:  t.Hex("#eb9894"), Warning: t.Hex("#e2c383"), Success: t.Hex("#98c889"), Info: t.Hex("#92c0cd"),
	},
	{
		Name: themeGarnet,
		// Dark burgundy, antique rose, lavender and champagne.
		Primary: t.Hex("#eda4b1"), Secondary: t.Hex("#b7abe8"), Accent: t.Hex("#edca99"),
		Background: t.Hex("#24191e"), Surface: t.Hex("#302127"), SurfaceHover: t.Hex("#432f37"),
		Surface2: t.Hex("#3a2931"), Surface3: t.Hex("#49343c"),
		Text: t.Hex("#e4d2ce"), TextMuted: t.Hex("#b2989e"), TextDisabled: t.Hex("#876973"),
		Border: t.Hex("#63454f"),
		Error:  t.Hex("#ef9790"), Warning: t.Hex("#e4c284"), Success: t.Hex("#a4c7a1"), Info: t.Hex("#98cbd2"),
	},
	{
		Name: themeKintsugi,
		// Glazed charcoal, gold seams, indigo glaze and persimmon.
		Primary: t.Hex("#e2b964"), Secondary: t.Hex("#93aee0"), Accent: t.Hex("#ef9471"),
		Background: t.Hex("#1b1a18"), Surface: t.Hex("#242220"), SurfaceHover: t.Hex("#38352f"),
		Surface2: t.Hex("#2c2a26"), Surface3: t.Hex("#36332e"),
		Text: t.Hex("#dcd5c5"), TextMuted: t.Hex("#a69e90"), TextDisabled: t.Hex("#756e62"),
		Border: t.Hex("#4d4942"),
		Error:  t.Hex("#e8818f"), Warning: t.Hex("#e5d49b"), Success: t.Hex("#9fc8a6"), Info: t.Hex("#86c3c6"),
	},
	{
		Name: themeAmethyst,
		// Violet dusk, amethyst, clear sky and butter yellow.
		Primary: t.Hex("#c09cf5"), Secondary: t.Hex("#8ec5f2"), Accent: t.Hex("#ecd28c"),
		Background: t.Hex("#1c1624"), Surface: t.Hex("#241d2e"), SurfaceHover: t.Hex("#382e46"),
		Surface2: t.Hex("#2b2336"), Surface3: t.Hex("#352c42"),
		Text: t.Hex("#dcd2e6"), TextMuted: t.Hex("#a396b4"), TextDisabled: t.Hex("#736786"),
		Border: t.Hex("#4c405c"),
		Error:  t.Hex("#f08394"), Warning: t.Hex("#f2ad7c"), Success: t.Hex("#a8d59a"), Info: t.Hex("#8fd6cc"),
	},
	{
		Name: themeLantern,
		// Indigo night, lantern amber, river cyan and blossom pink.
		Primary: t.Hex("#f6ab6c"), Secondary: t.Hex("#86cfe0"), Accent: t.Hex("#f297b5"),
		Background: t.Hex("#17152b"), Surface: t.Hex("#201d37"), SurfaceHover: t.Hex("#322e4f"),
		Surface2: t.Hex("#282441"), Surface3: t.Hex("#332f4d"),
		Text: t.Hex("#d8d3e8"), TextMuted: t.Hex("#9d97b9"), TextDisabled: t.Hex("#6f6992"),
		Border: t.Hex("#48426a"),
		Error:  t.Hex("#f07a82"), Warning: t.Hex("#f3d27c"), Success: t.Hex("#b3d68a"), Info: t.Hex("#b7a3f0"),
	},
	{
		Name: themePatina,
		// Oxidized verdigris slate, patinated turquoise, burnished copper and tarnished wisteria.
		Primary: t.Hex("#6fd4c5"), Secondary: t.Hex("#e8a77d"), Accent: t.Hex("#cba5f2"),
		Background: t.Hex("#131e21"), Surface: t.Hex("#1b292d"), SurfaceHover: t.Hex("#273a40"),
		Surface2: t.Hex("#223338"), Surface3: t.Hex("#2b3f45"),
		Text: t.Hex("#c9d8dc"), TextMuted: t.Hex("#8ea6ad"), TextDisabled: t.Hex("#5d767e"),
		Border: t.Hex("#405860"),
		Error:  t.Hex("#f0878e"), Warning: t.Hex("#e6ca7a"), Success: t.Hex("#9fd490"), Info: t.Hex("#88c2f0"),
	},
	{
		Name:    themeWashi,
		IsLight: true,
		// Handmade mulberry paper, sumi ink, vermilion hanko seal, aizome indigo and plum.
		Primary: t.Hex("#b54228"), Secondary: t.Hex("#265a8e"), Accent: t.Hex("#7d387a"),
		Background: t.Hex("#f5f0e6"), Surface: t.Hex("#ede6d8"), SurfaceHover: t.Hex("#e0d7c5"),
		Surface2: t.Hex("#e4dccb"), Surface3: t.Hex("#d8cebc"),
		Text: t.Hex("#302a24"), TextMuted: t.Hex("#544c42"), TextDisabled: t.Hex("#847a6c"),
		Border: t.Hex("#bdb19d"),
		Error:  t.Hex("#b52f46"), Warning: t.Hex("#8f5a0d"), Success: t.Hex("#1d7a42"), Info: t.Hex("#196f75"),
	},
	{
		Name: themeAlpenglow,
		// Polar midnight snow-shadow, sunset horizon coral, glacier cyan and twilight violet.
		Primary: t.Hex("#f49675"), Secondary: t.Hex("#7cd0ec"), Accent: t.Hex("#d89ee8"),
		Background: t.Hex("#121928"), Surface: t.Hex("#1a2336"), SurfaceHover: t.Hex("#26334c"),
		Surface2: t.Hex("#212c42"), Surface3: t.Hex("#293650"),
		Text: t.Hex("#cfd9e8"), TextMuted: t.Hex("#93a6c4"), TextDisabled: t.Hex("#607496"),
		Border: t.Hex("#3f5070"),
		Error:  t.Hex("#f27b8e"), Warning: t.Hex("#efd07e"), Success: t.Hex("#95d6a4"), Info: t.Hex("#99b8f8"),
	},
	{
		Name: themeDotonbori,
		// Wet Osaka night street, signboard yuzu gold, chochin coral pink and canal neon turquoise.
		Primary: t.Hex("#f6cf5e"), Secondary: t.Hex("#fa859c"), Accent: t.Hex("#5ce0ce"),
		Background: t.Hex("#17141c"), Surface: t.Hex("#211d28"), SurfaceHover: t.Hex("#312b3b"),
		Surface2: t.Hex("#292432"), Surface3: t.Hex("#332d3d"),
		Text: t.Hex("#dad4e0"), TextMuted: t.Hex("#a49ab2"), TextDisabled: t.Hex("#726882"),
		Border: t.Hex("#4e455c"),
		Error:  t.Hex("#f56e7e"), Warning: t.Hex("#f5a262"), Success: t.Hex("#93de7c"), Info: t.Hex("#7bbef7"),
	},
	{
		Name: themeNightCity,
		// Rain-slicked midnight asphalt, holosign magenta, cyber cyan and headlight acid gold.
		Primary: t.Hex("#ff6eb8"), Secondary: t.Hex("#4ce2f0"), Accent: t.Hex("#f2e063"),
		Background: t.Hex("#10111c"), Surface: t.Hex("#181a2b"), SurfaceHover: t.Hex("#252942"),
		Surface2: t.Hex("#1f2238"), Surface3: t.Hex("#282c47"),
		Text: t.Hex("#d0d6e8"), TextMuted: t.Hex("#959ebb"), TextDisabled: t.Hex("#626b8c"),
		Border: t.Hex("#444970"),
		Error:  t.Hex("#ff667d"), Warning: t.Hex("#fa9a57"), Success: t.Hex("#74e39c"), Info: t.Hex("#b096ff"),
	},
	{
		Name: themeSkyline,
		// Metropolitan steel-graphite night, glass-tower ice blue, lit office-window gold and spire beacon rose.
		Primary: t.Hex("#7ec0f2"), Secondary: t.Hex("#efd07e"), Accent: t.Hex("#f08d9e"),
		Background: t.Hex("#13171e"), Surface: t.Hex("#1c222c"), SurfaceHover: t.Hex("#29313f"),
		Surface2: t.Hex("#232a36"), Surface3: t.Hex("#2c3442"),
		Text: t.Hex("#d2d8e0"), TextMuted: t.Hex("#96a1b2"), TextDisabled: t.Hex("#657082"),
		Border: t.Hex("#455063"),
		Error:  t.Hex("#f27986"), Warning: t.Hex("#f0a86e"), Success: t.Hex("#86d4a4"), Info: t.Hex("#b3a8f0"),
	},
}

func init() {
	for _, theme := range asideThemes {
		theme.TextOnPrimary = theme.Primary.AutoText()
		theme.TextOnSecondary = theme.Secondary.AutoText()
		theme.TextOnAccent = theme.Accent.AutoText()
		theme.TextOnError = theme.Error.AutoText()
		theme.TextOnWarning = theme.Warning.AutoText()
		theme.TextOnSuccess = theme.Success.AutoText()
		theme.TextOnInfo = theme.Info.AutoText()
		theme.FocusRing = theme.Primary
		theme.ActiveCursor = theme.Primary
		if theme.IsLight {
			theme.Selection = theme.Primary.WithAlpha(0.14)
			theme.Overlay = theme.Text.WithAlpha(0.5)
		} else {
			theme.Selection = theme.Primary.WithAlpha(t.DefaultSelectionAlpha)
			theme.Overlay = theme.Background.WithAlpha(.85)
		}
		theme.SelectionText = theme.TextOnPrimary
		theme.ScrollbarTrack = theme.Surface
		theme.ScrollbarThumb = theme.Border
		theme.Placeholder = theme.TextMuted
		theme.Cursor = theme.Primary
		theme.Link = theme.Primary
		t.RegisterTheme(theme.Name, theme)
	}
}

// DefaultThemeName returns Aside's default built-in theme name.
func DefaultThemeName() string {
	return defaultThemeName
}

// AsideThemes returns Aside's built-in theme palettes with derived colors populated.
func AsideThemes() []t.ThemeData {
	out := make([]t.ThemeData, 0, len(asideThemes))
	for _, base := range asideThemes {
		if registered, ok := t.GetTheme(base.Name); ok {
			out = append(out, registered)
		} else {
			out = append(out, base)
		}
	}
	return out
}
