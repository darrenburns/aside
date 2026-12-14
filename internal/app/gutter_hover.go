package app

import (
	"math"

	t "github.com/darrenburns/terma"
)

const (
	// gutterHoverRailRadius is how many visual rows above and below the hovered
	// gutter row the vertical rail glow radiates before fading completely to rest.
	gutterHoverRailRadius = 5
)

// gutterHoverRailWeights defines the symmetric vertical emission falloff from
// distance 0 (the hovered row) out to gutterHoverRailRadius. It combines a
// distinct focal peak at the cursor with a soft atmospheric tail so the active
// row stays easy to pinpoint while the light tapers smoothly along the rail.
var gutterHoverRailWeights = [gutterHoverRailRadius + 1]float64{
	1.00,
	0.64,
	0.38,
	0.20,
	0.09,
	0.03,
}

type gutterRailKind uint8

const (
	gutterRailNeutral gutterRailKind = iota
	gutterRailAdd
	gutterRailRemove
	gutterRailPrimary
)

// gutterHoverPalette caches the chromatic emission targets derived once per
// theme so hover repaints do zero HSL math or allocations per row.
type gutterHoverPalette struct {
	primaryPeak t.Color
	primaryHalo t.Color
	focusedPeak t.Color
	addPeak     t.Color
	removePeak  t.Color
}

// gutterHoverEmission describes an active gutter hover that should cast a
// vertical gradient glow along the hovered gutter's left-edge rail.
type gutterHoverEmission struct {
	active     bool
	row        int
	visualRow  int
	lane       DiffSelectionLane
	sourceKind gutterRailKind
}

func newGutterHoverPalette(theme t.ThemeData) gutterHoverPalette {
	primary := energizeRailColor(theme.Primary, theme.IsLight, 0.08, 0.03)
	companion := harmoniousRailCompanion(theme)

	// Shift the outer halo gently toward the theme's closest harmonious accent
	// so the gradient breathes with theme colour rather than washing toward white.
	halo := primary
	if companion.IsSet() {
		halo = primary.Blend(energizeRailColor(companion, theme.IsLight, 0.06, 0.02), 0.42)
	}

	focusedPeak := energizeRailColor(theme.Primary, theme.IsLight, 0.12, 0.04)
	if companion.IsSet() {
		focusedPeak = focusedPeak.Blend(energizeRailColor(companion, theme.IsLight, 0.08, 0.03), 0.24)
	}

	return gutterHoverPalette{
		primaryPeak: primary,
		primaryHalo: halo,
		focusedPeak: focusedPeak,
		addPeak:     energizeRailColor(theme.Success, theme.IsLight, 0.14, 0.05),
		removePeak:  energizeRailColor(theme.Error, theme.IsLight, 0.14, 0.05),
	}
}

// energizeRailColor makes a rail colour read as brighter/more luminous without
// bleaching it toward white: chroma increases first, dark themes lift lightness
// only below a pastel ceiling, and light themes deepen slightly for paper contrast.
func energizeRailColor(c t.Color, isLight bool, satBoost, lightStep float64) t.Color {
	if !c.IsSet() {
		return c
	}
	h, s, l := c.HSL()
	if s > 0.05 {
		s = min(1.0, s+satBoost)
	}
	if isLight {
		if l > 0.24 {
			l = max(0.24, l-lightStep)
		}
	} else {
		const darkLightnessCeiling = 0.78
		if l < darkLightnessCeiling {
			l = min(darkLightnessCeiling, l+lightStep)
		}
	}
	return t.HSL(h, s, l)
}

// harmoniousRailCompanion picks the theme accent closest in hue to Primary
// (strictly avoiding complementary hues across the colour wheel that blend
// muddy in RGB) for the outer tail of neutral rail emission.
func harmoniousRailCompanion(theme t.ThemeData) t.Color {
	if !theme.Primary.IsSet() {
		return t.Color{}
	}
	ph, ps, _ := theme.Primary.HSL()
	if ps < 0.08 {
		return t.Color{}
	}
	candidates := [3]t.Color{theme.Accent, theme.Secondary, theme.Info}
	bestDist := 96.0
	var best t.Color
	for _, cand := range candidates {
		if !cand.IsSet() {
			continue
		}
		ch, cs, _ := cand.HSL()
		if cs < 0.20 {
			continue
		}
		d := hueDistanceDegrees(ph, ch)
		if d < 12 {
			continue
		}
		if d < bestDist {
			bestDist = d
			best = cand
		}
	}
	return best
}

func hueDistanceDegrees(a, b float64) float64 {
	d := math.Abs(a - b)
	if d > 180 {
		d = 360 - d
	}
	return d
}

func gutterRailKindForLine(kind RenderedLineKind) gutterRailKind {
	switch kind {
	case RenderedLineAdd:
		return gutterRailAdd
	case RenderedLineRemove:
		return gutterRailRemove
	default:
		return gutterRailNeutral
	}
}

func (e gutterHoverEmission) distanceAndWeight(visualRow int) (dist int, weight float64, ok bool) {
	if !e.active {
		return 0, 0, false
	}
	dist = visualRow - e.visualRow
	if dist < 0 {
		dist = -dist
	}
	if dist > gutterHoverRailRadius {
		return 0, 0, false
	}
	return dist, gutterHoverRailWeights[dist], true
}

func (d DiffView) gutterHoverPalette() gutterHoverPalette {
	if d.Palette.gutterHover.primaryPeak.IsSet() {
		return d.Palette.gutterHover
	}
	return newGutterHoverPalette(d.commentTheme)
}

func (d DiffView) unifiedGutterHoverEmission(rendered *RenderedFile, hover diffHover) gutterHoverEmission {
	if !d.CommentAffordance || !hover.Active || !hover.Gutter || hover.Lane != DiffSelectionLaneNone {
		return gutterHoverEmission{}
	}
	if rendered == nil || hover.Row < 0 || hover.Row >= len(rendered.Lines) {
		return gutterHoverEmission{}
	}
	line := rendered.Lines[hover.Row]
	if line.OldLine <= 0 && line.NewLine <= 0 {
		return gutterHoverEmission{}
	}
	sourceKind := gutterRailKindForLine(line.Kind)
	if d.State.LineSelected(hover.Row) || (len(d.CommentRanges) > 0 && (d.hasFocusedComment("old", line.OldLine) || d.hasFocusedComment("new", line.NewLine))) {
		sourceKind = gutterRailPrimary
	}
	return gutterHoverEmission{
		active:     true,
		row:        hover.Row,
		visualRow:  hover.VisualRow,
		lane:       hover.Lane,
		sourceKind: sourceKind,
	}
}

func (d DiffView) splitGutterHoverEmission(sideBySide *SideBySideRenderedFile, hover diffHover) gutterHoverEmission {
	if !d.CommentAffordance || !hover.Active || !hover.Gutter {
		return gutterHoverEmission{}
	}
	if d.State != nil && d.State.SideDividerDragging() {
		return gutterHoverEmission{}
	}
	if sideBySide == nil || hover.Row < 0 || hover.Row >= len(sideBySide.Rows) {
		return gutterHoverEmission{}
	}
	row := sideBySide.Rows[hover.Row]
	if row.Shared != nil {
		return gutterHoverEmission{}
	}
	var sourceKind gutterRailKind
	switch hover.Lane {
	case DiffSelectionLaneLeft:
		if row.Left == nil || row.Left.LineNumber <= 0 {
			return gutterHoverEmission{}
		}
		sourceKind = gutterRailKindForLine(row.Left.Kind)
		if d.State.LineSelected(hover.Row) || (len(d.CommentRanges) > 0 && d.hasFocusedComment("old", row.Left.LineNumber)) {
			sourceKind = gutterRailPrimary
		}
	case DiffSelectionLaneRight:
		if row.Right == nil || row.Right.LineNumber <= 0 {
			return gutterHoverEmission{}
		}
		sourceKind = gutterRailKindForLine(row.Right.Kind)
		if d.State.LineSelected(hover.Row) || (len(d.CommentRanges) > 0 && d.hasFocusedComment("new", row.Right.LineNumber)) {
			sourceKind = gutterRailPrimary
		}
	default:
		return gutterHoverEmission{}
	}
	return gutterHoverEmission{
		active:     true,
		row:        hover.Row,
		visualRow:  hover.VisualRow,
		lane:       hover.Lane,
		sourceKind: sourceKind,
	}
}

// unifiedSameHunk reports whether rows a and b lie in the same hunk without an
// intervening header or gap banner that interrupts the vertical rail.
func unifiedSameHunk(rendered *RenderedFile, a, b int) bool {
	if rendered == nil || a < 0 || b < 0 || a >= len(rendered.Lines) || b >= len(rendered.Lines) {
		return false
	}
	lo, hi := min(a, b), max(a, b)
	for i := lo; i <= hi; i++ {
		if rendered.Lines[i].OldLine <= 0 && rendered.Lines[i].NewLine <= 0 {
			return false
		}
	}
	return true
}

// splitSameHunk reports whether split rows a and b lie in the same hunk without
// an intervening shared header or gap banner.
func splitSameHunk(sideBySide *SideBySideRenderedFile, a, b int) bool {
	if sideBySide == nil || a < 0 || b < 0 || a >= len(sideBySide.Rows) || b >= len(sideBySide.Rows) {
		return false
	}
	lo, hi := min(a, b), max(a, b)
	for i := lo; i <= hi; i++ {
		if sideBySide.Rows[i].Shared != nil {
			return false
		}
	}
	return true
}

// gutterHoverRailColor computes the illuminated colour for one cell of the
// vertical rail at distance dist from the hovered gutter row. Changed lines
// always illuminate in their own semantic hue (emerald for additions, ruby for
// removals); neutral context rows illuminate in the theme's Primary-to-halo
// gradient when hovering a neutral/focused row, or catch a softer spillover of
// the hovered change's hue so interleaved +/- blocks never clash across themes.
func (d DiffView) gutterHoverRailColor(kind, sourceKind gutterRailKind, resting t.Color, dist int, weight float64) t.Color {
	bg := d.commentTheme.Background
	if !resting.IsSet() {
		resting = bg
	} else if !resting.IsOpaque() {
		resting = resting.BlendOver(bg)
	}
	if weight <= 0 {
		return resting
	}
	p := d.gutterHoverPalette()
	switch kind {
	case gutterRailAdd:
		return resting.Blend(p.addPeak, weight)
	case gutterRailRemove:
		return resting.Blend(p.removePeak, weight)
	case gutterRailPrimary:
		return resting.Blend(p.focusedPeak, weight*0.70)
	default:
		switch sourceKind {
		case gutterRailAdd:
			return resting.Blend(p.addPeak, weight*0.60)
		case gutterRailRemove:
			return resting.Blend(p.removePeak, weight*0.60)
		default:
			tFrac := float64(dist) / float64(gutterHoverRailRadius)
			emitted := p.primaryPeak.Blend(p.primaryHalo, tFrac)
			return resting.Blend(emitted, weight)
		}
	}
}

func (d DiffView) drawUnifiedGutterHoverRail(ctx *t.RenderContext, rendered *RenderedFile, emit gutterHoverEmission, row, contentRow, lineIdx int, line RenderedDiffLine, selected, focusedBar bool, gutterBg t.Color, hasGutterBg bool) {
	if !emit.active || ctx.Width <= 0 {
		return
	}
	dist, weight, ok := emit.distanceAndWeight(contentRow)
	if !ok || !unifiedSameHunk(rendered, emit.row, lineIdx) {
		return
	}
	kind := gutterRailNeutral
	resting := d.commentTheme.Background
	if selected || focusedBar {
		kind = gutterRailPrimary
		resting = d.commentTheme.Primary
	} else if borderColor, ok := d.Palette.ChangeBorderColorForKind(line.Kind); ok {
		kind = gutterRailKindForLine(line.Kind)
		resting = borderColor.BlendOver(d.resolvedGutterBg(gutterBg, hasGutterBg))
	}
	lit := d.gutterHoverRailColor(kind, emit.sourceKind, resting, dist, weight)
	drawCommentBoxEdge(ctx, 0, row, lit, d.commentTheme.Background)
}

func (d DiffView) drawSplitGutterHoverRail(ctx *t.RenderContext, sideBySide *SideBySideRenderedFile, emit gutterHoverEmission, panes sidePaneLayout, row, contentRow, rowIdx int, line SideBySideRenderedRow, selected, rowHovered, oldGapFocused, newGapFocused bool) {
	if !emit.active {
		return
	}
	dist, weight, ok := emit.distanceAndWeight(contentRow)
	if !ok || !splitSameHunk(sideBySide, emit.row, rowIdx) {
		return
	}

	switch emit.lane {
	case DiffSelectionLaneLeft:
		if panes.LeftPaneWidth <= 0 || panes.LeftGutterWidth <= 0 || panes.LeftPaneX < 0 || panes.LeftPaneX >= ctx.Width {
			return
		}
		kind := gutterRailNeutral
		resting := d.commentTheme.Background
		leftFocused := oldGapFocused || (line.Left != nil && (selected || (len(d.CommentRanges) > 0 && d.hasFocusedComment("old", line.Left.LineNumber))))
		if leftFocused {
			kind = gutterRailPrimary
			resting = d.commentTheme.Primary
		} else if line.Left != nil {
			if borderColor, ok := d.Palette.ChangeBorderColorForKind(line.Left.Kind); ok {
				kind = gutterRailKindForLine(line.Left.Kind)
				resting = borderColor.BlendOver(d.sideChangeGutterBg(line.Left.Kind, rowHovered))
			}
		}
		lit := d.gutterHoverRailColor(kind, emit.sourceKind, resting, dist, weight)
		drawCommentBoxEdge(ctx, panes.LeftPaneX, row, lit, d.commentTheme.Background)

	case DiffSelectionLaneRight:
		if !shouldRenderSideDivider(line) || panes.DividerWidth <= 0 || panes.DividerX < 0 || panes.DividerX >= ctx.Width {
			return
		}
		kind := gutterRailNeutral
		resting := d.commentTheme.Background
		rightFocused := newGapFocused || (line.Right != nil && (selected || (len(d.CommentRanges) > 0 && d.hasFocusedComment("new", line.Right.LineNumber))))
		if rightFocused {
			kind = gutterRailPrimary
			resting = d.commentTheme.Primary
		} else if line.Right != nil {
			if borderColor, ok := d.Palette.ChangeBorderColorForKind(line.Right.Kind); ok {
				kind = gutterRailKindForLine(line.Right.Kind)
				resting = borderColor.BlendOver(d.sideChangeGutterBg(line.Right.Kind, rowHovered))
			} else if style, ok := d.sideDividerStyle(line); ok && style.ForegroundColor != nil && style.ForegroundColor.IsSet() {
				resting = style.ForegroundColor.ColorAt(1, 1, 0, 0).BlendOver(d.commentTheme.Background)
			}
		} else if style, ok := d.sideDividerStyle(line); ok && style.ForegroundColor != nil && style.ForegroundColor.IsSet() {
			resting = style.ForegroundColor.ColorAt(1, 1, 0, 0).BlendOver(d.commentTheme.Background)
		}
		lit := d.gutterHoverRailColor(kind, emit.sourceKind, resting, dist, weight)
		drawCommentBoxEdge(ctx, panes.DividerX, row, lit, d.commentTheme.Background)
	}
}

func (d DiffView) sideChangeGutterBg(kind RenderedLineKind, rowHovered bool) t.Color {
	gutterBg := d.commentTheme.Background
	hasGutterBg := false
	if gutterStyle, ok := d.Palette.GutterStyleForKind(kind); ok && gutterStyle.BackgroundColor != nil && gutterStyle.BackgroundColor.IsSet() {
		gutterBg = gutterStyle.BackgroundColor.ColorAt(1, 1, 0, 0)
		hasGutterBg = true
	}
	if rowHovered {
		gutterBg = d.gutterHoverBackground(gutterBg, hasGutterBg)
		hasGutterBg = true
	}
	return d.resolvedGutterBg(gutterBg, hasGutterBg)
}
