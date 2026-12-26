package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	t "github.com/darrenburns/terma"
	"github.com/darrenburns/terma/fx"
)

type DiffLayoutMode int

const (
	DiffLayoutUnified DiffLayoutMode = iota
	DiffLayoutSideBySide
)

type AsideInitialState struct {
	LayoutMode       DiffLayoutMode
	ThemeName        string
	SidebarGradient  string
	IntralineStyle   IntralineStyleMode
	HideSidebar      bool
	NoWrap           bool
	HideChangeSigns  bool
	IgnoreWhitespace bool
	NerdFontsMode    nerdFontsMode
}

func DefaultAsideInitialState() AsideInitialState {
	return AsideInitialState{ThemeName: defaultThemeName, SidebarGradient: sidebarGradientTheme}
}
func normalizeAsideInitialState(s AsideInitialState) AsideInitialState {
	if s.LayoutMode != DiffLayoutUnified && s.LayoutMode != DiffLayoutSideBySide {
		s.LayoutMode = DiffLayoutUnified
	}
	if _, err := parseThemeName(s.ThemeName); err != nil {
		s.ThemeName = defaultThemeName
	}
	if parsed, err := parseSidebarGradient(s.SidebarGradient); err == nil {
		s.SidebarGradient = parsed
	} else {
		s.SidebarGradient = sidebarGradientTheme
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

type incomingReview struct {
	ReviewID string
	Label    string
}

// Aside is the shell: layout, appearance, palettes, and the set of open
// worktree workspaces. The active workspace is embedded, so browsing and review
// code reads the current worktree's state directly.
type Aside struct {
	*workspace
	workspaces   map[string]*workspace // Loaded workspaces by review ID.
	lexerMatches lexerMatchCache

	keepFilterOnBlur bool // The closing palette passes focus through the new filter once.

	// Syntax caches are shared by immutable content across workspaces.
	syntaxCache      map[syntaxSource][][]RenderedSegment
	syntaxCacheBytes int
	hunkSyntax       hunkSyntaxCache
	backgroundSyntax bool
	syntaxRunning    bool

	palette            *t.CommandPaletteState
	paletteNested      t.Signal[bool]
	switcher           *t.CommandPaletteState
	jump               *t.JumpState
	overview           overviewLists
	overviewStopY      map[string]int // Scroll-content row of each overview focus stop, from the last layout.
	themeBeforePreview     string
	sidebarGradient        t.Signal[string]
	sidebarGradientPreview t.Signal[string] // empty outside a palette preview
	submitSeq              uint64
	hardWrap               t.Signal[bool]
	hideSigns           t.Signal[bool]
	hideResolved        t.Signal[bool]
	ignoreWhitespace    t.Signal[bool]
	sidebarVisible      t.Signal[bool]
	dividerActive       t.Signal[bool]
	focused             t.AnySignal[t.Focusable] // Terma's focused widget, kept for Keybinds.
	diffRatio           t.Signal[float64]
	store               ReviewStore
	configPath          string
	split               *t.SplitPaneState
	version             t.Signal[int]
	mode                t.Signal[DiffLayoutMode]
	status              t.Signal[string]
	toasts              *t.ToastState
	intra               IntralineStyleMode
	copyFeedback        func(string) error
	openURL             func(string) error

	worktrees           []worktreeEntry // Latest discovery results, most urgent first.
	worktreesLoaded     bool            // True after the initial worktree/review scan finishes.
	openSwitcherOnReady bool            // Open Ctrl+T automatically after the initial scan (repo-less launch).
	switchSeq           uint64
	loading             string          // Review ID being captured for a switch.
	refreshingPR        string          // PR review ID currently refreshing in the background.
	refreshingLocal     string          // Local review ID currently refreshing asynchronously.
	watched             atomic.Pointer[Review] // Publish the ID, snapshot and revision together.
	scanRequests        chan struct{} // Coalesced switcher refresh requests.

	postToUI         func(func()) // nil for synchronous headless rendering.
	onReady          func()
	lifetime         context.Context
	closed           atomic.Bool
	writes           serialIO
	preferences      serialIO
	registry         serialIO
	helpers          serialIO
	refreshID        uint64
	compareID        uint64
	comparingFrom    string
	compareSelection selectionState

	// Host-neutral terminal integration and incoming PR queue (see control.go / host.go).
	control          *controlServer
	hostCfg          hostConfig
	host             TerminalHost
	instanceID       string
	session          string
	sessionReviewID  string
	sessionPositions map[string]string
	recentSessions   []agentSession
	selfEndpoint     HostEndpoint
	owner            HostEndpoint
	incoming         []incomingReview
	reviewSet        []worktreeEntry
	livePRs          map[string]livePRStatus
	pollingPR        bool
	ghRetryAfter     map[string]time.Time // Host-specific backoff for background checks.
	statusPoller     prStatusPoller
	autoApplyUpdates bool
	reducedMotion    bool

	reviewSplit         *t.SplitPaneState
	reviewDividerActive t.Signal[bool]

	termWidth            t.Signal[int]
	viewerWidth          t.Signal[int]
	wideViewer           t.Signal[bool]
	sidebarAutoHidden    bool
	narrowSplitFallback  bool
	lastSavedPrefs       uiPrefs
	reviewViewportWidth  int
	// awaitingShimmer animates "awaiting agent" labels; see syncAwaitingShimmer.
	awaitingShimmer *t.ShimmerState
	// refreshShimmer animates the footer "Refreshing" pill; see syncRefreshShimmer.
	refreshShimmer       *t.ShimmerState
	movePulse            movePulse
	overscroll           *fileOverscroll
	reviewViewportHeight int
}

type roundUpdateBanner struct {
	FromSnapshot string
	ToSnapshot   string
	Round        int
	Files        int
	Replies      int
}

// workspace holds everything that belongs to one review: its files, cursor,
// scroll positions, seen marks, filter, and any comment being composed.
type workspace struct {
	review        *Review
	writing       *pendingWrite
	lastSubmit    uint64
	delivery      *deliveryOutcome
	lastReviewed  string
	meta          worktreeEntry // Zero for PR, range, and saved reviews.
	roundBanner   *roundUpdateBanner
	countingRound bool
	unreadThreads map[string]int            // Per-thread unread agent revisions until visited/resolved.
	cue           localCue
	submit        *submitFeedback           // Active inline submit confirmation & effect replacing the submit CTA.
	beacon        landingBeacon
	dispatches    *fx.Cues                  // Active Ascent handoff animations per submitted thread.
	arrivals      map[string]*threadArrival // Active arrival ripple & unveil animations per thread.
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
	fileRanks    map[string]int
	treePaths    map[string][]int
	dirTreePaths map[string][]int
	active       string
	activeDir    string
	activeThread string
	pending      ReviewAnchor
	compose      composeMode
	discarding   string
	draftBase    []ReviewMessage // Original text being edited or confirmed for discard.

	// The current render's deferred highlighting, superseded on every render.
	pendingSyntax *syntaxJob

	// Full-file context and snapshot comparison (see context_view.go).
	texts         map[string]textResult
	lineMaps      map[string]lineMap
	wholeFile     map[string]bool
	shownLarge    map[string]bool // Large diffs opened despite largeDiffLines.
	openGaps      map[string]map[int]bool
	compareFrom   string
	comparisons   map[string]*DiffDocument
	binaryMeta    map[binaryKey]*binaryFileInfo
	activeBinary  *binaryFileInfo
	readingBinary bool
	sections      []reviewSection
	sectionMode   DiffLayoutMode
	threadBounds  map[string]t.Rect
	codeBounds    map[*DiffViewState]t.Rect
	pendingScroll string

	// Keyboard navigation over the whole active file (see diff_cursor.go).
	cursor              *diffCursor
	navigation          *cursorIndex
	lineCursor          bool
	pendingCursorReveal bool
	// File-wide mouse drag anchor so dragging across comment cards keeps the
	// true origin even when the drag reverses across sibling code sections.
	dragAnchorValid bool
	dragTrack       DiffSelectionTrack
	dragAnchor      DiffSelectionPoint
	fileUnified         *RenderedFile
	fileSplit           *SideBySideRenderedFile
	renderedKeepSig     string // Signature of keptLines for the currently rendered active file.
	parsedSnapshotID    string
	parsedDiffLen       int
	parsedDoc           *DiffDocument
	allFilesSnapshotID  string
	allFilesBlob        string
	allFilesCache       []string
	listingFiles        bool
	readingText         bool
	waitingForText      bool

	reviewList          *t.ListState[ReviewThread]
	reviewListScroll    *t.ScrollState
	reviewContentHeight int
	captured            string // Worktree fingerprint when the snapshot was captured.

	// Walkthrough tab and local read/hide state (see walkthrough.go).
	navTab                navTabKind
	navTabUnderline       *fx.ElasticUnderline
	activeWalkthroughID   string
	latestWalkthroughID   string
	walkthroughHidden     bool
	dismissedWalkthroughs map[string]bool
	walkthroughDone       map[string]map[string]bool

	// Resolved thread expansion, outdated-code toggle, in-diff search, jump-to-line, and scroll anchoring.
	expandedResolved    map[string]bool
	shownOutdated       map[string]bool
	diffSearch          *t.TextInputState
	searching           t.Signal[bool]
	searchMatches       []diffSearchMatch
	searchIndex         int
	jumpInput             *t.TextInputState
	jumping               t.Signal[bool]
	pendingAnchorScroll   *sourceScrollTarget
	pendingScrollToBottom bool
	footerHintsWidth      int
}

// standbyReview is the placeholder workspace used when plain `aside` is
// launched outside a git repository so the Reviews switcher can open instead
// of exiting with a git error.
func standbyReview() *Review {
	return &Review{
		Title:     "No review open",
		Snapshots: map[string]ReviewSnapshot{},
	}
}

func (a *Aside) standby() bool {
	return a.review == nil || a.review.ID == ""
}

func NewAside(store ReviewStore, r *Review, initial AsideInitialState) *Aside {
	if r == nil {
		r = standbyReview()
	}
	return newAside(store, store.preparePane(r), initial, false)
}

func newAside(store ReviewStore, pane paneReview, initial AsideInitialState, backgroundSyntax bool) *Aside {
	prefs := store.LoadUIPrefs()
	sidebarRatio := .25
	if prefs.SidebarRatio > .05 && prefs.SidebarRatio < .95 {
		sidebarRatio = prefs.SidebarRatio
	}
	reviewRatio := .55
	if prefs.ReviewSplitRatio > .05 && prefs.ReviewSplitRatio < .95 {
		reviewRatio = prefs.ReviewSplitRatio
	}
	a := &Aside{store: store, workspaces: map[string]*workspace{}, split: t.NewSplitPaneState(sidebarRatio), version: t.NewSignal(0), mode: t.NewSignal(initial.LayoutMode), status: t.NewSignal(""), intra: initial.IntralineStyle, copyFeedback: copyToClipboard, diffRatio: t.NewSignal(.5), lastSavedPrefs: uiPrefs{SidebarRatio: sidebarRatio, ReviewSplitRatio: reviewRatio, HideResolved: prefs.HideResolved}}
	a.livePRs = make(map[string]livePRStatus)
	a.reducedMotion = fx.ReducedMotionFromEnv("ASIDE_REDUCED_MOTION")
	a.backgroundSyntax = backgroundSyntax
	a.overview = newOverviewLists()
	a.toasts = t.NewToastState(t.ToastOptions{MaxVisible: 3, Timeout: 4 * time.Second})
	a.awaitingShimmer = t.NewShimmerState(2 * time.Second)
	a.refreshShimmer = t.NewShimmerState(1400 * time.Millisecond)
	a.overscroll = newFileOverscroll()
	a.reviewSplit = t.NewSplitPaneState(reviewRatio)
	a.reviewDividerActive = t.NewSignal(false)
	a.hardWrap = t.NewSignal(!initial.NoWrap)
	a.hideSigns = t.NewSignal(initial.HideChangeSigns)
	a.hideResolved = t.NewSignal(prefs.HideResolved)
	a.ignoreWhitespace = t.NewSignal(initial.IgnoreWhitespace)
	a.sidebarVisible = t.NewSignal(!initial.HideSidebar)
	sidebarGradient, err := parseSidebarGradient(initial.SidebarGradient)
	if err != nil {
		sidebarGradient = sidebarGradientTheme
	}
	a.sidebarGradient = t.NewSignal(sidebarGradient)
	a.sidebarGradientPreview = t.NewSignal("")
	a.dividerActive = t.NewSignal(false)
	a.termWidth = t.NewSignal(0)
	a.viewerWidth = t.NewSignal(0)
	a.wideViewer = t.NewSignal(false)
	a.palette = t.NewCommandPaletteState("Commands", nil)
	a.paletteNested = t.NewSignal(false)
	a.switcher = t.NewCommandPaletteState("Reviews", nil)
	a.jump = t.NewJumpState()
	a.activate(a.newWorkspace(pane))
	a.addMember(pane.review)
	a.rebuildFiles()
	a.syncOverviewLists()
	return a
}
func (a *Aside) newWorkspace(pane paneReview) *workspace {
	r := pane.review
	w := &workspace{review: r, tree: t.NewTreeState[DiffTreeNodeData](nil), treeScroll: t.NewScrollState(), scroll: t.NewScrollState(), view: NewDiffViewState(nil), editor: t.NewTextAreaState(""), filter: t.NewTextInputState(""), diffSearch: t.NewTextInputState(""), jumpInput: t.NewTextInputState(""), editing: t.NewSignal(false), filtering: t.NewSignal(false), searching: t.NewSignal(false), jumping: t.NewSignal(false), allFiles: t.NewSignal(false)}
	w.reviewList = t.NewListState[ReviewThread](nil)
	w.reviewListScroll = t.NewScrollState()
	w.navTabUnderline = a.newNavTabUnderline()
	w.positions, w.seen = map[browsePositionKey]browsePosition{}, pane.files
	w.unreadThreads = map[string]int{}
	w.dispatches = fx.NewCues(fx.DefaultAscentDuration)
	w.dispatches.SetReducedMotion(a.reducedMotion)
	w.arrivals = map[string]*threadArrival{}
	st := pane.state
	w.lastReviewed = st.LastReviewedSnapshot
	if pane.doc != nil {
		snap := r.Snapshots[r.Current]
		w.parsedSnapshotID = snap.ID + "\x00" + snap.DiffBlob
		w.parsedDiffLen = len(snap.Diff)
		w.parsedDoc = pane.doc
	}
	if len(st.UnreadThreads) > 0 {
		for tid, rev := range st.UnreadThreads {
			w.unreadThreads[tid] = rev
		}
		a.pruneWorkspaceUnreadThreads(w)
	}
	a.initWalkthroughWorkspace(w, st)
	w.expandedResolved = map[string]bool{}
	w.shownOutdated = map[string]bool{}
	w.texts, w.wholeFile, w.openGaps, w.comparisons = map[string]textResult{}, map[string]bool{}, map[string]map[int]bool{}, map[string]*DiffDocument{}
	w.lineMaps, w.shownLarge = map[string]lineMap{}, map[string]bool{}
	w.binaryMeta = map[binaryKey]*binaryFileInfo{}
	w.scroll.OnScrollUp = func(int) bool {
		if w.scroll.GetOffset() > 0 {
			a.clearOverscroll()
		}
		return false
	}
	w.scroll.OnScrollDown = func(int) bool {
		if !w.scroll.IsAtBottom() {
			a.clearOverscroll()
		}
		return false
	}
	w.scroll.OnScrollLeft = func(n int) bool { return a.scrollHorizontal(-n) }
	w.scroll.OnScrollRight = a.scrollHorizontal
	a.workspaces[r.ID] = w
	return w
}

func (a *Aside) newNavTabUnderline() *fx.ElasticUnderline {
	u := &fx.ElasticUnderline{}
	if a.reducedMotion {
		u.Duration = -1
	}
	return u
}

// displayMode is the layout actually rendered: split falls back to unified
// when the viewer pane is too narrow to show two readable columns.
func (a *Aside) displayMode() DiffLayoutMode {
	if a.mode.Peek() == DiffLayoutSideBySide && a.narrowSplitFallback {
		return DiffLayoutUnified
	}
	return a.mode.Peek()
}

// activate makes w the embedded workspace and points store polling at it.
func (a *Aside) activate(w *workspace) {
	a.cancelComparison()
	a.deactivateJump()
	a.resetOverscroll()
	if a.workspace != nil && a.navTabUnderline != nil {
		a.navTabUnderline.Stop()
	}
	a.workspace = w
	a.watched.Store(w.review)
	a.removeIncoming(w.review.ID)
	a.syncControlInfo()
}

func (a *Aside) deactivateJump() {
	if a.jump != nil {
		a.jump.Deactivate()
	}
}

func (a *Aside) activateJumpMode() {
	if a.jump == nil || a.palette.Visible.Peek() || a.switcher.Visible.Peek() {
		return
	}
	a.jump.Activate()
}

func (a *Aside) hasResolvedThreads() bool {
	if a.review == nil {
		return false
	}
	for _, thread := range a.review.Threads {
		if thread.resolvedForDisplay() {
			return true
		}
	}
	return false
}

func (a *Aside) removeIncoming(reviewID string) {
	if reviewID == "" || len(a.incoming) == 0 {
		return
	}
	kept := a.incoming[:0]
	for _, item := range a.incoming {
		if item.ReviewID != reviewID {
			kept = append(kept, item)
		}
	}
	a.incoming = kept
}

func (a *Aside) queueIncoming(r *Review) {
	if r == nil {
		return
	}
	label := r.Title
	if r.IsPR() && r.PR != nil && r.PR.Number > 0 {
		label = fmt.Sprintf("PR #%d", r.PR.Number)
	}
	for i := range a.incoming {
		if a.incoming[i].ReviewID == r.ID {
			a.incoming[i].Label = label
			return
		}
	}
	a.incoming = append(a.incoming, incomingReview{ReviewID: r.ID, Label: label})
}

func (a *Aside) syncControlInfo() {
	if a.control == nil || a.review == nil {
		return
	}
	repo := a.review.Repo
	// The switcher already discovers each checkout's Git directory off the
	// event loop. A new repo can be routed by path until that scan finishes.
	commonDir := ""
	for _, e := range a.worktrees {
		if e.Path == repo && e.commonDir != "" {
			commonDir = e.commonDir
			break
		}
	}
	reviewID := a.review.ID
	session := a.session
	ownerHost := a.owner.Host
	ownerEndpoint := a.owner.Endpoint
	server := a.control
	a.enqueue(&a.registry, func() {
		server.Update(func(info *instanceInfo) {
			info.Session = session
			info.ActiveReviewID = reviewID
			if info.Repo != repo || commonDir != "" {
				info.GitCommonDir = commonDir
			}
			info.Repo = repo
			info.OwnerHost = ownerHost
			info.OwnerEndpoint = ownerEndpoint
		})
	})
}

// WatchControl opens this instance's Unix control socket so `aside show` and
// MCP `aside_open(show: true)` can route reviews into the running UI.
func (a *Aside) WatchControl(ctx context.Context) {
	if a.store.Dir == "" {
		return
	}
	repo := ""
	reviewID := ""
	commonDir := ""
	if a.review != nil {
		repo = a.review.Repo
		reviewID = a.review.ID
		if repo != "" && !a.async() {
			commonDir, _ = gitCommonDir(repo)
		}
	}
	info := instanceInfo{
		InstanceID:     a.instanceID,
		Session:        a.session,
		Host:           a.selfEndpoint.Host,
		Endpoint:       a.selfEndpoint.Endpoint,
		OwnerHost:      a.owner.Host,
		OwnerEndpoint:  a.owner.Endpoint,
		ActiveReviewID: reviewID,
		Repo:           repo,
		GitCommonDir:   commonDir,
	}
	handle := func(req controlRequest) controlResponse {
		return a.dispatchControl(ctx, req)
	}
	a.enqueue(&a.registry, func() {
		srv, err := a.store.registerUI(ctx, info, handle)
		if err != nil {
			a.dispatch(func() {
				a.notifyError("Cannot receive reviews: " + err.Error())
			})
			return
		}
		a.dispatch(func() {
			a.control = srv
			if a.instanceID == "" {
				a.instanceID = srv.info.InstanceID
			}
			// The pane may have switched while registration was in flight.
			a.syncControlInfo()
		})
	})
}

// Both a socket request and an explicit session switch load their data on
// the caller's worker. Only pane state and ownership need the UI thread.
func (a *Aside) dispatchControl(ctx context.Context, req controlRequest) controlResponse {
	if !a.async() {
		return a.handleControlRequest(req)
	}
	deadline := time.Now().Add(2 * time.Second)
	pane, set, err := a.store.prepareControl(req, a.watched.Load())
	if err != nil {
		return controlResponse{Error: err.Error()}
	}
	done := make(chan controlResponse, 1)
	a.dispatch(func() {
		if ctx.Err() != nil || time.Now().After(deadline) {
			return
		}
		previous := a.session
		resp := a.applyControlRequest(req, pane, set)
		if previous != a.session {
			// Publish a claim before acknowledging it to a second caller.
			a.enqueue(&a.registry, func() { done <- resp })
		} else {
			done <- resp
		}
	})
	select {
	case resp := <-done:
		return resp
	case <-ctx.Done():
		return controlResponse{OK: false, Error: "aside is closing"}
	case <-time.After(time.Until(deadline)):
		return controlResponse{OK: false, Error: "aside UI busy"}
	}
}

// promptFocused reports whether a text prompt (the file filter, find in file,
// or go to line) has the keyboard, so plain browsing keys stand aside for it.
// It asks where focus is rather than whether a prompt is open: focus can leave
// an open prompt (a click or Tab elsewhere), and the keys must come back then.
func (a *Aside) promptFocused() bool {
	if !a.focused.IsValid() {
		// Not built yet: all there is to go on is which prompts are open.
		return a.filtering.Get() || a.searching.Get() || a.jumping.Get()
	}
	if widget, ok := a.focused.Peek().(t.Identifiable); ok {
		switch widget.WidgetID() {
		case filterID, diffSearchID, jumpLineID:
			return true
		}
	}
	return false
}

// promptBlurred ends a prompt's mode when its input loses the keyboard. The
// palette and the switcher only borrow focus and hand it back when they close.
func (a *Aside) promptBlurred(end func()) func() {
	return func() {
		if a.palette.Visible.Peek() || a.switcher.Visible.Peek() {
			return
		}
		end()
	}
}

func (a *Aside) isComposingOrSelecting() bool {
	return a.writing != nil || a.editing.Peek() || a.hasAnySelection() || a.selectionDragging()
}

func (a *Aside) isReadingOpenPR() bool {
	if a.review == nil || !a.review.IsPR() {
		return false
	}
	if a.review.PR == nil {
		return true
	}
	pr := a.prStatus(a.review.ID, a.review.PR)
	return pr.State != "MERGED" && pr.State != "CLOSED"
}

func (a *Aside) setOwner(owner HostEndpoint) {
	if owner == a.owner {
		return
	}
	if !a.owner.Empty() && owner != a.owner {
		a.session = ""
		a.sessionReviewID = ""
		a.reviewSet = nil
		a.incoming = nil
	}
	a.owner = owner
	a.syncControlInfo()
}

func (a *Aside) setAgentSession(id string) {
	if a.session == id {
		return
	}
	if a.session != "" && a.memberIndex(a.review.ID) >= 0 {
		if a.sessionPositions == nil {
			a.sessionPositions = make(map[string]string)
		}
		a.sessionPositions[a.session] = a.review.ID
	}
	a.session = id
	a.sessionReviewID = ""
	a.reviewSet = nil
	a.incoming = nil
	a.syncControlInfo()
}

func (a *Aside) handleControlRequest(req controlRequest) controlResponse {
	pane, set, err := a.store.prepareControl(req, a.review)
	if err != nil {
		return controlResponse{Error: err.Error()}
	}
	return a.applyControlRequest(req, pane, set)
}

func (a *Aside) applyControlRequest(req controlRequest, pane paneReview, set []*Review) controlResponse {
	switch req.Op {
	case "pair":
		if req.CallerEndpoint == "" {
			return controlResponse{OK: false, Error: "missing caller endpoint"}
		}
		a.setOwner(HostEndpoint{Host: req.CallerHost, Endpoint: req.CallerEndpoint})
		a.bump()
		return controlResponse{OK: true, Action: "paired", ReviewID: a.review.ID}
	case "show":
		r := pane.review
		caller := HostEndpoint{Host: req.CallerHost, Endpoint: req.CallerEndpoint}
		// Registry records are hints. Two agents can have discovered the
		// very same free pane, so decide ownership here on the UI thread.
		if a.session != "" && a.session != req.Session && !req.Takeover {
			return controlResponse{SessionConflict: true, Error: "pane belongs to another agent session"}
		}
		if req.Takeover && caller.Endpoint != "" {
			a.setOwner(caller)
		} else if r.IsPR() && !caller.Empty() && !a.owner.Empty() && caller != a.owner {
			return controlResponse{Error: "pane is paired with another agent"}
		}
		a.setAgentSession(req.Session)
		a.sessionReviewID = r.ID
		if len(set) > 0 {
			a.replaceSet(set)
			a.incoming = nil
		} else {
			a.addMember(r)
		}
		if a.switcher.Visible.Peek() {
			a.switcher.SetItems(a.switcherItems())
		}
		if a.review != nil && a.review.ID == r.ID {
			a.removeIncoming(r.ID)
			if r.Revision > a.review.Revision && !a.isComposingOrSelecting() {
				prevSnapshot := a.review.Current
				prevRev := a.review.Revision
				if r.IsPR() {
					a.captured = r.Snapshots[r.Current].Head
				}
				a.recordIncomingUpdate(r, prevSnapshot, prevRev)
				a.apply(r)
			}
			a.bump()
			return controlResponse{OK: true, Action: "already_open", ReviewID: r.ID}
		}
		if !req.fromPicker && (a.isComposingOrSelecting() || (!req.Force && a.isReadingOpenPR())) {
			a.queueIncoming(r)
			a.bump()
			return controlResponse{OK: true, Action: "queued", ReviewID: r.ID}
		}
		a.openPane(pane, worktreeEntry{})
		return controlResponse{OK: true, Action: "switched", ReviewID: r.ID}
	default:
		return controlResponse{OK: false, Error: fmt.Sprintf("unknown control op %q", req.Op)}
	}
}

func (a *Aside) openReviewInPlace(r *Review) {
	a.openPane(a.store.preparePane(r), worktreeEntry{})
}

func (a *Aside) openPane(pane paneReview, entry worktreeEntry) {
	r := pane.review
	if r == nil {
		return
	}
	if a.switcher.Visible.Peek() {
		a.switcher.Close()
	}
	w := a.workspaces[r.ID]
	if w == nil {
		w = a.newWorkspace(pane)
		w.captured = pane.fingerprint
		if r.IsPR() {
			w.captured = r.Snapshots[r.Current].Head
		}
		w.meta = entry
		if entry.ReviewID == "" {
			for _, e := range a.worktrees {
				if e.ReviewID == r.ID {
					w.meta = e
					break
				}
			}
		}
	}
	a.show(w, r, pane.seen)
}

func (a *Aside) notify(severity t.ToastSeverity, msg string) {
	msg = strings.TrimSpace(msg)
	a.status.Set(msg)
	if msg == "" || a.toasts == nil {
		return
	}
	a.toasts.Notify(t.Toast{Message: msg, Severity: severity})
}

func (a *Aside) notifyInfo(msg string)    { a.notify(t.ToastInfo, msg) }
func (a *Aside) notifySuccess(msg string) { a.notify(t.ToastSuccess, msg) }
func (a *Aside) notifyWarning(msg string) { a.notify(t.ToastWarning, msg) }
func (a *Aside) notifyError(msg string)   { a.notify(t.ToastError, msg) }

func (a *Aside) isRefreshingActive() bool {
	if a.review == nil || a.review.ID == "" {
		return false
	}
	return a.refreshingPR == a.review.ID || a.refreshingLocal == a.review.ID || a.listingFiles && a.allFiles.Peek()
}

func (a *Aside) syncRefreshShimmer() {
	if a.refreshShimmer == nil {
		return
	}
	active := !a.reducedMotion && a.isRefreshingActive()
	switch {
	case active && !a.refreshShimmer.IsRunning():
		a.refreshShimmer.Start()
	case !active && a.refreshShimmer.IsRunning():
		a.refreshShimmer.Stop()
	}
}

func (a *Aside) openQueuedIncoming() {
	if len(a.incoming) == 0 {
		return
	}
	if len(a.incoming) > 1 {
		a.openSwitcher()
		return
	}
	next := a.incoming[0]
	a.loadWorkspace(worktreeEntry{ReviewID: next.ReviewID}, false)
}

var singleLineReplacer = strings.NewReplacer("\n", "↵", "\r", "", "\t", "⇥")

func singleLine(s string) string {
	return singleLineReplacer.Replace(safeText(s))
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
	prevSnapshot := ""
	prevCapture := time.Time{}
	if a.review != nil {
		prevSnapshot = a.review.Current
		prevCapture = a.review.LastCapture
	}
	captureChanged := prevSnapshot != r.Current || !prevCapture.Equal(r.LastCapture)
	if captureChanged {
		a.binaryMeta = nil
	}
	a.review = r
	if a.memberIndex(r.ID) >= 0 {
		a.addMember(r)
	}
	if pendingSubmitCount(r) > 0 {
		a.clearSubmitFeedback()
	}
	a.watched.Store(r)
	a.pruneWorkspaceUnreadThreads(a.workspace)
	a.syncWalkthroughOnApply(prevSnapshot)
	a.markRead()
	if thread, ok := a.threadData(a.discarding); !ok || !slices.Equal(thread.drafts(), a.draftBase) {
		a.discarding = ""
	}
	if prevSnapshot == r.Current && a.files != nil && (a.fileUnified != nil || a.active == "") {
		// Snapshot did not change: avoid re-parsing the diff and re-lexing unless
		// a thread added a missing file path or changed which hidden lines stay visible.
		missingPath := false
		for _, thread := range r.Threads {
			if !a.isThreadVisibleInDiff(thread) {
				continue
			}
			if a.files[thread.Anchor.Path] == nil {
				missingPath = true
				break
			}
		}
		if !missingPath && !a.hasOrphanedPlaceholder() {
			if a.active == "" {
				a.syncReviewNavigator()
			} else if captureChanged && a.activeBinary != nil {
				a.renderActive(true)
			} else if a.keptLinesSignature(a.active) == a.renderedKeepSig {
				a.resectionActive(true)
			} else {
				a.renderActive(true)
			}
			a.bump()
			return
		}
	}
	a.rebuildFiles()
	a.bump()
}

// hasOrphanedPlaceholder reports whether the changed-file list still holds an
// unchanged file that was only there to keep a now-removed comment reachable.
func (a *Aside) hasOrphanedPlaceholder() bool {
	if a.allFiles.Peek() {
		return false
	}
	for path, file := range a.files {
		if len(file.Hunks) > 0 || len(file.Headers) > 0 || file.IsBinary || file.Note != "" {
			continue
		}
		if !slices.ContainsFunc(a.review.Threads, func(thread ReviewThread) bool {
			return thread.Anchor.Path == path && a.isThreadVisibleInDiff(thread)
		}) {
			return true
		}
	}
	return false
}

func (a *Aside) keptLinesSignature(path string) string {
	if path == "" || a.review == nil {
		return ""
	}
	var b strings.Builder
	for _, thread := range a.review.Threads {
		if thread.Anchor.Path != path || thread.Anchor.IsFile() || !a.isThreadVisibleInDiff(thread) {
			continue
		}
		if anchor, ok := a.cardAnchor(thread.Anchor); ok {
			old, new := anchor.Ranges()
			fmt.Fprintf(&b, "%d:%d-%d:%d;", old.Start, old.End, new.Start, new.End)
		}
	}
	return b.String()
}

func (a *Aside) snapshotDoc(snapshot ReviewSnapshot) (*DiffDocument, error) {
	key := snapshot.ID + "\x00" + snapshot.DiffBlob
	if a.parsedDoc != nil && a.parsedSnapshotID == key && (snapshot.DiffBlob != "" || a.parsedDiffLen == len(snapshot.Diff)) {
		return a.parsedDoc, nil
	}
	doc, err := a.store.snapshotDocument(snapshot)
	if err != nil {
		return nil, err
	}
	a.parsedSnapshotID = key
	a.parsedDiffLen = len(snapshot.Diff)
	a.parsedDoc = doc
	return doc, nil
}

func (a *Aside) rebuildFiles() {
	snapshot := a.review.Snapshots[a.review.Current]
	doc, err := a.snapshotDoc(snapshot)
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	if a.async() && a.compareFrom != "" && a.comparisons[a.compareFrom+">"+a.review.Current] == nil {
		// A new round invalidated the active comparison. Keep browsing the
		// current snapshot while Git computes the replacement.
		from := a.compareFrom
		a.compareFrom = ""
		a.compareWith(from)
	} else if a.compareFrom != "" {
		compared, err := a.comparison()
		if err != nil {
			a.compareFrom = ""
			a.notifyError(err.Error())
		} else {
			doc = compared
		}
	}
	if a.ignoreWhitespace.Peek() {
		doc = filterWhitespaceDocument(doc)
	}
	a.forgetFailedMappings()
	a.files, a.fingerprints = map[string]*DiffFile{}, nil
	for _, file := range doc.Files {
		a.files[file.DisplayPath] = file
	}
	if a.allFiles.Peek() {
		files, err := a.loadSnapshotFiles(snapshot)
		if err != nil {
			a.notifyError(err.Error())
		} else {
			a.addUnchangedPaths(files)
		}
	}
	// Keep outdated threads reachable even after a file disappears from the diff.
	for _, thread := range a.review.Threads {
		if !a.isThreadVisibleInDiff(thread) {
			continue
		}
		p := thread.Anchor.Path
		if a.files[p] == nil {
			a.files[p] = &DiffFile{DisplayPath: p}
		}
	}
	a.filterFiles(true)
}

func (a *Aside) addUnchangedPaths(files []string) {
	for _, path := range files {
		if a.files[path] == nil {
			a.files[path] = &DiffFile{DisplayPath: path}
		}
	}
}

func (a *Aside) loadSnapshotFiles(snapshot ReviewSnapshot) ([]string, error) {
	if len(snapshot.Files) > 0 {
		return snapshot.Files, nil
	}
	if a.allFilesSnapshotID == snapshot.ID && a.allFilesCache != nil && snapshot.FilesBlob == a.allFilesBlob {
		return a.allFilesCache, nil
	}
	if a.listingFiles || a.review == nil {
		return nil, nil
	}
	repo, store := a.review.Repo, a.store
	load := func() ([]string, error) {
		if snapshot.FilesBlob != "" {
			return store.snapshotFiles(snapshot)
		}
		return listSnapshotFiles(repo, snapshot)
	}
	if a.async() {
		w := a.workspace
		w.listingFiles = true
		go func() {
			files, err := load()
			a.dispatch(func() { a.finishListing(w, snapshot, files, err) })
		}()
		return nil, nil
	}
	files, err := load()
	if err != nil {
		return nil, err
	}
	if files == nil {
		files = []string{}
	}
	a.allFilesSnapshotID, a.allFilesBlob = snapshot.ID, snapshot.FilesBlob
	a.allFilesCache = files
	return files, nil
}

// Keep the changed-file tree usable while Git lists the rest. A user can
// switch panes, start a draft or toggle back before that command finishes.
func (a *Aside) finishListing(w *workspace, snapshot ReviewSnapshot, files []string, err error) {
	w.listingFiles = false
	current := w.review.Current == snapshot.ID && w.review.Snapshots[w.review.Current].FilesBlob == snapshot.FilesBlob
	if current && err == nil {
		if files == nil {
			files = []string{}
		}
		w.allFilesSnapshotID, w.allFilesBlob = snapshot.ID, snapshot.FilesBlob
		w.allFilesCache = files
	}
	if !w.allFiles.Peek() {
		return
	}
	if w != a.workspace {
		w.files = nil // Rebuild on return, using the cache if still current.
		return
	}
	if !current {
		// A new round arrived while the previous request was in flight.
		a.rebuildFiles()
	} else if err != nil {
		a.allFiles.Set(false)
		a.notifyError(err.Error())
	} else {
		a.addUnchangedPaths(files)
		a.filterFiles(false)
	}
	a.bump()
}

func (a *Aside) onFilterChange() {
	if a.files == nil {
		a.rebuildFiles()
	} else {
		a.filterFiles(false)
	}
	a.bump()
}

func (a *Aside) filterFiles(forceRender bool) {
	prevActive := a.active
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
	a.dirTreePaths = collectDirTreePaths(roots)
	a.setFileOrder(ordered)
	a.clearOverscroll()
	if a.active != "" {
		if _, ok := paths[a.active]; !ok {
			a.active = ""
			a.activeThread = ""
			if len(ordered) > 0 {
				a.active = ordered[0]
			}
		}
	}
	if a.activeDir != "" {
		if _, ok := a.dirTreePaths[a.activeDir]; !ok {
			a.activeDir = ""
		}
	}
	switch {
	case a.active != "":
		a.tree.CursorPath.Set(paths[a.active])
	case a.activeDir != "":
		a.tree.CursorPath.Set(a.dirTreePaths[a.activeDir])
	default:
		a.tree.CursorPath.Set([]int{})
	}
	if a.active == "" {
		a.renderActive(false)
	} else if forceRender || a.active != prevActive || a.fileUnified == nil {
		a.renderActive(a.active == prevActive)
	}
}

func (a *Aside) showingBinaryPlaceholder() bool {
	return !a.showingOverview() && a.activeBinary != nil && a.activeBinary.Path == a.active
}

func (a *Aside) showingCenteredBinaryPlaceholder() bool {
	return a.showingBinaryPlaceholder() && len(a.sections) == 1 && a.sections[0].Code != nil
}

func messageIndicatesBinary(message []string) bool {
	for _, line := range message {
		if strings.Contains(strings.ToLower(line), "binary file") {
			return true
		}
	}
	return false
}

func (a *Aside) renderActive(preserve bool) {
	a.pendingSyntax = nil
	a.waitingForText = false
	y := a.scroll.Offset.Peek()
	file := a.files[a.active]
	if file == nil {
		a.clearSelection()
		a.activeBinary = nil
		a.fileUnified = nil
		a.fileSplit = nil
		a.navigation = nil
		a.sections = nil
		a.threadBounds = nil
		a.codeBounds = nil
		a.renderedKeepSig = ""
		a.syncReviewNavigator()
		return
	}
	var unified *RenderedFile
	var split *SideBySideRenderedFile
	a.activeBinary = nil
	if view, message := a.viewFile(file); view != nil {
		unified, split = a.renderWithSyntax(file, view)
	} else {
		unified = buildMetaRenderedFile(file.DisplayPath, message)
		split = buildSideBySideFromRendered(unified)
		switch {
		case file.IsBinary:
			a.activeBinary = a.inspectBinaryFile(file, "")
		case file.Note == "Cannot compare this file: binary file":
			a.activeBinary = a.inspectBinaryFile(file, "Binary files cannot be compared line by line across snapshots.")
		case file.Note == "" && !a.largeDiffHidden(file) && len(file.Hunks) == 0 && messageIndicatesBinary(message):
			a.activeBinary = a.inspectBinaryFile(file, "")
		}
	}
	a.renderedKeepSig = a.keptLinesSignature(a.active)
	a.setSections(unified, split)
	if preserve {
		a.scroll.Offset.Set(y)
	} else {
		a.scroll.Offset.Set(0)
	}
}

// resectionActive rebuilds interleaved code/comment sections from the already
// highlighted active file without re-lexing or re-computing intraline diffs.
func (a *Aside) resectionActive(preserve bool) {
	if a.fileUnified == nil || a.fileSplit == nil {
		a.renderActive(preserve)
		return
	}
	if file := a.files[a.active]; a.async() && !a.waitingForText && file != nil && !file.IsBinary && file.Note == "" && !a.largeDiffHidden(file) {
		// Incoming comments on an unchanged snapshot can require new mappings.
		if job := a.planRead(file); len(job.mappings) > 0 {
			a.startFileRead(job)
		}
	}
	y := a.scroll.Offset.Peek()
	a.setSections(a.fileUnified, a.fileSplit)
	if preserve {
		a.scroll.Offset.Set(y)
	} else {
		a.scroll.Offset.Set(0)
	}
}
func (a *Aside) selectFile(path string) {
	if path == a.active {
		return
	}
	// Leaving a file with a composer open keeps its text as a pending draft.
	// Only a draft that could not be kept holds the tree on the current file.
	if !a.stashComposer(func() { a.selectFile(path) }) {
		if p, ok := a.treePaths[a.active]; ok {
			a.tree.CursorPath.Set(p)
		}
		return
	}
	a.resetOverscroll()
	a.pendingScrollToBottom = false
	a.rememberPosition()
	a.active = path
	a.activeDir = ""
	a.activeThread = ""
	a.discarding = ""
	if p, ok := a.treePaths[path]; ok {
		a.tree.CursorPath.Set(p)
	}
	a.renderActive(false)
	a.restorePosition(0)
	a.bump()
}
func (a *Aside) nextFile(delta int) {
	if len(a.paths) == 0 {
		return
	}
	if a.active == "" {
		if a.activeDir != "" {
			if dirPaths := a.dirFilePaths(a.activeDir); len(dirPaths) > 0 {
				if delta < 0 {
					a.selectFile(dirPaths[len(dirPaths)-1])
				} else {
					a.selectFile(dirPaths[0])
				}
				return
			}
		}
		if delta < 0 {
			a.selectFile(a.paths[len(a.paths)-1])
		} else {
			a.selectFile(a.paths[0])
		}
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
func (a *Aside) activeDiscardThread() (ReviewThread, bool) {
	if a.discarding == "" {
		return ReviewThread{}, false
	}
	thread, ok := a.threadData(a.discarding)
	if !ok || !thread.hasDraft() {
		return ReviewThread{}, false
	}
	return thread, true
}

func (a *Aside) threadActionLabels(thread ReviewThread) (editLabel, actionLabel string) {
	if thread.hasDraft() {
		return "edit", "discard"
	}
	if isUntouchedGuideThread(a.review, thread) {
		if w := a.activeWalkthrough(); w != nil && a.isWalkthroughStepDone(w, thread) {
			return "reply", "unread"
		}
		return "reply", "done"
	}
	if thread.Status == "resolved" && !thread.PendingReopen {
		return "reply", "reopen"
	}
	return "reply", "resolve"
}

func (a *Aside) navigatorHintLabel() string {
	if a.navTab == navTabWalkthrough && a.walkthroughVisible() {
		return "walkthrough"
	}
	return "comments"
}

func (a *Aside) escapeHint() (label string, hidden bool) {
	if _, ok := a.activeDiscardThread(); ok {
		return "keep", false
	}
	if a.hasAnySelection() {
		return "clear", false
	}
	if a.filter.GetText() != "" {
		return "clear filter", false
	}
	return "Clear selection", true
}

func (a *Aside) seenHintLabel() string {
	if a.active == "" && a.activeDir != "" {
		if seen, total := a.dirSeenProgress(a.activeDir); total > 0 && seen == total {
			return "unseen"
		}
		return "seen"
	}
	if a.active != "" && a.isSeen(a.active) {
		return "unseen"
	}
	return "seen"
}

func (a *Aside) Keybinds() []t.Keybind {
	if a.palette.Visible.Get() || a.switcher.Visible.Get() {
		return nil
	}
	// Switching keeps a draft or filter in its own workspace for your return.
	switchKey := t.Keybind{Key: "ctrl+t", Name: "Switch review", Hidden: true, Action: a.openSwitcher}
	refreshKey := t.Keybind{Key: "ctrl+r", Name: "Refresh", Hidden: true, Action: a.refresh}
	if a.editing.Get() {
		if a.editor.ReadOnly.Get() {
			return []t.Keybind{switchKey}
		}
		// Focus can leave an open composer by mouse. These reach the app only
		// then: inside the composer its own Esc and Ctrl+S run first.
		return []t.Keybind{
			{Key: "escape", Name: "return to draft", Action: a.refocusComposer},
			{Key: "ctrl+s", Name: "save draft", Action: a.saveComment},
			switchKey,
		}
	}
	if a.promptFocused() {
		return []t.Keybind{switchKey, refreshKey}
	}
	if a.standby() {
		var binds []t.Keybind
		if len(a.worktrees) > 0 {
			binds = append(binds, t.Keybind{Key: "ctrl+t", Name: "open review", Action: a.openSwitcher})
		} else {
			binds = append(binds, switchKey)
		}
		binds = append(binds,
			t.Keybind{Key: "q", Name: "quit", Action: t.Quit},
			t.Keybind{Key: "ctrl+p", Name: "Commands", Hidden: true, Action: a.openPalette},
			t.Keybind{Key: "t", Name: "Themes", Hidden: true, Action: a.openThemes},
		)
		return binds
	}

	visible := a.contextualRootKeybinds()
	seen := make(map[string]bool, len(visible))
	out := make([]t.Keybind, 0, len(visible)+44)
	add := func(kb t.Keybind) {
		if seen[kb.Key] {
			return
		}
		seen[kb.Key] = true
		out = append(out, kb)
	}
	for _, kb := range visible {
		add(kb)
	}
	for _, kb := range a.browseKeybinds() {
		add(kb)
	}
	add(switchKey)
	if len(a.reviewSet) > 1 {
		add(t.Keybind{Key: "P", Name: "PRs", Action: func() { a.stepPR(-1) }})
		add(t.Keybind{Key: "N", Name: "PRs", Action: func() { a.stepPR(1) }})
	}
	add(refreshKey)
	escLabel, escHidden := a.escapeHint()
	for _, kb := range []t.Keybind{
		{Key: "q", Name: "Quit", Hidden: true, Action: t.Quit},
		{Key: "escape", Name: escLabel, Hidden: escHidden, Action: a.escape},
		{Key: "c", Name: "Comment", Hidden: true, Action: a.beginComment},
		{Key: "C", Name: "File comment", Hidden: true, Action: a.beginFileComment},
		{Key: "f", Name: "Copy feedback", Hidden: true, Action: a.exportFeedback},
		{Key: "v", Name: "Split/unified", Hidden: true, Action: a.toggleLayout},
		{Key: "n", Name: "Next file", Hidden: true, Action: func() { a.nextFile(1) }},
		{Key: "p", Name: "Previous file", Hidden: true, Action: func() { a.nextFile(-1) }},
		{Key: "u", Name: "Next unseen file", Hidden: true, Action: a.nextUnseenFile},
		{Key: "/", Name: "Filter", Hidden: true, Action: a.openFilter},
		{Key: "ctrl+f", Name: "Find in file", Hidden: true, Action: a.openDiffSearch},
		{Key: "ctrl+g", Name: "Go to line", Hidden: true, Action: a.openJumpToLine},
		{Key: ":", Name: "Go to line", Hidden: true, Action: a.openJumpToLine},
		{Key: "W", Name: "Ignore whitespace", Hidden: true, Action: a.toggleIgnoreWhitespace},
		{Key: "H", Name: "Hide/show resolved", Hidden: true, Action: a.toggleHideResolved},
		{Key: "a", Name: "All/changed files", Hidden: true, Action: a.toggleAllFiles},
		{Key: "[", Name: "Previous comment", Hidden: true, Action: func() { a.nextThread(-1) }},
		{Key: "]", Name: "Next comment", Hidden: true, Action: func() { a.nextThread(1) }},
		{Key: "o", Name: "Review navigator", Hidden: true, Action: a.focusReviewNavigator},
		{Key: "T", Name: "Walkthrough / comments tab", Hidden: true, Action: a.toggleNavTab},
		{Key: "e", Name: "Reply or edit pending", Hidden: true, Action: a.replyOrEdit},
		{Key: "x", Name: "Resolve or discard pending", Hidden: true, Action: a.resolveOrDiscard},
		{Key: "O", Name: "Toggle original code", Hidden: true, Action: a.toggleOutdatedCode},
		{Key: "z", Name: "Whole file", Hidden: true, Action: a.toggleWholeFile},
		{Key: "s", Name: "Compare with previous snapshot", Hidden: true, Action: a.toggleCompare},
		{Key: "G", Name: "Open PR in GitHub", Hidden: true, Action: a.openPRInGitHub},
	} {
		add(kb)
	}
	return out
}

// contextualRootKeybinds returns the root-level shortcuts that are immediately
// usable and contextually relevant in the current non-editing, non-prompt state.
// Focused child widgets (such as the file tree, diff viewer, or comment cards)
// appear ahead of these in ActiveKeybinds() and shadow any key they own.
func (a *Aside) contextualRootKeybinds() []t.Keybind {
	if _, ok := a.activeDiscardThread(); ok {
		return []t.Keybind{
			{Key: "x", Name: "confirm discard", Action: a.discardDraft},
			{Key: "escape", Name: "keep", Action: func() { a.cancelDiscard() }},
		}
	}

	if !a.showingOverview() && a.active != "" && a.view != nil {
		if _, err := a.selectionAnchor(); err == nil {
			return []t.Keybind{
				{Key: "c", Name: "comment", Action: a.beginComment},
				{Key: "y", Name: "copy", Action: a.copySelectionOrPath},
				{Key: "escape", Name: "clear", Action: a.escape},
			}
		}
	}

	unread, _ := a.unreadElsewhere()

	if a.activeThread != "" {
		if thread, ok := a.threadData(a.activeThread); ok {
			outdated := thread.Anchor.Snapshot != a.review.Current
			outdatedShown := outdated && a.shownOutdated[thread.ID]
			onWalkthrough := a.navTab == navTabWalkthrough && a.walkthroughVisible()
			nav := a.navigatorThreads()

			var binds []t.Keybind
			if len(nav) > 1 {
				pos := 0
				for i, th := range nav {
					if th.ID == thread.ID {
						pos = i + 1
						break
					}
				}
				navLabel := fmt.Sprintf("threads (%d/%d)", pos, len(nav))
				if pos == 0 {
					navLabel = "threads"
				}
				if onWalkthrough {
					if pos > 0 {
						navLabel = fmt.Sprintf("step %d/%d", pos, len(nav))
					} else {
						navLabel = "steps"
					}
				}
				binds = append(binds,
					t.Keybind{Key: "[", Name: navLabel, Action: func() { a.nextThread(-1) }},
					t.Keybind{Key: "]", Name: navLabel, Action: func() { a.nextThread(1) }},
				)
			}
			editLabel, actionLabel := a.threadActionLabels(thread)
			binds = append(binds,
				t.Keybind{Key: "e", Name: editLabel, Action: a.replyOrEdit},
				t.Keybind{Key: "x", Name: actionLabel, Action: a.resolveOrDiscard},
			)
			if outdated && !thread.Anchor.IsFile() && thread.Anchor.Quote != "" {
				lbl := "old code"
				if outdatedShown {
					lbl = "hide old"
				}
				binds = append(binds, t.Keybind{Key: "O", Name: lbl, Action: a.toggleOutdatedCode})
			}
			if onWalkthrough {
				binds = append(binds, t.Keybind{Key: "T", Name: "comments", Action: a.toggleNavTab})
			} else if unread > 0 {
				binds = append(binds, t.Keybind{Key: "ctrl+t", Name: "switch", Action: a.openSwitcher})
			}
			return binds
		}
	}

	if a.showingOverview() {
		if a.activeDir != "" {
			binds := []t.Keybind{
				{Key: "m", Name: a.seenHintLabel(), Action: a.markSeen},
				{Key: "/", Name: "filter", Action: a.openFilter},
				{Key: "y", Name: "copy path", Action: a.copySelectionOrPath},
			}
			if unread > 0 || a.hasMultipleReviews() {
				binds = append(binds, t.Keybind{Key: "ctrl+t", Name: "switch", Action: a.openSwitcher})
			}
			return binds
		}
		if len(a.paths) > 0 {
			binds := []t.Keybind{
				{Key: "/", Name: "filter", Action: a.openFilter},
			}
			if a.reviewList.ItemCount() > 0 {
				binds = append(binds, t.Keybind{Key: "o", Name: a.navigatorHintLabel(), Action: a.focusReviewNavigator})
			}
			if unread > 0 || a.hasMultipleReviews() {
				binds = append(binds, t.Keybind{Key: "ctrl+t", Name: "switch", Action: a.openSwitcher})
			}
			return binds
		}
		var binds []t.Keybind
		switch {
		case a.filter.GetText() != "":
			binds = append(binds, t.Keybind{Key: "escape", Name: "clear filter", Action: a.clearFilter})
			if !a.allFiles.Get() {
				binds = append(binds, t.Keybind{Key: "a", Name: "search all files", Action: a.toggleAllFiles})
			}
		case a.compareFrom != "":
			binds = append(binds, t.Keybind{Key: "s", Name: "show full review", Action: a.toggleCompare})
		case a.whitespaceHidesChanges():
			binds = append(binds, t.Keybind{Key: "W", Name: "show whitespace", Action: a.toggleIgnoreWhitespace})
		case !a.allFiles.Get():
			binds = append(binds, t.Keybind{Key: "a", Name: "browse all files", Action: a.toggleAllFiles})
			if !a.activeStale() && !a.isRefreshingActive() {
				binds = append(binds, t.Keybind{Key: "ctrl+r", Name: "refresh", Action: a.refresh})
			}
		default:
			if !a.activeStale() && !a.isRefreshingActive() {
				binds = append(binds, t.Keybind{Key: "ctrl+r", Name: "refresh", Action: a.refresh})
			}
		}
		if unread > 0 || a.hasMultipleReviews() {
			binds = append(binds, t.Keybind{Key: "ctrl+t", Name: "switch", Action: a.openSwitcher})
		}
		return binds
	}

	if a.showingBinaryPlaceholder() {
		binds := []t.Keybind{
			{Key: "C", Name: "comment on file", Action: a.beginFileComment},
			{Key: "m", Name: a.seenHintLabel(), Action: a.markSeen},
		}
		if len(a.paths) > 1 {
			binds = append(binds,
				t.Keybind{Key: "n", Name: "files", Action: func() { a.nextFile(1) }},
				t.Keybind{Key: "p", Name: "files", Action: func() { a.nextFile(-1) }},
			)
		}
		binds = append(binds,
			t.Keybind{Key: "y", Name: "copy path", Action: a.copySelectionOrPath},
			t.Keybind{Key: "/", Name: "filter", Action: a.openFilter},
		)
		if a.reviewList.ItemCount() > 0 {
			binds = append(binds, t.Keybind{Key: "o", Name: a.navigatorHintLabel(), Action: a.focusReviewNavigator})
		}
		if unread > 0 || a.hasMultipleReviews() {
			binds = append(binds, t.Keybind{Key: "ctrl+t", Name: "switch", Action: a.openSwitcher})
		}
		return binds
	}

	binds := []t.Keybind{
		{Key: "C", Name: "file", Action: a.beginFileComment},
		{Key: "m", Name: a.seenHintLabel(), Action: a.markSeen},
		{Key: "/", Name: "filter", Action: a.openFilter},
	}
	if a.reviewList.ItemCount() > 0 {
		binds = append(binds, t.Keybind{Key: "o", Name: a.navigatorHintLabel(), Action: a.focusReviewNavigator})
	}
	if unread > 0 || a.hasMultipleReviews() {
		binds = append(binds, t.Keybind{Key: "ctrl+t", Name: "switch", Action: a.openSwitcher})
	}
	return binds
}

func openBrowserURL(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}

func (a *Aside) toggleOutdatedCode() {
	thread, ok := a.activeThreadData()
	if !ok {
		a.notifyInfo("Focus an outdated comment first")
		return
	}
	if thread.Anchor.Snapshot == a.review.Current {
		a.notifyInfo("This comment is on the current snapshot")
		return
	}
	if thread.Anchor.IsFile() || thread.Anchor.Quote == "" {
		a.notifyInfo("Whole-file comments have no quoted lines")
		return
	}
	if a.shownOutdated == nil {
		a.shownOutdated = map[string]bool{}
	}
	if a.shownOutdated[thread.ID] {
		delete(a.shownOutdated, thread.ID)
		a.notifyInfo("Original code hidden")
	} else {
		a.shownOutdated[thread.ID] = true
		a.notifyInfo("Showing original code · O hides")
	}
	a.bump()
}

func (a *Aside) openPRInGitHub() {
	if a.review == nil || !a.review.IsPR() || a.review.PR == nil || a.review.PR.URL == "" {
		a.notifyInfo("Current review is not a GitHub PR")
		return
	}
	opener := a.openURL
	if opener == nil {
		opener = openBrowserURL
	}
	a.runHelper(opener, a.review.PR.URL, "Could not open browser: ", "Opened "+prDisplayTitle(a.review)+" in GitHub")
}
func (a *Aside) copyPRLink() {
	if a.review == nil || !a.review.IsPR() || a.review.PR == nil || a.review.PR.URL == "" {
		a.notifyInfo("Current review is not a GitHub PR")
		return
	}
	copyFn := a.copyFeedback
	if copyFn == nil {
		copyFn = copyToClipboard
	}
	a.runHelper(copyFn, a.review.PR.URL, "Could not copy PR link: ", "Copied "+prDisplayTitle(a.review)+" link")
}
func (a *Aside) selectionAnchor() (ReviewAnchor, error) {
	track, start, end, ok := a.normalizedFileSelection()
	if !ok {
		return ReviewAnchor{}, fmt.Errorf("Select lines first, or press C to comment on the whole file")
	}
	last := lastSelectedRow(track, start, end)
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
	unified := track == DiffSelectionTrackUnified || (track == DiffSelectionTrackLines && a.displayMode() == DiffLayoutUnified)
	if unified {
		r := a.fileUnified
		if r == nil && a.view != nil {
			r = a.view.Rendered.Peek()
		}
		if r != nil {
			for i := start.Row; i <= last && i < len(r.Lines); i++ {
				line := r.Lines[i]
				include(&old, line.OldLine)
				include(&new, line.NewLine)
				removed = removed || line.Kind == RenderedLineRemove
				added = added || line.Kind == RenderedLineAdd
			}
		}
	} else {
		r := a.fileSplit
		if r == nil && a.view != nil {
			r = a.view.SideBySide.Peek()
		}
		if r != nil {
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
	}
	snapshot := a.review.Snapshots[a.review.Current]
	doc, err := a.snapshotDoc(snapshot)
	if err != nil {
		return ReviewAnchor{}, err
	}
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
		return anchorForDoc(snapshot.ID, doc, a.active, "new", new.Start, new.End, fileText(text).side("new"))
	case removed && added:
		// The selection spans a change: anchor both sides of it.
		return anchorForRangesDoc(snapshot.ID, doc, a.active, old, new, text)
	case removed || !new.valid():
		// Removed and context lines all exist on the old side.
		return anchorForDoc(snapshot.ID, doc, a.active, "old", old.Start, old.End, fileText(text).side("old"))
	}
	return anchorForDoc(snapshot.ID, doc, a.active, "new", new.Start, new.End, fileText(text).side("new"))
}
func (a *Aside) beginComment() {
	if a.standby() {
		a.openSwitcher()
		return
	}
	if a.showingOverview() {
		a.notifyInfo("Open a file first to leave a comment")
		return
	}
	if a.showingBinaryPlaceholder() {
		a.beginFileComment()
		return
	}
	anchor, err := a.selectionAnchor()
	if err != nil {
		a.notifyInfo(err.Error())
		return
	}
	a.openComposerForAnchor(anchor)
}

func (a *Aside) beginFileComment() {
	if a.writing != nil || a.editing.Peek() {
		return
	}
	if a.standby() {
		a.openSwitcher()
		return
	}
	if a.showingOverview() {
		a.notifyInfo("Open a file first to leave a file comment")
		return
	}
	snapshot := a.review.Snapshots[a.review.Current]
	doc, err := a.snapshotDoc(snapshot)
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	w, r, path, store := a.workspace, a.review, a.active, a.store
	// An all-files entry or a loaded side is already evidence for opening
	// the editor. Publish independently validates it against the snapshot.
	var check bool
	anchor, err := anchorForFileDoc(snapshot.ID, doc, path, func() (bool, error) {
		if !a.async() {
			return store.FileExists(r, snapshot.ID, path)
		}
		if a.texts[textKey(snapshot.ID, path, "new")].exists || slices.Contains(snapshot.Files, path) ||
			(a.allFilesSnapshotID == snapshot.ID && slices.Contains(a.allFilesCache, path)) {
			return true, nil
		}
		check = true
		return false, nil
	})
	if check {
		selection := a.currentSelection()
		go func() {
			anchor, err := anchorForFileDoc(snapshot.ID, doc, path, func() (bool, error) { return store.FileExists(r, snapshot.ID, path) })
			a.dispatch(func() {
				if w == a.workspace && w.review.Current == snapshot.ID && !a.editing.Peek() && a.writing == nil &&
					!a.selectionDragging() && !a.switcher.Visible.Peek() && !a.palette.Visible.Peek() && a.currentSelection() == selection {
					a.finishFileComment(anchor, err)
				}
			})
		}()
		return
	}
	a.finishFileComment(anchor, err)
}

func (a *Aside) finishFileComment(anchor ReviewAnchor, err error) {
	if err != nil {
		a.notifyInfo(err.Error())
		return
	}
	a.cursor = nil
	a.clearSelection()
	a.openComposerForAnchor(anchor)
}

func (a *Aside) openComposerForAnchor(anchor ReviewAnchor) {
	if a.writing != nil || a.editing.Peek() {
		return
	}
	a.resetOverscroll()
	a.pending = anchor
	a.compose = composeNew
	a.playCue(composerCue, "")
	a.discarding = ""
	a.status.Set("")
	a.editor.SetText("")
	a.editing.Set(true)
	a.resectionActive(true)
	a.pendingScroll = editorID
	a.bump()
	t.RequestFocus(editorID)
}
func (a *Aside) cancelComment() {
	if a.writing != nil {
		return
	}
	a.status.Set("")
	if a.compose == composeEdit {
		a.status.Set("Edit cancelled · pending comment unchanged")
	}
	a.editing.Set(false)
	a.pendingScroll = ""
	a.resectionActive(true)
	a.bump()
	t.RequestFocus(viewerScrollID)
}
func (a *Aside) saveComment() {
	a.saveCommentInternal(false)
}

func (a *Aside) saveAndSubmitComment() {
	a.saveCommentInternal(true)
}

func (a *Aside) saveCommentInternal(submitNow bool) {
	mode := a.compose
	a.saveComposer(submitNow, func() {
		a.scrollToThread(a.activeThread)
		if !submitNow {
			a.playCue(draftCue, a.activeThread)
			switch mode {
			case composeReply:
				a.status.Set("Reply added · f submits review")
			case composeEdit:
				a.status.Set("Comment updated · f submits review")
			default:
				a.status.Set("Comment added · f submits review")
			}
		}
		if !a.switcher.Visible.Peek() && !a.palette.Visible.Peek() {
			t.RequestFocus(viewerScrollID)
		}
	})
}

// Snapshot the editor on the UI thread. The draft remains visible until
// the store confirms the write, including optimistic checks for edits.
func (a *Aside) saveComposer(submitNow bool, saved func()) bool {
	if !a.editing.Peek() || a.writing != nil {
		return false
	}
	text, mode := a.editor.GetText(), a.compose
	if mode == composeEdit && strings.TrimSpace(text) == "" {
		a.notifyWarning("Comment is empty · Esc keeps it, x discards it")
		return false
	}
	store, id, thread := a.store, a.review.ID, a.activeThread
	base := slices.Clone(a.draftBase)
	input := annotationFor(a.pending)
	input.Key, input.Kind, input.Body = fmt.Sprintf("draft-%d", time.Now().UnixNano()), "feedback", text
	save := func() (*Review, error) {
		switch mode {
		case composeReply:
			return store.DraftReply(id, thread, localUser, text)
		case composeEdit:
			return store.updateDraft(id, thread, base, &text)
		default:
			return store.Publish(id, localUser, []AnnotationInput{input}, false)
		}
	}
	a.writeFeedback(save, submitNow, saved)
	return !a.async() && !a.editing.Peek()
}

// Keep text private before navigating. In the interactive UI, resume the
// most recent navigation on success. A conflict leaves the editor in place.
func (a *Aside) stashComposer(resume ...func()) bool {
	if !a.editing.Peek() {
		return true
	}
	if a.writing == nil {
		text := a.editor.GetText()
		if strings.TrimSpace(text) == "" || (a.compose == composeEdit && text == draftText(a.draftBase)) {
			a.status.Set("")
			a.editing.Set(false)
			a.pendingScroll = ""
			a.resectionActive(true)
			return true
		}
		mode := a.compose
		if a.saveComposer(false, func() {
			a.pendingScroll = ""
			switch mode {
			case composeReply:
				a.notifyInfo("Reply kept as pending · f submits review")
			case composeEdit:
				a.notifyInfo("Edit kept · f submits review")
			default:
				a.notifyInfo("Comment kept as pending · f submits review")
			}
		}) {
			return true
		}
	}
	if a.writing != nil && len(resume) > 0 {
		a.writing.navigate = resume[0]
	}
	return false
}

// refocusComposer returns keyboard focus to an open composer after a click
// elsewhere took it, and scrolls the composer back into view.
func (a *Aside) refocusComposer() {
	if !a.editing.Peek() {
		return
	}
	a.pendingScroll = a.activeThread
	if a.compose == composeNew {
		a.pendingScroll = editorID
	}
	a.bump()
	t.RequestFocus(editorID)
}

type wakeTarget struct {
	store               ReviewStore
	hostCfg             hostConfig
	host                TerminalHost
	owner, selfEndpoint HostEndpoint
	instanceID          string
	session             string
}

// Bind the recipient on the writer before a slow helper or a later pairing
// can change who owns the submitted review.
func (a wakeTarget) forReview(id string) wakeTarget {
	// A review can be open in several agent sessions. A per-review host
	// binding from another pane must not redirect a session's submit.
	if a.session != "" {
		return a
	}
	bindings := a.store.LoadBindings()
	if ep, ok := bindings.ownerForReview(id); ok {
		a.owner = ep
	} else if a.owner.Empty() {
		a.owner, _ = bindings.ownerForAside(a.instanceID, a.selfEndpoint.Host, a.selfEndpoint.Endpoint)
	}
	return a
}

func (a wakeTarget) resolveWakeTarget(ctx context.Context) (TerminalHost, HostEndpoint, bool) {
	if !a.owner.Empty() {
		return hostByName(a.owner.Host, a.hostCfg), a.owner, true
	}
	// Left sibling in the same tab (fallback for manually split panes).
	if a.host != nil && a.selfEndpoint.Endpoint != "" {
		if siblings, err := a.host.Siblings(ctx, a.selfEndpoint.Endpoint); err == nil {
			target := ""
			for i, s := range siblings {
				if s == a.selfEndpoint.Endpoint {
					if i > 0 {
						target = siblings[i-1]
					}
					break
				}
			}
			if target == "" {
				for _, s := range siblings {
					if s != a.selfEndpoint.Endpoint {
						target = s
						break
					}
				}
			}
			if target != "" {
				return a.host, HostEndpoint{Host: a.host.Name(), Endpoint: target}, true
			}
		}
	}
	return nil, HostEndpoint{}, false
}

// Each local write advances the revision once. A larger jump includes
// another client's changes, which must be recorded before apply marks them seen.
func (a *Aside) applyFeedbackUpdate(r *Review, localWrites int) {
	if r.Revision > a.review.Revision+localWrites {
		if r.IsPR() {
			a.captured = r.Snapshots[r.Current].Head
		}
		a.recordIncomingUpdate(r, a.review.Current, a.review.Revision)
	}
	a.apply(r)
}

func (a *Aside) exportFeedback() {
	if a.editing.Peek() {
		a.notifyWarning("Save or cancel the open comment before submitting")
		a.refocusComposer()
		return
	}
	if a.standby() {
		a.notifyInfo("Open a review first (^t)")
		return
	}
	a.writeFeedback(nil, true, nil)
}

// nextThread follows the active navigator tab's order: narrative step order
// on the Walkthrough tab, or file-then-line order on the Comments tab.
func (a *Aside) nextThread(delta int) {
	threads := a.navigatorThreads()
	if len(threads) == 0 {
		if a.navTab == navTabWalkthrough && a.walkthroughVisible() {
			a.notifyInfo("No walkthrough steps")
		} else {
			a.notifyInfo("No comments yet")
		}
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
	} else if a.navTab == navTabWalkthrough && a.walkthroughVisible() {
		i = 0
		if delta < 0 {
			i = len(threads) - 1
		}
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
	a.navigation = nil
	a.sectionMode = a.displayMode()
	a.sections = reviewSections(unified, split, a.review, a.active, a.sectionMode, pending, a.activeThread, a.cardAnchor, a.isThreadVisibleInDiff)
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
	if a.searching.Peek() {
		a.updateSearchMatches(false)
	}
	a.remapCursor()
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

// A pending reply belongs to the user even on a submitted thread. While a
// draft exists, e and x act on that draft alone.
func (a *Aside) replyOrEdit() {
	if thread, ok := a.activeThreadData(); ok && thread.hasDraft() {
		a.beginEditDraft()
		return
	}
	a.beginReply()
}
func (a *Aside) resolveOrDiscard() {
	if thread, ok := a.activeThreadData(); ok && thread.hasDraft() {
		a.discardDraft()
		return
	}
	a.toggleResolved()
}
func (a *Aside) beginReply() {
	a.beginThreadComposer(composeReply)
}
func (a *Aside) beginEditDraft() {
	a.beginThreadComposer(composeEdit)
}
func draftText(drafts []ReviewMessage) string {
	parts := make([]string, len(drafts))
	for i, m := range drafts {
		parts[i] = m.Body
	}
	return strings.Join(parts, "\n\n")
}

func (a *Aside) beginThreadComposer(mode composeMode) {
	if a.writing != nil || a.editing.Peek() {
		return
	}
	thread, ok := a.activeThreadData()
	if !ok {
		a.notifyInfo("Use [ or ] to select a comment first")
		return
	}
	a.draftBase = thread.drafts()
	if len(a.draftBase) > 0 {
		mode = composeEdit
	} else if mode == composeEdit {
		a.notifyInfo("Only pending comments can be edited · e replies to submitted comments")
		return
	}
	if thread.Submitted {
		a.markThreadRead(thread.ID)
	}
	a.cursor = nil
	a.clearSelection()
	a.pending = thread.Anchor
	a.compose = mode
	a.playCue(composerCue, "")
	a.discarding = ""
	a.expandedResolved[thread.ID] = true
	a.status.Set("")
	a.editor.SetText(draftText(a.draftBase))
	a.editing.Set(true)
	a.resectionActive(true)
	a.pendingScroll = thread.ID
	a.bump()
	t.RequestFocus(editorID)
}

// Discarding is permanent, so the first request only arms a confirmation
// inside the card. A second x (or the confirm button) removes the draft.
func (a *Aside) discardDraft() {
	thread, ok := a.activeThreadData()
	if a.writing != nil || a.editing.Peek() || !ok || !thread.hasDraft() {
		return
	}
	if a.discarding != thread.ID {
		a.cursor = nil
		a.clearSelection()
		a.discarding = thread.ID
		a.draftBase = thread.drafts()
		a.status.Set(thread.discardPrompt() + " x confirms · Esc keeps it")
		a.bump()
		t.RequestFocus("discard-confirm-" + thread.ID)
		return
	}
	store, id, base := a.store, a.review.ID, slices.Clone(a.draftBase)
	a.discarding = ""
	a.writeReview(false, func(_ *Review) writeResult {
		r, err := store.updateDraft(id, thread.ID, base, nil)
		if err != nil {
			return writeResult{err: err}
		}
		return writeResult{review: r, apply: func() {
			if a.activeThread == thread.ID {
				a.cursor = nil
				a.clearSelection()
				if !thread.Submitted {
					a.activeThread = ""
				}
				if !a.switcher.Visible.Peek() && !a.palette.Visible.Peek() {
					t.RequestFocus(viewerScrollID)
				}
			}
			a.applyFeedbackUpdate(r, 1)
			a.status.Set("Draft discarded")
		}}
	})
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
	if a.writing != nil || a.editing.Peek() {
		return
	}
	for _, thread := range a.review.Threads {
		if thread.ID == a.activeThread {
			if isUntouchedGuideThread(a.review, thread) {
				a.toggleWalkthroughStepDone(thread)
				return
			}
			a.cursor = nil
			a.clearSelection()
			a.markThreadRead(thread.ID)
			store, id := a.store, a.review.ID
			a.writeReview(false, func(_ *Review) writeResult {
				var r *Review
				var err error
				var msg string
				switch {
				case thread.PendingReopen:
					r, err = store.UndoDraftReopen(id, thread.ID)
					msg = "Pending reopen cancelled · comment resolved"
				case thread.Status == "resolved":
					r, err = store.DraftReopen(id, thread.ID)
					msg = "Reopen added · f submits review"
				default:
					r, err = store.SetStatus(id, thread.ID, "resolved", localUser)
					msg = "Comment resolved"
				}
				if err != nil {
					return writeResult{err: err}
				}
				return writeResult{review: r, apply: func() {
					if thread.Status != "resolved" && !thread.PendingReopen {
						delete(a.expandedResolved, thread.ID)
						a.playCue(resolveCue, thread.ID)
					}
					a.applyFeedbackUpdate(r, 1)
					a.status.Set(msg)
				}}
			})
			return
		}
	}
	a.notifyInfo("Use [ or ] to select a comment first")
}
func (a *Aside) refresh() {
	if a.writing != nil {
		return
	}
	if a.standby() {
		a.openSwitcher()
		return
	}
	if a.editing.Peek() {
		a.notifyWarning("Save or cancel the open comment before refreshing")
		return
	}
	if a.review.IsPR() {
		a.refreshPR(false)
		return
	}
	reviewID := a.review.ID
	source := a.review.Source
	repo := a.review.Repo
	previous := a.review.Current
	live := isLiveSource(source)
	displayed := a.review

	doWork := func() (string, *Review, error) {
		if !live {
			r, err := a.store.Read(reviewID)
			if err == nil {
				err = a.store.loadCurrentDiff(r, displayed)
			}
			return "", r, err
		}
		r, fingerprint, err := openLiveReviewWithFingerprint(a.store, repo, source)
		return fingerprint, r, err
	}

	if !a.async() {
		fingerprint, r, err := doWork()
		a.finishRefresh(a.refreshID, reviewID, previous, live, fingerprint, r, err)
		return
	}

	a.refreshID++
	seq := a.refreshID
	a.refreshingLocal = reviewID
	a.bump()
	go func() {
		fingerprint, r, err := doWork()
		a.dispatch(func() {
			a.finishRefresh(seq, reviewID, previous, live, fingerprint, r, err)
		})
	}()
}

func (a *Aside) finishRefresh(seq uint64, reviewID, previous string, live bool, fingerprint string, r *Review, err error) {
	if a.refreshingLocal == reviewID && seq == a.refreshID {
		a.refreshingLocal = ""
	}
	if seq != a.refreshID || a.review.ID != reviewID {
		a.syncRefreshShimmer()
		return
	}
	if a.writing != nil || a.editing.Peek() || (r != nil && (r.Revision < a.review.Revision || !a.canApplyReview(r))) {
		a.bump()
		return
	}
	if err != nil {
		a.notifyError(err.Error())
		a.bump()
		return
	}
	if !live {
		a.recordArrivingThreads(a.review, r)
		a.recordUnreadSince(r, a.review.Revision)
		a.apply(r)
		a.notifyInfo("Review reloaded (pinned snapshot)")
		return
	}
	a.captured = fingerprint
	a.recordArrivingThreads(a.review, r)
	a.recordUnreadSince(r, a.review.Revision)
	a.apply(r)
	if r.Current != previous && a.compareFrom == "" {
		a.notifySuccess("Refreshed · s shows what changed since the previous snapshot")
		return
	}
	a.notifySuccess("Refreshed · comments on earlier snapshots are marked outdated")
}

func (a *Aside) refreshPR(background bool) {
	if !a.review.IsPR() || a.refreshingPR == a.review.ID {
		return
	}
	reviewID := a.review.ID
	repo := a.review.Repo
	prRef := a.review.Source
	if a.review.PR != nil && a.review.PR.URL != "" {
		prRef = a.review.PR.URL
	}
	previous := a.review.Current
	a.refreshingPR = reviewID
	a.bump()
	store := a.store
	go func() {
		r, err := refreshPRReview(store, repo, prRef)
		a.dispatch(func() { a.finishRefreshPR(reviewID, previous, background, r, err) })
	}()
}

func (a *Aside) finishRefreshPR(reviewID, previous string, background bool, r *Review, err error) {
	if a.refreshingPR == reviewID {
		a.refreshingPR = ""
	}
	if err != nil {
		if !background {
			a.notifyError(err.Error())
		}
		a.bump()
		return
	}
	if r == nil || a.review.ID != reviewID {
		a.syncRefreshShimmer()
		return
	}
	if a.writing != nil || a.editing.Peek() || r.Revision < a.review.Revision || !a.canApplyReview(r) {
		a.bump()
		return
	}
	prevRev := a.review.Revision
	a.captured = r.Snapshots[r.Current].Head
	a.recordIncomingUpdate(r, previous, prevRev)
	a.apply(r)
	if r.Current != previous {
		if a.compareFrom == "" {
			a.notifySuccess("Refreshed " + prDisplayTitle(r) + " · s shows what changed since the previous snapshot")
		} else {
			a.notifySuccess("Refreshed " + prDisplayTitle(r) + " · comments on earlier snapshots are marked outdated")
		}
		return
	}
	if !background {
		a.notifyInfo(prDisplayTitle(r) + " is up to date")
	}
}

func threadIsUnread(thread ReviewThread, unread map[string]int) bool {
	if unread == nil || !thread.Submitted || thread.Status == "resolved" || thread.PendingReopen {
		return false
	}
	if len(thread.Messages) == 0 || thread.lastActor() == localUser || thread.hasDraft() {
		return false
	}
	rev, ok := unread[thread.ID]
	return ok && rev > 0 && thread.Revision >= rev
}

func (a *Aside) pruneWorkspaceUnreadThreads(w *workspace) {
	if w == nil || len(w.unreadThreads) == 0 || w.review == nil {
		return
	}
	byID := make(map[string]ReviewThread, len(w.review.Threads))
	for _, thread := range w.review.Threads {
		byID[thread.ID] = thread
	}
	pruned := false
	for tid := range w.unreadThreads {
		thread, ok := byID[tid]
		if !ok || !threadIsUnread(thread, w.unreadThreads) {
			delete(w.unreadThreads, tid)
			pruned = true
		}
	}
	if !pruned || w.review.ID == "" {
		return
	}
	var copied map[string]int
	if len(w.unreadThreads) > 0 {
		copied = make(map[string]int, len(w.unreadThreads))
		for k, v := range w.unreadThreads {
			copied[k] = v
		}
	}
	a.updateUIState(w.review.ID, func(st *reviewUIState) {
		st.UnreadThreads = copied
	})
}

func (a *Aside) isThreadUnread(thread ReviewThread) bool {
	return threadIsUnread(thread, a.unreadThreads)
}

func (a *Aside) markThreadRead(threadID string) {
	if threadID == "" || a.unreadThreads == nil {
		return
	}
	if _, ok := a.unreadThreads[threadID]; !ok {
		return
	}
	delete(a.unreadThreads, threadID)
	if a.review != nil {
		a.updateUIState(a.review.ID, func(st *reviewUIState) {
			if st.UnreadThreads != nil {
				delete(st.UnreadThreads, threadID)
			}
		})
	}
}

func (a *Aside) recordUnreadSince(r *Review, seen int) int {
	if r == nil {
		return 0
	}
	if a.unreadThreads == nil {
		a.unreadThreads = map[string]int{}
	}
	added := 0
	for _, thread := range r.Threads {
		if _, ok := unreadAt(r, thread, seen); ok {
			a.unreadThreads[thread.ID] = thread.Revision
			added++
		}
	}
	if added > 0 {
		copied := make(map[string]int, len(a.unreadThreads))
		for k, v := range a.unreadThreads {
			copied[k] = v
		}
		a.updateUIState(r.ID, func(st *reviewUIState) {
			st.UnreadThreads = copied
		})
	}
	return added
}

func (a *Aside) recordIncomingUpdate(r *Review, prevSnapshot string, prevRev int) {
	a.recordArrivingThreads(a.review, r)
	replies := a.recordUnreadSince(r, prevRev)
	if prevSnapshot == "" || r.Current == prevSnapshot {
		return
	}
	from := prevSnapshot
	if pinned := a.reviewedSnapshot(r.ID); pinned != "" && pinned != r.Current {
		if _, ok := r.Snapshots[pinned]; ok {
			from = pinned
		}
	}
	a.roundBanner = &roundUpdateBanner{
		FromSnapshot: from,
		ToSnapshot:   r.Current,
		Round:        snapshotRound(r, r.Current),
		Replies:      replies,
	}
	a.playCue(roundBannerCue, r.Current)
	if !a.async() {
		a.roundBanner.Files = roundFileCount(a.store, r, from)
	} else if !a.countingRound {
		a.countRoundFiles(a.workspace, r)
	}
}

func roundFileCount(store ReviewStore, r *Review, from string) int {
	files, err := compareSnapshotChanges(store, r, from, r.Current, nil)
	if err != nil {
		if snap, ok := r.Snapshots[r.Current]; ok {
			if doc, err := store.snapshotDocument(snap); err == nil {
				return len(doc.Files)
			}
		}
	}
	return files
}

// One count per workspace at a time. While one runs, newer rounds replace
// the pending banner. Closing it must never bring it back.
func (a *Aside) countRoundFiles(w *workspace, r *Review) {
	store, banner := a.store, w.roundBanner
	w.countingRound = true
	go func() {
		files := roundFileCount(store, r, banner.FromSnapshot)
		a.dispatch(func() {
			w.countingRound = false
			if w.roundBanner == banner {
				banner.Files = files
				if w == a.workspace {
					a.bump()
				}
			} else if w.roundBanner != nil && w.review.Current == w.roundBanner.ToSnapshot {
				a.countRoundFiles(w, w.review)
			}
		})
	}()
}

func (a *Aside) dismissRoundBanner() {
	if a.roundBanner == nil {
		return
	}
	if a.review != nil {
		current := a.review.Current
		a.lastReviewed = current
		a.updateUIState(a.review.ID, func(st *reviewUIState) {
			st.LastReviewedSnapshot = current
			st.LastSeenSnapshot = current
		})
	}
	a.roundBanner = nil
	a.bump()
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
				displayed := a.watched.Load()
				if displayed.ID != id {
					id, seen, latest = displayed.ID, nil, nil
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
					if r.Revision > displayed.Revision && a.store.loadCurrentDiff(r, displayed) != nil {
						continue
					}
					seen, latest = info, r
				}
				if latest == nil || latest.Revision <= displayed.Revision {
					continue
				}
				r := latest
				a.dispatch(func() {
					a.receiveReview(r)
				})
			}
		}
	}()
}

// A whole-line selection can be restored from the cursor, provided both
// endpoints still identify source lines in the same snapshot.
func (a *Aside) canApplyReview(r *Review) bool {
	if a.hasCharSelection() || a.selectionDragging() {
		return false
	}
	if anchor, head, ok := a.cursorRows(); ok {
		c := a.newCursor(anchor, head)
		if r.Current != c.Snapshot || c.anchorLine == (cursorLine{}) || c.headLine == (cursorLine{}) {
			return false
		}
		a.cursor = c
	}
	return true
}

// Defer incoming updates until the user finishes a selection or composition.
// Polling offers the same revision again, so no update is lost.
func (a *Aside) receiveReview(r *Review) {
	a.finishWrites()
	if r.ID != a.review.ID || r.Revision <= a.review.Revision || a.writing != nil || a.editing.Peek() {
		return
	}
	if !a.canApplyReview(r) {
		return
	}
	prevSnapshot := a.review.Current
	prevRev := a.review.Revision
	if r.IsPR() {
		a.captured = r.Snapshots[r.Current].Head
	}
	a.recordIncomingUpdate(r, prevSnapshot, prevRev)
	a.apply(r)
	if r.Current != prevSnapshot {
		a.notifyInfo(fmt.Sprintf("Updated to Round %d · s shows what changed", snapshotRound(r, r.Current)))
		return
	}
	a.notifyInfo("Review updated by another client")
}
