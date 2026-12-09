package app

import (
	"strings"

	t "github.com/darrenburns/terma"
)

// DiffCommentRange decorates source gutters without changing source rows,
// code selection, horizontal scrolling, or the width available to the code.
type DiffCommentRange struct {
	Old, New LineRange
	Focused  bool
}

func (r DiffCommentRange) side(side string) LineRange {
	if side == "old" {
		return r.Old
	}
	return r.New
}
func (r DiffCommentRange) both() bool { return r.Old.valid() && r.New.valid() }
func (r DiffCommentRange) coversLine(line RenderedDiffLine) bool {
	return r.Old.contains(line.OldLine) || r.New.contains(line.NewLine)
}

func sideName(left bool) string {
	if left {
		return "old"
	}
	return "new"
}
func commentAnchorColor(theme t.ThemeData, focused bool) t.Color {
	if focused {
		return theme.Primary
	}
	return theme.Surface.Blend(theme.TextMuted, .34)
}
func (a *Aside) commentRanges() []DiffCommentRange {
	var ranges []DiffCommentRange
	for _, thread := range a.review.Threads {
		if thread.Anchor.Path != a.active {
			continue
		}
		if anchor, ok := a.displayAnchor(thread.Anchor); ok {
			old, new := anchor.Ranges()
			ranges = append(ranges, DiffCommentRange{old, new, thread.ID == a.activeThread && !(a.editing.Get() && a.compose == composeNew)})
		}
	}
	if a.editing.Get() && a.compose == composeNew {
		old, new := a.pending.Ranges()
		ranges = append(ranges, DiffCommentRange{old, new, true})
	}
	return ranges
}
func (d DiffView) commentRange(side string, number int) (DiffCommentRange, bool) {
	var found DiffCommentRange
	ok := false
	for _, anchor := range d.CommentRanges {
		if number > 0 && anchor.side(side).contains(number) {
			if !ok || anchor.Focused {
				found, ok = anchor, true
			}
			if anchor.Focused {
				break
			}
		}
	}
	return found, ok
}

// focusedCommentTint is how far the active range's code blends toward the
// primary colour: enough to find the lines a comment is about, no more.
const focusedCommentTint = .08

// The active range also gets a subtle tint on its code, retaining the diff's
// red/green meaning and token/intraline colours.
func (d DiffView) commentLineBackground(side string, number int, kind RenderedLineKind) (t.Color, bool) {
	anchor, ok := d.commentRange(side, number)
	if !ok || !anchor.Focused {
		return t.Color{}, false
	}
	bg := d.commentTheme.Background
	if style, ok := d.Palette.LineStyleForKind(kind); ok && style.BackgroundColor != nil {
		bg = style.BackgroundColor.ColorAt(1, 1, 0, 0)
	}
	return bg.Blend(d.commentTheme.Primary, focusedCommentTint), true
}

// commentGutterStyle marks the line numbers a comment is about. The active
// comment's numbers read more strongly, but its gutter is not filled: the bar
// at the gutter's left edge says which range is active.
func commentGutterStyle(theme t.ThemeData, focused bool) t.Style {
	bg := theme.Background.Blend(theme.Primary, .12)
	fg := commentAnchorColor(theme, false)
	if focused {
		fg = theme.Text
	}
	return t.Style{ForegroundColor: fg, BackgroundColor: bg, Bold: true}
}

// commentBoxLeftEdge is the character a comment box draws down its left side:
// the left edge of Terma's tall border, which every comment card uses. Gutter
// rails and the selection bar reuse it so they match the boxes.
var commentBoxLeftEdge = t.GetBorderCharSet(t.BorderTall).Left

func commentRail(first, continuation bool) string {
	return commentBoxLeftEdge
}

// drawCommentBoxEdge draws that edge the way the tall border does: reversed,
// which leaves a stroke in the rightmost quarter of the cell.
func drawCommentBoxEdge(ctx *t.RenderContext, x, row int, color, bg t.Color) {
	ctx.DrawStyledText(x, row, commentBoxLeftEdge, t.Style{ForegroundColor: color, BackgroundColor: bg, Reverse: true})
}

// drawCommentRailCell draws the rail beside a commented range's line numbers.
// It stays muted whether or not the comment is active.
func drawCommentRailCell(ctx *t.RenderContext, x, row int, theme t.ThemeData, gapRow bool) {
	bg := theme.Background
	if !gapRow {
		bg = theme.Background.Blend(theme.Primary, .12)
	}
	drawCommentBoxEdge(ctx, x, row, commentAnchorColor(theme, false), bg)
}

// drawFocusedRangeBar marks a row of the active comment's range at the left
// edge of its gutter, with the same bar that marks selected lines.
func (d DiffView) drawFocusedRangeBar(ctx *t.RenderContext, x, row int) {
	drawCommentBoxEdge(ctx, x, row, d.commentTheme.Primary, d.commentTheme.Background.Blend(d.commentTheme.Primary, .12))
}

func (d DiffView) renderCommentGutter(ctx *t.RenderContext, row, x, numWidth int, side string, number int, continuation bool) {
	anchor, ok := d.commentRange(side, number)
	if !ok {
		return
	}
	label := lineNumberText(number, numWidth)
	if continuation {
		label = strings.Repeat(" ", numWidth)
	}
	ctx.DrawStyledText(x, row, label, commentGutterStyle(d.commentTheme, anchor.Focused))
	drawCommentRailCell(ctx, x+numWidth, row, d.commentTheme, false)
}

// bothRange finds a two-sided range covering a unified row, preferring the
// focused one. Such a range is the change itself, so it owns the whole gutter.
func (d DiffView) bothRange(line RenderedDiffLine) (DiffCommentRange, bool) {
	var found DiffCommentRange
	ok := false
	for _, anchor := range d.CommentRanges {
		if anchor.both() && anchor.coversLine(line) {
			if !ok || anchor.Focused {
				found, ok = anchor, true
			}
			if anchor.Focused {
				break
			}
		}
	}
	return found, ok
}

// firstBothRows marks the unified row where each two-sided range begins, so its
// rail opens there however the removed and added lines interleave.
func (d DiffView) firstBothRows(lines []RenderedDiffLine) map[int]bool {
	first := map[int]bool{}
	for _, anchor := range d.CommentRanges {
		if !anchor.both() {
			continue
		}
		for i, line := range lines {
			if anchor.coversLine(line) {
				first[i] = true
				break
			}
		}
	}
	return first
}
func (d DiffView) renderUnifiedCommentGutter(ctx *t.RenderContext, rendered *RenderedFile, row int, line RenderedDiffLine, continuation, first bool) {
	if anchor, ok := d.bothRange(line); ok {
		// One rail beside the new numbers, whichever side each row belongs to.
		oldNumber, newNumber := line.OldLine, line.NewLine
		prefix := displayLinePrefix(line, d.HideChangeSigns)
		if continuation {
			oldNumber, newNumber, prefix = 0, 0, " "
		}
		text := lineNumberText(oldNumber, rendered.OldNumWidth) + " " + lineNumberText(newNumber, rendered.NewNumWidth) + " "
		if !d.HideChangeSigns {
			text += prefix + " "
		}
		railX := rendered.OldNumWidth + 1 + rendered.NewNumWidth
		ctx.DrawStyledText(0, row, text, commentGutterStyle(d.commentTheme, anchor.Focused))
		drawCommentRailCell(ctx, railX, row, d.commentTheme, false)
		if anchor.Focused {
			d.drawFocusedRangeBar(ctx, 0, row)
		}
		return
	}
	// Mark either source column, and the gutter's left edge for the active range.
	focused := false
	for _, side := range []string{"old", "new"} {
		number, x, width := line.OldLine, 0, rendered.OldNumWidth
		if side == "new" {
			number, x, width = line.NewLine, rendered.OldNumWidth+1, rendered.NewNumWidth
		}
		d.renderCommentGutter(ctx, row, x, width, side, number, continuation)
		if anchor, ok := d.commentRange(side, number); ok && anchor.Focused {
			focused = true
		}
	}
	if focused {
		d.drawFocusedRangeBar(ctx, 0, row)
	}
}
func (d DiffView) renderSideCommentGutter(ctx *t.RenderContext, row, x, numWidth, gutterWidth int, side string, cell *RenderedSideCell, continuation bool) {
	anchor, ok := d.commentRange(side, cell.LineNumber)
	if !ok {
		return
	}
	d.renderCommentGutter(ctx, row, x, numWidth, side, cell.LineNumber, continuation)
	if anchor.Focused && gutterWidth > 0 {
		d.drawFocusedRangeBar(ctx, x, row)
	}
}

// Missing cells inside an anchored range are alignment gaps, not breaks in the
// range. Carry only the rail across them; do not highlight nonexistent code.
// A negative number is a hunk/header boundary and must interrupt the rail.
// Unified two-sided ranges draw their own single rail, so they can be skipped.
func (d DiffView) commentGapRails(side string, numbers []int, skipBoth bool) map[int]DiffCommentRange {
	marks := map[int]DiffCommentRange{}
	prev := -1
	for i, number := range numbers {
		if number < 0 {
			prev = -1
			continue
		}
		if number == 0 {
			continue
		}
		if prev >= 0 && i > prev+1 {
			var mark DiffCommentRange
			found := false
			for _, anchor := range d.CommentRanges {
				r := anchor.side(side)
				if (!skipBoth || !anchor.both()) && r.valid() && numbers[prev] >= r.Start && number <= r.End {
					if !found || anchor.Focused {
						mark, found = anchor, true
					}
					if anchor.Focused {
						break
					}
				}
			}
			if found {
				for gap := prev + 1; gap < i; gap++ {
					marks[gap] = mark
				}
			}
		}
		prev = i
	}
	return marks
}

// renderGapRail carries a range's rail, and the active range's bar at the
// gutter's left edge (barX), across a row the range has no line on.
func (d DiffView) renderGapRail(ctx *t.RenderContext, row, x, barX int, anchor DiffCommentRange) {
	drawCommentRailCell(ctx, x, row, d.commentTheme, true)
	if anchor.Focused {
		drawCommentBoxEdge(ctx, barX, row, d.commentTheme.Primary, d.commentTheme.Background)
	}
}

func (a *Aside) focusComment(id string) {
	if a.editing.Peek() {
		return
	}
	for _, thread := range a.review.Threads {
		if thread.ID != id {
			continue
		}
		if a.discarding != id {
			a.discarding = ""
		}
		if thread.Anchor.Path != a.active {
			if _, visible := a.treePaths[thread.Anchor.Path]; !visible && a.filter.GetText() != "" {
				a.filter.SetText("")
				a.rebuildFiles()
			}
			a.selectFile(thread.Anchor.Path)
		}
		a.activeThread = id
		a.markThreadRead(id)
		if a.showLargeDiff(thread.Anchor.Path) {
			a.renderActive(true) // A comment's code should be on screen with it.
		} else {
			a.resectionActive(true)
		}
		a.scrollToThread(id)
		a.status.Set("")
		a.bump()
		return
	}
}

func (a *Aside) sectionEndsAt(section reviewSection, anchor ReviewAnchor) bool {
	anchor, placed := a.displayAnchor(anchor)
	if section.Code == nil || !placed || anchor.Path != a.active {
		return false
	}
	if a.displayMode() == DiffLayoutUnified {
		lines := section.Code.Rendered.Peek().Lines
		if len(lines) == 0 {
			return false
		}
		line := lines[len(lines)-1]
		if anchor.Side == "both" {
			return anchor.Covers("old", line.OldLine) || anchor.Covers("new", line.NewLine)
		}
		if anchor.Side == "old" {
			return line.OldLine == anchor.End
		}
		return line.NewLine == anchor.End
	}
	rows := section.Code.SideBySide.Peek().Rows
	if len(rows) == 0 {
		return false
	}
	last := rows[len(rows)-1]
	if anchor.Side == "both" {
		return (last.Left != nil && anchor.Covers("old", last.Left.LineNumber)) || (last.Right != nil && anchor.Covers("new", last.Right.LineNumber))
	}
	cell := last.Right
	if anchor.Side == "old" {
		cell = last.Left
	}
	return cell != nil && cell.LineNumber == anchor.End
}

func (a *Aside) anchorFrame(theme t.ThemeData, card t.Widget, anchor ReviewAnchor, focused, connected bool) t.Widget {
	return cardFrame(theme, card, t.Spacer{Height: t.Cells(0)})
}
