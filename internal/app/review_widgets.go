package app

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	t "github.com/darrenburns/terma"
	"github.com/darrenburns/terma/fx"
)

// Review sections interleave code renderers and real, independently laid out
// widgets. Review text never enters the source-line or selection model.
type reviewSection struct {
	Code     *DiffViewState
	Start    int // first file row of a code section
	Thread   *ReviewThread
	Composer bool
}

// place maps an anchor to the displayed document; anchors without a place go
// after the file's code.
func reviewSections(unified *RenderedFile, split *SideBySideRenderedFile, review *Review, path string, mode DiffLayoutMode, pending *ReviewAnchor, activeThread string, place func(ReviewAnchor) (ReviewAnchor, bool), include func(ReviewThread) bool) []reviewSection {
	count := len(unified.Lines)
	if mode == DiffLayoutSideBySide {
		count = len(split.Rows)
	}
	positionFor := func(anchor ReviewAnchor) int {
		if anchor.IsFile() {
			return 0
		}
		anchor, ok := place(anchor)
		if !ok {
			return count
		}
		// A card follows the last row its anchor covers.
		last := -1
		for row := 0; row < count; row++ {
			covered := false
			if mode == DiffLayoutUnified {
				line := unified.Lines[row]
				covered = anchor.Covers("old", line.OldLine) || anchor.Covers("new", line.NewLine)
				if anchor.Side != "both" {
					number := line.NewLine
					if anchor.Side == "old" {
						number = line.OldLine
					}
					covered = number == anchor.End
				}
			} else {
				left, right := split.Rows[row].Left, split.Rows[row].Right
				covered = (left != nil && anchor.Covers("old", left.LineNumber)) || (right != nil && anchor.Covers("new", right.LineNumber))
				if anchor.Side != "both" {
					cell := right
					if anchor.Side == "old" {
						cell = left
					}
					covered = cell != nil && cell.LineNumber == anchor.End
				}
			}
			if covered {
				last = row
				if anchor.Side != "both" {
					break
				}
			}
		}
		if last < 0 {
			return count
		}
		return last + 1
	}
	after := map[int][]reviewSection{}
	// A new comment editor sits immediately after its selected code, before
	// any existing threads at the same anchor.
	if pending != nil && pending.Path == path {
		after[positionFor(*pending)] = []reviewSection{{Composer: true}}
	}
	for i := range review.Threads {
		thread := &review.Threads[i]
		if thread.Anchor.Path != path {
			continue
		}
		if include != nil && !include(*thread) {
			continue
		}
		position := positionFor(thread.Anchor)
		after[position] = append(after[position], reviewSection{Thread: thread})
	}
	// Promote within the same source position, without changing store order.
	// The new-comment editor keeps precedence while it owns focus.
	for position, group := range after {
		first := 0
		if len(group) > 0 && group[0].Composer {
			first = 1
		}
		for i := first; i < len(group); i++ {
			if group[i].Thread != nil && group[i].Thread.ID == activeThread {
				selected := group[i]
				copy(group[first+1:i+1], group[first:i])
				group[first] = selected
				break
			}
		}
		after[position] = group
	}
	var hover t.Signal[*movedBlock]
	if unified.hasMoves {
		hover = t.NewSignal[*movedBlock](nil)
	}
	sections := []reviewSection{}
	if len(after[0]) > 0 {
		sections = append(sections, after[0]...)
	}
	start := 0
	for end := 1; end <= count; end++ {
		if len(after[end]) == 0 && end != count {
			continue
		}
		var u *RenderedFile
		var s *SideBySideRenderedFile
		if mode == DiffLayoutUnified {
			uc := *unified
			uc.Lines = unified.Lines[start:end]
			u = &uc
		} else {
			sc := *split
			sc.Rows = split.Rows[start:end]
			s = &sc
			uc := *unified
			uc.Lines = nil
			u = &uc
		}
		// uc := *unified and sc := *split preserve full-file width and gutter
		// metrics on every section so horizontal scrolling and line-number columns
		// stay aligned across comment cards.
		state := NewDiffViewStatePair(u, s)
		state.moveHover = hover
		sections = append(sections, reviewSection{Code: state, Start: start})
		sections = append(sections, after[end]...)
		start = end
	}
	return sections
}

type reviewContent struct {
	t.Column
	app *Aside
}

func (c reviewContent) Build(t.BuildContext) t.Widget { return c }
func (c reviewContent) ChildWidgets() []t.Widget      { return c.Children }

// The review content, not its scroll container, takes keyboard focus, so its
// hunk and line keys run before the container's plain scrolling. Keys it does
// not bind (paging, g/G, h/l) still bubble up to the container.
func (c reviewContent) WidgetID() string      { return viewerScrollID }
func (c reviewContent) IsFocusable() bool     { return true }
func (c reviewContent) OnKey(t.KeyEvent) bool { return false }
func (c reviewContent) Keybinds() []t.Keybind { return c.app.cursorKeybinds() }
func (c reviewContent) OnLayout(_ t.BuildContext, metrics t.LayoutMetrics) {
	a := c.app
	a.startSyntax()
	a.threadBounds = map[string]t.Rect{}
	a.codeBounds = map[*DiffViewState]t.Rect{}
	a.reviewContentHeight = metrics.Box().ContentHeight()
	if a.pendingScrollToBottom {
		a.pendingScrollToBottom = false
		a.scroll.ScrollToBottom()
	}
	for i, section := range a.sections {
		bounds, ok := metrics.ChildBounds(i)
		if !ok {
			continue
		}
		if section.Composer {
			a.threadBounds[editorID] = bounds
		}
		if section.Thread != nil {
			a.threadBounds[section.Thread.ID] = bounds
		}
		if section.Code != nil {
			a.codeBounds[section.Code] = bounds
		}
	}
	a.revealPendingComment()
	a.revealCursor()
	a.applyPendingAnchorScroll()
}
func (a *Aside) buildReviewContent(highlighted *movedBlock) t.Widget {
	ranges := a.commentRanges()
	mode := a.displayMode()
	children := make([]t.Widget, 0, len(a.sections))
	for i, section := range a.sections {
		if section.Composer {
			children = append(children, inlineComposer{app: a, standalone: true})
			continue
		}
		if section.Thread != nil {
			children = append(children, reviewCard{
				app: a, thread: *section.Thread,
				connected: i > 0 && a.sectionEndsAt(a.sections[i-1], section.Thread.Anchor),
				stacked:   i > 0 && (a.sections[i-1].Thread != nil || a.sections[i-1].Composer),
			})
			continue
		}
		state := section.Code
		var code t.Widget
		if a.showingBinaryPlaceholder() {
			// One child per section keeps OnLayout's bounds aligned with a.sections.
			code = binaryPlaceholder{app: a, info: a.activeBinary}
		} else {
			view := DiffView{
				ID: fmt.Sprintf("%s-%d", viewerID, i), DisableFocus: true, State: state,
				CommentRanges: ranges, SearchHighlights: a.sectionSearchHighlights(i), Beacon: a.sectionBeacon(section),
				Embedded: true, EmbeddedScroll: a.embeddedScrollBridge(state), OnEmbeddedDrag: a.embeddedDragBridge(state),
				OnSelectionStart: func() { a.diffPressed(state) }, OnSelectionClear: a.clearSelection,
				OnGutterSelect: a.commentOnGutterSelection, CommentAffordance: !a.editing.Get(), OnExpandGap: a.expandGap,
				LayoutMode: mode, HardWrap: a.hardWrap.Get(), HideChangeSigns: a.hideSigns.Get(), IntralineStyle: a.intra,
				Width: t.Flex(1), Height: t.Auto,
			}
			if state.moveHover.IsValid() && !a.editing.Get() {
				view.OnMoveJump = a.jumpToMove
				view.highlightedMove = highlighted
			}
			code = view
			if a.largeDiffHidden(a.files[a.active]) {
				// One child per section keeps OnLayout's bounds aligned with a.sections.
				code = largeDiffPlaceholder{app: a, message: code}
			}
		}
		children = append(children, code)
	}
	return reviewContent{Column: t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Children: children}, app: a}
}

func (a *Aside) embeddedScrollBridge(state *DiffViewState) func(localX, localY int) (viewportY, viewportHeight int, scrollY func(int) bool, scrollX func(int) bool, ok bool) {
	return func(localX, localY int) (int, int, func(int) bool, func(int) bool, bool) {
		bounds, ok := a.codeBounds[state]
		if !ok || a.reviewViewportHeight <= 0 {
			return 0, 0, nil, nil, false
		}
		viewportY := bounds.Y + localY - a.scroll.Offset.Peek()
		scrollY := func(delta int) bool {
			if delta == 0 {
				return false
			}
			cur := a.scroll.Offset.Peek()
			next := clampInt(cur+delta, 0, max(0, a.reviewContentHeight-a.reviewViewportHeight))
			if next == cur {
				return false
			}
			a.scroll.Offset.Set(next)
			return true
		}
		return viewportY, a.reviewViewportHeight, scrollY, a.scrollHorizontal, true
	}
}

func (a *Aside) embeddedDragBridge(origin *DiffViewState) func(localX, localY int) bool {
	return func(localX, localY int) bool {
		return a.dragSelection(origin, localX, localY)
	}
}

func (a *Aside) dragSelection(origin *DiffViewState, localX, localY int) bool {
	originBounds, ok := a.codeBounds[origin]
	if !ok {
		return false
	}
	var originSection *reviewSection
	for i := range a.sections {
		if a.sections[i].Code == origin {
			originSection = &a.sections[i]
			break
		}
	}
	if originSection == nil {
		return false
	}
	if !a.dragAnchorValid {
		anchor := origin.selectionAnchor.Peek()
		track := origin.SelectionTrack()
		if anchor == nil || track == DiffSelectionTrackNone {
			return false
		}
		a.dragTrack = track
		a.dragAnchor = DiffSelectionPoint{
			Row:      originSection.Start + anchor.Row,
			Grapheme: anchor.Grapheme,
			Lane:     anchor.Lane,
		}
		a.dragAnchorValid = true
	}

	contentX := originBounds.X + localX
	contentY := originBounds.Y + localY
	cursor, ok := a.fileSelectionPointAt(a.dragTrack, a.dragAnchor, contentX, contentY)
	if !ok {
		return true
	}
	a.applyFileSelection(a.dragTrack, a.dragAnchor, cursor, false)
	return true
}

func (a *Aside) fileSelectionPointAt(track DiffSelectionTrack, anchor DiffSelectionPoint, contentX, contentY int) (DiffSelectionPoint, bool) {
	type laidOutSection struct {
		section reviewSection
		bounds  t.Rect
		count   int
	}
	var code []laidOutSection
	for _, section := range a.sections {
		if section.Code == nil {
			continue
		}
		bounds, ok := a.codeBounds[section.Code]
		if !ok {
			continue
		}
		count := a.sectionRowCount(section)
		if count <= 0 {
			continue
		}
		code = append(code, laidOutSection{section: section, bounds: bounds, count: count})
	}
	if len(code) == 0 {
		return DiffSelectionPoint{}, false
	}

	sectionBoundaryPoint := func(s laidOutSection, end bool) (DiffSelectionPoint, bool) {
		localRow := 0
		if end {
			localRow = s.count - 1
		}
		fileRow := s.section.Start + localRow
		if track == DiffSelectionTrackLines {
			return DiffSelectionPoint{Row: fileRow, Lane: DiffSelectionLaneLines}, true
		}
		lane, ok := a.sectionRowLane(s.section, localRow, track)
		if !ok {
			return DiffSelectionPoint{}, false
		}
		grapheme := 0
		if end {
			grapheme = a.sectionRowGraphemeCount(s.section, localRow, track)
		}
		return DiffSelectionPoint{Row: fileRow, Grapheme: grapheme, Lane: lane}, true
	}

	if contentY < code[0].bounds.Y {
		return sectionBoundaryPoint(code[0], false)
	}

	mode := a.displayMode()
	hardWrap := a.hardWrap.Peek()
	hideSigns := a.hideSigns.Peek()

	for i, s := range code {
		if contentY < s.bounds.Y+s.bounds.Height {
			if contentY >= s.bounds.Y {
				if s.section.Code.viewportWidth <= 0 && s.bounds.Width > 0 {
					s.section.Code.viewportWidth = s.bounds.Width
				}
				view := DiffView{
					State:           s.section.Code,
					LayoutMode:      mode,
					HardWrap:        hardWrap,
					HideChangeSigns: hideSigns,
				}
				localPt, ok := view.selectionDragPointForTrack(track, t.MouseEvent{
					LocalX: contentX - s.bounds.X,
					LocalY: contentY - s.bounds.Y,
				})
				if !ok {
					return DiffSelectionPoint{}, false
				}
				return DiffSelectionPoint{
					Row:      s.section.Start + localPt.Row,
					Grapheme: localPt.Grapheme,
					Lane:     localPt.Lane,
				}, true
			}
			// Pointer lies in the gap between code[i-1] and code[i] (over one or
			// more comment boxes or composers). Keep the drag anchored at the edge
			// facing the pointer until it enters the code on the other side.
			prev := code[i-1]
			prevLastRow := prev.section.Start + prev.count - 1
			if anchor.Row <= prevLastRow {
				return sectionBoundaryPoint(prev, true)
			}
			return sectionBoundaryPoint(s, false)
		}
	}

	return sectionBoundaryPoint(code[len(code)-1], true)
}

func (a *Aside) sectionRowLane(section reviewSection, localRow int, track DiffSelectionTrack) (DiffSelectionLane, bool) {
	switch track {
	case DiffSelectionTrackLines:
		return DiffSelectionLaneLines, true
	case DiffSelectionTrackUnified:
		return DiffSelectionLaneUnified, true
	case DiffSelectionTrackLeft:
		if split := section.Code.SideBySide.Peek(); split != nil && localRow >= 0 && localRow < len(split.Rows) && split.Rows[localRow].Shared != nil {
			return DiffSelectionLaneShared, true
		}
		return DiffSelectionLaneLeft, true
	case DiffSelectionTrackRight:
		if split := section.Code.SideBySide.Peek(); split != nil && localRow >= 0 && localRow < len(split.Rows) && split.Rows[localRow].Shared != nil {
			return DiffSelectionLaneShared, true
		}
		return DiffSelectionLaneRight, true
	case DiffSelectionTrackShared:
		if split := section.Code.SideBySide.Peek(); split != nil && localRow >= 0 && localRow < len(split.Rows) && split.Rows[localRow].Shared != nil {
			return DiffSelectionLaneShared, true
		}
		return DiffSelectionLaneNone, false
	default:
		return DiffSelectionLaneNone, false
	}
}

func (a *Aside) sectionRowGraphemeCount(section reviewSection, localRow int, track DiffSelectionTrack) int {
	if a.displayMode() == DiffLayoutSideBySide {
		if split := section.Code.SideBySide.Peek(); split != nil && localRow >= 0 && localRow < len(split.Rows) {
			return graphemeCount(selectedSideRowText(split.Rows[localRow], track))
		}
		return 0
	}
	if rendered := section.Code.Rendered.Peek(); rendered != nil && localRow >= 0 && localRow < len(rendered.Lines) {
		return graphemeCount(lineText(rendered.Lines[localRow]))
	}
	return 0
}

func defaultSelectionLane(track DiffSelectionTrack) DiffSelectionLane {
	switch track {
	case DiffSelectionTrackLines:
		return DiffSelectionLaneLines
	case DiffSelectionTrackUnified:
		return DiffSelectionLaneUnified
	case DiffSelectionTrackLeft:
		return DiffSelectionLaneLeft
	case DiffSelectionTrackRight:
		return DiffSelectionLaneRight
	case DiffSelectionTrackShared:
		return DiffSelectionLaneShared
	default:
		return DiffSelectionLaneNone
	}
}

func (a *Aside) applyFileSelection(track DiffSelectionTrack, anchor, cursor DiffSelectionPoint, hunkFocus bool) {
	start, end := anchor, cursor
	if compareDiffSelectionPoints(start, end) > 0 {
		start, end = end, start
	}
	for _, section := range a.sections {
		if section.Code == nil {
			continue
		}
		count := a.sectionRowCount(section)
		secStart := section.Start
		secEnd := section.Start + count - 1
		if count <= 0 || end.Row < secStart || start.Row > secEnd {
			if section.Code.SelectionTrack() != DiffSelectionTrackNone {
				section.Code.ClearSelection()
			}
			continue
		}
		var localStart, localEnd DiffSelectionPoint
		if track == DiffSelectionTrackLines {
			localStart = DiffSelectionPoint{Row: max(start.Row, secStart) - secStart, Lane: DiffSelectionLaneLines}
			localEnd = DiffSelectionPoint{Row: min(end.Row, secEnd) - secStart, Lane: DiffSelectionLaneLines}
		} else {
			if start.Row >= secStart {
				localStart = DiffSelectionPoint{Row: start.Row - secStart, Grapheme: start.Grapheme, Lane: start.Lane}
			} else {
				lane, ok := a.sectionRowLane(section, 0, track)
				if !ok {
					lane = defaultSelectionLane(track)
				}
				localStart = DiffSelectionPoint{Row: 0, Grapheme: 0, Lane: lane}
			}
			if end.Row <= secEnd {
				localEnd = DiffSelectionPoint{Row: end.Row - secStart, Grapheme: end.Grapheme, Lane: end.Lane}
			} else {
				// One row past the section's last line highlights through the end
				// of that line, including empty-line selection indicators.
				localEnd = DiffSelectionPoint{Row: count, Grapheme: 0, Lane: defaultSelectionLane(track)}
			}
		}
		section.Code.SetSelectionRange(track, localStart, localEnd, hunkFocus)
	}
}

// normalizedFileSelection returns the selection span in full-file row
// coordinates across all code sections, subscribing to every section's
// selection signals so callers like the status bar stay live during a drag.
func (a *Aside) normalizedFileSelection() (track DiffSelectionTrack, start, end DiffSelectionPoint, ok bool) {
	found := false
	for _, section := range a.sections {
		if section.Code == nil {
			continue
		}
		secTrack, secStart, secEnd, secOK := section.Code.normalizedSelection()
		if !secOK {
			continue
		}
		fileStart := DiffSelectionPoint{
			Row:      section.Start + secStart.Row,
			Grapheme: secStart.Grapheme,
			Lane:     secStart.Lane,
		}
		fileEnd := DiffSelectionPoint{
			Row:      section.Start + secEnd.Row,
			Grapheme: secEnd.Grapheme,
			Lane:     secEnd.Lane,
		}
		if !found {
			track = secTrack
			start = fileStart
			end = fileEnd
			found = true
		} else {
			if compareDiffSelectionPoints(fileStart, start) < 0 {
				start = fileStart
			}
			if compareDiffSelectionPoints(fileEnd, end) > 0 {
				end = fileEnd
			}
		}
	}
	if found {
		return track, start, end, true
	}
	if a.view != nil {
		return a.view.normalizedSelection()
	}
	return DiffSelectionTrackNone, DiffSelectionPoint{}, DiffSelectionPoint{}, false
}

func (a *Aside) selectedText() string {
	track, start, end, ok := a.normalizedFileSelection()
	if !ok {
		return ""
	}
	if track == DiffSelectionTrackLines {
		if a.displayMode() == DiffLayoutSideBySide {
			if a.fileSplit != nil {
				return selectedLinesTextFromSplit(a.fileSplit, start.Row, end.Row)
			}
		} else if a.fileUnified != nil {
			return selectedLinesTextFromRendered(a.fileUnified, start.Row, end.Row)
		}
		if a.view != nil {
			return a.view.SelectedText()
		}
		return ""
	}
	if compareDiffSelectionPoints(start, end) == 0 {
		return ""
	}
	switch track {
	case DiffSelectionTrackUnified:
		if a.fileUnified != nil {
			return selectedUnifiedTextFromRendered(a.fileUnified, start, end)
		}
	case DiffSelectionTrackLeft, DiffSelectionTrackRight, DiffSelectionTrackShared:
		if a.fileSplit != nil {
			return selectedSideBySideTextFromSplit(a.fileSplit, track, start, end)
		}
	}
	if a.view != nil {
		return a.view.SelectedText()
	}
	return ""
}

func (a *Aside) hasAnySelection() bool {
	if a.cursor != nil {
		return true
	}
	for _, section := range a.sections {
		if section.Code != nil && section.Code.selectionAnchor.Peek() != nil {
			return true
		}
	}
	return a.view != nil && a.view.selectionAnchor.Peek() != nil
}

func (a *Aside) hasCharSelection() bool {
	for _, section := range a.sections {
		if section.Code != nil && section.Code.selectionAnchor.Peek() != nil && section.Code.SelectionTrack() != DiffSelectionTrackLines {
			return true
		}
	}
	return a.view != nil && a.view.selectionAnchor.Peek() != nil && a.view.SelectionTrack() != DiffSelectionTrackLines
}

func (a *Aside) selectionDragging() bool {
	for _, section := range a.sections {
		if section.Code != nil && section.Code.SelectionDragging() {
			return true
		}
	}
	return a.view != nil && a.view.SelectionDragging()
}

// largeDiffPlaceholder stands in for a collapsed large diff: its message, and
// a button to render it anyway.
type largeDiffPlaceholder struct {
	app     *Aside
	message t.Widget
}

func (p largeDiffPlaceholder) Build(ctx t.BuildContext) t.Widget {
	theme := ctx.Theme()
	show := shortcutButton{Button: t.Button{ID: "show-large-diff", Label: "Show diff", OnPress: func() { p.app.revealLargeDiff() }, Style: t.Style{ForegroundColor: theme.Primary, BackgroundColor: theme.Surface}}, Shortcut: "Enter", Key: "enter"}
	return t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Spacing: 1, Children: []t.Widget{
		p.message,
		t.Row{Style: t.Style{Padding: t.EdgeInsets{Left: 2}}, Children: []t.Widget{show}},
	}}
}

// diffPressed makes the pressed code section the one that holds the selection.
// While a comment is being written the press must not take the keyboard from
// its editor: nothing in the diff has keys to give back while composing.
func (a *Aside) diffPressed(state *DiffViewState) {
	a.clearOverscroll()
	a.cursor = nil
	a.selectCode(state)
	if a.editing.Peek() {
		t.RequestFocus(editorID)
	}
}

// commentOnGutterSelection opens the composer beneath the line a gutter click
// selected, or the range a gutter drag selected. Starting another comment
// would replace the editor's text, so a comment already being written stays.
func (a *Aside) commentOnGutterSelection() {
	if a.editing.Peek() && strings.TrimSpace(a.editor.GetText()) != "" {
		a.clearSelection()
		a.notifyWarning("Add or cancel the open comment before starting another")
		return
	}
	a.beginComment()
}
func (a *Aside) selectCode(state *DiffViewState) {
	a.dragAnchorValid = false
	for _, section := range a.sections {
		if section.Code != nil && section.Code != state {
			section.Code.ClearSelection()
		}
	}
	a.view = state
}
func (a *Aside) clearSelection() {
	a.dragAnchorValid = false
	for _, section := range a.sections {
		if section.Code != nil {
			section.Code.ClearSelection()
		}
	}
}

// Pending follow-ups stay visible and editable locally. The agent still sees
// the resolved thread until the user submits the reply.
func (thread ReviewThread) resolvedForDisplay() bool {
	return thread.Submitted && thread.Status == "resolved" && !thread.PendingReopen && !thread.hasDraft()
}

func (a *Aside) isThreadCollapsed(thread ReviewThread) bool {
	if a.editing.Peek() && a.activeThread == thread.ID && a.compose != composeNew {
		return false
	}
	if isUntouchedGuideThread(a.review, thread) {
		w := a.activeWalkthrough()
		if w == nil || !a.isWalkthroughStepDone(w, thread) {
			return false
		}
		return !a.expandedResolved[thread.ID]
	}
	return thread.resolvedForDisplay() && !a.expandedResolved[thread.ID]
}

func (a *Aside) toggleThreadExpanded(id string) {
	if a.editing.Peek() {
		return
	}
	a.cursor = nil
	a.clearSelection()
	a.activeThread = id
	if a.expandedResolved[id] {
		delete(a.expandedResolved, id)
		a.scrollToThread(id)
		a.bump()
		t.RequestFocus("collapsed-" + id)
		return
	}
	a.expandedResolved[id] = true
	a.scrollToThread(id)
	a.bump()
	t.RequestFocus(viewerScrollID)
}

// dedentText strips common leading indentation from outdated code quotes after
// expanding tabs so deeply indented snippets stay readable inside cards.
func dedentText(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.ReplaceAll(line, "\t", "    ")
	}
	start, end := 0, len(lines)
	for start < end && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	lines = lines[start:end]
	if len(lines) == 0 {
		return ""
	}
	minIndent := -1
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := 0
		for indent < len(line) && line[indent] == ' ' {
			indent++
		}
		if minIndent < 0 || indent < minIndent {
			minIndent = indent
		}
	}
	if minIndent > 0 {
		for i, line := range lines {
			if len(line) >= minIndent {
				lines[i] = line[minIndent:]
			} else {
				lines[i] = strings.TrimLeft(line, " ")
			}
		}
	}
	return strings.Join(lines, "\n")
}

type collapsedResolvedBar struct {
	t.Row
	app      *Aside
	threadID string
}

func (b collapsedResolvedBar) Build(t.BuildContext) t.Widget { return b }
func (b collapsedResolvedBar) ChildWidgets() []t.Widget      { return b.Children }
func (b collapsedResolvedBar) WidgetID() string              { return "collapsed-" + b.threadID }
func (b collapsedResolvedBar) IsFocusable() bool             { return !b.app.editing.Peek() }
func (b collapsedResolvedBar) OnKey(t.KeyEvent) bool         { return false }
func (b collapsedResolvedBar) Keybinds() []t.Keybind {
	if b.app.editing.Get() {
		return nil
	}
	if _, discarding := b.app.activeDiscardThread(); discarding {
		return nil
	}
	xLabel := "reopen"
	if thread, ok := b.app.threadData(b.threadID); ok && isUntouchedGuideThread(b.app.review, thread) {
		xLabel = "unread"
	}
	return []t.Keybind{
		{Key: "enter", Name: "expand", Action: func() { b.app.toggleThreadExpanded(b.threadID) }},
		{Key: " ", Name: "expand", Hidden: true, Action: func() { b.app.toggleThreadExpanded(b.threadID) }},
		{Key: "e", Name: "reply", Action: func() { b.app.activeThread = b.threadID; b.app.beginReply() }},
		{Key: "x", Name: xLabel, Action: func() { b.app.activeThread = b.threadID; b.app.toggleResolved() }},
	}
}

type jumpableCollapsedBar struct {
	collapsedResolvedBar
}

func (b jumpableCollapsedBar) Build(t.BuildContext) t.Widget { return b }
func (b jumpableCollapsedBar) Jump() {
	if b.app.editing.Peek() {
		return
	}
	b.app.cursor = nil
	b.app.clearSelection()
	b.app.activeThread = b.threadID
	b.app.markThreadRead(b.threadID)
	b.app.syncReviewNavigator()
	b.app.bump()
}

// compactAnchorLabel formats a thread's code coordinates concisely for the
// comment box border header (e.g. "L4", "L4–5", "old L3", "old L4 → L4–5", "file").
func compactAnchorLabel(a ReviewAnchor) string {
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
		return fmt.Sprintf("old %s → %s", formatRange(a.Old.Start, a.Old.End), formatRange(a.New.Start, a.New.End))
	case "old":
		return "old " + formatRange(a.Start, a.End)
	default:
		return formatRange(a.Start, a.End)
	}
}

// messageDivider draws a subtle full-width horizontal rule centered vertically
// within its cell (U+2500 BOX DRAWINGS LIGHT HORIZONTAL) between thread messages.
type messageDivider struct {
	theme t.ThemeData
	click func(t.MouseEvent)
}

func (d messageDivider) Build(t.BuildContext) t.Widget { return d }
func (d messageDivider) OnClick(event t.MouseEvent) {
	if d.click != nil {
		d.click(event)
	}
}
func (d messageDivider) GetStyle() t.Style {
	return t.Style{Width: t.Flex(1), Height: t.Cells(1)}
}
func (d messageDivider) Render(ctx *t.RenderContext) {
	if ctx.Width <= 0 {
		return
	}
	color := d.theme.Surface.Blend(d.theme.TextDisabled, .42)
	ctx.DrawStyledText(0, 0, strings.Repeat("─", ctx.Width), t.Style{
		ForegroundColor: color,
		BackgroundColor: d.theme.Surface,
	})
}

// withCardClick returns a shallow copy of a non-interactive widget tree with
// click attached to its text and layout nodes, without mutating cached widgets.
func withCardClick(w t.Widget, click func(t.MouseEvent)) t.Widget {
	if click == nil || w == nil {
		return w
	}
	switch node := w.(type) {
	case t.Text:
		if node.Click == nil {
			node.Click = click
		}
		return node
	case t.Column:
		if node.Click == nil {
			node.Click = click
		}
		children := make([]t.Widget, len(node.Children))
		for i, ch := range node.Children {
			children[i] = withCardClick(ch, click)
		}
		node.Children = children
		return node
	case t.Row:
		if node.Click == nil {
			node.Click = click
		}
		children := make([]t.Widget, len(node.Children))
		for i, ch := range node.Children {
			children[i] = withCardClick(ch, click)
		}
		node.Children = children
		return node
	case t.Stack:
		if node.Click == nil {
			node.Click = click
		}
		children := make([]t.Widget, len(node.Children))
		for i, ch := range node.Children {
			children[i] = withCardClick(ch, click)
		}
		node.Children = children
		return node
	default:
		return w
	}
}

func messageAuthorColor(theme t.ThemeData, author string) t.Color {
	if author == localUser {
		return theme.Accent
	}
	return theme.Secondary
}

type reviewCardBody struct {
	t.Column
	collapsible bool
}

func (b reviewCardBody) Build(t.BuildContext) t.Widget { return b }
func (b reviewCardBody) ChildWidgets() []t.Widget      { return b.Children }
func (b reviewCardBody) PointerShapeAt(_, localY int) t.PointerShape {
	if b.collapsible && localY == 0 {
		return t.PointerPointer
	}
	return t.PointerInherit
}

type jumpableReviewCard struct {
	reviewCardBody
	app      *Aside
	threadID string
}

func (c jumpableReviewCard) Build(t.BuildContext) t.Widget { return c }
func (c jumpableReviewCard) Jump() {
	if c.app.editing.Peek() {
		return
	}
	c.app.focusComment(c.threadID)
}

type reviewCard struct {
	app       *Aside
	thread    ReviewThread
	connected bool
	stacked   bool
}

func (c reviewCard) WidgetID() string { return "thread-" + c.thread.ID }

func (thread ReviewThread) draftLabel() string {
	if thread.Submitted {
		if len(thread.drafts()) > 1 {
			return "replies"
		}
		return "reply"
	}
	return "comment"
}

func (thread ReviewThread) discardPrompt() string {
	if len(thread.drafts()) > 1 {
		return "Discard all pending replies?"
	}
	return "Discard this pending " + thread.draftLabel() + "?"
}

func (thread ReviewThread) discardWarning() string {
	if len(thread.drafts()) > 1 {
		return thread.discardPrompt() + " They have not been submitted and cannot be recovered."
	}
	return thread.discardPrompt() + " It has not been submitted and cannot be recovered."
}

func (c reviewCard) Build(ctx t.BuildContext) t.Widget {
	theme := ctx.Theme()
	thread, a := c.thread, c.thread.Anchor
	hasDraft := thread.hasDraft()
	status := strings.ToLower(thread.Status)
	statusToken := "$Info"
	if thread.Status == "resolved" {
		statusToken = "$Success"
	}
	if thread.PendingReopen {
		status = "reopen · pending"
		statusToken = "$Warning"
	}
	if hasDraft {
		status = "pending"
		if thread.Status == "resolved" || thread.PendingReopen {
			status = "reopen · pending"
		}
		statusToken = "$Warning"
	}
	focused := c.app.activeThread == thread.ID
	border := commentAnchorColor(theme, focused)
	kind := "Feedback"
	if thread.Kind == "finding" {
		kind = "Review finding"
	}
	if thread.Kind == "explanation" {
		kind = "Explanation"
	}
	stepIdx, stepTotal, step, wt, inWalkthrough := c.app.activeWalkthroughStepInfo(thread.ID)
	untouchedGuide := isUntouchedGuideThread(c.app.review, thread)
	guideDone := untouchedGuide && wt != nil && c.app.isWalkthroughStepDone(wt, thread)
	if c.app.isThreadCollapsed(thread) {
		return c.buildCollapsed(theme, border, focused)
	}
	outdated := a.Snapshot != c.app.review.Current
	canCollapse := thread.resolvedForDisplay() || guideDone
	collapsible := !c.app.editing.Get() && canCollapse
	focusClick := func(t.MouseEvent) {
		c.app.focusComment(thread.ID)
	}
	cardClick := func(event t.MouseEvent) {
		if collapsible && event.LocalY == 0 {
			c.app.toggleThreadExpanded(thread.ID)
			return
		}
		c.app.focusComment(thread.ID)
	}

	// Left-aligned border header: step/kind + compact line anchor.
	leftPrefix := ""
	if canCollapse {
		leftPrefix = "▾ "
	}
	leftTitle := fmt.Sprintf("[b $Text]%s%s[/] [$TextMuted]· %s[/]", leftPrefix, kind, compactAnchorLabel(a))
	if inWalkthrough {
		stepHeader := fmt.Sprintf("Step %d/%d", stepIdx+1, stepTotal)
		if t := strings.TrimSpace(step.Title); t != "" {
			stepHeader += " · " + escapeMarkup(singleLine(t))
		}
		if thread.Kind == "finding" {
			leftTitle = fmt.Sprintf("[b $Text]%s%s[/] [$Warning]· Finding[/] [$TextMuted]· %s[/]", leftPrefix, stepHeader, compactAnchorLabel(a))
		} else {
			leftTitle = fmt.Sprintf("[b $Text]%s%s[/] [$TextMuted]· %s[/]", leftPrefix, stepHeader, compactAnchorLabel(a))
		}
	}

	// Right-aligned border header tags: lowercase, non-bold.
	var rightParts []string
	if c.app.isThreadUnread(thread) {
		rightParts = append(rightParts, "[$Accent]● new[/]")
	}
	if outdated {
		rightParts = append(rightParts, "[$Warning]outdated[/]")
	}
	if untouchedGuide {
		if guideDone {
			rightParts = append(rightParts, "[$Success]done[/]")
		}
	} else {
		rightParts = append(rightParts, fmt.Sprintf("[%s]%s[/]", statusToken, status))
	}
	rightTitle := strings.Join(rightParts, "  ")

	children := []t.Widget{}
	// Original outdated code stays completely hidden until toggled with O.
	if outdated && !a.IsFile() && a.Quote != "" && c.app.shownOutdated[thread.ID] {
		origLabel := "Original code · snapshot " + shortID(a.Snapshot)
		if c.app.review.IsPR() {
			origLabel = fmt.Sprintf("Original code · Round %d", snapshotRound(c.app.review, a.Snapshot))
		}
		children = append(children,
			t.Text{Content: origLabel, Wrap: t.WrapSoft, Click: focusClick, Style: t.Style{Width: t.Flex(1), ForegroundColor: theme.TextMuted}},
			t.Text{Content: dedentText(safeText(a.Quote)), Wrap: t.WrapSoft, Click: focusClick, Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0), BackgroundColor: theme.Background, ForegroundColor: theme.TextMuted}},
			messageDivider{theme: theme, click: focusClick},
		)
	}
	editing := c.app.editing.Get() && c.app.activeThread == thread.ID && c.app.compose != composeNew
	messages := thread.Messages
	arrival := c.app.arrivalFor(thread.ID)
	fadeReplyOnly := arrival != nil && !arrival.fadeDone() && arrival.firstNewMessage > 0 && arrival.firstNewMessage < len(messages)
	var newReplyChildren []t.Widget
	for i, message := range messages {
		if editing && c.app.compose == composeEdit && (!thread.Submitted || message.Draft) {
			// Leave newer agent replies visible while revising the draft.
			continue
		}
		target := &children
		if fadeReplyOnly && i >= arrival.firstNewMessage {
			target = &newReplyChildren
		}
		if i > 0 {
			*target = append(*target, messageDivider{theme: theme, click: focusClick})
		}
		authorColor := messageAuthorColor(theme, message.Author)
		authorLine := t.Text{Content: safeText(message.Author), Click: focusClick, Style: t.Style{Width: t.Flex(1), Bold: true, ForegroundColor: authorColor}}
		if message.Draft {
			authorLine = t.Text{Spans: []t.Span{
				t.StyledSpan(safeText(message.Author), t.SpanStyle{Foreground: authorColor, Bold: true}),
				t.ColorSpan("  pending", theme.Warning),
			}, Click: focusClick, Style: t.Style{Width: t.Flex(1)}}
		}
		*target = append(*target,
			authorLine,
			withCardClick(markdownBody(message.Body, theme), focusClick),
		)
	}
	if len(newReplyChildren) > 0 {
		children = append(children, wrapArrivalCardContent(newReplyChildren, arrival, theme.Surface, focusClick)...)
	}
	if awaitingAgent(thread) {
		// Stands where the agent's reply will appear.
		awaiting := c.app.awaitingText("Awaiting agent reply…", theme.TextMuted, theme.Text)
		awaiting.Click = focusClick
		children = append(children, messageDivider{theme: theme, click: focusClick}, awaiting)
	}
	reply := func() {
		if c.app.editing.Peek() {
			return
		}
		c.app.activeThread = thread.ID
		c.app.beginReply()
	}
	resolve := func() {
		if c.app.editing.Peek() {
			return
		}
		c.app.activeThread = thread.ID
		c.app.toggleResolved()
	}
	resolveLabel := "Resolve"
	if untouchedGuide {
		if guideDone {
			resolveLabel = "Mark unread"
		} else {
			resolveLabel = "Mark done"
		}
	} else if thread.Status == "resolved" {
		resolveLabel = "Reopen"
	}
	disableCardButtons := c.app.editing.Get()
	actions := []t.Widget{
		shortcutButton{Button: t.Button{ID: "reply-" + thread.ID, Label: "Reply", DisableFocus: disableCardButtons, OnPress: reply, Style: t.Style{ForegroundColor: theme.Primary, BackgroundColor: theme.Surface}}, Shortcut: "e", Key: "e"},
		shortcutButton{Button: t.Button{ID: "resolve-" + thread.ID, Label: resolveLabel, DisableFocus: disableCardButtons, OnPress: resolve, Style: t.Style{ForegroundColor: theme.TextMuted, BackgroundColor: theme.Surface}}, Shortcut: "x", Key: "x"},
	}
	if untouchedGuide && inWalkthrough && !guideDone && stepIdx+1 < stepTotal {
		nextStep := func() {
			if c.app.editing.Peek() {
				return
			}
			c.app.activeThread = thread.ID
			c.app.nextThread(1)
		}
		actions = append(actions, shortcutButton{Button: t.Button{ID: "next-step-" + thread.ID, Label: "Next step", DisableFocus: disableCardButtons, OnPress: nextStep, Style: t.Style{ForegroundColor: theme.TextMuted, BackgroundColor: theme.Surface}}, Shortcut: "]", Key: "]"})
	}
	if canCollapse {
		collapse := func() { c.app.toggleThreadExpanded(thread.ID) }
		actions = append(actions, labelButton{Button: t.Button{ID: "collapse-" + thread.ID, Label: "Collapse", DisableFocus: disableCardButtons, OnPress: collapse, Style: t.Style{ForegroundColor: theme.TextMuted, BackgroundColor: theme.Surface}}})
	}
	if hasDraft {
		edit := func() {
			if c.app.editing.Peek() {
				return
			}
			c.app.activeThread = thread.ID
			c.app.beginEditDraft()
		}
		discard := func() {
			if c.app.editing.Peek() {
				return
			}
			c.app.activeThread = thread.ID
			c.app.discardDraft()
		}
		actions = []t.Widget{
			shortcutButton{Button: t.Button{ID: "edit-" + thread.ID, Label: "Edit", DisableFocus: disableCardButtons, OnPress: edit, Style: t.Style{ForegroundColor: theme.Primary, BackgroundColor: theme.Surface}}, Shortcut: "e", Key: "e"},
			shortcutButton{Button: t.Button{ID: "discard-" + thread.ID, Label: "Discard", DisableFocus: disableCardButtons, OnPress: discard, Style: t.Style{ForegroundColor: theme.TextMuted, BackgroundColor: theme.Surface}}, Shortcut: "x", Key: "x"},
		}
		if c.app.discarding == thread.ID {
			keep := func() { c.app.cancelDiscard() }
			actions = []t.Widget{
				shortcutButton{Button: t.Button{ID: "discard-confirm-" + thread.ID, Label: "Discard " + thread.draftLabel(), DisableFocus: disableCardButtons, OnPress: discard, Style: t.Style{ForegroundColor: theme.Error, BackgroundColor: theme.Surface, Bold: true}}, Shortcut: "x", Key: "x"},
				shortcutButton{Button: t.Button{ID: "discard-keep-" + thread.ID, Label: "Keep", DisableFocus: disableCardButtons, OnPress: keep, Style: t.Style{ForegroundColor: theme.TextMuted, BackgroundColor: theme.Surface}}, Shortcut: "Esc", Key: "escape"},
			}
		}
	}

	if editing {
		children = append(children, messageDivider{theme: theme, click: focusClick}, inlineComposer{app: c.app})
	} else if c.app.discarding == thread.ID {
		children = append(children, messageDivider{theme: theme, click: focusClick},
			t.Text{Content: thread.discardWarning(), Wrap: t.WrapSoft, Click: focusClick, Style: t.Style{Width: t.Flex(1), ForegroundColor: theme.Error}},
			t.Spacer{Height: t.Cells(1)},
			t.Row{Spacing: 2, Click: focusClick, Style: t.Style{Width: t.Flex(1)}, Children: actions})
	} else {
		children = append(children, t.Spacer{Height: t.Cells(1)})
		if hasDraft && !c.app.editing.Get() {
			submitBtn := shortcutButton{Button: t.Button{ID: "submit-" + thread.ID, Label: "Submit review", OnPress: c.app.exportFeedback, Style: t.Style{ForegroundColor: theme.Primary, BackgroundColor: theme.Surface}}, Shortcut: "f", Key: "f"}
			// Fit Edit, Discard, and Submit review on one row when the viewer has room.
			if c.app.wideViewer.Get() {
				actions = append(actions, submitBtn)
				children = append(children, t.Row{Spacing: 2, Click: focusClick, Style: t.Style{Width: t.Flex(1)}, Children: actions})
			} else {
				children = append(children, t.Row{Spacing: 2, Click: focusClick, Style: t.Style{Width: t.Flex(1)}, Children: actions}, submitBtn)
			}
		} else {
			children = append(children, t.Row{Spacing: 2, Click: focusClick, Style: t.Style{Width: t.Flex(1)}, Children: actions})
		}
	}
	if arrival != nil && !arrival.fadeDone() && arrival.firstNewMessage == 0 {
		children = wrapArrivalCardContent(children, arrival, theme.Surface, focusClick)
	}
	var surface t.ColorProvider = theme.Surface
	borderColor := arrivalBorderColor(theme, border, arrival)
	if arrival == nil {
		if editing {
			borderColor = c.app.cue.composerBorder(theme, border)
		} else if dispatchCue := c.app.dispatchCue(thread.ID); dispatchCue != nil {
			borderColor = fx.Ascent(dispatchCue, border, theme.Warning, theme.Info, theme)
			surface = fx.AscentWash(dispatchCue, theme.Surface, theme.Warning, theme.Info, theme)
		} else if c.app.cue.active(draftCue, thread.ID) && hasDraft {
			borderColor = c.app.cue.draftBorder(theme, border, thread.ID)
		}
	}
	var cardBorder t.Border
	if rightTitle != "" {
		cardBorder = t.TallBorder(borderColor, t.BorderTitleMarkup(leftTitle), t.BorderTitleRightMarkup(rightTitle))
	} else {
		cardBorder = t.TallBorder(borderColor, t.BorderTitleMarkup(leftTitle))
	}
	cardBody := reviewCardBody{
		Column: t.Column{
			ID:       "anchor-" + thread.ID,
			Click:    cardClick,
			Style:    t.Style{Width: t.Flex(1), Height: t.Auto, Padding: t.EdgeInsets{Left: 1, Right: 1, Top: 1}, Border: cardBorder, BackgroundColor: surface},
			Children: children,
		},
		collapsible: collapsible,
	}
	var card t.Widget = cardBody
	if !c.app.editing.Get() {
		card = jumpableReviewCard{reviewCardBody: cardBody, app: c.app, threadID: thread.ID}
	}
	if c.stacked {
		return cardFrame(theme, card, t.Spacer{Height: t.Cells(0)})
	}
	return c.app.anchorFrame(theme, card, a, focused, c.connected)
}

func (c reviewCard) buildCollapsed(theme t.ThemeData, border t.Color, focused bool) t.Widget {
	thread := c.thread
	var barBg t.ColorProvider = theme.Surface
	if focused {
		barBg = theme.Surface.Blend(theme.Primary, .14)
	}
	barBg, badgeFg := c.app.cue.resolvedColors(theme, barBg, thread.ID)
	author := ""
	if len(thread.Messages) > 0 {
		author = safeText(thread.Messages[0].Author)
	}
	summary := reviewEntrySummary(thread)
	kindColor := theme.TextMuted
	if focused {
		kindColor = theme.Text
	}
	stepIdx, stepTotal, step, _, inWalkthrough := c.app.activeWalkthroughStepInfo(thread.ID)
	untouchedGuide := isUntouchedGuideThread(c.app.review, thread)
	heading := reviewEntryKind(thread)
	if inWalkthrough {
		heading = fmt.Sprintf("Step %d/%d", stepIdx+1, stepTotal)
		if title := strings.TrimSpace(step.Title); title != "" {
			heading += " · " + singleLine(title)
		}
	}
	spans := []t.Span{
		t.StyledSpan("▸ ", t.SpanStyle{Foreground: border, Bold: focused}),
		t.StyledSpan(heading, t.SpanStyle{Foreground: kindColor, Bold: focused}),
		t.ColorSpan(" · "+thread.Anchor.Label(), border),
	}
	if author != "" && !untouchedGuide {
		spans = append(spans, t.ColorSpan(" · "+author, theme.Secondary))
	}
	if summary != "" && (!inWalkthrough || strings.TrimSpace(step.Title) == "") {
		spans = append(spans, t.ColorSpan(": "+summary, theme.TextMuted))
	}
	badgeText := " RESOLVED "
	if untouchedGuide {
		badgeText = " DONE "
	}
	expand := func(t.MouseEvent) { c.app.toggleThreadExpanded(thread.ID) }
	bar := collapsedResolvedBar{
		Row: t.Row{
			Click: expand,
			Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsets{Right: 1}, BackgroundColor: barBg, Pointer: t.PointerPointer},
			Children: []t.Widget{
				t.Text{Content: commentBoxLeftEdge, Click: expand, Style: t.Style{ForegroundColor: border, BackgroundColor: theme.Background, Reverse: true}},
				t.Spacer{Width: t.Cells(1)},
				ellipsisText{Text: t.Text{ID: "anchor-" + thread.ID, Spans: spans, Click: expand, Style: t.Style{Width: t.Flex(1)}}},
				t.Spacer{Width: t.Cells(1)},
				t.Text{Content: badgeText, Click: expand, Style: t.Style{Bold: true, ForegroundColor: badgeFg, BackgroundColor: theme.Background}},
			},
		},
		app:      c.app,
		threadID: thread.ID,
	}
	var barWidget t.Widget = bar
	if !c.app.editing.Get() {
		barWidget = jumpableCollapsedBar{collapsedResolvedBar: bar}
	}
	return cardFrame(theme, barWidget, t.Spacer{Height: t.Cells(0)})
}

// composerHeight auto-grows the comment TextArea between 3 and 12 text lines
// based on current text and available width.
func (a *Aside) composerHeight() int {
	// Subscribe to Content so typing/newlines trigger a rebuild of the composer.
	graphemes := a.editor.Content.Get()
	innerWidth := a.reviewViewportWidth - 6
	if innerWidth < 24 {
		innerWidth = 60
	}
	lines := 1
	col := 0
	for _, g := range graphemes {
		if g == "\n" {
			lines++
			col = 0
			continue
		}
		w := ansi.StringWidth(g)
		col += w
		if col > innerWidth {
			lines++
			col = w
		}
	}
	contentRows := clampInt(lines, 3, 12)
	return contentRows
}

// composerHasFocus reports whether keys reach the open composer. A click on
// the diff or the sidebar moves focus out of it while it stays open.
func composerHasFocus(ctx t.BuildContext) bool {
	focused, ok := ctx.Focused().(t.Identifiable)
	if !ok {
		return true
	}
	switch focused.WidgetID() {
	case editorID, "aside-save-comment", "aside-cancel-comment":
		return true
	}
	return false
}

// awaitingAgent reports whether the user's submitted feedback on a thread is
// the latest word on it: the same threads userFeedback hands to agents.
func awaitingAgent(thread ReviewThread) bool {
	if !thread.Submitted || len(thread.Messages) == 0 {
		return false
	}
	visible := submittedThread(thread)
	return visible.Status != "resolved" && len(visible.Messages) > 0 && visible.lastActor() == localUser
}

// syncAwaitingShimmer runs the shared shimmer only while a thread of the
// review on screen awaits an agent. Called from bump, never from Build.
func (a *Aside) syncAwaitingShimmer() {
	waiting := false
	if !a.reducedMotion && a.review != nil {
		for _, thread := range a.review.Threads {
			if awaitingAgent(thread) {
				waiting = true
				break
			}
		}
	}
	switch {
	case waiting && !a.awaitingShimmer.IsRunning():
		a.awaitingShimmer.Start()
	case !waiting && a.awaitingShimmer.IsRunning():
		a.awaitingShimmer.Stop()
	}
}

// awaitingText is a label whose highlight sweeps while the shimmer runs.
func (a *Aside) awaitingText(content string, base, highlight t.Color) t.Text {
	return t.Text{Content: content, Style: t.Style{ForegroundColor: t.Shimmer{State: a.awaitingShimmer, Base: base, Highlight: highlight}}}
}

// inlineComposer is shared by new code comments and replies within a thread.
// It owns focus and actions, while its parent supplies the surrounding context.
type inlineComposer struct {
	app        *Aside
	standalone bool
}

func (c inlineComposer) WidgetID() string { return "aside-inline-composer" }
func (c inlineComposer) Build(ctx t.BuildContext) t.Widget {
	a, theme := c.app, ctx.Theme()
	label, saveLabel := "Reply", "Add reply"
	if a.compose == composeEdit {
		label, saveLabel = "Edit pending comment", "Save"
		if len(a.draftBase) > 1 {
			label = "Review pending replies · save as one reply"
		} else if len(a.draftBase) == 1 && a.draftBase[0].Draft {
			label = "Edit pending reply"
		}
	}
	if c.standalone {
		label = "New comment · " + a.pending.Label()
		saveLabel = "Add comment"
	}
	scrollStep := max(1, a.reviewViewportHeight/2)
	if scrollStep < 4 {
		scrollStep = 6
	}
	children := []t.Widget{}
	if !c.standalone {
		children = append(children, t.Text{Content: label, Wrap: t.WrapSoft, Style: t.Style{Width: t.Flex(1), Bold: true, ForegroundColor: theme.Primary}})
	}
	editorBg := theme.Surface.Blend(theme.Background, .28)
	children = append(children,
		t.TextArea{ID: editorID, State: a.editor, Style: t.Style{Width: t.Flex(1), Height: t.Cells(a.composerHeight()), Padding: t.EdgeInsetsXY(1, 0), BackgroundColor: editorBg}, Placeholder: "Write feedback…", ExtraKeybinds: []t.Keybind{
			{Key: "ctrl+s", Name: "save draft", Hidden: a.editor.ReadOnly.Get(), Action: a.saveComment},
			{Key: "ctrl+enter", Name: "add & submit", Hidden: a.editor.ReadOnly.Get(), Action: a.saveAndSubmitComment},
			{Key: "ctrl+u", Name: "scroll diff", Action: func() { a.scroll.ScrollUp(scrollStep) }},
			{Key: "ctrl+d", Name: "scroll diff", Action: func() { a.scroll.ScrollDown(scrollStep) }},
			{Key: "escape", Name: "cancel", Hidden: a.editor.ReadOnly.Get(), Action: a.cancelComment},
			{Key: "pgup", Name: "Scroll diff up", Hidden: true, Action: func() { a.scroll.ScrollUp(scrollStep) }},
			{Key: "pgdown", Name: "Scroll diff down", Hidden: true, Action: func() { a.scroll.ScrollDown(scrollStep) }},
		}},
		t.Spacer{Height: t.Cells(1)},
	)
	save := shortcutButton{Button: t.Button{ID: "aside-save-comment", Label: saveLabel, OnPress: a.saveComment, Variant: t.ButtonPrimary}, Shortcut: "Ctrl+S", Key: "ctrl+s"}
	if a.editor.ReadOnly.Get() {
		children = append(children, t.Text{Content: "Saving…", Style: t.Style{ForegroundColor: theme.TextMuted}})
	} else if composerHasFocus(ctx) {
		children = append(children, t.Row{Spacing: 2, Style: t.Style{Width: t.Flex(1)}, Children: []t.Widget{
			save,
			shortcutButton{Button: t.Button{ID: "aside-cancel-comment", Label: "Cancel", OnPress: a.cancelComment}, Shortcut: "Esc", Key: "escape"},
		}})
	} else {
		// Esc cannot cancel from outside the composer: there it brings focus
		// back, so a stray press never discards text. Cancel stays clickable.
		children = append(children, t.Row{Spacing: 2, Style: t.Style{Width: t.Flex(1)}, Children: []t.Widget{
			save,
			labelButton{Button: t.Button{ID: "aside-cancel-comment", Label: "Cancel", OnPress: a.cancelComment}},
			t.Text{Spans: []t.Span{t.ColorSpan("Esc", theme.Text), t.ColorSpan(" to edit", theme.TextMuted)}, Click: func(t.MouseEvent) { a.refocusComposer() }},
		}})
	}
	content := t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Children: children}
	var child t.Widget = content
	if c.standalone {
		title := fmt.Sprintf("[b $Primary]New comment[/] [$TextMuted]· %s[/]", compactAnchorLabel(a.pending))
		child = a.anchorFrame(theme, t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto, Padding: t.EdgeInsets{Left: 1, Right: 1, Top: 1}, BackgroundColor: theme.Surface, Border: t.TallBorder(a.cue.composerBorder(theme, theme.Primary), t.BorderTitleMarkup(title))}, Children: []t.Widget{content}}, a.pending, true, true)
	}
	return t.FocusTrap{ID: "aside-compose-trap", Active: true, Child: child}
}

func (c inlineComposer) Keybinds() []t.Keybind {
	if c.app.editor.ReadOnly.Get() {
		return nil
	}
	scrollStep := max(1, c.app.reviewViewportHeight/2)
	if scrollStep < 4 {
		scrollStep = 6
	}
	return []t.Keybind{
		{Key: "ctrl+s", Name: "save draft", Action: c.app.saveComment},
		{Key: "ctrl+enter", Name: "add & submit", Action: c.app.saveAndSubmitComment},
		{Key: "ctrl+u", Name: "scroll diff", Action: func() { c.app.scroll.ScrollUp(scrollStep) }},
		{Key: "ctrl+d", Name: "scroll diff", Action: func() { c.app.scroll.ScrollDown(scrollStep) }},
		{Key: "escape", Name: "cancel", Action: c.app.cancelComment},
	}
}

// When focus is anywhere in a thread's action area, shortcuts belong to that
// thread. During composition, plain letters must remain text input.
func (c reviewCard) Keybinds() []t.Keybind {
	if c.app.editing.Get() {
		return nil
	}
	activate := func(action func()) func() { return func() { c.app.activeThread = c.thread.ID; action() } }
	if c.app.discarding == c.thread.ID && c.thread.hasDraft() {
		return []t.Keybind{
			{Key: "x", Name: "confirm discard", Action: activate(c.app.discardDraft)},
			{Key: "escape", Name: "keep", Action: func() { c.app.cancelDiscard() }},
			{Key: "e", Name: "edit", Hidden: true, Action: activate(c.app.replyOrEdit)},
		}
	}
	editLabel, actionLabel := c.app.threadActionLabels(c.thread)
	keys := []t.Keybind{
		{Key: "e", Name: editLabel, Action: activate(c.app.replyOrEdit)},
		{Key: "x", Name: actionLabel, Action: activate(c.app.resolveOrDiscard)},
	}
	if c.thread.Anchor.Snapshot != c.app.review.Current && !c.thread.Anchor.IsFile() && c.thread.Anchor.Quote != "" {
		lbl := "old code"
		if c.app.shownOutdated[c.thread.ID] {
			lbl = "hide old"
		}
		keys = append(keys, t.Keybind{Key: "O", Name: lbl, Action: activate(c.app.toggleOutdatedCode)})
	}
	return keys
}
