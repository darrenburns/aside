package app

import (
	"strings"

	t "github.com/darrenburns/terma"
)

// cardFrame places a comment card or resolved bar flush across the full width
// of the code it sits between, on the plain background.
func cardFrame(theme t.ThemeData, card t.Widget, lead t.Widget) t.Widget {
	return t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto, BackgroundColor: theme.Background}, Children: []t.Widget{lead, t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Children: []t.Widget{card}}}}
}

// labelButton wraps a Terma Button so its focused Enter keybind carries the
// button's own label rather than the generic "Press" hint.
type labelButton struct {
	t.Button
}

func (b labelButton) Keybinds() []t.Keybind {
	label := strings.ToLower(b.Label)
	return []t.Keybind{
		{Key: "enter", Name: label, Action: b.OnPress},
		{Key: " ", Name: label, Hidden: true, Action: b.OnPress},
	}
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
	label := strings.ToLower(b.Label)
	binds := []t.Keybind{
		{Key: "enter", Name: label, Action: b.OnPress},
		{Key: " ", Name: label, Hidden: true, Action: b.OnPress},
	}
	if b.Key != "" && b.Key != "enter" && b.Key != " " {
		binds = append(binds, t.Keybind{Key: b.Key, Name: label, Action: b.OnPress})
	}
	return binds
}
