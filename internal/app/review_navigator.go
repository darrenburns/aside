package app

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	t "github.com/darrenburns/terma"
)

const (
	reviewListID       = "aside-review-list"
	reviewListScrollID = "aside-review-list-scroll"
	reviewSplitID      = "aside-review-split"
)

// The navigator lists every comment in the review, not only the current
// file's. Refresh it in handlers, preserving identity rather than row position
// when another client adds, removes, or replaces comments.
func (a *Aside) syncReviewNavigator() {
	previous, hadPrevious := a.reviewList.SelectedItem()
	items := a.navigatorThreads()
	a.reviewList.SetItems(items)
	index, activeFound := 0, false
	for i, thread := range items {
		if hadPrevious && thread.ID == previous.ID {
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

// fileRank orders files as the sidebar lists them; files it does not show
// (filtered out) follow the rest.
func (a *Aside) fileRank(path string) int {
	for i, p := range a.paths {
		if p == path {
			return i
		}
	}
	return len(a.paths)
}

// navigatorThreads orders every thread by file, as the sidebar lists files,
// then by position within the file. [ and ] follow the same order.
func (a *Aside) navigatorThreads() []ReviewThread {
	hideResolved := a.hideResolved.Peek()
	threads := make([]ReviewThread, 0, len(a.review.Threads))
	for _, thread := range a.review.Threads {
		if hideResolved && thread.Submitted && thread.Status == "resolved" {
			continue
		}
		threads = append(threads, thread)
	}
	line := func(anchor ReviewAnchor) int {
		old, new := anchor.Ranges()
		if new.valid() {
			return new.Start
		}
		return old.Start
	}
	sort.SliceStable(threads, func(i, j int) bool {
		x, y := threads[i].Anchor, threads[j].Anchor
		if rx, ry := a.fileRank(x.Path), a.fileRank(y.Path); rx != ry {
			return rx < ry
		}
		if x.Path != y.Path {
			return x.Path < y.Path
		}
		return line(x) < line(y)
	})
	return threads
}

// selectReviewEntry shows a comment beside its code, opening its file first
// (and clearing a file filter that hides it) when it belongs to another file.
func (a *Aside) selectReviewEntry(thread ReviewThread) {
	if !a.stashComposer() {
		return
	}
	if thread.Anchor.Path != a.active {
		if _, visible := a.treePaths[thread.Anchor.Path]; !visible {
			a.filter.SetText("")
			a.rebuildFiles()
		}
		a.selectFile(thread.Anchor.Path)
	}
	a.focusComment(thread.ID)
}

// revealUnread opens the newest comment an agent wrote after the seen revision,
// so arriving in a worktree lands on what's waiting rather than its first file.
func (a *Aside) revealUnread(seen int) bool {
	a.recordUnreadSince(a.review, seen)
	var newest ReviewThread
	var at time.Time
	found := false
	for _, thread := range a.navigatorThreads() {
		// Ties, such as one publish's findings, go to the first in reading order.
		if when, ok := unreadAt(a.review, thread, seen); ok && (!found || when.After(at)) {
			newest, at, found = thread, when, true
		}
	}
	if found {
		a.selectReviewEntry(newest)
	}
	return found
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
		a.status.Set("No comments in this review")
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
		if line := strings.Join(strings.Fields(safeText(markdownSummary(thread.Messages[0].Body))), " "); line != "" {
			return ansi.Truncate(line, 160, "…")
		}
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
		return "pending", theme.Warning
	case thread.PendingReopen:
		return "reopen", theme.Warning
	case thread.Status == "resolved":
		return "resolved", theme.Success
	case awaitingAgent(thread):
		return "awaiting", theme.Info
	}
	return thread.Status, theme.Info
}

func (a *Aside) buildReviewSidebar(ctx t.BuildContext, theme t.ThemeData, files t.Widget) t.Widget {
	if len(a.review.Threads) == 0 {
		return files
	}
	items := a.reviewList.Items.Get()
	resolvedCount := 0
	for _, thread := range a.review.Threads {
		if thread.Submitted && thread.Status == "resolved" {
			resolvedCount++
		}
	}
	open, unread := 0, 0
	for _, thread := range items {
		if a.isThreadUnread(thread) {
			unread++
		}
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
	// Comments are grouped by file: the first comment of each file carries a
	// header naming it, emphasised for the file on screen.
	firstOfFile, perFile := map[string]bool{}, map[string]int{}
	for _, thread := range items {
		if perFile[thread.Anchor.Path] == 0 {
			firstOfFile[thread.ID] = true
		}
		perFile[thread.Anchor.Path]++
	}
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
		unreadThread := a.isThreadUnread(thread)
		status, statusColor := reviewEntryStatus(thread, theme)
		if unreadThread {
			status, statusColor = "● new", theme.Accent
		}
		if cursor && focused {
			statusColor = theme.SelectionText
		}
		statusText := t.Text{Content: status, Style: t.Style{ForegroundColor: statusColor}}
		if !unreadThread && awaitingAgent(thread) && !(cursor && focused) {
			statusText = a.awaitingText(status, statusColor, theme.Text)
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
		statusText.Click = selectEntry
		entry := reviewEntryItem{
			Column: t.Column{
				ID: "review-entry-" + thread.ID, Click: selectEntry,
				Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsets{Left: 2, Right: 1}, BackgroundColor: bg},
				Children: []t.Widget{
					t.Row{Click: selectEntry, Style: t.Style{Width: t.Flex(1)}, Children: []t.Widget{
						ellipsisText{Text: t.Text{Spans: []t.Span{t.ColorSpan(reviewEntryRange(thread.Anchor), label)}, Click: selectEntry, Style: t.Style{Width: t.Flex(1)}}},
						t.Spacer{Width: t.Cells(1)},
						statusText,
					}},
					ellipsisText{Text: t.Text{Spans: detail, Click: selectEntry, Style: t.Style{Width: t.Flex(1)}}},
				},
			},
			app:    a,
			thread: thread,
		}
		if !firstOfFile[thread.ID] {
			return entry
		}
		path := singleLine(thread.Anchor.Path)
		fileColor := theme.TextMuted
		if thread.Anchor.Path == a.active {
			fileColor = theme.Text
		}
		header := t.Row{Click: selectEntry, Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsets{Left: 1, Right: 1}}, Children: []t.Widget{
			viewerPathText{Text: t.Text{Content: path, Click: selectEntry, Style: t.Style{Width: t.Flex(1), Bold: true, ForegroundColor: fileColor}}, FullPath: path, EllipsisColor: theme.TextMuted},
			t.Spacer{Width: t.Cells(1)},
			t.Text{Content: fmt.Sprint(perFile[thread.Anchor.Path]), Style: t.Style{ForegroundColor: theme.TextMuted}},
		}}
		return t.Column{Style: t.Style{Width: t.Flex(1)}, Children: []t.Widget{header, entry}}
	}
	drafts := 0
	for _, thread := range items {
		if !thread.Submitted {
			drafts++
		}
	}
	header := t.Row{Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0)}, Children: []t.Widget{
		navigatorHeader{Text: t.Text{Content: "Comments", Style: t.Style{Width: t.Flex(1), Height: t.Cells(1)}}, total: len(items), unread: unread, open: open, drafts: drafts, theme: theme},
	}}
	navTop := []t.Widget{header}
	if resolvedCount > 0 {
		toggle := func(t.MouseEvent) { a.toggleHideResolved() }
		var toggleSpans []t.Span
		if a.hideResolved.Get() {
			toggleSpans = []t.Span{
				t.ColorSpan(fmt.Sprintf("▸ %d hidden · ", resolvedCount), theme.TextMuted),
				t.ColorSpan("Show (H)", theme.Primary),
			}
		} else {
			toggleSpans = []t.Span{
				t.ColorSpan(fmt.Sprintf("▾ %d resolved · ", resolvedCount), theme.TextMuted),
				t.ColorSpan("Hide (H)", theme.TextMuted),
			}
		}
		navTop = append(navTop, t.Row{ID: "aside-toggle-resolved", Click: toggle, Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0)}, Children: []t.Widget{
			ellipsisText{Text: t.Text{Spans: toggleSpans, Click: toggle, Style: t.Style{Width: t.Flex(1)}}},
		}})
	}
	var body t.Widget = t.Scrollable{ID: reviewListScrollID, State: a.reviewListScroll, Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)}, Child: list}
	if len(items) == 0 {
		body = t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Flex(1), Padding: t.EdgeInsetsXY(1, 1)}, Children: []t.Widget{
			t.Text{Content: "No open comments · press H to show resolved", Wrap: t.WrapSoft, Style: t.Style{Width: t.Flex(1), ForegroundColor: theme.TextMuted}},
		}}
	}
	navigator := t.Dock{Top: navTop, Body: body}
	return t.SplitPane{
		ID: reviewSplitID, DisableFocus: !a.reviewDividerActive.Get(), State: a.reviewSplit, Orientation: t.SplitVertical, MinPaneSize: 5, DividerSize: 1,
		DividerForeground: theme.Border, DividerFocusForeground: theme.Primary, DividerBackground: theme.Background,
		First: files, Second: navigator, Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)},
		MouseUp:     func(t.MouseEvent) { a.persistUIPrefs() },
		OnExitFocus: func() { a.reviewDividerActive.Set(false); a.persistUIPrefs(); t.RequestFocus(reviewListID) },
	}
}

type reviewEntryItem struct {
	t.Column
	app    *Aside
	thread ReviewThread
}

func (r reviewEntryItem) Build(t.BuildContext) t.Widget { return r }
func (r reviewEntryItem) ChildWidgets() []t.Widget      { return r.Children }
func (r reviewEntryItem) Jump() {
	for i, item := range r.app.reviewList.GetItems() {
		if item.ID == r.thread.ID {
			r.app.reviewList.SelectIndex(i)
			break
		}
	}
	r.app.selectReviewEntry(r.thread)
	if !r.app.editing.Peek() {
		t.RequestFocus(reviewListID)
	}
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
	total, unread, open, drafts int
	theme                       t.ThemeData
}

func (h navigatorHeader) Build(t.BuildContext) t.Widget { return h }
func (h navigatorHeader) Render(ctx *t.RenderContext) {
	// Drafts are not open yet: they reach the agent only when submitted.
	var full, short []t.Span
	appendStat := func(f, s string, color t.Color) {
		if len(full) > 0 {
			full, short = append(full, t.PlainSpan(" ")), append(short, t.PlainSpan(" "))
		}
		full = append(full, t.ColorSpan(f, color))
		short = append(short, t.ColorSpan(s, color))
	}
	if h.unread > 0 {
		appendStat(fmt.Sprintf("%d new", h.unread), fmt.Sprintf("●%d", h.unread), h.theme.Accent)
	}
	if h.open > 0 || (h.drafts == 0 && h.unread == 0) {
		appendStat(fmt.Sprintf("%d open", h.open), fmt.Sprint(h.open), h.theme.Info)
	}
	if h.drafts > 0 {
		appendStat(fmt.Sprintf("%d pending", h.drafts), fmt.Sprint(h.drafts), h.theme.Warning)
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
