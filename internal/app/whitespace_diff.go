package app

import (
	"fmt"
	"slices"
	"strings"
)

// filterWhitespaceDocument returns a shallow view of doc with whitespace-only
// edits converted to context lines and whitespace-only hunks/files omitted.
// Original line numbers are preserved so comment anchors remain exact.
func filterWhitespaceDocument(doc *DiffDocument) *DiffDocument {
	if doc == nil {
		return nil
	}
	out := &DiffDocument{Files: make([]*DiffFile, 0, len(doc.Files))}
	for _, file := range doc.Files {
		if file == nil {
			continue
		}
		filtered, keep := filterWhitespaceFile(file)
		if keep {
			out.Files = append(out.Files, filtered)
		}
	}
	return out
}

func filterWhitespaceFile(file *DiffFile) (*DiffFile, bool) {
	if file == nil {
		return nil, false
	}
	// Preserve added, deleted, renamed, binary, noted, or already-unchanged files.
	if file.IsBinary || file.Note != "" || file.OldPath == "" || file.NewPath == "" || file.OldPath != file.NewPath || len(file.Hunks) == 0 {
		return file, true
	}

	var keptHunks []DiffHunk
	totalAdd, totalDel := 0, 0
	for _, hunk := range file.Hunks {
		subHunks := filterWhitespaceHunk(hunk)
		for _, sub := range subHunks {
			for _, line := range sub.Lines {
				switch line.Kind {
				case DiffLineAdd:
					totalAdd++
				case DiffLineRemove:
					totalDel++
				}
			}
			keptHunks = append(keptHunks, sub)
		}
	}
	// A permission change is still a change once its whitespace edits are hidden.
	if len(keptHunks) == 0 && !fileModeChanged(file) {
		return nil, false
	}
	cp := *file
	cp.Hunks = keptHunks
	cp.Additions = totalAdd
	cp.Deletions = totalDel
	return &cp, true
}

func stripAllWhitespace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\r':
			continue
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func filterWhitespaceHunk(hunk DiffHunk) []DiffHunk {
	// Convert whitespace-only remove/add runs into context lines using LCS on
	// whitespace-stripped content so real edits inside a re-indented block stay.
	converted := make([]DiffLine, 0, len(hunk.Lines))
	i := 0
	for i < len(hunk.Lines) {
		if hunk.Lines[i].Kind != DiffLineRemove && hunk.Lines[i].Kind != DiffLineAdd {
			converted = append(converted, hunk.Lines[i])
			i++
			continue
		}
		var removes, adds []DiffLine
		var note *DiffLine // The old side's "no newline" marker, between removes and adds.
		for i < len(hunk.Lines) && hunk.Lines[i].Kind != DiffLineContext {
			if hunk.Lines[i].Kind == DiffLineMeta {
				if note != nil || len(adds) > 0 || i+1 == len(hunk.Lines) || hunk.Lines[i+1].Kind != DiffLineAdd {
					break
				}
				note = &hunk.Lines[i]
				i++
				continue
			}
			if hunk.Lines[i].Kind == DiffLineRemove {
				removes = append(removes, hunk.Lines[i])
			} else {
				adds = append(adds, hunk.Lines[i])
			}
			i++
		}
		paired := pairWhitespaceBlock(removes, adds)
		if note != nil {
			for k := len(paired) - 1; k >= 0; k-- {
				if paired[k].Kind == DiffLineRemove {
					paired = slices.Insert(paired, k+1, *note)
					break
				}
			}
		}
		converted = append(converted, paired...)
	}

	return splitFilteredHunk(converted, hunkSection(hunk.Header))
}

func pairWhitespaceBlock(removes, adds []DiffLine) []DiffLine {
	if len(removes) == 0 || len(adds) == 0 {
		out := make([]DiffLine, 0, len(removes)+len(adds))
		out = append(out, removes...)
		out = append(out, adds...)
		return out
	}

	remKeys := make([]string, len(removes))
	for i, r := range removes {
		remKeys[i] = stripAllWhitespace(r.Content)
	}
	addKeys := make([]string, len(adds))
	for j, a := range adds {
		addKeys[j] = stripAllWhitespace(a.Content)
	}

	// Guard against quadratic memory on enormous single-block diffs by falling
	// back to greedy in-order matching when len(removes)*len(adds) is huge.
	var matches [][2]int
	if len(removes)*len(adds) <= 250000 {
		matches = lcsStringPairs(remKeys, addKeys)
	} else {
		matches = greedyStringPairs(remKeys, addKeys)
	}

	out := make([]DiffLine, 0, len(removes)+len(adds))
	ri, ai := 0, 0
	for _, pair := range matches {
		for ; ri < pair[0]; ri++ {
			out = append(out, removes[ri])
		}
		for ; ai < pair[1]; ai++ {
			out = append(out, adds[ai])
		}
		out = append(out, DiffLine{
			Kind:    DiffLineContext,
			Content: adds[pair[1]].Content,
			OldLine: removes[pair[0]].OldLine,
			NewLine: adds[pair[1]].NewLine,
		})
		ri = pair[0] + 1
		ai = pair[1] + 1
	}
	for ; ri < len(removes); ri++ {
		out = append(out, removes[ri])
	}
	for ; ai < len(adds); ai++ {
		out = append(out, adds[ai])
	}
	return out
}

func lcsStringPairs(a, b []string) [][2]int {
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var pairs [][2]int
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			pairs = append(pairs, [2]int{i, j})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			i++
		} else {
			j++
		}
	}
	return pairs
}

func greedyStringPairs(a, b []string) [][2]int {
	var pairs [][2]int
	j := 0
	for i := 0; i < len(a) && j < len(b); i++ {
		for k := j; k < len(b) && k < j+32; k++ {
			if a[i] == b[k] {
				pairs = append(pairs, [2]int{i, k})
				j = k + 1
				break
			}
		}
	}
	return pairs
}

func splitFilteredHunk(lines []DiffLine, section string) []DiffHunk {
	const contextRadius = 3
	keep := make([]bool, len(lines))
	hasChange := false
	for i, line := range lines {
		if line.Kind == DiffLineAdd || line.Kind == DiffLineRemove {
			hasChange = true
			lo := max(0, i-contextRadius)
			hi := min(len(lines)-1, i+contextRadius)
			for k := lo; k <= hi; k++ {
				keep[k] = true
			}
		}
	}
	if !hasChange {
		return nil
	}

	var hunks []DiffHunk
	i := 0
	for i < len(lines) {
		if !keep[i] {
			i++
			continue
		}
		start := i
		for i < len(lines) && keep[i] {
			i++
		}
		slice := lines[start:i]
		h := DiffHunk{Lines: append([]DiffLine(nil), slice...)}
		for _, l := range slice {
			if l.OldLine > 0 {
				if h.OldStart == 0 {
					h.OldStart = l.OldLine
				}
				h.OldCount++
			}
			if l.NewLine > 0 {
				if h.NewStart == 0 {
					h.NewStart = l.NewLine
				}
				h.NewCount++
			}
		}
		h.Header = fmt.Sprintf("@@ -%d,%d +%d,%d @@%s", h.OldStart, h.OldCount, h.NewStart, h.NewCount, section)
		hunks = append(hunks, h)
	}
	return hunks
}
