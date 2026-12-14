package app

import (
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
		if thread.Anchor.Path != a.active || thread.Anchor.IsFile() || !a.isThreadVisibleInDiff(thread) {
			continue
		}
		if anchor, ok := a.displayAnchor(thread.Anchor); ok {
			old, new := anchor.Ranges()
			ranges = append(ranges, DiffCommentRange{old, new, thread.ID == a.activeThread && !(a.editing.Get() && a.compose == composeNew)})
		}
	}
	if a.editing.Get() && a.compose == composeNew && !a.pending.IsFile() {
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

// focusedCommentTint is how far the active range's code and gutter blend toward
// the primary colour: enough to find the lines a comment is about, no more.
const focusedCommentTint = .08

func (d DiffView) hasFocusedComment(side string, number int) bool {
	anchor, ok := d.commentRange(side, number)
	return ok && anchor.Focused
}

// focusedCommentLineBackground tints an active comment's code subtly toward
// the primary colour while retaining the diff's red/green meaning.
func (d DiffView) focusedCommentLineBackground(kind RenderedLineKind) t.Color {
	bg := d.commentTheme.Background
	if style, ok := d.Palette.LineStyleForKind(kind); ok && style.BackgroundColor != nil && style.BackgroundColor.IsSet() {
		bg = style.BackgroundColor.ColorAt(1, 1, 0, 0)
	}
	return bg.Blend(d.commentTheme.Primary, focusedCommentTint)
}

// focusedCommentGutterBackground extends that same subtle tint across the
// active comment's gutter (including behind +/- change signs) while retaining
// the gutter's red/green diff tone.
func (d DiffView) focusedCommentGutterBackground(kind RenderedLineKind) t.Color {
	bg := d.commentTheme.Background
	if style, ok := d.Palette.GutterStyleForKind(kind); ok && style.BackgroundColor != nil && style.BackgroundColor.IsSet() {
		bg = style.BackgroundColor.ColorAt(1, 1, 0, 0)
	}
	return bg.Blend(d.commentTheme.Primary, focusedCommentTint)
}

func (d DiffView) commentLineBackground(side string, number int, kind RenderedLineKind) (t.Color, bool) {
	if !d.hasFocusedComment(side, number) {
		return t.Color{}, false
	}
	return d.focusedCommentLineBackground(kind), true
}

// focusedCommentNumberStyle emphasizes the active comment's line numbers while
// keeping red/green diff colours on removed and added lines.
func (d DiffView) focusedCommentNumberStyle(kind RenderedLineKind, bg t.Color) t.Style {
	fg := d.commentTheme.Text
	switch kind {
	case RenderedLineAdd:
		if style, ok := d.Palette.StyleForRole(TokenRoleLineNumberAdd); ok && style.Foreground.IsSet() {
			fg = style.Foreground
		}
	case RenderedLineRemove:
		if style, ok := d.Palette.StyleForRole(TokenRoleLineNumberRemove); ok && style.Foreground.IsSet() {
			fg = style.Foreground
		}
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

// drawCommentRailCell draws the rail beside a commented range's line numbers
// against the row's real gutter background so diff tints show through.
func drawCommentRailCell(ctx *t.RenderContext, x, row int, theme t.ThemeData, bg t.Color) {
	drawCommentBoxEdge(ctx, x, row, commentAnchorColor(theme, false), bg)
}

// drawFocusedRangeBar marks a row of the active comment's range at the left
// edge of its gutter, with the same bar that marks selected lines.
func (d DiffView) drawFocusedRangeBar(ctx *t.RenderContext, x, row int, bg t.Color) {
	drawCommentBoxEdge(ctx, x, row, d.commentTheme.Primary, d.commentTheme.Background)
}

func (d DiffView) renderCommentGutter(ctx *t.RenderContext, row, x, numWidth int, hasLead bool, side string, number int, kind RenderedLineKind, continuation bool, bg t.Color) {
	anchor, ok := d.commentRange(side, number)
	if !ok {
		return
	}
	if anchor.Focused && !continuation {
		if hasLead && numWidth > 1 {
			ctx.DrawStyledText(x+1, row, lineNumberText(number, numWidth-1), d.focusedCommentNumberStyle(kind, bg))
		} else {
			ctx.DrawStyledText(x, row, lineNumberText(number, numWidth), d.focusedCommentNumberStyle(kind, bg))
		}
	}
	drawCommentRailCell(ctx, x+numWidth, row, d.commentTheme, bg)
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
func (d DiffView) renderUnifiedCommentGutter(ctx *t.RenderContext, rendered *RenderedFile, row int, line RenderedDiffLine, continuation, first bool, bg t.Color) {
	oldAnchor, hasOld := d.commentRange("old", line.OldLine)
	newAnchor, hasNew := d.commentRange("new", line.NewLine)
	bothAnchor, hasBoth := d.bothRange(line)

	focusedOld := hasOld && oldAnchor.Focused
	focusedNew := hasNew && newAnchor.Focused
	if hasBoth && bothAnchor.Focused {
		if line.OldLine > 0 {
			focusedOld = true
		}
		if line.NewLine > 0 {
			focusedNew = true
		}
	}
	if !continuation {
		if focusedOld && rendered.OldNumWidth > 1 {
			ctx.DrawStyledText(1, row, lineNumberText(line.OldLine, rendered.OldNumWidth-1), d.focusedCommentNumberStyle(line.Kind, bg))
		}
		if focusedNew {
			ctx.DrawStyledText(rendered.OldNumWidth+1, row, lineNumberText(line.NewLine, rendered.NewNumWidth), d.focusedCommentNumberStyle(line.Kind, bg))
		}
	}

	if hasBoth {
		// One rail beside the new numbers, whichever side each row belongs to.
		drawCommentRailCell(ctx, rendered.OldNumWidth+1+rendered.NewNumWidth, row, d.commentTheme, bg)
	} else {
		if hasOld {
			drawCommentRailCell(ctx, rendered.OldNumWidth, row, d.commentTheme, bg)
		}
		if hasNew {
			drawCommentRailCell(ctx, rendered.OldNumWidth+1+rendered.NewNumWidth, row, d.commentTheme, bg)
		}
	}
	if focusedOld || focusedNew || (hasBoth && bothAnchor.Focused) {
		d.drawFocusedRangeBar(ctx, 0, row, bg)
	}
}
func (d DiffView) renderSideCommentGutter(ctx *t.RenderContext, row, x, numWidth, gutterWidth int, isLeft bool, side string, cell *RenderedSideCell, continuation bool, bg t.Color) {
	anchor, ok := d.commentRange(side, cell.LineNumber)
	if !ok {
		return
	}
	d.renderCommentGutter(ctx, row, x, numWidth, isLeft, side, cell.LineNumber, cell.Kind, continuation, bg)
	if isLeft && anchor.Focused && gutterWidth > 0 {
		d.drawFocusedRangeBar(ctx, x, row, bg)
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
func (d DiffView) renderGapRail(ctx *t.RenderContext, row, x, barX int, anchor DiffCommentRange, bg t.Color) {
	drawCommentRailCell(ctx, x, row, d.commentTheme, bg)
	if anchor.Focused {
		d.drawFocusedRangeBar(ctx, barX, row, bg)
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
		prevThread := a.activeThread
		prevFile := a.active
		a.cursor = nil
		a.clearSelection()
		if thread.Anchor.Path != a.active {
			if _, visible := a.treePaths[thread.Anchor.Path]; !visible && a.filter.GetText() != "" {
				a.filter.SetText("")
				a.rebuildFiles()
			}
			a.selectFile(thread.Anchor.Path)
		}
		a.activeThread = id
		a.markThreadRead(id)
		if !thread.Anchor.IsFile() && a.showLargeDiff(thread.Anchor.Path) {
			a.renderActive(true) // A comment's code should be on screen with it.
		} else {
			a.resectionActive(true)
		}
		if prevThread != id || prevFile != thread.Anchor.Path {
			a.playBeaconForAnchor(thread.Anchor)
		}
		a.scrollToThread(id)
		a.status.Set("")
		a.bump()
		return
	}
}

func (a *Aside) sectionEndsAt(section reviewSection, anchor ReviewAnchor) bool {
	if anchor.IsFile() {
		return false
	}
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
