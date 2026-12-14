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
	if strings.EqualFold(key, "ctrl+enter") {
		return "^Enter"
	}
	if strings.HasPrefix(strings.ToLower(key), "ctrl+") {
		return t.FormatKeyCaret(key)
	}
	return key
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

// asideStatusBar is a single-line footer with contextual caret-shorthand hints
// on the left and docked action CTAs (^r Refresh / shimmering Refreshing,
// f Submit (N), and permanent ^p Commands) flush on the right.
type asideStatusBar struct {
	app *Aside
}

func (s asideStatusBar) Build(ctx t.BuildContext) t.Widget {
	a := s.app
	theme := ctx.Theme()
	composerBlurred := a.editing.Get() && !composerHasFocus(ctx)
	jumpActive := a.jump != nil && a.jump.IsActive()
	paletteDimmed := a.editing.Get() || jumpActive

	leftState, hints := a.footerContent(jumpActive, composerBlurred)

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
	} else if a.activeStale() && !a.standby() && !a.editing.Get() {
		refreshBtn := t.Label(footerKey("ctrl+r")+" Refresh", t.LabelInfo, theme)
		refreshBtn.ID = "aside-stale"
		refreshBtn.Style.Bold = true
		refreshBtn.Style.Pointer = t.PointerPointer
		refreshBtn.Click = func(t.MouseEvent) { a.refresh() }
		rightWidgets = append(rightWidgets, refreshBtn)
	}

	var activeSubmit *submitFeedback
	if pending := pendingSubmitCount(a.review); pending > 0 && !a.editing.Get() && !a.standby() {
		submitBtn := t.Label(fmt.Sprintf("f Submit (%d)", pending), t.LabelWarning, theme)
		submitBtn.ID = "aside-submit-cta"
		submitBtn.Style.Bold = true
		submitBtn.Style.Pointer = t.PointerPointer
		submitBtn.Click = func(t.MouseEvent) { a.exportFeedback() }
		rightWidgets = append(rightWidgets, submitBtn)
	} else if fb := a.activeSubmitFeedback(); fb != nil && !a.editing.Get() && !a.standby() {
		activeSubmit = fb
		tw := a.termWidth.Get()
		narrow := tw > 0 && tw < 76
		rightWidgets = append(rightWidgets, newSubmitFeedbackPill(a, fb, theme, narrow))
	}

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

	slot := footerHintsSlot{
		Text: t.Text{
			Content: " ",
			Style:   t.Style{Width: t.Flex(1), Height: t.Cells(1), BackgroundColor: theme.Surface2},
		},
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

func (a *Aside) footerContent(jumpActive, composerBlurred bool) (footerLeftState, []footerHint) {
	if jumpActive {
		label := "Jump"
		if typed := a.jump.Typed(); typed != "" {
			label = "Jump · " + typed
		}
		return footerLeftState{kind: footerLeftJump, text: label}, []footerHint{
			{key: "a–z / 0–9", label: "jump"},
			{key: "Backspace", label: "undo"},
			{key: "Esc", label: "cancel", action: a.deactivateJump},
		}
	}

	if a.editing.Get() {
		if composerBlurred {
			return footerLeftState{kind: footerLeftDraftOpen, text: "Draft open", action: a.refocusComposer}, []footerHint{
				{key: "Esc", label: "return to draft", action: a.refocusComposer},
				{key: footerKey("ctrl+s"), label: "save draft", action: a.saveComment},
			}
		}
		return footerLeftState{}, []footerHint{
			{key: footerKey("ctrl+s"), label: "save draft", action: a.saveComment},
			{key: footerKey("ctrl+enter"), label: "add & submit", action: a.saveAndSubmitComment},
			{key: "^u/^d", label: "scroll diff"},
			{key: "Esc", label: "cancel", action: a.cancelComment},
		}
	}

	if a.standby() {
		if len(a.worktrees) > 0 {
			return footerLeftState{}, []footerHint{
				{key: footerKey("ctrl+t"), label: "open review", action: a.openSwitcher},
				{key: "q", label: "quit", action: t.Quit},
			}
		}
		return footerLeftState{}, []footerHint{
			{key: "q", label: "quit", action: t.Quit},
		}
	}

	if a.searching.Get() {
		var left footerLeftState
		if len(a.searchMatches) > 0 {
			left = footerLeftState{kind: footerLeftInfo, text: fmt.Sprintf("Match %d/%d", a.searchIndex+1, len(a.searchMatches))}
		} else if a.diffSearch.GetText() != "" {
			left = footerLeftState{kind: footerLeftInfo, text: "No matches"}
		}
		return left, []footerHint{
			{key: "Enter", label: "next"},
			{key: "Shift+Enter", label: "prev"},
			{key: "Esc", label: "close", action: a.closeDiffSearch},
		}
	}

	if a.jumping.Get() {
		return footerLeftState{kind: footerLeftInfo, text: "line or old:N"}, []footerHint{
			{key: "Enter", label: "jump"},
			{key: "Esc", label: "cancel", action: a.closeJumpToLine},
		}
	}

	if a.discarding != "" {
		return footerLeftState{}, []footerHint{
			{key: "x", label: "confirm discard", action: a.discardDraft},
			{key: "Esc", label: "keep", action: func() { a.cancelDiscard() }},
		}
	}

	if !a.showingOverview() && a.active != "" && a.view != nil {
		if anchor, err := a.selectionAnchor(); err == nil {
			left := footerLeftState{kind: footerLeftAnchor, text: formatSelectionAnchor(anchor), action: a.beginComment}
			if a.cursorValid() && a.lineCursor {
				return left, []footerHint{
					{key: "c", label: "comment", action: a.beginComment},
					{key: "Shift+↑/↓", label: "extend"},
					{key: "Enter", label: "hunks", action: a.toggleCursorMode},
					{key: "y", label: "copy", action: a.copySelectionOrPath},
					{key: "Esc", label: "clear", action: a.escape},
				}
			}
			if a.cursorValid() {
				return left, []footerHint{
					{key: "c", label: "comment", action: a.beginComment},
					{key: "Enter", label: "lines", action: a.toggleCursorMode},
					{key: "y", label: "copy", action: a.copySelectionOrPath},
					{key: "Esc", label: "clear", action: a.escape},
				}
			}
			return left, []footerHint{
				{key: "c", label: "comment", action: a.beginComment},
				{key: "y", label: "copy", action: a.copySelectionOrPath},
				{key: "Esc", label: "clear", action: a.escape},
			}
		}
	}

	unread, _ := a.unreadElsewhere()

	if a.activeThread != "" {
		if thread, ok := a.threadData(a.activeThread); ok {
			draft := thread.hasDraft()
			outdated := thread.Anchor.Snapshot != a.review.Current
			outdatedShown := outdated && a.shownOutdated[thread.ID]
			untouchedGuide := isUntouchedGuideThread(a.review, thread)
			if stepIdx, stepTotal, _, _, ok := a.activeWalkthroughStepInfo(thread.ID); ok && a.navTab == navTabWalkthrough {
				editLabel, doneLabel := "reply", "resolve"
				if untouchedGuide {
					doneLabel = "done"
				}
				if draft {
					editLabel, doneLabel = "edit", "discard"
				}
				hints := []footerHint{
					{key: "[/]", label: fmt.Sprintf("step %d/%d", stepIdx+1, stepTotal), action: func() { a.nextThread(1) }},
					{key: "e", label: editLabel, action: a.replyOrEdit},
					{key: "x", label: doneLabel, action: a.resolveOrDiscard},
				}
				if outdated && !thread.Anchor.IsFile() && thread.Anchor.Quote != "" {
					lbl := "old code"
					if outdatedShown {
						lbl = "hide old"
					}
					hints = append(hints, footerHint{key: "O", label: lbl, action: a.toggleOutdatedCode})
				}
				hints = append(hints, footerHint{key: "T", label: "comments", action: a.toggleNavTab})
				return footerLeftState{}, hints
			}

			pos, total := a.threadPosition(thread.ID)
			editLabel, actionLabel := "reply", "resolve"
			if draft {
				editLabel, actionLabel = "edit", "discard"
			} else if thread.Status == "resolved" && !thread.PendingReopen {
				actionLabel = "reopen"
			}
			hints := []footerHint{
				{key: "[/]", label: fmt.Sprintf("threads (%d/%d)", pos, total), action: func() { a.nextThread(1) }},
				{key: "e", label: editLabel, action: a.replyOrEdit},
				{key: "x", label: actionLabel, action: a.resolveOrDiscard},
			}
			if outdated && !thread.Anchor.IsFile() && thread.Anchor.Quote != "" {
				lbl := "old code"
				if outdatedShown {
					lbl = "hide old"
				}
				hints = append(hints, footerHint{key: "O", label: lbl, action: a.toggleOutdatedCode})
			}
			if unread > 0 {
				hints = append(hints, footerHint{key: footerKey("ctrl+t"), label: "switch", action: a.openSwitcher})
			}
			return footerLeftState{}, hints
		}
	}

	if a.showingOverview() {
		if a.activeDir != "" {
			hints := []footerHint{
				{key: "Enter", label: "open", action: func() { a.openDirFirstFile(a.activeDir) }},
				{key: "m", label: "seen", action: a.markSeen},
				{key: "/", label: "filter", action: a.openFilter},
				{key: "y", label: "copy path", action: a.copySelectionOrPath},
			}
			if unread > 0 || len(a.worktrees) > 1 {
				hints = append(hints, footerHint{key: footerKey("ctrl+t"), label: "switch", action: a.openSwitcher})
			}
			return footerLeftState{}, hints
		}
		if len(a.paths) > 0 {
			hints := []footerHint{
				{key: "Enter", label: "review", action: func() { a.nextFile(1) }},
				{key: "/", label: "filter", action: a.openFilter},
			}
			if a.reviewList.ItemCount() > 0 {
				hints = append(hints, footerHint{key: "o", label: "comments", action: a.focusReviewNavigator})
			}
			if unread > 0 || len(a.worktrees) > 1 {
				hints = append(hints, footerHint{key: footerKey("ctrl+t"), label: "switch", action: a.openSwitcher})
			}
			return footerLeftState{}, hints
		}
		hints := []footerHint{
			{key: "a", label: "all files", action: a.toggleAllFiles},
		}
		if !a.activeStale() && !a.isRefreshingActive() {
			hints = append(hints, footerHint{key: footerKey("ctrl+r"), label: "refresh", action: a.refresh})
		}
		if unread > 0 || len(a.worktrees) > 1 {
			hints = append(hints, footerHint{key: footerKey("ctrl+t"), label: "switch", action: a.openSwitcher})
		}
		return footerLeftState{}, hints
	}

	if a.showingBinaryPlaceholder() {
		seenLabel := "seen"
		if a.isSeen(a.active) {
			seenLabel = "unseen"
		}
		hints := []footerHint{
			{key: "C", label: "comment on file", action: a.beginFileComment},
			{key: "m", label: seenLabel, action: a.markSeen},
			{key: "n/p", label: "files", action: func() { a.nextFile(1) }},
			{key: "y", label: "copy path", action: a.copySelectionOrPath},
			{key: "/", label: "filter", action: a.openFilter},
		}
		if a.reviewList.ItemCount() > 0 {
			hints = append(hints, footerHint{key: "o", label: "comments", action: a.focusReviewNavigator})
		}
		if unread > 0 || len(a.worktrees) > 1 {
			hints = append(hints, footerHint{key: footerKey("ctrl+t"), label: "switch", action: a.openSwitcher})
		}
		return footerLeftState{}, hints
	}

	hints := []footerHint{
		{key: "j/k", label: "hunks"},
		{key: "c", label: "comment", action: a.beginComment},
		{key: "C", label: "file", action: a.beginFileComment},
		{key: "/", label: "filter", action: a.openFilter},
	}
	if a.reviewList.ItemCount() > 0 {
		hints = append(hints, footerHint{key: "o", label: "comments", action: a.focusReviewNavigator})
	}
	if unread > 0 || len(a.worktrees) > 1 {
		hints = append(hints, footerHint{key: footerKey("ctrl+t"), label: "switch", action: a.openSwitcher})
	}
	return footerLeftState{}, hints
}

func (a *Aside) threadPosition(id string) (pos, total int) {
	total = len(a.review.Threads)
	if nav := a.commentThreads(); len(nav) > 0 {
		for i, th := range nav {
			if th.ID == id {
				return i + 1, len(nav)
			}
		}
	}
	for i, th := range a.review.Threads {
		if th.ID == id {
			return i + 1, total
		}
	}
	return 0, total
}

type footerHitRegion struct {
	start, end int
	action     func()
}

type footerHintsSlot struct {
	t.Text
	theme     t.ThemeData
	leftState footerLeftState
	hints     []footerHint
	submit    *submitFeedback
}

func (f footerHintsSlot) Build(t.BuildContext) t.Widget {
	return f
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
			w := ansi.StringWidth(f.leftState.text) + 2
			if maxWidth > 0 && w > maxWidth {
				w = maxWidth
			}
			if f.leftState.action != nil && w > 0 {
				regions = append(regions, footerHitRegion{start: x, end: x + w, action: f.leftState.action})
			}
			x += w + 2
		case footerLeftAnchor, footerLeftInfo:
			w := ansi.StringWidth(f.leftState.text)
			if maxWidth > 0 && x+w > maxWidth {
				w = max(0, maxWidth-x)
			}
			if f.leftState.action != nil && w > 0 {
				regions = append(regions, footerHitRegion{start: x, end: x + w, action: f.leftState.action})
			}
			x += w + 3 // " │ "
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
	for _, r := range f.hitRegions(0) {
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
