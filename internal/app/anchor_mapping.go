package app

import "slices"

// Comments written on an earlier snapshot keep their immutable anchor, but are
// shown beside the same code in the current one. Each side of the earlier
// snapshot's text is diffed against the current text to follow the lines.

// lineMap sends each line of one text (1-based) to its line in another, or to
// 0 when the diff removed or replaced it.
type lineMap struct {
	to    []int
	count int // lines in the target text
}

func mapLines(from, to []string) (lineMap, error) {
	m := lineMap{to: make([]int, len(from)+1), count: len(to)}
	if slices.Equal(from, to) {
		for i := range m.to {
			m.to[i] = i
		}
		return m, nil
	}
	file, err := diffTexts("", from, to, true, true)
	if err != nil {
		return lineMap{}, err
	}
	// An empty range's start names the line before it.
	first := func(start, count int) int {
		if count == 0 {
			return start + 1
		}
		return start
	}
	line, delta := 1, 0
	for _, hunk := range file.Hunks {
		for ; line < first(hunk.OldStart, hunk.OldCount) && line <= len(from); line++ {
			m.to[line] = line + delta
		}
		for _, l := range hunk.Lines {
			if l.Kind == DiffLineContext && l.OldLine > 0 && l.OldLine <= len(from) {
				m.to[l.OldLine] = l.NewLine
			}
		}
		line = first(hunk.OldStart, hunk.OldCount) + hunk.OldCount
		delta = first(hunk.NewStart, hunk.NewCount) + hunk.NewCount - line
	}
	for ; line <= len(from); line++ {
		m.to[line] = line + delta
	}
	return m, nil
}

// lineMapping maps one side of a file from one snapshot to the same side of
// another. Snapshots are immutable, so a computed map never goes stale. A
// failure is remembered (without a map) until the files are rebuilt, so
// rendering never retries it.
func (a *Aside) lineMapping(fromSnapshot, toSnapshot, path, side string) (lineMap, bool) {
	key := mappingKey(fromSnapshot, toSnapshot, path, side)
	if m, ok := a.lineMaps[key]; ok {
		return m, m.to != nil
	}
	if a.async() {
		// A pending read is not a failed mapping. The file worker will populate
		// the cache once both sides are available.
		return lineMap{}, false
	}
	m := mapTextResults(a.sideText(fromSnapshot, path, side), a.sideText(toSnapshot, path, side))
	a.lineMaps[key] = m
	return m, m.to != nil
}

func mapTextResults(from, to textResult) lineMap {
	m := lineMap{}
	if from.err == nil && to.err == nil && from.exists && to.exists {
		if mapped, err := mapLines(from.lines, to.lines); err == nil {
			m = mapped
		}
	}
	return m
}

// forgetFailedMappings lets a refresh retry text that was unavailable.
func (a *Aside) forgetFailedMappings() {
	for key, m := range a.lineMaps {
		if m.to == nil {
			delete(a.lineMaps, key)
		}
	}
}

// mapRange follows a range into the target text. It is exact when every line
// survives, in order and unchanged. Otherwise the result is the code that now
// stands in its place or, when the lines were only removed, the line before
// the gap.
func (m lineMap) mapRange(r LineRange) (mapped LineRange, exact, ok bool) {
	if !r.valid() || r.End >= len(m.to) || m.count == 0 {
		return LineRange{}, false, false
	}
	exact = m.to[r.End]-m.to[r.Start] == r.End-r.Start
	for n := r.Start; n <= r.End; n++ {
		exact = exact && m.to[n] > 0
	}
	start, end := m.to[r.Start], m.to[r.End]
	if start == 0 {
		start = 1
		for n := r.Start - 1; n > 0; n-- {
			if m.to[n] > 0 {
				start = m.to[n] + 1
				break
			}
		}
	}
	if end == 0 {
		end = m.count
		for n := r.End + 1; n < len(m.to); n++ {
			if m.to[n] > 0 {
				end = m.to[n] - 1
				break
			}
		}
	}
	if end < start {
		line := max(1, min(start-1, m.count))
		return LineRange{line, line}, false, true
	}
	return LineRange{start, end}, exact, true
}

// placeAnchor finds where a comment belongs in the document on screen. An
// exact placement shows the anchored lines themselves, so they may be marked
// and connected to the card. An inexact one only positions the card after the
// code that replaced them; the card carries the original code.
func (a *Aside) placeAnchor(anchor ReviewAnchor) (placed ReviewAnchor, exact, ok bool) {
	if anchor.IsFile() {
		return anchor, anchor.Snapshot == a.review.Current, true
	}
	old, new := anchor.Ranges()
	if a.compareFrom == "" {
		if anchor.Snapshot == a.review.Current {
			return anchor, true, true
		}
		return a.followAnchor(anchor, old, new)
	}
	// When comparing, the earlier snapshot's new text is the old side and the
	// current one's the new side, so a comment's new-side lines locate it.
	switch {
	case !new.valid():
		return anchor, false, false
	case anchor.Snapshot == a.compareFrom && anchor.Side == "new":
		anchor.Side = "old"
		return anchor, true, true
	case anchor.Snapshot == a.review.Current:
		placed = anchor
		placed.Side, placed.Start, placed.End, placed.Old, placed.New = "new", new.Start, new.End, LineRange{}, LineRange{}
		return placed, true, true
	}
	return a.followAnchor(anchor, LineRange{}, new)
}

// followAnchor maps an earlier snapshot's ranges onto the same sides of the
// current snapshot. Inexact placements prefer the new side, so a card never
// splits a change between its removed and added lines.
func (a *Aside) followAnchor(anchor ReviewAnchor, old, new LineRange) (ReviewAnchor, bool, bool) {
	type result struct {
		r         LineRange
		exact, ok bool
	}
	follow := func(side string, r LineRange) result {
		if !r.valid() {
			return result{}
		}
		m, ok := a.lineMapping(anchor.Snapshot, a.review.Current, anchor.Path, side)
		if !ok {
			return result{}
		}
		mapped, exact, ok := m.mapRange(r)
		return result{mapped, exact, ok}
	}
	o, n := follow("old", old), follow("new", new)
	placed := ReviewAnchor{ID: anchor.ID, Snapshot: a.review.Current, Path: anchor.Path, Quote: anchor.Quote}
	switch {
	case o.ok && n.ok && o.exact && n.exact:
		placed.Side, placed.Old, placed.New = "both", o.r, n.r
		return placed, true, true
	case n.ok:
		// Only a range whose lines all survive may be marked.
		placed.Side, placed.Start, placed.End = "new", n.r.Start, n.r.End
		return placed, n.exact && !old.valid(), true
	case o.ok:
		placed.Side, placed.Start, placed.End = "old", o.r.Start, o.r.End
		return placed, o.exact && !new.valid(), true
	}
	return anchor, false, false
}
