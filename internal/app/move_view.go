package app

import (
	"sort"
	"strconv"

	t "github.com/darrenburns/terma"
)

// Header row offsets for the displayed layout, in file coordinates. The
// hunk number stays the same across layouts and interleaved comment cards.
type moveHunks []int

func (h moveHunks) at(row int) int {
	return sort.Search(len(h), func(i int) bool { return h[i] > row })
}

type moveHover struct {
	block *movedBlock
	hunk  int
}

// Keep the same labels visible across all code sections, even when a
// comment separates the selection from the other end of a move.
func (a *Aside) moveLabelHunks() (moveHunks, [2]int) {
	if a.fileUnified == nil || len(a.fileUnified.moveHunks) == 0 || a.editing.Get() {
		return nil, [2]int{}
	}
	hunks := a.fileUnified.moveHunks
	if a.displayMode() == DiffLayoutSideBySide {
		hunks = a.fileSplit.moveHunks
	}
	track, start, end, ok := a.normalizedFileSelection()
	if !ok || (track != DiffSelectionTrackLines && start == end) {
		return hunks, [2]int{}
	}
	return hunks, [2]int{hunks.at(start.Row), hunks.at(lastSelectedRow(track, start, end))}
}

// One source line in a moved block. Content width excludes the decoration,
// keeping the labels outside copy, search, wrapping and comment quotes.
type moveLink struct {
	block         *movedBlock
	old           bool
	number, width int
}

func (line RenderedDiffLine) moveLink() moveLink {
	return moveLink{line.Move, line.Kind == RenderedLineRemove, max(line.OldLine, line.NewLine), line.ContentWidth}
}

func (cell *RenderedSideCell) moveLink() moveLink {
	if cell == nil {
		return moveLink{}
	}
	return moveLink{cell.Move, cell.Kind == RenderedLineRemove, cell.LineNumber, cell.ContentWidth}
}

func (link moveLink) offset() int {
	if link.old {
		return link.number - link.block.oldStart
	}
	return link.number - link.block.newStart
}

func (link moveLink) target() sourceScrollTarget {
	if link.old {
		return sourceScrollTarget{Side: "new", Line: link.block.newStart + link.offset()}
	}
	return sourceScrollTarget{Side: "old", Line: link.block.oldStart + link.offset()}
}

// Place the link in trailing space on the first source line, including
// its last continuation when wrapped. A label never displaces source text.
func (d DiffView) moveLabel(link moveLink, width, scrollX int) string {
	if d.OnMoveJump == nil || link.offset() != 0 || !d.State.moveHover.IsValid() {
		return ""
	}
	hover := d.State.moveHover.Get().hunk
	active := func(hunk int) bool {
		return hunk == hover || (d.selectedHunks[0] <= hunk && hunk <= d.selectedHunks[1])
	}
	if !active(link.block.oldHunk) && !active(link.block.newHunk) {
		return ""
	}
	space := width - max(0, link.width-scrollX) - 3
	short := "L" + strconv.Itoa(link.target().Line)
	where := "from " + short
	if link.old {
		where = "to " + short
	}
	label := "Moved " + where
	if link.block.reindented {
		label = "Reindented " + where
	}
	if len(label) <= space {
		return label
	}
	if len(where) <= space {
		return where
	}
	if len(short) <= space {
		return short
	}
	return ""
}

func (d DiffView) moveStyle(kind RenderedLineKind, move *movedBlock) RenderedLineKind {
	if move == nil {
		return kind
	}
	if d.State.moveHover.IsValid() && d.State.moveHover.Get().block == move {
		return renderedLineMovedHover
	}
	return renderedLineMoved
}

func (d DiffView) drawMoveLabel(ctx *t.RenderContext, row, contentX, endX int, link moveLink, scrollX int) {
	label := d.moveLabel(link, endX-contentX, scrollX)
	if label == "" {
		return
	}
	// Fade out into spare cells to the left of the label. Start after the
	// last visible source cell even when wrapping or scrolling horizontally.
	x := endX - len(label) - 1
	start := max(x-10, contentX+max(0, link.width-scrollX))
	ctx.DrawBackdrop(start, row, endX-start, 1, d.Palette.moveLabelFade)
	ctx.DrawStyledText(x, row, label, t.Style{ForegroundColor: d.Palette.moveLabelText})
}

// moveAt also reports whether the pointer is on a link, as opposed to just
// hovering the block. A click on a line number still begins a comment.
func (d DiffView) moveAt(event t.MouseEvent) (moveLink, bool) {
	width := d.State.ViewportWidth()
	x := event.LocalX
	if x < 0 || x >= width {
		return moveLink{}, false
	}
	var link moveLink
	var contentX, wrap int
	endX := width
	if d.LayoutMode == DiffLayoutSideBySide {
		s := d.currentSideBySide()
		if s == nil || len(s.moveHunks) == 0 {
			return moveLink{}, false
		}
		p := sideBySidePaneLayout(width, s, d.HideChangeSigns, d.sideBySideSplitRatio())
		_, row, wr, ok := d.sideBySideRowAtMouseRow(event.LocalY, p)
		if !ok {
			return moveLink{}, false
		}
		wrap = wr
		if x < p.DividerX {
			link, contentX, endX = row.Left.moveLink(), p.LeftPaneX+p.LeftGutterWidth, p.DividerX
		} else if x >= p.RightPaneX {
			link, contentX = row.Right.moveLink(), p.RightPaneX+p.RightGutterWidth
		}
	} else {
		u := d.currentRendered()
		if u == nil || len(u.moveHunks) == 0 {
			return moveLink{}, false
		}
		_, line, wr, ok := d.unifiedLineAtMouseRow(event.LocalY)
		if !ok {
			return moveLink{}, false
		}
		link, contentX, wrap = line.moveLink(), renderedGutterWidth(u, d.HideChangeSigns), wr
	}
	if link.block == nil || d.OnMoveJump == nil {
		return link, false
	}
	scrollX := d.currentHorizontalScroll()
	if d.HardWrap {
		scrollX = wrap * (endX - contentX)
		if wrap > 0 && scrollX >= link.width {
			return link, false // Padding under the shorter split pane.
		}
	}
	label := d.moveLabel(link, endX-contentX, scrollX)
	return link, x >= endX-1-len(label) && x < endX-1
}

// An aligned reindent occupies both cells of a split row. Remember the
// landing side so following the link again takes us back.
func (a *Aside) selectedMove() moveLink {
	if a.fileUnified == nil || len(a.fileUnified.moveHunks) == 0 {
		return moveLink{}
	}
	track, start, end, ok := a.normalizedFileSelection()
	if !ok {
		return moveLink{}
	}
	last := lastSelectedRow(track, start, end)
	if a.displayMode() == DiffLayoutUnified {
		for i := start.Row; i <= last && i < len(a.fileUnified.Lines); i++ {
			if line := a.fileUnified.Lines[i]; line.Move != nil {
				return line.moveLink()
			}
		}
		return moveLink{}
	}
	if a.fileSplit == nil {
		return moveLink{}
	}
	rightFirst := track == DiffSelectionTrackRight || (track == DiffSelectionTrackLines && a.cursorValid() && a.cursor.moveSide == "new")
	for i := start.Row; i <= last && i < len(a.fileSplit.Rows); i++ {
		row := a.fileSplit.Rows[i]
		first, second := row.Left, row.Right
		if rightFirst {
			first, second = second, first
		}
		if first != nil && first.Move != nil {
			return first.moveLink()
		}
		if track == DiffSelectionTrackLines && second != nil && second.Move != nil {
			return second.moveLink()
		}
	}
	return moveLink{}
}

func (a *Aside) followMove() {
	if link := a.selectedMove(); link.block != nil {
		a.jumpToMove(link.target())
	} else {
		a.notifyInfo("Select a moved line or hunk first")
	}
}

func (a *Aside) jumpToMove(target sourceScrollTarget) {
	if a.editing.Peek() {
		return
	}
	row, exact := a.findFileRowForLine(target.Side, target.Line)
	if !exact {
		return
	}
	a.clearOverscroll()
	a.lineCursor = true
	a.setCursor(row, row)
	a.cursor.moveSide = target.Side
	a.playBeacon(a.active, row, row, 0.5)
	a.bump()
	t.RequestFocus(viewerScrollID)
}
