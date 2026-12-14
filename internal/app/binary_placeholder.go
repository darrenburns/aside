package app

import (
	"fmt"
	"hash/fnv"
	"path/filepath"
	"strings"

	t "github.com/darrenburns/terma"
)

const binaryFocusPrefix = "binary-"

// halfBlockCanvas paints a pixelGrid at 1×2 pixels per terminal cell using
// U+2584 LOWER HALF BLOCK ('▄'), which both terminals and Terma's SVG snapshot
// renderer draw as pixel-exact rectangles without font-metric seams.
type halfBlockCanvas struct {
	grid         *pixelGrid
	baseBg       t.Color
	checkerboard bool
	checkerA     t.Color
	checkerB     t.Color
}

func (c halfBlockCanvas) Build(t.BuildContext) t.Widget { return c }

func (c halfBlockCanvas) GetStyle() t.Style {
	if c.grid == nil || c.grid.Width <= 0 || c.grid.Height <= 0 {
		return t.Style{Width: t.Cells(0), Height: t.Cells(0)}
	}
	return t.Style{
		Width:  t.Cells(c.grid.Width),
		Height: t.Cells((c.grid.Height + 1) / 2),
	}
}

func (c halfBlockCanvas) composite(x, y int) t.Color {
	if c.grid == nil || x < 0 || y < 0 || x >= c.grid.Width || y >= c.grid.Height {
		return c.baseBg
	}
	bg := c.baseBg
	if c.checkerboard && c.grid.HasAlpha {
		if ((x/2)+(y/2))%2 == 0 {
			bg = c.checkerA
		} else {
			bg = c.checkerB
		}
	}
	px := c.grid.at(x, y)
	if px.A == 0 {
		return bg
	}
	fg := t.RGB(px.R, px.G, px.B)
	if px.A == 255 {
		return fg
	}
	return bg.Blend(fg, float64(px.A)/255.0)
}

func (c halfBlockCanvas) Render(ctx *t.RenderContext) {
	if c.grid == nil || c.grid.Width <= 0 || c.grid.Height <= 0 || ctx.Width <= 0 || ctx.Height <= 0 {
		return
	}
	rows := min(ctx.Height, (c.grid.Height+1)/2)
	cols := min(ctx.Width, c.grid.Width)
	for row := 0; row < rows; row++ {
		topY := row * 2
		botY := topY + 1
		for x := 0; x < cols; x++ {
			top := c.composite(x, topY)
			bot := c.composite(x, botY)
			if top == bot {
				ctx.DrawStyledText(x, row, " ", t.Style{BackgroundColor: top})
			} else {
				ctx.DrawStyledText(x, row, "▄", t.Style{
					ForegroundColor: bot,
					BackgroundColor: top,
				})
			}
		}
	}
}

// binaryPlaceholder renders a rich, theme-aware card when viewing a binary file
// instead of a bare line of diff metadata.
type binaryPlaceholder struct {
	app  *Aside
	info *binaryFileInfo
}

func (p binaryPlaceholder) Build(ctx t.BuildContext) t.Widget {
	a := p.app
	theme := ctx.Theme()
	info := p.info
	if info == nil {
		if file := a.files[a.active]; file != nil {
			info = buildBinaryFileInfo(a.review, a.compareFrom, file, "")
		} else {
			return t.Spacer{Height: t.Cells(0)}
		}
	}

	wide := a.wideViewer.Get()
	vpW := a.viewerWidth.Get()
	padX := 2
	if !wide || (vpW > 0 && vpW < 68) {
		padX = 1
	}
	innerW := a.binaryCardInnerWidth()

	statusColor := binaryStatusColor(info.Status, theme)
	statusLabel := binaryStatusLabel(info.Status)

	leftTitle := "[b $Text]Binary file[/]"
	if info.FormatShort != "" && info.FormatShort != "Binary data" {
		leftTitle = fmt.Sprintf("[b $Text]Binary file[/] [$TextMuted]· %s[/]", escapeMarkup(singleLine(info.FormatShort)))
	}
	rightTitle := ""
	if wide && statusLabel != "" {
		rightTitle = fmt.Sprintf("[%s]%s[/]", binaryStatusMarkupColor(info.Status), statusLabel)
	}

	borderColor := theme.Border.Blend(statusColor, .38)
	var border t.Border
	if rightTitle != "" {
		border = t.TallBorder(borderColor, t.BorderTitleMarkup(leftTitle), t.BorderTitleRightMarkup(rightTitle))
	} else {
		border = t.TallBorder(borderColor, t.BorderTitleMarkup(leftTitle))
	}

	children := []t.Widget{}

	// 1. Hero section: decoded image preview(s) OR bespoke half-block emblem + identity.
	if info.hasImagePreview() {
		children = append(children, a.buildBinaryImageHero(info, theme, innerW, wide)...)
	} else {
		children = append(children, a.buildBinaryEmblemHero(info, theme, innerW, wide)...)
	}

	// 2. Metadata & size comparison section (only shown when real facts exist).
	if meta := buildBinaryDetailsSection(info, theme, innerW); len(meta) > 0 {
		children = append(children, messageDivider{theme: theme})
		children = append(children, meta...)
	}

	// 3. Compact hex & ASCII header peek (for non-image binaries or images without
	// decoded thumbnails, when local bytes were readable).
	if !info.hasImagePreview() {
		if hexSection := buildBinaryHexSection(info, theme, innerW); len(hexSection) > 0 {
			children = append(children, messageDivider{theme: theme})
			children = append(children, hexSection...)
		}
	}

	// 4. Interactive action buttons.
	children = append(children, messageDivider{theme: theme})
	children = append(children, a.buildBinaryActions(ctx, theme, innerW))

	card := t.Column{
		ID: "aside-binary-card",
		Style: t.Style{
			Width:           t.Flex(1),
			MaxWidth:        t.Cells(overviewMaxCardWidth),
			Height:          t.Auto,
			Padding:         t.EdgeInsets{Left: padX, Right: padX, Top: 1, Bottom: 1},
			Border:          border,
			BackgroundColor: theme.Surface,
		},
		Children: children,
	}

	return t.Column{
		CrossAlign: t.CrossAxisCenter,
		Style: t.Style{
			Width:           t.Flex(1),
			Height:          t.Auto,
			Padding:         t.EdgeInsetsXY(padX, 1),
			BackgroundColor: theme.Background,
		},
		Children: []t.Widget{card},
	}
}

func (a *Aside) binaryCardInnerWidth() int {
	vpW := a.viewerWidth.Get()
	if vpW <= 0 {
		if a.wideViewer.Get() {
			return overviewMaxCardWidth - 6
		}
		return 56
	}
	padX := 2
	if !a.wideViewer.Get() || vpW < 68 {
		padX = 1
	}
	cardW := min(overviewMaxCardWidth, max(20, vpW-2*padX))
	return max(16, cardW-2-2*padX)
}

func (a *Aside) buildBinaryImageHero(info *binaryFileInfo, theme t.ThemeData, innerW int, wide bool) []t.Widget {
	rows := []t.Widget{
		ellipsisText{Text: t.Text{Spans: binaryPathSpans(info, theme, !wide), Style: t.Style{Width: t.Flex(1)}}},
	}
	if sub := binaryFormatSubtitleSpans(info, theme); len(sub) > 0 {
		rows = append(rows, ellipsisText{Text: t.Text{Spans: sub, Style: t.Style{Width: t.Flex(1)}}})
	}
	rows = append(rows, t.Spacer{Height: t.Cells(1)})

	if info.hasBothImagePreviews() {
		sideBySide := innerW >= 50
		if sideBySide {
			maxCols := min(24, max(10, (innerW-9)/2))
			const maxRows = 7
			beforeBox := buildImagePreviewFrame(info.Old, "Before", "$Error", theme.Border.Blend(theme.Error, .45), maxCols, maxRows, theme)
			afterBox := buildImagePreviewFrame(info.New, "After", "$Success", theme.Border.Blend(theme.Success, .45), maxCols, maxRows, theme)
			arrow := t.Text{Content: "→", Style: t.Style{ForegroundColor: theme.TextMuted, Bold: true}}
			rows = append(rows, t.Row{
				MainAlign:  t.MainAxisCenter,
				CrossAlign: t.CrossAxisCenter,
				Spacing:    2,
				Style:      t.Style{Width: t.Flex(1)},
				Children:   []t.Widget{beforeBox, arrow, afterBox},
			})
		} else {
			maxCols := min(26, max(10, innerW-4))
			const maxRows = 6
			beforeBox := buildImagePreviewFrame(info.Old, "Before", "$Error", theme.Border.Blend(theme.Error, .45), maxCols, maxRows, theme)
			afterBox := buildImagePreviewFrame(info.New, "After", "$Success", theme.Border.Blend(theme.Success, .45), maxCols, maxRows, theme)
			rows = append(rows,
				t.Column{
					CrossAlign: t.CrossAxisCenter,
					Style:      t.Style{Width: t.Flex(1)},
					Children: []t.Widget{
						beforeBox,
						t.Text{Content: "↓", Style: t.Style{ForegroundColor: theme.TextMuted, Bold: true}},
						afterBox,
					},
				},
			)
		}
	} else {
		side := info.New
		label := "Preview"
		labelColor := "$Primary"
		frameBorder := theme.Border.Blend(theme.Primary, .38)
		switch {
		case info.New.ImagePreview == nil && info.Old.ImagePreview != nil:
			side = info.Old
			label = "Removed"
			labelColor = "$Error"
			frameBorder = theme.Border.Blend(theme.Error, .45)
		case info.Status == diffFileStatusAdded:
			label = "New"
			labelColor = "$Success"
			frameBorder = theme.Border.Blend(theme.Success, .45)
		case info.Status == diffFileStatusModified:
			label = "After"
			labelColor = "$Warning"
			frameBorder = theme.Border.Blend(theme.Warning, .45)
		}
		maxCols := min(32, max(12, innerW-4))
		maxRows := 8
		if !wide {
			maxRows = 6
		}
		frame := buildImagePreviewFrame(side, label, labelColor, frameBorder, maxCols, maxRows, theme)
		rows = append(rows, t.Row{
			MainAlign: t.MainAxisCenter,
			Style:     t.Style{Width: t.Flex(1)},
			Children:  []t.Widget{frame},
		})
	}

	if note := binaryExplanationNote(info); note != "" {
		rows = append(rows,
			t.Text{Content: note, Wrap: t.WrapSoft, Style: t.Style{Width: t.Flex(1), ForegroundColor: theme.TextMuted}},
		)
	}
	return rows
}

func buildImagePreviewFrame(side binarySideInfo, title, titleColor string, borderColor t.Color, maxCols, maxRows int, theme t.ThemeData) t.Widget {
	grid := downsampleGrid(side.ImagePreview, maxCols, maxRows*2)
	checkA := theme.Surface.Blend(theme.Background, .42)
	checkB := theme.Surface.Blend(theme.TextDisabled, .18)
	canvas := halfBlockCanvas{
		grid:         grid,
		baseBg:       theme.Surface,
		checkerboard: true,
		checkerA:     checkA,
		checkerB:     checkB,
	}
	boxW := len(title) + 4
	if grid != nil {
		boxW = max(boxW, grid.Width+2)
	}
	frame := t.Column{
		CrossAlign: t.CrossAxisCenter,
		Style: t.Style{
			Width:           t.Cells(boxW),
			Height:          t.Auto,
			Border:          t.RoundedBorder(borderColor, t.BorderTitleMarkup(fmt.Sprintf("[%s]%s[/]", titleColor, title))),
			BackgroundColor: theme.Surface,
		},
		Children: []t.Widget{canvas},
	}

	var capParts []string
	if side.ImageWidth > 0 && side.ImageHeight > 0 {
		capParts = append(capParts, fmt.Sprintf("%d×%d", side.ImageWidth, side.ImageHeight))
	}
	if side.HasSize {
		capParts = append(capParts, formatByteSize(side.Size))
	}
	if len(capParts) == 0 {
		return frame
	}
	return t.Column{
		CrossAlign: t.CrossAxisCenter,
		Children: []t.Widget{
			frame,
			t.Text{Content: strings.Join(capParts, " · "), Style: t.Style{ForegroundColor: theme.TextMuted}},
		},
	}
}

func (a *Aside) buildBinaryEmblemHero(info *binaryFileInfo, theme t.ThemeData, innerW int, wide bool) []t.Widget {
	identity := []t.Widget{
		ellipsisText{Text: t.Text{Spans: binaryPathSpans(info, theme, !wide), Style: t.Style{Width: t.Flex(1)}}},
	}
	if sub := binaryFormatSubtitleSpans(info, theme); len(sub) > 0 {
		identity = append(identity, ellipsisText{Text: t.Text{Spans: sub, Style: t.Style{Width: t.Flex(1)}}})
	}
	if summary := binaryStatusSummarySpans(info, theme); len(summary) > 0 {
		identity = append(identity, ellipsisText{Text: t.Text{Spans: summary, Style: t.Style{Width: t.Flex(1)}}})
	}
	if note := binaryExplanationNote(info); note != "" {
		identity = append(identity, t.Text{Content: note, Wrap: t.WrapSoft, Style: t.Style{Width: t.Flex(1), ForegroundColor: theme.TextMuted}})
	}

	if innerW < 38 {
		return identity
	}

	emblem := halfBlockCanvas{
		grid:   buildBinaryEmblemGrid(info, theme),
		baseBg: theme.Surface,
	}
	return []t.Widget{
		t.Row{
			Spacing:    2,
			CrossAlign: t.CrossAxisCenter,
			Style:      t.Style{Width: t.Flex(1)},
			Children: []t.Widget{
				emblem,
				t.Column{
					Style:    t.Style{Width: t.Flex(1), Height: t.Auto},
					Children: identity,
				},
			},
		},
	}
}

func binaryPathSpans(info *binaryFileInfo, theme t.ThemeData, inlineStatus bool) []t.Span {
	var spans []t.Span
	if inlineStatus {
		if label := binaryStatusLabel(info.Status); label != "" {
			spans = append(spans,
				t.StyledSpan(label, t.SpanStyle{Foreground: binaryStatusColor(info.Status, theme), Bold: true}),
				t.ColorSpan("  ", theme.TextDisabled),
			)
		}
	}
	if info.Status == diffFileStatusRenamed && info.OldPath != "" && info.OldPath != info.Path {
		spans = append(spans,
			t.ColorSpan(singleLine(info.OldPath), theme.TextMuted),
			t.ColorSpan(" → ", theme.TextDisabled),
		)
	}
	dir := filepath.Dir(info.Path)
	base := filepath.Base(info.Path)
	if dir != "." && dir != "" && dir != "/" {
		spans = append(spans, t.ColorSpan(singleLine(dir)+"/", theme.TextMuted))
	}
	spans = append(spans, t.StyledSpan(singleLine(base), t.SpanStyle{Foreground: theme.Text, Bold: true}))
	return spans
}

func binaryFormatSubtitleSpans(info *binaryFileInfo, theme t.ThemeData) []t.Span {
	var spans []t.Span
	addSep := func() {
		if len(spans) > 0 {
			spans = append(spans, t.ColorSpan(" · ", theme.TextDisabled))
		}
	}
	if info.FormatShort != "" {
		spans = append(spans, t.ColorSpan(singleLine(info.FormatShort), binaryCategoryAccent(info.Category, theme)))
	}
	if info.FormatDetail != "" && info.FormatDetail != info.FormatShort {
		addSep()
		spans = append(spans, t.ColorSpan(singleLine(info.FormatDetail), theme.TextMuted))
	}
	// Image dimensions summary.
	oldHasDims := info.Old.ImageWidth > 0 && info.Old.ImageHeight > 0
	newHasDims := info.New.ImageWidth > 0 && info.New.ImageHeight > 0
	switch {
	case oldHasDims && newHasDims && (info.Old.ImageWidth != info.New.ImageWidth || info.Old.ImageHeight != info.New.ImageHeight):
		addSep()
		spans = append(spans,
			t.ColorSpan(fmt.Sprintf("%d × %d", info.Old.ImageWidth, info.Old.ImageHeight), theme.TextMuted),
			t.ColorSpan(" → ", theme.TextDisabled),
			t.ColorSpan(fmt.Sprintf("%d × %d px", info.New.ImageWidth, info.New.ImageHeight), theme.Text),
		)
	case newHasDims:
		addSep()
		spans = append(spans, t.ColorSpan(fmt.Sprintf("%d × %d px", info.New.ImageWidth, info.New.ImageHeight), theme.TextMuted))
	case oldHasDims:
		addSep()
		spans = append(spans, t.ColorSpan(fmt.Sprintf("%d × %d px", info.Old.ImageWidth, info.Old.ImageHeight), theme.TextMuted))
	}
	colorModel := info.New.ImageColorModel
	if colorModel == "" {
		colorModel = info.Old.ImageColorModel
	}
	if colorModel != "" {
		addSep()
		spans = append(spans, t.ColorSpan(colorModel, theme.TextMuted))
	}
	return spans
}

func binaryStatusSummarySpans(info *binaryFileInfo, theme t.ThemeData) []t.Span {
	var spans []t.Span
	addSep := func() {
		if len(spans) > 0 {
			spans = append(spans, t.ColorSpan(" · ", theme.TextDisabled))
		}
	}
	switch info.Status {
	case diffFileStatusAdded:
		spans = append(spans, t.ColorSpan("New binary file", theme.Success))
	case diffFileStatusDeleted:
		spans = append(spans, t.ColorSpan("Deleted binary file", theme.Error))
	case diffFileStatusRenamed:
		spans = append(spans, t.ColorSpan("Renamed binary file", theme.Info))
		if info.Similarity > 0 {
			addSep()
			spans = append(spans, t.ColorSpan(fmt.Sprintf("%d%% similar", info.Similarity), theme.TextMuted))
		}
	case diffFileStatusModified:
		spans = append(spans, t.ColorSpan("Binary contents changed", theme.Warning))
	default:
		spans = append(spans, t.ColorSpan("Unchanged binary file", theme.TextMuted))
	}
	if info.OldMode != "" && info.NewMode != "" && info.OldMode != info.NewMode {
		addSep()
		spans = append(spans, t.ColorSpan(fmt.Sprintf("mode %s → %s", info.OldMode, formatFileMode(info.NewMode)), theme.Warning))
	} else if mode := firstNonEmpty(info.NewMode, info.OldMode); mode != "" && mode != "100644" {
		addSep()
		spans = append(spans, t.ColorSpan("mode "+formatFileMode(mode), theme.Accent))
	}
	return spans
}

func binaryExplanationNote(info *binaryFileInfo) string {
	if info.CompareNote != "" {
		return info.CompareNote
	}
	if info.Status == diffFileStatusUnchanged {
		return "Binary file — press C to comment on this file."
	}
	return "Line diffs unavailable. Press C to comment on this file."
}

func buildBinaryDetailsSection(info *binaryFileInfo, theme t.ThemeData, innerW int) []t.Widget {
	var rows []t.Widget
	kvRow := func(label string, valueSpans []t.Span) {
		spans := make([]t.Span, 0, len(valueSpans)+1)
		spans = append(spans, t.ColorSpan(fmt.Sprintf("%-8s", label), theme.TextMuted))
		spans = append(spans, valueSpans...)
		rows = append(rows, ellipsisText{Text: t.Text{Spans: spans, Style: t.Style{Width: t.Flex(1)}}})
	}

	// Size & proportional comparison bars.
	switch {
	case info.Old.HasSize && info.New.HasSize:
		deltaLabel, delta := formatByteDelta(info.Old.Size, info.New.Size)
		deltaColor := theme.TextMuted
		if delta > 0 {
			deltaColor = theme.Success
		} else if delta < 0 {
			deltaColor = theme.Error
		}
		kvRow("Size", []t.Span{
			t.ColorSpan(formatByteSize(info.Old.Size), theme.TextMuted),
			t.ColorSpan(" → ", theme.TextDisabled),
			t.StyledSpan(formatByteSize(info.New.Size), t.SpanStyle{Foreground: theme.Text, Bold: true}),
			t.PlainSpan("  "),
			t.ColorSpan(deltaLabel, deltaColor),
		})
		if maxSize := max(info.Old.Size, info.New.Size); maxSize > 0 && innerW >= 34 {
			barW := min(22, max(10, innerW-28))
			rows = append(rows,
				binarySizeBarRow("Before", info.Old.Size, maxSize, barW, theme.Error, theme),
				binarySizeBarRow("After", info.New.Size, maxSize, barW, theme.Success, theme),
			)
		}
	case info.New.HasSize:
		val := []t.Span{t.StyledSpan(formatByteSize(info.New.Size), t.SpanStyle{Foreground: theme.Text, Bold: true})}
		if info.Status == diffFileStatusAdded && info.New.Size > 0 {
			val = append(val, t.PlainSpan("  "), t.ColorSpan("+"+formatByteSize(info.New.Size), theme.Success))
		}
		kvRow("Size", val)
	case info.Old.HasSize:
		val := []t.Span{t.ColorSpan(formatByteSize(info.Old.Size), theme.TextMuted)}
		if info.Status == diffFileStatusDeleted && info.Old.Size > 0 {
			val = append(val, t.PlainSpan("  "), t.ColorSpan("−"+formatByteSize(info.Old.Size), theme.Error))
		}
		kvRow("Size", val)
	}

	// Skipped image preview notice (e.g. > 4 MiB).
	if skipped := firstNonEmpty(info.New.PreviewSkipped, info.Old.PreviewSkipped); skipped != "" {
		kvRow("Preview", []t.Span{t.ColorSpan("Skipped ("+skipped+")", theme.TextMuted)})
	}

	// Byte-level difference summary (for non-image binaries or images without
	// decoded previews; decoded image diffs already show visual Before/After).
	if !info.hasImagePreview() {
		if info.FirstDiffOffset >= 0 {
			prefix := "First byte difference at "
			if innerW < 54 {
				prefix = "First diff at "
			}
			kvRow("Diff", []t.Span{
				t.ColorSpan(prefix, theme.TextMuted),
				t.StyledSpan(fmt.Sprintf("0x%04x", info.FirstDiffOffset), t.SpanStyle{Foreground: theme.Warning, Bold: true}),
				t.ColorSpan(fmt.Sprintf(" (byte %d)", info.FirstDiffOffset), theme.TextMuted),
			})
		} else if info.DiffCheckedBytes > 0 && (info.Status == diffFileStatusModified || info.Status == diffFileStatusRenamed) {
			kvRow("Diff", []t.Span{
				t.ColorSpan(fmt.Sprintf("First %s identical · differs later in file", formatByteSize(int64(info.DiffCheckedBytes))), theme.TextMuted),
			})
		}
	}

	// Git object IDs / SHA-256 + mode.
	var objSpans []t.Span
	switch {
	case info.Old.GitOID != "" && info.New.GitOID != "":
		objSpans = []t.Span{
			t.ColorSpan(info.Old.GitOID, theme.TextMuted),
			t.ColorSpan(" → ", theme.TextDisabled),
			t.ColorSpan(info.New.GitOID, theme.Text),
		}
	case info.New.GitOID != "":
		objSpans = []t.Span{t.ColorSpan(info.New.GitOID, theme.Text)}
	case info.Old.GitOID != "":
		objSpans = []t.Span{t.ColorSpan(info.Old.GitOID, theme.TextMuted), t.ColorSpan(" (removed)", theme.TextDisabled)}
	}

	modeSuffix := ""
	if info.OldMode != "" && info.NewMode != "" && info.OldMode != info.NewMode {
		kvRow("Mode", []t.Span{
			t.ColorSpan(info.OldMode, theme.TextMuted),
			t.ColorSpan(" → ", theme.TextDisabled),
			t.StyledSpan(formatFileMode(info.NewMode), t.SpanStyle{Foreground: theme.Warning, Bold: true}),
		})
	} else if m := firstNonEmpty(info.NewMode, info.OldMode); m != "" {
		modeSuffix = "mode " + formatFileMode(m)
	}

	if len(objSpans) > 0 {
		if modeSuffix != "" {
			objSpans = append(objSpans, t.ColorSpan(" · "+modeSuffix, theme.TextMuted))
			modeSuffix = ""
		}
		kvRow("Object", objSpans)
	} else if sha := firstNonEmpty(info.New.SHA256, info.Old.SHA256); sha != "" {
		shaSpans := []t.Span{t.ColorSpan(sha+"…", theme.Text)}
		if modeSuffix != "" {
			shaSpans = append(shaSpans, t.ColorSpan(" · "+modeSuffix, theme.TextMuted))
			modeSuffix = ""
		}
		kvRow("SHA-256", shaSpans)
	} else if modeSuffix != "" {
		kvRow("Mode", []t.Span{t.ColorSpan(strings.TrimPrefix(modeSuffix, "mode "), theme.TextMuted)})
	}

	return rows
}

func binarySizeBarRow(label string, size, maxSize int64, barW int, color t.Color, theme t.ThemeData) t.Widget {
	filled := 0
	if size > 0 && maxSize > 0 {
		filled = int((size*int64(barW) + maxSize/2) / maxSize)
		if filled == 0 {
			filled = 1
		}
		if filled > barW {
			filled = barW
		}
	}
	spans := []t.Span{
		t.ColorSpan(fmt.Sprintf("%-8s", label), theme.TextDisabled),
	}
	if filled > 0 {
		spans = append(spans, t.ColorSpan(strings.Repeat("━", filled), color))
	}
	if rest := barW - filled; rest > 0 {
		spans = append(spans, t.ColorSpan(strings.Repeat("─", rest), theme.TextDisabled))
	}
	spans = append(spans, t.ColorSpan("  "+formatByteSize(size), theme.TextMuted))
	return ellipsisText{Text: t.Text{Spans: spans, Style: t.Style{Width: t.Flex(1)}}}
}

func buildBinaryHexSection(info *binaryFileInfo, theme t.ThemeData, innerW int) []t.Widget {
	if innerW < 34 {
		return nil
	}
	side := info.primarySide()
	if len(side.Header) == 0 {
		return nil
	}

	bytesPerRow := 8
	showASCII := innerW >= 42
	if innerW >= 68 {
		bytesPerRow = 16
		showASCII = true
	}
	maxBytes := min(len(side.Header), bytesPerRow*2)

	hasDiffInShown := false
	isModified := info.Status == diffFileStatusModified || info.Status == diffFileStatusRenamed
	if isModified {
		for i := 0; i < maxBytes && i < len(info.DifferInHeader); i++ {
			if info.DifferInHeader[i] {
				hasDiffInShown = true
				break
			}
		}
	}

	headingText := "Header bytes"
	if info.Status == diffFileStatusDeleted {
		headingText = "Removed header bytes"
	}
	headingSpans := []t.Span{
		t.StyledSpan(headingText, t.SpanStyle{Foreground: theme.TextMuted, Bold: true}),
		t.ColorSpan(fmt.Sprintf(" · first %d B", maxBytes), theme.TextDisabled),
	}
	if hasDiffInShown {
		headingSpans = append(headingSpans, t.ColorSpan(" · changed highlighted", theme.Warning))
	}

	panelBg := theme.Background.Blend(theme.Surface, .48)
	byteColor := theme.TextMuted.Blend(theme.Text, .48)
	var hexRows []t.Widget

	for offset := 0; offset < maxBytes; offset += bytesPerRow {
		end := min(maxBytes, offset+bytesPerRow)
		rowSpans := []t.Span{
			t.ColorSpan(fmt.Sprintf("%04x  ", offset), theme.TextDisabled),
		}
		for i := offset; i < offset+bytesPerRow; i++ {
			if bytesPerRow == 16 && i == offset+8 {
				rowSpans = append(rowSpans, t.PlainSpan(" "))
			}
			if i >= end {
				rowSpans = append(rowSpans, t.PlainSpan("   "))
				continue
			}
			b := side.Header[i]
			changed := isModified && i < len(info.DifferInHeader) && info.DifferInHeader[i]
			style := t.SpanStyle{Foreground: byteColor}
			switch {
			case changed:
				style = t.SpanStyle{Foreground: theme.Warning, Bold: true}
			case b == 0x00:
				style = t.SpanStyle{Foreground: theme.TextDisabled}
			case b >= 0x20 && b <= 0x7e:
				style = t.SpanStyle{Foreground: theme.Secondary}
			}
			rowSpans = append(rowSpans, t.StyledSpan(fmt.Sprintf("%02x", b), style))
			if i+1 < offset+bytesPerRow {
				rowSpans = append(rowSpans, t.PlainSpan(" "))
			}
		}
		if showASCII {
			rowSpans = append(rowSpans, t.ColorSpan(" │ ", theme.TextDisabled))
			for i := offset; i < end; i++ {
				b := side.Header[i]
				changed := isModified && i < len(info.DifferInHeader) && info.DifferInHeader[i]
				if b >= 0x20 && b <= 0x7e {
					style := t.SpanStyle{Foreground: theme.Text}
					if changed {
						style = t.SpanStyle{Foreground: theme.Warning, Bold: true}
					}
					rowSpans = append(rowSpans, t.StyledSpan(string(rune(b)), style))
				} else {
					style := t.SpanStyle{Foreground: theme.TextDisabled}
					if changed {
						style = t.SpanStyle{Foreground: theme.Warning}
					}
					rowSpans = append(rowSpans, t.StyledSpan(".", style))
				}
			}
		}
		hexRows = append(hexRows, ellipsisText{Text: t.Text{Spans: rowSpans, Style: t.Style{Width: t.Flex(1)}}})
	}

	return []t.Widget{
		ellipsisText{Text: t.Text{Spans: headingSpans, Style: t.Style{Width: t.Flex(1)}}},
		t.Column{
			Style: t.Style{
				Width:           t.Flex(1),
				Height:          t.Auto,
				Padding:         t.EdgeInsetsXY(1, 0),
				BackgroundColor: panelBg,
			},
			Children: hexRows,
		},
	}
}

func (a *Aside) buildBinaryActions(ctx t.BuildContext, theme t.ThemeData, maxWidth int) t.Widget {
	focusedID := a.focusedWidgetID(ctx)
	btnBg := theme.Surface
	seenLabel := "Mark seen"
	if a.isSeen(a.active) {
		seenLabel = "Unmark seen"
	}

	actions := []shortcutButton{
		{
			Button: t.Button{
				ID:      binaryFocusPrefix + "comment",
				Label:   "Comment on file",
				Variant: t.ButtonPrimary,
				OnPress: a.beginFileComment,
			},
			Shortcut: "C",
			Key:      "C",
		},
		{
			Button: t.Button{
				ID:      binaryFocusPrefix + "seen",
				Label:   seenLabel,
				OnPress: a.markSeen,
				Style:   t.Style{ForegroundColor: theme.Text, BackgroundColor: btnBg},
			},
			Shortcut: "m",
			Key:      "m",
		},
	}

	if len(a.paths) > 1 {
		if a.hasOtherUnseenFile(a.active) {
			actions = append(actions, shortcutButton{
				Button: t.Button{
					ID:      binaryFocusPrefix + "next",
					Label:   "Next unseen",
					OnPress: a.nextUnseenFile,
					Style:   t.Style{ForegroundColor: theme.Text, BackgroundColor: btnBg},
				},
				Shortcut: "u",
				Key:      "u",
			})
		} else {
			actions = append(actions, shortcutButton{
				Button: t.Button{
					ID:      binaryFocusPrefix + "next",
					Label:   "Next file",
					OnPress: func() { a.nextFile(1) },
					Style:   t.Style{ForegroundColor: theme.Text, BackgroundColor: btnBg},
				},
				Shortcut: "n",
				Key:      "n",
			})
		}
	}

	actions = append(actions, shortcutButton{
		Button: t.Button{
			ID:      binaryFocusPrefix + "copy",
			Label:   "Copy path",
			OnPress: a.copySelectionOrPath,
			Style:   t.Style{ForegroundColor: theme.Text, BackgroundColor: btnBg},
		},
		Shortcut: "y",
		Key:      "y",
	})

	// Lay buttons out in as many rows as the card width allows.
	var rows [][]shortcutButton
	var current []shortcutButton
	used := 0
	for _, btn := range actions {
		// shortcutButton renders "[" + label + "  " + shortcut + "]".
		bw := len(btn.Label) + len(btn.Shortcut) + 4
		needed := bw
		if len(current) > 0 {
			needed += 2
		}
		if len(current) > 0 && maxWidth > 0 && used+needed > maxWidth {
			rows = append(rows, current)
			current, used = []shortcutButton{btn}, bw
			continue
		}
		current = append(current, btn)
		used += needed
	}
	rows = append(rows, current)

	editing := a.editing.Get()
	rowWidgets := make([]t.Widget, len(rows))
	for i, row := range rows {
		children := make([]t.Widget, len(row))
		for j, btn := range row {
			btn.DisableFocus = editing
			switch {
			case btn.ID == focusedID:
				btn.Variant = t.ButtonPrimary
			case btn.Variant == t.ButtonPrimary && strings.HasPrefix(focusedID, binaryFocusPrefix):
				btn.Variant = t.ButtonDefault
				btn.Style = t.Style{ForegroundColor: theme.Primary, BackgroundColor: theme.Surface}
			case btn.Variant == t.ButtonPrimary && editing:
				btn.Variant = t.ButtonDefault
				btn.Style = t.Style{ForegroundColor: theme.TextMuted, BackgroundColor: theme.Surface}
			}
			children[j] = btn
		}
		rowWidgets[i] = t.Row{Spacing: 2, Style: t.Style{Width: t.Flex(1)}, Children: children}
	}
	if len(rowWidgets) == 1 {
		return rowWidgets[0]
	}
	return t.Column{Spacing: 1, Style: t.Style{Width: t.Flex(1)}, Children: rowWidgets}
}

func (a *Aside) hasOtherUnseenFile(current string) bool {
	for _, p := range a.paths {
		if p != current && !a.isSeen(p) {
			return true
		}
	}
	return false
}

func binaryStatusColor(kind diffFileStatusKind, theme t.ThemeData) t.Color {
	switch kind {
	case diffFileStatusAdded:
		return theme.Success
	case diffFileStatusDeleted:
		return theme.Error
	case diffFileStatusRenamed:
		return theme.Info
	case diffFileStatusModified:
		return theme.Warning
	default:
		return theme.Primary
	}
}

func binaryStatusLabel(kind diffFileStatusKind) string {
	switch kind {
	case diffFileStatusAdded:
		return "Added"
	case diffFileStatusDeleted:
		return "Deleted"
	case diffFileStatusRenamed:
		return "Renamed"
	case diffFileStatusModified:
		return "Modified"
	default:
		return "Unchanged"
	}
}

func binaryStatusMarkupColor(kind diffFileStatusKind) string {
	switch kind {
	case diffFileStatusAdded:
		return "$Success"
	case diffFileStatusDeleted:
		return "$Error"
	case diffFileStatusRenamed:
		return "$Info"
	case diffFileStatusModified:
		return "$Warning"
	default:
		return "$TextMuted"
	}
}

func binaryCategoryAccent(cat binaryCategory, theme t.ThemeData) t.Color {
	switch cat {
	case binaryCatImage:
		return theme.Secondary
	case binaryCatAudio:
		return theme.Accent
	case binaryCatVideo:
		return theme.Primary
	case binaryCatFont:
		return theme.Accent
	case binaryCatArchive:
		return theme.Warning
	case binaryCatDocument:
		return theme.Error
	case binaryCatExecutable:
		return theme.Primary
	case binaryCatDatabase:
		return theme.Info
	default:
		return theme.Primary
	}
}

// buildBinaryEmblemGrid produces a crisp 10×8 pixel (10 cols × 4 rows) category
// artwork rendered dynamically from the active Terma theme.
func buildBinaryEmblemGrid(info *binaryFileInfo, theme t.ThemeData) *pixelGrid {
	const w, h = 10, 8
	accent := binaryCategoryAccent(info.Category, theme)

	var c1, c2, c3 t.Color
	var pattern []string

	switch info.Category {
	case binaryCatImage:
		c1 = theme.Primary
		c2 = theme.Secondary
		c3 = theme.Warning
		pattern = []string{
			".bbbbbbbb.",
			"bb33bbbbbb",
			"bb33bbbbbb",
			"bbbbb22bbb",
			"bbbb2222bb",
			"bb1112222b",
			"b11111122b",
			".11111111.",
		}
	case binaryCatAudio:
		c1 = theme.Primary
		c2 = theme.Secondary
		c3 = theme.Accent
		pattern = []string{
			".bbbbbbbb.",
			"bbbb1bbbbb",
			"bb2b1bb3bb",
			"bb2b12b3bb",
			"b12b12b31b",
			"b12b12b31b",
			"bb2b1bb3bb",
			".bbbbbbbb.",
		}
	case binaryCatVideo:
		c1 = theme.Primary
		c2 = theme.Secondary
		c3 = theme.TextMuted
		pattern = []string{
			".b3b3b3b3.",
			"bbbbbbbbbb",
			"bbb11bbbbb",
			"bbb1111bbb",
			"bbb11111bb",
			"bbb1111bbb",
			"bbb11bbbbb",
			".b3b3b3b3.",
		}
	case binaryCatFont:
		c1 = theme.Text
		c2 = theme.Accent
		c3 = theme.Primary
		pattern = []string{
			".bbbbbbbb.",
			"bbbb11bbbb",
			"bbb1bb1bbb",
			"bb1bbbb1bb",
			"bb111111bb",
			"bb1bbbb1bb",
			"b22222222b",
			".bbbbbbbb.",
		}
	case binaryCatArchive:
		c1 = theme.Warning
		c2 = theme.Primary
		c3 = theme.Text
		pattern = []string{
			".bbbbbbbb.",
			"bbbb1bbbbb",
			"bbbbb1bbbb",
			"bbbb1bbbbb",
			"bbbbb1bbbb",
			"bbb2222bbb",
			"bbb2332bbb",
			".bbbbbbbb.",
		}
	case binaryCatDocument:
		c1 = theme.Error
		c2 = theme.TextMuted
		c3 = theme.Surface3.Blend(theme.Text, .28)
		pattern = []string{
			"..bbbbb...",
			".bbbbbb3..",
			".b1111b33.",
			".b1111bbb.",
			".bbbbbbbb.",
			".b22222bb.",
			".b222bbbb.",
			"..bbbbbb..",
		}
	case binaryCatExecutable:
		c1 = theme.Primary
		c2 = theme.Secondary
		c3 = theme.Accent
		pattern = []string{
			"...2..2...",
			".bbbbbbbb.",
			"2b111111b2",
			".b13bb11b.",
			".b11bb11b.",
			"2b111111b2",
			".bbbbbbbb.",
			"...2..2...",
		}
	case binaryCatDatabase:
		c1 = theme.Info
		c2 = theme.Secondary
		c3 = theme.Info.Blend(theme.Text, .32)
		pattern = []string{
			"..111111..",
			".11333311.",
			".bbbbbbbb.",
			".22222222.",
			".bbbbbbbb.",
			".11111111.",
			".bbbbbbbb.",
			"..222222..",
		}
	default:
		c1 = theme.Primary
		c2 = theme.Secondary
		c3 = theme.Accent
		pattern = genericBinaryMosaic(info)
	}

	grid := &pixelGrid{Width: w, Height: h, Pixels: make([]pixelRGBA, w*h)}
	baseTop := theme.Surface2.Blend(accent, .12)
	baseBot := theme.Surface3.Blend(accent, .22)
	if theme.IsLight {
		baseTop = theme.Surface2.Blend(accent, .08)
		baseBot = theme.Surface3.Blend(accent, .16)
	}

	for y := 0; y < h; y++ {
		tFrac := float64(y) / float64(h-1)
		bgRow := baseTop.Blend(baseBot, tFrac)
		row := pattern[y]
		for x := 0; x < w; x++ {
			ch := byte('.')
			if x < len(row) {
				ch = row[x]
			}
			var col t.Color
			switch ch {
			case '.':
				continue // transparent -> blends into card Surface
			case 'b':
				col = bgRow
			case '1':
				col = c1
			case '2':
				col = c2
			case '3':
				col = c3
			default:
				continue
			}
			r, g, b := col.RGB()
			grid.Pixels[y*w+x] = pixelRGBA{R: r, G: g, B: b, A: 255}
		}
	}
	return grid
}

// genericBinaryMosaic builds a deterministic, horizontally symmetric 10×8
// geometric byte-fingerprint tile seeded from the file's path and hash.
func genericBinaryMosaic(info *binaryFileInfo) []string {
	hasher := fnv.New64a()
	_, _ = hasher.Write([]byte(info.Path))
	_, _ = hasher.Write([]byte{0})
	_, _ = hasher.Write([]byte(info.New.GitOID))
	_, _ = hasher.Write([]byte{0})
	_, _ = hasher.Write([]byte(info.Old.GitOID))
	if len(info.New.Header) > 0 {
		_, _ = hasher.Write(info.New.Header[:min(16, len(info.New.Header))])
	} else if len(info.Old.Header) > 0 {
		_, _ = hasher.Write(info.Old.Header[:min(16, len(info.Old.Header))])
	}
	seed := hasher.Sum64()

	// 4×3 grid of 2×2 cells inside the 10×8 rounded tile, mirrored left-to-right.
	var cells [3][2]byte
	lit := 0
	palette := [3]byte{'1', '2', '3'}
	for r := 0; r < 3; r++ {
		for c := 0; c < 2; c++ {
			bits := (seed >> uint((r*2+c)*5)) & 0x1f
			if bits%3 != 0 {
				cells[r][c] = palette[(bits/3)%3]
				lit++
			} else {
				cells[r][c] = 'b'
			}
		}
	}
	if lit < 3 {
		cells[0][0] = '1'
		cells[1][1] = '2'
		cells[2][0] = '3'
	}

	rows := make([]string, 8)
	rows[0] = ".bbbbbbbb."
	rows[7] = ".bbbbbbbb."
	for r := 0; r < 3; r++ {
		left0, left1 := cells[r][0], cells[r][1]
		line := string([]byte{'b', left0, left0, left1, left1, left1, left1, left0, left0, 'b'})
		rows[1+r*2] = line
		rows[2+r*2] = line
	}
	return rows
}
