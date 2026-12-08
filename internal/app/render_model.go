package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/charmbracelet/x/ansi"
)

// RenderedLineKind is the visual category of a rendered line.
type RenderedLineKind int

const (
	RenderedLineFileHeader RenderedLineKind = iota
	RenderedLineHunkHeader
	RenderedLineContext
	RenderedLineAdd
	RenderedLineRemove
	RenderedLineMeta
)

// TokenRole is a semantic token role used to map to theme styles.
type TokenRole int

const (
	TokenRoleOldLineNumber TokenRole = iota
	TokenRoleNewLineNumber
	TokenRoleLineNumberAdd
	TokenRoleLineNumberRemove
	TokenRoleDiffPrefixAdd
	TokenRoleDiffPrefixRemove
	TokenRoleDiffPrefixContext
	TokenRoleDiffFileHeader
	TokenRoleDiffHunkHeader
	TokenRoleDiffMeta
	TokenRoleDiffHatch
	TokenRoleSyntaxPlain
	TokenRoleSyntaxKeyword
	TokenRoleSyntaxType
	TokenRoleSyntaxFunction
	TokenRoleSyntaxIdentifier
	TokenRoleSyntaxConstant
	TokenRoleSyntaxBuiltin
	TokenRoleSyntaxPreprocessor
	TokenRoleSyntaxAttribute
	TokenRoleSyntaxParameter
	TokenRoleSyntaxString
	TokenRoleSyntaxNumber
	TokenRoleSyntaxRegex
	TokenRoleSyntaxStringEscape
	TokenRoleSyntaxTag
	TokenRoleSyntaxComment
	TokenRoleSyntaxOperator
	TokenRoleSyntaxPunctuation
)

const diffTabWidth = 4

// IntralineMarkKind identifies per-grapheme change highlighting within +/- lines.
type IntralineMarkKind int

const (
	IntralineMarkNone IntralineMarkKind = iota
	IntralineMarkAdd
	IntralineMarkRemove
)

// RenderedSegment is a tokenized text fragment with semantic styling.
type RenderedSegment struct {
	Text      string
	Role      TokenRole
	Intraline IntralineMarkKind
}

// RenderedDiffLine is a single display line in the custom diff viewer.
type RenderedDiffLine struct {
	Kind         RenderedLineKind
	OldLine      int
	NewLine      int
	Prefix       string
	Segments     []RenderedSegment
	ContentWidth int
	// Gap is 1 + the index of the hidden unchanged run a hunk header expands.
	Gap int
}

// RenderedFile is the display model for one file diff.
type RenderedFile struct {
	Title           string
	Lines           []RenderedDiffLine
	OldNumWidth     int
	NewNumWidth     int
	MaxContentWidth int
}

// RenderedSideCell is one side of a side-by-side row.
type RenderedSideCell struct {
	Kind         RenderedLineKind
	LineNumber   int
	Prefix       string
	Segments     []RenderedSegment
	ContentWidth int
}

// SideBySideRenderedRow is a row in side-by-side mode.
// Shared rows span both panes (for hunk headers and meta lines).
type SideBySideRenderedRow struct {
	Shared *RenderedDiffLine
	Left   *RenderedSideCell
	Right  *RenderedSideCell
}

// SideBySideRenderedFile is the display model for one file in side-by-side mode.
type SideBySideRenderedFile struct {
	Title                string
	Rows                 []SideBySideRenderedRow
	LeftNumWidth         int
	RightNumWidth        int
	LeftMaxContentWidth  int
	RightMaxContentWidth int
}

func buildRenderedPair(file *DiffFile, intralineEnabled bool) (*RenderedFile, *SideBySideRenderedFile) {
	if file == nil {
		return nil, nil
	}
	lexer := chooseLexer(file)
	totalLines := len(file.Headers)
	for i := range file.Hunks {
		totalLines += len(file.Hunks[i].Lines) + 1
	}
	lines := make([]RenderedDiffLine, 0, totalLines)
	rows := make([]SideBySideRenderedRow, 0, totalLines)

	for _, hunk := range file.Hunks {
		header := newRenderedLine(
			RenderedLineHunkHeader,
			0,
			0,
			" ",
			[]RenderedSegment{{Text: hunk.Header, Role: TokenRoleDiffHunkHeader}},
		)
		header.Gap = hunk.Gap
		lines = append(lines, header)
		headerCopy := header
		rows = append(rows, SideBySideRenderedRow{Shared: &headerCopy})

		blocks := buildHunkRenderBlocks(hunk, lexer, intralineEnabled)
		for _, block := range blocks {
			if block.Shared != nil {
				lines = append(lines, *block.Shared)
				if block.Shared.Kind == RenderedLineContext {
					rows = append(rows, SideBySideRenderedRow{
						Left:  leftCellFromRenderedLine(*block.Shared),
						Right: rightCellFromRenderedLine(*block.Shared),
					})
				} else {
					copyLine := *block.Shared
					rows = append(rows, SideBySideRenderedRow{Shared: &copyLine})
				}
				continue
			}

			lines = append(lines, block.Removes...)
			lines = append(lines, block.Adds...)

			if len(block.Removes) > 0 {
				rowCount := max(len(block.Removes), len(block.Adds))
				for pairIdx := 0; pairIdx < rowCount; pairIdx++ {
					row := SideBySideRenderedRow{}
					if pairIdx < len(block.Removes) {
						row.Left = leftCellFromRenderedLine(block.Removes[pairIdx])
					}
					if pairIdx < len(block.Adds) {
						row.Right = rightCellFromRenderedLine(block.Adds[pairIdx])
					}
					rows = append(rows, row)
				}
				continue
			}

			for _, addLine := range block.Adds {
				rows = append(rows, SideBySideRenderedRow{Right: rightCellFromRenderedLine(addLine)})
			}
		}
	}

	if len(lines) == 0 {
		message := "No displayable content"
		if file.IsBinary {
			message = "Binary file changed"
		}
		meta := newRenderedLine(
			RenderedLineMeta,
			0,
			0,
			" ",
			[]RenderedSegment{{Text: message, Role: TokenRoleDiffMeta}},
		)
		lines = append(lines, meta)
		metaCopy := meta
		rows = append(rows, SideBySideRenderedRow{Shared: &metaCopy})
	}

	oldWidth, newWidth := lineNumberWidths(lines)
	maxContent := 0
	for i := range lines {
		if lines[i].ContentWidth > maxContent {
			maxContent = lines[i].ContentWidth
		}
	}
	unified := &RenderedFile{
		Title:           file.DisplayPath,
		Lines:           lines,
		OldNumWidth:     oldWidth,
		NewNumWidth:     newWidth,
		MaxContentWidth: maxContent,
	}

	leftNumWidth, rightNumWidth, leftMax, rightMax := sideBySideMetrics(rows)
	split := &SideBySideRenderedFile{
		Title:                file.DisplayPath,
		Rows:                 rows,
		LeftNumWidth:         leftNumWidth,
		RightNumWidth:        rightNumWidth,
		LeftMaxContentWidth:  leftMax,
		RightMaxContentWidth: rightMax,
	}
	return unified, split
}

func buildRenderedFile(file *DiffFile) *RenderedFile {
	return buildRenderedFileWithIntraline(file, true)
}

func buildRenderedFileWithIntraline(file *DiffFile, intralineEnabled bool) *RenderedFile {
	if file == nil {
		return nil
	}

	lexer := chooseLexer(file)
	lines := buildRenderLines(file, lexer, intralineEnabled)
	if len(lines) == 0 {
		lines = []RenderedDiffLine{
			newRenderedLine(RenderedLineMeta, 0, 0, " ", []RenderedSegment{{Text: "No changes to render", Role: TokenRoleDiffMeta}}),
		}
	}

	oldWidth, newWidth := lineNumberWidths(lines)
	maxContent := 0
	for i := range lines {
		if lines[i].ContentWidth > maxContent {
			maxContent = lines[i].ContentWidth
		}
	}

	return &RenderedFile{
		Title:           file.DisplayPath,
		Lines:           lines,
		OldNumWidth:     oldWidth,
		NewNumWidth:     newWidth,
		MaxContentWidth: maxContent,
	}
}

func buildMetaRenderedFile(title string, body []string) *RenderedFile {
	lines := make([]RenderedDiffLine, 0, len(body))
	for _, line := range body {
		lines = append(lines, newRenderedLine(RenderedLineMeta, 0, 0, " ", []RenderedSegment{{Text: line, Role: TokenRoleDiffMeta}}))
	}
	if len(lines) == 0 {
		lines = append(lines, newRenderedLine(RenderedLineMeta, 0, 0, " ", []RenderedSegment{{Text: "", Role: TokenRoleDiffMeta}}))
	}

	maxContent := 0
	for _, line := range lines {
		if line.ContentWidth > maxContent {
			maxContent = line.ContentWidth
		}
	}

	return &RenderedFile{
		Title:           title,
		Lines:           lines,
		OldNumWidth:     1,
		NewNumWidth:     1,
		MaxContentWidth: maxContent,
	}
}

func buildSideBySideRenderedFile(file *DiffFile) *SideBySideRenderedFile {
	return buildSideBySideRenderedFileWithIntraline(file, true)
}

func buildSideBySideRenderedFileWithIntraline(file *DiffFile, intralineEnabled bool) *SideBySideRenderedFile {
	if file == nil {
		return nil
	}

	lexer := chooseLexer(file)
	rows := buildSideBySideRows(file, lexer, intralineEnabled)
	if len(rows) == 0 {
		message := "No displayable content"
		if file.IsBinary {
			message = "Binary file changed"
		}
		line := newRenderedLine(
			RenderedLineMeta,
			0,
			0,
			" ",
			[]RenderedSegment{{Text: message, Role: TokenRoleDiffMeta}},
		)
		rows = append(rows, SideBySideRenderedRow{Shared: &line})
	}

	leftNumWidth, rightNumWidth, leftMax, rightMax := sideBySideMetrics(rows)
	return &SideBySideRenderedFile{
		Title:                file.DisplayPath,
		Rows:                 rows,
		LeftNumWidth:         leftNumWidth,
		RightNumWidth:        rightNumWidth,
		LeftMaxContentWidth:  leftMax,
		RightMaxContentWidth: rightMax,
	}
}

func buildSideBySideFromRendered(rendered *RenderedFile) *SideBySideRenderedFile {
	if rendered == nil {
		return nil
	}

	rows := make([]SideBySideRenderedRow, 0, len(rendered.Lines))
	leftMax := 1
	rightMax := 1
	for _, line := range rendered.Lines {
		copyLine := line
		rows = append(rows, SideBySideRenderedRow{Shared: &copyLine})
		if line.ContentWidth > leftMax {
			leftMax = line.ContentWidth
		}
		if line.ContentWidth > rightMax {
			rightMax = line.ContentWidth
		}
	}

	leftNumWidth := rendered.OldNumWidth
	if leftNumWidth <= 0 {
		leftNumWidth = 1
	}
	rightNumWidth := rendered.NewNumWidth
	if rightNumWidth <= 0 {
		rightNumWidth = 1
	}

	return &SideBySideRenderedFile{
		Title:                rendered.Title,
		Rows:                 rows,
		LeftNumWidth:         leftNumWidth,
		RightNumWidth:        rightNumWidth,
		LeftMaxContentWidth:  leftMax,
		RightMaxContentWidth: rightMax,
	}
}

func buildRenderLines(file *DiffFile, lexer chroma.Lexer, intralineEnabled bool) []RenderedDiffLine {
	lines := make([]RenderedDiffLine, 0, len(file.Headers)+len(file.Hunks)*8)
	for _, hunk := range file.Hunks {
		header := newRenderedLine(
			RenderedLineHunkHeader,
			0,
			0,
			" ",
			[]RenderedSegment{{Text: hunk.Header, Role: TokenRoleDiffHunkHeader}},
		)
		header.Gap = hunk.Gap
		lines = append(lines, header)
		blocks := buildHunkRenderBlocks(hunk, lexer, intralineEnabled)
		for _, block := range blocks {
			if block.Shared != nil {
				lines = append(lines, *block.Shared)
				continue
			}
			lines = append(lines, block.Removes...)
			lines = append(lines, block.Adds...)
		}
	}

	if len(lines) == 0 {
		message := "No displayable content"
		if file.IsBinary {
			message = "Binary file changed"
		}
		lines = append(lines, newRenderedLine(
			RenderedLineMeta,
			0,
			0,
			" ",
			[]RenderedSegment{{Text: message, Role: TokenRoleDiffMeta}},
		))
	}
	return lines
}

func buildSideBySideRows(file *DiffFile, lexer chroma.Lexer, intralineEnabled bool) []SideBySideRenderedRow {
	rows := make([]SideBySideRenderedRow, 0, len(file.Headers)+len(file.Hunks)*8)
	for _, hunk := range file.Hunks {
		header := newRenderedLine(
			RenderedLineHunkHeader,
			0,
			0,
			" ",
			[]RenderedSegment{{Text: hunk.Header, Role: TokenRoleDiffHunkHeader}},
		)
		header.Gap = hunk.Gap
		rows = append(rows, SideBySideRenderedRow{Shared: &header})
		blocks := buildHunkRenderBlocks(hunk, lexer, intralineEnabled)
		for _, block := range blocks {
			if block.Shared != nil {
				if block.Shared.Kind == RenderedLineContext {
					rows = append(rows, SideBySideRenderedRow{
						Left:  leftCellFromRenderedLine(*block.Shared),
						Right: rightCellFromRenderedLine(*block.Shared),
					})
					continue
				}
				copyLine := *block.Shared
				rows = append(rows, SideBySideRenderedRow{Shared: &copyLine})
				continue
			}

			if len(block.Removes) > 0 {
				rowCount := max(len(block.Removes), len(block.Adds))
				for pairIdx := 0; pairIdx < rowCount; pairIdx++ {
					row := SideBySideRenderedRow{}
					if pairIdx < len(block.Removes) {
						row.Left = leftCellFromRenderedLine(block.Removes[pairIdx])
					}
					if pairIdx < len(block.Adds) {
						row.Right = rightCellFromRenderedLine(block.Adds[pairIdx])
					}
					rows = append(rows, row)
				}
				continue
			}

			for _, addLine := range block.Adds {
				rows = append(rows, SideBySideRenderedRow{Right: rightCellFromRenderedLine(addLine)})
			}
		}
	}
	return rows
}

type hunkRenderedBlock struct {
	Shared  *RenderedDiffLine
	Removes []RenderedDiffLine
	Adds    []RenderedDiffLine
}

func lexMultiLines(lexer chroma.Lexer, contents []string) [][]RenderedSegment {
	out := make([][]RenderedSegment, len(contents))
	if len(contents) == 0 {
		return out
	}
	if lexer == nil {
		for i, c := range contents {
			if c != "" {
				out[i] = []RenderedSegment{{Text: c, Role: TokenRoleSyntaxPlain}}
			} else {
				out[i] = []RenderedSegment{}
			}
		}
		return out
	}
	var joined strings.Builder
	totalLen := len(contents)
	for _, c := range contents {
		totalLen += len(c)
	}
	joined.Grow(totalLen)
	for i, c := range contents {
		if i > 0 {
			joined.WriteByte('\n')
		}
		joined.WriteString(c)
	}
	iterator, err := lexer.Tokenise(nil, joined.String())
	if err != nil {
		for i, c := range contents {
			if c != "" {
				out[i] = []RenderedSegment{{Text: c, Role: TokenRoleSyntaxPlain}}
			} else {
				out[i] = []RenderedSegment{}
			}
		}
		return out
	}
	lineIdx := 0
	appendSeg := func(idx int, text string, role TokenRole) {
		if idx >= len(out) || text == "" {
			return
		}
		segs := out[idx]
		if len(segs) > 0 && segs[len(segs)-1].Role == role {
			segs[len(segs)-1].Text += text
			out[idx] = segs
			return
		}
		out[idx] = append(segs, RenderedSegment{Text: text, Role: role})
	}
	for token := iterator(); token != chroma.EOF; token = iterator() {
		val := token.Value
		if val == "" {
			continue
		}
		role := tokenRoleFromChroma(token.Type)
		for len(val) > 0 && lineIdx < len(out) {
			nl := strings.IndexByte(val, '\n')
			if nl < 0 {
				part := strings.TrimRight(val, "\r")
				appendSeg(lineIdx, part, role)
				break
			}
			part := strings.TrimRight(val[:nl], "\r")
			appendSeg(lineIdx, part, role)
			lineIdx++
			val = val[nl+1:]
		}
	}
	for i, c := range contents {
		if len(out[i]) == 0 {
			if c != "" {
				out[i] = []RenderedSegment{{Text: c, Role: TokenRoleSyntaxPlain}}
			} else {
				out[i] = []RenderedSegment{}
			}
		}
	}
	return out
}

func lexHunkLines(hunk DiffHunk, lexer chroma.Lexer) [][]RenderedSegment {
	n := len(hunk.Lines)
	perLine := make([][]RenderedSegment, n)
	if n == 0 {
		return perLine
	}
	if lexer == nil {
		for i, line := range hunk.Lines {
			if line.Kind == DiffLineContext || line.Kind == DiffLineAdd || line.Kind == DiffLineRemove {
				if line.Content != "" {
					perLine[i] = []RenderedSegment{{Text: line.Content, Role: TokenRoleSyntaxPlain}}
				} else {
					perLine[i] = []RenderedSegment{}
				}
			}
		}
		return perLine
	}

	var oldIndices, newIndices []int
	var oldContents, newContents []string
	hasRemove, hasAdd := false, false
	for i, line := range hunk.Lines {
		switch line.Kind {
		case DiffLineContext:
			oldIndices = append(oldIndices, i)
			oldContents = append(oldContents, line.Content)
			newIndices = append(newIndices, i)
			newContents = append(newContents, line.Content)
		case DiffLineRemove:
			hasRemove = true
			oldIndices = append(oldIndices, i)
			oldContents = append(oldContents, line.Content)
		case DiffLineAdd:
			hasAdd = true
			newIndices = append(newIndices, i)
			newContents = append(newContents, line.Content)
		}
	}

	// Single Tokenise call when the hunk only touches one side or is pure context.
	if !hasAdd && len(oldContents) > 0 {
		lexed := lexMultiLines(lexer, oldContents)
		for k, idx := range oldIndices {
			perLine[idx] = lexed[k]
		}
		return perLine
	}
	if !hasRemove && len(newContents) > 0 {
		lexed := lexMultiLines(lexer, newContents)
		for k, idx := range newIndices {
			perLine[idx] = lexed[k]
		}
		return perLine
	}

	if len(oldContents) > 0 {
		lexedOld := lexMultiLines(lexer, oldContents)
		for k, idx := range oldIndices {
			perLine[idx] = lexedOld[k]
		}
	}
	if len(newContents) > 0 {
		lexedNew := lexMultiLines(lexer, newContents)
		for k, idx := range newIndices {
			if hunk.Lines[idx].Kind == DiffLineAdd {
				perLine[idx] = lexedNew[k]
			}
		}
	}
	return perLine
}

func renderedLineFromLexedDiffLine(line DiffLine, segs []RenderedSegment) RenderedDiffLine {
	switch line.Kind {
	case DiffLineContext:
		return newRenderedLine(RenderedLineContext, line.OldLine, line.NewLine, " ", segs)
	case DiffLineAdd:
		return newRenderedLine(RenderedLineAdd, 0, line.NewLine, "+", segs)
	case DiffLineRemove:
		return newRenderedLine(RenderedLineRemove, line.OldLine, 0, "-", segs)
	default:
		return newRenderedLine(RenderedLineMeta, 0, 0, " ", []RenderedSegment{{Text: line.Content, Role: TokenRoleDiffMeta}})
	}
}

func buildHunkRenderBlocks(hunk DiffHunk, lexer chroma.Lexer, intralineEnabled bool) []hunkRenderedBlock {
	lexed := lexHunkLines(hunk, lexer)
	blocks := make([]hunkRenderedBlock, 0, len(hunk.Lines))
	for idx := 0; idx < len(hunk.Lines); {
		line := hunk.Lines[idx]
		switch line.Kind {
		case DiffLineContext:
			rendered := renderedLineFromLexedDiffLine(line, lexed[idx])
			blocks = append(blocks, hunkRenderedBlock{Shared: &rendered})
			idx++
		case DiffLineRemove:
			removes := make([]RenderedDiffLine, 0, 4)
			for idx < len(hunk.Lines) && hunk.Lines[idx].Kind == DiffLineRemove {
				removes = append(removes, renderedLineFromLexedDiffLine(hunk.Lines[idx], lexed[idx]))
				idx++
			}

			adds := make([]RenderedDiffLine, 0, 4)
			for idx < len(hunk.Lines) && hunk.Lines[idx].Kind == DiffLineAdd {
				adds = append(adds, renderedLineFromLexedDiffLine(hunk.Lines[idx], lexed[idx]))
				idx++
			}

			if intralineEnabled {
				markIntralinePairedLines(removes, adds)
			}
			blocks = append(blocks, hunkRenderedBlock{
				Removes: removes,
				Adds:    adds,
			})
		case DiffLineAdd:
			adds := make([]RenderedDiffLine, 0, 4)
			for idx < len(hunk.Lines) && hunk.Lines[idx].Kind == DiffLineAdd {
				adds = append(adds, renderedLineFromLexedDiffLine(hunk.Lines[idx], lexed[idx]))
				idx++
			}
			blocks = append(blocks, hunkRenderedBlock{Adds: adds})
		default:
			rendered := renderedLineFromLexedDiffLine(line, nil)
			blocks = append(blocks, hunkRenderedBlock{Shared: &rendered})
			idx++
		}
	}
	return blocks
}

func markIntralinePairedLines(removes []RenderedDiffLine, adds []RenderedDiffLine) {
	if len(removes) == 0 || len(adds) == 0 {
		return
	}

	pairCount := min(len(removes), len(adds))
	for idx := 0; idx < pairCount; idx++ {
		removeMask, addMask, ok := intralinePairMasks(removes[idx], adds[idx])
		if !ok {
			break
		}
		removes[idx] = markLineIntraline(removes[idx], removeMask, IntralineMarkRemove)
		adds[idx] = markLineIntraline(adds[idx], addMask, IntralineMarkAdd)
	}
}

const (
	intralineSuppressChangedRatio    = 0.70
	intralineMinSharedWordSimilarity = 0.30
	intralineMinPerSideWordCoverage  = 0.35
)

func intralinePairMasks(removeLine RenderedDiffLine, addLine RenderedDiffLine) (removeMask []bool, addMask []bool, ok bool) {
	removeText := renderedLineText(removeLine)
	addText := renderedLineText(addLine)
	removeGraphemes := splitGraphemes(removeText)
	addGraphemes := splitGraphemes(addText)
	removeGraphemeCount := len(removeGraphemes)
	addGraphemeCount := len(addGraphemes)
	// Empty vs non-empty is a hard divergence signal for run-wise pairing.
	if (removeGraphemeCount == 0) != (addGraphemeCount == 0) {
		return nil, nil, false
	}
	removeMask, addMask, ok = intralineChangeMasksFromGraphemes(removeText, addText, removeGraphemes, addGraphemes)
	if !ok {
		return nil, nil, false
	}
	if shouldSuppressIntralineMasks(removeMask, addMask) ||
		shouldSuppressForWeakSharedWordSimilarity(removeGraphemes, addGraphemes, removeMask, addMask) {
		return nil, nil, false
	}
	return removeMask, addMask, true
}

func shouldSuppressIntralineMasks(oldMask []bool, newMask []bool) bool {
	oldChanged, oldTotal := maskStats(oldMask)
	newChanged, newTotal := maskStats(newMask)
	if oldTotal == 0 || newTotal == 0 {
		return false
	}
	oldRatio := float64(oldChanged) / float64(oldTotal)
	newRatio := float64(newChanged) / float64(newTotal)
	return oldRatio >= intralineSuppressChangedRatio && newRatio >= intralineSuppressChangedRatio
}

func shouldSuppressForWeakSharedWordSimilarity(oldGraphemes []string, newGraphemes []string, oldMask []bool, newMask []bool) bool {
	oldSharedWords, oldTotalWords := unchangedWordGraphemeStats(oldGraphemes, oldMask)
	newSharedWords, newTotalWords := unchangedWordGraphemeStats(newGraphemes, newMask)
	if oldTotalWords == 0 || newTotalWords == 0 {
		return false
	}
	oldCoverage := float64(oldSharedWords) / float64(oldTotalWords)
	newCoverage := float64(newSharedWords) / float64(newTotalWords)
	if oldCoverage < intralineMinPerSideWordCoverage || newCoverage < intralineMinPerSideWordCoverage {
		return true
	}
	sharedWords := min(oldSharedWords, newSharedWords)
	similarity := (2 * float64(sharedWords)) / float64(oldTotalWords+newTotalWords)
	return similarity < intralineMinSharedWordSimilarity
}

func unchangedWordGraphemeStats(graphemes []string, mask []bool) (unchanged int, total int) {
	for idx, grapheme := range graphemes {
		if classifyIntralineChunkKind(grapheme) != intralineChunkWord {
			continue
		}
		total++
		if idx < len(mask) && !mask[idx] {
			unchanged++
		}
	}
	return unchanged, total
}

func maskStats(mask []bool) (changed int, total int) {
	total = len(mask)
	for _, value := range mask {
		if value {
			changed++
		}
	}
	return changed, total
}

func markLineIntraline(line RenderedDiffLine, mask []bool, mark IntralineMarkKind) RenderedDiffLine {
	if mark == IntralineMarkNone || len(mask) == 0 || len(line.Segments) == 0 {
		return line
	}
	line.Segments = markSegmentsForIntraline(line.Segments, mask, mark)
	return line
}

func markSegmentsForIntraline(segments []RenderedSegment, mask []bool, mark IntralineMarkKind) []RenderedSegment {
	if len(segments) == 0 {
		return segments
	}
	marked := make([]RenderedSegment, 0, len(segments)+4)
	graphemeIdx := 0
	var curRole TokenRole
	var curMark IntralineMarkKind
	var buf strings.Builder
	hasCur := false

	flush := func() {
		if !hasCur || buf.Len() == 0 {
			return
		}
		marked = append(marked, RenderedSegment{
			Text:      buf.String(),
			Role:      curRole,
			Intraline: curMark,
		})
		buf.Reset()
	}

	for _, segment := range segments {
		if segment.Text == "" {
			continue
		}
		if isASCIIString(segment.Text) {
			text := segment.Text
			i := 0
			for i < len(text) {
				intraline := IntralineMarkNone
				if graphemeIdx < len(mask) && mask[graphemeIdx] {
					intraline = mark
				}
				start := i
				for i < len(text) {
					m := IntralineMarkNone
					if graphemeIdx < len(mask) && mask[graphemeIdx] {
						m = mark
					}
					if m != intraline {
						break
					}
					i++
					graphemeIdx++
				}
				if hasCur && curRole == segment.Role && curMark == intraline {
					buf.WriteString(text[start:i])
				} else {
					flush()
					curRole = segment.Role
					curMark = intraline
					hasCur = true
					buf.WriteString(text[start:i])
				}
			}
			continue
		}
		remaining := segment.Text
		for len(remaining) > 0 {
			grapheme, _ := ansi.FirstGraphemeCluster(remaining, ansi.GraphemeWidth)
			if grapheme == "" {
				break
			}

			intraline := IntralineMarkNone
			if graphemeIdx < len(mask) && mask[graphemeIdx] {
				intraline = mark
			}
			if hasCur && curRole == segment.Role && curMark == intraline {
				buf.WriteString(grapheme)
			} else {
				flush()
				curRole = segment.Role
				curMark = intraline
				hasCur = true
				buf.WriteString(grapheme)
			}
			graphemeIdx++
			remaining = remaining[len(grapheme):]
		}
	}
	flush()
	return marked
}

func appendSegmentWithMark(segments *[]RenderedSegment, role TokenRole, intraline IntralineMarkKind, text string) {
	if text == "" {
		return
	}
	existing := *segments
	if len(existing) > 0 && existing[len(existing)-1].Role == role && existing[len(existing)-1].Intraline == intraline {
		existing[len(existing)-1].Text += text
		*segments = existing
		return
	}
	*segments = append(existing, RenderedSegment{
		Text:      text,
		Role:      role,
		Intraline: intraline,
	})
}

func renderedLineFromDiffLine(line DiffLine, lexer chroma.Lexer) RenderedDiffLine {
	switch line.Kind {
	case DiffLineContext:
		return newRenderedLine(
			RenderedLineContext,
			line.OldLine,
			line.NewLine,
			" ",
			lineSegmentsForCode(line.Content, lexer),
		)
	case DiffLineAdd:
		return newRenderedLine(
			RenderedLineAdd,
			0,
			line.NewLine,
			"+",
			lineSegmentsForCode(line.Content, lexer),
		)
	case DiffLineRemove:
		return newRenderedLine(
			RenderedLineRemove,
			line.OldLine,
			0,
			"-",
			lineSegmentsForCode(line.Content, lexer),
		)
	default:
		return newRenderedLine(
			RenderedLineMeta,
			0,
			0,
			" ",
			[]RenderedSegment{{Text: line.Content, Role: TokenRoleDiffMeta}},
		)
	}
}

func leftCellFromRenderedLine(line RenderedDiffLine) *RenderedSideCell {
	return &RenderedSideCell{
		Kind:         line.Kind,
		LineNumber:   line.OldLine,
		Prefix:       line.Prefix,
		Segments:     line.Segments,
		ContentWidth: line.ContentWidth,
	}
}

func rightCellFromRenderedLine(line RenderedDiffLine) *RenderedSideCell {
	return &RenderedSideCell{
		Kind:         line.Kind,
		LineNumber:   line.NewLine,
		Prefix:       line.Prefix,
		Segments:     line.Segments,
		ContentWidth: line.ContentWidth,
	}
}

func sideBySideMetrics(rows []SideBySideRenderedRow) (leftNumWidth int, rightNumWidth int, leftMax int, rightMax int) {
	maxLeftLine := 1
	maxRightLine := 1
	leftMax = 1
	rightMax = 1
	for _, row := range rows {
		if row.Left != nil {
			if row.Left.LineNumber > maxLeftLine {
				maxLeftLine = row.Left.LineNumber
			}
			if row.Left.ContentWidth > leftMax {
				leftMax = row.Left.ContentWidth
			}
		}
		if row.Right != nil {
			if row.Right.LineNumber > maxRightLine {
				maxRightLine = row.Right.LineNumber
			}
			if row.Right.ContentWidth > rightMax {
				rightMax = row.Right.ContentWidth
			}
		}
		if row.Shared != nil {
			if row.Shared.ContentWidth > leftMax {
				leftMax = row.Shared.ContentWidth
			}
			if row.Shared.ContentWidth > rightMax {
				rightMax = row.Shared.ContentWidth
			}
		}
	}

	leftNumWidth = len(strconv.Itoa(maxLeftLine))
	rightNumWidth = len(strconv.Itoa(maxRightLine))
	return leftNumWidth, rightNumWidth, leftMax, rightMax
}

func renderedMaxContentWidth(rendered *RenderedFile, side *SideBySideRenderedFile) int {
	maxContent := 1
	if rendered != nil && rendered.MaxContentWidth > maxContent {
		maxContent = rendered.MaxContentWidth
	}
	if side != nil {
		if side.LeftMaxContentWidth > maxContent {
			maxContent = side.LeftMaxContentWidth
		}
		if side.RightMaxContentWidth > maxContent {
			maxContent = side.RightMaxContentWidth
		}
	}
	return maxContent
}

func lineSegmentsForCode(content string, lexer chroma.Lexer) []RenderedSegment {
	if content == "" {
		return []RenderedSegment{}
	}
	if lexer == nil {
		return []RenderedSegment{{Text: content, Role: TokenRoleSyntaxPlain}}
	}
	segments := lexLineSegments(lexer, content)
	if len(segments) == 0 {
		return []RenderedSegment{{Text: content, Role: TokenRoleSyntaxPlain}}
	}
	return segments
}

func newRenderedLine(kind RenderedLineKind, oldLine int, newLine int, prefix string, segments []RenderedSegment) RenderedDiffLine {
	expanded, width := expandTabsInSegments(segments, diffTabWidth)
	return RenderedDiffLine{
		Kind:         kind,
		OldLine:      oldLine,
		NewLine:      newLine,
		Prefix:       prefix,
		Segments:     expanded,
		ContentWidth: width,
	}
}

func lineNumberWidths(lines []RenderedDiffLine) (oldWidth int, newWidth int) {
	maxOld := 1
	maxNew := 1
	for _, line := range lines {
		if line.OldLine > maxOld {
			maxOld = line.OldLine
		}
		if line.NewLine > maxNew {
			maxNew = line.NewLine
		}
	}
	return len(strconv.Itoa(maxOld)), len(strconv.Itoa(maxNew))
}

func lineNumberText(number int, width int) string {
	if number <= 0 {
		return strings.Repeat(" ", width)
	}
	return fmt.Sprintf("%*d", width, number)
}

func prefixRoleForLine(kind RenderedLineKind) (TokenRole, bool) {
	switch kind {
	case RenderedLineAdd:
		return TokenRoleDiffPrefixAdd, true
	case RenderedLineRemove:
		return TokenRoleDiffPrefixRemove, true
	case RenderedLineContext:
		return TokenRoleDiffPrefixContext, true
	default:
		return 0, false
	}
}

func chooseLexer(file *DiffFile) chroma.Lexer {
	path := file.NewPath
	if path == "" {
		path = file.OldPath
	}
	if path == "" {
		return nil
	}
	lexer := lexers.Match(path)
	if lexer == nil {
		return nil
	}
	return chroma.Coalesce(lexer)
}

func lexLineSegments(lexer chroma.Lexer, content string) []RenderedSegment {
	iterator, err := lexer.Tokenise(nil, content)
	if err != nil {
		return nil
	}

	result := make([]RenderedSegment, 0, 8)
	for token := iterator(); token != chroma.EOF; token = iterator() {
		value := strings.TrimRight(token.Value, "\r\n")
		if value == "" {
			continue
		}
		role := tokenRoleFromChroma(token.Type)
		result = append(result, RenderedSegment{
			Text: value,
			Role: role,
		})
	}

	return result
}

var tabSpaces = [...]string{"", " ", "  ", "   ", "    "}

func expandTabsInSegments(segments []RenderedSegment, tabWidth int) ([]RenderedSegment, int) {
	if tabWidth <= 0 {
		tabWidth = diffTabWidth
	}

	expanded := make([]RenderedSegment, 0, len(segments))
	column := 0
	var buf strings.Builder

	emit := func(role TokenRole, text string) {
		if text == "" {
			return
		}
		if len(expanded) > 0 && expanded[len(expanded)-1].Role == role && expanded[len(expanded)-1].Intraline == IntralineMarkNone {
			expanded[len(expanded)-1].Text += text
			return
		}
		expanded = append(expanded, RenderedSegment{
			Text:      text,
			Role:      role,
			Intraline: IntralineMarkNone,
		})
	}

	for _, segment := range segments {
		s := segment.Text
		if s == "" {
			continue
		}
		// Fast path: check if printable ASCII (with or without tabs).
		hasTab := false
		asciiPrintable := true
		for i := 0; i < len(s); i++ {
			b := s[i]
			if b == '\t' {
				hasTab = true
			} else if b < 0x20 || b >= 0x7f {
				asciiPrintable = false
				break
			}
		}
		if asciiPrintable {
			if !hasTab {
				emit(segment.Role, s)
				column += len(s)
				continue
			}
			buf.Reset()
			for i := 0; i < len(s); i++ {
				if s[i] == '\t' {
					spaces := tabWidth - (column % tabWidth)
					if spaces <= 0 {
						spaces = tabWidth
					}
					if spaces < len(tabSpaces) {
						buf.WriteString(tabSpaces[spaces])
					} else {
						buf.WriteString(strings.Repeat(" ", spaces))
					}
					column += spaces
				} else {
					buf.WriteByte(s[i])
					column++
				}
			}
			emit(segment.Role, buf.String())
			continue
		}

		buf.Reset()
		remaining := s
		for len(remaining) > 0 {
			grapheme, width := ansi.FirstGraphemeCluster(remaining, ansi.GraphemeWidth)
			if grapheme == "" {
				break
			}
			if grapheme == "\t" {
				spaces := tabWidth - (column % tabWidth)
				if spaces <= 0 {
					spaces = tabWidth
				}
				if spaces < len(tabSpaces) {
					buf.WriteString(tabSpaces[spaces])
				} else {
					buf.WriteString(strings.Repeat(" ", spaces))
				}
				column += spaces
			} else {
				buf.WriteString(grapheme)
				if width <= 0 {
					width = ansi.StringWidth(grapheme)
				}
				if width <= 0 {
					width = 1
				}
				column += width
			}
			remaining = remaining[len(grapheme):]
		}
		emit(segment.Role, buf.String())
	}

	return expanded, column
}

func appendRoleText(segments *[]RenderedSegment, role TokenRole, text string) {
	if text == "" {
		return
	}
	appendSegmentWithMark(segments, role, IntralineMarkNone, text)
}

func renderedLineText(line RenderedDiffLine) string {
	if len(line.Segments) == 0 {
		return ""
	}
	var builder strings.Builder
	for _, segment := range line.Segments {
		builder.WriteString(segment.Text)
	}
	return builder.String()
}

func tokenRoleFromChroma(token chroma.TokenType) TokenRole {
	switch {
	case token == chroma.CommentPreproc || token == chroma.CommentPreprocFile:
		return TokenRoleSyntaxPreprocessor
	case token.InCategory(chroma.Comment):
		return TokenRoleSyntaxComment
	case token.InCategory(chroma.LiteralString):
		switch token {
		case chroma.LiteralStringRegex:
			return TokenRoleSyntaxRegex
		case chroma.LiteralStringEscape:
			return TokenRoleSyntaxStringEscape
		default:
			return TokenRoleSyntaxString
		}
	case token.InCategory(chroma.LiteralNumber):
		return TokenRoleSyntaxNumber
	case token == chroma.NameConstant || token == chroma.KeywordConstant:
		return TokenRoleSyntaxConstant
	case token == chroma.NameBuiltin || token == chroma.NameBuiltinPseudo:
		return TokenRoleSyntaxBuiltin
	case token == chroma.NameAttribute || token == chroma.NameDecorator:
		return TokenRoleSyntaxAttribute
	case token == chroma.NameVariable ||
		token == chroma.NameVariableAnonymous ||
		token == chroma.NameVariableClass ||
		token == chroma.NameVariableGlobal ||
		token == chroma.NameVariableInstance ||
		token == chroma.NameVariableMagic:
		return TokenRoleSyntaxParameter
	case token.InSubCategory(chroma.NameFunction):
		return TokenRoleSyntaxFunction
	case token == chroma.NameClass || token == chroma.KeywordType:
		return TokenRoleSyntaxType
	case token == chroma.NameTag || token == chroma.NameEntity || token == chroma.TextSymbol:
		return TokenRoleSyntaxTag
	case token.InCategory(chroma.Operator):
		return TokenRoleSyntaxOperator
	case token == chroma.Punctuation || token == chroma.TextPunctuation:
		return TokenRoleSyntaxPunctuation
	case token.InCategory(chroma.Keyword):
		return TokenRoleSyntaxKeyword
	case token.InCategory(chroma.Name):
		return TokenRoleSyntaxIdentifier
	default:
		return TokenRoleSyntaxPlain
	}
}
