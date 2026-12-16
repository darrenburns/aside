package app

import (
	"fmt"
	"slices"
	"sort"

	t "github.com/darrenburns/terma"
)

// diffCursor is the keyboard position in the active file: a whole hunk, or a
// line that shift can extend from Anchor. Anchor and Head index the rendered
// file for navigation. Their source lines survive changes to folded context.
type diffCursor struct {
	Path, Snapshot, CompareFrom string
	Mode                        DiffLayoutMode
	Anchor, Head                int
	anchorLine, headLine        cursorLine
	moveSide                    string // The side of a split row reached by following a move.
	revision                    int    // Review revision these rendered rows belong to.
}

// A split replacement identifies both lines. Zero denotes a missing side.
type cursorLine struct{ old, new int }

func (a *Aside) cursorLineAt(row int) cursorLine {
	var line cursorLine
	if a.displayMode() == DiffLayoutSideBySide {
		if a.fileSplit != nil && row >= 0 && row < len(a.fileSplit.Rows) {
			r := a.fileSplit.Rows[row]
			if r.Left != nil {
				line.old = r.Left.LineNumber
			}
			if r.Right != nil {
				line.new = r.Right.LineNumber
			}
		}
	} else if a.fileUnified != nil && row >= 0 && row < len(a.fileUnified.Lines) {
		r := a.fileUnified.Lines[row]
		line = cursorLine{r.OldLine, r.NewLine}
	}
	return line
}

func (a *Aside) newCursor(anchor, head int) *diffCursor {
	return &diffCursor{
		Path: a.active, Snapshot: a.review.Current, CompareFrom: a.compareFrom, Mode: a.displayMode(), revision: a.review.Revision,
		Anchor: anchor, Head: head, anchorLine: a.cursorLineAt(anchor), headLine: a.cursorLineAt(head),
	}
}

// Resolve the endpoints independently so extending a reverse selection keeps
// moving the same end. Never substitute a nearby row for a missing line.
func (a *Aside) remapCursor() {
	if !a.cursorValid() {
		return
	}
	c := a.cursor
	resolve := func(row int, line cursorLine) (int, bool) {
		if line == (cursorLine{}) {
			return 0, false
		}
		if a.cursorLineAt(row) == line {
			return row, true
		}
		side, target := "new", line.new
		if target == 0 {
			side, target = "old", line.old
		}
		row, exact := a.findFileRowForLine(side, target)
		return row, exact && a.cursorLineAt(row) == line
	}
	anchor, okAnchor := resolve(c.Anchor, c.anchorLine)
	head, okHead := resolve(c.Head, c.headLine)
	if !okAnchor || !okHead {
		a.cursor = nil
		return
	}
	c.revision = a.review.Revision
	if anchor != c.Anchor || head != c.Head {
		c.Anchor, c.Head = anchor, head
		a.pendingCursorReveal = true
	}
}

type diffRow struct {
	Header  bool // a hunk header or other row without source lines
	Changed bool
}

// Code rows and hunk boundaries are fixed until setSections replaces the
// displayed model. Build the index only when keyboard navigation starts.
type cursorIndex struct {
	rows  []diffRow
	hunks [][2]int
}

func (a *Aside) cursorIndex() ([]diffRow, [][2]int) {
	if a.navigation == nil {
		rows := a.diffRows()
		a.navigation = &cursorIndex{rows: rows, hunks: diffHunks(rows)}
	}
	return a.navigation.rows, a.navigation.hunks
}

func (a *Aside) diffRows() []diffRow {
	if a.displayMode() == DiffLayoutSideBySide {
		if a.fileSplit == nil {
			return nil
		}
		rows := make([]diffRow, len(a.fileSplit.Rows))
		for i, row := range a.fileSplit.Rows {
			r := diffRow{Header: row.Shared != nil || (row.Left == nil && row.Right == nil)}
			r.Changed = (row.Left != nil && row.Left.Kind == RenderedLineRemove) || (row.Right != nil && row.Right.Kind == RenderedLineAdd)
			rows[i] = r
		}
		return rows
	}
	if a.fileUnified == nil {
		return nil
	}
	rows := make([]diffRow, len(a.fileUnified.Lines))
	for i, line := range a.fileUnified.Lines {
		rows[i] = diffRow{Header: line.OldLine == 0 && line.NewLine == 0, Changed: line.Kind == RenderedLineAdd || line.Kind == RenderedLineRemove}
	}
	return rows
}

// diffHunks returns the first and last code rows of each hunk.
func diffHunks(rows []diffRow) [][2]int {
	var hunks [][2]int
	start := -1
	for i, row := range rows {
		if row.Header {
			if start >= 0 {
				hunks = append(hunks, [2]int{start, i - 1})
			}
			start = -1
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		hunks = append(hunks, [2]int{start, len(rows) - 1})
	}
	return hunks
}

// hunkAt returns the hunk containing row, or the next one after it.
func hunkAt(hunks [][2]int, row int) int {
	return min(len(hunks)-1, sort.Search(len(hunks), func(i int) bool { return row <= hunks[i][1] }))
}

func firstChangedRow(rows []diffRow, hunk [2]int) int {
	for i := hunk[0]; i <= hunk[1]; i++ {
		if rows[i].Changed {
			return i
		}
	}
	return hunk[0]
}

func (a *Aside) cursorValid() bool {
	c := a.cursor
	return c != nil && c.Path == a.active && c.Snapshot == a.review.Current && c.CompareFrom == a.compareFrom && c.Mode == a.displayMode()
}

// cursorRows continues from the keyboard cursor, or from the latest mouse
// selection when the mouse moved it (which clears the keyboard cursor).
func (a *Aside) cursorRows() (anchor, head int, ok bool) {
	if a.cursorValid() {
		return a.cursor.Anchor, a.cursor.Head, true
	}
	if track, start, end, ok := a.normalizedFileSelection(); ok && track != DiffSelectionTrackNone {
		return start.Row, end.Row, true
	}
	return 0, 0, false
}

func (a *Aside) moveCursor(delta int, extend bool) {
	if a.editing.Peek() {
		return
	}
	if a.showingBinaryPlaceholder() {
		if delta > 0 {
			a.scroll.ScrollDown(1)
		} else if delta < 0 {
			a.scroll.ScrollUp(1)
		}
		return
	}
	rows, hunks := a.cursorIndex()
	if len(hunks) == 0 {
		a.notifyInfo("No changes to navigate in this file")
		return
	}
	anchor, head, ok := a.cursorRows()
	if extend {
		a.lineCursor = true
	}
	if !a.lineCursor {
		target := hunkAt(hunks, a.firstVisibleRow())
		if ok {
			current := hunkAt(hunks, min(anchor, head))
			target = current
			if anchor == hunks[current][0] && head == hunks[current][1] {
				target = clampInt(current+delta, 0, len(hunks)-1)
			}
		}
		a.setCursor(hunks[target][0], hunks[target][1])
		return
	}
	if !ok {
		row := firstChangedRow(rows, hunks[hunkAt(hunks, a.firstVisibleRow())])
		a.setCursor(row, row)
		return
	}
	next := head
	for step := head + delta; step >= 0 && step < len(rows); step += delta {
		if !rows[step].Header {
			next = step
			break
		}
	}
	if extend {
		a.setCursor(anchor, next)
	} else {
		a.setCursor(next, next)
	}
}

func (a *Aside) toggleCursorMode() {
	if a.editing.Peek() || a.revealLargeDiff() {
		return
	}
	if a.cursor == nil && a.activeThread != "" {
		if thread, ok := a.activeThreadData(); ok && thread.resolvedForDisplay() {
			a.toggleThreadExpanded(thread.ID)
			return
		}
	}
	if a.showingBinaryPlaceholder() {
		a.beginFileComment()
		return
	}
	rows, hunks := a.cursorIndex()
	if len(hunks) == 0 {
		a.notifyInfo("No changes to navigate in this file")
		return
	}
	anchor, head, ok := a.cursorRows()
	h := hunkAt(hunks, a.firstVisibleRow())
	if ok {
		h = hunkAt(hunks, min(anchor, head))
	}
	a.lineCursor = !a.lineCursor
	if a.lineCursor {
		row := firstChangedRow(rows, hunks[h])
		a.setCursor(row, row)
		return
	}
	a.setCursor(hunks[h][0], hunks[h][1])
}

// cursorEscape steps out of the line cursor first, then clears the cursor.
func (a *Aside) cursorEscape() {
	if a.lineCursor && a.cursorValid() {
		a.toggleCursorMode()
		return
	}
	a.cursor = nil
	a.escape()
}

func (a *Aside) setCursor(anchor, head int) {
	// Keyboard navigation takes precedence over a stationary pointer.
	if a.view != nil && a.view.moveHover.IsValid() {
		a.view.moveHover.Set(nil)
	}
	a.cursor = a.newCursor(anchor, head)
	a.applyCursor()
	// Selecting rows does not move any code, so the last layout still places
	// them: scroll now, in the same frame as the move. Code that has not been
	// laid out yet is revealed after its layout instead.
	if offset, ok := a.cursorRevealOffset(); ok {
		// The footer and code widgets subscribe to the selection signals.
		// Terma can retain the sidebar and comment cards on a cursor move.
		a.scroll.Offset.Set(offset)
		a.pendingCursorReveal = false
	} else {
		a.pendingCursorReveal = true
		a.bump()
	}
}

// applyCursor projects the cursor onto every code section it spans, keeping
// a.view on the focused section so scrolling reveals the active end.
func (a *Aside) applyCursor() {
	if a.editing.Peek() || !a.cursorValid() {
		return
	}
	c := a.cursor
	lo, hi := min(c.Anchor, c.Head), max(c.Anchor, c.Head)
	focus := c.Head
	if !a.lineCursor {
		focus = lo
	}
	for _, section := range a.sections {
		if section.Code == nil {
			continue
		}
		n := a.sectionRowCount(section)
		if focus >= section.Start && focus < section.Start+n {
			a.view = section.Code
			break
		}
	}
	a.applyFileSelection(
		DiffSelectionTrackLines,
		DiffSelectionPoint{Row: lo, Lane: DiffSelectionLaneLines},
		DiffSelectionPoint{Row: hi, Lane: DiffSelectionLaneLines},
		!a.lineCursor,
	)
}

func (a *Aside) sectionRowCount(section reviewSection) int {
	if a.displayMode() == DiffLayoutSideBySide {
		return len(section.Code.SideBySide.Peek().Rows)
	}
	return len(section.Code.Rendered.Peek().Lines)
}

// sectionWrapOffsets returns prefix-sum visual row offsets for a code section.
// When hard wrap is off, offsets[i] == i, so nil is returned as a sentinel.
func (a *Aside) sectionWrapOffsets(section reviewSection, width int) []int {
	if !a.hardWrap.Peek() {
		return nil
	}
	if a.displayMode() == DiffLayoutSideBySide {
		split := section.Code.SideBySide.Peek()
		panes := sideBySidePaneLayout(width, split, a.hideSigns.Peek(), a.diffRatio.Peek())
		return section.Code.splitWrapPrefixSums(split, width, a.hideSigns.Peek(), a.diffRatio.Peek(), panes)
	}
	rendered := section.Code.Rendered.Peek()
	wrap := max(1, width-renderedGutterWidth(rendered, a.hideSigns.Peek()))
	return section.Code.unifiedWrapPrefixSums(rendered, wrap)
}

// sectionRowHeights measures each row of a code section as laid out, including
// wrapped continuation rows, reusing cached wrap prefix sums.
func (a *Aside) sectionRowHeights(section reviewSection, width int) []int {
	n := a.sectionRowCount(section)
	heights := make([]int, n)
	offsets := a.sectionWrapOffsets(section, width)
	if offsets == nil {
		for i := range heights {
			heights[i] = 1
		}
		return heights
	}
	for i := 0; i < n && i+1 < len(offsets); i++ {
		heights[i] = offsets[i+1] - offsets[i]
	}
	return heights
}

// firstVisibleRow is the file row at the top of the viewport, where keyboard
// navigation starts when there is no cursor yet.
func (a *Aside) firstVisibleRow() int {
	top := a.scroll.Offset.Peek()
	for _, section := range a.sections {
		if section.Code == nil {
			continue
		}
		bounds, ok := a.codeBounds[section.Code]
		if !ok || bounds.Y+bounds.Height <= top {
			continue
		}
		rel := max(0, top-bounds.Y)
		offsets := a.sectionWrapOffsets(section, bounds.Width)
		if offsets == nil {
			return section.Start + min(rel, max(0, a.sectionRowCount(section)-1))
		}
		if idx, _, ok := lookupWrapOffset(offsets, rel); ok {
			return section.Start + idx
		}
		return section.Start + max(0, a.sectionRowCount(section)-1)
	}
	return 0
}

// revealCursor handles a cursor set before its code was laid out (a new file,
// or sections rebuilt by a comment). Layout has already fixed this frame's
// scroll position, so the scroll is dispatched to take effect in the next one.
func (a *Aside) revealCursor() {
	if !a.pendingCursorReveal {
		return
	}
	if !a.cursorValid() {
		a.pendingCursorReveal = false
		return
	}
	offset, ok := a.cursorRevealOffset()
	if !ok {
		return
	}
	a.pendingCursorReveal = false
	t.Dispatch(func() { a.scroll.Offset.Set(offset) })
}

// cursorRevealOffset is the scroll offset that shows the selected rows with a
// little context around them; a hunk taller than the viewport shows its start.
// It needs the selected section's measured bounds from the latest layout.
func (a *Aside) cursorRevealOffset() (int, bool) {
	height := a.reviewViewportHeight
	var section *reviewSection
	for i := range a.sections {
		if a.sections[i].Code != nil && a.sections[i].Code == a.view {
			section = &a.sections[i]
		}
	}
	if section == nil || height <= 0 {
		return 0, false
	}
	bounds, ok := a.codeBounds[section.Code]
	start, end, selected := section.Code.SelectedRows()
	if !ok || !selected {
		return 0, false
	}
	top, bottom := bounds.Y, bounds.Y
	offsets := a.sectionWrapOffsets(*section, bounds.Width)
	if offsets == nil {
		top = bounds.Y + start
		bottom = bounds.Y + end + 1
	} else if start < len(offsets) && end+1 < len(offsets) {
		top = bounds.Y + offsets[start]
		bottom = bounds.Y + offsets[end+1]
	}
	margin := min(3, height/4)
	offset := a.scroll.Offset.Peek()
	switch {
	case bottom-top > height-2*margin:
		offset = top - margin
	case top < offset+margin:
		offset = top - margin
	case bottom > offset+height-margin:
		offset = bottom - height + margin
	}
	return clampInt(offset, 0, max(0, a.reviewContentHeight-height)), true
}

// Keybinds belong to the focused diff content, ahead of the scroll container
// that would otherwise treat these keys as plain scrolling.
func (a *Aside) cursorKeybinds() []t.Keybind {
	if a.editing.Get() {
		return nil
	}
	if _, ok := a.activeDiscardThread(); ok {
		return []t.Keybind{
			{Key: "x", Name: "confirm discard", Action: a.discardDraft},
			{Key: "escape", Name: "keep", Action: func() { a.cancelDiscard() }},
		}
	}
	if a.largeDiffHidden(a.files[a.active]) {
		return []t.Keybind{
			{Key: "enter", Name: "show diff", Action: func() { a.revealLargeDiff() }},
		}
	}
	if a.showingBinaryPlaceholder() {
		return []t.Keybind{
			{Key: "down", Name: "Scroll down", Hidden: true, Action: func() { a.moveCursor(1, false) }},
			{Key: "j", Name: "Scroll down", Hidden: true, Action: func() { a.moveCursor(1, false) }},
			{Key: "up", Name: "Scroll up", Hidden: true, Action: func() { a.moveCursor(-1, false) }},
			{Key: "k", Name: "Scroll up", Hidden: true, Action: func() { a.moveCursor(-1, false) }},
			{Key: "enter", Name: "Comment on file", Hidden: true, Action: a.toggleCursorMode},
		}
	}
	_, hunks := a.cursorIndex()
	if len(hunks) == 0 {
		return nil
	}
	binds := a.navigationKeybinds()
	if move := a.selectedMove(); move.block != nil {
		target := move.target()
		binds = slices.Insert(binds, 1, t.Keybind{Key: "%", Name: fmt.Sprintf("jump to %s L%d", target.Side, target.Line), Action: a.followMove})
	}
	return binds
}

func (a *Aside) navigationKeybinds() []t.Keybind {
	if _, err := a.selectionAnchor(); err == nil {
		if a.cursorValid() && a.lineCursor {
			return []t.Keybind{
				{Key: "c", Name: "comment", Action: a.beginComment},
				{Key: "shift+up", Name: "extend", Action: func() { a.moveCursor(-1, true) }},
				{Key: "shift+down", Name: "extend", Action: func() { a.moveCursor(1, true) }},
				{Key: "enter", Name: "hunks", Action: a.toggleCursorMode},
				{Key: "y", Name: "copy", Action: a.copySelectionOrPath},
				{Key: "escape", Name: "back", Action: a.cursorEscape},
				{Key: "down", Name: "Next line", Hidden: true, Action: func() { a.moveCursor(1, false) }},
				{Key: "j", Name: "Next line", Hidden: true, Action: func() { a.moveCursor(1, false) }},
				{Key: "up", Name: "Previous line", Hidden: true, Action: func() { a.moveCursor(-1, false) }},
				{Key: "k", Name: "Previous line", Hidden: true, Action: func() { a.moveCursor(-1, false) }},
			}
		}
		if a.cursorValid() {
			return []t.Keybind{
				{Key: "c", Name: "comment", Action: a.beginComment},
				{Key: "enter", Name: "lines", Action: a.toggleCursorMode},
				{Key: "y", Name: "copy", Action: a.copySelectionOrPath},
				{Key: "escape", Name: "clear", Action: a.cursorEscape},
				{Key: "down", Name: "Next hunk", Hidden: true, Action: func() { a.moveCursor(1, false) }},
				{Key: "j", Name: "Next hunk", Hidden: true, Action: func() { a.moveCursor(1, false) }},
				{Key: "up", Name: "Previous hunk", Hidden: true, Action: func() { a.moveCursor(-1, false) }},
				{Key: "k", Name: "Previous hunk", Hidden: true, Action: func() { a.moveCursor(-1, false) }},
				{Key: "shift+down", Name: "Extend selection down", Hidden: true, Action: func() { a.moveCursor(1, true) }},
				{Key: "shift+up", Name: "Extend selection up", Hidden: true, Action: func() { a.moveCursor(-1, true) }},
			}
		}
		return []t.Keybind{
			{Key: "c", Name: "comment", Action: a.beginComment},
			{Key: "y", Name: "copy", Action: a.copySelectionOrPath},
			{Key: "escape", Name: "clear", Action: a.cursorEscape},
			{Key: "down", Name: "Next hunk", Hidden: true, Action: func() { a.moveCursor(1, false) }},
			{Key: "j", Name: "Next hunk", Hidden: true, Action: func() { a.moveCursor(1, false) }},
			{Key: "up", Name: "Previous hunk", Hidden: true, Action: func() { a.moveCursor(-1, false) }},
			{Key: "k", Name: "Previous hunk", Hidden: true, Action: func() { a.moveCursor(-1, false) }},
			{Key: "shift+down", Name: "Extend selection down", Hidden: true, Action: func() { a.moveCursor(1, true) }},
			{Key: "shift+up", Name: "Extend selection up", Hidden: true, Action: func() { a.moveCursor(-1, true) }},
			{Key: "enter", Name: "Hunks/lines", Hidden: true, Action: a.toggleCursorMode},
		}
	}
	hideHunks := a.activeThread != ""
	enterLabel, enterHidden := "Hunks/lines", true
	if a.cursor == nil && a.activeThread != "" {
		if thread, ok := a.activeThreadData(); ok && thread.resolvedForDisplay() && a.isThreadCollapsed(thread) {
			enterLabel, enterHidden = "expand", false
		}
	}
	escLabel, escHidden := a.escapeHint()
	return []t.Keybind{
		{Key: "j", Name: "hunks", Hidden: hideHunks, Action: func() { a.moveCursor(1, false) }},
		{Key: "k", Name: "hunks", Hidden: hideHunks, Action: func() { a.moveCursor(-1, false) }},
		{Key: "down", Name: "Next hunk", Hidden: true, Action: func() { a.moveCursor(1, false) }},
		{Key: "up", Name: "Previous hunk", Hidden: true, Action: func() { a.moveCursor(-1, false) }},
		{Key: "shift+down", Name: "Extend selection down", Hidden: true, Action: func() { a.moveCursor(1, true) }},
		{Key: "shift+up", Name: "Extend selection up", Hidden: true, Action: func() { a.moveCursor(-1, true) }},
		{Key: "enter", Name: enterLabel, Hidden: enterHidden, Action: a.toggleCursorMode},
		{Key: "escape", Name: escLabel, Hidden: escHidden, Action: a.cursorEscape},
	}
}
