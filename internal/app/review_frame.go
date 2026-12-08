package app

import t "github.com/darrenburns/terma"

// The same diagonal fill used in dvdev's unused diff space. The positioned
// backdrop takes its size from the real card, and never changes its hit targets.
type viewerEmptySpaceHatch struct {
	Style      t.Style
	Foreground t.ColorProvider
	FullFill   bool
}

func (v viewerEmptySpaceHatch) Build(t.BuildContext) t.Widget { return v }
func (v viewerEmptySpaceHatch) GetStyle() t.Style             { return v.Style }
func (v viewerEmptySpaceHatch) Render(ctx *t.RenderContext) {
	if ctx.Width <= 0 || ctx.Height <= 0 {
		return
	}
	clip := ctx.ClipBounds()
	startY := max(0, clip.Y-ctx.Y)
	endY := min(ctx.Height, clip.Y+clip.Height-ctx.Y)
	startX := max(0, clip.X-ctx.X)
	endX := min(ctx.Width, clip.X+clip.Width-ctx.X)
	if startY >= endY || startX >= endX {
		return
	}
	for y := startY; y < endY; y++ {
		if !v.FullFill && y >= 1 && ctx.Width >= 3 {
			// Rows below the top connector margin are covered by the opaque card
			// body except for the 1-cell side margins.
			if startX == 0 {
				ctx.DrawStyledText(0, y, sideEmptyHatchRune, t.Style{
					ForegroundColor: v.Foreground.ColorAt(ctx.Width, ctx.Height, 0, y),
					BackgroundColor: v.Style.BackgroundColor,
				})
			}
			if right := ctx.Width - 1; right >= startX && right < endX {
				ctx.DrawStyledText(right, y, sideEmptyHatchRune, t.Style{
					ForegroundColor: v.Foreground.ColorAt(ctx.Width, ctx.Height, right, y),
					BackgroundColor: v.Style.BackgroundColor,
				})
			}
			continue
		}
		for x := startX; x < endX; x++ {
			ctx.DrawStyledText(x, y, sideEmptyHatchRune, t.Style{
				ForegroundColor: v.Foreground.ColorAt(ctx.Width, ctx.Height, x, y),
				BackgroundColor: v.Style.BackgroundColor,
			})
		}
	}
}
func hatchGradient(theme t.ThemeData) t.ColorProvider {
	return t.NewGradient(theme.Background.Blend(theme.TextDisabled, .14), theme.Background.Blend(theme.Primary, .09)).WithAngle(45)
}
func hatchedFrame(theme t.ThemeData, card t.Widget, lead t.Widget) t.Widget {
	return t.Stack{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Children: []t.Widget{
		t.PositionedFill(viewerEmptySpaceHatch{Style: t.Style{BackgroundColor: theme.Background}, Foreground: hatchGradient(theme)}),
		t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Children: []t.Widget{lead, t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto, Padding: t.EdgeInsetsXY(1, 0)}, Children: []t.Widget{card}}}},
	}}
}

// A button keeps its normal Terma focus/mouse behavior and displays its own
// shortcut. The same shortcut works when the button itself has keyboard focus.
type shortcutButton struct {
	t.Button
	Shortcut, Key string
}

func (b shortcutButton) Build(ctx t.BuildContext) t.Widget {
	text := b.Button.Build(ctx).(t.Text)
	spans := text.Spans
	keyColor := ctx.Theme().TextMuted
	if ctx.IsFocused(b) || b.Variant == t.ButtonPrimary {
		keyColor = text.Style.ForegroundColor.ColorAt(1, 1, 0, 0)
	}
	text.Spans = append(spans[:len(spans)-1], t.StyledSpan("  "+b.Shortcut, t.SpanStyle{Foreground: keyColor}), spans[len(spans)-1])
	return text
}
func (b shortcutButton) Keybinds() []t.Keybind {
	return append(b.Button.Keybinds(), t.Keybind{Key: b.Key, Name: b.Label, Hidden: true, Action: b.OnPress})
}
