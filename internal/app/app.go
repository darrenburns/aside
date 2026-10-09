package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	t "github.com/darrenburns/terma"
)

type DiffLayoutMode int

const (
	DiffLayoutUnified DiffLayoutMode = iota
	DiffLayoutSideBySide
)

type AsideInitialState struct {
	LayoutMode      DiffLayoutMode
	ThemeName       string
	IntralineStyle  IntralineStyleMode
	HideSidebar     bool
	NoWrap          bool
	HideChangeSigns bool
}

func DefaultAsideInitialState() AsideInitialState {
	return AsideInitialState{ThemeName: t.ThemeNameObsidianTide}
}
func normalizeAsideInitialState(s AsideInitialState) AsideInitialState {
	if s.LayoutMode != DiffLayoutUnified && s.LayoutMode != DiffLayoutSideBySide {
		s.LayoutMode = DiffLayoutUnified
	}
	if _, err := parseThemeName(s.ThemeName); err != nil {
		s.ThemeName = t.ThemeNameObsidianTide
	}
	if s.IntralineStyle < 0 || s.IntralineStyle > IntralineStyleModeOff {
		s.IntralineStyle = IntralineStyleModeBackground
	}
	return s
}

// The inline editor either starts a comment beneath the selected code, or
// works inside the active thread's card.
type composeMode int

const (
	composeNew composeMode = iota
	composeReply
	composeEdit
)

const (
	filesTreeID        = "aside-files"
	viewerID           = "aside-diff"
	viewerScrollID     = "aside-scroll"
	viewerScrollViewID = "aside-scroll-view"
	editorID           = "aside-comment"
	filterID           = "aside-filter"
)

// Aside is the shell: layout, appearance, palettes, and the set of open
// worktree workspaces. The active workspace is embedded, so browsing and review
// code reads the current worktree's state directly.
type Aside struct {
	*workspace
	workspaces map[string]*workspace // Loaded workspaces by review ID.

	palette            *t.CommandPaletteState
	switcher           *t.CommandPaletteState
	themeBeforePreview string
	hardWrap           t.Signal[bool]
	hideSigns          t.Signal[bool]
	sidebarVisible     t.Signal[bool]
	dividerActive      t.Signal[bool]
	dividerHovered     t.Signal[bool]
	diffRatio          t.Signal[float64]
	store              ReviewStore
	split              *t.SplitPaneState
	version            t.Signal[int]
	mode               t.Signal[DiffLayoutMode]
	status             t.Signal[string]
	intra              IntralineStyleMode
	copyFeedback       func(string) error

	worktrees []worktreeEntry // Latest discovery results, most urgent first.
	loading   string          // Review ID being captured for a switch.
	watchedID atomic.Pointer[string]

	reviewSplit         *t.SplitPaneState
	reviewDividerActive t.Signal[bool]

	reviewViewportWidth  int
	reviewViewportHeight int
}

// workspace holds everything that belongs to one review: its files, cursor,
// scroll positions, seen marks, filter, and any comment being composed.
type workspace struct {
	review       *Review
	meta         worktreeEntry // Zero for PR, range, and saved reviews.
	tree         *t.TreeState[DiffTreeNodeData]
	treeScroll   *t.ScrollState
	scroll       *t.ScrollState
	view         *DiffViewState
	editor       *t.TextAreaState
	filter       *t.TextInputState
	editing      t.Signal[bool]
	filtering    t.Signal[bool]
	allFiles     t.Signal[bool]
	positions    map[browsePositionKey]browsePosition
	seen         map[string]string
	fingerprints map[*DiffFile]string // Cached per parsed file; cleared on rebuild.
	files        map[string]*DiffFile
	paths        []string
	treePaths    map[string][]int
	active       string
	activeThread string
	pending      ReviewAnchor
	compose      composeMode
	discarding   string

	// Full-file context and snapshot comparison (see context_view.go).
	texts         map[string]textResult
	lineMaps      map[string]lineMap
	wholeFile     map[string]bool
	shownLarge    map[string]bool // Large diffs opened despite largeDiffLines.
	openGaps      map[string]map[int]bool
	compareFrom   string
	comparisons   map[string]*DiffDocument
	sections      []reviewSection
	threadBounds  map[string]t.Rect
	codeBounds    map[*DiffViewState]t.Rect
	pendingScroll string

	// Keyboard navigation over the whole active file (see diff_cursor.go).
	cursor              *diffCursor
	lineCursor          bool
	pendingCursorReveal bool
	fileUnified         *RenderedFile
	fileSplit           *SideBySideRenderedFile

	reviewList          *t.ListState[ReviewThread]
	reviewListScroll    *t.ScrollState
	reviewContentHeight int
	captured            string // Worktree fingerprint when the snapshot was captured.
}

func NewAside(store ReviewStore, r *Review, initial AsideInitialState) *Aside {
	a := &Aside{store: store, workspaces: map[string]*workspace{}, split: t.NewSplitPaneState(.25), version: t.NewSignal(0), mode: t.NewSignal(initial.LayoutMode), status: t.NewSignal("j/k hunks · Enter lines · select, then c to comment"), intra: initial.IntralineStyle, copyFeedback: copyToClipboard, diffRatio: t.NewSignal(.5)}
	a.reviewSplit = t.NewSplitPaneState(.55)
	a.reviewDividerActive = t.NewSignal(false)
	a.hardWrap = t.NewSignal(!initial.NoWrap)
	a.hideSigns = t.NewSignal(initial.HideChangeSigns)
	a.sidebarVisible = t.NewSignal(!initial.HideSidebar)
	a.dividerActive, a.dividerHovered = t.NewSignal(false), t.NewSignal(false)
	a.palette = t.NewCommandPaletteState("Commands", nil)
	a.switcher = t.NewCommandPaletteState("Worktrees", nil)
	a.activate(a.newWorkspace(r))
	a.rebuildFiles()
	return a
}
func (a *Aside) newWorkspace(r *Review) *workspace {
	w := &workspace{review: r, tree: t.NewTreeState[DiffTreeNodeData](nil), treeScroll: t.NewScrollState(), scroll: t.NewScrollState(), view: NewDiffViewState(nil), editor: t.NewTextAreaState(""), filter: t.NewTextInputState(""), editing: t.NewSignal(false), filtering: t.NewSignal(false), allFiles: t.NewSignal(false)}
	w.reviewList = t.NewListState[ReviewThread](nil)
	w.reviewListScroll = t.NewScrollState()
	w.positions, w.seen = map[browsePositionKey]browsePosition{}, map[string]string{}
	w.texts, w.wholeFile, w.openGaps, w.comparisons = map[string]textResult{}, map[string]bool{}, map[string]map[int]bool{}, map[string]*DiffDocument{}
	w.lineMaps, w.shownLarge = map[string]lineMap{}, map[string]bool{}
	w.scroll.OnScrollLeft = func(n int) bool { return a.scrollHorizontal(-n) }
	w.scroll.OnScrollRight = a.scrollHorizontal
	a.workspaces[r.ID] = w
	return w
}

// activate makes w the embedded workspace and points store polling at it.
func (a *Aside) activate(w *workspace) {
	a.workspace = w
	id := w.review.ID
	a.watchedID.Store(&id)
}
func singleLine(s string) string {
	return strings.NewReplacer("\n", "↵", "\r", "", "\t", "⇥").Replace(safeText(s))
}
func safeText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return '�'
		}
		return r
	}, s)
}
func (a *Aside) apply(r *Review) {
	a.review = r
	a.markRead()
	if thread, ok := a.threadData(a.discarding); !ok || thread.Submitted {
		a.discarding = ""
	}
	a.rebuildFiles()
	a.version.Update(func(v int) int { return v + 1 })
}
func (a *Aside) rebuildFiles() {
	snapshot := a.review.Snapshots[a.review.Current]
	doc, err := snapshotDocument(snapshot)
	if err != nil {
		a.status.Set(err.Error())
		return
	}
	if a.compareFrom != "" {
		compared, err := a.comparison()
		if err != nil {
			a.compareFrom = ""
			a.status.Set(err.Error())
		} else {
			doc = compared
		}
	}
	a.forgetFailedMappings()
	a.files, a.fingerprints = map[string]*DiffFile{}, nil
	for _, file := range doc.Files {
		a.files[file.DisplayPath] = file
	}
	if a.allFiles.Peek() {
		for _, path := range snapshot.Files {
			if a.files[path] == nil {
				a.files[path] = &DiffFile{DisplayPath: path}
			}
		}
	}
	// Keep outdated threads reachable even after a file disappears from the diff.
	for _, thread := range a.review.Threads {
		p := thread.Anchor.Path
		if a.files[p] == nil {
			a.files[p] = &DiffFile{DisplayPath: p}
		}
	}
	var files []*DiffFile
	query := strings.ToLower(a.filter.GetText())
	for path, file := range a.files {
		if query == "" || t.MatchString(path, query, t.FilterOptions{Mode: t.FilterFuzzy}).Matched {
			files = append(files, file)
		}
	}
	roots, paths, ordered := buildDiffTree(files)
	a.tree.Nodes.Set(roots)
	a.treePaths = paths
	a.paths = ordered
	if _, ok := paths[a.active]; !ok {
		a.active = ""
		if len(ordered) > 0 {
			a.active = ordered[0]
		}
	}
	if p, ok := paths[a.active]; ok {
		a.tree.CursorPath.Set(p)
	} else {
		a.tree.CursorPath.Set([]int{})
	}
	a.renderActive(true)
}
func (a *Aside) renderActive(preserve bool) {
	y := a.scroll.Offset.Peek()
	file := a.files[a.active]
	if file == nil {
		u := buildMetaRenderedFile("Aside", []string{"No files in this view.", "Press r to refresh, / to filter, or a to browse all files."})
		a.setSections(u, buildSideBySideFromRendered(u))
		return
	}
	var unified *RenderedFile
	var split *SideBySideRenderedFile
	if view, message := a.viewFile(file); view != nil {
		unified = buildRenderedFileWithIntraline(view, true)
		split = buildSideBySideRenderedFile(view)
	} else {
		unified = buildMetaRenderedFile(file.DisplayPath, message)
		split = buildSideBySideFromRendered(unified)
	}
	a.setSections(unified, split)
	if preserve {
		a.scroll.Offset.Set(y)
	} else {
		a.scroll.Offset.Set(0)
	}
}
func (a *Aside) selectFile(path string) {
	if a.editing.Peek() {
		if p, ok := a.treePaths[a.active]; ok {
			a.tree.CursorPath.Set(p)
		}
		return
	}
	if path == a.active {
		return
	}
	a.rememberPosition()
	a.active = path
	a.activeThread = ""
	if p, ok := a.treePaths[path]; ok {
		a.tree.CursorPath.Set(p)
	}
	a.renderActive(false)
	a.restorePosition(0)
	a.version.Update(func(v int) int { return v + 1 })
}
func (a *Aside) nextFile(delta int) {
	if len(a.paths) == 0 {
		return
	}
	i := 0
	for n, p := range a.paths {
		if p == a.active {
			i = n
			break
		}
	}
	a.selectFile(a.paths[(i+delta+len(a.paths))%len(a.paths)])
}
func (a *Aside) Keybinds() []t.Keybind {
	if a.palette.Visible.Get() || a.switcher.Visible.Get() {
		return nil
	}
	// Switching keeps a draft or filter in its own workspace for your return.
	switchKey := t.Keybind{Key: "ctrl+r", Name: "Worktrees", Action: a.openSwitcher}
	if a.editing.Get() || a.filtering.Get() {
		return []t.Keybind{switchKey}
	}
	return append(a.browseKeybinds(), append([]t.Keybind{switchKey}, []t.Keybind{
		{Key: "q", Name: "Quit", Action: t.Quit},
		{Key: "escape", Name: "Clear selection", Hidden: true, Action: a.escape},
		{Key: "c", Name: "Comment", Action: a.beginComment},
		{Key: "f", Name: "Copy feedback", Action: a.exportFeedback},
		{Key: "r", Name: "Refresh", Action: a.refresh},
		{Key: "v", Name: "Split/unified", Hidden: true, Action: a.toggleLayout},
		{Key: "n", Name: "Next file", Hidden: true, Action: func() { a.nextFile(1) }},
		{Key: "p", Name: "Previous file", Hidden: true, Action: func() { a.nextFile(-1) }},
		{Key: "/", Name: "Filter", Action: a.openFilter},
		{Key: "a", Name: "All/changed files", Hidden: true, Action: a.toggleAllFiles},
		{Key: "]", Name: "Next comment", Hidden: true, Action: func() { a.nextThread(1) }},
		{Key: "[", Name: "Previous comment", Hidden: true, Action: func() { a.nextThread(-1) }},
		{Key: "o", Name: "Review navigator", Hidden: true, Action: a.focusReviewNavigator},
		{Key: "e", Name: "Reply or edit draft", Hidden: true, Action: a.replyOrEdit},
		{Key: "x", Name: "Resolve or discard draft", Hidden: true, Action: a.resolveOrDiscard},
		{Key: "z", Name: "Whole file", Hidden: true, Action: a.toggleWholeFile},
		{Key: "s", Name: "Compare with previous snapshot", Hidden: true, Action: a.toggleCompare},
	}...)...)
}
func (a *Aside) selectionAnchor() (ReviewAnchor, error) {
	track, start, end, ok := a.view.normalizedSelection()
	if !ok {
		return ReviewAnchor{}, fmt.Errorf("Select lines with the mouse or keyboard first")
	}
	// Ending at column zero excludes the last line, except for a single click.
	last := end.Row
	if track != DiffSelectionTrackLines && last > start.Row && end.Grapheme == 0 {
		last--
	}
	var old, new LineRange
	removed, added := false, false
	include := func(r *LineRange, number int) {
		if number <= 0 {
			return
		}
		if r.Start == 0 || number < r.Start {
			r.Start = number
		}
		if number > r.End {
			r.End = number
		}
	}
	unified := track == DiffSelectionTrackUnified || (track == DiffSelectionTrackLines && a.mode.Peek() == DiffLayoutUnified)
	if unified {
		r := a.view.Rendered.Peek()
		for i := start.Row; i <= last && i < len(r.Lines); i++ {
			line := r.Lines[i]
			include(&old, line.OldLine)
			include(&new, line.NewLine)
			removed = removed || line.Kind == RenderedLineRemove
			added = added || line.Kind == RenderedLineAdd
		}
	} else {
		r := a.view.SideBySide.Peek()
		for i := start.Row; i <= last && i < len(r.Rows); i++ {
			row := r.Rows[i]
			if row.Left != nil && track != DiffSelectionTrackRight {
				include(&old, row.Left.LineNumber)
				removed = removed || row.Left.Kind == RenderedLineRemove
			}
			if row.Right != nil && track != DiffSelectionTrackLeft {
				include(&new, row.Right.LineNumber)
				added = added || row.Right.Kind == RenderedLineAdd
			}
		}
	}
	snapshot := a.review.Snapshots[a.review.Current]
	text := func(side string) ([]string, error) {
		file := a.sideText(a.review.Current, a.active, side)
		return file.lines, file.err
	}
	switch {
	case !old.valid() && !new.valid():
		return ReviewAnchor{}, fmt.Errorf("Select code, rather than a header or comment")
	case a.compareFrom != "":
		// The old side here is an earlier snapshot, not this review's base.
		if !new.valid() {
			return ReviewAnchor{}, fmt.Errorf("Comments attach to the current version; select the new side")
		}
		return anchorFor(snapshot, a.active, "new", new.Start, new.End, fileText(text).side("new"))
	case removed && added:
		// The selection spans a change: anchor both sides of it.
		return anchorForRanges(snapshot, a.active, old, new, text)
	case removed || !new.valid():
		// Removed and context lines all exist on the old side.
		return anchorFor(snapshot, a.active, "old", old.Start, old.End, fileText(text).side("old"))
	}
	return anchorFor(snapshot, a.active, "new", new.Start, new.End, fileText(text).side("new"))
}
func (a *Aside) beginComment() {
	anchor, err := a.selectionAnchor()
	if err != nil {
		a.status.Set(err.Error())
		return
	}
	a.pending = anchor
	a.compose = composeNew
	a.discarding = ""
	a.status.Set("")
	a.editor.SetText("")
	a.editing.Set(true)
	a.renderActive(true)
	a.pendingScroll = editorID
	a.version.Update(func(v int) int { return v + 1 })
	t.RequestFocus(editorID)
}
func (a *Aside) cancelComment() {
	a.status.Set("")
	if a.compose == composeEdit {
		a.status.Set("Edit cancelled · draft unchanged")
	}
	a.editing.Set(false)
	a.pendingScroll = ""
	a.renderActive(true)
	a.version.Update(func(v int) int { return v + 1 })
	t.RequestFocus(viewerScrollID)
}
func (a *Aside) saveComment() {
	var r *Review
	var err error
	switch a.compose {
	case composeReply:
		r, err = a.store.Reply(a.review.ID, a.activeThread, localUser, a.editor.GetText())
	case composeEdit:
		if strings.TrimSpace(a.editor.GetText()) == "" {
			a.status.Set("Comment is empty · Esc keeps the draft, x discards it")
			return
		}
		r, err = a.store.EditDraft(a.review.ID, a.activeThread, a.editor.GetText())
	default:
		input := annotationFor(a.pending)
		input.Key, input.Kind, input.Body = fmt.Sprintf("draft-%d", time.Now().UnixNano()), "feedback", a.editor.GetText()
		r, err = a.store.Publish(a.review.ID, localUser, []AnnotationInput{input}, false)
	}
	if err != nil {
		a.status.Set(err.Error())
		return
	}
	a.editing.Set(false)
	if a.compose == composeNew && len(r.Threads) > 0 {
		a.activeThread = r.Threads[len(r.Threads)-1].ID
	}
	a.apply(r)
	a.scrollToThread(a.activeThread)
	switch a.compose {
	case composeReply:
		a.status.Set("Reply saved to thread")
	case composeEdit:
		a.status.Set("Draft updated · f submits and copies feedback")
	default:
		a.status.Set("Saved locally · f submits and copies feedback")
	}
	t.RequestFocus(viewerScrollID)
}
func (a *Aside) exportFeedback() {
	r, err := a.store.Submit(a.review.ID)
	if err != nil {
		a.status.Set(err.Error())
		return
	}
	a.apply(r)
	if err = a.copyFeedback(feedbackMarkdown(r, 0)); err != nil {
		a.status.Set("Feedback submitted · " + err.Error())
		return
	}
	a.status.Set("Feedback submitted · copied for your agent (also available via aside review feedback)")
}

// nextThread follows the review navigator's order: by file, then by line.
// Without a selected comment it starts from the file on screen.
func (a *Aside) nextThread(delta int) {
	threads := a.navigatorThreads()
	if len(threads) == 0 {
		a.status.Set("No comments yet")
		return
	}
	i := -1
	for n, thread := range threads {
		if thread.ID == a.activeThread {
			i = n
		}
	}
	if i >= 0 {
		i = (i + delta + len(threads)) % len(threads)
	} else {
		current := a.fileRank(a.active)
		i = 0
		if delta < 0 {
			i = len(threads) - 1
		}
		for n, thread := range threads {
			rank := a.fileRank(thread.Anchor.Path)
			if delta > 0 && rank >= current {
				i = n
				break
			}
			if delta < 0 && rank <= current {
				i = n
			}
		}
	}
	thread := threads[i]
	if _, visible := a.treePaths[thread.Anchor.Path]; !visible {
		a.filter.SetText("")
		a.rebuildFiles()
	}
	a.selectFile(thread.Anchor.Path)
	a.focusComment(thread.ID)
}
func (a *Aside) scrollToThread(id string) {
	// Resolve after layout; card promotion and editor growth invalidate old bounds.
	a.pendingScroll = id
}

func (a *Aside) setSections(unified *RenderedFile, split *SideBySideRenderedFile) {
	a.clearSelection()
	var pending *ReviewAnchor
	if a.editing.Peek() && a.compose == composeNew {
		pending = &a.pending
	}
	a.fileUnified, a.fileSplit = unified, split
	a.sections = reviewSections(unified, split, a.review, a.active, a.mode.Peek(), pending, a.activeThread, a.cardAnchor)
	a.threadBounds = nil
	a.syncReviewNavigator()
	for _, section := range a.sections {
		if section.Code != nil {
			section.Code.SplitRatio = a.diffRatio
		}
	}
	for _, section := range a.sections {
		if section.Code != nil {
			section.Code.SplitRatio = a.diffRatio
			a.view = section.Code
			break
		}
	}
	a.applyCursor()
}

func (a *Aside) threadData(id string) (ReviewThread, bool) {
	for _, thread := range a.review.Threads {
		if thread.ID == id && id != "" {
			return thread, true
		}
	}
	return ReviewThread{}, false
}
func (a *Aside) activeThreadData() (ReviewThread, bool) { return a.threadData(a.activeThread) }

// Drafts are still the user's own text: e edits and x discards them.
// Submitted threads are shared with agents, so they take replies and resolution.
func (a *Aside) replyOrEdit() {
	if thread, ok := a.activeThreadData(); ok && !thread.Submitted {
		a.beginEditDraft()
		return
	}
	a.beginReply()
}
func (a *Aside) resolveOrDiscard() {
	if thread, ok := a.activeThreadData(); ok && !thread.Submitted {
		a.discardDraft()
		return
	}
	a.toggleResolved()
}
func (a *Aside) beginReply() {
	a.beginThreadComposer(composeReply, "")
}
func (a *Aside) beginEditDraft() {
	thread, ok := a.activeThreadData()
	if !ok || thread.Submitted {
		a.status.Set("Only drafts can be edited · e replies to submitted comments")
		return
	}
	a.beginThreadComposer(composeEdit, thread.Messages[len(thread.Messages)-1].Body)
}
func (a *Aside) beginThreadComposer(mode composeMode, text string) {
	if a.editing.Peek() {
		return
	}
	thread, ok := a.activeThreadData()
	if !ok {
		a.status.Set("Use [ or ] to select a comment first")
		return
	}
	a.pending = thread.Anchor
	a.compose = mode
	a.discarding = ""
	a.status.Set("")
	a.editor.SetText(text)
	a.editing.Set(true)
	a.renderActive(true)
	a.pendingScroll = thread.ID
	a.version.Update(func(v int) int { return v + 1 })
	t.RequestFocus(editorID)
}

// Discarding is permanent, so the first request only arms a confirmation
// inside the card. A second x (or the confirm button) removes the draft.
func (a *Aside) discardDraft() {
	thread, ok := a.activeThreadData()
	if a.editing.Peek() || !ok || thread.Submitted {
		return
	}
	if a.discarding != thread.ID {
		a.discarding = thread.ID
		a.status.Set("Discard this draft? x confirms · Esc keeps it")
		a.bump()
		t.RequestFocus("discard-confirm-" + thread.ID)
		return
	}
	r, err := a.store.DiscardDraft(a.review.ID, thread.ID)
	a.discarding = ""
	if err != nil {
		a.status.Set(err.Error())
		a.bump()
		return
	}
	a.activeThread = ""
	a.apply(r)
	a.status.Set("Draft discarded")
	t.RequestFocus(viewerScrollID)
}
func (a *Aside) cancelDiscard() bool {
	if a.discarding == "" {
		return false
	}
	a.discarding = ""
	a.status.Set("Draft kept")
	a.bump()
	t.RequestFocus(viewerScrollID)
	return true
}
func (a *Aside) toggleResolved() {
	for _, thread := range a.review.Threads {
		if thread.ID == a.activeThread {
			status := "resolved"
			if thread.Status == status {
				status = "open"
			}
			r, err := a.store.SetStatus(a.review.ID, thread.ID, status, localUser)
			if err != nil {
				a.status.Set(err.Error())
				return
			}
			a.apply(r)
			a.status.Set("Comment " + status)
			return
		}
	}
	a.status.Set("Use [ or ] to select a comment first")
}
func (a *Aside) refresh() {
	// Refresh the review store in all modes; only working changes are live.
	if !isLiveSource(a.review.Source) {
		r, err := a.store.Read(a.review.ID)
		if err != nil {
			a.status.Set(err.Error())
			return
		}
		a.apply(r)
		a.status.Set("Review reloaded (pinned snapshot)")
		return
	}
	previous := a.review.Current
	fingerprint := liveFingerprint(a.review.Repo, a.review.Source)
	r, err := openLiveReview(a.store, a.review.Repo, a.review.Source)
	if err != nil {
		a.status.Set(err.Error())
		return
	}
	a.captured = fingerprint
	a.apply(r)
	a.status.Set("Refreshed · comments on earlier snapshots are marked outdated")
	if r.Current != previous && a.compareFrom == "" {
		a.status.Set("Refreshed · s shows what changed since the previous snapshot")
	}
}

// Store polling reads in the background; every UI mutation runs on Terma's
// event loop. It never alters selection while the user is composing or dragging.
func (a *Aside) Watch(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(700 * time.Millisecond)
		defer ticker.Stop()
		// Parsing a large review is costly, so re-read only a replaced file and
		// otherwise offer the last parsed copy again. Switching worktrees
		// changes which review is watched.
		var id string
		var seen os.FileInfo
		var latest *Review
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if current := *a.watchedID.Load(); current != id {
					id, seen, latest = current, nil, nil
				}
				path, err := a.store.path(id)
				if err != nil {
					continue
				}
				info, err := os.Stat(path)
				if err != nil {
					continue
				}
				if reviewFileChanged(seen, info) {
					r, err := a.store.Read(id)
					if err != nil {
						continue
					}
					seen, latest = info, r
				}
				r := latest
				t.Dispatch(func() {
					a.receiveReview(r)
				})
			}
		}
	}()
}

// Defer incoming updates until the user finishes a selection or composition.
// Polling offers the same revision again, so no update is lost.
func (a *Aside) receiveReview(r *Review) {
	if r.ID != a.review.ID || r.Revision <= a.review.Revision || a.editing.Peek() {
		return
	}
	// A whole-line selection is restored from the cursor after the update; a
	// character selection still defers it.
	if a.view.selectionAnchor.Peek() != nil && a.view.SelectionTrack() != DiffSelectionTrackLines {
		return
	}
	if !a.cursorValid() {
		if anchor, head, ok := a.cursorRows(); ok {
			a.cursor = &diffCursor{Path: a.active, Snapshot: a.review.Current, Mode: a.mode.Peek(), Anchor: anchor, Head: head}
		}
	}
	a.apply(r)
	a.status.Set("Review updated by another client")
}
