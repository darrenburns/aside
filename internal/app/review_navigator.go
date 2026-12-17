package app

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	t "github.com/darrenburns/terma"
)

const (
	reviewListID        = "aside-review-list"
	reviewListScrollID  = "aside-review-list-scroll"
	reviewSplitID       = "aside-review-split"
	walkthroughTabID    = "aside-tab-walkthrough"
	commentsTabID       = "aside-tab-comments"
	hideWalkthroughID   = "aside-hide-walkthrough"
	switchWalkthroughID = "aside-switch-walkthrough"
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
	if !activeFound && a.activeThread != "" {
		// Keep an active thread that belongs to the other tab (for example, a new
		// draft created while reading the Walkthrough tab) as long as it is still
		// present and visible in the diff.
		if thread, ok := a.threadData(a.activeThread); !ok || !a.isThreadVisibleInDiff(thread) {
			a.activeThread = ""
		}
	}
	if len(items) > 0 {
		a.reviewList.SelectIndex(index)
	}
}

// Index the sidebar order once per tree rebuild. A comment sort can compare
// the same paths many times, even when the sidebar has thousands of files.
func (w *workspace) setFileOrder(paths []string) {
	w.paths = paths
	w.fileRanks = make(map[string]int, len(paths))
	for i, path := range paths {
		if _, exists := w.fileRanks[path]; !exists {
			w.fileRanks[path] = i
		}
	}
}

// fileRank orders files as the sidebar lists them; files it does not show
// (filtered out) follow the rest.
func (a *Aside) fileRank(path string) int {
	if rank, ok := a.fileRanks[path]; ok {
		return rank
	}
	return len(a.paths)
}

// walkthroughThreads returns the active walkthrough's steps in narrative order.
func (a *Aside) walkthroughThreads() []ReviewThread {
	w := a.activeWalkthrough()
	if w == nil || a.review == nil {
		return nil
	}
	byID := make(map[string]ReviewThread, len(a.review.Threads))
	for _, thread := range a.review.Threads {
		byID[thread.ID] = thread
	}
	threads := make([]ReviewThread, 0, len(w.Steps))
	for _, step := range w.Steps {
		if thread, ok := byID[step.ThreadID]; ok {
			threads = append(threads, thread)
		}
	}
	return threads
}

// commentThreads returns non-guide review threads (feedback, findings,
// standalone explanations, and walkthrough steps with human replies), ordered
// by file as the sidebar lists them, then by line.
func (a *Aside) commentThreads() []ReviewThread {
	if a.review == nil {
		return nil
	}
	hideResolved := a.hideResolved.Peek()
	threads := make([]ReviewThread, 0, len(a.review.Threads))
	for _, thread := range a.review.Threads {
		if isUntouchedGuideThread(a.review, thread) {
			continue
		}
		if hideResolved && thread.resolvedForDisplay() {
			continue
		}
		threads = append(threads, thread)
	}
	line := func(anchor ReviewAnchor) int {
		if anchor.IsFile() {
			return 0
		}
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

// navigatorThreads returns the active bottom-pane tab's threads in display
// order. [ and ] follow the same order.
func (a *Aside) navigatorThreads() []ReviewThread {
	if a.navTab == navTabWalkthrough && a.walkthroughVisible() {
		return a.walkthroughThreads()
	}
	return a.commentThreads()
}

// selectReviewEntry shows a comment beside its code, opening its file first
// (and clearing a file filter that hides it) when it belongs to another file.
func (a *Aside) selectReviewEntry(thread ReviewThread) {
	if !a.stashComposer(func() { a.selectReviewEntry(thread) }) {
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
// When an active walkthrough has unread steps, ties land on its earliest step.
func (a *Aside) revealUnread(seen int) bool {
	a.recordUnreadSince(a.review, seen)
	candidates := a.navigatorThreads()
	// Also check the other tab if the current tab has no unread threads.
	if a.hasWalkthroughs() {
		other := a.commentThreads()
		if a.navTab == navTabComments && a.walkthroughVisible() {
			other = a.walkthroughThreads()
		}
		candidates = append(append([]ReviewThread(nil), candidates...), other...)
	}
	var newest ReviewThread
	var at time.Time
	found := false
	for _, thread := range candidates {
		// Ties, such as one publish's walkthrough or findings, go to the first in reading order.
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
		return
	}
	if a.hasWalkthroughs() && a.navTab == navTabComments {
		a.setNavTab(navTabWalkthrough)
		if thread, ok := a.reviewList.SelectedItem(); ok {
			a.sidebarVisible.Set(true)
			a.selectReviewEntry(thread)
			t.RequestFocus(reviewListID)
			return
		}
	}
	if len(a.review.Threads) > 0 {
		a.sidebarVisible.Set(true)
		a.notifyInfo("No open comments · press H to show resolved")
		return
	}
	a.notifyInfo("No comments in this review")
}

func (a *Aside) resizeReviewNavigator() {
	if a.editing.Peek() || len(a.review.Threads) == 0 {
		return
	}
	a.sidebarVisible.Set(true)
	a.reviewDividerActive.Set(true)
	a.palette.SetNextFocusIDOnClose(reviewSplitID)
	t.RequestFocus(reviewSplitID)
}

func reviewMessageSummary(body string) string {
	if line := strings.Join(strings.Fields(safeText(markdownSummary(body))), " "); line != "" {
		return ansi.Truncate(line, 160, "…")
	}
	for _, line := range strings.Split(body, "\n") {
		if line = strings.Join(strings.Fields(safeText(line)), " "); line != "" {
			return ansi.Truncate(line, 160, "…")
		}
	}
	return ""
}

func reviewEntrySummary(thread ReviewThread) string {
	if len(thread.Messages) > 0 {
		if summary := reviewMessageSummary(thread.Messages[0].Body); summary != "" {
			return summary
		}
	}
	return "No comment text"
}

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
	case thread.hasDraft():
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

// reviewNavigatorPane wraps the bottom sidebar Dock so h/l and Left/Right
// switch between the Walkthrough and Comments tabs while the list has focus.
type reviewNavigatorPane struct {
	t.Column
	app *Aside
}

func (p reviewNavigatorPane) Build(t.BuildContext) t.Widget { return p }
func (p reviewNavigatorPane) ChildWidgets() []t.Widget      { return p.Children }
func (p reviewNavigatorPane) Keybinds() []t.Keybind {
	if p.app.editing.Get() || !p.app.hasWalkthroughs() {
		return nil
	}
	label := "walkthrough"
	if p.app.navTab == navTabWalkthrough && p.app.walkthroughVisible() {
		label = "comments"
	}
	_, discarding := p.app.activeDiscardThread()
	return []t.Keybind{
		{Key: "h", Name: label, Hidden: discarding, Action: p.app.toggleNavTab},
		{Key: "l", Name: label, Hidden: discarding, Action: p.app.toggleNavTab},
		{Key: "left", Name: label, Hidden: true, Action: p.app.toggleNavTab},
		{Key: "right", Name: label, Hidden: true, Action: p.app.toggleNavTab},
		{Key: "T", Name: label, Hidden: true, Action: p.app.toggleNavTab},
	}
}

// reviewNavList wraps Terma's List so the footer reflects the navigator's
// actual navigation keys rather than duplicating [/] from the root app.
type reviewNavList struct {
	t.List[ReviewThread]
	app *Aside
}

func (l reviewNavList) Keybinds() []t.Keybind {
	binds := l.List.Keybinds()
	if _, discarding := l.app.activeDiscardThread(); discarding {
		return binds
	}
	count := l.State.ItemCount()
	idx := l.State.CursorIndex.Peek()
	if idx < 0 || idx >= count {
		idx = 0
	}
	navLabel := fmt.Sprintf("threads (%d/%d)", idx+1, count)
	if l.app.navTab == navTabWalkthrough && l.app.walkthroughVisible() {
		navLabel = fmt.Sprintf("step %d/%d", idx+1, count)
	}
	for i := range binds {
		switch binds[i].Key {
		case "j", "k":
			if count > 1 {
				binds[i].Name = navLabel
				binds[i].Hidden = false
			}
		case "enter":
			if count > 0 {
				binds[i].Name = "view"
				binds[i].Hidden = false
			}
		}
	}
	// Shadow Aside's [/] so j/k isn't duplicated while this list has focus.
	binds = append(binds,
		t.Keybind{Key: "[", Name: navLabel, Hidden: true, Action: func() { l.app.nextThread(-1) }},
		t.Keybind{Key: "]", Name: navLabel, Hidden: true, Action: func() { l.app.nextThread(1) }},
	)
	return binds
}

func (a *Aside) sidebarInnerWidth() int {
	tw := a.termWidth.Get()
	if tw <= 0 {
		return 30
	}
	ratio := a.split.DividerPosition.Get()
	if ratio <= 0 || ratio >= 1 {
		ratio = .25
	}
	return max(10, int(float64(tw)*ratio)-4)
}

func (a *Aside) buildReviewSidebar(ctx t.BuildContext, theme t.ThemeData, files t.Widget) t.Widget {
	if len(a.review.Threads) == 0 {
		return files
	}
	hasWT := a.hasWalkthroughs()
	showingWalkthrough := hasWT && a.navTab == navTabWalkthrough && a.walkthroughVisible()
	activeWT := a.activeWalkthrough()
	items := a.reviewList.Items.Get()

	// Counts for the Comments tab (excluding untouched walkthrough explanations).
	resolvedCount, commentOpen, commentDrafts, commentUnread := 0, 0, 0, 0
	for _, thread := range a.review.Threads {
		if isUntouchedGuideThread(a.review, thread) {
			continue
		}
		if a.isThreadUnread(thread) {
			commentUnread++
		}
		switch {
		case thread.hasDraft():
			commentDrafts++
		case thread.Status == "resolved":
			resolvedCount++
		default:
			commentOpen++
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

	if showingWalkthrough && activeWT != nil {
		stepByThread := make(map[string]struct {
			index int
			step  WalkthroughStep
		}, len(activeWT.Steps))
		for i, step := range activeWT.Steps {
			stepByThread[step.ThreadID] = struct {
				index int
				step  WalkthroughStep
			}{i, step}
		}
		list.RenderItem = func(thread ReviewThread, cursor, _ bool) t.Widget {
			active := thread.ID == a.activeThread
			bg, fg, muted := t.Color{}, theme.Text, theme.TextMuted
			if active || cursor && focused {
				bg = theme.ActiveCursor.WithAlpha(.25)
				if cursor && focused {
					bg, fg, muted = theme.ActiveCursor, theme.SelectionText, theme.SelectionText
				}
			}
			info := stepByThread[thread.ID]
			done := a.isWalkthroughStepDone(activeWT, thread)
			unreadThread := a.isThreadUnread(thread)
			untouched := isUntouchedGuideThread(a.review, thread)

			mark := "· "
			markColor := muted
			numColor := theme.Primary
			if done {
				mark = "✓ "
				markColor = theme.Success
				numColor = muted
			} else if active {
				mark = "▸ "
				markColor = theme.Primary
			}
			titleColor := fg
			if done && !(cursor && focused) {
				titleColor = muted
			}
			if cursor && focused {
				markColor, numColor, titleColor = theme.SelectionText, theme.SelectionText, theme.SelectionText
			}

			var status string
			var statusColor t.Color
			shimmer := false
			switch {
			case unreadThread:
				status, statusColor = "● new", theme.Accent
			case !untouched:
				switch {
				case thread.hasDraft():
					status, statusColor = "pending", theme.Warning
				case thread.PendingReopen:
					status, statusColor = "reopen", theme.Warning
				case thread.Status == "resolved":
					status, statusColor = "resolved", theme.Success
				case awaitingAgent(thread):
					status, statusColor, shimmer = "awaiting", theme.Info, true
				case thread.Kind == "finding":
					status, statusColor = "finding", theme.Warning
				case thread.Status == "addressed":
					status, statusColor = "addressed", theme.Info
				default:
					status, statusColor = "replied", theme.Info
				}
			case done:
				status, statusColor = "done", theme.Success
			}
			if cursor && focused {
				statusColor = theme.SelectionText
			}

			selectEntry := func(t.MouseEvent) {
				a.selectReviewEntry(thread)
				if !a.editing.Peek() {
					t.RequestFocus(reviewListID)
				}
			}

			titleSpans := []t.Span{
				t.StyledSpan(mark, t.SpanStyle{Foreground: markColor, Bold: active && !done}),
				t.StyledSpan(fmt.Sprintf("%d ", info.index+1), t.SpanStyle{Foreground: numColor, Bold: !done}),
				t.StyledSpan(walkthroughStepLabel(info.step, thread), t.SpanStyle{Foreground: titleColor, Bold: active && !done}),
			}
			topChildren := []t.Widget{
				ellipsisText{Text: t.Text{Spans: titleSpans, Click: selectEntry, Style: t.Style{Width: t.Flex(1)}}},
			}
			if status != "" {
				statusText := t.Text{Content: status, Click: selectEntry, Style: t.Style{ForegroundColor: statusColor}}
				if shimmer && !(cursor && focused) {
					statusText = a.awaitingText(status, statusColor, theme.Text)
					statusText.Click = selectEntry
				}
				topChildren = append(topChildren, t.Spacer{Width: t.Cells(1)}, statusText)
			}

			pathColor := muted
			if thread.Anchor.Path == a.active && !(cursor && focused) {
				pathColor = theme.Text
			}
			pathStr := singleLine(thread.Anchor.Path)
			locChildren := []t.Widget{}
			if thread.Anchor.Snapshot != a.review.Current {
				outdatedColor := theme.Warning
				if cursor && focused {
					outdatedColor = theme.SelectionText
				}
				locChildren = append(locChildren, t.Text{Content: "Outdated · ", Click: selectEntry, Style: t.Style{ForegroundColor: outdatedColor}})
			}
			locChildren = append(locChildren,
				viewerPathText{Text: t.Text{Content: pathStr, Click: selectEntry, Style: t.Style{Width: t.Flex(1), ForegroundColor: pathColor}}, FullPath: pathStr, EllipsisColor: muted},
				t.Spacer{Width: t.Cells(1)},
				t.Text{Content: shortStepAnchorLabel(thread.Anchor), Click: selectEntry, Style: t.Style{ForegroundColor: muted}},
			)

			return reviewEntryItem{
				Column: buildArrivalEntryColumn(
					"review-entry-"+thread.ID,
					t.EdgeInsets{Left: 1, Right: 1},
					[]t.Widget{
						t.Row{Click: selectEntry, Style: t.Style{Width: t.Flex(1)}, Children: topChildren},
						t.Row{Click: selectEntry, Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsets{Left: 2}}, Children: locChildren},
					},
					theme, bg, cursor && focused, a.arrivalFor(thread.ID), selectEntry,
				),
				app:    a,
				thread: thread,
			}
		}
	} else {
		// Comments are grouped by file: the first comment of each file carries a
		// header naming it, emphasised for the file on screen, with a blank row
		// separating each file section.
		firstOfFile, lastBeforeNextFile, perFile := map[string]bool{}, map[string]bool{}, map[string]int{}
		for i, thread := range items {
			if perFile[thread.Anchor.Path] == 0 {
				firstOfFile[thread.ID] = true
			}
			perFile[thread.Anchor.Path]++
			if i+1 < len(items) && items[i+1].Anchor.Path != thread.Anchor.Path {
				lastBeforeNextFile[thread.ID] = true
			}
		}
		// Entries lead with the comment summary and status dot, with the latest
		// reply (or quiet line/kind metadata for single-message threads) beneath.
		list.RenderItem = func(thread ReviewThread, cursor, _ bool) t.Widget {
			active := thread.ID == a.activeThread
			selected := cursor && focused
			bg, fg, muted := t.Color{}, theme.Text, theme.TextMuted
			if active || selected {
				bg = theme.ActiveCursor.WithAlpha(.25)
				if selected {
					bg, fg, muted = theme.ActiveCursor, theme.SelectionText, theme.SelectionText
				}
			}
			unreadThread := a.isThreadUnread(thread)
			status, statusColor := reviewEntryStatus(thread, theme)
			if unreadThread {
				status, statusColor = "new", theme.Accent
			}
			resolved := status == "resolved"
			dot, dotColor := "● ", statusColor
			if resolved {
				dot, dotColor = "○ ", muted
			}
			titleColor := fg
			if resolved && !selected {
				titleColor = muted
			}
			if selected {
				dotColor, statusColor = theme.SelectionText, theme.SelectionText
			}

			selectEntry := func(t.MouseEvent) {
				a.selectReviewEntry(thread)
				if !a.editing.Peek() {
					t.RequestFocus(reviewListID)
				}
			}

			titleSpans := []t.Span{t.ColorSpan(dot, dotColor)}
			if stepIdx, _, _, _, ok := a.activeWalkthroughStepInfo(thread.ID); ok {
				stepColor := theme.Primary
				if selected {
					stepColor = theme.SelectionText
				}
				titleSpans = append(titleSpans, t.ColorSpan(fmt.Sprintf("#%d ", stepIdx+1), stepColor))
			}
			titleSpans = append(titleSpans, t.ColorSpan(reviewEntrySummary(thread), titleColor))

			topChildren := []t.Widget{
				ellipsisText{Text: t.Text{Spans: titleSpans, Click: selectEntry, Style: t.Style{Width: t.Flex(1)}}},
			}
			sidebarW := a.sidebarInnerWidth()
			if status != "" && status != "open" && sidebarW-6-ansi.StringWidth(status) >= 5 {
				statusText := t.Text{Content: status, Click: selectEntry, Style: t.Style{ForegroundColor: statusColor}}
				if status == "awaiting" && !selected {
					statusText = a.awaitingText(status, statusColor, theme.Text)
					statusText.Click = selectEntry
				}
				topChildren = append(topChildren, t.Spacer{Width: t.Cells(1)}, statusText)
			}

			outdated := thread.Anchor.Snapshot != a.review.Current
			outdatedColor := theme.Warning
			if selected {
				outdatedColor = theme.SelectionText
			}

			var subChildren []t.Widget
			var lastMsg ReviewMessage
			replySummary := ""
			if len(thread.Messages) > 1 {
				lastMsg = thread.Messages[len(thread.Messages)-1]
				replySummary = reviewMessageSummary(lastMsg.Body)
			}
			if replySummary != "" {
				replySpans := []t.Span{t.ColorSpan("↳ ", muted)}
				if author := singleLine(safeText(lastMsg.Author)); author != "" {
					author = ansi.Truncate(author, 14, "…")
					authorColor := messageAuthorColor(theme, lastMsg.Author)
					if resolved {
						authorColor = muted
					}
					if selected {
						authorColor = theme.SelectionText
					}
					replySpans = append(replySpans, t.ColorSpan(author+": ", authorColor))
				}
				replySpans = append(replySpans, t.ColorSpan(replySummary, muted))
				pinOutdated := outdated && sidebarW >= 22
				if outdated && !pinOutdated {
					replySpans = append(replySpans, t.ColorSpan(" · ", muted), t.ColorSpan("outdated", outdatedColor))
				}
				subChildren = append(subChildren, ellipsisText{Text: t.Text{Spans: replySpans, Click: selectEntry, Style: t.Style{Width: t.Flex(1)}}})
				if pinOutdated {
					subChildren = append(subChildren,
						t.Spacer{Width: t.Cells(1)},
						t.Text{Content: "outdated", Click: selectEntry, Style: t.Style{ForegroundColor: outdatedColor}},
					)
				}
			} else {
				metaSpans := []t.Span{t.ColorSpan(shortStepAnchorLabel(thread.Anchor), muted)}
				if outdated {
					metaSpans = append(metaSpans, t.ColorSpan(" · ", muted), t.ColorSpan("outdated", outdatedColor))
				} else if thread.Kind == "finding" || thread.Kind == "explanation" {
					metaSpans = append(metaSpans, t.ColorSpan(" · "+thread.Kind, muted))
				}
				subChildren = append(subChildren, ellipsisText{Text: t.Text{Spans: metaSpans, Click: selectEntry, Style: t.Style{Width: t.Flex(1)}}})
			}

			entry := reviewEntryItem{
				Column: buildArrivalEntryColumn(
					"review-entry-"+thread.ID,
					t.EdgeInsets{Left: 2, Right: 1},
					[]t.Widget{
						t.Row{Click: selectEntry, Style: t.Style{Width: t.Flex(1)}, Children: topChildren},
						t.Row{Click: selectEntry, Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsets{Left: 2}}, Children: subChildren},
					},
					theme, bg, selected, a.arrivalFor(thread.ID), selectEntry,
				),
				app:    a,
				thread: thread,
			}
			var children []t.Widget
			if firstOfFile[thread.ID] {
				path := singleLine(thread.Anchor.Path)
				activeFile := thread.Anchor.Path == a.active
				fileColor := theme.TextMuted
				headerPad := t.EdgeInsets{Left: 1, Right: 1}
				headerChildren := make([]t.Widget, 0, 4)
				if activeFile {
					fileColor = theme.Text
					headerPad = t.EdgeInsets{Left: 0, Right: 1}
					headerChildren = append(headerChildren, t.Text{Content: "▎", Click: selectEntry, Style: t.Style{ForegroundColor: theme.Primary}})
				}
				headerChildren = append(headerChildren,
					viewerPathText{Text: t.Text{Content: path, Click: selectEntry, Style: t.Style{Width: t.Flex(1), Bold: true, ForegroundColor: fileColor}}, FullPath: path, EllipsisColor: theme.TextMuted},
					t.Spacer{Width: t.Cells(1)},
					t.Text{Content: fmt.Sprint(perFile[thread.Anchor.Path]), Click: selectEntry, Style: t.Style{ForegroundColor: theme.TextMuted}},
				)
				header := t.Row{Click: selectEntry, Style: t.Style{Width: t.Flex(1), Padding: headerPad}, Children: headerChildren}
				children = append(children, header)
			}
			children = append(children, entry)
			if lastBeforeNextFile[thread.ID] {
				children = append(children, t.Spacer{Height: t.Cells(1)})
			}
			if len(children) == 1 {
				return entry
			}
			return t.Column{Style: t.Style{Width: t.Flex(1)}, Children: children}
		}
	}

	var navTop []t.Widget
	if hasWT {
		navTop = append(navTop, a.buildNavigatorTabBar(theme, showingWalkthrough, activeWT, commentUnread, commentOpen, commentDrafts))
		if showingWalkthrough && activeWT != nil {
			navTop = append(navTop, a.buildWalkthroughSubHeader(theme, activeWT))
		} else if resolvedCount > 0 {
			navTop = append(navTop, a.buildResolvedToggleRow(theme, resolvedCount))
		}
	} else {
		open, unread, drafts := 0, 0, 0
		for _, thread := range items {
			if a.isThreadUnread(thread) {
				unread++
			}
			if thread.hasDraft() {
				drafts++
			} else if thread.Status != "resolved" {
				open++
			}
		}
		header := t.Row{Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0)}, Children: []t.Widget{
			navigatorHeader{Text: t.Text{Content: "Comments", Style: t.Style{Width: t.Flex(1), Height: t.Cells(1)}}, total: len(items), unread: unread, open: open, drafts: drafts, theme: theme},
		}}
		navTop = append(navTop, header)
		if resolvedCount > 0 {
			navTop = append(navTop, a.buildResolvedToggleRow(theme, resolvedCount))
		}
	}

	focusedID := a.focusedWidgetID(ctx)
	navThumb := scrollbarThumbColor(theme, focusedID == reviewListID || focusedID == reviewListScrollID)
	var body t.Widget = t.Scrollable{ID: reviewListScrollID, State: a.reviewListScroll, ScrollbarThumbColor: navThumb, ScrollbarTrackColor: t.RGBA(0, 0, 0, 0), Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)}, Child: reviewNavList{List: list, app: a}}
	if len(items) == 0 {
		emptyMsg := "No open comments · press H to show resolved"
		if hasWT && !showingWalkthrough && resolvedCount == 0 {
			emptyMsg = "No comments yet · select code and press c, or reply (e) on a walkthrough step"
		}
		body = t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Flex(1), Padding: t.EdgeInsetsXY(1, 1)}, Children: []t.Widget{
			t.Text{Content: emptyMsg, Wrap: t.WrapSoft, Style: t.Style{Width: t.Flex(1), ForegroundColor: theme.TextMuted}},
		}}
	}
	dock := t.Dock{Top: navTop, Body: body, Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)}}
	navigator := reviewNavigatorPane{
		Column: t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)}, Children: []t.Widget{dock}},
		app:    a,
	}
	return t.SplitPane{
		ID: reviewSplitID, DisableFocus: !a.reviewDividerActive.Get(), State: a.reviewSplit, Orientation: t.SplitVertical, MinPaneSize: 5, DividerSize: 1,
		DividerForeground: theme.Border, DividerFocusForeground: theme.Primary,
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

func (a *Aside) buildResolvedToggleRow(theme t.ThemeData, resolvedCount int) t.Widget {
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
	return t.Row{ID: "aside-toggle-resolved", Click: toggle, Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0)}, Children: []t.Widget{
		ellipsisText{Text: t.Text{Spans: toggleSpans, Click: toggle, Style: t.Style{Width: t.Flex(1)}}},
	}}
}

func (a *Aside) buildNavigatorTabBar(theme t.ThemeData, showingWalkthrough bool, activeWT *ReviewWalkthrough, commentUnread, commentOpen, commentDrafts int) t.Widget {
	done, total := a.walkthroughProgress(activeWT)
	wtUnread := a.walkthroughUnreadCount(activeWT)
	w := a.sidebarInnerWidth()

	wtLabel, cmLabel, spacing := "Walkthrough", "Comments", 2
	switch {
	case w < 17:
		wtLabel, cmLabel, spacing = "G", "C", 1
	case w < 24:
		wtLabel, cmLabel = "Guide", "Cmts"
	case w < 31:
		wtLabel, cmLabel = "Guide", "Comments"
	}

	wtSpans := []t.Span{}
	wtStyle := t.Style{Pointer: t.PointerPointer}
	if showingWalkthrough {
		wtSpans = append(wtSpans, t.StyledSpan(wtLabel, t.SpanStyle{Foreground: theme.Primary, Bold: true}))
		if total > 0 {
			countColor := theme.TextMuted
			if done == total {
				countColor = theme.Success
			}
			wtSpans = append(wtSpans, t.ColorSpan(fmt.Sprintf(" %d/%d", done, total), countColor))
		}
		if wtUnread > 0 && w >= 17 {
			wtSpans = append(wtSpans, t.ColorSpan(" ●", theme.Accent))
		}
	} else {
		wtSpans = append(wtSpans, t.ColorSpan(wtLabel, theme.TextMuted))
		if a.walkthroughHidden {
			if w >= 24 {
				wtSpans = append(wtSpans, t.ColorSpan(" (off)", theme.TextDisabled))
			}
		} else if total > 0 {
			wtSpans = append(wtSpans, t.ColorSpan(fmt.Sprintf(" %d/%d", done, total), theme.TextMuted))
		}
		if wtUnread > 0 && !a.walkthroughHidden && w >= 17 {
			wtSpans = append(wtSpans, t.ColorSpan(" ●", theme.Accent))
		}
	}

	cmSpans := []t.Span{}
	cmStyle := t.Style{Pointer: t.PointerPointer}
	cmCount := commentOpen + commentDrafts
	cmCountColor := theme.TextMuted
	cmCountText := ""
	switch {
	case commentUnread > 0:
		cmCountText = fmt.Sprintf(" ●%d", commentUnread)
		if w < 17 {
			cmCountText = fmt.Sprintf(" %d", commentUnread)
		}
		cmCountColor = theme.Accent
	case commentDrafts > 0 && commentOpen == 0:
		cmCountText = fmt.Sprintf(" %d", commentDrafts)
		cmCountColor = theme.Warning
	case cmCount > 0:
		cmCountText = fmt.Sprintf(" %d", cmCount)
		cmCountColor = theme.Info
		if commentDrafts > 0 {
			cmCountColor = theme.Warning
		}
	}
	if !showingWalkthrough {
		cmSpans = append(cmSpans, t.StyledSpan(cmLabel, t.SpanStyle{Foreground: theme.Primary, Bold: true}))
	} else {
		cmSpans = append(cmSpans, t.ColorSpan(cmLabel, theme.TextMuted))
	}
	if cmCountText != "" {
		cmSpans = append(cmSpans, t.ColorSpan(cmCountText, cmCountColor))
	}

	wtClick := func(t.MouseEvent) { a.setNavTab(navTabWalkthrough) }
	cmClick := func(t.MouseEvent) { a.setNavTab(navTabComments) }

	if a.navTabUnderline == nil {
		a.navTabUnderline = a.newNavTabUnderline()
	}
	a.navTabUnderline.Color = theme.Primary
	a.navTabUnderline.Track = theme.Border

	activeIdx := 1
	if showingWalkthrough {
		activeIdx = 0
	}
	return a.navTabUnderline.Wrap(t.Row{
		ID:      "aside-nav-tabs",
		Spacing: spacing,
		Style:   t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0)},
		Children: []t.Widget{
			t.Text{ID: walkthroughTabID, Spans: wtSpans, Click: wtClick, Style: wtStyle},
			t.Text{ID: commentsTabID, Spans: cmSpans, Click: cmClick, Style: cmStyle},
		},
	}, activeIdx)
}

// shortStepAnchorLabel formats an anchor concisely for narrow sidebar rows
// (e.g. "L18–26" for new or two-sided hunks, "old L4" for deletions, "file" for whole-file comments).
func shortStepAnchorLabel(a ReviewAnchor) string {
	if a.IsFile() {
		return "file"
	}
	formatRange := func(start, end int) string {
		if start == end {
			return fmt.Sprintf("L%d", start)
		}
		return fmt.Sprintf("L%d–%d", start, end)
	}
	switch a.Side {
	case "both":
		return formatRange(a.New.Start, a.New.End)
	case "old":
		return "old " + formatRange(a.Start, a.End)
	default:
		return formatRange(a.Start, a.End)
	}
}

func (a *Aside) buildWalkthroughSubHeader(theme t.ThemeData, activeWT *ReviewWalkthrough) t.Widget {
	multi := len(a.review.Walkthroughs) > 1
	title := walkthroughDisplayTitle(a.review, *activeWT)
	var titleSpans []t.Span
	if multi {
		titleSpans = append(titleSpans, t.ColorSpan("▾ ", theme.Primary))
	}
	if activeWT.Snapshot != a.review.Current {
		titleSpans = append(titleSpans, t.ColorSpan("Outdated · ", theme.Warning))
	}
	titleSpans = append(titleSpans, t.ColorSpan(title, theme.TextMuted))
	if multi {
		idx := 0
		for i := range a.review.Walkthroughs {
			if a.review.Walkthroughs[i].ID == activeWT.ID {
				idx = i + 1
				break
			}
		}
		titleSpans = append(titleSpans, t.ColorSpan(fmt.Sprintf(" (%d/%d)", idx, len(a.review.Walkthroughs)), theme.TextDisabled))
	}
	titleText := ellipsisText{Text: t.Text{ID: switchWalkthroughID, Spans: titleSpans, Style: t.Style{Width: t.Flex(1)}}}
	if multi {
		titleText.Click = func(t.MouseEvent) { a.openWalkthroughPicker() }
		titleText.Style.Pointer = t.PointerPointer
	}
	hideBtn := t.Text{
		ID:      hideWalkthroughID,
		Content: "Hide",
		Click:   func(t.MouseEvent) { a.hideWalkthrough() },
		Style:   t.Style{ForegroundColor: theme.TextMuted, Pointer: t.PointerPointer},
	}
	return t.Row{
		Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0)},
		Children: []t.Widget{
			titleText,
			t.Spacer{Width: t.Cells(1)},
			hideBtn,
		},
	}
}

// ellipsisText draws one line of spans, ending in "…" when it would overflow.
type ellipsisText struct {
	t.Text
	suffix []t.Span
}

func (e ellipsisText) Build(t.BuildContext) t.Widget { return e }
func (e ellipsisText) Render(ctx *t.RenderContext) {
	text := e.Text
	text.Content = ""
	text.Spans = truncateSpans(e.Spans, ctx.Width-spansWidth(e.suffix))
	if len(e.suffix) > 0 {
		text.Spans = slices.Concat(text.Spans, e.suffix)
	}
	text.Render(ctx)
}

func truncateSpans(spans []t.Span, width int) []t.Span {
	if width <= 0 {
		return nil
	}
	if spansWidth(spans) <= width {
		return spans
	}
	if width == 1 {
		if len(spans) == 0 {
			return nil
		}
		s := spans[0]
		s.Text = "…"
		return []t.Span{s}
	}
	budget := width - 1
	var out []t.Span
	used := 0
	for _, span := range spans {
		w := ansi.StringWidth(span.Text)
		if used+w <= budget {
			out = append(out, span)
			used += w
			continue
		}
		if rem := budget - used; rem > 0 {
			span.Text = ansi.Truncate(span.Text, rem, "")
			out = append(out, span)
		}
		break
	}
	for len(out) > 0 {
		trimmed := strings.TrimRight(out[len(out)-1].Text, " ·")
		if trimmed != "" {
			out[len(out)-1].Text = trimmed
			break
		}
		out = out[:len(out)-1]
	}
	if len(out) > 0 {
		out[len(out)-1].Text += "…"
		return out
	}
	if len(spans) == 0 {
		return nil
	}
	s := spans[0]
	s.Text = "…"
	return []t.Span{s}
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
