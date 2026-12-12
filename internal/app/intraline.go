package app

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

const intralineMaxDPMatrixCells = 250000

// intralineScratch holds scratch space for one side of a run. Segments in
// the finished model never refer to these slices, so each pair can reuse
// the preceding pair's buffers, including when the line lengths change.
type intralineScratch struct {
	graphemes []string
	chunks    []intralineChunk
	mask      []bool
}

func (line *intralineScratch) reset(text string) {
	line.graphemes = splitGraphemesInto(line.graphemes[:0], text)
	line.chunks = splitIntralineChunksFromText(line.chunks[:0], text, line.graphemes)
	line.mask = slices.Grow(line.mask[:0], len(line.graphemes))[:len(line.graphemes)]
	clear(line.mask)
}

// intralineChangeMasks returns per-grapheme change masks for old/new text.
// A value of true indicates that grapheme should receive intraline emphasis.
// The bool return is false when matching is skipped (for example due to size cutoff).
func intralineChangeMasks(oldText string, newText string) (oldMask []bool, newMask []bool, ok bool) {
	var old, added intralineScratch
	old.reset(oldText)
	added.reset(newText)
	return intralineChangeMasksFromChunks(&old, &added)
}

func intralineChangeMasksFromChunks(old, added *intralineScratch) (oldMask []bool, newMask []bool, ok bool) {
	oldChunks, newChunks := old.chunks, added.chunks
	oldGraphemes, newGraphemes := old.graphemes, added.graphemes
	oldMask, newMask = old.mask, added.mask

	if len(oldChunks) == 0 && len(newChunks) == 0 {
		return oldMask, newMask, true
	}

	prefix := 0
	for prefix < len(oldChunks) && prefix < len(newChunks) && oldChunks[prefix].text == newChunks[prefix].text {
		prefix++
	}

	suffix := 0
	for suffix < len(oldChunks)-prefix &&
		suffix < len(newChunks)-prefix &&
		oldChunks[len(oldChunks)-1-suffix].text == newChunks[len(newChunks)-1-suffix].text {
		suffix++
	}

	coreOld := oldChunks[prefix : len(oldChunks)-suffix]
	coreNew := newChunks[prefix : len(newChunks)-suffix]

	if len(coreOld) == 0 && len(coreNew) == 0 {
		bridgeMaskInnerSpaces(oldGraphemes, oldMask)
		bridgeMaskInnerSpaces(newGraphemes, newMask)
		return oldMask, newMask, true
	}
	if len(coreOld) == 0 {
		for _, chunk := range coreNew {
			markRange(newMask, chunk.start, chunk.end)
		}
		bridgeMaskInnerSpaces(newGraphemes, newMask)
		return oldMask, newMask, true
	}
	if len(coreNew) == 0 {
		for _, chunk := range coreOld {
			markRange(oldMask, chunk.start, chunk.end)
		}
		bridgeMaskInnerSpaces(oldGraphemes, oldMask)
		return oldMask, newMask, true
	}

	if len(coreOld)*len(coreNew) > intralineMaxDPMatrixCells {
		return nil, nil, false
	}

	cols := len(coreNew) + 1
	dp := make([]int, (len(coreOld)+1)*cols)

	for oldIdx := len(coreOld) - 1; oldIdx >= 0; oldIdx-- {
		row := oldIdx * cols
		nextRow := (oldIdx + 1) * cols
		oldChunkText := coreOld[oldIdx].text
		for newIdx := len(coreNew) - 1; newIdx >= 0; newIdx-- {
			if oldChunkText == coreNew[newIdx].text {
				dp[row+newIdx] = dp[nextRow+newIdx+1] + 1
				continue
			}
			dp[row+newIdx] = max(dp[nextRow+newIdx], dp[row+newIdx+1])
		}
	}

	matchedOld := make([]bool, len(coreOld))
	matchedNew := make([]bool, len(coreNew))
	oldIdx, newIdx := 0, 0
	for oldIdx < len(coreOld) && newIdx < len(coreNew) {
		row := oldIdx * cols
		nextRow := (oldIdx + 1) * cols
		switch {
		case coreOld[oldIdx].text == coreNew[newIdx].text && dp[row+newIdx] == dp[nextRow+newIdx+1]+1:
			matchedOld[oldIdx] = true
			matchedNew[newIdx] = true
			oldIdx++
			newIdx++
		case dp[nextRow+newIdx] >= dp[row+newIdx+1]:
			oldIdx++
		default:
			newIdx++
		}
	}

	for idx := range coreOld {
		if !matchedOld[idx] {
			markRange(oldMask, coreOld[idx].start, coreOld[idx].end)
		}
	}
	for idx := range coreNew {
		if !matchedNew[idx] {
			markRange(newMask, coreNew[idx].start, coreNew[idx].end)
		}
	}

	bridgeMaskInnerSpaces(oldGraphemes, oldMask)
	bridgeMaskInnerSpaces(newGraphemes, newMask)

	return oldMask, newMask, true
}

type intralineChunkKind int

const (
	intralineChunkWord intralineChunkKind = iota
	intralineChunkSpace
	intralineChunkSymbol
)

type intralineChunk struct {
	text       string
	kind       intralineChunkKind
	start      int
	end        int
	standalone bool
}

func splitIntralineChunks(graphemes []string) []intralineChunk {
	if len(graphemes) == 0 {
		return nil
	}
	var b strings.Builder
	for _, g := range graphemes {
		b.WriteString(g)
	}
	return splitIntralineChunksFromText(nil, b.String(), graphemes)
}

func splitIntralineChunksFromText(chunks []intralineChunk, text string, graphemes []string) []intralineChunk {
	if len(graphemes) == 0 {
		return chunks
	}

	chunks = slices.Grow(chunks, len(graphemes)/2+1)
	byteOffset := 0
	chunkStartByte := 0
	for idx, grapheme := range graphemes {
		kind := classifyIntralineChunkKind(grapheme)
		standalone := isStandaloneIntralineChunk(grapheme)
		nextOffset := byteOffset + len(grapheme)
		if len(chunks) == 0 {
			chunkStartByte = byteOffset
			chunks = append(chunks, intralineChunk{
				text:       text[chunkStartByte:nextOffset],
				kind:       kind,
				start:      idx,
				end:        idx + 1,
				standalone: standalone,
			})
			byteOffset = nextOffset
			continue
		}

		last := &chunks[len(chunks)-1]
		if last.kind == kind && !last.standalone && !standalone {
			last.text = text[chunkStartByte:nextOffset]
			last.end = idx + 1
			byteOffset = nextOffset
			continue
		}

		chunkStartByte = byteOffset
		chunks = append(chunks, intralineChunk{
			text:       text[chunkStartByte:nextOffset],
			kind:       kind,
			start:      idx,
			end:        idx + 1,
			standalone: standalone,
		})
		byteOffset = nextOffset
	}

	return chunks
}

func classifyIntralineChunkKind(grapheme string) intralineChunkKind {
	if len(grapheme) == 1 {
		b := grapheme[0]
		if b < 0x80 {
			if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') {
				return intralineChunkWord
			}
			if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f' {
				return intralineChunkSpace
			}
			return intralineChunkSymbol
		}
	}
	r, _ := utf8.DecodeRuneInString(grapheme)
	if r == utf8.RuneError && grapheme == "" {
		return intralineChunkSymbol
	}
	if unicode.IsSpace(r) {
		return intralineChunkSpace
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return intralineChunkWord
	}
	return intralineChunkSymbol
}

func isStandaloneIntralineChunk(grapheme string) bool {
	switch grapheme {
	case "(", ")", "[", "]", "{", "}":
		return true
	default:
		return false
	}
}

func markRange(mask []bool, start int, end int) {
	if start < 0 {
		start = 0
	}
	if end > len(mask) {
		end = len(mask)
	}
	for idx := start; idx < end; idx++ {
		mask[idx] = true
	}
}

func bridgeMaskInnerSpaces(graphemes []string, mask []bool) {
	if len(graphemes) == 0 || len(mask) == 0 {
		return
	}

	for idx := 0; idx < len(graphemes); {
		if !isSpaceGrapheme(graphemes[idx]) {
			idx++
			continue
		}

		start := idx
		for idx < len(graphemes) && isSpaceGrapheme(graphemes[idx]) {
			idx++
		}
		end := idx

		if start == 0 || end >= len(mask) {
			continue
		}
		if mask[start-1] && mask[end] {
			markRange(mask, start, end)
		}
	}
}

func isSpaceGrapheme(grapheme string) bool {
	r, _ := utf8.DecodeRuneInString(grapheme)
	return unicode.IsSpace(r)
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func splitGraphemes(text string) []string {
	return splitGraphemesInto(nil, text)
}

func splitGraphemesInto(graphemes []string, text string) []string {
	graphemes = slices.Grow(graphemes, len(text))
	if isASCIIString(text) {
		graphemes = graphemes[:len(text)]
		for i := 0; i < len(text); i++ {
			graphemes[i] = text[i : i+1]
		}
		return graphemes
	}
	remaining := text
	for len(remaining) > 0 {
		grapheme, _ := ansi.FirstGraphemeCluster(remaining, ansi.GraphemeWidth)
		if grapheme == "" {
			break
		}
		graphemes = append(graphemes, grapheme)
		remaining = remaining[len(grapheme):]
	}
	return graphemes
}
