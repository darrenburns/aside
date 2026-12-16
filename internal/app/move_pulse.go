package app

import (
	"math"
	"time"

	t "github.com/darrenburns/terma"
	uv "github.com/darrenburns/ultraviolet"
)

// A crest advances one row every three frames. Repeating it every eight
// rows keeps direction visible even when one end is far offscreen.
const (
	moveWaveRows   = 8
	moveWaveStep   = 30 * time.Millisecond
	moveWaveFrames = 3 * moveWaveRows
)

type movePulse struct {
	block    *movedBlock
	layout   DiffLayoutMode
	from, to moveSpan // File rows, before wrapping and interleaved threads.
	clock    *t.FrameAnimation[float64]
}

type moveSpan struct{ first, last int }

func (s moveSpan) contains(row int) bool { return s.first <= row && row <= s.last }

// The root runs this at layout, including when the diff disappears. Only the
// paint layer reads the clock, so a tick never rebuilds the review widgets.
func (a *Aside) syncMovePulse(block *movedBlock) {
	p := &a.movePulse
	if p.block == block && (block == nil || p.layout == a.displayMode()) {
		return
	}
	if p.clock != nil {
		p.clock.Stop()
	}
	*p = movePulse{}
	if block == nil {
		return
	}

	// Both renderers keep each matched run contiguous. Resolve its file
	// rows once when the active pair changes, never on an animation tick.
	oldRow, oldOK := a.findFileRowForLine("old", block.oldStart)
	newRow, newOK := a.findFileRowForLine("new", block.newStart)
	if !oldOK || !newOK {
		return
	}
	frames := make([]float64, moveWaveFrames)
	for i := range frames {
		frames[i] = float64(i) / moveWaveFrames
	}
	*p = movePulse{
		block: block, layout: a.displayMode(),
		from: moveSpan{oldRow, oldRow + block.length - 1},
		to:   moveSpan{newRow, newRow + block.length - 1},
		clock: t.NewFrameAnimation(t.FrameAnimationConfig[float64]{
			Frames: frames, FrameTime: moveWaveStep, Loop: true,
		}),
	}
	p.clock.Start()
}

// Convert file rows to positions in the scroll content. The two edges can
// be in different widgets if a thread splits a moved block.
func (a *Aside) visualMoveSpan(rows moveSpan) (moveSpan, bool) {
	var span moveSpan
	found := false
	for _, section := range a.sections {
		if section.Code == nil || section.Start > rows.last {
			continue
		}
		end := section.Start + a.sectionRowCount(section)
		if end <= rows.first {
			continue
		}
		bounds, ok := a.codeBounds[section.Code]
		if !ok {
			return moveSpan{}, false
		}
		offsets := a.sectionWrapOffsets(section, bounds.Width)
		y := func(row int) int {
			i := row - section.Start
			if offsets != nil {
				i = offsets[i]
			}
			return bounds.Y + i
		}
		if rows.first >= section.Start {
			span.first, found = y(rows.first), true
		}
		if rows.last < end {
			span.last = y(rows.last+1) - 1
			return span, found
		}
	}
	return moveSpan{}, false
}

// A short, rounded leading edge and a longer fade give the wave direction.
func moveWave(phase float64, distance int) float64 {
	lag := phase - float64(distance%moveWaveRows)/moveWaveRows
	lag -= math.Floor(lag)
	if lag > .70 {
		lag = (1 - lag) / .30
	} else {
		lag /= .70
	}
	wave := .5 + .5*math.Cos(math.Pi*lag)
	return wave * wave
}

func (a *Aside) paintMovePulse(ctx *t.RenderContext) {
	p := &a.movePulse
	if p.clock == nil {
		return
	}
	src, ok := a.visualMoveSpan(p.from)
	if !ok {
		return
	}
	dst, ok := a.visualMoveSpan(p.to)
	if !ok {
		return
	}
	offset := a.scroll.Offset.Peek()
	top := max(offset, min(src.first, dst.first))
	bottom := min(offset+a.reviewViewportHeight-1, max(src.last, dst.last))
	if top > bottom {
		return
	}
	phase := p.clock.Value().Get()
	theme := ctx.Theme()
	peak, _ := NewThemePalette(theme).ChangeBorderColorForKind(renderedLineMovedActive)
	dim := theme.Background.Blend(peak, .16)

	// Restrict the transformation to the visible rail of each code section.
	// The left edge of a split diff and all comment cards stay untouched.
	for state, bounds := range a.codeBounds {
		first, last := max(top, bounds.Y), min(bottom, bounds.Y+bounds.Height-1)
		if first > last {
			continue
		}
		x := bounds.X
		if p.layout == DiffLayoutSideBySide {
			panes := sideBySidePaneLayout(bounds.Width, state.SideBySide.Peek(), a.hideSigns.Peek(), a.diffRatio.Peek())
			if panes.DividerWidth == 0 {
				continue
			}
			x += panes.DividerX
		}
		ctx.SubContext(x, first, 1, last-first+1).TransformCells(func(col, row int, cell uv.Cell) uv.Cell {
			if col != 0 || cell.Width != 1 || (cell.Content != " " && cell.Content != commentBoxLeftEdge) {
				return cell // Keep gap captions and other glyphs intact.
			}
			y := first + row
			distance := 0 // Aligned copies pulse in place on the divider.
			if src.first < dst.first {
				distance = y - src.first
			} else if src.first > dst.first {
				distance = src.last - y
			}
			base := theme.Background
			if cell.Content == commentBoxLeftEdge && cell.Style.Fg != nil {
				base = t.FromANSI(cell.Style.Fg)
			}
			low := base.Blend(dim, .78)
			if src.contains(y) || dst.contains(y) {
				low = base.Blend(dim, .40)
			}
			cell.Content = commentBoxLeftEdge
			cell.Style.Attrs |= uv.AttrReverse
			cell.Style.Fg = ctx.ANSIColor(low.Blend(peak, moveWave(phase, distance)))
			if cell.Style.Bg == nil {
				cell.Style.Bg = ctx.ANSIColor(theme.Background)
			}
			return cell
		})
	}
}
