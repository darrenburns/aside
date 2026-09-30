package app

import (
	"fmt"
	"strings"

	t "github.com/darrenburns/terma"
)

func (a *Aside) Build(ctx t.BuildContext) t.Widget {
	_ = a.version.Get()
	theme := ctx.Theme()
	content := a.buildReviewContent()
	// The scrollbar keeps its focused colour while the diff content has focus.
	var thumb t.Color
	if id, ok := ctx.Focused().(t.Identifiable); ok && id.WidgetID() == viewerScrollID {
		thumb = theme.Primary
	}
	right := t.Dock{Top: []t.Widget{a.viewerTitle(theme)}, Body: reviewViewport{Column: t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)}, Children: []t.Widget{
		t.Scrollable{ID: viewerScrollViewID, State: a.scroll, ScrollbarThumbColor: thumb, Style: t.Style{Width: t.Flex(1), Height: t.Auto, MaxHeight: t.Percent(100)}, Child: content},
		t.Spacer{},
	}}, app: a}}
	var body t.Widget = right
	if a.sidebarVisible.Get() {
		divider := theme.TextDisabled
		if a.dividerHovered.Get() {
			divider = theme.Accent.WithAlpha(.5)
		}
		body = t.SplitPane{ID: "aside-split", DisableFocus: !a.dividerActive.Get(), State: a.split, Orientation: t.SplitHorizontal, MinPaneSize: 12, DividerSize: 1,
			DividerBackground: theme.Background, DividerForeground: t.NewGradient(theme.Background, divider, theme.Background).WithAngle(0),
			DividerFocusForeground: t.NewGradient(theme.Background, theme.Accent, theme.Background).WithAngle(0),
			Hover:                  func(e t.HoverEvent) { a.dividerHovered.Set(e.Type == t.HoverEnter) },
			OnExitFocus:            func() { a.dividerActive.Set(false); t.RequestFocus(filesTreeID) },
			First:                  a.buildSidebar(ctx, theme), Second: right, Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)},
		}
	}
	footer := []t.Widget{asideStatusBar{app: a}}
	return t.Stack{Style: t.Style{Width: t.Flex(1), Height: t.Flex(1), BackgroundColor: theme.Background}, Children: []t.Widget{
		t.Dock{Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)}, Top: []t.Widget{a.buildHeader(theme)}, Bottom: footer, Body: body},
		t.CommandPalette{ID: paletteID, State: a.palette, Position: t.FloatPositionTopCenter, Offset: t.Offset{Y: 1}, BackdropColor: t.Black.WithAlpha(.05), OnCursorChange: a.previewTheme, OnDismiss: a.dismissPalette},
		t.CommandPalette{ID: switcherID, State: a.switcher, Position: t.FloatPositionTopCenter, Offset: t.Offset{Y: 1}, BackdropColor: t.Black.WithAlpha(.05), Placeholder: "Switch worktree…", RenderItem: a.renderSwitcherItem(theme), Style: t.Style{Width: t.Cells(76)}},
	}}
}

// The header says where you are and flags what needs you elsewhere; keys and
// the current mode live in the status bar.
func (a *Aside) buildHeader(theme t.ThemeData) t.Widget {
	var alerts []t.Widget
	if a.activeStale() {
		alerts = append(alerts, t.Text{ID: "aside-stale", Content: "◌ Out of date", Click: func(t.MouseEvent) { a.refresh() }, Style: t.Style{ForegroundColor: theme.Warning}})
	}
	if threads, worktrees := a.unreadElsewhere(); threads > 0 {
		label := fmt.Sprintf("● %d new in %d worktrees", threads, worktrees)
		if worktrees == 1 {
			label = fmt.Sprintf("● %d new elsewhere", threads)
		}
		alerts = append(alerts, t.Text{ID: "aside-worktrees", Content: label, Click: func(t.MouseEvent) { a.openSwitcher() }, Style: t.Style{ForegroundColor: theme.Accent}})
	}
	return t.Row{Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsets{Right: 1}, BackgroundColor: theme.Surface}, Spacing: 1, Children: []t.Widget{
		t.Label("ASIDE", t.LabelPrimary, theme), a.headerLocation(theme), t.Row{Spacing: 2, Children: alerts},
	}}
}

// headerLocation names where you are: project ▸ worktree, its branch, and what
// the diff compares against. Reviews outside a worktree show their title.
func (a *Aside) headerLocation(theme t.ThemeData) t.Widget {
	var spans []t.Span
	e, ok := a.currentWorktree()
	if !ok || e.ReviewID != a.review.ID {
		spans = []t.Span{t.ColorSpan(singleLine(a.review.Title), theme.Text)}
	} else {
		spans = []t.Span{t.ColorSpan(singleLine(e.Project), theme.TextMuted)}
		if !e.Main {
			spans = append(spans, t.ColorSpan(" ▸ ", theme.TextDisabled), t.ColorSpan(singleLine(e.Name()), theme.Text))
		}
		if e.Branch != "" && e.Branch != e.Name() {
			spans = append(spans, t.ColorSpan("  "+singleLine(e.Branch), theme.Secondary))
		}
		if base, ok := strings.CutPrefix(a.review.Source, "branch:"); ok {
			compare := base
			if snapshot, ok := a.review.Snapshots[a.review.Current]; ok && len(snapshot.Base) >= 7 {
				compare += "@" + snapshot.Base[:7]
			}
			spans = append(spans, t.ColorSpan(" → ", theme.TextDisabled), t.ColorSpan(singleLine(compare), theme.TextMuted))
		}
	}
	if a.compareFrom != "" {
		spans = append(spans, t.ColorSpan("  since "+shortID(a.compareFrom), theme.Warning))
	}
	location := t.Text{Spans: spans, Style: t.Style{Width: t.Flex(1)}}
	if len(a.worktrees) > 1 {
		location.Click = func(t.MouseEvent) { a.openSwitcher() }
	}
	return location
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

// openTreeFile handles Enter in the file tree: a collapsed large diff is shown
// without moving focus to it.
func (a *Aside) openTreeFile(n DiffTreeNodeData) {
	if !n.IsDir {
		a.selectFile(n.Path)
		a.revealLargeDiff()
	}
}
func (a *Aside) buildSidebar(ctx t.BuildContext, theme t.ThemeData) t.Widget {
	fileTree := t.Tree[DiffTreeNodeData]{ID: filesTreeID, State: a.tree, ScrollState: a.treeScroll, NodeID: func(n DiffTreeNodeData) string { return n.NodeKey }, HasChildren: func(n DiffTreeNodeData) bool { return n.IsDir },
		OnCursorChange: func(n DiffTreeNodeData) {
			if !n.IsDir {
				a.selectFile(n.Path)
			}
		},
		OnSelect: func(n DiffTreeNodeData, _ []DiffTreeNodeData) { a.openTreeFile(n) }, Style: t.Style{Width: t.Flex(1)}}
	focused := ctx.IsFocused(fileTree)
	fileTree.RenderNode = func(n DiffTreeNodeData, c t.TreeNodeContext) t.Widget {
		rowStyle := t.Style{Width: t.Flex(1), Padding: t.EdgeInsets{Right: 1}}
		textStyle := t.Style{Width: t.Flex(1), ForegroundColor: theme.Text, Strikethrough: !n.IsDir && a.isSeen(n.Path)}
		if n.IsDir {
			textStyle.ForegroundColor = theme.TextMuted
		}
		if c.Active {
			rowStyle.BackgroundColor = theme.ActiveCursor.WithAlpha(.25)
			if focused {
				rowStyle.BackgroundColor = theme.ActiveCursor
				textStyle.ForegroundColor = theme.SelectionText
			}
		}
		name := singleLine(n.Name)
		if n.IsDir {
			name += "/"
		}
		label := t.Text{Content: name, Style: textStyle}
		if match := t.MatchString(name, a.filter.GetText(), t.FilterOptions{Mode: t.FilterFuzzy}); a.filter.GetText() != "" && match.Matched {
			label.Content = ""
			label.Spans = t.HighlightSpans(name, match.Ranges, t.MatchHighlightStyle(theme))
		}
		stats := changeStatSpans(n.Additions, n.Deletions, theme)
		if n.IsDir {
			for i := range stats {
				stats[i].Style.Foreground = theme.TextMuted
			}
		}
		if c.Active && focused {
			for i := range stats {
				stats[i].Style.Foreground = theme.SelectionText
			}
		}
		return t.Row{Style: rowStyle, Children: []t.Widget{label, t.Spacer{Width: t.Cells(1)}, t.Text{Spans: stats}}}
	}
	add, del := 0, 0
	for _, p := range a.paths {
		add += a.files[p].Additions
		del += a.files[p].Deletions
	}
	mode := "Changes"
	if a.allFiles.Get() {
		mode = "Files"
	}
	if a.compareFrom != "" {
		mode = "Since " + shortID(a.compareFrom)
	}
	top := []t.Widget{t.Row{Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0)}, Children: []t.Widget{
		t.Text{Content: fmt.Sprintf("%s · %d", mode, len(a.paths)), Style: t.Style{Width: t.Flex(1), ForegroundColor: theme.TextMuted}}, t.Spacer{Width: t.Cells(1)}, t.Text{Spans: changeStatSpans(add, del, theme)},
	}}}
	if seen, total := a.seenProgress(); seen > 0 {
		top = append(top, t.Text{Content: fmt.Sprintf(" %d/%d seen · %d%%", seen, total, 100*seen/max(1, total)), Style: t.Style{ForegroundColor: theme.Success}})
	}
	if a.filtering.Get() || a.filter.GetText() != "" {
		top = append(top, t.TextInput{ID: filterID, State: a.filter, Placeholder: "Filter files…", Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0), BackgroundColor: theme.Surface},
			OnChange: func(string) { a.rebuildFiles(); a.bump() }, ExtraKeybinds: []t.Keybind{
				{Key: "escape", Name: "Clear filter", Action: a.clearFilter},
				{Key: "enter", Name: "Browse", Action: func() { a.filtering.Set(false); t.RequestFocus(filesTreeID) }},
				{Key: "down", Hidden: true, Action: func() { a.nextFile(1) }},
				{Key: "up", Hidden: true, Action: func() { a.nextFile(-1) }},
			}})
	}
	files := t.Dock{Top: top, Body: t.Scrollable{ID: "aside-tree-scroll", State: a.treeScroll, Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)}, Child: fileTree}}
	return a.buildReviewSidebar(ctx, theme, files)
}
func (a *Aside) viewerTitle(theme t.ThemeData) t.Widget {
	bg := t.ColorProvider(theme.Surface)
	if a.isSeen(a.active) {
		bg = t.NewGradient(theme.SuccessBg, theme.Background).WithAngle(90)
	}
	meta := []t.Span{}
	if file := a.files[a.active]; file != nil {
		meta = changeStatSpans(file.Additions, file.Deletions, theme)
	}
	for i, p := range a.paths {
		if p == a.active {
			meta = append(meta, t.ColorSpan(fmt.Sprintf("  %d/%d", i+1, len(a.paths)), theme.TextMuted))
			break
		}
	}
	return t.Row{Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0), BackgroundColor: bg}, Children: []t.Widget{
		viewerPathText{Text: t.Text{Content: singleLine(a.active), Style: t.Style{Width: t.Flex(1), Bold: true, ForegroundColor: theme.Text}}, FullPath: singleLine(a.active), EllipsisColor: theme.TextMuted},
		t.Spacer{Width: t.Cells(1)}, t.Text{Spans: meta},
	}}
}

func commentCountLabel(count int) string {
	if count == 1 {
		return "1 comment"
	}
	return fmt.Sprintf("%d comments", count)
}
