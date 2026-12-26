package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	t "github.com/darrenburns/terma"
)

const (
	diffSearchID = "aside-diff-search"
	jumpLineID   = "aside-jump-line"
)

// DiffSearchHighlights shares an immutable result set across code sections.
// updateSearchMatches emits matches in section and row order, grouped by side.
type DiffSearchHighlights struct {
	matches []diffSearchMatch
	section int
	current *diffSearchMatch
}

type diffSearchMatch struct {
	SectionIdx int
	Row        int    // row index inside section.Code
	FileRow    int    // row index in the full file
	Side       string // "unified", "old", "new", or "shared"
	Start      int    // start grapheme index
	End        int    // end grapheme index (exclusive)
	StartCol   int    // display column of match start for horizontal reveal
}

// sourceScrollTarget anchors the viewport to a source line across layout/wrap toggles.
type sourceScrollTarget struct {
	Side string
	Line int
}

func (a *Aside) openDiffSearch() {
	if a.editing.Peek() {
		return
	}
	if a.showingOverview() {
		a.notifyInfo("Open a file first to search in diff")
		return
	}
	a.jumping.Set(false)
	a.searching.Set(true)
	a.updateSearchMatches(false)
	a.bump()
	t.RequestFocus(diffSearchID)
}

func (a *Aside) closeDiffSearch() {
	if !a.searching.Peek() {
		return
	}
	a.endDiffSearch()
	t.RequestFocus(viewerScrollID)
}

// endDiffSearch closes the search without moving focus, for when focus has
// already gone somewhere else.
func (a *Aside) endDiffSearch() {
	if !a.searching.Peek() {
		return
	}
	a.searching.Set(false)
	a.searchMatches = nil
	a.searchIndex = 0
	a.bump()
}

func (a *Aside) openJumpToLine() {
	if a.editing.Peek() {
		return
	}
	if a.showingOverview() {
		a.notifyInfo("Open a file first to jump to a line")
		return
	}
	a.searching.Set(false)
	a.searchMatches = nil
	a.searchIndex = 0
	a.jumpInput.SetText("")
	a.jumping.Set(true)
	a.bump()
	t.RequestFocus(jumpLineID)
}

func (a *Aside) closeJumpToLine() {
	if !a.jumping.Peek() {
		return
	}
	a.endJumpToLine()
	t.RequestFocus(viewerScrollID)
}

// endJumpToLine closes the prompt without moving focus, as endDiffSearch does.
func (a *Aside) endJumpToLine() {
	if !a.jumping.Peek() {
		return
	}
	a.jumping.Set(false)
	a.bump()
}

func (a *Aside) updateSearchMatches(jumpToFirst bool) {
	query := a.diffSearch.GetText()
	if query == "" {
		a.searchMatches = nil
		a.searchIndex = 0
		return
	}
	// Retained DiffViews still reference the previous results, so start a
	// fresh slice on query or section changes. Stepping shares the slice.
	a.searchMatches = make([]diffSearchMatch, 0, len(a.searchMatches))
	needle := strings.ToLower(query)
	mode := a.displayMode()
	for secIdx, section := range a.sections {
		if section.Code == nil {
			continue
		}
		if mode == DiffLayoutSideBySide {
			split := section.Code.SideBySide.Peek()
			if split == nil {
				continue
			}
			for rowIdx, row := range split.Rows {
				if row.Shared != nil {
					if row.Shared.Kind == RenderedLineHunkHeader {
						continue // As in the unified view.
					}
					a.appendSegmentMatches(secIdx, rowIdx, section.Start+rowIdx, "shared", row.Shared.Segments, needle)
					continue
				}
				if row.Left != nil {
					a.appendSegmentMatches(secIdx, rowIdx, section.Start+rowIdx, "old", row.Left.Segments, needle)
				}
				if row.Right != nil {
					a.appendSegmentMatches(secIdx, rowIdx, section.Start+rowIdx, "new", row.Right.Segments, needle)
				}
			}
			continue
		}
		rendered := section.Code.Rendered.Peek()
		if rendered == nil {
			continue
		}
		for rowIdx, line := range rendered.Lines {
			if line.Kind == RenderedLineHunkHeader {
				continue
			}
			a.appendSegmentMatches(secIdx, rowIdx, section.Start+rowIdx, "unified", line.Segments, needle)
		}
	}
	if len(a.searchMatches) == 0 {
		a.searchIndex = 0
		return
	}
	if jumpToFirst {
		topRow := a.firstVisibleRow()
		a.searchIndex = 0
		for i, m := range a.searchMatches {
			if m.FileRow >= topRow {
				a.searchIndex = i
				break
			}
		}
		a.revealSearchMatch()
	} else if a.searchIndex >= len(a.searchMatches) {
		a.searchIndex = 0
	}
}

func (a *Aside) appendSegmentMatches(secIdx, rowIdx, fileRow int, side string, segments []RenderedSegment, lowerNeedle string) {
	if len(segments) == 0 || lowerNeedle == "" {
		return
	}
	text := segments[0].Text
	if len(segments) > 1 {
		var b strings.Builder
		size := 0
		for _, seg := range segments {
			size += len(seg.Text)
		}
		b.Grow(size)
		for _, seg := range segments {
			b.WriteString(seg.Text)
		}
		text = b.String()
	}
	haystack := strings.ToLower(text)
	pos := strings.Index(haystack, lowerNeedle)
	if pos < 0 {
		return
	}

	// Printable ASCII byte offsets are already both grapheme indices and
	// terminal columns. Only build a coordinate map for other matching lines.
	var byteToGrapheme, columns []int
	if !isPrintableASCII(text) {
		byteToGrapheme = make([]int, 0, len(haystack)+1)
		col := 0
		for len(text) > 0 {
			g, w := ansi.FirstGraphemeCluster(text, ansi.GraphemeWidth)
			if g == "" {
				return
			}
			if w <= 0 {
				w = max(1, ansi.StringWidth(g))
			}
			// Case conversion may change byte length (for example, K to k).
			for range len(strings.ToLower(g)) {
				byteToGrapheme = append(byteToGrapheme, len(columns))
			}
			columns = append(columns, col)
			col += w
			text = text[len(g):]
		}
		byteToGrapheme = append(byteToGrapheme, len(columns))
	}

	for {
		end := pos + len(lowerNeedle)
		startG, endG, startCol := pos, end, pos
		if byteToGrapheme != nil {
			startG = byteToGrapheme[pos]
			endG = max(startG+1, byteToGrapheme[end])
			startCol = columns[startG]
		}
		a.searchMatches = append(a.searchMatches, diffSearchMatch{
			SectionIdx: secIdx,
			Row:        rowIdx,
			FileRow:    fileRow,
			Side:       side,
			Start:      startG,
			End:        endG,
			StartCol:   startCol,
		})
		next := strings.Index(haystack[end:], lowerNeedle)
		if next < 0 {
			return
		}
		pos = end + next
	}
}

func (a *Aside) stepSearchMatch(delta int) {
	if len(a.searchMatches) == 0 {
		return
	}
	a.searchIndex = (a.searchIndex + delta + len(a.searchMatches)) % len(a.searchMatches)
	a.revealSearchMatch()
	m := a.searchMatches[a.searchIndex]
	a.playBeacon(a.active, m.FileRow, m.FileRow, 0.5)
	a.bump()
}

// searchMatchWrapRow is the wrapped row of its line that a match starts on.
func (a *Aside) searchMatchWrapRow(section reviewSection, m diffSearchMatch, width int) int {
	if a.displayMode() != DiffLayoutSideBySide {
		rendered := section.Code.Rendered.Peek()
		if rendered == nil || m.Row >= len(rendered.Lines) {
			return 0
		}
		line := rendered.Lines[m.Row]
		return wrapRowForColumn(line.Segments, line.ContentWidth, max(1, width-renderedGutterWidth(rendered, a.hideSigns.Peek())), m.StartCol)
	}
	split := section.Code.SideBySide.Peek()
	if split == nil || m.Row >= len(split.Rows) {
		return 0
	}
	row := split.Rows[m.Row]
	if row.Shared != nil {
		return wrapRowForColumn(row.Shared.Segments, row.Shared.ContentWidth, max(1, width), m.StartCol)
	}
	panes := sideBySidePaneLayout(width, split, a.hideSigns.Peek(), a.diffRatio.Peek())
	cell, cellWidth := row.Right, panes.RightContentWidth
	if m.Side == "old" {
		cell, cellWidth = row.Left, panes.LeftContentWidth
	}
	if cell == nil {
		return 0
	}
	return wrapRowForColumn(cell.Segments, cell.ContentWidth, max(1, cellWidth), m.StartCol)
}

func (a *Aside) revealSearchMatch() {
	if len(a.searchMatches) == 0 || a.searchIndex < 0 || a.searchIndex >= len(a.searchMatches) {
		return
	}
	m := a.searchMatches[a.searchIndex]
	if m.SectionIdx < 0 || m.SectionIdx >= len(a.sections) {
		return
	}
	section := a.sections[m.SectionIdx]
	if section.Code == nil {
		return
	}
	bounds, ok := a.codeBounds[section.Code]
	if !ok || a.reviewViewportHeight <= 0 {
		return
	}
	y, rowH := bounds.Y+m.Row, 1
	if offsets := a.sectionWrapOffsets(section, bounds.Width); offsets != nil && m.Row+1 < len(offsets) {
		// A long line may wrap past the viewport; show the row with the match.
		y = bounds.Y + offsets[m.Row] + min(a.searchMatchWrapRow(section, m, bounds.Width), offsets[m.Row+1]-offsets[m.Row]-1)
	}
	offset := a.scroll.Offset.Peek()
	margin := min(3, a.reviewViewportHeight/4)
	if y < offset+margin || y+rowH > offset+a.reviewViewportHeight-margin {
		target := y - a.reviewViewportHeight/3
		a.scroll.Offset.Set(clampInt(target, 0, max(0, a.reviewContentHeight-a.reviewViewportHeight)))
	}
	// If wrap is off, ensure the match column is horizontally visible too.
	if !a.hardWrap.Peek() && m.StartCol > 0 {
		gutter := renderedGutterWidth(section.Code.Rendered.Peek(), a.hideSigns.Peek())
		visibleW := max(1, bounds.Width-gutter)
		if a.displayMode() == DiffLayoutSideBySide {
			panes := sideBySidePaneLayout(bounds.Width, section.Code.SideBySide.Peek(), a.hideSigns.Peek(), a.diffRatio.Peek())
			visibleW = max(1, min(panes.LeftContentWidth, panes.RightContentWidth))
		}
		curX := section.Code.ScrollX.Peek()
		if m.StartCol < curX || m.StartCol >= curX+visibleW-2 {
			targetX := max(0, m.StartCol-visibleW/3)
			a.scrollHorizontal(targetX - curX)
		}
	}
}

func (a *Aside) sectionSearchHighlights(secIdx int) DiffSearchHighlights {
	if len(a.searchMatches) == 0 {
		return DiffSearchHighlights{}
	}
	return DiffSearchHighlights{matches: a.searchMatches, section: secIdx, current: &a.searchMatches[a.searchIndex]}
}

func (a *Aside) buildViewerPromptBar(theme t.ThemeData) t.Widget {
	if a.searching.Get() {
		query := a.diffSearch.GetText()
		countText := ""
		countColor := theme.TextMuted
		if query != "" {
			if len(a.searchMatches) == 0 {
				countText = "No matches"
				countColor = theme.Warning
			} else {
				countText = fmt.Sprintf("%d/%d", a.searchIndex+1, len(a.searchMatches))
			}
		}
		input := t.TextInput{
			ID:          diffSearchID,
			State:       a.diffSearch,
			Placeholder: "Search in file…",
			Style:       t.Style{Width: t.Flex(1), BackgroundColor: theme.Background, ForegroundColor: theme.Text},
			OnChange: func(string) {
				a.updateSearchMatches(true)
				a.bump()
			},
			Blur: a.promptBlurred(a.endDiffSearch),
			ExtraKeybinds: []t.Keybind{
				{Key: "enter", Name: "next", Hidden: len(a.searchMatches) == 0, Action: func() { a.stepSearchMatch(1) }},
				{Key: "down", Hidden: true, Action: func() { a.stepSearchMatch(1) }},
				{Key: "ctrl+n", Hidden: true, Action: func() { a.stepSearchMatch(1) }},
				{Key: "shift+enter", Name: "prev", Hidden: len(a.searchMatches) == 0, Action: func() { a.stepSearchMatch(-1) }},
				{Key: "up", Hidden: true, Action: func() { a.stepSearchMatch(-1) }},
				{Key: "ctrl+p", Hidden: true, Action: func() { a.stepSearchMatch(-1) }},
				{Key: "escape", Name: "close", Action: a.closeDiffSearch},
			},
		}
		children := []t.Widget{
			t.Text{Content: "Find", Style: t.Style{Bold: true, ForegroundColor: theme.Primary}},
			input,
		}
		if countText != "" {
			children = append(children, t.Text{Content: countText, Style: t.Style{ForegroundColor: countColor}})
		}
		children = append(children,
			t.Text{Content: "↑", Click: func(t.MouseEvent) { a.stepSearchMatch(-1) }, Style: t.Style{ForegroundColor: theme.TextMuted}},
			t.Text{Content: "↓", Click: func(t.MouseEvent) { a.stepSearchMatch(1) }, Style: t.Style{ForegroundColor: theme.TextMuted}},
			t.Text{Content: "×", Click: func(t.MouseEvent) { a.closeDiffSearch() }, Style: t.Style{ForegroundColor: theme.TextMuted}},
		)
		return t.Row{Spacing: 1, Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0), BackgroundColor: theme.Surface}, Children: children}
	}
	if a.jumping.Get() {
		input := t.TextInput{
			ID:          jumpLineID,
			State:       a.jumpInput,
			Placeholder: "Line number (e.g. 42 or old:42)",
			Style:       t.Style{Width: t.Flex(1), BackgroundColor: theme.Background, ForegroundColor: theme.Text},
			Blur:        a.promptBlurred(a.endJumpToLine),
			ExtraKeybinds: []t.Keybind{
				{Key: "enter", Name: "jump", Action: func() { a.executeJumpToLine(a.jumpInput.GetText()) }},
				{Key: "escape", Name: "cancel", Action: a.closeJumpToLine},
			},
		}
		return t.Row{Spacing: 1, Style: t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0), BackgroundColor: theme.Surface}, Children: []t.Widget{
			t.Text{Content: "Go to line", Style: t.Style{Bold: true, ForegroundColor: theme.Primary}},
			input,
			t.Text{Content: "Enter jump · Esc cancel", Style: t.Style{ForegroundColor: theme.TextMuted}},
		}}
	}
	return nil
}

func parseJumpTarget(raw string) (side string, line int, err error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return "", 0, fmt.Errorf("Enter a line number (e.g. 42 or old:42)")
	}
	side = "new"
	switch {
	case strings.HasPrefix(s, "old:"):
		side = "old"
		s = strings.TrimSpace(strings.TrimPrefix(s, "old:"))
	case strings.HasPrefix(s, "new:"):
		side = "new"
		s = strings.TrimSpace(strings.TrimPrefix(s, "new:"))
	case strings.HasPrefix(s, "-"):
		side = "old"
		s = strings.TrimSpace(strings.TrimPrefix(s, "-"))
	case strings.HasPrefix(s, "+"):
		side = "new"
		s = strings.TrimSpace(strings.TrimPrefix(s, "+"))
	}
	n, convErr := strconv.Atoi(s)
	if convErr != nil || n <= 0 {
		return "", 0, fmt.Errorf("Invalid line %q · use a positive number or old:N", strings.TrimSpace(raw))
	}
	return side, n, nil
}

func (a *Aside) executeJumpToLine(raw string) {
	side, target, err := parseJumpTarget(raw)
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	file := a.files[a.active]
	if file == nil {
		a.closeJumpToLine()
		return
	}
	if a.showLargeDiff(a.active) {
		a.renderActive(true)
	}
	row, exact := a.findFileRowForLine(side, target)
	if !exact {
		// Check if the target line lives inside a collapsed unchanged gap and open it.
		if gap, found := a.gapContainingLine(file, side, target); found {
			key := a.viewKey(a.active)
			if a.openGaps[key] == nil {
				a.openGaps[key] = map[int]bool{}
			}
			a.openGaps[key][gap] = true
			a.renderActive(true)
			row, exact = a.findFileRowForLine(side, target)
		}
	}
	if row < 0 {
		a.notifyWarning(fmt.Sprintf("No %s lines available in %s", side, a.active))
		a.closeJumpToLine()
		return
	}
	a.jumping.Set(false)
	a.lineCursor = true
	a.setCursor(row, row)
	a.playBeacon(a.active, row, row, 0.5)
	a.pendingAnchorScroll = &sourceScrollTarget{Side: side, Line: target}
	if !exact {
		a.notifyInfo(fmt.Sprintf("Line %d not in %s side · jumped to nearest line", target, side))
	}
	a.bump()
	t.RequestFocus(viewerScrollID)
}

func (a *Aside) gapContainingLine(file *DiffFile, side string, target int) (int, bool) {
	if file == nil || len(file.Hunks) == 0 || file.IsBinary || file.Note != "" {
		return 0, false
	}
	oldLines, newLines, err := a.displayTexts(file)
	if err != nil {
		return 0, false
	}
	segments, ok := alignSegments(file, oldLines, newLines, file.OldPath != "", file.NewPath != "")
	if !ok {
		return 0, false
	}
	for _, seg := range segments {
		if seg.Gap < 0 {
			continue
		}
		for _, line := range seg.Lines {
			num := line.NewLine
			if side == "old" {
				num = line.OldLine
			}
			if num == target {
				return seg.Gap, true
			}
		}
	}
	return 0, false
}

// findFileRowForLine returns the file row index for (side, target), or the
// closest line on that side when the exact line is absent.
func (a *Aside) findFileRowForLine(side string, target int) (row int, exact bool) {
	bestRow, bestDist := -1, 1<<30
	check := func(idx, num int) bool {
		if num <= 0 {
			return false
		}
		if num == target {
			bestRow, bestDist = idx, 0
			return true
		}
		dist := num - target
		if dist < 0 {
			dist = -dist
		}
		if dist < bestDist {
			bestRow, bestDist = idx, dist
		}
		return false
	}
	if a.displayMode() == DiffLayoutSideBySide {
		if a.fileSplit == nil {
			return -1, false
		}
		for i, r := range a.fileSplit.Rows {
			var num int
			if side == "old" && r.Left != nil {
				num = r.Left.LineNumber
			} else if side != "old" && r.Right != nil {
				num = r.Right.LineNumber
			}
			if check(i, num) {
				return i, true
			}
		}
		return bestRow, false
	}
	if a.fileUnified == nil {
		return -1, false
	}
	for i, line := range a.fileUnified.Lines {
		num := line.NewLine
		if side == "old" {
			num = line.OldLine
		}
		if check(i, num) {
			return i, true
		}
	}
	return bestRow, false
}

// topVisibleSourceLine finds the source line coordinate at the top of the diff
// viewport so toggling layout (v) or line wrap (w) keeps the reader in place.
func (a *Aside) topVisibleSourceLine() (sourceScrollTarget, bool) {
	if len(a.codeBounds) == 0 {
		return sourceScrollTarget{}, false
	}
	top := a.scroll.Offset.Peek()
	mode := a.displayMode()
	for _, section := range a.sections {
		if section.Code == nil {
			continue
		}
		bounds, ok := a.codeBounds[section.Code]
		if !ok || bounds.Y+bounds.Height <= top {
			continue
		}
		y := bounds.Y
		heights := a.sectionRowHeights(section, bounds.Width)
		if mode == DiffLayoutSideBySide {
			split := section.Code.SideBySide.Peek()
			for i, h := range heights {
				if y+h > top && i < len(split.Rows) {
					for j := i; j < len(split.Rows); j++ {
						r := split.Rows[j]
						if r.Right != nil && r.Right.LineNumber > 0 {
							return sourceScrollTarget{Side: "new", Line: r.Right.LineNumber}, true
						}
						if r.Left != nil && r.Left.LineNumber > 0 {
							return sourceScrollTarget{Side: "old", Line: r.Left.LineNumber}, true
						}
					}
					break
				}
				y += h
			}
		} else {
			rendered := section.Code.Rendered.Peek()
			for i, h := range heights {
				if y+h > top && i < len(rendered.Lines) {
					for j := i; j < len(rendered.Lines); j++ {
						l := rendered.Lines[j]
						if l.NewLine > 0 {
							return sourceScrollTarget{Side: "new", Line: l.NewLine}, true
						}
						if l.OldLine > 0 {
							return sourceScrollTarget{Side: "old", Line: l.OldLine}, true
						}
					}
					break
				}
				y += h
			}
		}
	}
	return sourceScrollTarget{}, false
}

// applyPendingAnchorScroll resolves a pending source-line scroll target after
// layout has measured the new code section bounds.
func (a *Aside) applyPendingAnchorScroll() {
	target := a.pendingAnchorScroll
	if target == nil || a.reviewViewportHeight <= 0 {
		return
	}
	a.pendingAnchorScroll = nil
	mode := a.displayMode()
	bestY, bestDist, found := 0, 1<<30, false
	for _, section := range a.sections {
		if section.Code == nil {
			continue
		}
		bounds, ok := a.codeBounds[section.Code]
		if !ok {
			continue
		}
		heights := a.sectionRowHeights(section, bounds.Width)
		y := bounds.Y
		if mode == DiffLayoutSideBySide {
			split := section.Code.SideBySide.Peek()
			for i, h := range heights {
				if i >= len(split.Rows) {
					break
				}
				r := split.Rows[i]
				num := 0
				if target.Side == "old" && r.Left != nil {
					num = r.Left.LineNumber
				} else if target.Side != "old" && r.Right != nil {
					num = r.Right.LineNumber
				}
				if num > 0 {
					dist := num - target.Line
					if dist < 0 {
						dist = -dist
					}
					if !found || dist < bestDist {
						bestY, bestDist, found = y, dist, true
					}
					if dist == 0 {
						break
					}
				}
				y += h
			}
		} else {
			rendered := section.Code.Rendered.Peek()
			for i, h := range heights {
				if i >= len(rendered.Lines) {
					break
				}
				l := rendered.Lines[i]
				num := l.NewLine
				if target.Side == "old" {
					num = l.OldLine
				}
				if num > 0 {
					dist := num - target.Line
					if dist < 0 {
						dist = -dist
					}
					if !found || dist < bestDist {
						bestY, bestDist, found = y, dist, true
					}
					if dist == 0 {
						break
					}
				}
				y += h
			}
		}
		if found && bestDist == 0 {
			break
		}
	}
	if !found {
		return
	}
	offset := clampInt(bestY, 0, max(0, a.reviewContentHeight-a.reviewViewportHeight))
	a.scroll.Offset.Set(offset)
}
