package app

import (
	"fmt"
	"strings"
)

// Context around hunks comes from each snapshot's captured text. Hidden runs of
// unchanged lines become clickable “↕ Show N lines” headers; z shows the whole
// file. Comments anchored in a hidden run keep a few lines visible around them.
const anchorContextLines = 2

type textResult struct {
	lines  []string
	exists bool
	err    error
}

// sideText reads (and caches) one side of a file in a snapshot. Snapshots are
// immutable, so a cached result never goes stale.
func (a *Aside) sideText(snapshotID, path, side string) textResult {
	key := snapshotID + "\x00" + path + "\x00" + side
	if cached, ok := a.texts[key]; ok {
		return cached
	}
	if a.waitingForText && path == a.active && snapshotID == a.review.Current && side == "new" {
		return textResult{err: fmt.Errorf("still loading %s", path)}
	}
	result := readSideText(a.store, a.review, snapshotID, path, side)
	// Failures are not cached: refreshing can fill in text for a snapshot
	// captured by an older build.
	if result.err == nil {
		a.texts[key] = result
	}
	return result
}

func readSideText(store ReviewStore, r *Review, snapshotID, path, side string) textResult {
	lines, exists, inDiff, err := store.snapshotText(r, snapshotID, path, side)
	if err == nil && !exists && !inDiff {
		err = fmt.Errorf("%s is not in this snapshot", path)
	}
	return textResult{lines, exists, err}
}

// Reading a file outside the diff can cause Git to fetch a missing blob
// from a partial clone. Allow one read per workspace, then service only the
// most recent selection. Never replace a different file with a late result.
func (a *Aside) deferFileText(path string) bool {
	w, store, r := a.workspace, a.store, a.review
	key := r.Current + "\x00" + path + "\x00new"
	if _, cached := w.texts[key]; cached {
		return false
	}
	w.waitingForText = true
	if !w.readingText {
		w.readingText = true
		go func() {
			result := readSideText(store, r, r.Current, path, "new")
			a.dispatch(func() {
				w.readingText = false
				if result.err == nil {
					w.texts[key] = result
				}
				if w != a.workspace || !w.waitingForText {
					return
				}
				if result.err != nil && w.review.Current == r.Current && w.active == path {
					// Show the failure once. A later refresh or revisit can retry.
					w.texts[key] = result
					defer delete(w.texts, key)
				}
				a.renderActive(true)
				a.bump()
			})
		}()
	}
	return true
}

// displayTexts returns the text shown on each side of the active document.
// When comparing, the old side is the earlier snapshot's version of the file.
func (a *Aside) displayTexts(file *DiffFile) (oldLines, newLines []string, err error) {
	current := a.review.Current
	if a.compareFrom != "" {
		newText := a.sideText(current, file.DisplayPath, "new")
		if newText.err != nil && file.NewPath != "" {
			return nil, nil, newText.err
		}
		if file.OldPath == "" {
			return []string{}, newText.lines, nil
		}
		oldText := a.sideText(a.compareFrom, file.DisplayPath, "new")
		return oldText.lines, newText.lines, oldText.err
	}
	newText := a.sideText(current, file.DisplayPath, "new")
	if newText.err != nil {
		return nil, nil, newText.err
	}
	if len(file.Hunks) == 0 && file.OldPath == file.NewPath {
		return newText.lines, newText.lines, nil
	}
	oldText := a.sideText(current, file.DisplayPath, "old")
	return oldText.lines, newText.lines, oldText.err
}

// displayAnchor places an anchor's lines in the document on screen, so they
// can be marked and connected to the card. An earlier snapshot's comment has
// lines only while its code survives unchanged (see anchor_mapping.go).
func (a *Aside) displayAnchor(anchor ReviewAnchor) (ReviewAnchor, bool) {
	placed, exact, ok := a.placeAnchor(anchor)
	return placed, ok && exact
}

// cardAnchor is where a comment's card goes: after its lines, or after the
// code that replaced them. Cards without a place go after the file's code.
func (a *Aside) cardAnchor(anchor ReviewAnchor) (ReviewAnchor, bool) {
	placed, _, ok := a.placeAnchor(anchor)
	return placed, ok
}

func (a *Aside) viewKey(path string) string {
	return a.compareFrom + ">" + a.review.Current + "|" + path
}

// viewFile turns a captured (or compared) file into the document to render,
// or returns a message when there is nothing to draw.
func (a *Aside) viewFile(file *DiffFile) (*DiffFile, []string) {
	if file.Note != "" {
		return nil, []string{file.Note}
	}
	if file.IsBinary {
		return nil, []string{"Binary file changed. Press C to comment on this file."}
	}
	if a.largeDiffHidden(file) {
		return nil, []string{fmt.Sprintf("Large diff not shown · %d changed lines (+%d −%d)", file.Additions+file.Deletions, file.Additions, file.Deletions)}
	}
	if a.async && a.allFiles.Peek() && file.OldPath == "" && file.NewPath == "" && len(file.Hunks) == 0 && a.deferFileText(file.DisplayPath) {
		return nil, []string{"Loading file…"}
	}
	oldLines, newLines, err := a.displayTexts(file)
	if len(file.Hunks) == 0 {
		if err != nil {
			return nil, []string{"No text changes in this snapshot.", err.Error()}
		}
		return unchangedView(file, newLines, a.compareFrom != ""), nil
	}
	if err != nil {
		return file, nil
	}
	segments, ok := alignSegments(file, oldLines, newLines, file.OldPath != "", file.NewPath != "")
	if !ok {
		return file, nil
	}
	keep := a.keptLines(file.DisplayPath)
	opened := a.openGaps[a.viewKey(file.DisplayPath)]
	return expandedView(file, segments, a.wholeFile[file.DisplayPath], func(gap int) bool { return opened[gap] }, keep), nil
}

// Laying out and highlighting a diff this long takes a noticeable pause, so it
// stays collapsed until asked for and stepping past it in the file list is quick.
const largeDiffLines = 2000

func (a *Aside) largeDiffHidden(file *DiffFile) bool {
	return file != nil && file.Additions+file.Deletions >= largeDiffLines && !a.shownLarge[file.DisplayPath]
}

// showLargeDiff marks a collapsed diff as shown for the rest of the session,
// reporting whether it was collapsed.
func (a *Aside) showLargeDiff(path string) bool {
	if !a.largeDiffHidden(a.files[path]) {
		return false
	}
	a.shownLarge[path] = true
	return true
}

// revealLargeDiff renders the active file's collapsed diff.
func (a *Aside) revealLargeDiff() bool {
	if a.editing.Peek() || !a.showLargeDiff(a.active) {
		return false
	}
	a.playCue(largeDiffCue, a.active)
	a.renderActive(true)
	a.bump()
	return true
}

// keptLines are unchanged lines that must stay visible for a comment or selection.
func (a *Aside) keptLines(path string) func(DiffLine) bool {
	var ranges []ReviewAnchor
	for _, thread := range a.review.Threads {
		if thread.Anchor.Path != path || thread.Anchor.IsFile() || !a.isThreadVisibleInDiff(thread) {
			continue
		}
		if anchor, ok := a.cardAnchor(thread.Anchor); ok {
			ranges = append(ranges, anchor)
		}
	}
	if a.editing.Peek() && a.compose == composeNew && a.pending.Path == path && !a.pending.IsFile() {
		ranges = append(ranges, a.pending)
	}
	// Removing a comment can fold the context being selected. Preserve only
	// previously visible rows, without opening gaps spanned by the selection.
	var selected map[int]bool
	if a.cursorValid() && a.cursor.revision != a.review.Revision && a.fileUnified != nil && a.fileUnified.Title == path {
		selected = make(map[int]bool)
		c := a.cursor
		for i := min(c.Anchor, c.Head); i <= max(c.Anchor, c.Head); i++ {
			if line := a.cursorLineAt(i); line.old > 0 && line.new > 0 {
				selected[line.new] = true
			}
		}
	}
	near := func(r LineRange, number int) bool {
		return r.valid() && number >= r.Start-anchorContextLines && number <= r.End+anchorContextLines
	}
	return func(line DiffLine) bool {
		if selected[line.NewLine] {
			return true
		}
		for _, anchor := range ranges {
			// Unchanged lines have both numbers, so either side keeps them.
			old, new := anchor.Ranges()
			if near(old, line.OldLine) || near(new, line.NewLine) {
				return true
			}
		}
		return false
	}
}

func unchangedView(file *DiffFile, lines []string, comparing bool) *DiffFile {
	header := fmt.Sprintf("No changes in this snapshot · %s", lineCount(len(lines)))
	if comparing {
		header = fmt.Sprintf("No changes since the earlier snapshot · %s", lineCount(len(lines)))
	}
	hunk := DiffHunk{Header: header, OldStart: 1, OldCount: len(lines), NewStart: 1, NewCount: len(lines)}
	for i, line := range lines {
		hunk.Lines = append(hunk.Lines, DiffLine{Kind: DiffLineContext, Content: line, OldLine: i + 1, NewLine: i + 1})
	}
	view := *file
	view.Hunks = []DiffHunk{hunk}
	return &view
}
func lineCount(n int) string {
	switch n {
	case 0:
		return "empty file"
	case 1:
		return "1 line"
	}
	return fmt.Sprintf("%d lines", n)
}

// expandedView regroups aligned lines into display hunks. Every line of the
// diff's own hunks is visible; an unchanged line outside them is visible when
// its gap is open, the whole file is shown, or a comment is attached near it.
// With nothing expanded, the view is exactly the captured diff.
func expandedView(file *DiffFile, segments []alignedSegment, whole bool, open func(int) bool, keep func(DiffLine) bool) *DiffFile {
	view := *file
	view.Hunks = nil
	var current *DiffHunk
	origHeader, origLen := "", 0
	hidden, hiddenGap, lastOld, lastNew := 0, 0, 0, 0
	flush := func() {
		if current == nil {
			return
		}
		if origHeader == "" || len(current.Lines) != origLen {
			current.Header = fmt.Sprintf("@@ -%d,%d +%d,%d @@%s", current.OldStart, current.OldCount, current.NewStart, current.NewCount, hunkSection(origHeader))
		} else {
			current.Header = origHeader
		}
		view.Hunks = append(view.Hunks, *current)
		current = nil
	}
	add := func(line DiffLine) {
		if current == nil {
			current = &DiffHunk{OldStart: max(line.OldLine, lastOld), NewStart: max(line.NewLine, lastNew)}
			if hidden > 0 {
				current.Gap, current.Hidden = hiddenGap+1, hidden
			}
			hidden, origHeader, origLen = 0, "", 0
		}
		current.Lines = append(current.Lines, line)
		if line.OldLine > 0 {
			current.OldCount++
			lastOld = line.OldLine
		}
		if line.NewLine > 0 {
			current.NewCount++
			lastNew = line.NewLine
		}
	}
	for _, segment := range segments {
		if segment.Gap < 0 {
			for i, line := range segment.Lines {
				starts := current == nil && i == 0
				add(line)
				if starts {
					origHeader, origLen = segment.Header, len(segment.Lines)
				}
			}
			continue
		}
		for _, line := range segment.Lines {
			if whole || open(segment.Gap) || keep(line) {
				add(line)
				continue
			}
			flush()
			hidden++
			hiddenGap = segment.Gap
			lastOld, lastNew = line.OldLine, line.NewLine
		}
	}
	flush()
	if hidden > 0 {
		view.Hunks = append(view.Hunks, DiffHunk{Gap: hiddenGap + 1, Hidden: hidden, Trailing: true})
	}
	for i, hunk := range view.Hunks {
		if hunk.Hidden == 0 {
			continue
		}
		show := fmt.Sprintf("↕ Show %s", lineCount(hunk.Hidden))
		if hunk.Trailing {
			view.Hunks[i].Header = show + " to the end of the file"
		} else {
			view.Hunks[i].Header = show + " · " + hunk.Header
		}
	}
	return &view
}

// hunkSection is the enclosing-function text Git appends after a hunk range.
func hunkSection(header string) string {
	if i := strings.Index(header, " @@"); strings.HasPrefix(header, "@@ ") && i >= 0 {
		return header[i+3:]
	}
	return ""
}
