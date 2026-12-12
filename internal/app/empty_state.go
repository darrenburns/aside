package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	t "github.com/darrenburns/terma"
)

const (
	overviewMaxCardWidth        = 78
	overviewMaxNotableFiles     = 5
	overviewMaxAttentionItems   = 3
	overviewMaxWalkthroughItems = 6
	overviewMaxActiveElsewhere  = 3
	overviewMaxDirChildren      = 14
	overviewMaxDirComments      = 5
)

// overviewContent hosts the Review Overview / Empty View and Directory Overview
// widgets in the viewer pane, keeping non-code UI out of DiffView. Focus lives
// on the card's buttons and lists (see overviewNav); the first button takes
// viewerScrollID, so startup and worktree switches land on the primary action.
type overviewContent struct {
	t.Column
	app *Aside
}

func (o overviewContent) Build(t.BuildContext) t.Widget { return o }
func (o overviewContent) ChildWidgets() []t.Widget      { return o.Children }
func (o overviewContent) WidgetID() string              { return overviewFocusPrefix + "content" }
func (o overviewContent) Keybinds() []t.Keybind {
	if o.app.editing.Get() {
		return nil
	}
	return []t.Keybind{{Key: "escape", Name: "Back", Hidden: true, Action: o.app.escape}}
}

func (a *Aside) showingOverview() bool {
	return a.active == "" || a.files[a.active] == nil
}

// buildOverviewPane wraps the centered overview or directory card over Aside's
// full-pane background. Short cards center vertically and horizontally;
// tall cards expand to fill and scroll cleanly inside viewerScrollViewID.
func (a *Aside) overviewCardInnerWidth() int {
	vpW := a.viewerWidth.Get()
	if vpW <= 0 {
		if a.wideViewer.Get() {
			return overviewMaxCardWidth - 6
		}
		return 42
	}
	padX := 2
	if vpW < 68 {
		padX = 1
	}
	cardW := min(overviewMaxCardWidth, max(20, vpW-2*padX))
	return max(16, cardW-2-2*padX)
}

func (a *Aside) buildOverviewPane(ctx t.BuildContext, theme t.ThemeData, thumb t.Color) t.Widget {
	wide := a.wideViewer.Get()
	b := &overviewBuild{ctx: ctx, theme: theme, wide: wide, nav: &overviewNav{app: a, lists: map[string]*t.ListState[overviewRow]{}}}
	if id, ok := ctx.Focused().(t.Identifiable); ok {
		b.focusedID = id.WidgetID()
	}
	vpW := a.viewerWidth.Get()
	var card t.Widget
	if a.activeDir != "" {
		card = a.buildDirectoryCard(b)
	} else {
		card = a.buildReviewOverviewCard(b)
	}
	padX := 2
	if !wide || (vpW > 0 && vpW < 68) {
		padX = 1
	}
	scrollChild := overviewContent{
		Column: t.Column{
			CrossAlign: t.CrossAxisCenter,
			Style:      t.Style{Width: t.Flex(1), Height: t.Auto, Padding: t.EdgeInsetsXY(padX, 1)},
			Children:   []t.Widget{card},
		},
		app: a,
	}
	return t.Column{
		MainAlign:  t.MainAxisCenter,
		CrossAlign: t.CrossAxisCenter,
		Style:      t.Style{Width: t.Flex(1), Height: t.Flex(1), BackgroundColor: theme.Background},
		Children: []t.Widget{
			t.Scrollable{
				ID:                  viewerScrollViewID,
				State:               a.scroll,
				ScrollbarThumbColor: thumb,
				Style:               t.Style{Width: t.Flex(1), Height: t.Auto, MaxHeight: t.Percent(100)},
				Child:               scrollChild,
			},
		},
	}
}

func (a *Aside) overviewCardFrame(theme t.ThemeData, leftTitle, rightTitle string, children []t.Widget) t.Widget {
	borderColor := theme.Border.Blend(theme.Primary, .35)
	var border t.Border
	if rightTitle != "" {
		border = t.TallBorder(borderColor, t.BorderTitleMarkup(leftTitle), t.BorderTitleRightMarkup(rightTitle))
	} else {
		border = t.TallBorder(borderColor, t.BorderTitleMarkup(leftTitle))
	}
	padX := 2
	if !a.wideViewer.Get() || (a.viewerWidth.Get() > 0 && a.viewerWidth.Get() < 68) {
		padX = 1
	}
	return overviewCard{app: a, Column: t.Column{
		ID: "aside-overview-card",
		Style: t.Style{
			Width:           t.Flex(1),
			MaxWidth:        t.Cells(overviewMaxCardWidth),
			Height:          t.Auto,
			Padding:         t.EdgeInsets{Left: padX, Right: padX, Top: 1, Bottom: 1},
			Border:          border,
			BackgroundColor: theme.Surface,
		},
		Children: children,
	}}
}

// buildReviewOverviewCard renders the first-open / no-file-open card, covering
// both active reviews (with summary, needs-attention, notable files, active
// elsewhere, and key hints) and context-aware empty states (clean tree, empty
// filter, empty round compare, or whitespace-only hidden).
func (a *Aside) buildReviewOverviewCard(b *overviewBuild) t.Widget {
	theme, wide := b.theme, b.wide
	hasFiles := len(a.paths) > 0
	leftTitle := "[b $Text]Review overview[/]"
	if !hasFiles {
		leftTitle = "[b $Text]" + a.emptyStateTag() + "[/]"
	}
	rightTitle := ""
	if wide {
		rightTitle = a.overviewHeaderTag()
	}

	children := []t.Widget{}
	children = append(children, a.buildReviewOverviewHeader(theme)...)

	if hasFiles {
		children = append(children, t.Spacer{Height: t.Cells(1)})
		children = append(children, a.buildReviewStatsSection(b)...)
	} else {
		children = append(children, t.Spacer{Height: t.Cells(1)})
		children = append(children, a.buildEmptyReasonSection(b)...)
	}

	filesHeading := "Files"
	if items := a.overview.files.GetItems(); len(items) > 0 && items[len(items)-1].kind == overviewMoreFilesRow {
		filesHeading = "Notable files"
	}
	for _, section := range [][]t.Widget{
		a.overviewWalkthroughSection(b),
		a.overviewListSection(b, "attention", "Needs attention", a.overview.attention),
		a.overviewListSection(b, "files", filesHeading, a.overview.files),
		a.overviewListSection(b, "elsewhere", "Active elsewhere", a.overview.elsewhere),
	} {
		if len(section) > 0 {
			children = append(children, messageDivider{theme: theme})
			children = append(children, section...)
		}
	}

	children = append(children, messageDivider{theme: theme})
	children = append(children, a.buildOverviewKeyHints(theme, wide, hasFiles)...)

	return a.overviewCardFrame(theme, leftTitle, rightTitle, children)
}

func (a *Aside) emptyStateTag() string {
	switch {
	case a.filter.GetText() != "":
		return "No matches"
	case a.compareFrom != "":
		return "No round changes"
	case a.ignoreWhitespace.Get():
		return "Whitespace only"
	case !a.allFiles.Get() && isLiveSource(a.review.Source):
		return "Clean tree"
	default:
		return "Empty view"
	}
}

func (a *Aside) showingCleanTree() bool {
	return a.showingOverview() && a.activeDir == "" && len(a.paths) == 0 && a.emptyStateTag() == "Clean tree"
}

func (a *Aside) overviewHeaderTag() string {
	if a.review == nil {
		return ""
	}
	if a.review.IsPR() && a.review.PR != nil {
		parts := []string{}
		if a.review.PR.Number > 0 {
			parts = append(parts, fmt.Sprintf("[$Primary]#%d[/]", a.review.PR.Number))
		}
		if len(a.review.History) > 1 {
			parts = append(parts, fmt.Sprintf("[$TextMuted]Round %d[/]", snapshotRound(a.review, a.review.Current)))
		}
		return strings.Join(parts, " ")
	}
	if e, ok := a.currentWorktree(); ok && e.ReviewID == a.review.ID && e.Branch != "" {
		return fmt.Sprintf("[$Secondary]%s[/]", escapeMarkup(singleLine(e.Branch)))
	}
	if snap, ok := a.review.Snapshots[a.review.Current]; ok && isHexSHA(snap.Head) {
		return fmt.Sprintf("[$TextMuted]@%s[/]", snap.Head[:7])
	}
	return ""
}

func isHexSHA(s string) bool {
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func (a *Aside) buildReviewOverviewHeader(theme t.ThemeData) []t.Widget {
	var titleSpans []t.Span
	var subSpans []t.Span

	e, hasWT := a.currentWorktree()
	switch {
	case a.review.IsPR() && a.review.PR != nil:
		pr := a.review.PR
		if pr.Number > 0 {
			titleSpans = append(titleSpans, t.StyledSpan(fmt.Sprintf("#%d ", pr.Number), t.SpanStyle{Foreground: theme.Primary, Bold: true}))
		}
		titleSpans = append(titleSpans, t.StyledSpan(singleLine(a.review.Title), t.SpanStyle{Foreground: theme.Text, Bold: true}))
		if pr.Draft {
			titleSpans = append(titleSpans, t.ColorSpan("  draft", theme.TextMuted))
		} else if pr.State == "MERGED" {
			titleSpans = append(titleSpans, t.ColorSpan("  merged", theme.Accent))
		} else if pr.State == "CLOSED" {
			titleSpans = append(titleSpans, t.ColorSpan("  closed", theme.Error))
		}
		if pr.Repo != "" {
			subSpans = append(subSpans, t.ColorSpan(singleLine(pr.Repo), theme.TextMuted))
		}
		if pr.HeadRef != "" && pr.BaseRef != "" {
			if len(subSpans) > 0 {
				subSpans = append(subSpans, t.ColorSpan(" · ", theme.TextDisabled))
			}
			subSpans = append(subSpans,
				t.ColorSpan(singleLine(pr.HeadRef), theme.Secondary),
				t.ColorSpan(" → ", theme.TextDisabled),
				t.ColorSpan(singleLine(pr.BaseRef), theme.TextMuted),
			)
		}
	case hasWT && e.ReviewID == a.review.ID:
		titleSpans = append(titleSpans, t.StyledSpan(singleLine(e.Project), t.SpanStyle{Foreground: theme.Text, Bold: true}))
		if !e.Main {
			titleSpans = append(titleSpans,
				t.ColorSpan(" ▸ ", theme.TextDisabled),
				t.StyledSpan(singleLine(e.Name()), t.SpanStyle{Foreground: theme.Primary, Bold: true}),
			)
		}
		if e.Branch != "" {
			subSpans = append(subSpans, t.ColorSpan(singleLine(e.Branch), theme.Secondary))
		}
		if base := liveSourceBase(a.review.Source); base != "" {
			compare := base
			if snap, ok := a.review.Snapshots[a.review.Current]; ok && len(snap.Base) >= 7 {
				compare += "@" + snap.Base[:7]
			}
			if len(subSpans) > 0 {
				subSpans = append(subSpans, t.ColorSpan(" → ", theme.TextDisabled))
			}
			subSpans = append(subSpans, t.ColorSpan(singleLine(compare), theme.TextMuted))
		} else if snap, ok := a.review.Snapshots[a.review.Current]; ok && isHexSHA(snap.Head) {
			if len(subSpans) > 0 {
				subSpans = append(subSpans, t.ColorSpan(" · ", theme.TextDisabled))
			}
			subSpans = append(subSpans, t.ColorSpan("@"+snap.Head[:7], theme.TextMuted))
		}
	default:
		title := singleLine(a.review.Title)
		if title == "" && a.review.Repo != "" {
			title = singleLine(filepath.Base(a.review.Repo))
		}
		if title == "" {
			title = "Review"
		}
		titleSpans = append(titleSpans, t.StyledSpan(title, t.SpanStyle{Foreground: theme.Text, Bold: true}))
		if snap, ok := a.review.Snapshots[a.review.Current]; ok {
			if isHexSHA(snap.Head) {
				subSpans = append(subSpans, t.ColorSpan("snapshot "+shortID(a.review.Current)+" · @"+snap.Head[:7], theme.TextMuted))
			} else if snap.Head == "working-tree" {
				subSpans = append(subSpans, t.ColorSpan("working tree · snapshot "+shortID(a.review.Current), theme.TextMuted))
			} else if a.review.Current != "" {
				subSpans = append(subSpans, t.ColorSpan("snapshot "+shortID(a.review.Current), theme.TextMuted))
			}
		}
	}

	if a.compareFrom != "" {
		since := shortID(a.compareFrom)
		if a.review.IsPR() {
			since = fmt.Sprintf("Round %d", snapshotRound(a.review, a.compareFrom))
		}
		if len(subSpans) > 0 {
			subSpans = append(subSpans, t.ColorSpan(" · ", theme.TextDisabled))
		}
		subSpans = append(subSpans, t.ColorSpan("since "+since, theme.Warning))
	}
	if a.ignoreWhitespace.Get() {
		if len(subSpans) > 0 {
			subSpans = append(subSpans, t.ColorSpan(" · ", theme.TextDisabled))
		}
		subSpans = append(subSpans, t.ColorSpan("ignoring whitespace (-w)", theme.TextMuted))
	}
	if a.activeStale() {
		if len(subSpans) > 0 {
			subSpans = append(subSpans, t.ColorSpan(" · ", theme.TextDisabled))
		}
		subSpans = append(subSpans, t.ColorSpan("◌ out of date", theme.Warning))
	} else if snap, ok := a.review.Snapshots[a.review.Current]; ok && snap.Captured != "" {
		if ts, err := time.Parse(time.RFC3339, snap.Captured); err == nil {
			if age := relativeAge(ts, time.Now()); age != "" {
				if len(subSpans) > 0 {
					subSpans = append(subSpans, t.ColorSpan(" · ", theme.TextDisabled))
				}
				label := "captured " + age + " ago"
				if age == "now" {
					label = "captured just now"
				}
				subSpans = append(subSpans, t.ColorSpan(label, theme.TextMuted))
			}
		}
	}

	rows := []t.Widget{
		ellipsisText{Text: t.Text{Spans: titleSpans, Style: t.Style{Width: t.Flex(1)}}},
	}
	if len(subSpans) > 0 {
		rows = append(rows, ellipsisText{Text: t.Text{Spans: subSpans, Style: t.Style{Width: t.Flex(1)}}})
	}
	return rows
}

func (a *Aside) buildReviewStatsSection(b *overviewBuild) []t.Widget {
	theme, wide := b.theme, b.wide
	visibleFiles := make([]*DiffFile, 0, len(a.paths))
	add, del := 0, 0
	for _, p := range a.paths {
		if f := a.files[p]; f != nil {
			visibleFiles = append(visibleFiles, f)
			add += f.Additions
			del += f.Deletions
		}
	}
	noun := "changed files"
	if a.allFiles.Get() {
		noun = "files"
	} else if len(a.paths) == 1 {
		noun = "changed file"
	}
	if a.allFiles.Get() && len(a.paths) == 1 {
		noun = "file"
	}

	statSpans := []t.Span{t.StyledSpan(fmt.Sprintf("%d %s", len(a.paths), noun), t.SpanStyle{Foreground: theme.Text, Bold: true})}
	if add > 0 || del > 0 {
		statSpans = append(statSpans, t.ColorSpan("  ", theme.TextMuted))
		statSpans = append(statSpans, changeStatSpans(add, del, theme)...)
		if wide {
			statSpans = append(statSpans, t.PlainSpan("  "))
			statSpans = append(statSpans, diffStatBarSpans(add, del, 12, theme)...)
		}
	}
	rows := []t.Widget{
		ellipsisText{Text: t.Text{Spans: statSpans, Style: t.Style{Width: t.Flex(1)}}},
	}

	if breakdown := statusBreakdownSpans(visibleFiles, theme); len(breakdown) > 0 {
		rows = append(rows, ellipsisText{Text: t.Text{Spans: breakdown, Style: t.Style{Width: t.Flex(1)}}})
	}

	if seen, total := a.seenProgress(); seen > 0 {
		rows = append(rows, seenProgressWidget(seen, total, wide, theme))
	}

	if summary := a.threadSummarySpans(a.review.Threads, theme); len(summary) > 0 {
		rows = append(rows, ellipsisText{Text: t.Text{Spans: summary, Style: t.Style{Width: t.Flex(1)}}})
	}

	// Primary action buttons.
	seen, total := a.seenProgress()
	startLabel := "Start reviewing"
	if seen > 0 && seen < total {
		startLabel = "Next unseen"
	} else if seen > 0 && seen == total {
		startLabel = "Open first file"
	}
	btnBg := theme.Surface
	var actions []shortcutButton
	if w := a.activeWalkthrough(); w != nil && !a.walkthroughHidden {
		wtDone, wtTotal := a.walkthroughProgress(w)
		wtLabel := "Start walkthrough"
		if wtDone > 0 && wtDone < wtTotal {
			wtLabel = "Continue walkthrough"
		} else if wtDone > 0 && wtDone == wtTotal {
			wtLabel = "Review walkthrough"
		}
		actions = append(actions,
			shortcutButton{
				Button: t.Button{
					ID:      "overview-start-walkthrough",
					Label:   wtLabel,
					Variant: t.ButtonPrimary,
					OnPress: a.startWalkthrough,
				},
				Shortcut: "Enter",
				Key:      "enter",
			},
			shortcutButton{
				Button: t.Button{
					ID:      "overview-start-review",
					Label:   startLabel,
					OnPress: a.overviewPrimaryAction,
					Style:   t.Style{ForegroundColor: theme.Text, BackgroundColor: btnBg},
				},
				Shortcut: "n",
				Key:      "n",
			},
		)
	} else {
		actions = append(actions, shortcutButton{
			Button: t.Button{
				ID:      "overview-start-review",
				Label:   startLabel,
				Variant: t.ButtonPrimary,
				OnPress: a.overviewPrimaryAction,
			},
			Shortcut: "Enter",
			Key:      "enter",
		})
		if a.hasWalkthroughs() && a.walkthroughHidden {
			actions = append(actions, shortcutButton{
				Button: t.Button{
					ID:      "overview-show-walkthrough",
					Label:   "Show walkthrough",
					OnPress: a.showWalkthrough,
					Style:   t.Style{ForegroundColor: theme.Text, BackgroundColor: btnBg},
				},
				Shortcut: "T",
				Key:      "T",
			})
		}
	}
	if pending := pendingSubmitCount(a.review); pending > 0 {
		actions = append(actions, shortcutButton{
			Button: t.Button{
				ID:      "overview-submit",
				Label:   fmt.Sprintf("Submit (%d)", pending),
				OnPress: a.exportFeedback,
				Style:   t.Style{ForegroundColor: theme.Warning, BackgroundColor: btnBg},
			},
			Shortcut: "f",
			Key:      "f",
		})
	}
	if a.activeStale() {
		actions = append(actions, shortcutButton{
			Button: t.Button{
				ID:      "overview-refresh",
				Label:   "Refresh",
				OnPress: a.refresh,
				Style:   t.Style{ForegroundColor: theme.Warning, BackgroundColor: btnBg},
			},
			Shortcut: "Ctrl+R",
			Key:      "ctrl+r",
		})
	}
	if a.filter.GetText() != "" {
		actions = append(actions, shortcutButton{
			Button: t.Button{
				ID:      "overview-clear-filter",
				Label:   "Clear filter",
				OnPress: a.clearFilter,
				Style:   t.Style{ForegroundColor: theme.Text, BackgroundColor: btnBg},
			},
			Shortcut: "Esc",
			Key:      "escape",
		})
	} else if a.compareFrom != "" {
		actions = append(actions, shortcutButton{
			Button: t.Button{
				ID:      "overview-full-diff",
				Label:   "Full review",
				OnPress: a.toggleCompare,
				Style:   t.Style{ForegroundColor: theme.Text, BackgroundColor: btnBg},
			},
			Shortcut: "s",
			Key:      "s",
		})
	}
	rows = append(rows, t.Spacer{Height: t.Cells(1)}, a.overviewButtonBar(b, actions))
	return rows
}

func (a *Aside) buildEmptyReasonSection(b *overviewBuild) []t.Widget {
	theme := b.theme
	var heading, detail string
	btnBg := theme.Surface
	var actions []shortcutButton

	switch {
	case a.filter.GetText() != "":
		q := singleLine(a.filter.GetText())
		heading = fmt.Sprintf("No files matching %q", q)
		detail = "Clear the filter or broaden to all repository files."
		actions = append(actions, shortcutButton{
			Button:   t.Button{ID: "empty-clear-filter", Label: "Clear filter", Variant: t.ButtonPrimary, OnPress: a.clearFilter},
			Shortcut: "Esc",
			Key:      "escape",
		})
		if !a.allFiles.Get() {
			actions = append(actions, shortcutButton{
				Button:   t.Button{ID: "empty-all-files", Label: "Search all files", OnPress: a.toggleAllFiles, Style: t.Style{ForegroundColor: theme.Text, BackgroundColor: btnBg}},
				Shortcut: "a",
				Key:      "a",
			})
		}
	case a.compareFrom != "":
		since := shortID(a.compareFrom)
		if a.review.IsPR() {
			since = fmt.Sprintf("Round %d", snapshotRound(a.review, a.compareFrom))
		}
		heading = "No changes since " + since
		detail = "Both snapshots have identical file contents."
		actions = append(actions, shortcutButton{
			Button:   t.Button{ID: "empty-full-review", Label: "Show full review", Variant: t.ButtonPrimary, OnPress: a.toggleCompare},
			Shortcut: "s",
			Key:      "s",
		})
	case a.ignoreWhitespace.Get():
		heading = "Only whitespace changes hidden"
		detail = "All changed lines in this view are whitespace-only edits."
		actions = append(actions, shortcutButton{
			Button:   t.Button{ID: "empty-show-ws", Label: "Show whitespace", Variant: t.ButtonPrimary, OnPress: a.toggleIgnoreWhitespace},
			Shortcut: "W",
			Key:      "W",
		})
	case !a.allFiles.Get():
		if isLiveSource(a.review.Source) {
			heading = "Working tree is clean"
			detail = "No uncommitted changes in this checkout. Browse repository files or switch to another worktree."
		} else {
			heading = "No changed files in this review"
			detail = "This snapshot has an empty diff."
		}
		actions = append(actions, shortcutButton{
			Button:   t.Button{ID: "empty-browse-all", Label: "Browse all files", Variant: t.ButtonPrimary, OnPress: a.toggleAllFiles},
			Shortcut: "a",
			Key:      "a",
		})
		actions = append(actions, shortcutButton{
			Button:   t.Button{ID: "empty-refresh", Label: "Refresh", OnPress: a.refresh, Style: t.Style{ForegroundColor: theme.Text, BackgroundColor: btnBg}},
			Shortcut: "Ctrl+R",
			Key:      "ctrl+r",
		})
		if len(a.worktrees) > 1 {
			actions = append(actions, shortcutButton{
				Button:   t.Button{ID: "empty-switch", Label: "Switch review", OnPress: a.openSwitcher, Style: t.Style{ForegroundColor: theme.Text, BackgroundColor: btnBg}},
				Shortcut: "Ctrl+T",
				Key:      "ctrl+t",
			})
		}
	default:
		heading = "No files in this view"
		detail = "Refresh the snapshot or switch to another review."
		actions = append(actions, shortcutButton{
			Button:   t.Button{ID: "empty-refresh", Label: "Refresh", Variant: t.ButtonPrimary, OnPress: a.refresh},
			Shortcut: "Ctrl+R",
			Key:      "ctrl+r",
		})
	}

	rows := []t.Widget{
		t.Text{Content: heading, Wrap: t.WrapSoft, Style: t.Style{Width: t.Flex(1), Bold: true, ForegroundColor: theme.Text}},
		t.Text{Content: detail, Wrap: t.WrapSoft, Style: t.Style{Width: t.Flex(1), ForegroundColor: theme.TextMuted}},
		t.Spacer{Height: t.Cells(1)},
		a.overviewButtonBar(b, actions),
	}
	return rows
}

type overviewHint struct {
	key, desc string
}

func (a *Aside) buildOverviewKeyHints(theme t.ThemeData, wide bool, hasFiles bool) []t.Widget {
	var pairs []overviewHint
	if hasFiles {
		pairs = []overviewHint{
			{"n / u", "Next / unseen file"},
			{"/", "Filter files"},
			{"a", "All / changed files"},
			{"Ctrl+T", "Switch review"},
			{"t", "Switch theme"},
			{"Ctrl+P", "Command palette"},
		}
	} else {
		pairs = []overviewHint{
			{"a", "Browse all files"},
			{"Ctrl+R", "Refresh snapshot"},
			{"/", "Filter files"},
			{"Ctrl+T", "Switch review"},
			{"t", "Switch theme"},
			{"Ctrl+P", "Command palette"},
		}
	}
	return keyHintGrid(pairs, wide, theme)
}

// buildDirectoryCard renders the live Directory Overview when a directory node
// is highlighted in the sidebar file tree.
func (a *Aside) buildDirectoryCard(b *overviewBuild) t.Widget {
	theme, wide := b.theme, b.wide
	dirPath := a.activeDir
	node, hasNode := a.dirNode(dirPath)

	descPaths := a.dirFilePaths(dirPath)
	descFiles := make([]*DiffFile, 0, len(descPaths))
	add, del, seenCount := 0, 0, 0
	for _, p := range descPaths {
		if f := a.files[p]; f != nil {
			descFiles = append(descFiles, f)
			add += f.Additions
			del += f.Deletions
		}
		if a.isSeen(p) {
			seenCount++
		}
	}
	if hasNode && len(descPaths) == 0 {
		add, del = node.Data.Additions, node.Data.Deletions
	}

	leftTitle := fmt.Sprintf("[b $Text]Directory[/] [$TextMuted]· %d %s[/]", len(descPaths), pluralize(len(descPaths), "file", "files"))
	rightTitle := ""
	if wide && (add > 0 || del > 0) {
		parts := []string{}
		if add > 0 {
			parts = append(parts, fmt.Sprintf("[$Success]+%d[/]", add))
		}
		if del > 0 {
			parts = append(parts, fmt.Sprintf("[$Error]−%d[/]", del))
		}
		rightTitle = strings.Join(parts, " ")
	}

	children := []t.Widget{}

	// Breadcrumb path header.
	parts := splitDiffPath(dirPath)
	var crumbSpans []t.Span
	for i, seg := range parts {
		if i > 0 {
			crumbSpans = append(crumbSpans, t.ColorSpan(" ▸ ", theme.TextDisabled))
		}
		if i == len(parts)-1 {
			crumbSpans = append(crumbSpans, t.StyledSpan(singleLine(seg)+"/", t.SpanStyle{Foreground: theme.Text, Bold: true}))
		} else {
			crumbSpans = append(crumbSpans, t.ColorSpan(singleLine(seg), theme.TextMuted))
		}
	}
	if len(crumbSpans) == 0 {
		crumbSpans = []t.Span{t.StyledSpan(singleLine(dirPath)+"/", t.SpanStyle{Foreground: theme.Text, Bold: true})}
	}
	children = append(children, ellipsisText{Text: t.Text{Spans: crumbSpans, Style: t.Style{Width: t.Flex(1)}}})

	// Scope metrics.
	noun := "changed files"
	if a.allFiles.Get() {
		noun = "files"
	} else if len(descPaths) == 1 {
		noun = "changed file"
	}
	if a.allFiles.Get() && len(descPaths) == 1 {
		noun = "file"
	}
	statSpans := []t.Span{t.ColorSpan(fmt.Sprintf("%d %s", len(descPaths), noun), theme.TextMuted)}
	if add > 0 || del > 0 {
		statSpans = append(statSpans, t.PlainSpan("  "))
		statSpans = append(statSpans, changeStatSpans(add, del, theme)...)
		if wide {
			statSpans = append(statSpans, t.PlainSpan("  "))
			statSpans = append(statSpans, diffStatBarSpans(add, del, 12, theme)...)
		}
	}
	children = append(children, ellipsisText{Text: t.Text{Spans: statSpans, Style: t.Style{Width: t.Flex(1)}}})

	if breakdown := statusBreakdownSpans(descFiles, theme); len(breakdown) > 0 {
		children = append(children, ellipsisText{Text: t.Text{Spans: breakdown, Style: t.Style{Width: t.Flex(1)}}})
	}
	if len(descPaths) > 0 && seenCount > 0 {
		children = append(children, seenProgressWidget(seenCount, len(descPaths), wide, theme))
	}

	dirThreads := a.dirThreads(dirPath)
	if summary := a.threadSummarySpans(dirThreads, theme); len(summary) > 0 {
		children = append(children, ellipsisText{Text: t.Text{Spans: summary, Style: t.Style{Width: t.Flex(1)}}})
	}

	// Action buttons.
	btnBg := theme.Surface
	openLabel := "Open first file"
	if seenCount > 0 && seenCount < len(descPaths) {
		openLabel = "Next unseen"
	}
	seenLabel := "Mark dir seen"
	if len(descPaths) > 0 && seenCount == len(descPaths) {
		seenLabel = "Unmark dir seen"
	}
	var actions []shortcutButton
	if len(descPaths) > 0 {
		actions = append(actions,
			shortcutButton{
				Button:   t.Button{ID: "dir-open-first", Label: openLabel, Variant: t.ButtonPrimary, OnPress: func() { a.openDirFirstFile(dirPath) }},
				Shortcut: "Enter",
				Key:      "enter",
			},
			shortcutButton{
				Button:   t.Button{ID: "dir-mark-seen", Label: seenLabel, OnPress: a.markSeen, Style: t.Style{ForegroundColor: theme.Text, BackgroundColor: btnBg}},
				Shortcut: "m",
				Key:      "m",
			},
		)
	}
	actions = append(actions, shortcutButton{
		Button:   t.Button{ID: "dir-copy-path", Label: "Copy path", OnPress: a.copySelectionOrPath, Style: t.Style{ForegroundColor: theme.Text, BackgroundColor: btnBg}},
		Shortcut: "y",
		Key:      "y",
	})
	children = append(children, t.Spacer{Height: t.Cells(1)}, a.overviewButtonBar(b, actions))

	// Direct contents, then the comments in this directory.
	for _, section := range [][]t.Widget{
		a.overviewListSection(b, "contents", "Contents", a.overview.contents),
		a.overviewListSection(b, "comments", "Comments in this directory", a.overview.comments),
	} {
		if len(section) > 0 {
			children = append(children, messageDivider{theme: theme})
			children = append(children, section...)
		}
	}

	// Contextual hints.
	children = append(children, messageDivider{theme: theme})
	children = append(children, keyHintGrid([]overviewHint{
		{"Enter", "Open first file"},
		{"m", "Toggle dir seen"},
		{"u", "Next unseen file"},
		{"y", "Copy dir path"},
	}, wide, theme)...)

	return a.overviewCardFrame(theme, leftTitle, rightTitle, children)
}

// --- Shared visual helpers ---

func diffStatBarSpans(add, del, width int, theme t.ThemeData) []t.Span {
	if width <= 0 || (add <= 0 && del <= 0) {
		return nil
	}
	total := add + del
	addCells := (add*width + total/2) / total
	delCells := width - addCells
	if add > 0 && addCells == 0 {
		addCells = 1
		delCells = max(0, width-1)
	}
	if del > 0 && delCells == 0 {
		delCells = 1
		addCells = max(0, width-1)
	}
	var spans []t.Span
	if addCells > 0 {
		spans = append(spans, t.ColorSpan(strings.Repeat("━", addCells), theme.Success))
	}
	if delCells > 0 {
		spans = append(spans, t.ColorSpan(strings.Repeat("━", delCells), theme.Error))
	}
	return spans
}

func scaledBarWidth(churn, maxChurn, maxWidth int) int {
	if churn <= 0 || maxChurn <= 0 || maxWidth <= 0 {
		return 0
	}
	w := (churn*maxWidth + maxChurn - 1) / maxChurn
	return clampInt(w, 1, maxWidth)
}

func seenProgressWidget(seen, total int, wide bool, theme t.ThemeData) t.Widget {
	pct := 100 * seen / max(1, total)
	spans := []t.Span{
		t.ColorSpan(fmt.Sprintf("%d/%d seen · %d%%", seen, total, pct), theme.Success),
	}
	if wide {
		const barW = 10
		filled := (seen * barW) / max(1, total)
		if seen > 0 && filled == 0 {
			filled = 1
		}
		spans = append(spans, t.PlainSpan("  "))
		if filled > 0 {
			spans = append(spans, t.ColorSpan(strings.Repeat("━", filled), theme.Success))
		}
		if rest := barW - filled; rest > 0 {
			spans = append(spans, t.ColorSpan(strings.Repeat("─", rest), theme.TextDisabled))
		}
	}
	return ellipsisText{Text: t.Text{Spans: spans, Style: t.Style{Width: t.Flex(1)}}}
}

func fileStatusColor(kind diffFileStatusKind, theme t.ThemeData) t.Color {
	switch kind {
	case diffFileStatusAdded:
		return theme.Success
	case diffFileStatusDeleted:
		return theme.Error
	case diffFileStatusRenamed:
		return theme.Info
	default:
		return theme.Warning
	}
}

func statusBreakdownSpans(files []*DiffFile, theme t.ThemeData) []t.Span {
	var added, modified, renamed, deleted int
	for _, f := range files {
		_, kind := diffFileStatus(f)
		switch kind {
		case diffFileStatusAdded:
			added++
		case diffFileStatusModified:
			modified++
		case diffFileStatusRenamed:
			renamed++
		case diffFileStatusDeleted:
			deleted++
		}
	}
	type part struct {
		n     int
		label string
		color t.Color
	}
	all := []part{
		{added, "added", theme.Success},
		{modified, "modified", theme.Warning},
		{renamed, "renamed", theme.Info},
		{deleted, "deleted", theme.Error},
	}
	var spans []t.Span
	for _, p := range all {
		if p.n == 0 {
			continue
		}
		if len(spans) > 0 {
			spans = append(spans, t.ColorSpan(" · ", theme.TextDisabled))
		}
		spans = append(spans, t.ColorSpan(fmt.Sprintf("%d %s", p.n, p.label), p.color))
	}
	return spans
}

func (a *Aside) threadSummarySpans(threads []ReviewThread, theme t.ThemeData) []t.Span {
	if len(threads) == 0 {
		return nil
	}
	var open, pending, resolved, unread int
	for _, thread := range threads {
		if isUntouchedGuideThread(a.review, thread) {
			continue
		}
		switch {
		case thread.hasDraft() || thread.PendingReopen:
			pending++
		case thread.Status == "resolved":
			resolved++
		default:
			open++
		}
		if a.isThreadUnread(thread) {
			unread++
		}
	}
	var spans []t.Span
	addPart := func(text string, color t.Color) {
		if len(spans) > 0 {
			spans = append(spans, t.ColorSpan(" · ", theme.TextDisabled))
		}
		spans = append(spans, t.ColorSpan(text, color))
	}
	if unread > 0 {
		addPart(fmt.Sprintf("● %d new", unread), theme.Accent)
	}
	if open > 0 {
		addPart(fmt.Sprintf("● %d open", open), theme.Info)
	}
	if pending > 0 {
		addPart(fmt.Sprintf("%d pending", pending), theme.Warning)
	}
	if resolved > 0 {
		addPart(fmt.Sprintf("○ %d resolved", resolved), theme.TextMuted)
	}
	return spans
}

func keyHintGrid(pairs []overviewHint, wide bool, theme t.ThemeData) []t.Widget {
	renderCell := func(key, desc string) t.Widget {
		return ellipsisText{
			Text: t.Text{
				Spans: []t.Span{
					t.StyledSpan(key, t.SpanStyle{Foreground: theme.Primary, Bold: true}),
					t.ColorSpan("  "+desc, theme.TextMuted),
				},
				Style: t.Style{Width: t.Flex(1)},
			},
		}
	}
	if !wide {
		rows := make([]t.Widget, 0, len(pairs))
		for _, p := range pairs {
			rows = append(rows, renderCell(p.key, p.desc))
		}
		return rows
	}
	rows := make([]t.Widget, 0, (len(pairs)+1)/2)
	for i := 0; i < len(pairs); i += 2 {
		left := renderCell(pairs[i].key, pairs[i].desc)
		var right t.Widget = t.Spacer{Width: t.Flex(1)}
		if i+1 < len(pairs) {
			right = renderCell(pairs[i+1].key, pairs[i+1].desc)
		}
		rows = append(rows, t.Row{Spacing: 2, Style: t.Style{Width: t.Flex(1)}, Children: []t.Widget{left, right}})
	}
	return rows
}

func pluralize(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}

func escapeMarkup(s string) string {
	return strings.NewReplacer("[", "\\[", "]", "\\]").Replace(s)
}

// --- Directory & overview data / navigation helpers ---

func (a *Aside) dirNode(dirPath string) (t.TreeNode[DiffTreeNodeData], bool) {
	if dirPath == "" || a.tree == nil {
		return t.TreeNode[DiffTreeNodeData]{}, false
	}
	if tp, ok := a.dirTreePaths[dirPath]; ok {
		return a.tree.NodeAtPath(tp)
	}
	return t.TreeNode[DiffTreeNodeData]{}, false
}

func (a *Aside) dirFilePaths(dirPath string) []string {
	if dirPath == "" {
		return nil
	}
	prefix := dirPath + "/"
	out := make([]string, 0)
	for _, p := range a.paths {
		if strings.HasPrefix(p, prefix) {
			out = append(out, p)
		}
	}
	return out
}

func (a *Aside) dirThreads(dirPath string) []ReviewThread {
	if dirPath == "" || a.review == nil {
		return nil
	}
	prefix := dirPath + "/"
	out := make([]ReviewThread, 0)
	for _, thread := range a.review.Threads {
		if isUntouchedGuideThread(a.review, thread) {
			continue
		}
		if strings.HasPrefix(thread.Anchor.Path, prefix) {
			out = append(out, thread)
		}
	}
	return out
}

func (a *Aside) dirSeenProgress(dirPath string) (seen, total int) {
	for _, p := range a.dirFilePaths(dirPath) {
		total++
		if a.isSeen(p) {
			seen++
		}
	}
	return
}

func (a *Aside) selectDir(dirPath string) {
	if !a.stashComposer() {
		if p, ok := a.treePaths[a.active]; ok {
			a.tree.CursorPath.Set(p)
		} else if p, ok := a.dirTreePaths[a.activeDir]; ok {
			a.tree.CursorPath.Set(p)
		}
		return
	}
	if a.active == "" && a.activeDir == dirPath {
		return
	}
	a.resetOverscroll()
	a.pendingScrollToBottom = false
	a.rememberPosition()
	a.active = ""
	a.activeDir = dirPath
	a.activeThread = ""
	a.cursor = nil
	a.clearSelection()
	if tp, ok := a.dirTreePaths[dirPath]; ok {
		a.tree.CursorPath.Set(tp)
	}
	a.scroll.Offset.Set(0)
	a.bump()
}

func (a *Aside) showOverview() {
	if a.editing.Peek() {
		return
	}
	a.resetOverscroll()
	a.pendingScrollToBottom = false
	a.rememberPosition()
	a.active = ""
	a.activeDir = ""
	a.activeThread = ""
	a.cursor = nil
	a.clearSelection()
	a.tree.CursorPath.Set([]int{})
	a.scroll.Offset.Set(0)
	a.bump()
	t.RequestFocus(viewerScrollID)
}

func (a *Aside) openDirFirstFile(dirPath string) {
	paths := a.dirFilePaths(dirPath)
	if len(paths) == 0 {
		return
	}
	target := paths[0]
	for _, p := range paths {
		if !a.isSeen(p) {
			target = p
			break
		}
	}
	a.selectFile(target)
	if !a.editing.Peek() {
		t.RequestFocus(viewerScrollID)
	}
}

func (a *Aside) overviewPrimaryAction() {
	if a.editing.Peek() {
		return
	}
	if a.activeDir != "" {
		a.openDirFirstFile(a.activeDir)
		return
	}
	if len(a.paths) > 0 {
		target := a.paths[0]
		for _, p := range a.paths {
			if !a.isSeen(p) {
				target = p
				break
			}
		}
		a.selectFile(target)
		t.RequestFocus(viewerScrollID)
		return
	}
	switch {
	case a.filter.GetText() != "":
		a.clearFilter()
	case a.compareFrom != "":
		a.toggleCompare()
	case a.ignoreWhitespace.Get():
		a.toggleIgnoreWhitespace()
	case !a.allFiles.Get():
		a.toggleAllFiles()
	default:
		a.refresh()
	}
}

func (a *Aside) toggleDirSeen(dirPath string) {
	paths := a.dirFilePaths(dirPath)
	if len(paths) == 0 {
		return
	}
	seen, total := a.dirSeenProgress(dirPath)
	if seen == total {
		for _, p := range paths {
			delete(a.seen, p)
		}
		_ = a.store.SaveSeenFiles(a.review.ID, a.seen)
		a.notifyInfo(fmt.Sprintf("Cleared seen marks in %s/", dirPath))
	} else {
		for _, p := range paths {
			if file := a.files[p]; file != nil {
				a.seen[p] = a.fingerprint(file)
			}
		}
		_ = a.store.SaveSeenFiles(a.review.ID, a.seen)
		a.playCue(seenCue, dirPath+"/")
		a.notifySuccess(fmt.Sprintf("Marked %d %s in %s/ seen", len(paths), pluralize(len(paths), "file", "files"), dirPath))
	}
	a.bump()
}
