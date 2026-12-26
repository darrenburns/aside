package app

import "github.com/charmbracelet/x/ansi"

// Wrapped rows normally start at exact multiples of the wrap width. A line
// with two-cell characters may not divide there, so it is measured: a row
// ends early rather than cut a character in half.

// wrapRowStarts returns the display column at which each wrapped row begins,
// followed by the line's total width. It returns nil when rows divide evenly.
func wrapRowStarts(segments []RenderedSegment, contentWidth, wrapWidth int) []int {
	if wrapWidth <= 1 || contentWidth <= wrapWidth {
		return nil
	}
	narrow := true
	for _, segment := range segments {
		if !isPrintableASCII(segment.Text) {
			narrow = false
			break
		}
	}
	if narrow {
		return nil
	}
	starts := []int{0}
	column := 0
	for _, segment := range segments {
		for text := segment.Text; text != ""; {
			grapheme, width := ansi.FirstGraphemeCluster(text, ansi.GraphemeWidth)
			if grapheme == "" {
				break
			}
			if width <= 0 {
				width = max(1, ansi.StringWidth(grapheme))
			}
			if column+width > starts[len(starts)-1]+wrapWidth {
				starts = append(starts, column)
			}
			column += width
			text = text[len(grapheme):]
		}
	}
	return append(starts, column)
}

func wrapRowCount(segments []RenderedSegment, contentWidth, wrapWidth int) int {
	if wrapWidth <= 0 || contentWidth <= 0 {
		return 1
	}
	if starts := wrapRowStarts(segments, contentWidth, wrapWidth); starts != nil {
		return len(starts) - 1
	}
	return (contentWidth + wrapWidth - 1) / wrapWidth
}

// wrapRowSpan returns the first display column of a wrapped row and how many
// columns it holds.
func wrapRowSpan(segments []RenderedSegment, contentWidth, wrapWidth, row int) (start, width int) {
	if starts := wrapRowStarts(segments, contentWidth, wrapWidth); starts != nil && row+1 < len(starts) {
		return starts[row], starts[row+1] - starts[row]
	}
	return row * wrapWidth, wrapWidth
}

// wrapRowForColumn is the wrapped row that shows a display column.
func wrapRowForColumn(segments []RenderedSegment, contentWidth, wrapWidth, column int) int {
	if starts := wrapRowStarts(segments, contentWidth, wrapWidth); starts != nil {
		row := 0
		for row+2 < len(starts) && starts[row+1] <= column {
			row++
		}
		return row
	}
	return column / max(1, wrapWidth)
}

// wrappedContentColumn maps a pointer position in a wrapped row to a column.
func wrappedContentColumn(segments []RenderedSegment, contentWidth, wrapWidth, row, x int) int {
	start, width := wrapRowSpan(segments, contentWidth, wrapWidth, row)
	return start + min(x, width)
}
