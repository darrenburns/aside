package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	t "github.com/darrenburns/terma"
	"github.com/darrenburns/terma/fx"
)

type asideRoot struct {
	t.Stack
	app         *Aside
	pulseTarget *movedBlock
}

func (r asideRoot) Build(t.BuildContext) t.Widget { return r }
func (r asideRoot) ChildWidgets() []t.Widget      { return r.Children }
func (r asideRoot) OnLayout(_ t.BuildContext, metrics t.LayoutMetrics) {
	if w := r.app.workspace; w.waitingForText && !w.readingText && !r.app.hasCharSelection() && !r.app.selectionDragging() {
		t.Dispatch(func() {
			if w == r.app.workspace && w.waitingForText && !w.readingText && !r.app.hasCharSelection() && !r.app.selectionDragging() {
				r.app.renderActive(true)
				r.app.bump()
			}
		})
	}
	if p := r.app.writing; p != nil && p.finish != nil && !r.app.hasAnySelection() && !r.app.selectionDragging() {
		t.Dispatch(func() {
			if r.app.writing == p {
				r.app.finishWrites()
			}
		})
	}
	if ready := r.app.onReady; ready != nil {
		r.app.onReady = nil
		t.Dispatch(ready)
	}
	r.app.syncMovePulse(r.pulseTarget)
	w := metrics.Box().ContentWidth()
	if w > 0 && w != r.app.termWidth.Peek() {
		r.app.termWidth.Set(w)
	}
}

type fileCommentCount struct {
	open     int
	draft    int
	resolved int
	unread   int
}

func (a *Aside) fileCommentCounts() map[string]fileCommentCount {
	counts := map[string]fileCommentCount{}
	for _, thread := range a.review.Threads {
		if isUntouchedGuideThread(a.review, thread) {
			continue
		}
		c := counts[thread.Anchor.Path]
		switch {
		case !thread.Submitted:
			c.draft++
		case thread.resolvedForDisplay():
			c.resolved++
		default:
			c.open++
		}
		if a.isThreadUnread(thread) {
			c.unread++
		}
		counts[thread.Anchor.Path] = c
	}
	return counts
}

// scrollbarThumbColor keeps scrollbars part of the neutral chrome rather than
// flashing the vivid Primary accent, while still differentiating the pane that
// receives PgUp/PgDn from inactive panes.
func scrollbarThumbColor(theme t.ThemeData, active bool) t.Color {
	if !active {
		return theme.ScrollbarThumb
	}
	return theme.ScrollbarThumb.Blend(theme.Text, .30)
}

func (a *Aside) focusedWidgetID(ctx t.BuildContext) string {
	if a.palette.Visible.Get() || a.switcher.Visible.Get() {
		return ""
	}
	if id, ok := ctx.Focused().(t.Identifiable); ok {
		return id.WidgetID()
	}
	return ""
}

func viewerReceivesScrollKeys(focusedID string) bool {
	if focusedID == "" {
		return false
	}
	if focusedID == viewerScrollID || focusedID == viewerScrollViewID ||
		focusedID == editorID || focusedID == "aside-save-comment" ||
		focusedID == "aside-cancel-comment" || focusedID == "show-large-diff" ||
		strings.HasPrefix(focusedID, overviewFocusPrefix) ||
		strings.HasPrefix(focusedID, binaryFocusPrefix) {
		return true
	}
	for _, prefix := range []string{"reply-", "resolve-", "collapse-", "next-step-", "edit-", "discard-", "submit-", "collapsed-"} {
		if strings.HasPrefix(focusedID, prefix) {
			return true
		}
	}
	return false
}

func (a *Aside) Build(ctx t.BuildContext) t.Widget {
	_ = a.version.Get()
	a.focused = ctx.FocusedSignal()
	theme := ctx.Theme()
	var body t.Widget
	var pulseTarget *movedBlock
	if a.standby() {
		body = a.buildStandbyBody(theme)
	} else {
		// Keep the scrollbar part of the chrome while still showing whether
		// PgUp/PgDn keys scroll the viewer pane.
		thumb := scrollbarThumbColor(theme, viewerReceivesScrollKeys(a.focusedWidgetID(ctx)))
		var viewerTop []t.Widget
		// A clean tree's card already says so; the pane needs no title above it.
		if !a.showingCleanTree() {
			viewerTop = append(viewerTop, a.viewerTitle(theme))
		}
		if banner := a.buildRoundBanner(theme); banner != nil {
			viewerTop = append(viewerTop, banner)
		}
		if bar := a.buildViewerPromptBar(theme); bar != nil {
			viewerTop = append(viewerTop, bar)
		}
		var viewportChildren []t.Widget
		if a.showingOverview() {
			viewportChildren = []t.Widget{a.buildOverviewPane(ctx, theme, thumb)}
		} else {
			highlighted := a.highlightedMove()
			content := a.buildReviewContent(highlighted)
			if !a.reducedMotion && a.fileUnified != nil && a.fileUnified.hasMoves {
				if !a.palette.Visible.Get() && !a.switcher.Visible.Get() {
					pulseTarget = highlighted
				}
				// Keep the wrapper mounted across highlights so hovering
				// does not change the identity of the focused code widget.
				content = t.PaintLayer(content, a.paintMovePulse)
			}
			var scrollWidget t.Widget = t.Scrollable{
				ID:                  viewerScrollViewID,
				State:               a.scroll,
				ScrollbarThumbColor: thumb,
				MouseWheel:          a.handleViewerScrollableWheel,
				MouseDown:           func(t.MouseEvent) { a.clearOverscroll() },
				Style:               t.Style{Width: t.Flex(1), Height: t.Auto, MaxHeight: t.Percent(100)},
				Child:               content,
			}
			if a.cue.active(largeDiffCue, a.active) {
				scrollWidget = fx.Unveil{
					Cue:       a.cue.cue,
					Surface:   theme.Background,
					Direction: fx.RevealTopDown,
					Cascade:   0.25,
					EdgeTint:  theme.Primary,
					Child:     scrollWidget,
				}
			}
			if a.showingCenteredBinaryPlaceholder() {
				viewportChildren = []t.Widget{
					t.Column{
						MainAlign:  t.MainAxisCenter,
						CrossAlign: t.CrossAxisCenter,
						Style:      t.Style{Width: t.Flex(1), Height: t.Flex(1), BackgroundColor: theme.Background},
						Children:   []t.Widget{scrollWidget},
					},
				}
			} else {
				viewportChildren = []t.Widget{scrollWidget, t.Spacer{}}
			}
		}
		viewport := reviewViewport{Column: t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)}, Children: viewportChildren}, app: a}
		viewerBody := t.Stack{
			Style:      t.Style{Width: t.Flex(1), Height: t.Flex(1)},
			MouseWheel: a.handleViewerOverscrollWheel,
			Children: []t.Widget{
				viewport,
				t.Positioned{Top: t.IntPtr(0), Left: t.IntPtr(0), Right: t.IntPtr(0), Child: overscrollSlot{app: a, edge: overscrollTop}},
				t.Positioned{Bottom: t.IntPtr(0), Left: t.IntPtr(0), Right: t.IntPtr(0), Child: overscrollSlot{app: a, edge: overscrollBottom}},
			},
		}
		right := t.Dock{Top: viewerTop, Body: viewerBody}
		body = right
		if a.sidebarVisible.Get() {
			// The sidebar and its border are lit with the selected gradient
			// palette (or left plain when the gradient is off), as in Posting:
			// a stroke against the sidebar's edge that Terma tints on hover
			// and holds in the focus colour while dragging.
			sidebarBg, sidebarDivider := a.sidebarColors(theme)
			sidebar := t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Flex(1), Padding: t.EdgeInsets{Left: 1, Right: 1}, BackgroundColor: sidebarBg}, Children: []t.Widget{a.buildSidebar(ctx, theme)}}
			body = t.SplitPane{ID: "aside-split", DisableFocus: !a.dividerActive.Get(), State: a.split, Orientation: t.SplitHorizontal, MinPaneSize: 12, DividerSize: 1,
				DividerChar: "▏", DividerForeground: sidebarDivider, DividerFocusForeground: theme.Primary,
				DividerBackground: theme.Background, DividerFocusBackground: theme.Background,
				MouseUp:     func(t.MouseEvent) { a.persistUIPrefs() },
				OnExitFocus: func() { a.dividerActive.Set(false); a.persistUIPrefs(); t.RequestFocus(filesTreeID) },
				First:       sidebar, Second: right, Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)},
			}
		}
	}
	switcherWidth := 76
	toastWidth := 44
	if tw := a.termWidth.Get(); tw > 0 {
		switcherWidth = min(76, max(32, tw-4))
		toastWidth = min(44, max(24, tw-4))
	}
	var jumpState *t.JumpState
	if !a.palette.Visible.Get() && !a.switcher.Visible.Get() {
		jumpState = a.jump
	}
	menu := t.CommandPalette{ID: paletteID, State: a.palette, Position: t.FloatPositionTopCenter, Offset: t.Offset{Y: 1}, BackdropColor: t.Black.WithAlpha(.05), OnCursorChange: a.previewTheme, OnDismiss: a.dismissPalette}
	if level := a.palette.CurrentLevel(); a.paletteNested.Get() && level != nil && level.Title == sessionsTitle {
		menu.RenderItem = a.renderSwitcherItem(theme)
		menu.Style.Width = t.Cells(switcherWidth)
		menu.Placeholder = "Find a session…  Enter or double-click to open"
	}
	footer := []t.Widget{asideStatusBar{app: a}}
	return t.Jumper{
		State:      jumpState,
		Targets:    a.jumpTargets(),
		Dynamic:    true,
		LabelStyle: t.Style{Bold: true},
		Child: asideRoot{Stack: t.Stack{Style: t.Style{Width: t.Flex(1), Height: t.Flex(1), BackgroundColor: theme.Background}, Children: []t.Widget{
			t.Dock{Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)}, Top: []t.Widget{a.buildHeader(theme)}, Bottom: footer, Body: body},
			t.Toasts{ID: "aside-toasts", State: a.toasts, Position: t.FloatPositionBottomRight, Width: toastWidth},
			menu,
			t.CommandPalette{ID: switcherID, State: a.switcher, Position: t.FloatPositionTopCenter, Offset: t.Offset{Y: 1}, BackdropColor: t.Black.WithAlpha(.05), Placeholder: "Switch PR, branch, or worktree…", RenderItem: a.renderSwitcherItem(theme), Style: t.Style{Width: t.Cells(switcherWidth)}},
		}}, app: a, pulseTarget: pulseTarget},
	}
}

func (a *Aside) jumpTargets() []t.JumpTarget {
	if a.standby() {
		var targets []t.JumpTarget
		if a.worktreesLoaded && len(a.worktrees) > 0 {
			targets = append(targets, t.JumpTarget{Key: "1", ID: "aside-standby-switcher"})
		}
		if len(a.incoming) > 0 {
			targets = append(targets, t.JumpTarget{Key: "4", ID: "aside-incoming", Action: a.openQueuedIncoming})
		}
		if len(a.worktrees) > 0 {
			targets = append(targets, t.JumpTarget{Key: "6", ID: "aside-worktrees", Action: a.openSwitcher})
		}
		return targets
	}
	targets := []t.JumpTarget{
		{Key: "1", ID: filesTreeID},
		{Key: "2", ID: viewerScrollID},
		{Key: "3", ID: reviewListID},
		{Key: "0", ID: "aside-brand", Action: a.toggleSidebar},
	}
	if len(a.incoming) > 0 {
		targets = append(targets, t.JumpTarget{Key: "4", ID: "aside-incoming", Action: a.openQueuedIncoming})
	}
	if a.activeStale() && !a.isRefreshingActive() && !a.editing.Get() {
		targets = append(targets, t.JumpTarget{Key: "5", ID: "aside-stale", Action: a.refresh})
	}
	if threads, _ := a.unreadElsewhere(); threads > 0 {
		targets = append(targets, t.JumpTarget{Key: "6", ID: "aside-worktrees", Action: a.openSwitcher})
	}
	if a.roundBanner != nil {
		targets = append(targets,
			t.JumpTarget{Key: "7", ID: "aside-round-compare", Action: a.toggleCompare},
			t.JumpTarget{Key: "8", ID: "aside-round-dismiss", Action: a.dismissRoundBanner},
		)
	}
	if a.hasResolvedThreads() {
		targets = append(targets, t.JumpTarget{Key: "9", ID: "aside-toggle-resolved", Action: a.toggleHideResolved})
	}
	if a.filtering.Get() || a.filter.GetText() != "" {
		targets = append(targets, t.JumpTarget{Key: "/", ID: filterID, Action: a.openFilter})
	}
	if a.searching.Get() {
		targets = append(targets, t.JumpTarget{Key: "?", ID: diffSearchID})
	}
	if a.jumping.Get() {
		targets = append(targets, t.JumpTarget{Key: ":", ID: jumpLineID})
	}
	if a.editing.Get() {
		targets = append(targets,
			t.JumpTarget{Key: "e", ID: editorID, Action: a.refocusComposer},
			t.JumpTarget{Key: "s", ID: "aside-save-comment"},
			t.JumpTarget{Key: "c", ID: "aside-cancel-comment"},
		)
	}
	return targets
}

func (a *Aside) compareSinceLabel() string {
	if a.review != nil && a.review.IsPR() {
		return fmt.Sprintf("Round %d", snapshotRound(a.review, a.compareFrom))
	}
	return shortID(a.compareFrom)
}

func (a *Aside) compareSinceShortLabel() string {
	if a.review != nil && a.review.IsPR() {
		return fmt.Sprintf("R%d", snapshotRound(a.review, a.compareFrom))
	}
	return shortID(a.compareFrom)
}

// The header says where you are and docks active cross-review alerts flush-right;
// actions and contextual shortcuts live in the footer.
func (a *Aside) buildHeader(theme t.ThemeData) t.Widget {
	tw := a.termWidth.Get()
	narrow := tw > 0 && tw < 76
	alerts := a.prHeader(theme, tw)
	if a.host != nil && a.host.Name() == "none" && a.session != "" && tw >= 88 && len(a.incoming) == 0 && a.compareFrom == "" {
		session := t.Text{
			ID: "aside-session", Content: "Session " + shortSessionID(a.session) + " ▾",
			Style: t.Style{ForegroundColor: theme.TextMuted, Pointer: t.PointerPointer, Padding: t.EdgeInsetsXY(1, 0)},
			Click: func(t.MouseEvent) {
				if a.editing.Peek() {
					a.openSwitcher()
					return
				}
				a.openPalette()
				a.openAgentSessions()
			},
		}
		alerts = append([]t.Widget{session}, alerts...)
	}
	// Compare scope lives in the sidebar while visible, and hands off to the
	// header only when the sidebar is collapsed.
	if a.compareFrom != "" && !a.sidebarVisible.Get() && !a.standby() {
		label := "Δ Since " + a.compareSinceLabel()
		if narrow {
			label = "Δ " + a.compareSinceShortLabel()
		}
		chip := t.Label(label, t.LabelWarning, theme)
		chip.ID = "aside-compare-chip"
		chip.Style.Bold = true
		chip.Style.Pointer = t.PointerPointer
		chip.Click = func(t.MouseEvent) { a.toggleCompare() }
		alerts = append(alerts, chip)
	}
	if len(a.incoming) > 0 && (!narrow || len(a.reviewSet) < 2) {
		var label string
		if len(a.incoming) == 1 {
			short := strings.TrimPrefix(a.incoming[0].Label, "PR ")
			label = t.NerdFontSymbol(nfGitPR+" "+short, fmt.Sprintf("▸ %s ready", a.incoming[0].Label))
		} else {
			label = t.NerdFontSymbol(fmt.Sprintf("%s %d", nfGitPR, len(a.incoming)), fmt.Sprintf("▸ %d PRs ready", len(a.incoming)))
		}
		inc := t.Label(label, t.LabelPrimary, theme)
		inc.ID = "aside-incoming"
		inc.Style.Bold = true
		inc.Style.Pointer = t.PointerPointer
		inc.Click = func(t.MouseEvent) { a.openQueuedIncoming() }
		alerts = append(alerts, inc)
	}
	if threads, _ := a.unreadElsewhere(); threads > 0 {
		label := t.NerdFontSymbol(fmt.Sprintf("%s %d", nfMail, threads), fmt.Sprintf("● %d new", threads))
		unread := t.Label(label, t.LabelAccent, theme)
		unread.ID = "aside-worktrees"
		unread.Style.Bold = true
		unread.Style.Pointer = t.PointerPointer
		unread.Click = func(t.MouseEvent) { a.openSwitcher() }
		alerts = append(alerts, unread)
	}
	brand := t.Label("Aside", t.LabelPrimary, theme)
	brand.ID = "aside-brand"
	brand.Style.Bold = true
	if !a.standby() {
		brand.Click = func(t.MouseEvent) { a.toggleSidebar() }
		brand.Style.Pointer = t.PointerPointer
	}
	children := []t.Widget{brand, a.headerLocation(theme, narrow, len(alerts) == 0)}
	if len(alerts) > 0 {
		children = append(children, t.Row{Spacing: 0, Children: alerts})
	}
	return t.Row{Style: t.Style{Width: t.Flex(1), BackgroundColor: theme.Surface2}, Spacing: 1, Children: children}
}

// headerLocation names where you are: project ▸ worktree/branch and base ref,
// or project ▸ #number title for PR reviews. Clicking opens the Reviews switcher.
func (a *Aside) headerLocation(theme t.ThemeData, narrow bool, padRight bool) t.Widget {
	var spans []t.Span
	showArrow := a.review.IsPR() || a.hasMultipleReviews() || (a.standby() && len(a.worktrees) > 0)
	e, ok := a.currentWorktree()
	switch {
	case a.review.IsPR() && a.review.PR != nil:
		pr := a.review.PR
		project := pr.Repo
		if project == "" && a.review.Repo != "" {
			project = filepath.Base(a.review.Repo)
		}
		if project != "" && !narrow {
			spans = append(spans, t.ColorSpan(singleLine(project), theme.TextMuted), t.ColorSpan(" ▸ ", theme.TextDisabled))
		}
		if icon := t.NerdFontSymbol(nfGitPR+" ", ""); icon != "" {
			spans = append(spans, t.ColorSpan(icon, theme.Primary))
		}
		if pr.Number > 0 {
			spans = append(spans, t.StyledSpan(fmt.Sprintf("#%d ", pr.Number), t.SpanStyle{Foreground: theme.Primary, Bold: true}))
		}
		spans = append(spans, t.StyledSpan(singleLine(a.review.Title), t.SpanStyle{Foreground: theme.Text, Bold: true}))
	case !ok || e.ReviewID != a.review.ID:
		spans = []t.Span{t.StyledSpan(singleLine(a.review.Title), t.SpanStyle{Foreground: theme.Text, Bold: true})}
	default:
		if e.Main {
			if e.Branch != "" {
				if !narrow && e.Project != "" {
					spans = append(spans, t.ColorSpan(singleLine(e.Project), theme.TextMuted), t.ColorSpan(" ▸ ", theme.TextDisabled))
				}
				if icon := t.NerdFontSymbol(nfGitBranch+" ", ""); icon != "" {
					spans = append(spans, t.ColorSpan(icon, theme.Secondary))
				}
				spans = append(spans, t.StyledSpan(singleLine(e.Branch), t.SpanStyle{Foreground: theme.Text, Bold: true}))
			} else {
				spans = []t.Span{t.StyledSpan(singleLine(e.Project), t.SpanStyle{Foreground: theme.Text, Bold: true})}
			}
		} else {
			if !narrow && e.Project != "" {
				spans = append(spans, t.ColorSpan(singleLine(e.Project), theme.TextMuted), t.ColorSpan(" ▸ ", theme.TextDisabled))
			}
			if icon := t.NerdFontSymbol(nfGitBranch+" ", ""); icon != "" {
				spans = append(spans, t.ColorSpan(icon, theme.Secondary))
			}
			spans = append(spans, t.StyledSpan(singleLine(e.Name()), t.SpanStyle{Foreground: theme.Text, Bold: true}))
			if e.Branch != "" && e.Branch != e.Name() && !narrow {
				spans = append(spans, t.ColorSpan("  "+singleLine(e.Branch), theme.Secondary))
			}
		}
		if base := liveSourceBase(a.review.Source); base != "" && !narrow {
			spans = append(spans, t.ColorSpan(" → ", theme.TextDisabled), t.ColorSpan(singleLine(base), theme.TextMuted))
		}
	}
	style := t.Style{Width: t.Flex(1)}
	if padRight {
		style.Padding = t.EdgeInsets{Right: 1}
	}
	location := ellipsisText{Text: t.Text{ID: "aside-header-location", Spans: spans, Style: style}}
	if showArrow {
		location.suffix = []t.Span{t.ColorSpan(" ▾", theme.TextDisabled)}
	}
	location.Click = func(t.MouseEvent) { a.openSwitcher() }
	location.Style.Pointer = t.PointerPointer
	return location
}

func (a *Aside) buildStandbyBody(theme t.ThemeData) t.Widget {
	var children []t.Widget
	switch {
	case !a.worktreesLoaded:
		children = []t.Widget{
			t.Text{Content: "Loading reviews…", Style: t.Style{Bold: true, ForegroundColor: theme.Text}},
			t.Text{Content: "Scanning saved PR reviews and known repositories.", Wrap: t.WrapSoft, Style: t.Style{ForegroundColor: theme.TextMuted}},
		}
	case len(a.worktrees) > 0:
		children = []t.Widget{
			t.Text{Content: "No review open", Style: t.Style{Bold: true, ForegroundColor: theme.Text}},
			t.Text{Content: "Pick a PR, branch, or worktree from your saved reviews.", Wrap: t.WrapSoft, Style: t.Style{ForegroundColor: theme.TextMuted}},
			t.Spacer{Height: t.Cells(1)},
			t.Row{Spacing: 2, Children: []t.Widget{
				shortcutButton{Button: t.Button{ID: "aside-standby-switcher", Label: "Open Reviews", OnPress: a.openSwitcher, Variant: t.ButtonPrimary}, Shortcut: "Ctrl+T", Key: "ctrl+t"},
			}},
		}
	default:
		children = []t.Widget{
			t.Text{Content: "Not in a git repository", Style: t.Style{Bold: true, ForegroundColor: theme.Text}},
			t.Text{Content: "No saved reviews or known repositories yet.", Wrap: t.WrapSoft, Style: t.Style{ForegroundColor: theme.TextMuted}},
			t.Spacer{Height: t.Cells(1)},
			t.Text{Content: "Aside populates the Reviews switcher from PR reviews and repositories you have opened before. To get started:", Wrap: t.WrapSoft, Style: t.Style{ForegroundColor: theme.TextMuted}},
			t.Spacer{Height: t.Cells(1)},
			t.Text{Content: "• Run aside inside a git repository", Wrap: t.WrapSoft, Style: t.Style{ForegroundColor: theme.Text}},
			t.Text{Content: "• Open a pull request with aside --pr <number-or-url>", Wrap: t.WrapSoft, Style: t.Style{ForegroundColor: theme.Text}},
			t.Text{Content: "• Have an agent open a review here with aside show", Wrap: t.WrapSoft, Style: t.Style{ForegroundColor: theme.Text}},
		}
	}
	return t.Column{
		ID:       "aside-standby",
		Style:    t.Style{Width: t.Flex(1), Height: t.Flex(1), Padding: t.EdgeInsets{Left: 3, Right: 3, Top: 2}},
		Children: children,
	}
}

func (a *Aside) buildRoundBanner(theme t.ThemeData) t.Widget {
	if a.roundBanner == nil {
		return nil
	}
	b := a.roundBanner
	summary := fmt.Sprintf("Updated to Round %d", b.Round)
	parts := []string{}
	if b.Files == 1 {
		parts = append(parts, "1 file")
	} else if b.Files > 1 {
		parts = append(parts, fmt.Sprintf("%d files", b.Files))
	}
	if b.Replies == 1 {
		parts = append(parts, "1 reply")
	} else if b.Replies > 1 {
		parts = append(parts, fmt.Sprintf("%d replies", b.Replies))
	}
	if len(parts) > 0 {
		summary += " · " + strings.Join(parts, ", ")
	}
	actionLabel := "s view turn diff"
	if a.compareFrom != "" {
		actionLabel = "s view full diff"
	}
	bg := theme.Surface.Blend(theme.Primary, .12)
	row := t.Row{
		ID:      "aside-round-banner",
		Spacing: 2,
		Style:   t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0), BackgroundColor: bg},
		Children: []t.Widget{
			t.Text{Content: summary, Style: t.Style{Width: t.Flex(1), Bold: true, ForegroundColor: theme.Text}},
			t.Text{ID: "aside-round-compare", Content: actionLabel, Click: func(t.MouseEvent) { a.toggleCompare() }, Style: t.Style{Bold: true, ForegroundColor: theme.Primary}},
			t.Text{ID: "aside-round-dismiss", Content: "Dismiss", Click: func(t.MouseEvent) { a.dismissRoundBanner() }, Style: t.Style{ForegroundColor: theme.TextMuted}},
		},
	}
	if a.cue.active(roundBannerCue, b.ToSnapshot) {
		return fx.Unveil{
			Cue:       a.cue.cue,
			Surface:   theme.Background,
			Direction: fx.RevealLeftToRight,
			Cascade:   0.30,
			EdgeTint:  theme.Primary,
			Child:     row,
		}
	}
	return row
}
func changeStatSpans(add, del int, theme t.ThemeData) []t.Span {
	spans := []t.Span{}
	if add > 0 {
		spans = append(spans, t.ColorSpan(fmt.Sprintf("+%d", add), theme.Success))
	}
	if del > 0 {
		if add > 0 {
			spans = append(spans, t.PlainSpan(" "))
		}
		spans = append(spans, t.ColorSpan(fmt.Sprintf("−%d", del), theme.Error))
	}
	return spans
}

// openTreeFile handles Enter in the file tree: a collapsed directory expands,
// an expanded directory opens its first file, and a collapsed large diff is
// shown without moving focus to it.
func (a *Aside) openTreeFile(n DiffTreeNodeData) {
	if n.IsDir {
		if tp, ok := a.dirTreePaths[n.Path]; ok && a.tree.IsCollapsed(tp) {
			a.tree.Expand(tp)
			return
		}
		a.openDirFirstFile(n.Path)
		return
	}
	a.selectFile(n.Path)
	a.revealLargeDiff()
}

// File labels always occupy one row. Keep the tree's normal hit testing,
// focus and scroll geometry, but leave formatting and fitting the two parts
// of the label until Terma paints a visible row.
type fileTreeLabel struct {
	t.Text
	node       DiffTreeNodeData
	focusedRow bool
	spans      func(node DiffTreeNodeData, focusedRow bool) (name, badge, stats []t.Span)
}

func (l fileTreeLabel) Build(t.BuildContext) t.Widget { return l }
func (l fileTreeLabel) Render(ctx *t.RenderContext) {
	if ctx.Width <= 0 {
		return
	}
	name, badge, stats := l.spans(l.node, l.focusedRow)
	renderLabelWithStats(ctx, min(spansWidth(name), minStatLabelWidth), name, badge, stats)
}

// minStatLabelWidth is how much of a label must stay readable beside its
// change counts, enough for a status letter and the start of a file name.
const minStatLabelWidth = 6

// renderLabelWithStats paints a label with its trailing details right-aligned.
// The label keeps at least need cells: in a tight row the change counts go
// first and then the badge.
func renderLabelWithStats(ctx *t.RenderContext, need int, label, badge, stats []t.Span) {
	fits := func(trailing []t.Span) bool {
		return len(trailing) > 0 && ctx.Width-spansWidth(trailing)-1 >= need
	}
	trailing := slices.Clone(badge)
	if len(badge) > 0 && len(stats) > 0 {
		trailing = append(trailing, t.PlainSpan(" "))
	}
	trailing = append(trailing, stats...)
	if !fits(trailing) {
		trailing = badge
	}
	if fits(trailing) {
		w := spansWidth(trailing)
		t.Text{Spans: trailing}.Render(ctx.SubContext(ctx.Width-w, 0, w, 1))
		ctx = ctx.SubContext(0, 0, ctx.Width-w-1, 1)
	}
	ellipsisText{Text: t.Text{Spans: label}}.Render(ctx)
}

// statsHeader is the file list's "Changes · N  +a −b" row.
type statsHeader struct {
	t.Text
	label, stats []t.Span
}

func (h statsHeader) Build(t.BuildContext) t.Widget { return h }
func (h statsHeader) Render(ctx *t.RenderContext) {
	if ctx.Width > 0 {
		renderLabelWithStats(ctx, spansWidth(h.label), h.label, nil, h.stats)
	}
}

// fileTreeWidget wraps Terma's Tree so the footer shows the tree's real keys
// (and only when they apply to the current tree and cursor node).
type fileTreeWidget struct {
	t.Tree[DiffTreeNodeData]
	app *Aside
}

// OnMouseDown also opens the row under the cursor. From the overview the tree
// cursor already rests on the first row, so clicking it moves nothing and the
// tree alone would not report it.
func (w fileTreeWidget) OnMouseDown(event t.MouseEvent) {
	before := slices.Clone(w.State.CursorPath.Peek())
	collapsed := w.State.IsCollapsed(before)
	w.Tree.OnMouseDown(event)
	if w.app.active != "" || w.app.activeDir != "" || event.ClickCount > 1 {
		return
	}
	// A click on the fold marker only folds.
	if !slices.Equal(before, w.State.CursorPath.Peek()) || collapsed != w.State.IsCollapsed(before) {
		return
	}
	if node, ok := w.State.CursorNode(); ok {
		w.OnCursorChange(node)
	}
}

func (w fileTreeWidget) Keybinds() []t.Keybind {
	binds := w.Tree.Keybinds()
	if _, discarding := w.app.activeDiscardThread(); discarding {
		return binds
	}
	multiNode := len(w.app.paths) > 1 || (len(w.app.paths) == 1 && len(w.app.dirTreePaths) > 0)
	editing := w.app.editing.Peek()
	cursor, hasCursor := w.State.CursorNode()
	hasDirs := len(w.app.dirTreePaths) > 0
	for i := range binds {
		switch binds[i].Key {
		case "j", "k":
			if multiNode {
				binds[i].Name = "files"
				binds[i].Hidden = false
			}
		case "enter":
			if editing || !hasCursor {
				continue
			}
			if cursor.IsDir {
				if tp, ok := w.app.dirTreePaths[cursor.Path]; ok && w.State.IsCollapsed(tp) {
					binds[i].Name = "expand"
				} else {
					binds[i].Name = "open"
				}
				binds[i].Hidden = false
			} else if w.app.largeDiffHidden(w.app.files[cursor.Path]) {
				binds[i].Name = "show diff"
				binds[i].Hidden = false
			}
		case "h", "l":
			if !editing && hasDirs {
				binds[i].Name = "fold"
				binds[i].Hidden = false
			}
		}
	}
	return binds
}

// filterBlurred closes the filter prompt when it loses focus. Opened from the
// command palette, it is blurred once as the palette hands focus over.
func (a *Aside) filterBlurred() {
	if a.keepFilterOnBlur {
		a.keepFilterOnBlur = false
		return
	}
	a.filtering.Set(false)
}

func (a *Aside) buildSidebar(ctx t.BuildContext, theme t.ThemeData) t.Widget {
	fileTree := t.Tree[DiffTreeNodeData]{ID: filesTreeID, State: a.tree, ScrollState: a.treeScroll, NodeID: func(n DiffTreeNodeData) string { return n.NodeKey }, HasChildren: func(n DiffTreeNodeData) bool { return n.IsDir },
		OnCursorChange: func(n DiffTreeNodeData) {
			if n.IsDir {
				a.selectDir(n.Path)
			} else {
				a.selectFile(n.Path)
			}
		},
		OnSelect: func(n DiffTreeNodeData, _ []DiffTreeNodeData) { a.openTreeFile(n) }, Style: t.Style{Width: t.Flex(1)}}
	focused := ctx.IsFocused(fileTree)
	commentCounts := a.fileCommentCounts()
	filter := a.filter.GetText()
	spans := func(n DiffTreeNodeData, focusedRow bool) (name, badge, stats []t.Span) {
		fg := theme.Text
		if n.IsDir {
			fg = theme.TextMuted
		}
		if focusedRow {
			fg = theme.SelectionText
		}
		seen := !n.IsDir && a.isSeen(n.Path)
		title := singleLine(n.Name)
		if n.IsDir {
			title += "/"
		}
		if !n.IsDir {
			if letter, kind := diffFileStatus(n.File); letter != "" {
				badgeColor := theme.Warning
				switch kind {
				case diffFileStatusAdded:
					badgeColor = theme.Success
				case diffFileStatusDeleted:
					badgeColor = theme.Error
				case diffFileStatusRenamed:
					badgeColor = theme.Info
				}
				if focusedRow {
					badgeColor = theme.SelectionText
				}
				name = append(name, t.StyledSpan(letter, t.SpanStyle{Foreground: badgeColor, Bold: true}), t.PlainSpan(" "))
			}
		}
		if match := t.MatchString(title, filter, t.FilterOptions{Mode: t.FilterFuzzy}); filter != "" && match.Matched {
			hl := t.HighlightSpans(title, match.Ranges, t.MatchHighlightStyle(theme))
			for i := range hl {
				if !hl[i].Style.Foreground.IsSet() {
					hl[i].Style.Foreground = fg
				}
				if seen {
					hl[i].Style.Strikethrough = true
				}
			}
			name = append(name, hl...)
		} else {
			name = append(name, t.StyledSpan(title, t.SpanStyle{Foreground: fg, Strikethrough: seen}))
		}

		if !n.IsDir {
			cc := commentCounts[n.Path]
			activeComments := cc.open + cc.draft
			if activeComments > 0 {
				badgeColor := theme.Info
				switch {
				case cc.unread > 0:
					badgeColor = theme.Accent
				case cc.open == 0 && cc.draft > 0:
					badgeColor = theme.Warning
				}
				if focusedRow {
					badgeColor = theme.SelectionText
				}
				badge = append(badge, t.ColorSpan(fmt.Sprintf("●%d", activeComments), badgeColor))
			} else if cc.resolved > 0 {
				badgeColor := theme.TextMuted
				if focusedRow {
					badgeColor = theme.SelectionText
				}
				badge = append(badge, t.ColorSpan(fmt.Sprintf("○%d", cc.resolved), badgeColor))
			}
		}
		stats = changeStatSpans(n.Additions, n.Deletions, theme)
		if n.IsDir {
			for i := range stats {
				stats[i].Style.Foreground = theme.TextMuted
			}
		}
		if focusedRow {
			for i := range stats {
				stats[i].Style.Foreground = theme.SelectionText
			}
		}
		return name, badge, stats
	}
	fileTree.RenderNode = func(n DiffTreeNodeData, c t.TreeNodeContext) t.Widget {
		rowStyle := t.Style{Width: t.Flex(1), Height: t.Cells(1), Padding: t.EdgeInsets{Right: 1}}
		if c.Active && (focused || a.active != "" || a.activeDir != "") {
			rowStyle.BackgroundColor = theme.ActiveCursor.WithAlpha(.25)
			if focused {
				rowStyle.BackgroundColor = theme.ActiveCursor
			}
		}
		return fileTreeLabel{Text: t.Text{Style: rowStyle}, node: n, focusedRow: focused && c.Active, spans: spans}
	}
	add, del := 0, 0
	for _, p := range a.paths {
		add += a.files[p].Additions
		del += a.files[p].Deletions
	}
	var top []t.Widget
	if a.compareFrom != "" {
		label := fmt.Sprintf("Since %s · %d", a.compareSinceLabel(), len(a.paths))
		if a.ignoreWhitespace.Get() {
			label += " (-w)"
		}
		top = append(top, t.Row{
			ID:    "aside-sidebar-compare",
			Click: func(t.MouseEvent) { a.toggleCompare() },
			Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0), BackgroundColor: theme.WarningBg, Pointer: t.PointerPointer},
			Children: []t.Widget{
				ellipsisText{Text: t.Text{Spans: []t.Span{t.StyledSpan(label, t.SpanStyle{Foreground: theme.WarningText, Bold: true})}, Style: t.Style{Width: t.Flex(1)}}},
				t.Spacer{Width: t.Cells(1)},
				t.Text{Spans: []t.Span{t.StyledSpan("s", t.SpanStyle{Foreground: theme.Primary, Bold: true}), t.ColorSpan(" full", theme.WarningText)}},
			},
		})
	} else {
		mode := "Changes"
		if a.allFiles.Get() {
			mode = "Files"
		}
		if a.ignoreWhitespace.Get() {
			mode += " (-w)"
		}
		top = append(top, statsHeader{
			Text:  t.Text{Style: t.Style{Width: t.Flex(1), Height: t.Cells(1), Padding: t.EdgeInsetsXY(1, 0)}},
			label: []t.Span{t.ColorSpan(fmt.Sprintf("%s · %d", mode, len(a.paths)), theme.TextMuted)},
			stats: changeStatSpans(add, del, theme),
		})
	}
	if seen, total := a.seenProgress(); seen > 0 {
		top = append(top, t.Text{Content: fmt.Sprintf(" %d/%d seen · %d%%", seen, total, 100*seen/max(1, total)), Style: t.Style{ForegroundColor: theme.Success}})
	}
	if a.filtering.Get() || a.filter.GetText() != "" {
		escLabel := "close"
		if a.filter.GetText() != "" {
			escLabel = "clear filter"
		}
		multiFile := len(a.paths) > 1
		// An explicitly transparent background keeps the sidebar gradient behind
		// both text and padding; an unset background defaults to Surface.
		top = append(top, t.TextInput{ID: filterID, State: a.filter, Placeholder: "Filter files…", Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0), ForegroundColor: theme.Text, BackgroundColor: theme.Background.WithAlpha(0)},
			OnChange: func(string) { a.onFilterChange() }, Blur: a.promptBlurred(a.filterBlurred), ExtraKeybinds: []t.Keybind{
				{Key: "enter", Name: "browse", Action: func() { a.filtering.Set(false); t.RequestFocus(filesTreeID) }},
				{Key: "up", Name: "files", Hidden: !multiFile, Action: func() { a.nextFile(-1) }},
				{Key: "down", Name: "files", Hidden: !multiFile, Action: func() { a.nextFile(1) }},
				{Key: "escape", Name: escLabel, Action: a.clearFilter},
			}})
	}
	focusedID := a.focusedWidgetID(ctx)
	treeThumb := scrollbarThumbColor(theme, focusedID == filesTreeID || focusedID == "aside-tree-scroll")
	files := t.Dock{Top: top, Body: t.Scrollable{ID: "aside-tree-scroll", State: a.treeScroll, ScrollbarThumbColor: treeThumb, ScrollbarTrackColor: t.RGBA(0, 0, 0, 0), Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)}, Child: fileTreeWidget{Tree: fileTree, app: a}}}
	return a.buildReviewSidebar(ctx, theme, files)
}
func (a *Aside) viewerTitle(theme t.ThemeData) t.Widget {
	bg := t.ColorProvider(theme.Surface)
	meta := []t.Span{}
	title := singleLine(a.active)
	seen := false
	switch {
	case a.active != "" && a.files[a.active] != nil:
		if a.isSeen(a.active) {
			seen = true
			bg = t.NewGradient(theme.SuccessBg, theme.Background).WithAngle(90)
		}
		file := a.files[a.active]
		meta = changeStatSpans(file.Additions, file.Deletions, theme)
		if len(meta) == 0 && a.showingBinaryPlaceholder() {
			meta = []t.Span{t.ColorSpan("binary", theme.TextMuted)}
		}
		for i, p := range a.paths {
			if p == a.active {
				meta = append(meta, t.ColorSpan(fmt.Sprintf("  %d/%d", i+1, len(a.paths)), theme.TextMuted))
				break
			}
		}
	case a.activeDir != "":
		title = singleLine(a.activeDir) + "/"
		dirSeen, total := a.dirSeenProgress(a.activeDir)
		if dirSeen > 0 && dirSeen == total {
			seen = true
			bg = t.NewGradient(theme.SuccessBg, theme.Background).WithAngle(90)
		}
		add, del := 0, 0
		for _, p := range a.dirFilePaths(a.activeDir) {
			if f := a.files[p]; f != nil {
				add += f.Additions
				del += f.Deletions
			}
		}
		meta = changeStatSpans(add, del, theme)
		if total > 0 {
			if len(meta) > 0 {
				meta = append(meta, t.PlainSpan("  "))
			}
			meta = append(meta, t.ColorSpan(fmt.Sprintf("%d %s", total, pluralize(total, "file", "files")), theme.TextMuted))
		}
	default:
		title = "Review overview"
		if len(a.paths) == 0 {
			title = a.emptyStateTag()
		}
		add, del := 0, 0
		for _, p := range a.paths {
			if f := a.files[p]; f != nil {
				add += f.Additions
				del += f.Deletions
			}
		}
		meta = changeStatSpans(add, del, theme)
		if len(a.paths) > 0 {
			if len(meta) > 0 {
				meta = append(meta, t.PlainSpan("  "))
			}
			meta = append(meta, t.ColorSpan(fmt.Sprintf("%d %s", len(a.paths), pluralize(len(a.paths), "file", "files")), theme.TextMuted))
		}
	}
	var children []t.Widget
	if seen {
		path := a.active
		if path == "" {
			path = a.activeDir + "/"
		}
		var checkFg t.ColorProvider
		bg, checkFg = a.cue.seenColors(theme, bg, path)
		children = append(children, t.Text{Content: "✓ ", Style: t.Style{ForegroundColor: checkFg, Bold: true}})
	}
	children = append(children,
		viewerPathText{Text: t.Text{Content: title, Style: t.Style{Width: t.Flex(1), Bold: true, ForegroundColor: theme.Text}}, FullPath: title, EllipsisColor: theme.TextMuted},
		t.Spacer{Width: t.Cells(1)},
		t.Text{Spans: meta},
	)
	return t.Row{Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0), BackgroundColor: bg}, Children: children}
}

func commentCountLabel(count int) string {
	if count == 1 {
		return "1 comment"
	}
	return fmt.Sprintf("%d comments", count)
}
