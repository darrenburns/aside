package app

import (
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	t "github.com/darrenburns/terma"
	"github.com/darrenburns/terma/fx"
	"github.com/darrenburns/terma/layout"
	uv "github.com/darrenburns/ultraviolet"
)

// DiffView is a purpose-built diff renderer with fixed gutter and scroll support.
type DiffView struct {
	CommentRanges    []DiffCommentRange
	SearchHighlights DiffSearchHighlights
	Beacon           *diffBeacon
	commentTheme     t.ThemeData
	Embedded         bool // The parent owns scrolling and positions this code section.
	EmbeddedScroll   func(localX, localY int) (viewportY, viewportHeight int, scrollY func(int) bool, scrollX func(int) bool, ok bool)
	// OnEmbeddedDrag updates a selection across sibling code sections in the
	// parent scroll container for a pointer position relative to this section.
	OnEmbeddedDrag   func(localX, localY int) bool
	OnSelectionStart func()
	// OnSelectionClear clears selection across sibling code sections when a
	// press lands outside selectable content.
	OnSelectionClear func()
	// OnGutterSelect fires when a press that began in a line-number gutter is
	// released, with that line (a click) or the dragged range selected.
	OnGutterSelect func()
	// CommentAffordance shows [+] when the pointer hovers a line-number gutter.
	CommentAffordance bool
	// OnExpandGap receives the hidden unchanged run whose header was clicked.
	OnExpandGap     func(gap int)
	OnMoveJump      func(target sourceScrollTarget)
	highlightedMove *movedBlock
	ID              string
	DisableFocus    bool
	State           *DiffViewState
	VerticalScroll  *t.ScrollState
	LayoutMode      DiffLayoutMode
	HardWrap        bool
	HideChangeSigns bool
	IntralineStyle  IntralineStyleMode
	Palette         ThemePalette
	Width           t.Dimension
	Height          t.Dimension
	Style           t.Style
}

const selectionAutoScrollInset = 1

func (d DiffView) Build(ctx t.BuildContext) t.Widget {
	d.Palette = NewThemePalette(ctx.Theme())
	d.commentTheme = ctx.Theme()
	return d
}

func (d DiffView) WidgetID() string {
	return d.ID
}

func (d DiffView) IsFocusable() bool {
	return !d.DisableFocus
}

func (d DiffView) GetContentDimensions() (width, height t.Dimension) {
	dims := d.Style.GetDimensions()
	width, height = dims.Width, dims.Height
	if width.IsUnset() {
		width = d.Width
	}
	if height.IsUnset() {
		height = d.Height
	}
	return width, height
}

// GetStyle keeps the resize pointer for as long as the divider between the
// old and new panes is held, wherever the drag takes the pointer.
func (d DiffView) GetStyle() t.Style {
	style := d.Style
	if d.LayoutMode == DiffLayoutSideBySide && d.State.SideDividerDragging() {
		style.Pointer = t.PointerEWResize
	}
	return style
}

func (d DiffView) OnMouseDown(event t.MouseEvent) {
	if d.State == nil || event.Button != uv.MouseLeft {
		return
	}
	event = d.viewportSelectionEvent(event)

	if d.LayoutMode == DiffLayoutSideBySide && d.startSideDividerDrag(event) {
		return
	}
	if gap, ok := d.gapHeaderAt(event); ok && d.OnExpandGap != nil {
		d.OnExpandGap(gap)
		return
	}
	if d.OnMoveJump != nil {
		if link, hit := d.moveAt(event); hit {
			d.State.ClearHover()
			d.OnMoveJump(link.target())
			return
		}
	}
	// Pressing in a line-number gutter selects whole lines; a gap header's
	// row expands instead, above.
	if row, ok := d.gutterRowAt(event); ok {
		if d.OnSelectionStart != nil {
			d.OnSelectionStart()
		}
		d.State.StartSelection(DiffSelectionTrackLines, DiffSelectionPoint{Row: row, Lane: DiffSelectionLaneLines})
		d.State.gutterPressActive = d.State.SelectionDragging()
		d.State.SetSelectionPointer(event.LocalX, event.LocalY)
		return
	}
	d.State.gutterPressActive = false

	track, point, ok := d.selectionStartPoint(event)
	if !ok {
		if d.OnSelectionClear != nil {
			d.OnSelectionClear()
		} else {
			d.State.ClearSelection()
		}
		return
	}
	if d.OnSelectionStart != nil {
		d.OnSelectionStart()
	}
	d.State.StartSelection(track, point)
	d.State.SetSelectionPointer(event.LocalX, event.LocalY)
}

func (d DiffView) OnMouseMove(event t.MouseEvent) {
	if d.State == nil {
		return
	}
	event = d.viewportSelectionEvent(event)
	if d.State.SideDividerDragging() {
		d.dragSideDivider(event)
		return
	}
	if !d.State.SelectionDragging() {
		return
	}
	if d.Embedded {
		if d.EmbeddedScroll != nil {
			d.State.SetSelectionPointer(event.LocalX, event.LocalY)
			d.runEmbeddedSelectionAutoscrollTick()
			return
		}
		if d.OnEmbeddedDrag != nil && d.OnEmbeddedDrag(event.LocalX, event.LocalY) {
			return
		}
		if point, ok := d.selectionDragPoint(event); ok {
			d.State.UpdateSelection(point)
		}
		return
	}
	d.State.SetSelectionPointer(event.LocalX, event.LocalY)
	d.runSelectionAutoscrollTick()
}

func (d DiffView) OnMouseUp(event t.MouseEvent) {
	if d.State == nil {
		return
	}
	wasDragging := d.State.SideDividerDragging()
	d.State.StopSideDividerDrag()
	if wasDragging {
		d.State.MarkSideDividerResized()
	}
	gutterPress := d.State.gutterPressActive
	d.State.gutterPressActive = false
	d.State.StopSelectionDrag()
	// A click in the gutter selects one line and a drag selects a range; either
	// way the release asks for a comment on what is selected.
	if gutterPress && d.OnGutterSelect != nil {
		if _, _, ok := d.State.SelectedRows(); ok {
			d.OnGutterSelect()
		}
	}
}

// OnPointerMove follows the pointer across the code while no button is held,
// so a hovered gutter can offer [+] and a "Show N lines" row can take a hover
// tint. Hover enter and leave alone cannot do this: one DiffView draws many
// rows.
func (d DiffView) OnPointerMove(event t.MouseEvent) {
	if d.State == nil {
		return
	}
	if event.Button != uv.MouseNone {
		// Terma reports moves during a press too; a drag has its own feedback.
		return
	}
	overDivider := d.overSideDivider(event.LocalX)
	d.State.SetSideDividerHovered(overDivider)
	if overDivider {
		d.State.ClearHover()
		return
	}
	event = d.viewportSelectionEvent(event)
	row, ok := d.rowAtMouse(event.LocalY, false)
	if !ok || event.LocalX < 0 || event.LocalX >= d.State.ViewportWidth() {
		d.State.ClearHover()
		return
	}
	lane, inGutter := d.gutterLaneAt(event.LocalX)
	if d.State.moveHover.IsValid() {
		link, _ := d.moveAt(event)
		d.State.moveHover.Set(link.block)
	}
	d.State.SetHoverAt(row, d.mouseContentRow(event.LocalY), lane, inGutter)
}

// OnHover clears the hovered row when the pointer leaves this code.
func (d DiffView) OnHover(event t.HoverEvent) {
	if d.State != nil && event.Type == t.HoverLeave {
		d.State.ClearHover()
		d.State.SetSideDividerHovered(false)
	}
}

// overSideDivider reports whether a column lies on the divider between the old
// and new panes.
func (d DiffView) overSideDivider(localX int) bool {
	if d.State == nil || d.LayoutMode != DiffLayoutSideBySide {
		return false
	}
	sideBySide := d.currentSideBySide()
	width := d.State.ViewportWidth()
	if sideBySide == nil || width <= 0 {
		return false
	}
	panes := sideBySidePaneLayout(width, sideBySide, d.HideChangeSigns, d.sideBySideSplitRatio())
	return panes.DividerWidth > 0 && localX >= panes.DividerX && localX < panes.DividerX+panes.DividerWidth
}

// PointerShapeAt gives the pane divider the resize pointer, on hover and for
// the whole of a drag, and a clickable "Show N lines" row the hand.
func (d DiffView) PointerShapeAt(localX, localY int) t.PointerShape {
	if d.State == nil {
		return t.PointerInherit
	}
	if d.State.SideDividerDragging() || d.overSideDivider(localX) {
		return t.PointerEWResize
	}
	if (d.OnExpandGap != nil || d.OnMoveJump != nil) && localX >= 0 && localX < d.State.ViewportWidth() {
		event := d.viewportSelectionEvent(t.MouseEvent{LocalX: localX, LocalY: localY})
		if _, ok := d.gapHeaderAt(event); ok && d.OnExpandGap != nil {
			return t.PointerPointer
		}
		if _, hit := d.moveAt(event); hit {
			return t.PointerPointer
		}
	}
	return t.PointerInherit
}

func (d DiffView) gapHeaderAt(event t.MouseEvent) (int, bool) {
	var line RenderedDiffLine
	if d.LayoutMode == DiffLayoutSideBySide {
		sideBySide := d.currentSideBySide()
		if sideBySide == nil {
			return 0, false
		}
		panes := sideBySidePaneLayout(d.State.ViewportWidth(), sideBySide, d.HideChangeSigns, d.sideBySideSplitRatio())
		_, row, _, ok := d.sideBySideRowAtMouseRow(event.LocalY, panes)
		if !ok || row.Shared == nil {
			return 0, false
		}
		line = *row.Shared
	} else {
		_, found, _, ok := d.unifiedLineAtMouseRow(event.LocalY)
		if !ok {
			return 0, false
		}
		line = found
	}
	if line.Kind != RenderedLineHunkHeader || line.Gap == 0 {
		return 0, false
	}
	return line.Gap - 1, true
}

func (d DiffView) startSideDividerDrag(event t.MouseEvent) bool {
	if d.State == nil || d.LayoutMode != DiffLayoutSideBySide {
		return false
	}
	sideBySide := d.currentSideBySide()
	if sideBySide == nil {
		return false
	}

	viewportWidth := d.State.ViewportWidth()
	if viewportWidth <= 0 {
		return false
	}

	panes := sideBySidePaneLayout(viewportWidth, sideBySide, d.HideChangeSigns, d.sideBySideSplitRatio())
	if panes.DividerWidth <= 0 {
		return false
	}
	if event.LocalX < panes.DividerX || event.LocalX >= panes.DividerX+panes.DividerWidth {
		return false
	}

	d.State.StartSideDividerDrag(event.LocalX, panes.DividerX)
	return true
}

func (d DiffView) dragSideDivider(event t.MouseEvent) {
	if d.State == nil {
		return
	}
	if d.LayoutMode != DiffLayoutSideBySide {
		d.State.StopSideDividerDrag()
		return
	}

	sideBySide := d.currentSideBySide()
	if sideBySide == nil {
		return
	}

	viewportWidth := d.State.ViewportWidth()
	metrics := sideBySideDividerMetrics(viewportWidth, sideBySide, d.HideChangeSigns)
	newOffset := event.LocalX - d.State.SideDividerDragOffset()
	newOffset = clampInt(newOffset, metrics.MinOffset, metrics.MaxOffset)

	ratio := 0.5
	if metrics.Available > 0 {
		ratio = float64(newOffset) / float64(metrics.Available)
	}
	d.State.SetSideBySideSplitRatio(ratio)
	d.State.MarkSideDividerResized()
	d.clampSideBySideHorizontalScroll(viewportWidth, sideBySide)
}

func (d DiffView) selectionStartPoint(event t.MouseEvent) (DiffSelectionTrack, DiffSelectionPoint, bool) {
	if d.State == nil {
		return DiffSelectionTrackNone, DiffSelectionPoint{}, false
	}
	if d.LayoutMode == DiffLayoutSideBySide {
		return d.sideBySideSelectionStartPoint(event)
	}
	return d.unifiedSelectionPoint(event, true)
}

func (d DiffView) selectionDragPoint(event t.MouseEvent) (DiffSelectionPoint, bool) {
	if d.State == nil {
		return DiffSelectionPoint{}, false
	}
	return d.selectionDragPointForTrack(d.State.SelectionTrack(), event)
}

func (d DiffView) selectionDragPointForTrack(track DiffSelectionTrack, event t.MouseEvent) (DiffSelectionPoint, bool) {
	if d.State == nil {
		return DiffSelectionPoint{}, false
	}
	if track == DiffSelectionTrackLines {
		row, ok := d.rowAtMouse(event.LocalY, true)
		return DiffSelectionPoint{Row: row, Lane: DiffSelectionLaneLines}, ok
	}
	if d.LayoutMode == DiffLayoutSideBySide {
		return d.sideBySideSelectionDragPointForTrack(track, event)
	}
	_, point, ok := d.unifiedSelectionPoint(event, false)
	return point, ok
}

func (d DiffView) unifiedSelectionPoint(event t.MouseEvent, strict bool) (DiffSelectionTrack, DiffSelectionPoint, bool) {
	rendered := d.currentRendered()
	if rendered == nil {
		return DiffSelectionTrackNone, DiffSelectionPoint{}, false
	}

	gutterWidth := renderedGutterWidth(rendered, d.HideChangeSigns)
	viewportWidth := max(0, d.State.ViewportWidth())
	if strict && event.LocalX < gutterWidth {
		return DiffSelectionTrackNone, DiffSelectionPoint{}, false
	}
	contentX := event.LocalX - gutterWidth
	if contentX < 0 {
		contentX = 0
	}

	rowIdx, line, wrapRow, ok := d.unifiedLineAtMouseRow(event.LocalY)
	if !ok {
		return DiffSelectionTrackNone, DiffSelectionPoint{}, false
	}

	visibleWidth := max(1, viewportWidth-gutterWidth)
	text := lineText(line)
	column := horizontalScrollXForLine(line.Kind, d.currentHorizontalScroll()) + contentX
	if d.HardWrap {
		column = wrappedContentColumn(line.Segments, line.ContentWidth, visibleWidth, wrapRow, contentX)
	}
	grapheme := graphemeIndexForDisplayColumn(text, column)
	return DiffSelectionTrackUnified, DiffSelectionPoint{
		Row:      rowIdx,
		Grapheme: grapheme,
		Lane:     DiffSelectionLaneUnified,
	}, true
}

func (d DiffView) sideBySideSelectionStartPoint(event t.MouseEvent) (DiffSelectionTrack, DiffSelectionPoint, bool) {
	sideBySide := d.currentSideBySide()
	if sideBySide == nil {
		return DiffSelectionTrackNone, DiffSelectionPoint{}, false
	}

	panes := sideBySidePaneLayout(d.State.ViewportWidth(), sideBySide, d.HideChangeSigns, d.sideBySideSplitRatio())
	rowIdx, row, wrapRow, ok := d.sideBySideRowAtMouseRow(event.LocalY, panes)
	if !ok {
		return DiffSelectionTrackNone, DiffSelectionPoint{}, false
	}
	if row.Shared != nil {
		point := d.sharedSelectionPoint(rowIdx, *row.Shared, wrapRow, event.LocalX)
		return DiffSelectionTrackShared, point, true
	}

	if event.LocalX >= panes.LeftPaneX+panes.LeftGutterWidth && event.LocalX < panes.LeftPaneX+panes.LeftPaneWidth && row.Left != nil {
		point := d.sideCellSelectionPoint(rowIdx, row.Left, wrapRow, event.LocalX, panes.LeftPaneX+panes.LeftGutterWidth, max(1, panes.LeftPaneWidth-panes.LeftGutterWidth), DiffSelectionLaneLeft)
		return DiffSelectionTrackLeft, point, true
	}
	if event.LocalX >= panes.RightPaneX+panes.RightGutterWidth && event.LocalX < panes.RightPaneX+panes.RightPaneWidth && row.Right != nil {
		point := d.sideCellSelectionPoint(rowIdx, row.Right, wrapRow, event.LocalX, panes.RightPaneX+panes.RightGutterWidth, max(1, panes.RightPaneWidth-panes.RightGutterWidth), DiffSelectionLaneRight)
		return DiffSelectionTrackRight, point, true
	}
	return DiffSelectionTrackNone, DiffSelectionPoint{}, false
}

func (d DiffView) sideBySideSelectionDragPoint(event t.MouseEvent) (DiffSelectionPoint, bool) {
	if d.State == nil {
		return DiffSelectionPoint{}, false
	}
	return d.sideBySideSelectionDragPointForTrack(d.State.SelectionTrack(), event)
}

func (d DiffView) sideBySideSelectionDragPointForTrack(track DiffSelectionTrack, event t.MouseEvent) (DiffSelectionPoint, bool) {
	sideBySide := d.currentSideBySide()
	if sideBySide == nil {
		return DiffSelectionPoint{}, false
	}

	panes := sideBySidePaneLayout(d.State.ViewportWidth(), sideBySide, d.HideChangeSigns, d.sideBySideSplitRatio())
	rowIdx, row, wrapRow, ok := d.sideBySideRowAtMouseRow(event.LocalY, panes)
	if !ok {
		return DiffSelectionPoint{}, false
	}
	if row.Shared != nil {
		return d.sharedSelectionPoint(rowIdx, *row.Shared, wrapRow, event.LocalX), true
	}

	switch track {
	case DiffSelectionTrackLeft:
		return d.sideCellSelectionPoint(rowIdx, row.Left, wrapRow, event.LocalX, panes.LeftPaneX+panes.LeftGutterWidth, max(1, panes.LeftPaneWidth-panes.LeftGutterWidth), DiffSelectionLaneLeft), true
	case DiffSelectionTrackRight:
		return d.sideCellSelectionPoint(rowIdx, row.Right, wrapRow, event.LocalX, panes.RightPaneX+panes.RightGutterWidth, max(1, panes.RightPaneWidth-panes.RightGutterWidth), DiffSelectionLaneRight), true
	case DiffSelectionTrackShared:
		return DiffSelectionPoint{}, false
	default:
		return DiffSelectionPoint{}, false
	}
}

// gutterLaneAt reports whether localX lies in a line-number gutter and, in the
// split layout, which pane's gutter it is in.
func (d DiffView) gutterLaneAt(localX int) (DiffSelectionLane, bool) {
	if d.State == nil || localX < 0 || localX >= d.State.ViewportWidth() {
		return DiffSelectionLaneNone, false
	}
	if d.LayoutMode == DiffLayoutSideBySide {
		sideBySide := d.currentSideBySide()
		if sideBySide == nil {
			return DiffSelectionLaneNone, false
		}
		panes := sideBySidePaneLayout(d.State.ViewportWidth(), sideBySide, d.HideChangeSigns, d.sideBySideSplitRatio())
		if localX >= panes.LeftPaneX && localX < panes.LeftPaneX+min(panes.LeftGutterWidth, panes.LeftPaneWidth) {
			return DiffSelectionLaneLeft, true
		}
		if localX >= panes.RightPaneX && localX < panes.RightPaneX+min(panes.RightGutterWidth, panes.RightPaneWidth) {
			return DiffSelectionLaneRight, true
		}
		return DiffSelectionLaneNone, false
	}
	rendered := d.currentRendered()
	if rendered == nil || localX >= renderedGutterWidth(rendered, d.HideChangeSigns) {
		return DiffSelectionLaneNone, false
	}
	return DiffSelectionLaneNone, true
}

// gutterRowAt returns the row under a press in a line-number gutter, where a
// drag selects whole lines instead of text.
func (d DiffView) gutterRowAt(event t.MouseEvent) (int, bool) {
	lane, ok := d.gutterLaneAt(event.LocalX)
	if !ok {
		return 0, false
	}
	if d.LayoutMode == DiffLayoutSideBySide {
		sideBySide := d.currentSideBySide()
		if sideBySide == nil {
			return 0, false
		}
		panes := sideBySidePaneLayout(d.State.ViewportWidth(), sideBySide, d.HideChangeSigns, d.sideBySideSplitRatio())
		rowIdx, row, _, ok := d.sideBySideRowAtMouseRow(event.LocalY, panes)
		if !ok || row.Shared != nil {
			return 0, false
		}
		if lane == DiffSelectionLaneLeft && (row.Left == nil || row.Left.LineNumber <= 0) {
			return 0, false
		}
		if lane == DiffSelectionLaneRight && (row.Right == nil || row.Right.LineNumber <= 0) {
			return 0, false
		}
		return rowIdx, true
	}
	rowIdx, line, _, ok := d.unifiedLineAtMouseRow(event.LocalY)
	if !ok || (line.OldLine <= 0 && line.NewLine <= 0) {
		return 0, false
	}
	return rowIdx, true
}

// rowAtMouse maps a pointer row to a diff row index; clamp keeps a line drag
// that leaves the section on its first or last row.
func (d DiffView) rowAtMouse(localY int, clamp bool) (int, bool) {
	count := 0
	if d.LayoutMode == DiffLayoutSideBySide {
		if split := d.currentSideBySide(); split != nil {
			count = len(split.Rows)
		}
	} else if rendered := d.currentRendered(); rendered != nil {
		count = len(rendered.Lines)
	}
	if count == 0 {
		return 0, false
	}
	var row int
	var ok bool
	if d.LayoutMode == DiffLayoutSideBySide {
		panes := sideBySidePaneLayout(d.State.ViewportWidth(), d.currentSideBySide(), d.HideChangeSigns, d.sideBySideSplitRatio())
		row, _, _, ok = d.sideBySideRowAtMouseRow(localY, panes)
	} else {
		row, _, _, ok = d.unifiedLineAtMouseRow(localY)
	}
	if ok || !clamp {
		return row, ok
	}
	if d.mouseContentRow(localY) < 0 {
		return 0, true
	}
	return count - 1, true
}

func (d DiffView) unifiedLineAtMouseRow(localY int) (rowIdx int, line RenderedDiffLine, wrapRow int, ok bool) {
	rendered := d.currentRendered()
	if rendered == nil {
		return 0, RenderedDiffLine{}, 0, false
	}
	contentRow := d.mouseContentRow(localY)
	if d.HardWrap {
		wrapWidth := max(1, d.State.ViewportWidth()-renderedGutterWidth(rendered, d.HideChangeSigns))
		offsets := d.State.unifiedWrapPrefixSums(rendered, wrapWidth)
		idx, wr, found := lookupWrapOffset(offsets, contentRow)
		if !found {
			return 0, RenderedDiffLine{}, 0, false
		}
		return idx, rendered.Lines[idx], wr, true
	}
	if contentRow < 0 || contentRow >= len(rendered.Lines) {
		return 0, RenderedDiffLine{}, 0, false
	}
	return contentRow, rendered.Lines[contentRow], 0, true
}

func (d DiffView) sideBySideRowAtMouseRow(localY int, panes sidePaneLayout) (rowIdx int, row SideBySideRenderedRow, wrapRow int, ok bool) {
	sideBySide := d.currentSideBySide()
	if sideBySide == nil {
		return 0, SideBySideRenderedRow{}, 0, false
	}
	contentRow := d.mouseContentRow(localY)
	if d.HardWrap {
		offsets := d.State.splitWrapPrefixSums(sideBySide, d.State.ViewportWidth(), d.HideChangeSigns, d.sideBySideSplitRatio(), panes)
		idx, wr, found := lookupWrapOffset(offsets, contentRow)
		if !found {
			return 0, SideBySideRenderedRow{}, 0, false
		}
		return idx, sideBySide.Rows[idx], wr, true
	}
	if contentRow < 0 || contentRow >= len(sideBySide.Rows) {
		return 0, SideBySideRenderedRow{}, 0, false
	}
	return contentRow, sideBySide.Rows[contentRow], 0, true
}

func (d DiffView) sharedSelectionPoint(rowIdx int, line RenderedDiffLine, wrapRow int, localX int) DiffSelectionPoint {
	visibleWidth := max(1, d.State.ViewportWidth())
	contentX := localX
	if contentX < 0 {
		contentX = 0
	}
	column := horizontalScrollXForLine(line.Kind, d.currentHorizontalScroll()) + contentX
	if d.HardWrap {
		column = wrappedContentColumn(line.Segments, line.ContentWidth, visibleWidth, wrapRow, contentX)
	}
	return DiffSelectionPoint{
		Row:      rowIdx,
		Grapheme: graphemeIndexForDisplayColumn(lineText(line), column),
		Lane:     DiffSelectionLaneShared,
	}
}

func (d DiffView) sideCellSelectionPoint(rowIdx int, cell *RenderedSideCell, wrapRow int, localX int, contentStartX int, visibleWidth int, lane DiffSelectionLane) DiffSelectionPoint {
	contentX := localX - contentStartX
	if contentX < 0 {
		contentX = 0
	}
	column := d.currentHorizontalScroll() + contentX
	if d.HardWrap && cell != nil {
		column = wrappedContentColumn(cell.Segments, cell.ContentWidth, max(1, visibleWidth), wrapRow, contentX)
	}
	return DiffSelectionPoint{
		Row:      rowIdx,
		Grapheme: graphemeIndexForDisplayColumn(diffCellText(cell), column),
		Lane:     lane,
	}
}

func (d DiffView) mouseContentRow(localY int) int {
	return d.currentVerticalScroll() + localY
}

func (d DiffView) currentVerticalScroll() int {
	if d.VerticalScroll != nil {
		return d.VerticalScroll.Offset.Peek()
	}
	if d.State == nil {
		return 0
	}
	return d.State.ScrollY.Peek()
}

func (d DiffView) currentHorizontalScroll() int {
	if d.State == nil {
		return 0
	}
	return d.State.ScrollX.Peek()
}

func (d DiffView) viewportSelectionEvent(event t.MouseEvent) t.MouseEvent {
	if d.VerticalScroll == nil {
		return event
	}
	event.LocalY -= d.currentVerticalScroll()
	return event
}

func (d DiffView) clampSelectionViewportEvent(event t.MouseEvent) t.MouseEvent {
	if d.State == nil {
		return event
	}
	width := d.State.ViewportWidth()
	height := d.State.ViewportHeight()
	if width > 0 {
		event.LocalX = clampInt(event.LocalX, 0, width-1)
	}
	if height > 0 {
		event.LocalY = clampInt(event.LocalY, 0, height-1)
	}
	return event
}

func (d DiffView) runSelectionAutoscrollTick() {
	if d.State == nil || !d.State.SelectionDragging() {
		return
	}
	localX, localY := d.State.SelectionPointer()
	event := t.MouseEvent{LocalX: localX, LocalY: localY}
	deltaX, deltaY := d.selectionAutoscrollDelta(event)
	if deltaY != 0 {
		d.scrollSelectionY(deltaY)
	}
	if deltaX != 0 {
		d.scrollSelectionX(deltaX)
	}
	clamped := d.clampSelectionViewportEvent(event)
	if d.OnEmbeddedDrag == nil || !d.OnEmbeddedDrag(clamped.LocalX, clamped.LocalY) {
		if point, ok := d.selectionDragPoint(clamped); ok {
			d.State.UpdateSelection(point)
		}
	}
	if deltaX == 0 && deltaY == 0 {
		d.State.StopSelectionAutoscrollTimer()
		return
	}
	d.State.ScheduleSelectionAutoscrollTick(func() {
		t.Dispatch(func() {
			d.runSelectionAutoscrollTick()
		})
	})
}

func (d DiffView) runEmbeddedSelectionAutoscrollTick() {
	if d.State == nil || !d.State.SelectionDragging() || d.EmbeddedScroll == nil {
		return
	}
	localX, localY := d.State.SelectionPointer()
	viewportY, viewportHeight, scrollY, scrollX, ok := d.EmbeddedScroll(localX, localY)
	if !ok {
		if d.OnEmbeddedDrag == nil || !d.OnEmbeddedDrag(localX, localY) {
			if point, ok := d.selectionDragPoint(t.MouseEvent{LocalX: localX, LocalY: localY}); ok {
				d.State.UpdateSelection(point)
			}
		}
		d.State.StopSelectionAutoscrollTimer()
		return
	}
	deltaY := selectionAutoscrollAxisDelta(viewportY, viewportHeight)
	deltaX := 0
	if !d.HardWrap {
		if startX, endX, ok := d.selectionHorizontalAutoscrollBounds(); ok {
			deltaX = selectionAutoscrollRangeDelta(localX, startX, endX)
		}
	}
	scrolledY := deltaY != 0 && scrollY != nil && scrollY(deltaY)
	scrolledX := deltaX != 0 && scrollX != nil && scrollX(deltaX)
	if scrolledY {
		// The code moved beneath a still pointer, by as far as the parent could
		// actually scroll: ask again where the pointer now is.
		if movedY, _, _, _, ok := d.EmbeddedScroll(localX, localY); ok {
			localY += viewportY - movedY
		}
		d.State.SetSelectionPointer(localX, localY)
	}
	clamped := t.MouseEvent{LocalX: localX, LocalY: localY}
	if width := d.State.ViewportWidth(); width > 0 {
		clamped.LocalX = clampInt(clamped.LocalX, 0, width-1)
	}
	// LocalY counts rows from the top of this code section, which the parent
	// may have scrolled far out of view. Keep the drag on a visible row by
	// clamping where the pointer is in the parent's viewport, not its row.
	if viewportHeight > 0 {
		clamped.LocalY += clampInt(viewportY, 0, viewportHeight-1) - viewportY
	}
	if d.OnEmbeddedDrag == nil || !d.OnEmbeddedDrag(clamped.LocalX, clamped.LocalY) {
		if point, ok := d.selectionDragPoint(clamped); ok {
			d.State.UpdateSelection(point)
		}
	}
	if !scrolledY && !scrolledX {
		d.State.StopSelectionAutoscrollTimer()
		return
	}
	d.State.ScheduleSelectionAutoscrollTick(func() {
		t.Dispatch(func() {
			d.runEmbeddedSelectionAutoscrollTick()
		})
	})
}

func (d DiffView) selectionAutoscrollDelta(event t.MouseEvent) (deltaX int, deltaY int) {
	if d.State == nil {
		return 0, 0
	}
	deltaY = selectionAutoscrollAxisDelta(event.LocalY, d.State.ViewportHeight())
	if d.HardWrap {
		return 0, deltaY
	}
	startX, endX, ok := d.selectionHorizontalAutoscrollBounds()
	if !ok {
		return 0, deltaY
	}
	deltaX = selectionAutoscrollRangeDelta(event.LocalX, startX, endX)
	return deltaX, deltaY
}

func selectionAutoscrollAxisDelta(position int, size int) int {
	if size <= 0 {
		return 0
	}
	return selectionAutoscrollRangeDelta(position, 0, size-1)
}

func selectionAutoscrollRangeDelta(position int, start int, end int) int {
	if end < start {
		return 0
	}
	size := end - start + 1
	inset := selectionAutoScrollInset
	if inset <= 0 {
		inset = 1
	}
	if size <= inset*2 {
		inset = max(1, size/2)
	}
	leftEdge := start + inset
	rightEdge := end - inset
	if position < leftEdge {
		return position - leftEdge
	}
	if position > rightEdge {
		return position - rightEdge
	}
	return 0
}

func (d DiffView) selectionHorizontalAutoscrollBounds() (startX int, endX int, ok bool) {
	if d.State == nil {
		return 0, 0, false
	}
	viewportWidth := d.State.ViewportWidth()
	if viewportWidth <= 0 {
		return 0, 0, false
	}

	switch d.State.SelectionTrack() {
	case DiffSelectionTrackUnified:
		startX = renderedGutterWidth(d.currentRendered(), d.HideChangeSigns)
		endX = viewportWidth - 1
	case DiffSelectionTrackLeft:
		sideBySide := d.currentSideBySide()
		if sideBySide == nil {
			return 0, 0, false
		}
		panes := sideBySidePaneLayout(viewportWidth, sideBySide, d.HideChangeSigns, d.sideBySideSplitRatio())
		startX = panes.LeftPaneX + panes.LeftGutterWidth
		endX = panes.LeftPaneX + panes.LeftPaneWidth - 1
	case DiffSelectionTrackRight:
		sideBySide := d.currentSideBySide()
		if sideBySide == nil {
			return 0, 0, false
		}
		panes := sideBySidePaneLayout(viewportWidth, sideBySide, d.HideChangeSigns, d.sideBySideSplitRatio())
		startX = panes.RightPaneX + panes.RightGutterWidth
		endX = panes.RightPaneX + panes.RightPaneWidth - 1
	case DiffSelectionTrackShared:
		startX = 0
		endX = viewportWidth - 1
	default:
		return 0, 0, false
	}
	if startX < 0 {
		startX = 0
	}
	if endX >= viewportWidth {
		endX = viewportWidth - 1
	}
	if endX < startX {
		return 0, 0, false
	}
	return startX, endX, true
}

func (d DiffView) scrollSelectionY(delta int) {
	if d.State == nil || delta == 0 {
		return
	}
	current := d.currentVerticalScroll()
	next := clampInt(current+delta, 0, d.State.MaxScrollY())
	if next == current {
		return
	}
	if d.VerticalScroll != nil {
		d.VerticalScroll.Offset.Set(next)
	}
	d.State.ScrollY.Set(next)
}

func (d DiffView) scrollSelectionX(delta int) {
	if d.State == nil || delta == 0 {
		return
	}
	current := d.currentHorizontalScroll()
	next := clampInt(current+delta, 0, d.State.MaxScrollX(d.currentSelectionGutterWidth()))
	if next == current {
		return
	}
	d.State.ScrollX.Set(next)
}

func (d DiffView) currentSelectionGutterWidth() int {
	if d.State == nil {
		return 0
	}
	rendered := d.currentRendered()
	if d.LayoutMode == DiffLayoutSideBySide {
		return sideBySideStateGutterWidth(
			rendered,
			d.currentSideBySide(),
			d.HideChangeSigns,
			d.State.ViewportWidth(),
			d.sideBySideSplitRatio(),
		)
	}
	return renderedGutterWidth(rendered, d.HideChangeSigns)
}

func (d DiffView) BuildLayoutNode(ctx t.BuildContext) layout.LayoutNode {
	style := d.Style
	padding := toLayoutInsets(style.Padding)
	border := layout.EdgeInsetsAll(style.Border.Width())
	dims := d.Style.GetDimensions()
	if dims.Width.IsUnset() {
		dims.Width = d.Width
	}
	if dims.Height.IsUnset() {
		dims.Height = d.Height
	}

	minWidth, maxWidth, minHeight, maxHeight := dimensionSetToMinMax(dims, padding, border)
	expandWidth := dims.Width.IsFlex() || dims.Width.IsPercent()
	expandHeight := dims.Height.IsFlex() || dims.Height.IsPercent()

	return &layout.BoxNode{
		MinWidth:     minWidth,
		MaxWidth:     maxWidth,
		MinHeight:    minHeight,
		MaxHeight:    maxHeight,
		Padding:      padding,
		Border:       border,
		Margin:       toLayoutInsets(style.Margin),
		ExpandWidth:  expandWidth,
		ExpandHeight: expandHeight,
		MeasureFunc: func(constraints layout.Constraints) (int, int) {
			size := d.Layout(ctx, t.Constraints{
				MinWidth:  constraints.MinWidth,
				MaxWidth:  constraints.MaxWidth,
				MinHeight: constraints.MinHeight,
				MaxHeight: constraints.MaxHeight,
			})
			return size.Width, size.Height
		},
	}
}

func (d DiffView) Layout(ctx t.BuildContext, constraints t.Constraints) t.Size {
	rendered := d.currentRendered()
	sideBySide := d.currentSideBySide()

	dims := d.Style.GetDimensions()
	widthDim := dims.Width
	heightDim := dims.Height
	if widthDim.IsUnset() {
		widthDim = d.Width
	}
	if heightDim.IsUnset() {
		heightDim = d.Height
	}

	if d.LayoutMode == DiffLayoutSideBySide {
		return d.layoutSideBySide(constraints, widthDim, heightDim, sideBySide)
	}

	gutterWidth := renderedGutterWidth(rendered, d.HideChangeSigns)
	contentWidth := 1
	contentHeight := 1
	if rendered != nil {
		contentWidth = max(1, gutterWidth+rendered.MaxContentWidth)
		contentHeight = max(1, len(rendered.Lines))
	}

	width := contentWidth
	switch {
	case widthDim.IsCells():
		width = widthDim.CellsValue()
	case widthDim.IsFlex(), widthDim.IsPercent():
		width = constraints.MaxWidth
	}

	width = clampInt(width, constraints.MinWidth, constraints.MaxWidth)

	if d.HardWrap && rendered != nil {
		wrapWidth := max(1, width-gutterWidth)
		if d.State != nil {
			offsets := d.State.unifiedWrapPrefixSums(rendered, wrapWidth)
			if len(offsets) > 0 && offsets[len(offsets)-1] > 0 {
				contentHeight = offsets[len(offsets)-1]
			} else {
				contentHeight = 1
			}
		} else {
			contentHeight = wrappedContentHeight(rendered.Lines, wrapWidth)
		}
	}

	height := contentHeight
	switch {
	case heightDim.IsCells():
		height = heightDim.CellsValue()
	case heightDim.IsFlex(), heightDim.IsPercent():
		height = constraints.MaxHeight
	}

	height = clampInt(height, constraints.MinHeight, constraints.MaxHeight)

	return t.Size{Width: width, Height: height}
}

type sidePaneLayout struct {
	LeftPaneX         int
	LeftPaneWidth     int
	LeftGutterWidth   int
	LeftContentWidth  int
	DividerX          int
	DividerWidth      int
	RightPaneX        int
	RightPaneWidth    int
	RightGutterWidth  int
	RightContentWidth int
}

type sideDividerMetrics struct {
	Available int
	MinOffset int
	MaxOffset int
}

const sideDividerRune = "▊"
const emptyLineSelectionRune = "▌"

// lineSelectionTint is how far a whole-line selection blends backgrounds toward
// the selection colour, keeping the diff's red and green. It is deliberately
// faint: the bar down the gutter's left edge is what marks the selection.
// hunkFocusTint is fainter still, so a hunk the keyboard merely rests on reads
// as less committed than lines picked with the line cursor or the mouse.
// gutterHoverTint is the faintest, subtly lighting a whole row when the
// pointer rests on its gutter.
const (
	lineSelectionTint = .2
	hunkFocusTint     = .1
	gutterHoverTint   = .06
)

// commentAffordance is drawn in a line's gutter when the pointer hovers it.
const commentAffordance = "[+]"

func (d DiffView) layoutSideBySide(constraints t.Constraints, widthDim t.Dimension, heightDim t.Dimension, sideBySide *SideBySideRenderedFile) t.Size {
	contentWidth := sideBySideNaturalWidth(sideBySide, d.HideChangeSigns)
	contentHeight := 1
	if sideBySide != nil {
		contentHeight = max(1, len(sideBySide.Rows))
	}

	width := contentWidth
	switch {
	case widthDim.IsCells():
		width = widthDim.CellsValue()
	case widthDim.IsFlex(), widthDim.IsPercent():
		width = constraints.MaxWidth
	}
	width = clampInt(width, constraints.MinWidth, constraints.MaxWidth)

	if d.HardWrap && sideBySide != nil {
		panes := sideBySidePaneLayout(width, sideBySide, d.HideChangeSigns, d.sideBySideSplitRatio())
		if d.State != nil {
			offsets := d.State.splitWrapPrefixSums(sideBySide, width, d.HideChangeSigns, d.sideBySideSplitRatio(), panes)
			if len(offsets) > 0 && offsets[len(offsets)-1] > 0 {
				contentHeight = offsets[len(offsets)-1]
			} else {
				contentHeight = 1
			}
		} else {
			contentHeight = wrappedSideContentHeight(sideBySide.Rows, panes, width)
		}
	}

	height := contentHeight
	switch {
	case heightDim.IsCells():
		height = heightDim.CellsValue()
	case heightDim.IsFlex(), heightDim.IsPercent():
		height = constraints.MaxHeight
	}
	height = clampInt(height, constraints.MinHeight, constraints.MaxHeight)

	return t.Size{Width: width, Height: height}
}

func sideBySideNaturalWidth(sideBySide *SideBySideRenderedFile, hideSigns bool) int {
	if sideBySide == nil {
		return 1
	}
	leftGutter := sideLineGutterWidth(sideBySide.LeftNumWidth, hideSigns)
	rightGutter := sideLineGutterWidth(sideBySide.RightNumWidth, hideSigns)
	dividerWidth := 1

	width := leftGutter + max(1, sideBySide.LeftMaxContentWidth) + dividerWidth + rightGutter + max(1, sideBySide.RightMaxContentWidth)
	shared := max(sideBySide.LeftMaxContentWidth, sideBySide.RightMaxContentWidth)
	if shared > width {
		width = shared
	}
	if width <= 0 {
		return 1
	}
	return width
}

func sideLineGutterWidth(numWidth int, hideSigns bool) int {
	if numWidth <= 0 {
		numWidth = 1
	}
	width := numWidth + 1
	if !hideSigns {
		width += 2
	}
	return width
}

func sideBySideDividerMetrics(totalWidth int, sideBySide *SideBySideRenderedFile, hideSigns bool) sideDividerMetrics {
	metrics := sideDividerMetrics{}
	if totalWidth <= 0 {
		return metrics
	}

	leftNumWidth := 1
	rightNumWidth := 1
	if sideBySide != nil {
		if sideBySide.LeftNumWidth > 0 {
			leftNumWidth = sideBySide.LeftNumWidth
		}
		if sideBySide.RightNumWidth > 0 {
			rightNumWidth = sideBySide.RightNumWidth
		}
	}

	available := totalWidth - 1
	if available < 0 {
		available = 0
	}
	metrics.Available = available

	leftMinPane := sideLineGutterWidth(leftNumWidth, hideSigns) + 1
	rightMinPane := sideLineGutterWidth(rightNumWidth, hideSigns) + 1
	if leftMinPane+rightMinPane > available {
		center := available / 2
		metrics.MinOffset = center
		metrics.MaxOffset = center
		return metrics
	}

	metrics.MinOffset = leftMinPane
	metrics.MaxOffset = available - rightMinPane
	return metrics
}

func sideBySidePaneLayout(totalWidth int, sideBySide *SideBySideRenderedFile, hideSigns bool, splitRatio float64) sidePaneLayout {
	layout := sidePaneLayout{}
	if totalWidth <= 0 {
		return layout
	}

	leftNumWidth := 1
	rightNumWidth := 1
	if sideBySide != nil {
		if sideBySide.LeftNumWidth > 0 {
			leftNumWidth = sideBySide.LeftNumWidth
		}
		if sideBySide.RightNumWidth > 0 {
			rightNumWidth = sideBySide.RightNumWidth
		}
	}

	layout.LeftPaneX = 0
	layout.LeftGutterWidth = sideLineGutterWidth(leftNumWidth, hideSigns)
	layout.RightGutterWidth = sideLineGutterWidth(rightNumWidth, hideSigns)

	dividerWidth := 1
	layout.DividerWidth = dividerWidth

	metrics := sideBySideDividerMetrics(totalWidth, sideBySide, hideSigns)
	available := metrics.Available
	dividerOffset := available / 2
	if available > 0 {
		scaled := float64(available) * clampSideBySideSplitRatio(splitRatio)
		dividerOffset = int(math.Floor(scaled + 1e-9))
	}
	dividerOffset = clampInt(dividerOffset, metrics.MinOffset, metrics.MaxOffset)

	layout.LeftPaneWidth = dividerOffset
	layout.RightPaneWidth = available - layout.LeftPaneWidth
	layout.DividerX = dividerOffset
	layout.RightPaneX = layout.DividerX + dividerWidth

	layout.LeftContentWidth = layout.LeftPaneWidth - layout.LeftGutterWidth
	layout.RightContentWidth = layout.RightPaneWidth - layout.RightGutterWidth
	if layout.LeftPaneWidth <= 0 {
		layout.LeftContentWidth = 0
	} else if layout.LeftContentWidth <= 0 {
		layout.LeftContentWidth = 1
	}
	if layout.RightPaneWidth <= 0 {
		layout.RightContentWidth = 0
	} else if layout.RightContentWidth <= 0 {
		layout.RightContentWidth = 1
	}
	return layout
}

func sideBySideMaxScrollX(sideBySide *SideBySideRenderedFile, hideSigns bool, viewportWidth int, splitRatio float64) int {
	if sideBySide == nil || viewportWidth <= 0 {
		return 0
	}
	panes := sideBySidePaneLayout(viewportWidth, sideBySide, hideSigns, splitRatio)

	leftVisible := panes.LeftContentWidth
	rightVisible := panes.RightContentWidth
	leftMax := max(1, sideBySide.LeftMaxContentWidth)
	rightMax := max(1, sideBySide.RightMaxContentWidth)

	leftScroll := leftMax - leftVisible
	if leftScroll < 0 {
		leftScroll = 0
	}
	rightScroll := rightMax - rightVisible
	if rightScroll < 0 {
		rightScroll = 0
	}
	return max(leftScroll, rightScroll)
}

func sideBySideStateGutterWidth(rendered *RenderedFile, sideBySide *SideBySideRenderedFile, hideSigns bool, viewportWidth int, splitRatio float64) int {
	if viewportWidth <= 0 {
		return 0
	}

	maxContent := renderedMaxContentWidth(rendered, sideBySide)
	maxScrollX := sideBySideMaxScrollX(sideBySide, hideSigns, viewportWidth, splitRatio)
	visibleContent := maxContent - maxScrollX
	if visibleContent < 0 {
		visibleContent = 0
	}
	if visibleContent > viewportWidth {
		visibleContent = viewportWidth
	}
	gutterWidth := viewportWidth - visibleContent
	if gutterWidth < 0 {
		return 0
	}
	return gutterWidth
}

func wrappedSideContentHeight(rows []SideBySideRenderedRow, panes sidePaneLayout, fullWidth int) int {
	if len(rows) == 0 {
		return 1
	}
	total := 0
	for _, row := range rows {
		total += wrappedSideRowCount(row, panes, fullWidth)
	}
	if total <= 0 {
		return 1
	}
	return total
}

func wrappedSideRowAtRow(rows []SideBySideRenderedRow, panes sidePaneLayout, fullWidth int, rowIdx int) (SideBySideRenderedRow, int, bool) {
	_, row, wrapRow, ok := wrappedSideRowAtRowWithIndex(rows, panes, fullWidth, rowIdx)
	return row, wrapRow, ok
}

func wrappedSideRowAtRowWithIndex(rows []SideBySideRenderedRow, panes sidePaneLayout, fullWidth int, rowIdx int) (itemIdx int, row SideBySideRenderedRow, wrapRow int, ok bool) {
	if rowIdx < 0 {
		return 0, SideBySideRenderedRow{}, 0, false
	}
	remaining := rowIdx
	for idx, row := range rows {
		rowsForItem := wrappedSideRowCount(row, panes, fullWidth)
		if remaining < rowsForItem {
			return idx, row, remaining, true
		}
		remaining -= rowsForItem
	}
	return 0, SideBySideRenderedRow{}, 0, false
}

func wrappedSideRowCount(row SideBySideRenderedRow, panes sidePaneLayout, fullWidth int) int {
	if row.Shared != nil {
		return wrappedLineRowCount(*row.Shared, max(1, fullWidth))
	}
	leftRows := wrappedSideCellRowCount(row.Left, max(1, panes.LeftContentWidth))
	rightRows := wrappedSideCellRowCount(row.Right, max(1, panes.RightContentWidth))
	return max(leftRows, rightRows)
}

func wrappedSideCellRowCount(cell *RenderedSideCell, wrapWidth int) int {
	if cell == nil {
		return 1
	}
	return wrapRowCount(cell.Segments, cell.ContentWidth, wrapWidth)
}

func (s *DiffViewState) unifiedWrapPrefixSums(rendered *RenderedFile, wrapWidth int) []int {
	if s != nil && s.unifiedWrapRendered == rendered && s.unifiedWrapWidth == wrapWidth && len(s.unifiedWrapOffsets) == len(rendered.Lines)+1 {
		return s.unifiedWrapOffsets
	}
	offsets := make([]int, len(rendered.Lines)+1)
	total := 0
	for i, line := range rendered.Lines {
		offsets[i] = total
		total += wrappedLineRowCount(line, wrapWidth)
	}
	offsets[len(rendered.Lines)] = total
	if s != nil {
		s.unifiedWrapRendered = rendered
		s.unifiedWrapWidth = wrapWidth
		s.unifiedWrapOffsets = offsets
	}
	return offsets
}

func (s *DiffViewState) splitWrapPrefixSums(sideBySide *SideBySideRenderedFile, width int, hideSigns bool, ratio float64, panes sidePaneLayout) []int {
	if s != nil && s.splitWrapSide == sideBySide && s.splitWrapWidth == width && s.splitWrapHideSigns == hideSigns && s.splitWrapRatio == ratio && len(s.splitWrapOffsets) == len(sideBySide.Rows)+1 {
		return s.splitWrapOffsets
	}
	offsets := make([]int, len(sideBySide.Rows)+1)
	total := 0
	for i, row := range sideBySide.Rows {
		offsets[i] = total
		total += wrappedSideRowCount(row, panes, width)
	}
	offsets[len(sideBySide.Rows)] = total
	if s != nil {
		s.splitWrapSide = sideBySide
		s.splitWrapWidth = width
		s.splitWrapHideSigns = hideSigns
		s.splitWrapRatio = ratio
		s.splitWrapOffsets = offsets
	}
	return offsets
}

func lookupWrapOffset(offsets []int, visualRow int) (itemIdx int, wrapRow int, ok bool) {
	n := len(offsets) - 1
	if n <= 0 || visualRow < 0 || visualRow >= offsets[n] {
		return 0, 0, false
	}
	// Find largest itemIdx such that offsets[itemIdx] <= visualRow.
	idx := sort.Search(n, func(i int) bool { return offsets[i+1] > visualRow })
	if idx >= n {
		return 0, 0, false
	}
	return idx, visualRow - offsets[idx], true
}

func (d DiffView) unifiedCommentOverlays(rendered *RenderedFile) (oldGaps, newGaps map[int]DiffCommentRange, firstBoth map[int]bool) {
	if len(d.CommentRanges) == 0 {
		return nil, nil, nil
	}
	if d.State != nil && d.State.gapCacheUnified == rendered && slices.Equal(d.State.gapCacheRanges, d.CommentRanges) {
		return d.State.gapCacheOld, d.State.gapCacheNew, d.State.gapCacheFirstBoth
	}
	oldNumbers, newNumbers := make([]int, len(rendered.Lines)), make([]int, len(rendered.Lines))
	for i, line := range rendered.Lines {
		oldNumbers[i], newNumbers[i] = line.OldLine, line.NewLine
		if line.OldLine == 0 && line.NewLine == 0 {
			oldNumbers[i], newNumbers[i] = -1, -1
		}
	}
	oldGaps = d.commentGapRails("old", oldNumbers, true)
	newGaps = d.commentGapRails("new", newNumbers, true)
	firstBoth = d.firstBothRows(rendered.Lines)
	if d.State != nil {
		d.State.gapCacheUnified = rendered
		d.State.gapCacheSplit = nil
		d.State.gapCacheRanges = append([]DiffCommentRange(nil), d.CommentRanges...)
		d.State.gapCacheOld = oldGaps
		d.State.gapCacheNew = newGaps
		d.State.gapCacheFirstBoth = firstBoth
	}
	return oldGaps, newGaps, firstBoth
}

func (d DiffView) splitCommentOverlays(sideBySide *SideBySideRenderedFile) (oldGaps, newGaps map[int]DiffCommentRange) {
	if len(d.CommentRanges) == 0 {
		return nil, nil
	}
	if d.State != nil && d.State.gapCacheSplit == sideBySide && slices.Equal(d.State.gapCacheRanges, d.CommentRanges) {
		return d.State.gapCacheOld, d.State.gapCacheNew
	}
	oldNumbers, newNumbers := make([]int, len(sideBySide.Rows)), make([]int, len(sideBySide.Rows))
	for i, row := range sideBySide.Rows {
		if row.Shared != nil {
			oldNumbers[i], newNumbers[i] = -1, -1
			continue
		}
		if row.Left != nil {
			oldNumbers[i] = row.Left.LineNumber
		}
		if row.Right != nil {
			newNumbers[i] = row.Right.LineNumber
		}
	}
	oldGaps = d.commentGapRails("old", oldNumbers, false)
	newGaps = d.commentGapRails("new", newNumbers, false)
	if d.State != nil {
		d.State.gapCacheUnified = nil
		d.State.gapCacheSplit = sideBySide
		d.State.gapCacheRanges = append([]DiffCommentRange(nil), d.CommentRanges...)
		d.State.gapCacheOld = oldGaps
		d.State.gapCacheNew = newGaps
		d.State.gapCacheFirstBoth = nil
	}
	return oldGaps, newGaps
}

func (d DiffView) Render(ctx *t.RenderContext) {
	if ctx.Width <= 0 || ctx.Height <= 0 || d.State == nil {
		return
	}

	rendered := d.State.Rendered.Get()
	if rendered == nil {
		rendered = buildMetaRenderedFile("Diff", []string{"No diff content to display."})
	}
	var sideBySide *SideBySideRenderedFile
	if d.LayoutMode == DiffLayoutSideBySide {
		sideBySide = d.State.SideBySide.Get()
		if sideBySide == nil {
			sideBySide = buildSideBySideFromRendered(rendered)
		}
	}

	clip := ctx.ClipBounds()
	visibleStart := 0
	if clip.Y > ctx.Y {
		visibleStart = clip.Y - ctx.Y
	}
	if visibleStart < 0 {
		visibleStart = 0
	}
	visibleEnd := ctx.Height
	clipEnd := clip.Y + clip.Height - ctx.Y
	if clipEnd < visibleEnd {
		visibleEnd = clipEnd
	}
	if visibleEnd > ctx.Height {
		visibleEnd = ctx.Height
	}
	if visibleEnd <= visibleStart {
		return
	}

	gutterWidth := renderedGutterWidth(rendered, d.HideChangeSigns)
	if d.LayoutMode == DiffLayoutSideBySide {
		gutterWidth = sideBySideStateGutterWidth(
			rendered,
			sideBySide,
			d.HideChangeSigns,
			ctx.Width,
			d.sideBySideSplitRatio(),
		)
	}
	if d.State.viewportWidth != ctx.Width || d.State.viewportHeight != visibleEnd-visibleStart {
		d.State.SetViewport(ctx.Width, visibleEnd-visibleStart, gutterWidth)
	}

	scrollY := d.State.ScrollY.Get()
	if d.VerticalScroll != nil {
		scrollY = d.VerticalScroll.Offset.Get()
		if d.State.ScrollY.Peek() != scrollY {
			d.State.ScrollY.Set(scrollY)
		}
	}
	scrollX := d.State.ScrollX.Get()
	if d.HardWrap {
		scrollX = 0
		if d.State.ScrollX.Peek() != 0 {
			d.State.ScrollX.Set(0)
		}
	}
	if scrollY < 0 {
		scrollY = 0
	}
	if scrollX < 0 {
		scrollX = 0
	}

	blankLine := strings.Repeat(" ", ctx.Width)
	if d.LayoutMode == DiffLayoutSideBySide {
		d.renderSideBySide(ctx, sideBySide, visibleStart, visibleEnd, scrollY, scrollX, blankLine)
		return
	}

	oldGaps, newGaps, firstBoth := d.unifiedCommentOverlays(rendered)
	hover := d.currentHover()
	hoverEmit := d.unifiedGutterHoverEmission(rendered, hover)
	wrapWidth := max(1, ctx.Width-gutterWidth)
	var wrapOffsets []int
	wrapLineIdx, wrapRowOffset, wrapOK := 0, 0, false
	if d.HardWrap {
		wrapOffsets = d.State.unifiedWrapPrefixSums(rendered, wrapWidth)
		firstContentRow := visibleStart
		if d.VerticalScroll == nil {
			firstContentRow = scrollY + visibleStart
		}
		wrapLineIdx, wrapRowOffset, wrapOK = lookupWrapOffset(wrapOffsets, firstContentRow)
	}
	gutterCols := min(gutterWidth, ctx.Width)
	beaconTop, beaconBot := -1, -1
	for row := visibleStart; row < visibleEnd; row++ {
		contentRow := row
		if d.VerticalScroll == nil {
			contentRow = scrollY + row
		}

		var line RenderedDiffLine
		lineIdx := contentRow
		contentScrollX, contentColumns := scrollX, max(0, ctx.Width-gutterWidth)
		continuation := false
		if d.HardWrap {
			if !wrapOK || wrapLineIdx >= len(rendered.Lines) {
				ctx.DrawText(0, row, blankLine)
				continue
			}
			lineIdx = wrapLineIdx
			line = rendered.Lines[lineIdx]
			contentScrollX, contentColumns = wrapRowSpan(line.Segments, line.ContentWidth, wrapWidth, wrapRowOffset)
			continuation = wrapRowOffset > 0
			wrapRowOffset++
			if wrapRowOffset >= wrapOffsets[wrapLineIdx+1]-wrapOffsets[wrapLineIdx] {
				wrapLineIdx++
				wrapRowOffset = 0
			}
		} else {
			if contentRow < 0 || contentRow >= len(rendered.Lines) {
				ctx.DrawText(0, row, blankLine)
				continue
			}
			line = rendered.Lines[contentRow]
			contentScrollX = horizontalScrollXForLine(line.Kind, contentScrollX)
		}

		styleKind := d.moveStyle(line.Kind, line.Move)
		selected := d.State.LineSelected(lineIdx)
		gutterHovered := d.commentHovered(hover, lineIdx, DiffSelectionLaneNone) && (line.OldLine > 0 || line.NewLine > 0)
		focusedComment := len(d.CommentRanges) > 0 && (d.hasFocusedComment("old", line.OldLine) || d.hasFocusedComment("new", line.NewLine))
		var rowBg t.Color
		hasRowBg := false
		if selected {
			rowBg = d.lineSelectionBackground(styleKind)
			hasRowBg = true
		} else {
			if lineStyle, ok := d.Palette.LineStyleForKind(styleKind); ok && lineStyle.BackgroundColor != nil && lineStyle.BackgroundColor.IsSet() {
				rowBg = lineStyle.BackgroundColor.ColorAt(ctx.Width, 1, 0, 0)
				hasRowBg = true
			}
			if focusedComment {
				rowBg = d.focusedCommentLineBackground(styleKind)
				hasRowBg = true
			}
			if gutterHovered {
				rowBg = d.gutterHoverBackground(rowBg, hasRowBg)
				hasRowBg = true
			}
		}
		if d.gapHovered(hover, lineIdx, line) {
			rowBg = d.hoverBackground(rowBg, hasRowBg)
			hasRowBg = true
		}

		// A selection tints the code only. Its gutter keeps the diff's own
		// colours and gains a bar down the left edge. A focused comment and a
		// hovered gutter subtly highlight both gutter (including +/-) and code.
		var gutterBg t.Color
		hasGutterBg := false
		if gutterCols > 0 {
			if gutterStyle, ok := d.Palette.GutterStyleForKind(styleKind); ok && gutterStyle.BackgroundColor != nil && gutterStyle.BackgroundColor.IsSet() {
				gutterBg = gutterStyle.BackgroundColor.ColorAt(gutterWidth, 1, 0, 0)
				hasGutterBg = true
			}
			if !selected && focusedComment {
				gutterBg = d.focusedCommentGutterBackground(styleKind)
				hasGutterBg = true
			}
			if gutterHovered {
				gutterBg = d.gutterHoverBackground(gutterBg, hasGutterBg)
				hasGutterBg = true
			}
		}

		if hasGutterBg || (selected && gutterCols > 0) {
			if gutterCols > 0 {
				ctx.DrawText(0, row, " ")
			}
			if hasGutterBg && gutterCols > 1 {
				ctx.FillRect(1, row, gutterCols-1, 1, gutterBg)
			} else if gutterCols > 1 {
				ctx.DrawText(1, row, blankLine[1:gutterCols])
			}
			if hasRowBg {
				if ctx.Width > gutterCols {
					ctx.FillRect(gutterCols, row, ctx.Width-gutterCols, 1, rowBg)
				}
			} else if ctx.Width > gutterCols {
				ctx.DrawText(gutterCols, row, blankLine[gutterCols:])
			}
		} else if hasRowBg {
			ctx.FillRect(0, row, ctx.Width, 1, rowBg)
		} else {
			ctx.DrawText(0, row, blankLine)
		}

		gutterLine := line
		if continuation {
			gutterLine.OldLine = 0
			gutterLine.NewLine = 0
			gutterLine.Prefix = " "
		}
		d.renderGutterLine(ctx, rendered, row, gutterLine)
		if styleKind == renderedLineMovedActive {
			d.tintMoveGutter(ctx, 0, row, gutterCols, true)
		}
		if gutterCols > 0 {
			d.drawChangeBorder(ctx, 0, row, styleKind, gutterBg, hasGutterBg)
		}
		if len(d.CommentRanges) > 0 {
			resolvedBg := d.resolvedGutterBg(gutterBg, hasGutterBg)
			d.renderUnifiedCommentGutter(ctx, rendered, row, line, continuation, firstBoth[lineIdx], resolvedBg)
			if mark, ok := oldGaps[lineIdx]; ok {
				d.renderGapRail(ctx, row, rendered.OldNumWidth, 0, mark, resolvedBg)
			}
			if mark, ok := newGaps[lineIdx]; ok {
				d.renderGapRail(ctx, row, rendered.OldNumWidth+1+rendered.NewNumWidth, 0, mark, resolvedBg)
			}
		}
		if selected && gutterCols > 0 && styleKind != renderedLineMovedActive {
			d.drawSelectionBar(ctx, 0, row, gutterBg, hasGutterBg)
		}
		if hoverEmit.active && gutterCols > 0 {
			focusedBar := focusedComment || oldGaps[lineIdx].Focused || newGaps[lineIdx].Focused
			d.drawUnifiedGutterHoverRail(ctx, rendered, hoverEmit, row, contentRow, lineIdx, line, selected, focusedBar, gutterBg, hasGutterBg)
		}
		if !continuation && gutterHovered {
			d.drawCommentAffordance(ctx, row, 0, 1, rendered.OldNumWidth+1+rendered.NewNumWidth, gutterCols, gutterBg, hasGutterBg)
		}
		d.renderContentLine(ctx, row, lineIdx, gutterWidth, contentColumns, line, contentScrollX, d.rowSelectionTint(selected, gutterHovered))
		if line.Move != nil {
			d.drawMoveLabel(ctx, row, gutterWidth, ctx.Width, line.moveLink(), contentScrollX)
		}
		if d.Beacon != nil && d.Beacon.cue != nil && lineIdx >= d.Beacon.startRow && lineIdx <= d.Beacon.endRow {
			if beaconTop < 0 {
				beaconTop = row
			}
			beaconBot = row
		}
	}
	if beaconTop >= 0 {
		theme := ctx.Theme()
		ctx.DrawBackdrop(0, beaconTop, ctx.Width, beaconBot-beaconTop+1,
			fx.BeaconBackdrop(d.Beacon.cue, theme.Primary, theme).WithOrigin(d.Beacon.originX))
	}
}

func (d DiffView) renderSideBySide(ctx *t.RenderContext, sideBySide *SideBySideRenderedFile, visibleStart int, visibleEnd int, scrollY int, scrollX int, blankLine string) {
	if sideBySide == nil {
		return
	}

	panes := sideBySidePaneLayout(ctx.Width, sideBySide, d.HideChangeSigns, d.sideBySideSplitRatio())
	oldGaps, newGaps := d.splitCommentOverlays(sideBySide)
	hover := d.currentHover()
	hoverEmit := d.splitGutterHoverEmission(sideBySide, hover)
	var wrapOffsets []int
	wrapItemIdx, wrapRowOffset, wrapOK := 0, 0, false
	if d.HardWrap {
		wrapOffsets = d.State.splitWrapPrefixSums(sideBySide, ctx.Width, d.HideChangeSigns, d.sideBySideSplitRatio(), panes)
		firstContentRow := visibleStart
		if d.VerticalScroll == nil {
			firstContentRow = scrollY + visibleStart
		}
		wrapItemIdx, wrapRowOffset, wrapOK = lookupWrapOffset(wrapOffsets, firstContentRow)
	}
	beaconTop, beaconBot := -1, -1
	for row := visibleStart; row < visibleEnd; row++ {
		contentRow := row
		if d.VerticalScroll == nil {
			contentRow = scrollY + row
		}

		var line SideBySideRenderedRow
		wrapRow := 0
		rowIdx := contentRow
		ok := false
		if d.HardWrap {
			if wrapOK && wrapItemIdx < len(sideBySide.Rows) {
				rowIdx = wrapItemIdx
				line = sideBySide.Rows[rowIdx]
				wrapRow = wrapRowOffset
				ok = true
				wrapRowOffset++
				if wrapRowOffset >= wrapOffsets[wrapItemIdx+1]-wrapOffsets[wrapItemIdx] {
					wrapItemIdx++
					wrapRowOffset = 0
				}
			}
		} else if contentRow >= 0 && contentRow < len(sideBySide.Rows) {
			line = sideBySide.Rows[contentRow]
			ok = true
		}
		if !ok {
			ctx.DrawText(0, row, blankLine)
			continue
		}

		if line.Shared != nil {
			d.renderSideSharedRow(ctx, row, rowIdx, *line.Shared, wrapRow, scrollX, blankLine)
			if d.Beacon != nil && d.Beacon.cue != nil && rowIdx >= d.Beacon.startRow && rowIdx <= d.Beacon.endRow {
				if beaconTop < 0 {
					beaconTop = row
				}
				beaconBot = row
			}
			continue
		}

		rowHovered := d.renderSidePairedRow(ctx, row, rowIdx, panes, sideBySide, line, hover, wrapRow, scrollX, blankLine)
		selected := d.State.LineSelected(rowIdx)
		var oldGapFocused, newGapFocused bool
		if len(oldGaps) > 0 || len(newGaps) > 0 {
			gapBg := d.commentTheme.Background
			if selected {
				gapBg = d.lineSelectionBackground(RenderedLineContext)
			} else if rowHovered {
				gapBg = d.gutterHoverBackground(gapBg, false)
			}
			if mark, ok := oldGaps[rowIdx]; ok {
				oldGapFocused = mark.Focused
				d.renderGapRail(ctx, row, panes.LeftPaneX+sideNumWidthForPane(true, sideBySide), panes.LeftPaneX, mark, gapBg)
			}
			if mark, ok := newGaps[rowIdx]; ok {
				newGapFocused = mark.Focused
				d.renderGapRail(ctx, row, panes.RightPaneX+sideNumWidthForPane(false, sideBySide), panes.DividerX, mark, gapBg)
			}
		}
		if hoverEmit.active {
			d.drawSplitGutterHoverRail(ctx, sideBySide, hoverEmit, panes, row, contentRow, rowIdx, line, selected, rowHovered, oldGapFocused, newGapFocused)
		}
		if d.Beacon != nil && d.Beacon.cue != nil && rowIdx >= d.Beacon.startRow && rowIdx <= d.Beacon.endRow {
			if beaconTop < 0 {
				beaconTop = row
			}
			beaconBot = row
		}
	}
	if beaconTop >= 0 {
		theme := ctx.Theme()
		ctx.DrawBackdrop(0, beaconTop, ctx.Width, beaconBot-beaconTop+1,
			fx.BeaconBackdrop(d.Beacon.cue, theme.Primary, theme).WithOrigin(d.Beacon.originX))
	}

	if d.State != nil && d.State.SideDividerOverlayVisible() {
		d.renderSideDividerSizeOverlay(ctx, panes, d.sideDividerOverlayRow(visibleStart, visibleEnd))
	}
}

func (d DiffView) sideDividerOverlayRow(visibleStart int, visibleEnd int) int {
	if visibleEnd <= visibleStart {
		return visibleStart
	}
	return visibleStart + (visibleEnd-visibleStart)/3
}

func (d DiffView) renderSideDividerSizeOverlay(ctx *t.RenderContext, panes sidePaneLayout, row int) {
	if panes.DividerWidth <= 0 || row < 0 || row >= ctx.Height {
		return
	}

	leftText, leftX, rightText, rightX := sideDividerSizeOverlayLayout(panes, ctx.Width)
	overlayStyle := d.sideDividerSizeOverlayStyle()

	if leftText != "" {
		ctx.DrawStyledText(leftX, row, leftText, overlayStyle)
	}
	if panes.DividerX >= 0 && panes.DividerX < ctx.Width {
		dividerStyle := overlayStyle
		dividerStyle.Reverse = true
		ctx.DrawStyledText(panes.DividerX, row, sideDividerRune, dividerStyle)
	}
	if rightText != "" {
		ctx.DrawStyledText(rightX, row, rightText, overlayStyle)
	}
}

func (d DiffView) sideDividerSizeOverlayStyle() t.Style {
	overlayFg := t.BrightWhite
	overlayBg := t.Black.WithAlpha(0.7)
	if theme, ok := t.GetTheme(t.CurrentThemeName()); ok {
		overlayFg = theme.SecondaryText
		overlayBg = theme.SecondaryBg
	}
	return t.Style{
		ForegroundColor: overlayFg,
		BackgroundColor: overlayBg,
		Bold:            true,
	}
}

func sideDividerSizeOverlayLayout(panes sidePaneLayout, viewportWidth int) (leftText string, leftX int, rightText string, rightX int) {
	if viewportWidth <= 0 {
		return "", 0, "", 0
	}

	leftNumber := strconv.Itoa(max(0, panes.LeftPaneWidth))
	rightText = strconv.Itoa(max(0, panes.RightPaneWidth))

	availableLeft := panes.DividerX
	if availableLeft <= 0 {
		leftText = ""
		leftX = panes.DividerX
	} else {
		// Keep the rightmost digits visible when space is constrained.
		digitSlots := availableLeft
		usePadding := availableLeft >= 2
		if usePadding {
			digitSlots = availableLeft - 1
		}
		if digitSlots > len(leftNumber) {
			digitSlots = len(leftNumber)
		}
		if digitSlots <= 0 {
			leftText = ""
		} else {
			leftText = leftNumber[len(leftNumber)-digitSlots:]
		}
		if leftText != "" {
			withArrow := "← " + leftText
			required := ansi.StringWidth(withArrow)
			if usePadding {
				required++
			}
			if required <= availableLeft {
				leftText = withArrow
			}
		}
		if usePadding && leftText != "" {
			leftText += " "
		}
		leftX = panes.DividerX - ansi.StringWidth(leftText)
	}

	rightX = panes.DividerX + panes.DividerWidth
	if rightX >= viewportWidth {
		rightText = ""
		return leftText, leftX, rightText, rightX
	}
	maxRightChars := viewportWidth - rightX
	if maxRightChars <= 0 {
		rightText = ""
	} else {
		withArrow := rightText + " →"
		if ansi.StringWidth(withArrow) <= maxRightChars {
			rightText = withArrow
		} else if len(rightText) > maxRightChars {
			rightText = rightText[:maxRightChars]
		}
	}

	return leftText, leftX, rightText, rightX
}

func (d DiffView) renderSideSharedRow(ctx *t.RenderContext, row int, rowIdx int, line RenderedDiffLine, wrapRow int, scrollX int, blankLine string) {
	selected := d.State.LineSelected(rowIdx)
	var bg t.Color
	hasBg := false
	if selected {
		bg, hasBg = d.lineSelectionBackground(line.Kind), true
	} else if lineStyle, ok := d.Palette.LineStyleForKind(line.Kind); ok && lineStyle.BackgroundColor != nil && lineStyle.BackgroundColor.IsSet() {
		bg, hasBg = lineStyle.BackgroundColor.ColorAt(ctx.Width, 1, 0, 0), true
	}
	if d.gapHovered(d.currentHover(), rowIdx, line) {
		bg, hasBg = d.hoverBackground(bg, hasBg), true
	}
	if hasBg {
		ctx.FillRect(0, row, ctx.Width, 1, bg)
	} else {
		ctx.DrawText(0, row, blankLine)
	}

	contentScrollX, contentColumns := scrollX, ctx.Width
	if d.HardWrap {
		contentScrollX, contentColumns = wrapRowSpan(line.Segments, line.ContentWidth, max(1, ctx.Width), wrapRow)
	} else {
		contentScrollX = horizontalScrollXForLine(line.Kind, contentScrollX)
	}
	selectionStart, selectionEnd, hasSelection := d.State.SelectionRangeForSideRow(rowIdx, DiffSelectionLaneShared)
	d.renderSegmentsWithSearch(ctx, row, 0, min(ctx.Width, contentColumns), line.Segments, contentScrollX, selectionStart, selectionEnd, hasSelection, d.rowSelectionTint(selected, false), d.searchSpansFor(rowIdx, "shared"))
}

func (d DiffView) renderSidePairedRow(ctx *t.RenderContext, row int, rowIdx int, panes sidePaneLayout, sideBySide *SideBySideRenderedFile, line SideBySideRenderedRow, hover diffHover, wrapRow int, scrollX int, blankLine string) bool {
	leftAffordance := d.commentHovered(hover, rowIdx, DiffSelectionLaneLeft) && line.Left != nil && line.Left.LineNumber > 0
	rightAffordance := d.commentHovered(hover, rowIdx, DiffSelectionLaneRight) && line.Right != nil && line.Right.LineNumber > 0
	rowHovered := leftAffordance || rightAffordance
	selected := d.State.LineSelected(rowIdx)
	d.renderSideCell(
		ctx,
		row,
		rowIdx,
		panes.LeftPaneX,
		panes.LeftPaneWidth,
		panes.LeftGutterWidth,
		max(1, sideNumWidthForPane(true, sideBySide)),
		line.Left,
		true,
		leftAffordance,
		rowHovered,
		wrapRow,
		scrollX,
		blankLine,
	)
	d.renderSideCell(
		ctx,
		row,
		rowIdx,
		panes.RightPaneX,
		panes.RightPaneWidth,
		panes.RightGutterWidth,
		max(1, sideNumWidthForPane(false, sideBySide)),
		line.Right,
		false,
		rightAffordance,
		rowHovered,
		wrapRow,
		scrollX,
		blankLine,
	)
	d.renderSideDivider(ctx, row, panes, line, selected, rowHovered)
	return rowHovered
}

func (d DiffView) renderSideDivider(ctx *t.RenderContext, row int, panes sidePaneLayout, line SideBySideRenderedRow, selected bool, rowHovered bool) {
	if !shouldRenderSideDivider(line) {
		return
	}
	if panes.DividerWidth <= 0 {
		return
	}
	x := panes.DividerX
	if x < 0 || x >= ctx.Width {
		return
	}

	dragging := d.State != nil && d.State.SideDividerDragging()
	if !dragging && line.Right != nil {
		rightFocused := len(d.CommentRanges) > 0 && d.hasFocusedComment("new", line.Right.LineNumber)
		styleKind := d.moveStyle(line.Right.Kind, line.Right.Move)
		if (selected && styleKind != renderedLineMovedActive) || rightFocused {
			fg := d.commentTheme.Primary
			if d.State.SideDividerHovered() {
				fg = dividerHoverColor(d.commentTheme, fg)
			}
			drawCommentBoxEdge(ctx, x, row, fg, d.commentTheme.Background)
			return
		}
		if borderColor, ok := d.Palette.ChangeBorderColorForKind(styleKind); ok {
			gutterBg := d.commentTheme.Background
			hasGutterBg := false
			if gutterStyle, ok := d.Palette.GutterStyleForKind(styleKind); ok && gutterStyle.BackgroundColor != nil && gutterStyle.BackgroundColor.IsSet() {
				gutterBg = gutterStyle.BackgroundColor.ColorAt(1, 1, 0, 0)
				hasGutterBg = true
			}
			if rowHovered {
				gutterBg = d.gutterHoverBackground(gutterBg, hasGutterBg)
				hasGutterBg = true
			}
			fg := borderColor.BlendOver(d.resolvedGutterBg(gutterBg, hasGutterBg))
			if d.State.SideDividerHovered() {
				fg = dividerHoverColor(d.commentTheme, fg)
			}
			drawCommentBoxEdge(ctx, x, row, fg, d.commentTheme.Background)
			return
		}
	}

	style, ok := d.sideDividerStyle(line)
	if !ok {
		ctx.DrawText(x, row, sideDividerRune)
		return
	}
	fg := style.ForegroundColor.ColorAt(1, 1, 0, 0)
	drawCommentBoxEdge(ctx, x, row, fg, d.commentTheme.Background)
}

func shouldRenderSideDivider(line SideBySideRenderedRow) bool {
	return line.Right != nil || line.Left != nil
}

func (d DiffView) sideDividerStyle(line SideBySideRenderedRow) (t.Style, bool) {
	role, _, ok := sideDividerLineNumberRole(line)
	if !ok {
		return t.Style{}, false
	}
	span, ok := d.Palette.StyleForRole(role)
	if !ok || !span.Foreground.IsSet() {
		return t.Style{}, false
	}

	dragging := d.State != nil && d.State.SideDividerDragging()
	fg := span.Foreground
	alphaFactor := 0.24
	if dragging {
		alphaFactor = 0.95
	}
	fg = fg.WithAlpha(fg.Alpha() * alphaFactor)
	if !dragging && d.State.SideDividerHovered() {
		fg = dividerHoverColor(d.commentTheme, fg)
	}
	return t.Style{ForegroundColor: fg}, true
}

func sideDividerLineNumberRole(line SideBySideRenderedRow) (TokenRole, RenderedLineKind, bool) {
	if line.Right != nil {
		return sideLineNumberRole(line.Right, false), line.Right.Kind, true
	}
	if line.Left != nil {
		return sideLineNumberRole(line.Left, true), line.Left.Kind, true
	}
	return TokenRoleOldLineNumber, RenderedLineContext, false
}

func (d DiffView) renderSideCell(ctx *t.RenderContext, row int, rowIdx int, paneX int, paneWidth int, gutterWidth int, numWidth int, cell *RenderedSideCell, isLeft bool, affordance bool, rowHovered bool, wrapRow int, scrollX int, blankLine string) {
	if paneWidth <= 0 {
		return
	}

	selected := d.State.LineSelected(rowIdx)
	if cell == nil {
		if selected {
			ctx.FillRect(paneX, row, paneWidth, 1, d.lineSelectionBackground(RenderedLineContext))
		} else if rowHovered {
			ctx.FillRect(paneX, row, paneWidth, 1, d.gutterHoverBackground(d.commentTheme.Background, false))
		}
		return
	}

	styleKind := d.moveStyle(cell.Kind, cell.Move)
	gutterCols := min(gutterWidth, paneWidth)
	focusedComment := len(d.CommentRanges) > 0 && d.hasFocusedComment(sideName(isLeft), cell.LineNumber)
	var cellBg t.Color
	hasCellBg := false
	var gutterBg t.Color
	hasGutterBg := false
	if selected {
		cellBg = d.lineSelectionBackground(styleKind)
		hasCellBg = true
	} else {
		if lineStyle, ok := d.Palette.LineStyleForKind(styleKind); ok && lineStyle.BackgroundColor != nil && lineStyle.BackgroundColor.IsSet() {
			cellBg = lineStyle.BackgroundColor.ColorAt(paneWidth, 1, 0, 0)
			hasCellBg = true
		}
		if focusedComment {
			cellBg = d.focusedCommentLineBackground(styleKind)
			hasCellBg = true
		}
		if rowHovered {
			cellBg = d.gutterHoverBackground(cellBg, hasCellBg)
			hasCellBg = true
		}
	}
	// As in the unified layout, a selection leaves the gutter's own colours
	// alone and marks it with a bar instead. A focused comment and a hovered
	// gutter subtly highlight both gutter (including +/-) and code across the row.
	if gutterCols > 0 {
		if gutterStyle, ok := d.Palette.GutterStyleForKind(styleKind); ok && gutterStyle.BackgroundColor != nil && gutterStyle.BackgroundColor.IsSet() {
			gutterBg = gutterStyle.BackgroundColor.ColorAt(gutterCols, 1, 0, 0)
			hasGutterBg = true
		}
		if !selected && focusedComment {
			gutterBg = d.focusedCommentGutterBackground(styleKind)
			hasGutterBg = true
		}
		if rowHovered {
			gutterBg = d.gutterHoverBackground(gutterBg, hasGutterBg)
			hasGutterBg = true
		}
	}

	if hasGutterBg || (selected && gutterCols > 0) {
		lead := 0
		if isLeft && gutterCols > 0 {
			ctx.DrawText(paneX, row, " ")
			lead = 1
		}
		if hasGutterBg && gutterCols > lead {
			ctx.FillRect(paneX+lead, row, gutterCols-lead, 1, gutterBg)
		} else if gutterCols > lead {
			ctx.DrawText(paneX+lead, row, blankLine[:min(gutterCols-lead, len(blankLine))])
		}
		if rem := paneWidth - gutterCols; rem > 0 {
			if hasCellBg {
				ctx.FillRect(paneX+gutterCols, row, rem, 1, cellBg)
			} else {
				ctx.DrawText(paneX+gutterCols, row, blankLine[:min(rem, len(blankLine))])
			}
		}
	} else if hasCellBg {
		ctx.FillRect(paneX, row, paneWidth, 1, cellBg)
	} else {
		ctx.DrawText(paneX, row, blankLine[:min(paneWidth, len(blankLine))])
	}

	resolvedBg := d.resolvedGutterBg(gutterBg, hasGutterBg)
	visibleWidth := paneWidth - gutterWidth
	if visibleWidth <= 0 {
		visibleWidth = 1
	}
	cellRows := 1
	if d.HardWrap {
		cellRows = wrappedSideCellRowCount(cell, visibleWidth)
	}
	if wrapRow >= cellRows {
		// Keep the range rail continuous through padding beneath a shorter pane.
		if styleKind == renderedLineMovedActive {
			d.tintMoveGutter(ctx, paneX, row, gutterCols, isLeft)
		}
		if isLeft && gutterCols > 0 {
			d.drawChangeBorder(ctx, paneX, row, styleKind, gutterBg, hasGutterBg)
		}
		d.renderSideCommentGutter(ctx, row, paneX, numWidth, gutterCols, isLeft, sideName(isLeft), cell, true, resolvedBg)
		if isLeft && selected && gutterCols > 0 && styleKind != renderedLineMovedActive {
			d.drawSelectionBar(ctx, paneX, row, gutterBg, hasGutterBg)
		}
		return
	}

	continuation := wrapRow > 0
	number := cell.LineNumber
	prefix := cell.Prefix
	if continuation {
		number = 0
		prefix = " "
	}

	x := paneX
	if x < paneX+paneWidth {
		d.drawText(ctx, x, row, lineNumberText(number, numWidth), sideLineNumberRole(cell, isLeft))
	}
	x += numWidth
	if x < paneX+paneWidth {
		ctx.DrawText(x, row, " ")
	}
	x++
	if !d.HideChangeSigns {
		if x < paneX+paneWidth {
			role := TokenRoleDiffPrefixContext
			if cell.Move != nil {
				role = TokenRoleDiffMove
			} else if prefixRole, ok := prefixRoleForLine(cell.Kind); ok {
				role = prefixRole
			}
			d.drawText(ctx, x, row, displayLinePrefix(RenderedDiffLine{Kind: cell.Kind, Prefix: prefix}, d.HideChangeSigns), role)
		}
		x++
		if x < paneX+paneWidth {
			ctx.DrawText(x, row, " ")
		}
	}

	if styleKind == renderedLineMovedActive {
		d.tintMoveGutter(ctx, paneX, row, gutterCols, isLeft)
	}
	if isLeft && gutterCols > 0 {
		d.drawChangeBorder(ctx, paneX, row, styleKind, gutterBg, hasGutterBg)
	}
	d.renderSideCommentGutter(ctx, row, paneX, numWidth, gutterCols, isLeft, sideName(isLeft), cell, continuation, resolvedBg)
	if isLeft && selected && gutterCols > 0 && styleKind != renderedLineMovedActive {
		d.drawSelectionBar(ctx, paneX, row, gutterBg, hasGutterBg)
	}
	if !continuation && affordance && cell.LineNumber > 0 {
		lead := 0
		if isLeft {
			lead = 1
		}
		d.drawCommentAffordance(ctx, row, paneX, lead, numWidth, gutterCols, gutterBg, hasGutterBg)
	}
	contentScrollX, contentColumns := scrollX, paneWidth-gutterWidth
	if d.HardWrap {
		contentScrollX, contentColumns = wrapRowSpan(cell.Segments, cell.ContentWidth, visibleWidth, wrapRow)
	}
	selectionStart, selectionEnd, hasSelection := d.State.SelectionRangeForSideRow(rowIdx, laneForSideCell(isLeft))
	d.renderSegmentsWithSearch(ctx, row, paneX+gutterWidth, min(paneWidth-gutterWidth, contentColumns), cell.Segments, contentScrollX, selectionStart, selectionEnd, hasSelection, d.rowSelectionTint(selected, rowHovered), d.searchSpansFor(rowIdx, sideName(isLeft)))
	if cell.Move != nil {
		d.drawMoveLabel(ctx, row, paneX+gutterWidth, paneX+paneWidth, cell.moveLink(), contentScrollX)
	}
}

// lineSelectionBackground tints the code of a whole selected row, keeping its
// diff colour so removed and added lines stay distinguishable.
func (d DiffView) lineSelectionBackground(kind RenderedLineKind) t.Color {
	bg := d.commentTheme.Background
	if style, ok := d.Palette.LineStyleForKind(kind); ok && style.BackgroundColor != nil && style.BackgroundColor.IsSet() {
		bg = style.BackgroundColor.ColorAt(1, 1, 0, 0)
	}
	return bg.Blend(d.Palette.SelectionBackground(), d.selectionTint())
}

func (d DiffView) selectionTint() float64 {
	if d.State != nil && d.State.hunkFocus {
		return hunkFocusTint
	}
	return lineSelectionTint
}

func (d DiffView) rowSelectionTint(selected, gutterHovered bool) float64 {
	if selected {
		return d.selectionTint()
	}
	if gutterHovered {
		return gutterHoverTint
	}
	return 0
}

// gutterHoverBackground lays a faint selection tint over a line whose gutter
// is hovered, more faded than a whole-line selection or focused hunk.
func (d DiffView) gutterHoverBackground(bg t.Color, hasBg bool) t.Color {
	if !hasBg {
		bg = d.commentTheme.Background
	}
	return bg.Blend(d.Palette.SelectionBackground().WithAlpha(1), gutterHoverTint)
}

func (d DiffView) resolvedGutterBg(gutterBg t.Color, hasGutterBg bool) t.Color {
	if hasGutterBg {
		return gutterBg
	}
	return d.commentTheme.Background
}

// drawChangeBorder draws a subtle coloured stroke along the left edge of added
// and removed lines, aligned flush with the comment box edge and selection bar.
func (d DiffView) drawChangeBorder(ctx *t.RenderContext, x, row int, kind RenderedLineKind, gutterBg t.Color, hasGutterBg bool) {
	borderColor, ok := d.Palette.ChangeBorderColorForKind(kind)
	if !ok {
		return
	}
	stroke := borderColor.BlendOver(d.resolvedGutterBg(gutterBg, hasGutterBg))
	drawCommentBoxEdge(ctx, x, row, stroke, d.commentTheme.Background)
}

// drawSelectionBar marks a selected row at the gutter's left edge with the
// stroke a comment box has down its own left edge, so a selection reads as
// the start of the comment it can become.
func (d DiffView) drawSelectionBar(ctx *t.RenderContext, x, row int, gutterBg t.Color, hasGutterBg bool) {
	drawCommentBoxEdge(ctx, x, row, d.commentTheme.Primary, d.commentTheme.Background)
}

// currentHover is the row under the pointer, or nothing during a drag.
func (d DiffView) currentHover() diffHover {
	if d.State == nil || !d.State.hover.IsValid() || d.State.selectionDragging.Get() {
		return diffHover{}
	}
	return d.State.hover.Get()
}

// gapHovered reports whether the pointer rests on a clickable "Show N lines" row.
func (d DiffView) gapHovered(hover diffHover, rowIdx int, line RenderedDiffLine) bool {
	return hover.Active && hover.Row == rowIdx && d.OnExpandGap != nil && line.Kind == RenderedLineHunkHeader && line.Gap != 0
}

// hoverBackground lays the theme's hover tint over a row, as Terma does for
// the buttons and list rows elsewhere in Aside.
func (d DiffView) hoverBackground(bg t.Color, hasBg bool) t.Color {
	if !hasBg {
		bg = d.commentTheme.Background
	}
	return d.commentTheme.Hover.BlendOver(bg)
}

// commentHovered reports whether a row's gutter in the given pane should offer [+].
func (d DiffView) commentHovered(hover diffHover, rowIdx int, lane DiffSelectionLane) bool {
	return d.CommentAffordance && hover.Active && hover.Gutter && hover.Row == rowIdx && hover.Lane == lane
}

// drawCommentAffordance draws [+] over the end of a line's number, where a
// click starts a comment. It replaces cells already in the gutter, so the
// code never moves; a gutter too narrow for it shows a bare +.
func (d DiffView) drawCommentAffordance(ctx *t.RenderContext, row, x, minLead, numWidth, gutterCols int, gutterBg t.Color, hasGutterBg bool) {
	if !hasGutterBg {
		gutterBg = d.commentTheme.Background
	}
	label := commentAffordance
	// Keep column x clear when a selection/change bar lives inside the gutter (minLead == 1).
	start := x + max(minLead, numWidth-len(label))
	if start+len(label) > x+gutterCols {
		label, start = "+", x+max(minLead, numWidth-1)
	}
	if start+len(label) > x+gutterCols {
		return
	}
	ctx.DrawStyledText(start, row, label, t.Style{ForegroundColor: d.commentTheme.Primary, BackgroundColor: gutterBg, Bold: true})
}

func sideLineNumberRole(cell *RenderedSideCell, isLeft bool) TokenRole {
	if cell.Move != nil {
		return TokenRoleDiffMove
	}
	switch cell.Kind {
	case RenderedLineAdd:
		return TokenRoleLineNumberAdd
	case RenderedLineRemove:
		return TokenRoleLineNumberRemove
	default:
		if isLeft {
			return TokenRoleOldLineNumber
		}
		return TokenRoleNewLineNumber
	}
}

func sideNumWidthForPane(left bool, sideBySide *SideBySideRenderedFile) int {
	if sideBySide == nil {
		return 1
	}
	if left {
		return sideBySide.LeftNumWidth
	}
	return sideBySide.RightNumWidth
}

func (d DiffView) renderGutterLine(ctx *t.RenderContext, rendered *RenderedFile, row int, line RenderedDiffLine) {
	oldNum := lineNumberText(line.OldLine, rendered.OldNumWidth)
	newNum := lineNumberText(line.NewLine, rendered.NewNumWidth)
	oldNumRole, newNumRole := lineNumberRolesForLine(line.Kind)
	if line.Move != nil {
		oldNumRole, newNumRole = TokenRoleDiffMove, TokenRoleDiffMove
	}

	x := 0
	if x < ctx.Width {
		d.drawText(ctx, x, row, oldNum, oldNumRole)
	}
	x += rendered.OldNumWidth
	if x < ctx.Width {
		ctx.DrawText(x, row, " ")
	}
	x++
	if x < ctx.Width {
		d.drawText(ctx, x, row, newNum, newNumRole)
	}
	x += rendered.NewNumWidth
	if x < ctx.Width {
		ctx.DrawText(x, row, " ")
	}
	x++

	if !d.HideChangeSigns {
		prefixRole := TokenRoleDiffPrefixContext
		if line.Move != nil {
			prefixRole = TokenRoleDiffMove
		} else if role, ok := prefixRoleForLine(line.Kind); ok {
			prefixRole = role
		}
		if x < ctx.Width {
			prefix := displayLinePrefix(line, d.HideChangeSigns)
			d.drawText(ctx, x, row, prefix, prefixRole)
		}
		x++
		if x < ctx.Width {
			ctx.DrawText(x, row, " ")
		}
	}
}

func lineNumberRolesForLine(kind RenderedLineKind) (oldRole TokenRole, newRole TokenRole) {
	oldRole = TokenRoleOldLineNumber
	newRole = TokenRoleNewLineNumber
	switch kind {
	case RenderedLineAdd:
		return TokenRoleLineNumberAdd, TokenRoleLineNumberAdd
	case RenderedLineRemove:
		return TokenRoleLineNumberRemove, TokenRoleLineNumberRemove
	default:
		return oldRole, newRole
	}
}

func horizontalScrollXForLine(kind RenderedLineKind, scrollX int) int {
	if kind == RenderedLineHunkHeader {
		return 0
	}
	return scrollX
}

func displayLinePrefix(line RenderedDiffLine, hideChangeSigns bool) string {
	if hideChangeSigns {
		switch line.Kind {
		case RenderedLineAdd, RenderedLineRemove:
			return " "
		}
	}
	prefix := line.Prefix
	if prefix == "" {
		return " "
	}
	return prefix
}

func (d DiffView) renderContentLine(ctx *t.RenderContext, row int, lineIdx int, gutterWidth int, columns int, line RenderedDiffLine, scrollX int, rowTint float64) {
	if gutterWidth >= ctx.Width {
		return
	}

	visibleWidth := min(ctx.Width-gutterWidth, columns)
	if visibleWidth <= 0 {
		return
	}

	selectionStart, selectionEnd, hasSelection := d.State.SelectionRangeForUnifiedLine(lineIdx)
	d.renderSegmentsWithSearch(ctx, row, gutterWidth, visibleWidth, line.Segments, scrollX, selectionStart, selectionEnd, hasSelection, rowTint, d.searchSpansFor(lineIdx, "unified"))
}

// Look up just the row being painted, including wrapped continuations.
func (d DiffView) searchSpansFor(rowIdx int, side string) []diffSearchMatch {
	h := d.SearchHighlights
	if len(h.matches) == 0 {
		return nil
	}
	start := sort.Search(len(h.matches), func(i int) bool {
		m := &h.matches[i]
		return m.SectionIdx > h.section || (m.SectionIdx == h.section && m.Row >= rowIdx)
	})
	// Old and new matches share a row. Skip the other pane if it comes first.
	end := start
	for end < len(h.matches) {
		m := &h.matches[end]
		if m.SectionIdx != h.section || m.Row != rowIdx {
			break
		}
		if m.Side != side {
			if end > start {
				break
			}
			start++
		}
		end++
	}
	return h.matches[start:end]
}

func (d *DiffView) searchHighlightAt(spans []diffSearchMatch, graphemeIdx int) (matched bool, current bool) {
	for i := range spans {
		s := &spans[i]
		if s.Start > graphemeIdx {
			break
		}
		if graphemeIdx < s.End {
			matched = true
			if s == d.SearchHighlights.current {
				return true, true
			}
		}
	}
	return matched, false
}

// rowTint tints segments that paint their own background (intraline
// highlights) the same way as a whole-line selection or gutter hover tints
// the row.
func (d DiffView) renderSegments(ctx *t.RenderContext, row int, startX int, visibleWidth int, segments []RenderedSegment, scrollX int, selectionStart int, selectionEnd int, hasSelection bool, lineSelected bool) {
	d.renderSegmentsWithSearch(ctx, row, startX, visibleWidth, segments, scrollX, selectionStart, selectionEnd, hasSelection, d.rowSelectionTint(lineSelected, false), nil)
}

func (d DiffView) renderSegmentsWithSearch(ctx *t.RenderContext, row int, startX int, visibleWidth int, segments []RenderedSegment, scrollX int, selectionStart int, selectionEnd int, hasSelection bool, rowTint float64, searchSpans []diffSearchMatch) {
	if row < 0 || row >= ctx.Height || visibleWidth <= 0 {
		return
	}

	contentCol := 0
	graphemeIdx := 0
	hasContentGrapheme := false
	endScrollX := scrollX + visibleWidth

	for _, segment := range segments {
		if segment.Text == "" {
			continue
		}
		style := d.styleForSegment(segment)
		if rowTint > 0 && style.BackgroundColor != nil && style.BackgroundColor.IsSet() {
			bg := style.BackgroundColor.ColorAt(1, 1, 0, 0)
			if rowTint == gutterHoverTint {
				style.BackgroundColor = d.gutterHoverBackground(bg, true)
			} else {
				style.BackgroundColor = bg.Blend(d.Palette.SelectionBackground(), rowTint)
			}
		}

		// Fast path for printable ASCII segments (every byte is 1 grapheme, width 1).
		if isPrintableASCII(segment.Text) {
			n := len(segment.Text)
			hasContentGrapheme = true
			if contentCol >= endScrollX {
				return
			}
			if contentCol+n <= scrollX {
				contentCol += n
				graphemeIdx += n
				continue
			}
			visLo := max(0, scrollX-contentCol)
			visHi := min(n, endScrollX-contentCol)
			if !hasSelection && len(searchSpans) == 0 {
				drawX := startX + (contentCol + visLo - scrollX)
				ctx.DrawStyledText(drawX, row, segment.Text[visLo:visHi], style)
			} else {
				// Batch contiguous runs with identical selection/search highlight state.
				stateAt := func(gIdx int) uint8 {
					if hasSelection && selectionContainsGrapheme(gIdx, selectionStart, selectionEnd) {
						return 1
					}
					if matched, current := d.searchHighlightAt(searchSpans, gIdx); matched {
						if current {
							return 2
						}
						return 3
					}
					return 0
				}
				i := visLo
				for i < visHi {
					st := stateAt(graphemeIdx + i)
					runStart := i
					for i < visHi && stateAt(graphemeIdx+i) == st {
						i++
					}
					drawStyle := style
					switch st {
					case 1:
						drawStyle.BackgroundColor = d.Palette.SelectionBackground()
					case 2:
						bg := d.commentTheme.Warning
						fg := t.Black
						if t.BrightWhite.ContrastRatio(bg) > fg.ContrastRatio(bg) {
							fg = t.BrightWhite
						}
						drawStyle.BackgroundColor = bg
						drawStyle.ForegroundColor = fg
						drawStyle.Bold = true
					case 3:
						base := d.commentTheme.Background
						if drawStyle.BackgroundColor != nil && drawStyle.BackgroundColor.IsSet() {
							base = drawStyle.BackgroundColor.ColorAt(1, 1, 0, 0)
						}
						drawStyle.BackgroundColor = base.Blend(d.commentTheme.Warning, .32)
					}
					drawX := startX + (contentCol + runStart - scrollX)
					ctx.DrawStyledText(drawX, row, segment.Text[runStart:i], drawStyle)
				}
			}
			contentCol += n
			graphemeIdx += n
			if contentCol >= endScrollX {
				return
			}
			continue
		}

		remaining := segment.Text
		for len(remaining) > 0 {
			grapheme, width := ansi.FirstGraphemeCluster(remaining, ansi.GraphemeWidth)
			if grapheme == "" {
				break
			}
			if width <= 0 {
				width = ansi.StringWidth(grapheme)
			}
			if width <= 0 {
				width = 1
			}
			hasContentGrapheme = true

			nextCol := contentCol + width
			if nextCol <= scrollX {
				contentCol = nextCol
				remaining = remaining[len(grapheme):]
				graphemeIdx++
				continue
			}
			if contentCol >= endScrollX {
				return
			}

			drawX := startX + (contentCol - scrollX)
			if drawX >= startX && drawX < startX+visibleWidth {
				drawStyle := style
				if hasSelection && selectionContainsGrapheme(graphemeIdx, selectionStart, selectionEnd) {
					drawStyle.BackgroundColor = d.Palette.SelectionBackground()
				} else if matched, current := d.searchHighlightAt(searchSpans, graphemeIdx); matched {
					if current {
						bg := d.commentTheme.Warning
						fg := t.Black
						if t.BrightWhite.ContrastRatio(bg) > fg.ContrastRatio(bg) {
							fg = t.BrightWhite
						}
						drawStyle.BackgroundColor = bg
						drawStyle.ForegroundColor = fg
						drawStyle.Bold = true
					} else {
						base := d.commentTheme.Background
						if drawStyle.BackgroundColor != nil && drawStyle.BackgroundColor.IsSet() {
							base = drawStyle.BackgroundColor.ColorAt(1, 1, 0, 0)
						}
						drawStyle.BackgroundColor = base.Blend(d.commentTheme.Warning, .32)
					}
				}
				if width == 1 || (drawX+width) <= startX+visibleWidth {
					ctx.DrawStyledText(drawX, row, grapheme, drawStyle)
				}
			}

			contentCol = nextCol
			remaining = remaining[len(grapheme):]
			graphemeIdx++
		}
	}

	if hasContentGrapheme || !selectionCrossesEmptyLine(selectionStart, selectionEnd) {
		return
	}

	indicatorStyle := d.styleForRole(TokenRoleSyntaxPlain)
	indicatorStyle.ForegroundColor = d.Palette.SelectionBackground()
	indicatorStyle.BackgroundColor = nil
	ctx.DrawStyledText(startX, row, emptyLineSelectionRune, indicatorStyle)
}

func isPrintableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] >= 0x7f {
			return false
		}
	}
	return true
}

func (d DiffView) styleForSegment(segment RenderedSegment) t.Style {
	style := d.styleForRole(segment.Role)
	overlay, ok := d.Palette.IntralineOverlayStyle(segment.Intraline, d.IntralineStyle)
	if !ok {
		return style
	}
	return applyIntralineOverlay(style, overlay)
}

func (d DiffView) drawText(ctx *t.RenderContext, x int, y int, value string, role TokenRole) {
	if x >= ctx.Width || y < 0 || y >= ctx.Height || value == "" {
		return
	}
	ctx.DrawStyledText(x, y, value, d.styleForRole(role))
}

func (d DiffView) styleForRole(role TokenRole) t.Style {
	return d.Palette.drawStyles[role]
}

func applyIntralineOverlay(base t.Style, overlay t.SpanStyle) t.Style {
	if overlay.Foreground.IsSet() {
		base.ForegroundColor = overlay.Foreground
	}
	if overlay.Background.IsSet() {
		base.BackgroundColor = overlay.Background
	}
	if overlay.Underline != t.UnderlineNone {
		base.Underline = overlay.Underline
	}
	if overlay.UnderlineColor.IsSet() {
		base.UnderlineColor = overlay.UnderlineColor
	}
	if overlay.Bold {
		base.Bold = true
	}
	if overlay.Faint {
		base.Faint = true
	}
	if overlay.Italic {
		base.Italic = true
	}
	if overlay.Blink {
		base.Blink = true
	}
	if overlay.Reverse {
		base.Reverse = true
	}
	if overlay.Conceal {
		base.Conceal = true
	}
	if overlay.Strikethrough {
		base.Strikethrough = true
	}
	base = applyIntralineReadabilityFilter(base, overlay)
	return base
}

const (
	intralineForegroundReadabilityFloor      = 3.0
	intralineForegroundReadabilityIterations = 10
)

func applyIntralineReadabilityFilter(style t.Style, overlay t.SpanStyle) t.Style {
	if !overlay.Background.IsSet() {
		return style
	}
	if style.ForegroundColor == nil || !style.ForegroundColor.IsSet() {
		return style
	}
	if style.BackgroundColor == nil || !style.BackgroundColor.IsSet() {
		return style
	}

	fg := style.ForegroundColor.ColorAt(1, 1, 0, 0)
	bg := style.BackgroundColor.ColorAt(1, 1, 0, 0)
	style.ForegroundColor = blendForegroundTowardReadability(fg, bg, intralineForegroundReadabilityFloor)
	return style
}

func blendForegroundTowardReadability(fg t.Color, bg t.Color, minContrast float64) t.Color {
	if !fg.IsSet() || !bg.IsSet() || minContrast <= 0 {
		return fg
	}

	currentContrast := fg.ContrastRatio(bg)
	if currentContrast >= minContrast {
		return fg
	}

	readableTarget := bg.AutoText()
	if !readableTarget.IsSet() {
		return fg
	}
	targetContrast := readableTarget.ContrastRatio(bg)
	if targetContrast <= currentContrast {
		return fg
	}
	if targetContrast < minContrast {
		return readableTarget
	}

	low := 0.0
	high := 1.0
	best := readableTarget
	for range intralineForegroundReadabilityIterations {
		mid := (low + high) / 2
		candidate := fg.Blend(readableTarget, mid)
		if candidate.ContrastRatio(bg) >= minContrast {
			best = candidate
			high = mid
		} else {
			low = mid
		}
	}

	return best
}

func styleFromSpanStyle(span t.SpanStyle) t.Style {
	style := t.Style{
		Bold:           span.Bold,
		Faint:          span.Faint,
		Italic:         span.Italic,
		Underline:      span.Underline,
		UnderlineColor: span.UnderlineColor,
		Blink:          span.Blink,
		Reverse:        span.Reverse,
		Conceal:        span.Conceal,
		Strikethrough:  span.Strikethrough,
	}
	if span.Foreground.IsSet() {
		style.ForegroundColor = span.Foreground
	}
	if span.Background.IsSet() {
		style.BackgroundColor = span.Background
	}
	return style
}

func (d DiffView) sideBySideSplitRatio() float64 {
	if d.State == nil {
		return 0.5
	}
	return d.State.SideBySideSplitRatio()
}

func (d DiffView) clampSideBySideHorizontalScroll(viewportWidth int, sideBySide *SideBySideRenderedFile) {
	if d.State == nil {
		return
	}
	gutterWidth := sideBySideStateGutterWidth(
		d.State.Rendered.Get(),
		sideBySide,
		d.HideChangeSigns,
		viewportWidth,
		d.sideBySideSplitRatio(),
	)
	d.State.Clamp(gutterWidth)
}

func (d DiffView) currentRendered() *RenderedFile {
	if d.State == nil {
		return nil
	}
	return d.State.Rendered.Get()
}

func (d DiffView) currentSideBySide() *SideBySideRenderedFile {
	if d.State == nil {
		return nil
	}
	return d.State.SideBySide.Get()
}

func renderedGutterWidth(rendered *RenderedFile, hideChangeSigns bool) int {
	if rendered == nil {
		if hideChangeSigns {
			return 4
		}
		return 6
	}
	oldWidth := rendered.OldNumWidth
	if oldWidth <= 0 {
		oldWidth = 1
	}
	newWidth := rendered.NewNumWidth
	if newWidth <= 0 {
		newWidth = 1
	}
	width := oldWidth + 1 + newWidth + 1
	if !hideChangeSigns {
		width += 2
	}
	return width
}

func wrappedContentHeight(lines []RenderedDiffLine, wrapWidth int) int {
	if len(lines) == 0 {
		return 1
	}
	total := 0
	for _, line := range lines {
		total += wrappedLineRowCount(line, wrapWidth)
	}
	if total <= 0 {
		return 1
	}
	return total
}

func wrappedLineAtRow(lines []RenderedDiffLine, wrapWidth int, rowIdx int) (RenderedDiffLine, int, bool) {
	_, line, wrapRow, ok := wrappedLineAtRowWithIndex(lines, wrapWidth, rowIdx)
	return line, wrapRow, ok
}

func wrappedLineAtRowWithIndex(lines []RenderedDiffLine, wrapWidth int, rowIdx int) (lineIdx int, line RenderedDiffLine, wrapRow int, ok bool) {
	if rowIdx < 0 {
		return 0, RenderedDiffLine{}, 0, false
	}
	remaining := rowIdx
	for idx, line := range lines {
		rows := wrappedLineRowCount(line, wrapWidth)
		if remaining < rows {
			return idx, line, remaining, true
		}
		remaining -= rows
	}
	return 0, RenderedDiffLine{}, 0, false
}

func wrappedLineRowCount(line RenderedDiffLine, wrapWidth int) int {
	return wrapRowCount(line.Segments, line.ContentWidth, wrapWidth)
}

func toLayoutInsets(in t.EdgeInsets) layout.EdgeInsets {
	return layout.EdgeInsets{
		Top:    in.Top,
		Right:  in.Right,
		Bottom: in.Bottom,
		Left:   in.Left,
	}
}

func dimensionSetToMinMax(ds t.DimensionSet, padding layout.EdgeInsets, border layout.EdgeInsets) (minW int, maxW int, minH int, maxH int) {
	explicitMinW := dimensionToCells(ds.MinWidth)
	explicitMaxW := dimensionToCells(ds.MaxWidth)
	explicitMinH := dimensionToCells(ds.MinHeight)
	explicitMaxH := dimensionToCells(ds.MaxHeight)

	if ds.Width.IsCells() {
		width := clampFixedDimension(ds.Width.CellsValue(), explicitMinW, explicitMaxW)
		minW, maxW = width, width
	} else {
		minW, maxW = explicitMinW, explicitMaxW
	}
	if ds.Height.IsCells() {
		height := clampFixedDimension(ds.Height.CellsValue(), explicitMinH, explicitMaxH)
		minH, maxH = height, height
	} else {
		minH, maxH = explicitMinH, explicitMaxH
	}

	hInset := padding.Horizontal() + border.Horizontal()
	vInset := padding.Vertical() + border.Vertical()

	if minW > 0 {
		minW += hInset
	}
	if maxW > 0 {
		maxW += hInset
	}
	if minH > 0 {
		minH += vInset
	}
	if maxH > 0 {
		maxH += vInset
	}
	return minW, maxW, minH, maxH
}

func dimensionToCells(dim t.Dimension) int {
	if dim.IsCells() {
		return dim.CellsValue()
	}
	return 0
}

func clampFixedDimension(value int, minValue int, maxValue int) int {
	if minValue > 0 && maxValue > 0 && maxValue < minValue {
		return minValue
	}
	if minValue > 0 && value < minValue {
		value = minValue
	}
	if maxValue > 0 && value > maxValue {
		value = maxValue
	}
	return value
}

func lineText(line RenderedDiffLine) string {
	if len(line.Segments) == 0 {
		return ""
	}
	var builder strings.Builder
	for _, segment := range line.Segments {
		builder.WriteString(segment.Text)
	}
	return builder.String()
}

func diffCellText(cell *RenderedSideCell) string {
	if cell == nil || len(cell.Segments) == 0 {
		return ""
	}
	var builder strings.Builder
	for _, segment := range cell.Segments {
		builder.WriteString(segment.Text)
	}
	return builder.String()
}

func graphemeIndexForDisplayColumn(text string, displayCol int) int {
	if displayCol <= 0 {
		return 0
	}

	graphemeIdx := 0
	col := 0
	for remaining := text; len(remaining) > 0; graphemeIdx++ {
		grapheme, width := ansi.FirstGraphemeCluster(remaining, ansi.GraphemeWidth)
		if grapheme == "" {
			break
		}
		if width <= 0 {
			width = ansi.StringWidth(grapheme)
		}
		if width <= 0 {
			width = 1
		}
		nextCol := col + width
		if displayCol < nextCol {
			if displayCol-col >= width/2 {
				return graphemeIdx + 1
			}
			return graphemeIdx
		}
		if displayCol == nextCol {
			return graphemeIdx + 1
		}
		col = nextCol
		remaining = remaining[len(grapheme):]
	}
	return graphemeIdx
}

func selectionContainsGrapheme(graphemeIdx int, selectionStart int, selectionEnd int) bool {
	if selectionEnd >= 0 {
		return graphemeIdx >= selectionStart && graphemeIdx < selectionEnd
	}
	return graphemeIdx >= selectionStart
}

func selectionCrossesEmptyLine(selectionStart int, selectionEnd int) bool {
	if selectionStart != 0 {
		return false
	}
	return selectionEnd != 0
}

func laneForSideCell(isLeft bool) DiffSelectionLane {
	if isLeft {
		return DiffSelectionLaneLeft
	}
	return DiffSelectionLaneRight
}

func clampInt(value int, minValue int, maxValue int) int {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}
