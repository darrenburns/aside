package app

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	t "github.com/darrenburns/terma"
)

type footerLeftKind int

const (
	footerLeftNone footerLeftKind = iota
	footerLeftJump
	footerLeftDraftOpen
	footerLeftAnchor
	footerLeftInfo
)

type footerLeftState struct {
	kind   footerLeftKind
	text   string
	action func()
}

type footerHint struct {
	key    string
	label  string
	action func()
}

func footerKey(key string) string {
	switch strings.ToLower(key) {
	case "ctrl+enter":
		return "^Enter"
	case "escape":
		return "Esc"
	case "enter":
		return "Enter"
	case "shift+enter":
		return "Shift+Enter"
	case "shift+up":
		return "Shift+↑"
	case "shift+down":
		return "Shift+↓"
	case "up":
		return "↑"
	case "down":
		return "↓"
	case "left":
		return "←"
	case "right":
		return "→"
	case "backspace":
		return "Backspace"
	case " ", "space":
		return "Space"
	}
	if strings.HasPrefix(strings.ToLower(key), "ctrl+") {
		return t.FormatKeyCaret(key)
	}
	return key
}

func formatHintKeys(keys []string) string {
	switch len(keys) {
	case 0:
		return ""
	case 1:
		return footerKey(keys[0])
	case 2:
		a, b := keys[0], keys[1]
		switch {
		case (a == "j" && b == "k") || (a == "k" && b == "j"):
			return "j/k"
		case (a == "h" && b == "l") || (a == "l" && b == "h"):
			return "h/l"
		case (a == "[" && b == "]") || (a == "]" && b == "["):
			return "[/]"
		case (a == "n" && b == "p") || (a == "p" && b == "n"):
			return "n/p"
		case (a == "up" && b == "down") || (a == "down" && b == "up"):
			return "↑/↓"
		case (a == "left" && b == "right") || (a == "right" && b == "left"):
			return "←/→"
		case (a == "shift+up" && b == "shift+down") || (a == "shift+down" && b == "shift+up"):
			return "Shift+↑/↓"
		case (a == "ctrl+u" && b == "ctrl+d") || (a == "ctrl+d" && b == "ctrl+u"):
			return "^u/^d"
		}
	case 4:
		has := map[string]bool{}
		for _, k := range keys {
			has[k] = true
		}
		if has["left"] && has["right"] && has["h"] && has["l"] {
			return "←/→"
		}
	}
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = footerKey(k)
	}
	return strings.Join(parts, "/")
}

func activeKeybind(binds []t.Keybind, key string) (t.Keybind, bool) {
	for _, kb := range binds {
		if kb.Key == key {
			return kb, true
		}
	}
	return t.Keybind{}, false
}

func hasActiveKeybind(binds []t.Keybind, key string) bool {
	_, ok := activeKeybind(binds, key)
	return ok
}

func normalizeFooterLabel(name string) string {
	switch name {
	case "Move divider left", "Move divider right", "Move divider up", "Move divider down":
		return "resize"
	case "Exit divider":
		return "done"
	default:
		return name
	}
}

func groupClickAction(binds []t.Keybind, label string) func() {
	if len(binds) == 0 {
		return nil
	}
	if len(binds) == 1 {
		return binds[0].Action
	}
	if len(binds) == 2 {
		a, b := binds[0].Key, binds[1].Key
		switch {
		case a == "[" && b == "]":
			return binds[1].Action
		case a == "]" && b == "[":
			return binds[0].Action
		case a == "n" && b == "p":
			return binds[0].Action
		case a == "p" && b == "n":
			return binds[1].Action
		case (a == "j" && b == "k") || (a == "k" && b == "j"),
			(a == "up" && b == "down") || (a == "down" && b == "up"),
			(a == "left" && b == "right") || (a == "right" && b == "left"),
			(a == "shift+up" && b == "shift+down") || (a == "shift+down" && b == "shift+up"),
			(a == "ctrl+u" && b == "ctrl+d") || (a == "ctrl+d" && b == "ctrl+u"):
			return nil
		case ((a == "h" && b == "l") || (a == "l" && b == "h")) && label == "fold":
			return nil
		}
	}
	if label == "resize" {
		return nil
	}
	return binds[0].Action
}

func footerHintsFromKeybinds(binds []t.Keybind, skipKeys map[string]bool) []footerHint {
	type hintGroup struct {
		label string
		keys  []string
		binds []t.Keybind
	}
	var groups []hintGroup
	byLabel := map[string]int{}
	seenKeys := map[string]bool{}
	for _, kb := range binds {
		if kb.Hidden || kb.Name == "" || seenKeys[kb.Key] || skipKeys[kb.Key] {
			continue
		}
		// Terma's Jumper adds a global ctrl+o Jump keybind and TextArea adds a
		// visible Enter Newline keybind; keep both out of Aside's curated strip.
		if (kb.Key == "ctrl+o" && kb.Name == "Jump") || (kb.Key == "enter" && kb.Name == "Newline") {
			continue
		}
		seenKeys[kb.Key] = true
		label := normalizeFooterLabel(kb.Name)
		if idx, ok := byLabel[label]; ok {
			groups[idx].keys = append(groups[idx].keys, kb.Key)
			groups[idx].binds = append(groups[idx].binds, kb)
		} else {
			byLabel[label] = len(groups)
			groups = append(groups, hintGroup{
				label: label,
				keys:  []string{kb.Key},
				binds: []t.Keybind{kb},
			})
		}
	}
	hints := make([]footerHint, 0, len(groups))
	for _, g := range groups {
		hints = append(hints, footerHint{
			key:    formatHintKeys(g.keys),
			label:  g.label,
			action: groupClickAction(g.binds, g.label),
		})
	}
	return hints
}

func formatSelectionAnchor(anchor ReviewAnchor) string {
	if anchor.IsFile() {
		return "FILE"
	}
	if anchor.Side == "both" {
		return anchor.Label()
	}
	side := strings.ToUpper(anchor.Side)
	if anchor.Start == anchor.End {
		return fmt.Sprintf("%s L%d · 1 line", side, anchor.Start)
	}
	count := anchor.End - anchor.Start + 1
	return fmt.Sprintf("%s L%d–%d · %d lines", side, anchor.Start, anchor.End, count)
}

// asideStatusBar is a single-line footer whose contextual hints and docked
// right-hand CTAs (^r Refresh / shimmering Refreshing, f Submit (N), and
// permanent ^p Commands) derive directly from Terma's ActiveKeybinds() (and
// capturing overlays such as Jump mode and the command palette).
type asideStatusBar struct {
	app *Aside
}

func (s asideStatusBar) Build(ctx t.BuildContext) t.Widget {
	a := s.app
	theme := ctx.Theme()

	// Subscribe unconditionally to focus and active keybinds so every focus or
	// selection transition keeps the footer truthful in both live runs and snapshots.
	focused := ctx.Focused()
	focusedID := ""
	if id, ok := focused.(t.Identifiable); ok {
		focusedID = id.WidgetID()
	}
	active := ctx.ActiveKeybinds()

	paletteOpen := a.palette.Visible.Get()
	switcherOpen := a.switcher.Visible.Get()
	overlayOpen := paletteOpen || switcherOpen
	jumpActive := a.jump != nil && a.jump.IsActive()
	editing := a.editing.Get()
	composerBlurred := editing && !overlayOpen && !composerHasFocus(ctx)

	// Single-pass test renders with a bare FocusManager (no SetRootWidget or
	// SetFocusables) return no active keybinds; fall back to the local provider
	// so those renders still display truthful hints.
	if focused == nil && len(active) == 0 && !overlayOpen && !jumpActive {
		if editing {
			active = inlineComposer{app: a}.Keybinds()
		} else {
			active = a.Keybinds()
		}
	}

	skipKeys := map[string]bool{"ctrl+p": true}
	var rightWidgets []t.Widget

	if a.isRefreshingActive() && !a.standby() {
		rightWidgets = append(rightWidgets, t.Text{
			ID:      "aside-refreshing",
			Content: "Refreshing",
			Style: t.Style{
				Padding:         t.EdgeInsetsXY(1, 0),
				BackgroundColor: theme.InfoBg,
				ForegroundColor: t.Shimmer{
					State:     a.refreshShimmer,
					Base:      theme.InfoText.Blend(theme.InfoBg, .35),
					Highlight: theme.Text,
					BandWidth: 5,
				},
				Bold: true,
			},
		})
	} else if a.activeStale() && !a.standby() && !editing && !overlayOpen && (jumpActive || hasActiveKeybind(active, "ctrl+r")) {
		skipKeys["ctrl+r"] = true
		if jumpActive {
			// Keep aside-stale mounted (dimmed) during Jump mode so static target "5"
			// can still label and trigger refresh without claiming ^r fires directly.
			rightWidgets = append(rightWidgets, t.Text{
				ID:      "aside-stale",
				Content: footerKey("ctrl+r") + " Refresh",
				Style:   t.Style{Padding: t.EdgeInsetsXY(1, 0), BackgroundColor: theme.Surface3, ForegroundColor: theme.TextDisabled, Bold: true},
			})
		} else {
			refreshBtn := t.Label(footerKey("ctrl+r")+" Refresh", t.LabelInfo, theme)
			refreshBtn.ID = "aside-stale"
			refreshBtn.Style.Bold = true
			refreshBtn.Style.Pointer = t.PointerPointer
			refreshBtn.Click = func(t.MouseEvent) { a.refresh() }
			rightWidgets = append(rightWidgets, refreshBtn)
		}
	}

	var activeSubmit *submitFeedback
	if pending := pendingSubmitCount(a.review); pending > 0 && !editing && !a.standby() && !overlayOpen && (jumpActive || hasActiveKeybind(active, "f")) {
		skipKeys["f"] = true
		if jumpActive {
			rightWidgets = append(rightWidgets, t.Text{
				ID:      "aside-submit-cta",
				Content: fmt.Sprintf("f Submit (%d)", pending),
				Style:   t.Style{Padding: t.EdgeInsetsXY(1, 0), BackgroundColor: theme.Surface3, ForegroundColor: theme.TextDisabled, Bold: true},
			})
		} else {
			submitBtn := t.Label(fmt.Sprintf("f Submit (%d)", pending), t.LabelWarning, theme)
			submitBtn.ID = "aside-submit-cta"
			submitBtn.Style.Bold = true
			submitBtn.Style.Pointer = t.PointerPointer
			submitBtn.Click = func(t.MouseEvent) { a.exportFeedback() }
			rightWidgets = append(rightWidgets, submitBtn)
		}
	} else if fb := a.activeSubmitFeedback(); fb != nil && !editing && !a.standby() {
		activeSubmit = fb
		tw := a.termWidth.Get()
		narrow := tw > 0 && tw < 76
		rightWidgets = append(rightWidgets, newSubmitFeedbackPill(a, fb, theme, narrow))
	}

	palBind, palOK := activeKeybind(active, "ctrl+p")
	paletteDimmed := jumpActive || overlayOpen || !palOK || palBind.Name != "Commands"
	palKeyColor, palTextColor := theme.Primary, theme.Text
	if paletteDimmed {
		palKeyColor, palTextColor = theme.TextDisabled, theme.TextDisabled
	}
	palSpans := []t.Span{t.StyledSpan(footerKey("ctrl+p"), t.SpanStyle{Foreground: palKeyColor, Bold: true})}
	if tw := a.termWidth.Get(); tw == 0 || tw >= 58 {
		palSpans = append(palSpans, t.ColorSpan(" Commands", palTextColor))
	}
	palBtn := t.Text{
		ID:    "aside-footer-palette",
		Spans: palSpans,
		Style: t.Style{Padding: t.EdgeInsetsXY(1, 0), BackgroundColor: theme.Surface3},
	}
	if !paletteDimmed {
		palBtn.Click = func(t.MouseEvent) { a.openPalette() }
		palBtn.Style.Pointer = t.PointerPointer
	}
	rightWidgets = append(rightWidgets, palBtn)

	leftState, hints := a.footerContent(focusedID, active, skipKeys, jumpActive, paletteOpen, switcherOpen, composerBlurred)

	slot := footerHintsSlot{
		Text: t.Text{
			Content: " ",
			Style:   t.Style{Width: t.Flex(1), Height: t.Cells(1), BackgroundColor: theme.Surface2},
		},
		app:       a,
		theme:     theme,
		leftState: leftState,
		hints:     hints,
		submit:    activeSubmit,
	}
	slot.Text.Click = slot.handleClick
	children := make([]t.Widget, 0, 1+len(rightWidgets))
	children = append(children, slot)
	children = append(children, rightWidgets...)
	return t.Row{
		ID:       "aside-footer",
		Style:    t.Style{Width: t.Flex(1), Height: t.Cells(1), BackgroundColor: theme.Surface2},
		Children: children,
	}
}

func (a *Aside) footerContent(focusedID string, active []t.Keybind, skipKeys map[string]bool, jumpActive, paletteOpen, switcherOpen, composerBlurred bool) (footerLeftState, []footerHint) {
	if jumpActive {
		label := "Jump"
		typed := a.jump.Typed()
		if typed != "" {
			label = "Jump · " + typed
		}
		hints := []footerHint{{key: "a–z / 0–9", label: "jump"}}
		if typed != "" {
			hints = append(hints, footerHint{key: "Backspace", label: "undo"})
		}
		hints = append(hints, footerHint{key: "Esc", label: "cancel", action: a.deactivateJump})
		return footerLeftState{kind: footerLeftJump, text: label}, hints
	}

	if paletteOpen {
		escLabel := "close"
		escAction := func() { a.dismissPalette(); a.palette.Close() }
		if a.paletteNested.Get() || a.palette.IsNested() {
			escLabel = "back"
			escAction = func() {
				a.palette.PopLevel()
				a.paletteNested.Set(a.palette.IsNested())
			}
		}
		return footerLeftState{}, []footerHint{
			{key: "↑/↓", label: "navigate"},
			{key: "Enter", label: "select"},
			{key: "Esc", label: escLabel, action: escAction},
		}
	}

	if switcherOpen {
		return footerLeftState{}, []footerHint{
			{key: "↑/↓", label: "navigate"},
			{key: "Enter", label: "switch"},
			{key: "Esc", label: "close", action: func() { a.switcher.Close() }},
		}
	}

	left := a.footerLeftStatus(focusedID, composerBlurred)
	return left, footerHintsFromKeybinds(active, skipKeys)
}

func (a *Aside) footerLeftStatus(focusedID string, composerBlurred bool) footerLeftState {
	if a.editing.Get() {
		if composerBlurred {
			return footerLeftState{kind: footerLeftDraftOpen, text: "Draft open", action: a.refocusComposer}
		}
		return footerLeftState{}
	}
	if a.standby() {
		return footerLeftState{}
	}
	switch focusedID {
	case diffSearchID:
		if len(a.searchMatches) > 0 {
			return footerLeftState{kind: footerLeftInfo, text: fmt.Sprintf("Match %d/%d", a.searchIndex+1, len(a.searchMatches))}
		}
		if a.diffSearch.GetText() != "" {
			return footerLeftState{kind: footerLeftInfo, text: "No matches"}
		}
		return footerLeftState{}
	case jumpLineID:
		return footerLeftState{kind: footerLeftInfo, text: "line or old:N"}
	case filterID:
		if a.filter.GetText() != "" {
			if len(a.paths) == 0 {
				return footerLeftState{kind: footerLeftInfo, text: "No matches"}
			}
			return footerLeftState{kind: footerLeftInfo, text: fmt.Sprintf("%d %s", len(a.paths), pluralize(len(a.paths), "file", "files"))}
		}
		return footerLeftState{}
	}
	if _, discarding := a.activeDiscardThread(); discarding {
		return footerLeftState{}
	}
	if !a.showingOverview() && a.active != "" && a.view != nil {
		if anchor, err := a.selectionAnchor(); err == nil {
			return footerLeftState{kind: footerLeftAnchor, text: formatSelectionAnchor(anchor), action: a.beginComment}
		}
	}
	return footerLeftState{}
}

type footerHitRegion struct {
	start, end int
	action     func()
}

type footerHintsSlot struct {
	t.Text
	app       *Aside
	theme     t.ThemeData
	leftState footerLeftState
	hints     []footerHint
	submit    *submitFeedback
}

func (f footerHintsSlot) Build(t.BuildContext) t.Widget {
	return f
}

func (f footerHintsSlot) OnLayout(_ t.BuildContext, metrics t.LayoutMetrics) {
	if f.app != nil {
		f.app.footerHintsWidth = metrics.Box().ContentWidth()
	}
}

func (f footerHintsSlot) leftStateStart() int {
	switch f.leftState.kind {
	case footerLeftJump, footerLeftDraftOpen:
		return 0
	default:
		return 1
	}
}

func (f footerHintsSlot) hitRegions(maxWidth int) []footerHitRegion {
	var regions []footerHitRegion
	x := f.leftStateStart()
	if f.leftState.kind != footerLeftNone {
		switch f.leftState.kind {
		case footerLeftJump, footerLeftDraftOpen:
			pill := " " + singleLine(f.leftState.text) + " "
			if maxWidth > 0 && ansi.StringWidth(pill) > maxWidth {
				pill = ansi.Truncate(pill, maxWidth, "…")
			}
			w := ansi.StringWidth(pill)
			if f.leftState.action != nil && w > 0 {
				regions = append(regions, footerHitRegion{start: x, end: x + w, action: f.leftState.action})
			}
			x += w + 2
		case footerLeftAnchor, footerLeftInfo:
			txt := singleLine(f.leftState.text)
			if maxWidth > 0 {
				avail := max(0, maxWidth-x-1)
				if avail == 0 {
					return regions
				}
				txt = ansi.Truncate(txt, avail, "…")
			}
			w := ansi.StringWidth(txt)
			if f.leftState.action != nil && w > 0 {
				regions = append(regions, footerHitRegion{start: x, end: x + w, action: f.leftState.action})
			}
			x += w
			if len(f.hints) > 0 && (maxWidth <= 0 || x+3 < maxWidth) {
				x += 3 // " │ "
			}
		}
	}
	for _, h := range f.hints {
		w := ansi.StringWidth(h.key) + 1 + ansi.StringWidth(h.label)
		if maxWidth > 0 && x+w > maxWidth-1 {
			break
		}
		if h.action != nil {
			regions = append(regions, footerHitRegion{start: x, end: x + w, action: h.action})
		}
		x += w + 2
	}
	return regions
}

func (f footerHintsSlot) handleClick(ev t.MouseEvent) {
	maxWidth := 0
	if f.app != nil {
		maxWidth = f.app.footerHintsWidth
	}
	for _, r := range f.hitRegions(maxWidth) {
		if ev.LocalX >= r.start && ev.LocalX < r.end {
			r.action()
			return
		}
	}
}

func (f footerHintsSlot) Render(ctx *t.RenderContext) {
	theme := f.theme
	ctx.FillRect(0, 0, ctx.Width, 1, theme.Surface2)
	if ctx.Width <= 0 {
		return
	}
	paintSubmitFooterBg(ctx, theme, f.submit)
	x := f.leftStateStart()
	switch f.leftState.kind {
	case footerLeftJump:
		pill := " " + singleLine(f.leftState.text) + " "
		if ansi.StringWidth(pill) > ctx.Width {
			pill = ansi.Truncate(pill, ctx.Width, "…")
		}
		ctx.DrawStyledText(x, 0, pill, t.Style{ForegroundColor: theme.TextOnAccent, BackgroundColor: theme.Accent, Bold: true})
		x += ansi.StringWidth(pill) + 2
	case footerLeftDraftOpen:
		pill := " " + singleLine(f.leftState.text) + " "
		if ansi.StringWidth(pill) > ctx.Width {
			pill = ansi.Truncate(pill, ctx.Width, "…")
		}
		ctx.DrawStyledText(x, 0, pill, t.Style{ForegroundColor: theme.WarningText, BackgroundColor: theme.WarningBg, Bold: true})
		x += ansi.StringWidth(pill) + 2
	case footerLeftAnchor, footerLeftInfo:
		avail := max(0, ctx.Width-x-1)
		if avail > 0 {
			txt := ansi.Truncate(singleLine(f.leftState.text), avail, "…")
			style := t.Style{ForegroundColor: theme.TextMuted}
			if f.leftState.kind == footerLeftAnchor {
				style = t.Style{ForegroundColor: theme.Secondary, Bold: true}
			}
			ctx.DrawStyledText(x, 0, txt, style)
			x += ansi.StringWidth(txt)
			if len(f.hints) > 0 && x+3 < ctx.Width {
				ctx.DrawStyledText(x, 0, " │ ", t.Style{ForegroundColor: theme.TextDisabled})
				x += 3
			}
		}
	}

	for _, h := range f.hints {
		kw := ansi.StringWidth(h.key)
		lw := ansi.StringWidth(h.label)
		total := kw + 1 + lw
		if x+total > ctx.Width-1 {
			break
		}
		ctx.DrawStyledText(x, 0, h.key, t.Style{ForegroundColor: theme.Primary, Bold: true})
		x += kw
		ctx.DrawStyledText(x, 0, " "+h.label, t.Style{ForegroundColor: theme.TextMuted})
		x += 1 + lw + 2
	}
}
