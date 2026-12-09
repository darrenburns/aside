package app

import (
	"fmt"

	t "github.com/darrenburns/terma"
)

// diffCursor is the keyboard position in the active file: a whole hunk, or a
// line that shift can extend from Anchor. Rows index the whole file in the
// current layout rather than one code section, so the cursor survives comment
// cards re-splitting the code and store updates rebuilding it.
type diffCursor struct {
	Path, Snapshot string
	Mode           DiffLayoutMode
	Anchor, Head   int
}

type diffRow struct {
	Header  bool // a hunk header or other row without source lines
	Changed bool
}

func (a *Aside) diffRows() []diffRow {
	var rows []diffRow
	if a.displayMode() == DiffLayoutSideBySide {
		if a.fileSplit == nil {
			return nil
		}
		for _, row := range a.fileSplit.Rows {
			r := diffRow{Header: row.Shared != nil || (row.Left == nil && row.Right == nil)}
			r.Changed = (row.Left != nil && row.Left.Kind == RenderedLineRemove) || (row.Right != nil && row.Right.Kind == RenderedLineAdd)
			rows = append(rows, r)
		}
		return rows
	}
	if a.fileUnified == nil {
		return nil
	}
	for _, line := range a.fileUnified.Lines {
		rows = append(rows, diffRow{Header: line.OldLine == 0 && line.NewLine == 0, Changed: line.Kind == RenderedLineAdd || line.Kind == RenderedLineRemove})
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
	for i, h := range hunks {
		if row <= h[1] {
			return i
		}
	}
	return len(hunks) - 1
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
	return c != nil && c.Path == a.active && c.Snapshot == a.review.Current && c.Mode == a.displayMode()
}

// cursorRows continues from the keyboard cursor, or from the latest mouse
// selection when the mouse moved it (which clears the keyboard cursor).
func (a *Aside) cursorRows() (anchor, head int, ok bool) {
	if a.cursorValid() {
		return a.cursor.Anchor, a.cursor.Head, true
	}
	for _, section := range a.sections {
		if section.Code == nil || section.Code != a.view {
			continue
		}
		if track, start, end, ok := section.Code.normalizedSelection(); ok && track != DiffSelectionTrackNone {
			return section.Start + start.Row, section.Start + end.Row, true
		}
	}
	return 0, 0, false
}

func (a *Aside) moveCursor(delta int, extend bool) {
	if a.editing.Peek() {
		return
	}
	rows := a.diffRows()
	hunks := diffHunks(rows)
	if len(hunks) == 0 {
		a.status.Set("No changes to navigate in this file")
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
		a.status.Set(fmt.Sprintf("Hunk %d of %d · Enter for lines · c to comment", target+1, len(hunks)))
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
	a.status.Set("Line cursor · Shift+↑/↓ extends · Enter for hunks")
}

func (a *Aside) toggleCursorMode() {
	if a.editing.Peek() || a.revealLargeDiff() {
		return
	}
	if a.cursor == nil && a.activeThread != "" {
		if thread, ok := a.activeThreadData(); ok && thread.Submitted && thread.Status == "resolved" {
			a.toggleThreadExpanded(thread.ID)
			return
		}
	}
	rows := a.diffRows()
	hunks := diffHunks(rows)
	if len(hunks) == 0 {
		a.status.Set("No changes to navigate in this file")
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
		a.status.Set("Line cursor · ↑/↓ move · Shift+↑/↓ extends · Enter for hunks")
		return
	}
	a.setCursor(hunks[h][0], hunks[h][1])
	a.status.Set(fmt.Sprintf("Hunk %d of %d · Enter for lines · c to comment", h+1, len(hunks)))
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
	a.cursor = &diffCursor{Path: a.active, Snapshot: a.review.Current, Mode: a.displayMode(), Anchor: anchor, Head: head}
	a.applyCursor()
	// Selecting rows does not move any code, so the last layout still places
	// them: scroll now, in the same frame as the move. Code that has not been
	// laid out yet is revealed after its layout instead.
	if offset, ok := a.cursorRevealOffset(); ok {
		a.scroll.Offset.Set(offset)
		a.pendingCursorReveal = false
	} else {
		a.pendingCursorReveal = true
	}
	a.bump()
}

// applyCursor turns the cursor into a whole-line selection in the code section
// that holds it. A comment card inside a hunk splits it, so only that
// section's part is selected.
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
		if focus < section.Start || focus >= section.Start+n {
			continue
		}
		a.selectCode(section.Code)
		first, last := max(lo, section.Start)-section.Start, min(hi, section.Start+n-1)-section.Start
		if a.lineCursor {
			section.Code.SelectLines(first, last)
		} else {
			section.Code.SelectHunk(first, last)
		}
		return
	}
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
	return []t.Keybind{
		{Key: "down", Name: "Next hunk", Hidden: true, Action: func() { a.moveCursor(1, false) }},
		{Key: "j", Name: "Next hunk", Hidden: true, Action: func() { a.moveCursor(1, false) }},
		{Key: "up", Name: "Previous hunk", Hidden: true, Action: func() { a.moveCursor(-1, false) }},
		{Key: "k", Name: "Previous hunk", Hidden: true, Action: func() { a.moveCursor(-1, false) }},
		{Key: "shift+down", Name: "Extend selection down", Hidden: true, Action: func() { a.moveCursor(1, true) }},
		{Key: "shift+up", Name: "Extend selection up", Hidden: true, Action: func() { a.moveCursor(-1, true) }},
		{Key: "enter", Name: "Hunks/lines", Hidden: true, Action: a.toggleCursorMode},
		{Key: "escape", Name: "Back", Hidden: true, Action: a.cursorEscape},
	}
}
