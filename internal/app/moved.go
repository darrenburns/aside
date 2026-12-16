package app

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// The two appearances share one block. Its coordinates refer to the original
// file sides, so folding, wrapping and comment cards don't affect a jump.
type movedBlock struct {
	oldStart, newStart int
	oldHunk, newHunk   int // One-based, shared by both layouts.
	length             int
	reindented         bool
}

// Each run points into the original patch, so both renderers can look up
// the same lines. Context and hunk boundaries always break a run.
type moveRun struct {
	lines []DiffLine
	hunk  int
}

type moveCandidate struct {
	old, new []DiffLine
	block    movedBlock
}

func changeRuns(file *DiffFile) (removed, added []moveRun) {
	for n, h := range file.Hunks {
		for i := 0; i < len(h.Lines); {
			start, kind := i, h.Lines[i].Kind
			for i < len(h.Lines) && h.Lines[i].Kind == kind {
				i++
			}
			switch kind {
			case DiffLineRemove:
				removed = append(removed, moveRun{h.Lines[start:i], n + 1})
			case DiffLineAdd:
				added = append(added, moveRun{h.Lines[start:i], n + 1})
			}
		}
	}
	return removed, added
}

// Restrict indentation-sensitive languages to exact matches.
func moveKey(language string) func(string) string {
	switch strings.ToLower(language) {
	case "python", "python 2", "yaml", "makefile", "coffeescript", "elm", "fsharp", "f#", "haml", "haskell", "livescript", "nim", "pug", "sass", "stylus":
		return func(text string) string { return text }
	}
	return func(text string) string { return strings.TrimLeft(text, " \t") }
}

type moveSeed struct {
	run, line int
	seenAdd   bool
}

// A seed must be unique on both sides. It can still grow into repeated
// neighbouring lines like closing braces without matching every pair of them.
func moveSeeds(removed, added []moveRun, key func(string) string) map[string]moveSeed {
	count := 0
	for _, run := range removed {
		count += len(run.lines)
	}
	index := make(map[string]moveSeed, count)
	for r, run := range removed {
		for i, line := range run.lines {
			k := key(line.Content)
			if _, exists := index[k]; exists {
				index[k] = moveSeed{run: -1}
			} else {
				index[k] = moveSeed{run: r, line: i}
			}
		}
	}
	for _, run := range added {
		for _, line := range run.lines {
			k := key(line.Content)
			if s, ok := index[k]; ok {
				if s.seenAdd || s.run < 0 {
					delete(index, k)
				} else {
					s.seenAdd = true
					index[k] = s
				}
			}
		}
	}
	return index
}

// Extend a seed in both directions within its change runs. Only one literal
// prefix may be added or removed throughout a block. Internal and trailing
// whitespace must match byte for byte.
func extendMove(old, added []DiffLine, from, to int) (lo, hi int) {
	before, after := old[from].Content, added[to].Content
	extra := len(after) - len(before)
	matches := func(a, b string) bool {
		if extra == 0 || (a == "" && b == "") {
			return a == b
		}
		if extra < 0 {
			rest, ok := strings.CutPrefix(a, before[:-extra])
			return ok && rest == b
		}
		rest, ok := strings.CutPrefix(b, after[:extra])
		return ok && rest == a
	}
	if !matches(before, after) {
		return 0, 0
	}
	for from+lo > 0 && to+lo > 0 && matches(old[from+lo-1].Content, added[to+lo-1].Content) {
		lo--
	}
	for lo < 0 && strings.TrimSpace(added[to+lo].Content) == "" {
		lo++
	}
	hi = 1
	for from+hi < len(old) && to+hi < len(added) && matches(old[from+hi].Content, added[to+hi].Content) {
		hi++
	}
	return lo, hi
}

func detectMoves(file *DiffFile, language string) map[*DiffLine]*movedBlock {
	removed, added := changeRuns(file)
	canMatch := func(run moveRun) bool { return len(run.lines) >= 2 }
	if !slices.ContainsFunc(removed, canMatch) || !slices.ContainsFunc(added, canMatch) {
		return nil
	}
	key := moveKey(language)
	index := moveSeeds(removed, added, key)
	var candidates []moveCandidate
	for _, dest := range added {
		run := dest.lines
		for i := 0; i < len(run); i++ {
			k := key(run[i].Content)
			s, ok := index[k]
			if !ok || !strings.ContainsFunc(k, isMoveChar) {
				continue
			}
			old := removed[s.run].lines
			lo, hi := extendMove(old, run, s.line, i)
			if hi == 0 {
				continue
			}
			a, b := old[s.line+lo:s.line+hi], run[i+lo:i+hi]
			if substantialMove(a) {
				block := movedBlock{
					oldStart: a[0].OldLine, newStart: b[0].NewLine,
					oldHunk: removed[s.run].hunk, newHunk: dest.hunk,
					length: len(a), reindented: old[s.line].Content != run[i].Content,
				}
				candidates = append(candidates, moveCandidate{a, b, block})
			}
			i += hi - 1 // Skip the other seeds of this same match.
		}
	}

	// Prefer longer matches when runs share a repeated prefix or suffix.
	slices.SortStableFunc(candidates, func(a, b moveCandidate) int {
		return cmp.Compare(len(b.old), len(a.old))
	})
	var moves map[*DiffLine]*movedBlock
	for i := range candidates {
		c := &candidates[i]
		overlap := false
		for j := range c.old {
			if moves[&c.old[j]] != nil || moves[&c.new[j]] != nil {
				overlap = true
				break
			}
		}
		if overlap {
			continue
		}
		if moves == nil {
			moves = make(map[*DiffLine]*movedBlock)
		}
		block := c.block
		for j := range c.old {
			moves[&c.old[j]], moves[&c.new[j]] = &block, &block
		}
	}
	return moves
}

func isMoveChar(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// Require two lines with actual words and Git's 20 alphanumeric characters.
func substantialMove(lines []DiffLine) bool {
	words, chars := 0, 0
	for _, line := range lines {
		start := chars
		for _, r := range line.Content {
			if isMoveChar(r) {
				chars++
			}
		}
		if chars > start {
			words++
		}
		if words >= 2 && chars >= 20 {
			return true
		}
	}
	return false
}
