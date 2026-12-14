package app

import (
	"fmt"
	t "github.com/darrenburns/terma"
	"strings"
)

type browsePosition struct{ Y int }
type browsePositionKey struct {
	Path string
	Mode DiffLayoutMode
	Wrap bool
}

func (a *Aside) rememberPosition() {
	if a.active != "" {
		a.positions[a.positionKey()] = browsePosition{Y: a.scroll.Offset.Peek()}
	}
}
func (a *Aside) positionKey() browsePositionKey {
	return browsePositionKey{a.active, a.mode.Peek(), a.hardWrap.Peek()}
}
func (a *Aside) restorePosition(fallback int) {
	if p, ok := a.positions[a.positionKey()]; ok {
		fallback = p.Y
	}
	a.scroll.Offset.Set(fallback)
}
const (
	narrowSplitSidebarHideWidth = 104
	minSplitViewerWidth         = 80
	narrowSplitToastMessage     = "Split view needs 80+ cols · showing unified"
)

func (a *Aside) wantsNarrowSplitFallback() bool {
	termW := a.termWidth.Peek()
	return termW > 0 && termW < minSplitViewerWidth
}

func (a *Aside) showNarrowSplitToast() {
	a.dismissNarrowSplitToast()
	a.narrowSplitToastID = a.notify(t.ToastInfo, narrowSplitToastMessage)
}

func (a *Aside) dismissNarrowSplitToast() {
	if a.narrowSplitToastID != 0 && a.toasts != nil {
		a.toasts.Dismiss(a.narrowSplitToastID)
		a.narrowSplitToastID = 0
	}
	if a.status.Peek() == narrowSplitToastMessage {
		a.status.Set("")
	}
}

func (a *Aside) syncNarrowSplitFallback() {
	if a.mode.Peek() != DiffLayoutSideBySide {
		return
	}
	wantFallback := a.wantsNarrowSplitFallback()
	if wantFallback == a.narrowSplitFallback {
		return
	}
	a.narrowSplitFallback = wantFallback
	a.resectionActive(true)
	if wantFallback {
		a.showNarrowSplitToast()
	} else {
		a.dismissNarrowSplitToast()
	}
	a.bump()
}

func (a *Aside) toggleLayout() {
	a.clearOverscroll()
	a.pendingScrollToBottom = false
	a.rememberPosition()
	y := a.scroll.Offset.Peek()
	anchor, hasAnchor := a.topVisibleSourceLine()
	nextMode := DiffLayoutSideBySide
	if a.mode.Peek() == DiffLayoutSideBySide {
		nextMode = DiffLayoutUnified
	}
	a.mode.Set(nextMode)

	termW := a.termWidth.Peek()
	if nextMode == DiffLayoutSideBySide {
		if termW > 0 && termW < narrowSplitSidebarHideWidth && a.sidebarVisible.Peek() {
			a.sidebarVisible.Set(false)
			a.sidebarAutoHidden = true
		}
		// Use the same terminal-width rule as reviewViewport.OnLayout so the
		// toggle never announces a unified fallback that layout immediately lifts.
		if a.wantsNarrowSplitFallback() {
			a.narrowSplitFallback = true
			a.showNarrowSplitToast()
		} else {
			a.narrowSplitFallback = false
			a.dismissNarrowSplitToast()
			if a.sidebarAutoHidden {
				a.notifyInfo("Split view · sidebar hidden (b)")
			}
		}
	} else {
		a.narrowSplitFallback = false
		a.dismissNarrowSplitToast()
		if a.sidebarAutoHidden {
			a.sidebarAutoHidden = false
			a.sidebarVisible.Set(true)
		}
	}

	a.resectionActive(false)
	if hasAnchor {
		a.pendingAnchorScroll = &anchor
	} else {
		a.restorePosition(y)
	}
	a.bump()
}
func (a *Aside) toggleWrap() {
	a.clearOverscroll()
	a.pendingScrollToBottom = false
	a.rememberPosition()
	y := a.scroll.Offset.Peek()
	anchor, hasAnchor := a.topVisibleSourceLine()
	a.hardWrap.Update(func(v bool) bool { return !v })
	if hasAnchor {
		a.pendingAnchorScroll = &anchor
	} else {
		a.restorePosition(y)
	}
	if a.hardWrap.Peek() {
		a.notifyInfo("Line wrap on")
	} else {
		a.notifyInfo("Line wrap off · left/right to scroll")
	}
	a.bump()
}
// bump re-renders after a handler changed state. The overview card's row lists
// derive from that state, so they are refreshed here rather than in Build.
func (a *Aside) bump() {
	a.syncOverviewLists()
	a.syncAwaitingShimmer()
	a.syncRefreshShimmer()
	a.version.Update(func(v int) int { return v + 1 })
}
func (a *Aside) toggleSidebar() {
	a.sidebarAutoHidden = false
	a.sidebarVisible.Update(func(v bool) bool { return !v })
	if !a.sidebarVisible.Peek() {
		if a.editing.Peek() {
			t.RequestFocus(editorID)
		} else {
			t.RequestFocus(viewerScrollID)
		}
	}
}
func (a *Aside) openFilter() {
	a.sidebarVisible.Set(true)
	a.filtering.Set(true)
	t.RequestFocus(filterID)
}
func (a *Aside) clearFilter() {
	a.filter.SetText("")
	a.filtering.Set(false)
	a.onFilterChange()
	t.RequestFocus(filesTreeID)
}
func (a *Aside) escape() {
	if a.cancelDiscard() {
		return
	}
	// A prompt that was left open without the keyboard closes first.
	if a.searching.Peek() {
		a.closeDiffSearch()
		return
	}
	if a.jumping.Peek() {
		a.closeJumpToLine()
		return
	}
	a.filtering.Set(false)
	if a.filter.GetText() != "" {
		a.clearFilter()
		return
	}
	a.cursor = nil
	a.clearSelection()
}
func (a *Aside) copySelectionOrPath() {
	text := ""
	label := "Selected code"
	if !a.showingOverview() {
		text = a.selectedText()
	}
	if text == "" {
		switch {
		case a.active != "":
			text, label = a.active, "File path"
		case a.activeDir != "":
			text, label = a.activeDir+"/", "Directory path"
		case a.review != nil && a.review.IsPR() && a.review.PR != nil && a.review.PR.URL != "":
			text, label = a.review.PR.URL, "PR URL"
		case a.review != nil && a.review.Repo != "":
			text, label = a.review.Repo, "Repository path"
		}
	}
	if text == "" {
		return
	}
	if err := a.copyFeedback(text); err != nil {
		a.notifyError(err.Error())
		return
	}
	a.notifySuccess(label + " copied")
}
func (a *Aside) scrollHorizontal(delta int) bool {
	if a.hardWrap.Peek() {
		return false
	}
	// Share one file-wide horizontal scroll offset and max scroll across all
	// comment-split code sections so scrolling right then left never drifts.
	mode := a.displayMode()
	hideSigns := a.hideSigns.Peek()
	maxScrollX := 0
	current := 0
	hasSection := false
	for _, section := range a.sections {
		state := section.Code
		if state == nil {
			continue
		}
		if !hasSection {
			current = state.ScrollX.Peek()
			hasSection = true
		}
		d := DiffView{State: state, LayoutMode: mode, HideChangeSigns: hideSigns}
		if m := state.MaxScrollX(d.currentSelectionGutterWidth()); m > maxScrollX {
			maxScrollX = m
		}
	}
	if !hasSection {
		return false
	}
	next := clampInt(current+delta, 0, maxScrollX)
	moved := false
	for _, section := range a.sections {
		if section.Code == nil {
			continue
		}
		if section.Code.ScrollX.Peek() != next {
			section.Code.ScrollX.Set(next)
			moved = true
		}
	}
	return moved
}
func (a *Aside) cycleIntraline() { a.intra = (a.intra + 1) % 3; a.bump() }
func (a *Aside) shiftSplit(delta float64) {
	a.diffRatio.Set(clampSideBySideSplitRatio(a.diffRatio.Peek() + delta))
}
func (a *Aside) markSeen() {
	if a.active == "" && a.activeDir != "" {
		a.toggleDirSeen(a.activeDir)
		return
	}
	if file := a.files[a.active]; file != nil {
		if a.isSeen(a.active) {
			delete(a.seen, a.active)
		} else {
			a.seen[a.active] = a.fingerprint(file)
			a.playCue(seenCue, a.active)
		}
		_ = a.store.SaveSeenFiles(a.review.ID, a.seen)
		a.bump()
	}
}
func fileFingerprint(file *DiffFile) string { return digest(fmt.Sprintf("%#v", *file)) }

// fingerprint memoizes fileFingerprint. Seen marks are checked for every tree
// row on every frame, and formatting a large diff each time stalls the UI.
// Parsed files are never mutated; a new diff brings new *DiffFile values.
func (a *Aside) fingerprint(file *DiffFile) string {
	if a.fingerprints == nil {
		a.fingerprints = map[*DiffFile]string{}
	}
	sum, ok := a.fingerprints[file]
	if !ok {
		sum = fileFingerprint(file)
		a.fingerprints[file] = sum
	}
	return sum
}
func (a *Aside) isSeen(path string) bool {
	file, marked := a.files[path], a.seen[path]
	return file != nil && marked != "" && marked == a.fingerprint(file)
}
func (a *Aside) clearSeen() {
	a.seen = map[string]string{}
	_ = a.store.SaveSeenFiles(a.review.ID, a.seen)
	a.bump()
}
func (a *Aside) nextUnseenFile() {
	if len(a.paths) == 0 {
		return
	}
	if a.active == "" && a.activeDir != "" {
		for _, p := range a.dirFilePaths(a.activeDir) {
			if !a.isSeen(p) {
				a.selectFile(p)
				return
			}
		}
	}
	start := 0
	for i, p := range a.paths {
		if p == a.active {
			start = (i + 1) % len(a.paths)
			break
		}
	}
	for offset := 0; offset < len(a.paths); offset++ {
		idx := (start + offset) % len(a.paths)
		p := a.paths[idx]
		if !a.isSeen(p) {
			a.selectFile(p)
			return
		}
	}
	a.notifySuccess("All files marked seen")
}
func (a *Aside) toggleIgnoreWhitespace() {
	if a.editing.Peek() {
		return
	}
	a.ignoreWhitespace.Update(func(v bool) bool { return !v })
	a.rebuildFiles()
	if a.ignoreWhitespace.Peek() {
		a.notifyInfo("Ignoring whitespace changes (-w)")
	} else {
		a.notifyInfo("Showing all whitespace changes")
	}
	a.bump()
}
func (a *Aside) toggleHideResolved() {
	if a.editing.Peek() {
		return
	}
	a.hideResolved.Update(func(v bool) bool { return !v })
	a.syncReviewNavigator()
	a.persistUIPrefs()
	if a.hideResolved.Peek() {
		a.notifyInfo("Hiding resolved comments in navigator and [/]")
	} else {
		a.notifyInfo("Showing resolved comments")
	}
	a.bump()
}
func (a *Aside) persistUIPrefs() {
	prefs := uiPrefs{
		SidebarRatio:     a.split.DividerPosition.Peek(),
		ReviewSplitRatio: a.reviewSplit.DividerPosition.Peek(),
		HideResolved:     a.hideResolved.Peek(),
	}
	if prefs == a.lastSavedPrefs {
		return
	}
	a.lastSavedPrefs = prefs
	_ = a.store.SaveUIPrefs(prefs)
}
func (a *Aside) saveCurrentDefaults() {
	sidebar := a.sidebarVisible.Peek()
	symbols := !a.hideSigns.Peek()
	wrap := a.hardWrap.Peek()
	ignoreWS := a.ignoreWhitespace.Peek()
	view := "unified"
	if a.mode.Peek() == DiffLayoutSideBySide {
		view = "split"
	}
	theme := t.CurrentThemeName()
	sidebarGradient := a.sidebarGradient.Peek()
	intra := "background"
	switch a.intra {
	case IntralineStyleModeUnderline:
		intra = "underline"
	case IntralineStyleModeOff:
		intra = "off"
	}
	cfg := startupConfig{
		Sidebar:          &sidebar,
		SidebarGradient:  &sidebarGradient,
		ShowSymbols:      &symbols,
		Wrap:             &wrap,
		IgnoreWhitespace: &ignoreWS,
		View:             &view,
		Theme:            &theme,
		IntralineStyle:   &intra,
	}
	if err := saveStartupConfig(a.configPath, cfg); err != nil {
		a.notifyError("Could not save defaults: " + err.Error())
		return
	}
	a.notifySuccess("Saved view settings to " + a.configPath)
}
func (a *Aside) seenProgress() (seen, total int) {
	for _, path := range a.paths {
		total++
		if a.isSeen(path) {
			seen++
		}
	}
	return
}
func (a *Aside) browseKeybinds() []t.Keybind {
	return []t.Keybind{
		{Key: "ctrl+p", Name: "Commands", Action: a.openPalette},
		{Key: "t", Name: "Themes", Hidden: true, Action: a.openThemes},
		{Key: "b", Name: "Toggle sidebar", Hidden: true, Action: a.toggleSidebar},
		{Key: "w", Name: "Toggle line wrap", Hidden: true, Action: a.toggleWrap},
		{Key: "i", Name: "Intraline style", Hidden: true, Action: a.cycleIntraline},
		{Key: "y", Name: "Copy selection/path", Hidden: true, Action: a.copySelectionOrPath},
		{Key: "m", Name: "Mark file seen", Hidden: true, Action: a.markSeen},
		{Key: "M", Name: "Clear seen marks", Hidden: true, Action: a.clearSeen},
		{Key: "ctrl+j", Name: "Next file", Hidden: true, Action: func() { a.nextFile(1) }},
		{Key: "ctrl+k", Name: "Previous file", Hidden: true, Action: func() { a.nextFile(-1) }},
		{Key: "J", Name: "Down ten lines", Hidden: true, Action: func() { a.scroll.ScrollDown(10) }},
		{Key: "K", Name: "Up ten lines", Hidden: true, Action: func() { a.scroll.ScrollUp(10) }},
		{Key: "ctrl+h", Name: "Shift split left", Hidden: true, Action: func() { a.shiftSplit(-.05) }},
		{Key: "ctrl+l", Name: "Shift split right", Hidden: true, Action: func() { a.shiftSplit(.05) }},
		{Key: "d", Name: "Resize sidebar", Hidden: true, Action: func() { a.sidebarVisible.Set(true); a.dividerActive.Set(true); t.RequestFocus("aside-split") }},
	}
}
func themeDisplayName(name string) string {
	parts := strings.Split(name, "-")
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}
