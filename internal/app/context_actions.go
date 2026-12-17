package app

import (
	"fmt"
	"strings"
	"time"

	t "github.com/darrenburns/terma"
)

func (a *Aside) expandGap(gap int) {
	if a.editing.Peek() {
		return
	}
	key := a.viewKey(a.active)
	if a.openGaps[key] == nil {
		a.openGaps[key] = map[int]bool{}
	}
	a.openGaps[key][gap] = true
	a.renderActive(true)
	a.bump()
}

// toggleWholeFile switches between the whole file and only the changes (plus
// any context a comment needs). Collapsing also closes individually opened gaps.
func (a *Aside) toggleWholeFile() {
	if a.editing.Peek() {
		return
	}
	file := a.files[a.active]
	if file == nil {
		return
	}
	if !a.wholeFile[a.active] {
		if a.async() && a.largeDiffHidden(file) && !file.IsBinary && file.Note == "" {
			a.showLargeDiff(a.active)
			a.wholeFile[a.active] = true
			a.renderActive(true)
			a.bump()
			return
		}
		if _, _, err := a.displayTexts(file); err != nil || file.IsBinary || file.Note != "" {
			reason := "binary file"
			if err != nil {
				reason = strings.TrimPrefix(err.Error(), "full text unavailable: ")
				if a.review.Source == "worktree" && strings.Contains(reason, "predates") {
					reason += " · ^r recaptures"
				}
			} else if file.Note != "" {
				reason = file.Note
			}
			a.notifyWarning("Whole file unavailable · " + reason)
			return
		}
		a.wholeFile[a.active] = true
		a.showLargeDiff(a.active)
		a.notifyInfo("Showing the whole file · z shows only the changes")
	} else {
		delete(a.wholeFile, a.active)
		delete(a.openGaps, a.viewKey(a.active))
		a.notifyInfo("Showing the changes · z shows the whole file")
		a.resetScroll()
	}
	a.renderActive(true)
	a.bump()
}

// resetScroll is for a document that got shorter or was replaced: the old
// offset may be past its end. Start at the top, or at the active comment.
func (a *Aside) resetScroll() {
	a.scroll.Offset.Set(0)
	if a.activeThread != "" {
		a.scrollToThread(a.activeThread)
	}
}

// comparison diffs the earlier snapshot against the current one, once.
func (a *Aside) comparison() (*DiffDocument, error) {
	key := a.compareFrom + ">" + a.review.Current
	if doc, ok := a.comparisons[key]; ok {
		return doc, nil
	}
	doc, err := compareSnapshots(a.store, a.review, a.compareFrom, a.review.Current)
	if err != nil {
		return nil, err
	}
	a.comparisons[key] = doc
	return doc, nil
}

func (a *Aside) toggleCompare() {
	if a.editing.Peek() {
		return
	}
	if a.comparingFrom != "" {
		a.cancelComparison()
		a.bump()
		return
	}
	if a.compareFrom != "" {
		a.compareFrom = ""
		a.resetScroll()
		a.rebuildFiles()
		a.bump()
		return
	}
	previous := a.turnBaselineSnapshot()
	if previous == "" {
		a.notifyInfo("No earlier snapshot yet · press ^r after changes to capture one")
		return
	}
	a.compareWith(previous)
}

// snapshotRound returns the 1-based round number of snapshot id in r.History.
func snapshotRound(r *Review, id string) int {
	if r == nil || id == "" {
		return 1
	}
	for i, hist := range r.History {
		if hist == id {
			return i + 1
		}
	}
	if len(r.History) > 0 {
		return len(r.History)
	}
	return 1
}

// A queued preference write may not have reached disk yet. Use the pin
// selected by this pane immediately, including in a racing incoming round.
func (a *Aside) reviewedSnapshot(id string) string {
	if !a.async() {
		return a.store.LoadReviewUIState(id).LastReviewedSnapshot
	}
	return a.lastReviewed
}

// turnBaselineSnapshot prefers the snapshot Darren last submitted feedback on
// (so multi-push agent turns diff as one round), falling back to the previous
// snapshot in history.
func (a *Aside) turnBaselineSnapshot() string {
	if a.review == nil {
		return ""
	}
	if a.roundBanner != nil && a.roundBanner.FromSnapshot != "" && a.roundBanner.FromSnapshot != a.review.Current {
		if _, ok := a.review.Snapshots[a.roundBanner.FromSnapshot]; ok {
			return a.roundBanner.FromSnapshot
		}
	}
	if pinned := a.reviewedSnapshot(a.review.ID); pinned != "" && pinned != a.review.Current {
		if _, ok := a.review.Snapshots[pinned]; ok {
			return pinned
		}
	}
	return previousSnapshot(a.review)
}

type selectionState struct {
	path         string
	track        DiffSelectionTrack
	start, end   DiffSelectionPoint
	anchor, head int
	selected     bool
}

func (a *Aside) currentSelection() selectionState {
	track, start, end, ok := a.normalizedFileSelection()
	anchor, head, cursor := a.cursorRows()
	return selectionState{a.active, track, start, end, anchor, head, ok || cursor}
}

func (a *Aside) cancelComparison() {
	a.compareID++
	a.comparingFrom = ""
}

func (a *Aside) compareWith(id string) {
	a.cancelComparison()
	if id == a.review.Current {
		return
	}
	key := id + ">" + a.review.Current
	if !a.async() {
		a.applyCompare(id)
		return
	}
	if _, cached := a.comparisons[key]; cached {
		a.applyCompare(id)
		return
	}
	a.comparingFrom = id
	a.compareSelection = a.currentSelection()
	seq := a.compareID
	review := a.review
	current := review.Current
	store := a.store
	go func() {
		doc, err := compareSnapshots(store, review, id, current)
		a.dispatch(func() {
			a.finishCompare(seq, review.ID, id, current, doc, err)
		})
	}()
}

func (a *Aside) finishCompare(seq uint64, reviewID, id, current string, doc *DiffDocument, err error) {
	if seq != a.compareID || a.review.ID != reviewID {
		return
	}
	a.comparingFrom = ""
	if a.review.Current != current {
		if !a.isComposingOrSelecting() {
			a.compareWith(id)
		}
		return
	}
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	a.comparisons[id+">"+current] = doc
	if a.editing.Peek() || a.writing != nil || a.selectionDragging() || a.currentSelection() != a.compareSelection {
		return
	}
	a.applyCompare(id)
}

func (a *Aside) applyCompare(id string) {
	a.compareFrom = id
	a.resetScroll()
	a.rebuildFiles()
	if a.compareFrom == "" {
		return // rebuildFiles reported why the comparison failed
	}
	if len(a.paths) == 0 {
		a.notifyInfo(fmt.Sprintf("No changes since %s · s returns to the review", snapshotLabel(a.review.Snapshots[id])))
	}
	a.bump()
}

// snapshotLabel names a snapshot by its ID prefix and capture time.
func snapshotLabel(snap ReviewSnapshot) string {
	if when := capturedTime(snap); when != "" {
		return "snapshot " + shortID(snap.ID) + " (" + when + ")"
	}
	return "snapshot " + shortID(snap.ID)
}
func capturedTime(snap ReviewSnapshot) string {
	captured, err := time.Parse(time.RFC3339, snap.Captured)
	if err != nil {
		return ""
	}
	local := captured.Local()
	if y, m, d := local.Date(); y == time.Now().Year() && m == time.Now().Month() && d == time.Now().Day() {
		return local.Format("15:04")
	}
	return local.Format("Jan 2 15:04")
}

func (a *Aside) snapshotItems() []t.CommandPaletteItem {
	var items []t.CommandPaletteItem
	for _, id := range earlierSnapshots(a.review) {
		snap := a.review.Snapshots[id]
		comments := 0
		for _, thread := range a.review.Threads {
			if thread.Anchor.Snapshot == id {
				comments++
			}
		}
		// Everything goes in the label: Terma's palette clips labels that share
		// a row with a hint.
		label := "snapshot " + shortID(id)
		if a.review.IsPR() {
			label = fmt.Sprintf("Round %d · %s", snapshotRound(a.review, id), shortID(id))
		}
		if when := capturedTime(snap); when != "" {
			label += " · " + when
		}
		label += " · " + commentCountLabel(comments)
		id := id
		items = append(items, t.CommandPaletteItem{Label: label, FilterText: id + " " + label, Action: a.paletteAction(func() { a.compareWith(id) })})
	}
	return items
}
