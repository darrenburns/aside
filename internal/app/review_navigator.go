package app

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	t "github.com/darrenburns/terma"
)

const (
	reviewListID       = "aside-review-list"
	reviewListScrollID = "aside-review-list-scroll"
	reviewSplitID      = "aside-review-split"
)

// Refresh from the current file in handlers, preserving identity rather than
// row position when another client adds, removes, or replaces comments.
func (a *Aside) syncReviewNavigator() {
	previous, _ := a.reviewList.SelectedItem()
	fileChanged := a.reviewListFile != a.active
	items := []ReviewThread{}
	for _, thread := range a.review.Threads {
		if thread.Anchor.Path == a.active {
			items = append(items, thread)
		}
	}
	a.reviewList.SetItems(items)
	a.reviewListFile = a.active
	if fileChanged {
		a.reviewListScroll.Offset.Set(0)
	}
	index, activeFound := 0, false
	for i, thread := range items {
		if !fileChanged && thread.ID == previous.ID {
			index = i
		}
		if thread.ID == a.activeThread {
			index, activeFound = i, true
			break
		}
	}
	if !activeFound {
		a.activeThread = ""
	}
	if len(items) > 0 {
		a.reviewList.SelectIndex(index)
	}
}

func (a *Aside) selectReviewEntry(thread ReviewThread) {
	if a.editing.Peek() || thread.Anchor.Path != a.active {
		return
	}
	a.focusComment(thread.ID)
}

func (a *Aside) focusReviewNavigator() {
	if a.editing.Peek() {
		return
	}
	if thread, ok := a.reviewList.SelectedItem(); ok {
		a.sidebarVisible.Set(true)
		a.selectReviewEntry(thread)
		t.RequestFocus(reviewListID)
	} else {
		a.status.Set("No comments in this file")
	}
}

func (a *Aside) resizeReviewNavigator() {
	if a.editing.Peek() || a.reviewList.ItemCount() == 0 {
		return
	}
	a.sidebarVisible.Set(true)
	a.reviewDividerActive.Set(true)
	a.palette.SetNextFocusIDOnClose(reviewSplitID)
	t.RequestFocus(reviewSplitID)
}

func reviewEntrySummary(thread ReviewThread) string {
	if len(thread.Messages) > 0 {
		for _, line := range strings.Split(thread.Messages[0].Body, "\n") {
			if line = strings.Join(strings.Fields(safeText(line)), " "); line != "" {
				return ansi.Truncate(line, 160, "…")
			}
		}
	}
	return "No comment text"
}

func reviewEntryRange(anchor ReviewAnchor) string { return anchor.Label() }

func reviewEntryKind(thread ReviewThread) string {
	switch thread.Kind {
	case "finding":
		return "Finding"
	case "explanation":
		return "Explanation"
	}
	return "Feedback"
}

// reviewEntryStatus matches the status badge colours on comment cards.
func reviewEntryStatus(thread ReviewThread, theme t.ThemeData) (string, t.Color) {
	switch {
	case !thread.Submitted:
		return "draft", theme.Warning
	case thread.Status == "resolved":
		return "resolved", theme.Success
	}
	return thread.Status, theme.Info
}

func (a *Aside) buildReviewSidebar(ctx t.BuildContext, theme t.ThemeData, files t.Widget) t.Widget {
	items := a.reviewList.Items.Get()
	if len(items) == 0 {
		return files
	}
	open := 0
	for _, thread := range items {
		if thread.Submitted && thread.Status != "resolved" {
			open++
		}
	}
	list := t.List[ReviewThread]{
		ID: reviewListID, State: a.reviewList, ScrollState: a.reviewListScroll,
		DisableFocus:   a.editing.Get(),
		OnCursorChange: a.selectReviewEntry,
		OnSelect: func(thread ReviewThread) {
			a.selectReviewEntry(thread)
			if !a.editing.Peek() {
				t.RequestFocus(viewerScrollID)
			}
		},
		Style: t.Style{Width: t.Flex(1)},
	}
	focused := ctx.IsFocused(list)
	// Entries follow the file list above: dense rows, the same cursor colours,
	// and a coloured status where the file list shows its change counts.
	list.RenderItem = func(thread ReviewThread, cursor, _ bool) t.Widget {
		active := thread.ID == a.activeThread
		bg, fg, muted := t.Color{}, theme.Text, theme.TextMuted
		if active || cursor && focused {
			bg = theme.ActiveCursor.WithAlpha(.25)
			if cursor && focused {
				bg, fg, muted = theme.ActiveCursor, theme.SelectionText, theme.SelectionText
			}
		}
		status, statusColor := reviewEntryStatus(thread, theme)
		if cursor && focused {
			statusColor = theme.SelectionText
		}
		label := fg
		if thread.Status == "resolved" && !(cursor && focused) {
			label = muted
		}
		detail := []t.Span{t.ColorSpan(reviewEntryKind(thread)+" · "+reviewEntrySummary(thread), muted)}
		if thread.Anchor.Snapshot != a.review.Current {
			outdated := theme.Warning
			if cursor && focused {
				outdated = theme.SelectionText
			}
			detail = append([]t.Span{t.ColorSpan("Outdated · ", outdated)}, detail...)
		}
		selectEntry := func(t.MouseEvent) {
			a.selectReviewEntry(thread)
			if !a.editing.Peek() {
				t.RequestFocus(reviewListID)
			}
		}
		return t.Column{
			ID: "review-entry-" + thread.ID, Click: selectEntry,
			Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsets{Left: 1, Right: 1}, BackgroundColor: bg},
			Children: []t.Widget{
				t.Row{Click: selectEntry, Style: t.Style{Width: t.Flex(1)}, Children: []t.Widget{
					ellipsisText{Text: t.Text{Spans: []t.Span{t.ColorSpan(reviewEntryRange(thread.Anchor), label)}, Click: selectEntry, Style: t.Style{Width: t.Flex(1)}}},
					t.Spacer{Width: t.Cells(1)},
					t.Text{Content: status, Click: selectEntry, Style: t.Style{ForegroundColor: statusColor}},
				}},
				ellipsisText{Text: t.Text{Spans: detail, Click: selectEntry, Style: t.Style{Width: t.Flex(1)}}},
			},
		}
	}
	drafts := 0
	for _, thread := range items {
		if !thread.Submitted {
			drafts++
		}
	}
	header := t.Row{Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0)}, Children: []t.Widget{
		navigatorHeader{Text: t.Text{Content: "Comments", Style: t.Style{Width: t.Flex(1), Height: t.Cells(1)}}, total: len(items), open: open, drafts: drafts, theme: theme},
	}}
	navigator := t.Dock{Top: []t.Widget{header}, Body: t.Scrollable{ID: reviewListScrollID, State: a.reviewListScroll, Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)}, Child: list}}
	dividerFocused := false
	if id, ok := ctx.Focused().(t.Identifiable); ok {
		dividerFocused = id.WidgetID() == reviewSplitID
	}
	return FocusAwareSplitPane{SplitPane: t.SplitPane{
		ID: reviewSplitID, State: a.reviewSplit, Orientation: t.SplitVertical, MinPaneSize: 5, DividerSize: 1,
		DividerForeground: theme.Border, DividerFocusForeground: theme.Primary, DividerBackground: theme.Background,
		First: files, Second: navigator, Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)},
		OnExitFocus: func() { a.reviewDividerActive.Set(false); t.RequestFocus(reviewListID) },
	}, AllowFocus: a.reviewDividerActive.Get(), EnableKeybinds: dividerFocused}
}

// ellipsisText draws one line of spans, ending in "…" when it would overflow.
type ellipsisText struct{ t.Text }

func (e ellipsisText) Build(t.BuildContext) t.Widget { return e }
func (e ellipsisText) Render(ctx *t.RenderContext) {
	text := e.Text
	text.Content = ""
	text.Spans = truncateSpans(e.Spans, ctx.Width)
	text.Render(ctx)
}

func truncateSpans(spans []t.Span, width int) []t.Span {
	var out []t.Span
	used := 0
	for _, span := range spans {
		w := ansi.StringWidth(span.Text)
		if used+w <= width {
			out = append(out, span)
			used += w
			continue
		}
		span.Text = ansi.Truncate(span.Text, max(0, width-used), "…")
		return append(out, span)
	}
	return out
}

func spansWidth(spans []t.Span) int {
	w := 0
	for _, span := range spans {
		w += ansi.StringWidth(span.Text)
	}
	return w
}

// navigatorHeader mirrors the file list's "Changes · N  +a −b" header, and
// sheds detail rather than clipping words when the sidebar is narrow.
type navigatorHeader struct {
	t.Text
	total, open, drafts int
	theme               t.ThemeData
}

func (h navigatorHeader) Build(t.BuildContext) t.Widget { return h }
func (h navigatorHeader) Render(ctx *t.RenderContext) {
	// Drafts are not open yet: they reach the agent only when submitted.
	var full, short []t.Span
	if h.open > 0 || h.drafts == 0 {
		full = append(full, t.ColorSpan(fmt.Sprintf("%d open", h.open), h.theme.Info))
		short = append(short, t.ColorSpan(fmt.Sprint(h.open), h.theme.Info))
	}
	if h.drafts > 0 {
		if len(full) > 0 {
			full, short = append(full, t.PlainSpan(" ")), append(short, t.PlainSpan(" "))
		}
		full = append(full, t.ColorSpan(fmt.Sprintf("%d draft", h.drafts), h.theme.Warning))
		short = append(short, t.ColorSpan(fmt.Sprint(h.drafts), h.theme.Warning))
	}
	variants := []struct {
		left  string
		right []t.Span
	}{{fmt.Sprintf("Comments · %d", h.total), full}, {"Comments", full}, {"Comments", short}}
	pick := variants[len(variants)-1]
	for _, v := range variants {
		if ansi.StringWidth(v.left)+2+spansWidth(v.right) <= ctx.Width {
			pick = v
			break
		}
	}
	gap := max(1, ctx.Width-ansi.StringWidth(pick.left)-spansWidth(pick.right))
	spans := append([]t.Span{t.ColorSpan(pick.left, h.theme.TextMuted), t.PlainSpan(strings.Repeat(" ", gap))}, pick.right...)
	text := h.Text
	text.Content = ""
	text.Spans = truncateSpans(spans, ctx.Width)
	text.Render(ctx)
}
