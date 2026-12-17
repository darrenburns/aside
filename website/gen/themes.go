package main

import (
	"fmt"
	"strings"

	"github.com/darrenburns/aside/internal/app"
	t "github.com/darrenburns/terma"
)

// ThemeSpec describes one of Aside's built-in themes formatted for the docs site.
type ThemeSpec struct {
	Name        string
	Label       string
	Description string
	IsLight     bool
	Featured    bool

	Background    string
	Surface       string
	Surface2      string
	Surface3      string
	SurfaceHover  string
	Primary       string
	TextOnPrimary string
	Secondary     string
	Accent        string
	Text          string
	TextMuted     string
	TextDisabled  string
	Border        string
	Success       string
	Error         string
	Warning       string
	Info          string

	AddBg         string
	DelBg         string
	Glow          string
	Glow2         string
	PrimaryTint   string
	SecondaryTint string
	InfoTint      string
	BorderSoft    string
	Shadow        string

	// Syntax token hues derived directly from the theme palette.
	SynKeyword string
	SynFunc    string
	SynString  string
	SynType    string
	SynNumber  string
	SynComment string
	SynTag     string
	SynAttr    string
	SynOp      string
}

type themeMeta struct {
	label    string
	desc     string
	featured bool
}

var themeOrder = []string{
	"lantern",
	"washi",
	"kintsugi",
	"patina",
	"bonsai",
	"moonstone",
	"garnet",
	"amethyst",
	"alpenglow",
	"dotonbori",
	"night-city",
	"skyline",
}

var themeCatalog = map[string]themeMeta{
	"lantern":    {label: "Lantern", desc: "Indigo night, lantern amber, river cyan", featured: true},
	"washi":      {label: "Washi", desc: "Mulberry paper, sumi ink, vermilion seal", featured: true},
	"kintsugi":   {label: "Kintsugi", desc: "Glazed charcoal, gold seams, indigo glaze", featured: true},
	"patina":     {label: "Patina", desc: "Oxidized verdigris, turquoise, copper", featured: true},
	"bonsai":     {label: "Bonsai", desc: "Forest charcoal, fresh sage, fired copper", featured: true},
	"moonstone":  {label: "Moonstone", desc: "Blue slate, moonlit lavender, sea glass", featured: true},
	"garnet":     {label: "Garnet", desc: "Dark burgundy, antique rose, champagne", featured: false},
	"amethyst":   {label: "Amethyst", desc: "Violet dusk, amethyst, clear sky", featured: false},
	"alpenglow":  {label: "Alpenglow", desc: "Polar midnight, horizon coral, glacier cyan", featured: false},
	"dotonbori":  {label: "Dotonbori", desc: "Osaka night street, yuzu gold, neon turquoise", featured: false},
	"night-city": {label: "Night City", desc: "Midnight asphalt, holosign magenta, cyber cyan", featured: false},
	"skyline":    {label: "Skyline", desc: "Steel-graphite night, ice blue, window gold", featured: false},
}

func loadThemes() ([]ThemeSpec, map[string]ThemeSpec) {
	raw := app.AsideThemes()
	byName := make(map[string]t.ThemeData, len(raw))
	for _, th := range raw {
		byName[th.Name] = th
	}

	seen := make(map[string]bool, len(raw))
	ordered := make([]t.ThemeData, 0, len(raw))
	for _, name := range themeOrder {
		if th, ok := byName[name]; ok {
			ordered = append(ordered, th)
			seen[name] = true
		}
	}
	for _, th := range raw {
		if !seen[th.Name] {
			ordered = append(ordered, th)
		}
	}

	specs := make([]ThemeSpec, 0, len(ordered))
	specMap := make(map[string]ThemeSpec, len(ordered))
	for _, th := range ordered {
		spec := buildThemeSpec(th)
		specs = append(specs, spec)
		specMap[spec.Name] = spec
	}
	return specs, specMap
}

func buildThemeSpec(th t.ThemeData) ThemeSpec {
	meta, ok := themeCatalog[th.Name]
	if !ok {
		meta = themeMeta{
			label: titleCaseTheme(th.Name),
			desc:  "Built-in Aside theme",
		}
	}

	onPrimary := th.TextOnPrimary
	if !onPrimary.IsSet() {
		onPrimary = th.Primary.AutoText()
	}

	glowAlpha := 0.14
	glow2Alpha := 0.09
	primaryTintAlpha := 0.13
	secondaryTintAlpha := 0.12
	borderSoftAlpha := 0.55
	shadow := "0 20px 54px rgba(0, 0, 0, 0.36)"
	if th.IsLight {
		glowAlpha = 0.08
		glow2Alpha = 0.06
		primaryTintAlpha = 0.10
		secondaryTintAlpha = 0.09
		borderSoftAlpha = 0.72
		shadow = "0 18px 46px rgba(48, 42, 36, 0.12)"
	}

	// Derive syntax colors directly from theme hues.
	synKw := th.Accent
	synFn := th.Secondary
	synStr := th.Success
	synType := th.Primary
	synNum := th.Warning
	synTag := th.Primary
	synAttr := th.Info
	synOp := th.TextMuted
	if th.IsLight {
		synOp = th.TextMuted
	}

	return ThemeSpec{
		Name:          th.Name,
		Label:         meta.label,
		Description:   meta.desc,
		IsLight:       th.IsLight,
		Featured:      meta.featured,
		Background:    th.Background.Hex(),
		Surface:       th.Surface.Hex(),
		Surface2:      th.Surface2.Hex(),
		Surface3:      th.Surface3.Hex(),
		SurfaceHover:  th.SurfaceHover.Hex(),
		Primary:       th.Primary.Hex(),
		TextOnPrimary: onPrimary.Hex(),
		Secondary:     th.Secondary.Hex(),
		Accent:        th.Accent.Hex(),
		Text:          th.Text.Hex(),
		TextMuted:     th.TextMuted.Hex(),
		TextDisabled:  th.TextDisabled.Hex(),
		Border:        th.Border.Hex(),
		Success:       th.Success.Hex(),
		Error:         th.Error.Hex(),
		Warning:       th.Warning.Hex(),
		Info:          th.Info.Hex(),
		AddBg:         rgbaCSS(th.Success, 0.12),
		DelBg:         rgbaCSS(th.Error, 0.12),
		Glow:          rgbaCSS(th.Primary, glowAlpha),
		Glow2:         rgbaCSS(th.Secondary, glow2Alpha),
		PrimaryTint:   rgbaCSS(th.Primary, primaryTintAlpha),
		SecondaryTint: rgbaCSS(th.Secondary, secondaryTintAlpha),
		InfoTint:      rgbaCSS(th.Info, 0.16),
		BorderSoft:    rgbaCSS(th.Border, borderSoftAlpha),
		Shadow:        shadow,
		SynKeyword:    synKw.Hex(),
		SynFunc:       synFn.Hex(),
		SynString:     synStr.Hex(),
		SynType:       synType.Hex(),
		SynNumber:     synNum.Hex(),
		SynComment:    th.TextMuted.Hex(),
		SynTag:        synTag.Hex(),
		SynAttr:       synAttr.Hex(),
		SynOp:         synOp.Hex(),
	}
}

func rgbaCSS(c t.Color, alpha float64) string {
	r, g, b := c.RGB()
	return fmt.Sprintf("rgba(%d, %d, %d, %.2f)", r, g, b, alpha)
}

func titleCaseTheme(name string) string {
	parts := strings.Split(name, "-")
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}

func renderThemesCSS(themes []ThemeSpec) string {
	defaultName := app.DefaultThemeName()
	var b strings.Builder
	b.WriteString("/* Generated directly from internal/app/aside_themes.go — do not edit by hand. */\n\n")

	for _, th := range themes {
		selector := fmt.Sprintf(`[data-theme="%s"]`, th.Name)
		if th.Name == defaultName {
			selector = fmt.Sprintf(":root, %s", selector)
		}
		scheme := "dark"
		if th.IsLight {
			scheme = "light"
		}
		fmt.Fprintf(&b, "%s {\n", selector)
		fmt.Fprintf(&b, "  color-scheme: %s;\n", scheme)
		fmt.Fprintf(&b, "  --bg: %s;\n", th.Background)
		fmt.Fprintf(&b, "  --surface: %s;\n", th.Surface)
		fmt.Fprintf(&b, "  --surface2: %s;\n", th.Surface2)
		fmt.Fprintf(&b, "  --surface3: %s;\n", th.Surface3)
		fmt.Fprintf(&b, "  --hover: %s;\n", th.SurfaceHover)
		fmt.Fprintf(&b, "  --primary: %s;\n", th.Primary)
		fmt.Fprintf(&b, "  --on-primary: %s;\n", th.TextOnPrimary)
		fmt.Fprintf(&b, "  --secondary: %s;\n", th.Secondary)
		fmt.Fprintf(&b, "  --accent: %s;\n", th.Accent)
		fmt.Fprintf(&b, "  --text: %s;\n", th.Text)
		fmt.Fprintf(&b, "  --muted: %s;\n", th.TextMuted)
		fmt.Fprintf(&b, "  --disabled: %s;\n", th.TextDisabled)
		fmt.Fprintf(&b, "  --border: %s;\n", th.Border)
		fmt.Fprintf(&b, "  --border-soft: %s;\n", th.BorderSoft)
		fmt.Fprintf(&b, "  --success: %s;\n", th.Success)
		fmt.Fprintf(&b, "  --error: %s;\n", th.Error)
		fmt.Fprintf(&b, "  --warning: %s;\n", th.Warning)
		fmt.Fprintf(&b, "  --info: %s;\n", th.Info)
		fmt.Fprintf(&b, "  --add-bg: %s;\n", th.AddBg)
		fmt.Fprintf(&b, "  --del-bg: %s;\n", th.DelBg)
		fmt.Fprintf(&b, "  --glow: %s;\n", th.Glow)
		fmt.Fprintf(&b, "  --glow2: %s;\n", th.Glow2)
		fmt.Fprintf(&b, "  --primary-tint: %s;\n", th.PrimaryTint)
		fmt.Fprintf(&b, "  --secondary-tint: %s;\n", th.SecondaryTint)
		fmt.Fprintf(&b, "  --info-tint: %s;\n", th.InfoTint)
		fmt.Fprintf(&b, "  --shadow: %s;\n", th.Shadow)
		fmt.Fprintf(&b, "  --syn-kw: %s;\n", th.SynKeyword)
		fmt.Fprintf(&b, "  --syn-fn: %s;\n", th.SynFunc)
		fmt.Fprintf(&b, "  --syn-str: %s;\n", th.SynString)
		fmt.Fprintf(&b, "  --syn-type: %s;\n", th.SynType)
		fmt.Fprintf(&b, "  --syn-num: %s;\n", th.SynNumber)
		fmt.Fprintf(&b, "  --syn-cmt: %s;\n", th.SynComment)
		fmt.Fprintf(&b, "  --syn-tag: %s;\n", th.SynTag)
		fmt.Fprintf(&b, "  --syn-attr: %s;\n", th.SynAttr)
		fmt.Fprintf(&b, "  --syn-op: %s;\n", th.SynOp)
		b.WriteString("}\n\n")
	}
	return b.String()
}
