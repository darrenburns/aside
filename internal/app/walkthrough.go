package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	t "github.com/darrenburns/terma"
)

// WalkthroughStep names one ordered stop in a ReviewWalkthrough.
// Its ThreadID always refers to a submitted ReviewThread in the same review.
type WalkthroughStep struct {
	ThreadID string `json:"thread_id"`
	Title    string `json:"title,omitempty"`
}

// ReviewWalkthrough is an ordered reading guide over threads in one snapshot.
type ReviewWalkthrough struct {
	ID       string            `json:"id"`
	Key      string            `json:"key"`
	Snapshot string            `json:"snapshot"`
	Author   string            `json:"author"`
	Title    string            `json:"title,omitempty"`
	Summary  string            `json:"summary,omitempty"`
	Steps    []WalkthroughStep `json:"steps"`
	Revision int               `json:"revision"`
	Updated  time.Time         `json:"updated,omitzero"`
}

// WalkthroughInput wraps a publish call's annotations into an ordered walkthrough
// in the exact slice order they are supplied.
type WalkthroughInput struct {
	// Key makes an agent's walkthrough retry idempotent within this review.
	Key     string `json:"key" jsonschema:"stable key for idempotent retries within this review"`
	Title   string `json:"title,omitempty" jsonschema:"short one-line heading shown in Aside's Walkthrough tab"`
	Summary string `json:"summary,omitempty" jsonschema:"optional brief overview of the walkthrough"`
}

type navTabKind int

const (
	navTabComments navTabKind = iota
	navTabWalkthrough
)

func validateWalkthroughInput(wt *WalkthroughInput) error {
	if wt == nil {
		return nil
	}
	if wt.Key == "" || len(wt.Key) > 200 {
		return errors.New("walkthrough needs a stable key of at most 200 bytes")
	}
	if len(wt.Title) > 200 || strings.ContainsAny(wt.Title, "\r\n\x1b") {
		return errors.New("walkthrough title must be at most 200 bytes on one line")
	}
	if len(wt.Summary) > 4000 {
		return errors.New("walkthrough summary must be at most 4000 bytes")
	}
	return nil
}

func validateStepTitle(title string) error {
	if len(title) > 160 || strings.ContainsAny(title, "\r\n\x1b") {
		return errors.New("annotation title must be at most 160 bytes on one line")
	}
	return nil
}

func validateReviewWalkthroughs(r *Review, validThreads map[string]bool) error {
	seenWT := map[string]bool{}
	for _, w := range r.Walkthroughs {
		if !reviewIDPattern.MatchString(w.ID) || seenWT[w.ID] {
			return errors.New("invalid walkthrough data")
		}
		if _, ok := r.Snapshots[w.Snapshot]; !ok {
			return errors.New("invalid walkthrough snapshot")
		}
		if len(w.Steps) == 0 {
			return errors.New("walkthrough must contain at least one step")
		}
		seenStep := map[string]bool{}
		for _, step := range w.Steps {
			if !validThreads[step.ThreadID] || seenStep[step.ThreadID] {
				return errors.New("invalid walkthrough step data")
			}
			seenStep[step.ThreadID] = true
		}
		seenWT[w.ID] = true
	}
	return nil
}

func walkthroughEqual(a, b ReviewWalkthrough) bool {
	return a.ID == b.ID &&
		a.Key == b.Key &&
		a.Snapshot == b.Snapshot &&
		a.Author == b.Author &&
		a.Title == b.Title &&
		a.Summary == b.Summary &&
		slices.Equal(a.Steps, b.Steps)
}

// threadHasHumanReply reports whether the local user started, replied to, or
// reopened this thread (including local drafts).
func threadHasHumanReply(thread ReviewThread) bool {
	if !thread.Submitted || thread.PendingReopen {
		return true
	}
	for _, m := range thread.Messages {
		if m.Author == localUser {
			return true
		}
	}
	return false
}

// isUntouchedGuideThread reports whether thread is an agent explanation that
// exists solely as a walkthrough stop without any human reply. Findings and any
// walkthrough step the user replied to are actionable review threads instead.
func isUntouchedGuideThread(r *Review, thread ReviewThread) bool {
	if r == nil || len(r.Walkthroughs) == 0 || thread.Kind != "explanation" {
		return false
	}
	if threadHasHumanReply(thread) {
		return false
	}
	for _, w := range r.Walkthroughs {
		for _, step := range w.Steps {
			if step.ThreadID == thread.ID {
				return true
			}
		}
	}
	return false
}

func walkthroughByID(r *Review, id string) (*ReviewWalkthrough, bool) {
	if r == nil || id == "" {
		return nil, false
	}
	for i := range r.Walkthroughs {
		if r.Walkthroughs[i].ID == id {
			return &r.Walkthroughs[i], true
		}
	}
	return nil, false
}

func walkthroughStepForThread(w *ReviewWalkthrough, threadID string) (int, WalkthroughStep, bool) {
	if w == nil || threadID == "" {
		return -1, WalkthroughStep{}, false
	}
	for i, step := range w.Steps {
		if step.ThreadID == threadID {
			return i, step, true
		}
	}
	return -1, WalkthroughStep{}, false
}

func walkthroughHasThread(w *ReviewWalkthrough, threadID string) bool {
	_, _, ok := walkthroughStepForThread(w, threadID)
	return ok
}

func walkthroughDisplayTitle(r *Review, w ReviewWalkthrough) string {
	if title := strings.TrimSpace(w.Title); title != "" {
		return singleLine(title)
	}
	if r != nil && r.IsPR() && w.Snapshot != "" {
		return fmt.Sprintf("Round %d walkthrough", snapshotRound(r, w.Snapshot))
	}
	return "Walkthrough"
}

func walkthroughSnapshotLabel(r *Review, snapshotID string) string {
	if r != nil && r.IsPR() {
		return fmt.Sprintf("Round %d", snapshotRound(r, snapshotID))
	}
	return "snapshot " + shortID(snapshotID)
}

func walkthroughStepLabel(step WalkthroughStep, thread ReviewThread) string {
	if title := strings.TrimSpace(step.Title); title != "" {
		return singleLine(title)
	}
	return reviewEntrySummary(thread)
}

func snapshotOrderIndex(r *Review, snapID string) int {
	if r == nil || snapID == "" {
		return -1
	}
	for i := len(r.History) - 1; i >= 0; i-- {
		if r.History[i] == snapID {
			return i
		}
	}
	return -1
}

func walkthroughAllStepsDone(r *Review, wt ReviewWalkthrough, done map[string]map[string]bool) bool {
	if len(wt.Steps) == 0 {
		return false
	}
	byID := make(map[string]ReviewThread, len(r.Threads))
	for _, th := range r.Threads {
		byID[th.ID] = th
	}
	checked := done[wt.ID]
	for _, step := range wt.Steps {
		th, ok := byID[step.ThreadID]
		if !ok {
			continue
		}
		if isUntouchedGuideThread(r, th) {
			if !checked[step.ThreadID] {
				return false
			}
		} else {
			if !(th.Submitted && th.Status == "resolved" && !th.PendingReopen) {
				return false
			}
		}
	}
	return true
}

func shouldAutoFoldWalkthrough(r *Review, wt ReviewWalkthrough, st reviewUIState, done map[string]map[string]bool) bool {
	if st.DismissedWalkthroughs[wt.ID] {
		return true
	}
	if r == nil || wt.Snapshot == r.Current {
		return false
	}
	if st.LastReviewedSnapshot != "" {
		if st.LastReviewedSnapshot == wt.Snapshot {
			return true
		}
		if wtIdx, revIdx := snapshotOrderIndex(r, wt.Snapshot), snapshotOrderIndex(r, st.LastReviewedSnapshot); wtIdx >= 0 && revIdx >= wtIdx {
			return true
		}
	}
	return walkthroughAllStepsDone(r, wt, done)
}

// --- Aside workspace & UI helpers ---

func (a *Aside) hasWalkthroughs() bool {
	return a.review != nil && len(a.review.Walkthroughs) > 0
}

func (a *Aside) activeWalkthrough() *ReviewWalkthrough {
	if !a.hasWalkthroughs() {
		return nil
	}
	if w, ok := walkthroughByID(a.review, a.activeWalkthroughID); ok {
		return w
	}
	return &a.review.Walkthroughs[len(a.review.Walkthroughs)-1]
}

func (a *Aside) walkthroughVisible() bool {
	return a.activeWalkthrough() != nil && !a.walkthroughHidden
}

func (a *Aside) isWalkthroughStepDone(w *ReviewWalkthrough, thread ReviewThread) bool {
	if w == nil {
		return false
	}
	if isUntouchedGuideThread(a.review, thread) {
		return a.walkthroughDone[w.ID][thread.ID]
	}
	return thread.Submitted && thread.Status == "resolved" && !thread.PendingReopen
}

func (a *Aside) walkthroughProgress(w *ReviewWalkthrough) (done, total int) {
	if w == nil || a.review == nil {
		return 0, 0
	}
	byID := make(map[string]ReviewThread, len(a.review.Threads))
	for _, th := range a.review.Threads {
		byID[th.ID] = th
	}
	for _, step := range w.Steps {
		th, ok := byID[step.ThreadID]
		if !ok {
			continue
		}
		total++
		if a.isWalkthroughStepDone(w, th) {
			done++
		}
	}
	return done, total
}

func (a *Aside) walkthroughUnreadCount(w *ReviewWalkthrough) int {
	if w == nil || a.review == nil {
		return 0
	}
	byID := make(map[string]ReviewThread, len(a.review.Threads))
	for _, th := range a.review.Threads {
		byID[th.ID] = th
	}
	unread := 0
	for _, step := range w.Steps {
		if th, ok := byID[step.ThreadID]; ok && a.isThreadUnread(th) {
			unread++
		}
	}
	return unread
}

// isThreadVisibleInDiff reports whether thread's inline card, gutter rails,
// and context lines should be shown in the diff. Untouched walkthrough
// explanations are only shown while their walkthrough is active and visible;
// findings, feedback, and replied walkthrough steps always stay visible.
func (a *Aside) isThreadVisibleInDiff(thread ReviewThread) bool {
	if !isUntouchedGuideThread(a.review, thread) {
		return true
	}
	w := a.activeWalkthrough()
	return w != nil && !a.walkthroughHidden && walkthroughHasThread(w, thread.ID)
}

func (a *Aside) activeWalkthroughStepInfo(threadID string) (index, total int, step WalkthroughStep, wt *ReviewWalkthrough, ok bool) {
	w := a.activeWalkthrough()
	if w == nil || a.walkthroughHidden {
		return -1, 0, WalkthroughStep{}, nil, false
	}
	idx, st, found := walkthroughStepForThread(w, threadID)
	if !found {
		return -1, 0, WalkthroughStep{}, nil, false
	}
	return idx, len(w.Steps), st, w, true
}

func (a *Aside) anyWalkthroughStepInfo(threadID string) (index, total int, step WalkthroughStep, wt *ReviewWalkthrough, ok bool) {
	if w := a.activeWalkthrough(); w != nil {
		if idx, st, found := walkthroughStepForThread(w, threadID); found {
			return idx, len(w.Steps), st, w, true
		}
	}
	if a.review == nil {
		return -1, 0, WalkthroughStep{}, nil, false
	}
	for i := len(a.review.Walkthroughs) - 1; i >= 0; i-- {
		w := &a.review.Walkthroughs[i]
		if idx, st, found := walkthroughStepForThread(w, threadID); found {
			return idx, len(w.Steps), st, w, true
		}
	}
	return -1, 0, WalkthroughStep{}, nil, false
}

func (a *Aside) initWalkthroughWorkspace(w *workspace, st reviewUIState) {
	w.dismissedWalkthroughs = map[string]bool{}
	for id, v := range st.DismissedWalkthroughs {
		if v {
			w.dismissedWalkthroughs[id] = true
		}
	}
	w.walkthroughDone = map[string]map[string]bool{}
	for wtID, steps := range st.WalkthroughDone {
		copied := map[string]bool{}
		for tid, v := range steps {
			if v {
				copied[tid] = true
			}
		}
		if len(copied) > 0 {
			w.walkthroughDone[wtID] = copied
		}
	}
	w.activeWalkthroughID = st.ActiveWalkthrough
	w.latestWalkthroughID = st.LatestWalkthrough
	w.walkthroughHidden = st.WalkthroughHidden
	w.navTab = navTabComments

	if w.review == nil || len(w.review.Walkthroughs) == 0 {
		w.activeWalkthroughID = ""
		w.walkthroughHidden = false
		return
	}
	newest := w.review.Walkthroughs[len(w.review.Walkthroughs)-1]
	if newest.ID != w.latestWalkthroughID {
		w.activeWalkthroughID = newest.ID
		w.latestWalkthroughID = newest.ID
		w.walkthroughHidden = shouldAutoFoldWalkthrough(w.review, newest, st, w.walkthroughDone)
		if !w.walkthroughHidden {
			delete(w.dismissedWalkthroughs, newest.ID)
			w.navTab = navTabWalkthrough
		}
		return
	}
	if _, ok := walkthroughByID(w.review, w.activeWalkthroughID); !ok {
		w.activeWalkthroughID = newest.ID
	}
	if wt, ok := walkthroughByID(w.review, w.activeWalkthroughID); ok && !w.walkthroughHidden {
		if shouldAutoFoldWalkthrough(w.review, *wt, st, w.walkthroughDone) {
			w.walkthroughHidden = true
		}
	}
	if !w.walkthroughHidden {
		w.navTab = navTabWalkthrough
	}
}

func (a *Aside) syncWalkthroughOnApply(prevSnapshot string) {
	if !a.hasWalkthroughs() {
		a.activeWalkthroughID = ""
		a.latestWalkthroughID = ""
		a.walkthroughHidden = false
		a.navTab = navTabComments
		return
	}
	newest := a.review.Walkthroughs[len(a.review.Walkthroughs)-1]
	changed := false
	if newest.ID != a.latestWalkthroughID {
		a.activeWalkthroughID = newest.ID
		a.latestWalkthroughID = newest.ID
		a.walkthroughHidden = false
		if a.dismissedWalkthroughs == nil {
			a.dismissedWalkthroughs = map[string]bool{}
		}
		delete(a.dismissedWalkthroughs, newest.ID)
		a.navTab = navTabWalkthrough
		changed = true
	} else if prevSnapshot != "" && prevSnapshot != a.review.Current {
		st := a.store.LoadReviewUIState(a.review.ID)
		if wt := a.activeWalkthrough(); wt != nil && !a.walkthroughHidden && shouldAutoFoldWalkthrough(a.review, *wt, st, a.walkthroughDone) {
			a.walkthroughHidden = true
			a.navTab = navTabComments
			changed = true
		}
	}
	if _, ok := walkthroughByID(a.review, a.activeWalkthroughID); !ok {
		a.activeWalkthroughID = newest.ID
		changed = true
	}
	if a.walkthroughHidden && a.navTab == navTabWalkthrough {
		a.navTab = navTabComments
	}
	if a.activeThread != "" {
		if th, ok := a.threadData(a.activeThread); !ok || !a.isThreadVisibleInDiff(th) {
			a.activeThread = ""
		}
	}
	if changed {
		a.persistWalkthroughState()
	}
}

func (a *Aside) persistWalkthroughState() {
	if a.review == nil || a.review.ID == "" {
		return
	}
	activeID := a.activeWalkthroughID
	latestID := a.latestWalkthroughID
	hidden := a.walkthroughHidden
	var dismissed map[string]bool
	if len(a.dismissedWalkthroughs) > 0 {
		dismissed = make(map[string]bool, len(a.dismissedWalkthroughs))
		for k, v := range a.dismissedWalkthroughs {
			if v {
				dismissed[k] = true
			}
		}
	}
	var done map[string]map[string]bool
	if len(a.walkthroughDone) > 0 {
		done = make(map[string]map[string]bool, len(a.walkthroughDone))
		for wtID, steps := range a.walkthroughDone {
			if len(steps) == 0 {
				continue
			}
			copied := make(map[string]bool, len(steps))
			for tid, v := range steps {
				if v {
					copied[tid] = true
				}
			}
			if len(copied) > 0 {
				done[wtID] = copied
			}
		}
	}
	_ = a.store.UpdateReviewUIState(a.review.ID, func(st *reviewUIState) {
		st.ActiveWalkthrough = activeID
		st.LatestWalkthrough = latestID
		st.WalkthroughHidden = hidden
		st.DismissedWalkthroughs = dismissed
		st.WalkthroughDone = done
	})
}

func (a *Aside) refreshDiffForWalkthroughChange() {
	if a.review == nil {
		return
	}
	if a.activeThread != "" {
		if th, ok := a.threadData(a.activeThread); !ok || !a.isThreadVisibleInDiff(th) {
			a.activeThread = ""
		}
	}
	needRebuild := false
	for _, thread := range a.review.Threads {
		if a.isThreadVisibleInDiff(thread) && a.files[thread.Anchor.Path] == nil {
			needRebuild = true
			break
		}
	}
	if !needRebuild && !a.allFiles.Peek() {
		for _, file := range a.files {
			if len(file.Hunks) == 0 && !file.IsBinary && file.Note == "" {
				needRebuild = true
				break
			}
		}
	}
	switch {
	case needRebuild:
		a.rebuildFiles()
	case a.active == "":
		a.syncReviewNavigator()
	case a.keptLinesSignature(a.active) == a.renderedKeepSig:
		a.resectionActive(true)
	default:
		a.renderActive(true)
	}
	a.bump()
}

func (a *Aside) setNavTab(tab navTabKind) {
	if a.editing.Peek() {
		return
	}
	if !a.hasWalkthroughs() {
		a.navTab = navTabComments
		return
	}
	visibilityChanged := false
	if tab == navTabWalkthrough && a.walkthroughHidden {
		a.walkthroughHidden = false
		if w := a.activeWalkthrough(); w != nil && a.dismissedWalkthroughs != nil {
			delete(a.dismissedWalkthroughs, w.ID)
		}
		a.persistWalkthroughState()
		visibilityChanged = true
	}
	if a.navTab == tab && !visibilityChanged {
		return
	}
	a.navTab = tab
	if visibilityChanged {
		a.refreshDiffForWalkthroughChange()
		return
	}
	a.syncReviewNavigator()
	a.bump()
}

func (a *Aside) toggleNavTab() {
	if !a.hasWalkthroughs() {
		a.status.Set("No walkthrough in this review")
		return
	}
	if a.navTab == navTabWalkthrough && !a.walkthroughHidden {
		a.setNavTab(navTabComments)
		a.status.Set("Comments tab")
		return
	}
	a.setNavTab(navTabWalkthrough)
	if w := a.activeWalkthrough(); w != nil {
		a.status.Set("Walkthrough · " + walkthroughDisplayTitle(a.review, *w))
	}
}

func (a *Aside) hideWalkthrough() {
	if a.editing.Peek() || !a.hasWalkthroughs() {
		return
	}
	w := a.activeWalkthrough()
	a.walkthroughHidden = true
	if w != nil {
		if a.dismissedWalkthroughs == nil {
			a.dismissedWalkthroughs = map[string]bool{}
		}
		a.dismissedWalkthroughs[w.ID] = true
	}
	a.navTab = navTabComments
	a.persistWalkthroughState()
	a.refreshDiffForWalkthroughChange()
	a.status.Set("Walkthrough hidden · T or Walkthrough tab restores it")
}

func (a *Aside) showWalkthrough() {
	if a.editing.Peek() || !a.hasWalkthroughs() {
		return
	}
	a.setNavTab(navTabWalkthrough)
	if w := a.activeWalkthrough(); w != nil {
		a.status.Set("Showing walkthrough · " + walkthroughDisplayTitle(a.review, *w))
	}
}

func (a *Aside) selectWalkthrough(id string) {
	if a.editing.Peek() || a.review == nil {
		return
	}
	w, ok := walkthroughByID(a.review, id)
	if !ok {
		return
	}
	a.activeWalkthroughID = w.ID
	a.walkthroughHidden = false
	if a.dismissedWalkthroughs != nil {
		delete(a.dismissedWalkthroughs, w.ID)
	}
	a.navTab = navTabWalkthrough
	a.persistWalkthroughState()
	a.refreshDiffForWalkthroughChange()
	a.startWalkthrough()
}

func (a *Aside) startWalkthrough() {
	if a.editing.Peek() {
		return
	}
	w := a.activeWalkthrough()
	if w == nil {
		a.status.Set("No walkthrough in this review")
		return
	}
	if a.walkthroughHidden || a.navTab != navTabWalkthrough {
		a.setNavTab(navTabWalkthrough)
	}
	steps := a.walkthroughThreads()
	if len(steps) == 0 {
		return
	}
	target := steps[0]
	for _, thread := range steps {
		if !a.isWalkthroughStepDone(w, thread) {
			target = thread
			break
		}
	}
	a.selectReviewEntry(target)
	if !a.editing.Peek() {
		t.RequestFocus(viewerScrollID)
	}
}

func (a *Aside) toggleWalkthroughStepDone(thread ReviewThread) {
	w := a.activeWalkthrough()
	if w == nil {
		return
	}
	idx, _, ok := walkthroughStepForThread(w, thread.ID)
	if !ok {
		return
	}
	a.cursor = nil
	a.clearSelection()
	a.markThreadRead(thread.ID)
	if a.walkthroughDone == nil {
		a.walkthroughDone = map[string]map[string]bool{}
	}
	if a.walkthroughDone[w.ID] == nil {
		a.walkthroughDone[w.ID] = map[string]bool{}
	}
	if a.walkthroughDone[w.ID][thread.ID] {
		delete(a.walkthroughDone[w.ID], thread.ID)
		a.expandedResolved[thread.ID] = true
		a.persistWalkthroughState()
		a.syncReviewNavigator()
		a.bump()
		a.status.Set(fmt.Sprintf("Step %d/%d marked unread", idx+1, len(w.Steps)))
		return
	}
	a.walkthroughDone[w.ID][thread.ID] = true
	delete(a.expandedResolved, thread.ID)
	a.persistWalkthroughState()
	a.syncReviewNavigator()
	a.bump()
	if idx+1 < len(w.Steps) {
		a.status.Set(fmt.Sprintf("Step %d/%d marked done · ] next step", idx+1, len(w.Steps)))
	} else {
		a.status.Set(fmt.Sprintf("Step %d/%d marked done · walkthrough complete", idx+1, len(w.Steps)))
	}
}

func (a *Aside) walkthroughItems() []t.CommandPaletteItem {
	if !a.hasWalkthroughs() {
		return nil
	}
	active := a.activeWalkthrough()
	items := make([]t.CommandPaletteItem, 0, len(a.review.Walkthroughs))
	for i := len(a.review.Walkthroughs) - 1; i >= 0; i-- {
		w := a.review.Walkthroughs[i]
		done, total := a.walkthroughProgress(&w)
		label := walkthroughDisplayTitle(a.review, w)
		parts := []string{fmt.Sprintf("%d/%d done", done, total)}
		if w.Snapshot != a.review.Current {
			parts = append(parts, walkthroughSnapshotLabel(a.review, w.Snapshot))
		}
		if active != nil && w.ID == active.ID {
			if a.walkthroughHidden {
				parts = append(parts, "hidden")
			} else {
				parts = append(parts, "active")
			}
		}
		id := w.ID
		items = append(items, t.CommandPaletteItem{
			Label:      label,
			Hint:       strings.Join(parts, " · "),
			FilterText: label + " " + w.Key + " " + strings.Join(parts, " "),
			Action:     a.paletteAction(func() { a.selectWalkthrough(id) }),
		})
	}
	return items
}

func (a *Aside) openWalkthroughPicker() {
	items := a.walkthroughItems()
	if len(items) == 0 {
		a.status.Set("No walkthroughs in this review")
		return
	}
	if !a.palette.Visible.Peek() {
		a.openPalette()
	}
	a.palette.PushLevel("Walkthroughs", items)
	a.palette.CurrentLevel().FilterState.Mode.Set(t.FilterFuzzy)
	t.RequestFocus(paletteID + "-input")
}
