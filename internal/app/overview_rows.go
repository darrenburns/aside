package app

import (
	"fmt"
	"sort"
	"strings"
	"time"

	t "github.com/darrenburns/terma"
)

// Every focus stop in the overview card except the first button, which takes
// viewerScrollID, has an ID with this prefix.
const overviewFocusPrefix = "aside-overview-"

type overviewRowKind int

const (
	overviewThreadRow overviewRowKind = iota
	overviewWalkthroughRow
	overviewFileRow
	overviewDirRow
	overviewWorktreeRow
	overviewMoreWalkthroughRow // Opens the Walkthrough tab in the navigator.
	overviewMoreCommentsRow    // Opens the comment navigator.
	overviewMoreFilesRow       // Moves to the sidebar file tree.
	overviewShowResolvedRow    // Shows resolved comments again.
)

// overviewRow is one actionable row of the overview card: a comment, a
// walkthrough step, a file, a subdirectory, another review, or a trailing
// "… and N more" row.
type overviewRow struct {
	kind      overviewRowKind
	thread    ReviewThread
	stepIndex int
	step      WalkthroughStep
	stepDone  bool
	stripDir  string // Directory prefix left out of a thread row's path.
	path      string
	name      string
	file      *DiffFile
	dir       DiffTreeNodeData
	comments  fileCommentCount // Open, draft, resolved, and unread comments on a file or directory.
	maxChurn  int              // Largest churn among sibling rows, for the proportional bar.
	worktree  worktreeEntry
	label     string
}

// overviewLists holds the state of the card's row lists. Their rows derive from
// review, file, and worktree state, so bump() refreshes them in handlers.
type overviewLists struct {
	walkthrough, attention, files, members, elsewhere, contents, comments *t.ListState[overviewRow]
}

func newOverviewLists() overviewLists {
	return overviewLists{
		walkthrough: t.NewListState[overviewRow](nil),
		attention:   t.NewListState[overviewRow](nil),
		files:       t.NewListState[overviewRow](nil),
		members:     t.NewListState[overviewRow](nil),
		elsewhere:   t.NewListState[overviewRow](nil),
		contents:    t.NewListState[overviewRow](nil),
		comments:    t.NewListState[overviewRow](nil),
	}
}

func (a *Aside) syncOverviewLists() {
	if a.overview.attention == nil || a.workspace == nil || a.review == nil {
		return
	}
	var walkthrough, attention, files, members, elsewhere, contents, comments []overviewRow
	if a.showingOverview() && !a.standby() {
		if a.activeDir != "" {
			contents = a.dirContentRows(a.activeDir)
			comments = a.dirCommentRows(a.activeDir)
		} else {
			walkthrough = a.walkthroughOverviewRows()
			attention = a.attentionRows()
			files = a.notableFileRows()
			if a.inReviewSet() {
				for _, e := range a.setEntries() {
					members = append(members, overviewRow{kind: overviewWorktreeRow, worktree: e})
				}
			}
			elsewhere = a.elsewhereRows(len(a.paths) == 0)
		}
	}
	setOverviewRows(a.overview.walkthrough, walkthrough)
	setOverviewRows(a.overview.attention, attention)
	setOverviewRows(a.overview.files, files)
	setOverviewRows(a.overview.members, members)
	setOverviewRows(a.overview.elsewhere, elsewhere)
	setOverviewRows(a.overview.contents, contents)
	setOverviewRows(a.overview.comments, comments)
}

func (a *Aside) walkthroughOverviewRows() []overviewRow {
	w := a.activeWalkthrough()
	if w == nil || a.walkthroughHidden {
		return nil
	}
	byID := make(map[string]ReviewThread, len(a.review.Threads))
	for _, thread := range a.review.Threads {
		byID[thread.ID] = thread
	}
	rows := make([]overviewRow, 0, min(len(w.Steps), overviewMaxWalkthroughItems)+1)
	total := 0
	for i, step := range w.Steps {
		thread, ok := byID[step.ThreadID]
		if !ok {
			continue
		}
		total++
		if len(rows) < overviewMaxWalkthroughItems {
			rows = append(rows, overviewRow{
				kind:      overviewWalkthroughRow,
				thread:    thread,
				stepIndex: i,
				step:      step,
				stepDone:  a.isWalkthroughStepDone(w, thread),
			})
		}
	}
	if remaining := total - len(rows); remaining > 0 {
		rows = append(rows, overviewRow{kind: overviewMoreWalkthroughRow, label: fmt.Sprintf("… and %d more (press o for walkthrough)", remaining)})
	}
	return rows
}

func setOverviewRows(state *t.ListState[overviewRow], rows []overviewRow) {
	if len(rows) == 0 && state.ItemCount() == 0 {
		return
	}
	state.SetItems(rows)
}

// attentionRows surfaces unread agent threads, pending drafts, and open
// conversations that need the reviewer's attention.
func (a *Aside) attentionRows() []overviewRow {
	type rankedThread struct {
		thread ReviewThread
		rank   int
	}
	candidates := make([]rankedThread, 0, len(a.review.Threads))
	for _, thread := range a.review.Threads {
		if isUntouchedGuideThread(a.review, thread) {
			continue
		}
		if thread.resolvedForDisplay() {
			continue
		}
		rank := 2
		switch {
		case a.isThreadUnread(thread):
			rank = 0
		case thread.hasDraft() || thread.PendingReopen:
			rank = 1
		}
		candidates = append(candidates, rankedThread{thread: thread, rank: rank})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].rank != candidates[j].rank {
			return candidates[i].rank < candidates[j].rank
		}
		return a.fileRank(candidates[i].thread.Anchor.Path) < a.fileRank(candidates[j].thread.Anchor.Path)
	})
	shown := min(len(candidates), overviewMaxAttentionItems)
	rows := make([]overviewRow, 0, shown+1)
	for _, c := range candidates[:shown] {
		rows = append(rows, overviewRow{kind: overviewThreadRow, thread: c.thread})
	}
	if remaining := len(candidates) - shown; remaining > 0 {
		rows = append(rows, overviewRow{kind: overviewMoreCommentsRow, label: fmt.Sprintf("… and %d more (press o for comments)", remaining)})
	}
	return rows
}

// notableFileRows lists the files with the most comments, then the most churn.
// A trailing "more" row means some files were left out.
func (a *Aside) notableFileRows() []overviewRow {
	commentCounts := a.fileCommentCounts()
	type fileEntry struct {
		row   overviewRow
		churn int
		order int
	}
	entries := make([]fileEntry, 0, len(a.paths))
	maxChurn := 0
	for i, p := range a.paths {
		f := a.files[p]
		if f == nil {
			continue
		}
		churn := f.Additions + f.Deletions
		maxChurn = max(maxChurn, churn)
		entries = append(entries, fileEntry{
			row:   overviewRow{kind: overviewFileRow, path: p, name: p, file: f, comments: commentCounts[p]},
			churn: churn,
			order: i,
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		ci, cj := entries[i].row.comments.open+entries[i].row.comments.draft, entries[j].row.comments.open+entries[j].row.comments.draft
		if ci != cj {
			return ci > cj
		}
		if entries[i].churn != entries[j].churn {
			return entries[i].churn > entries[j].churn
		}
		return entries[i].order < entries[j].order
	})
	shown := min(len(entries), overviewMaxNotableFiles)
	rows := make([]overviewRow, 0, shown+1)
	for _, e := range entries[:shown] {
		e.row.maxChurn = maxChurn
		rows = append(rows, e.row)
	}
	if remaining := len(entries) - shown; remaining > 0 {
		rows = append(rows, overviewRow{kind: overviewMoreFilesRow, label: fmt.Sprintf("… and %d more %s in sidebar (n / p or / to filter)", remaining, pluralize(remaining, "file", "files"))})
	}
	return rows
}

func (a *Aside) elsewhereRows(includeQuiet bool) []overviewRow {
	var rows []overviewRow
	for _, e := range a.worktrees {
		if e.ReviewID == a.review.ID || e.Removed || e.PRClosed() || (a.inReviewSet() && a.memberIndex(e.ReviewID) >= 0) {
			continue
		}
		urgent := e.Unread > 0 || e.Unviewed || a.stale(e)
		if !includeQuiet && !urgent {
			continue
		}
		rows = append(rows, overviewRow{kind: overviewWorktreeRow, worktree: e})
		if len(rows) >= overviewMaxActiveElsewhere {
			break
		}
	}
	return rows
}

func (a *Aside) dirContentRows(dirPath string) []overviewRow {
	node, ok := a.dirNode(dirPath)
	if !ok || len(node.Children) == 0 {
		return nil
	}
	kids := node.Children
	commentCounts := a.fileCommentCounts()
	maxChurn := 0
	for _, child := range kids {
		maxChurn = max(maxChurn, child.Data.Additions+child.Data.Deletions)
	}
	shown := min(len(kids), overviewMaxDirChildren)
	rows := make([]overviewRow, 0, shown+1)
	for _, kid := range kids[:shown] {
		child := kid.Data
		if !child.IsDir {
			rows = append(rows, overviewRow{kind: overviewFileRow, path: child.Path, name: child.Name, file: child.File, comments: commentCounts[child.Path], maxChurn: maxChurn})
			continue
		}
		var cc fileCommentCount
		prefix := child.Path + "/"
		for path, counts := range commentCounts {
			if strings.HasPrefix(path, prefix) {
				cc.open += counts.open
				cc.draft += counts.draft
				cc.resolved += counts.resolved
				cc.unread += counts.unread
			}
		}
		rows = append(rows, overviewRow{kind: overviewDirRow, dir: child, comments: cc, maxChurn: maxChurn})
	}
	if remaining := len(kids) - shown; remaining > 0 {
		rows = append(rows, overviewRow{kind: overviewMoreFilesRow, label: fmt.Sprintf("… and %d more %s in tree", remaining, pluralize(remaining, "item", "items"))})
	}
	return rows
}

func (a *Aside) dirCommentRows(dirPath string) []overviewRow {
	threads := a.dirThreads(dirPath)
	if len(threads) == 0 {
		return nil
	}
	hideResolved := a.hideResolved.Peek()
	visible := make([]ReviewThread, 0, len(threads))
	hiddenResolved := 0
	for _, thread := range threads {
		if hideResolved && thread.resolvedForDisplay() {
			hiddenResolved++
			continue
		}
		visible = append(visible, thread)
	}
	if len(visible) == 0 {
		return []overviewRow{{kind: overviewShowResolvedRow, label: fmt.Sprintf("%d resolved %s hidden · press H to show", hiddenResolved, pluralize(hiddenResolved, "comment", "comments"))}}
	}

	// Surface unread and pending threads before open and resolved ones.
	rank := func(th ReviewThread) int {
		switch {
		case a.isThreadUnread(th):
			return 0
		case th.hasDraft() || th.PendingReopen:
			return 1
		case th.Status != "resolved":
			return 2
		default:
			return 3
		}
	}
	sort.SliceStable(visible, func(i, j int) bool {
		if ri, rj := rank(visible[i]), rank(visible[j]); ri != rj {
			return ri < rj
		}
		return a.fileRank(visible[i].Anchor.Path) < a.fileRank(visible[j].Anchor.Path)
	})
	shown := min(len(visible), overviewMaxDirComments)
	rows := make([]overviewRow, 0, shown+1)
	for _, thread := range visible[:shown] {
		rows = append(rows, overviewRow{kind: overviewThreadRow, thread: thread, stripDir: dirPath})
	}
	if remaining := len(visible) - shown; remaining > 0 {
		rows = append(rows, overviewRow{kind: overviewMoreCommentsRow, label: fmt.Sprintf("… and %d more (press o for comments)", remaining)})
	}
	return rows
}

func (a *Aside) activateOverviewRow(row overviewRow) {
	switch row.kind {
	case overviewThreadRow:
		a.selectReviewEntry(row.thread)
		if !a.editing.Peek() {
			t.RequestFocus(viewerScrollID)
		}
	case overviewWalkthroughRow:
		if a.navTab != navTabWalkthrough || a.walkthroughHidden {
			a.setNavTab(navTabWalkthrough)
		}
		a.selectReviewEntry(row.thread)
		if !a.editing.Peek() {
			t.RequestFocus(viewerScrollID)
		}
	case overviewMoreWalkthroughRow:
		a.setNavTab(navTabWalkthrough)
		a.focusReviewNavigator()
	case overviewFileRow:
		a.selectFile(row.path)
		if !a.editing.Peek() {
			t.RequestFocus(viewerScrollID)
		}
	case overviewDirRow:
		a.selectDir(row.dir.Path)
		if tp, ok := a.dirTreePaths[row.dir.Path]; ok {
			// Ensure parent directories are expanded so the cursor row is visible.
			for depth := 1; depth < len(tp); depth++ {
				a.tree.Expand(tp[:depth])
			}
			a.tree.CursorPath.Set(tp)
		}
	case overviewWorktreeRow:
		a.switchWorktree(row.worktree)
	case overviewMoreCommentsRow:
		a.setNavTab(navTabComments)
		a.focusReviewNavigator()
	case overviewMoreFilesRow:
		a.sidebarVisible.Set(true)
		t.RequestFocus(filesTreeID)
	case overviewShowResolvedRow:
		a.toggleHideResolved()
	}
}

// overviewBuild carries what the card's sections need while one build lays
// them out, and collects the card's focus stops in nav as it goes.
type overviewBuild struct {
	ctx t.BuildContext
	// focusedID is the widget with keyboard focus, read once per build.
	focusedID string
	theme     t.ThemeData
	wide      bool
	nav       *overviewNav
}

// overviewNav is the card's focus order: rows of focus stops from top to
// bottom. A row of buttons holds several stops; a list is a row of its own.
// The arrow keys move through it, so the whole card is reachable without Tab.
type overviewNav struct {
	app   *Aside
	rows  [][]string
	lists map[string]*t.ListState[overviewRow]
}

func (n *overviewNav) addRow(ids ...string) int {
	n.rows = append(n.rows, ids)
	return len(n.rows) - 1
}

// vertical moves focus one row up or down from the stop at (row, col). Past
// either end it scrolls instead, which keeps the card's unfocusable top and
// bottom (the header and key hints) reachable.
func (n *overviewNav) vertical(row, col, delta int) {
	target := row + delta
	if target < 0 {
		n.app.scroll.ScrollUp(1)
		return
	}
	if target >= len(n.rows) {
		n.app.scroll.ScrollDown(1)
		return
	}
	ids := n.rows[target]
	id := ids[min(col, len(ids)-1)]
	line := 0
	if state := n.lists[id]; state != nil {
		// Enter a list at the end nearest to where focus came from.
		if delta > 0 {
			state.SelectFirst()
		} else {
			state.SelectLast()
		}
		line = state.CursorIndex.Peek()
	} else if target == 0 {
		// The first buttons sit under the card's header: show both if they fit.
		n.app.scroll.ScrollToView(0, 1)
	}
	n.reveal(id, line)
	t.RequestFocus(id)
}

// reveal scrolls the pane so a line of the stop is visible. Stops are placed
// by the last layout (see overviewCard), which is the one on screen.
func (n *overviewNav) reveal(id string, line int) {
	if y, ok := n.app.overviewStopY[id]; ok {
		n.app.scroll.ScrollToView(y+line, 1)
	}
}

func (n *overviewNav) horizontal(row, col, delta int) {
	ids := n.rows[row]
	if target := col + delta; target >= 0 && target < len(ids) {
		t.RequestFocus(ids[target])
	}
}

// overviewButton is a card button that the arrow keys can leave.
type overviewButton struct {
	shortcutButton
	nav      *overviewNav
	row, col int
}

func (b overviewButton) Keybinds() []t.Keybind {
	up := func() { b.nav.vertical(b.row, b.col, -1) }
	down := func() { b.nav.vertical(b.row, b.col, 1) }
	return append(b.shortcutButton.Keybinds(),
		t.Keybind{Key: "up", Name: "Up", Hidden: true, Action: up},
		t.Keybind{Key: "k", Name: "Up", Hidden: true, Action: up},
		t.Keybind{Key: "down", Name: "Down", Hidden: true, Action: down},
		t.Keybind{Key: "j", Name: "Down", Hidden: true, Action: down},
		t.Keybind{Key: "left", Name: "Previous button", Hidden: true, Action: func() { b.nav.horizontal(b.row, b.col, -1) }},
		t.Keybind{Key: "right", Name: "Next button", Hidden: true, Action: func() { b.nav.horizontal(b.row, b.col, 1) }},
	)
}

// overviewList is a card list whose cursor leaves it at either end, moving
// focus to the stop above or below.
type overviewList struct {
	t.List[overviewRow]
	nav         *overviewNav
	row         int
	selectLabel string
}

func (l overviewList) Keybinds() []t.Keybind {
	binds := l.List.Keybinds()
	count := l.State.ItemCount()
	selectLabel := l.selectLabel
	if selectLabel == "" {
		selectLabel = "open"
	}
	for i := range binds {
		move := binds[i].Action
		// The list sits partway down the pane's scroll content, so the pane,
		// not the list, is told where the cursor went.
		follow := func() {
			move()
			l.nav.reveal(l.ID, l.State.CursorIndex.Peek())
		}
		switch binds[i].Key {
		case "enter":
			if count > 0 {
				binds[i].Name = selectLabel
				binds[i].Hidden = false
			}
		case "up", "k":
			if binds[i].Key == "k" && count > 1 {
				binds[i].Name = "navigate"
				binds[i].Hidden = false
			}
			binds[i].Action = func() {
				if l.State.CursorIndex.Peek() <= 0 {
					l.nav.vertical(l.row, 0, -1)
					return
				}
				follow()
			}
		case "down", "j":
			if binds[i].Key == "j" && count > 1 {
				binds[i].Name = "navigate"
				binds[i].Hidden = false
			}
			binds[i].Action = func() {
				if l.State.CursorIndex.Peek() >= l.State.ItemCount()-1 {
					l.nav.vertical(l.row, 0, 1)
					return
				}
				follow()
			}
		default:
			binds[i].Action = follow
		}
	}
	return binds
}

// overviewListSection renders a heading over a list of rows, or nothing when
// the list is empty.
func (a *Aside) overviewListSection(b *overviewBuild, name, heading string, state *t.ListState[overviewRow]) []t.Widget {
	if state.ItemCount() == 0 {
		return nil
	}
	id := overviewFocusPrefix + name
	b.nav.lists[id] = state
	selectLabel := "open"
	if name == "elsewhere" || name == "members" {
		selectLabel = "switch"
	}
	list := overviewList{
		List: t.List[overviewRow]{
			ID:              id,
			State:           state,
			DisableFocus:    a.editing.Get(),
			ActivateOnClick: true,
			OnSelect:        a.activateOverviewRow,
			Style:           t.Style{Width: t.Flex(1)},
		},
		nav:         b.nav,
		row:         b.nav.addRow(id),
		selectLabel: selectLabel,
	}
	focused := b.ctx.IsFocused(list)
	list.RenderItem = func(row overviewRow, cursor, _ bool) t.Widget {
		return a.renderOverviewRow(row, cursor && focused, b)
	}
	return []t.Widget{
		t.Text{Content: heading, Style: t.Style{Bold: true, ForegroundColor: b.theme.TextMuted}},
		list,
	}
}

// overviewButtonBar lays the card's buttons out in as many rows as the width
// needs. The first button of the card takes viewerScrollID, so focusing the
// viewer lands on the card's primary action.
func (a *Aside) overviewButtonBar(b *overviewBuild, actions []shortcutButton) t.Widget {
	if len(actions) == 0 {
		return t.Spacer{Height: t.Cells(0)}
	}
	maxWidth := a.overviewCardInnerWidth()
	var rows [][]shortcutButton
	var current []shortcutButton
	used := 0
	for _, btn := range actions {
		// Terma Button wraps "[ " + label + "  " + shortcut + " ]".
		bw := len(btn.Label) + len(btn.Shortcut) + 6
		needed := bw
		if len(current) > 0 {
			needed += 2 // Row spacing.
		}
		if len(current) > 0 && maxWidth > 0 && used+needed > maxWidth {
			rows = append(rows, current)
			current, used = []shortcutButton{btn}, bw
			continue
		}
		current = append(current, btn)
		used += needed
	}
	rows = append(rows, current)

	rowWidgets := make([]t.Widget, len(rows))
	for i, row := range rows {
		ids := make([]string, len(row))
		for col := range row {
			ids[col] = overviewFocusPrefix + row[col].ID
			if len(b.nav.rows) == 0 && col == 0 {
				ids[col] = viewerScrollID
			}
		}
		navRow := b.nav.addRow(ids...)
		children := make([]t.Widget, len(row))
		for col, btn := range row {
			btn.ID = ids[col]
			btn.DisableFocus = a.editing.Get()
			// One filled button at a time: the focused one, or the primary
			// action while focus is outside the card's other stops.
			switch {
			case btn.ID == b.focusedID:
				btn.Variant = t.ButtonPrimary
			case btn.Variant == t.ButtonPrimary && strings.HasPrefix(b.focusedID, overviewFocusPrefix):
				btn.Variant = t.ButtonDefault
				btn.Style = t.Style{ForegroundColor: b.theme.Primary, BackgroundColor: b.theme.Surface}
			}
			children[col] = overviewButton{shortcutButton: btn, nav: b.nav, row: navRow, col: col}
		}
		rowWidgets[i] = t.Row{Spacing: 2, Style: t.Style{Width: t.Flex(1)}, Children: children}
	}
	if len(rowWidgets) == 1 {
		return rowWidgets[0]
	}
	return t.Column{Spacing: 1, Style: t.Style{Width: t.Flex(1)}, Children: rowWidgets}
}

// overviewWalkthroughSection renders the active walkthrough heading, optional
// summary, and clickable step list on the Review Overview card.
func (a *Aside) overviewWalkthroughSection(b *overviewBuild) []t.Widget {
	w := a.activeWalkthrough()
	if w == nil || a.walkthroughHidden || a.overview.walkthrough.ItemCount() == 0 {
		return nil
	}
	done, total := a.walkthroughProgress(w)
	title := walkthroughDisplayTitle(a.review, *w)
	headingSpans := []t.Span{
		t.StyledSpan("Walkthrough", t.SpanStyle{Foreground: b.theme.Primary, Bold: true}),
	}
	if title != "Walkthrough" {
		headingSpans = append(headingSpans, t.ColorSpan(" · "+title, b.theme.Text))
	}
	progressColor := b.theme.TextMuted
	if done == total && total > 0 {
		progressColor = b.theme.Success
	}
	headingSpans = append(headingSpans, t.ColorSpan(fmt.Sprintf("  %d/%d done", done, total), progressColor))
	if w.Snapshot != a.review.Current {
		headingSpans = append(headingSpans, t.ColorSpan(" · Outdated", b.theme.Warning))
	}
	section := a.overviewListSection(b, "walkthrough", "", a.overview.walkthrough)
	if len(section) == 0 {
		return nil
	}
	// Replace the plain heading from overviewListSection with our rich header + optional summary.
	out := []t.Widget{
		ellipsisText{Text: t.Text{Spans: headingSpans, Style: t.Style{Width: t.Flex(1)}}},
	}
	if summary := strings.TrimSpace(w.Summary); summary != "" {
		out = append(out, markdownBody(summary, b.theme))
	}
	out = append(out, section[1:]...)
	return out
}

// renderOverviewRow draws one list row. The list paints the pointer's hover
// highlight beneath it; the focused list's cursor row takes the same colours
// as the cursor in the sidebar's lists.
func (a *Aside) renderOverviewRow(row overviewRow, cursor bool, b *overviewBuild) t.Widget {
	theme := b.theme
	var left, right []t.Span
	switch row.kind {
	case overviewThreadRow:
		left, right = a.overviewThreadSpans(row, theme)
	case overviewWalkthroughRow:
		left, right = a.overviewWalkthroughSpans(row, theme)
	case overviewFileRow:
		left, right = a.overviewFileSpans(row, b.wide, theme)
	case overviewDirRow:
		left = []t.Span{
			t.ColorSpan("▸ ", theme.Primary),
			t.ColorSpan(singleLine(row.dir.Name)+"/", theme.Text),
			t.ColorSpan(fmt.Sprintf("  %d %s", row.dir.TouchedFiles, pluralize(row.dir.TouchedFiles, "file", "files")), theme.TextMuted),
		}
		right = overviewChangeSpans(row.comments, row.dir.Additions, row.dir.Deletions, row.maxChurn, b.wide, theme)
	case overviewWorktreeRow:
		left, right = a.overviewWorktreeSpans(row.worktree, theme)
	default:
		left = []t.Span{t.ColorSpan("  "+row.label, theme.TextMuted)}
	}

	style := t.Style{Width: t.Flex(1)}
	if cursor {
		style.BackgroundColor = theme.ActiveCursor
		left, right = cursorSpans(left, theme), cursorSpans(right, theme)
	}
	children := []t.Widget{ellipsisText{Text: t.Text{Spans: left, Style: t.Style{Width: t.Flex(1)}}}}
	if len(right) > 0 {
		children = append(children, t.Text{Spans: right})
	}
	return t.Row{Spacing: 1, Style: style, Children: children}
}

// cursorSpans recolours a row's text to read on the cursor's background.
func cursorSpans(spans []t.Span, theme t.ThemeData) []t.Span {
	out := make([]t.Span, len(spans))
	for i, span := range spans {
		span.Style.Foreground = theme.SelectionText
		out[i] = span
	}
	return out
}

func (a *Aside) overviewWalkthroughSpans(row overviewRow, theme t.ThemeData) (left, right []t.Span) {
	thread := row.thread
	mark, markColor := "· ", theme.TextMuted
	numColor := theme.Primary
	labelColor := theme.Text
	if row.stepDone {
		mark, markColor = "✓ ", theme.Success
		numColor, labelColor = theme.TextMuted, theme.TextMuted
	}
	left = []t.Span{
		t.ColorSpan(mark, markColor),
		t.StyledSpan(fmt.Sprintf("%d ", row.stepIndex+1), t.SpanStyle{Foreground: numColor, Bold: !row.stepDone}),
		t.ColorSpan(walkthroughStepLabel(row.step, thread), labelColor),
		t.ColorSpan("  "+singleLine(thread.Anchor.Path)+" · "+compactAnchorLabel(thread.Anchor), theme.TextMuted),
	}
	switch {
	case a.isThreadUnread(thread):
		right = []t.Span{t.ColorSpan("new", theme.Accent)}
	case !isUntouchedGuideThread(a.review, thread):
		status, color := reviewEntryStatus(thread, theme)
		if thread.Kind == "finding" && status == "open" {
			status, color = "finding", theme.Warning
		}
		right = []t.Span{t.ColorSpan(status, color)}
	case row.stepDone:
		right = []t.Span{t.ColorSpan("done", theme.Success)}
	}
	return left, right
}

func (a *Aside) overviewThreadSpans(row overviewRow, theme t.ThemeData) (left, right []t.Span) {
	thread := row.thread
	status, statusColor := reviewEntryStatus(thread, theme)
	dot, dotColor := "●", statusColor
	if a.isThreadUnread(thread) {
		status, statusColor, dotColor = "new", theme.Accent, theme.Accent
	} else if thread.resolvedForDisplay() {
		dot = "○"
	}
	displayPath := singleLine(thread.Anchor.Path)
	if row.stripDir != "" {
		displayPath = strings.TrimPrefix(displayPath, row.stripDir+"/")
	}
	left = []t.Span{
		t.ColorSpan(dot+" ", dotColor),
		t.StyledSpan(displayPath, t.SpanStyle{Foreground: theme.Text}),
		t.ColorSpan(" · "+compactAnchorLabel(thread.Anchor), theme.TextMuted),
		t.ColorSpan("  "+reviewEntrySummary(thread), theme.TextMuted),
	}
	return left, []t.Span{t.ColorSpan(status, statusColor)}
}

func (a *Aside) overviewFileSpans(row overviewRow, wide bool, theme t.ThemeData) (left, right []t.Span) {
	seen := a.isSeen(row.path)
	fg := theme.Text
	if seen {
		fg = theme.TextMuted
	}
	if badge, kind := diffFileStatus(row.file); badge != "" {
		left = append(left, t.StyledSpan(badge, t.SpanStyle{Foreground: fileStatusColor(kind, theme), Bold: true}), t.PlainSpan(" "))
	} else {
		left = append(left, t.PlainSpan("  "))
	}
	left = append(left, t.StyledSpan(singleLine(row.name), t.SpanStyle{Foreground: fg, Strikethrough: seen}))
	add, del := 0, 0
	if row.file != nil {
		add, del = row.file.Additions, row.file.Deletions
	}
	return left, overviewChangeSpans(row.comments, add, del, row.maxChurn, wide, theme)
}

// overviewChangeSpans is the trailing part of a file or directory row: its
// comment badge, change counts, and a bar scaled against its siblings.
func overviewChangeSpans(cc fileCommentCount, add, del, maxChurn int, wide bool, theme t.ThemeData) []t.Span {
	var spans []t.Span
	if active := cc.open + cc.draft; active > 0 {
		badgeColor := theme.Info
		switch {
		case cc.unread > 0:
			badgeColor = theme.Accent
		case cc.open == 0:
			badgeColor = theme.Warning
		}
		spans = append(spans, t.ColorSpan(fmt.Sprintf("●%d", active), badgeColor))
	} else if cc.resolved > 0 {
		spans = append(spans, t.ColorSpan(fmt.Sprintf("○%d", cc.resolved), theme.TextMuted))
	}
	if add > 0 || del > 0 {
		if len(spans) > 0 {
			spans = append(spans, t.PlainSpan("  "))
		}
		spans = append(spans, changeStatSpans(add, del, theme)...)
		if barW := scaledBarWidth(add+del, maxChurn, 6); wide && barW > 0 {
			spans = append(spans, t.PlainSpan(" "))
			spans = append(spans, diffStatBarSpans(add, del, barW, theme)...)
		}
	}
	return spans
}

func (a *Aside) overviewWorktreeSpans(e worktreeEntry, theme t.ThemeData) (left, right []t.Span) {
	if a.inReviewSet() && a.memberIndex(e.ReviewID) >= 0 && e.PR != nil {
		mark, color := "  ", theme.Text
		if e.ReviewID == a.review.ID {
			mark, color = "▸ ", theme.Primary
		} else if e.Unread > 0 || e.Unviewed {
			mark = "● "
		}
		label := e.Name()
		if e.Project != a.review.PR.Repo {
			label = e.Project + " / " + label
		}
		left = []t.Span{t.ColorSpan(mark+singleLine(label), color), t.ColorSpan("  "+singleLine(e.PRTitle), theme.TextMuted)}
		return left, a.prSpans(e.ReviewID, a.prStatus(e.ReviewID, e.PR), theme, a.viewerWidth.Get() < 46)
	}
	mark, markColor := "·", theme.TextMuted
	statusText, statusColor := "", theme.TextMuted
	switch {
	case e.Unread > 0:
		mark, markColor = "●", theme.Accent
		statusText, statusColor = fmt.Sprintf("%d new", e.Unread), theme.Accent
	case e.Unviewed:
		mark, markColor = "●", theme.Accent
		statusText, statusColor = "new", theme.Accent
	case a.stale(e):
		mark, markColor = "◌", theme.Warning
		statusText, statusColor = "changed", theme.Warning
	case e.IsPR():
		statusText = "PR"
		if e.PR != nil && e.PR.Draft {
			statusText = "draft PR"
		}
	case e.BranchOnly():
		statusText = "branch"
	}

	label := e.Project
	if !e.Main {
		label += " / " + e.Name()
	}
	left = []t.Span{
		t.ColorSpan(mark+" ", markColor),
		t.ColorSpan(singleLine(label), theme.Text),
	}
	detail := e.Branch
	if e.IsPR() {
		detail = e.PRTitle
	} else if detail == e.Name() {
		detail = ""
	}
	if detail != "" {
		left = append(left, t.ColorSpan("  "+singleLine(detail), theme.TextMuted))
	}

	age := e.Activity
	if e.BranchOnly() {
		age = e.Created
	}
	if e.Unread > 0 && !e.Waiting.IsZero() {
		age = e.Waiting
	}
	if statusText != "" {
		right = append(right, t.ColorSpan(statusText, statusColor))
	}
	if ageStr := relativeAge(age, time.Now()); ageStr != "" {
		if len(right) > 0 {
			right = append(right, t.PlainSpan(" "))
		}
		right = append(right, t.ColorSpan(fmt.Sprintf("%3s", ageStr), theme.TextMuted))
	}
	return left, right
}

// Rows between the top of the pane's scroll content and the card's first
// child: the pane's padding, then the card's border and padding.
const overviewCardContentTop = 3

// overviewCard is the card's frame. It records where each focus stop was laid
// out, so moving focus with the keyboard can scroll the stop into view.
type overviewCard struct {
	t.Column
	app *Aside
}

func (c overviewCard) Build(t.BuildContext) t.Widget { return c }
func (c overviewCard) ChildWidgets() []t.Widget      { return c.Children }
func (c overviewCard) OnLayout(_ t.BuildContext, metrics t.LayoutMetrics) {
	stops := map[string]int{}
	buttons := func(row t.Row, y int) {
		for _, child := range row.Children {
			if btn, ok := child.(overviewButton); ok {
				stops[btn.ID] = y
			}
		}
	}
	for i, child := range c.Children {
		y, ok := metrics.ChildY(i)
		if !ok {
			continue
		}
		y += overviewCardContentTop
		switch w := child.(type) {
		case overviewList:
			stops[w.ID] = y
		case t.Row:
			buttons(w, y)
		case t.Column:
			// Wrapped button rows, one blank line apart.
			for r, row := range w.Children {
				if row, ok := row.(t.Row); ok {
					buttons(row, y+r*(1+w.Spacing))
				}
			}
		}
	}
	c.app.overviewStopY = stops
}
