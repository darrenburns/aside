package app

import (
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func pilotFooterLine(p *t.Pilot) string {
	lines := strings.Split(p.ScreenText(), "\n")
	return lines[len(lines)-1]
}

func TestFooterFileTreeFocusShowsTreeKeysNotDiffHunks(tt *testing.T) {
	a := multiDirApp(tt)
	a.selectFile("internal/app/app.go")
	p := t.NewPilot(tt, a, 120, 30)

	// Default focus on startup in Pilot lands on the sidebar file tree.
	require.Equal(tt, filesTreeID, p.FocusedID())
	footer := pilotFooterLine(p)
	require.Contains(tt, footer, "j/k files")
	require.Contains(tt, footer, "h/l fold")
	require.Contains(tt, footer, "C file")
	require.Contains(tt, footer, "m seen")
	require.Contains(tt, footer, "/ filter")
	require.NotContains(tt, footer, "j/k hunks")
	require.NotContains(tt, footer, "c comment")

	// Focusing the diff viewer switches to hunk navigation (still no unusable c comment).
	t.RequestFocus(viewerScrollID)
	p.Advance(time.Millisecond)
	require.Equal(tt, viewerScrollID, p.FocusedID())
	viewerFooter := pilotFooterLine(p)
	require.Contains(tt, viewerFooter, "j/k hunks")
	require.Contains(tt, viewerFooter, "C file")
	require.NotContains(tt, viewerFooter, "j/k files")
	require.NotContains(tt, viewerFooter, "c comment")

	// Pressing j selects a hunk and reveals c comment + Enter lines.
	p.Press("j")
	hunkFooter := pilotFooterLine(p)
	require.Contains(tt, hunkFooter, "c comment")
	require.Contains(tt, hunkFooter, "Enter lines")
	require.Contains(tt, hunkFooter, "Esc clear")

	// Moving focus back to the file tree while a selection exists keeps c/y/Esc
	// (which still bubble to Aside) and drops viewer-only Enter lines / Shift+↑/↓.
	t.RequestFocus(filesTreeID)
	p.Advance(time.Millisecond)
	treeWithSel := pilotFooterLine(p)
	require.Contains(tt, treeWithSel, "j/k files")
	require.Contains(tt, treeWithSel, "c comment")
	require.Contains(tt, treeWithSel, "Esc clear")
	require.NotContains(tt, treeWithSel, "Enter lines")
	require.NotContains(tt, treeWithSel, "Shift+↑/↓")
}

func TestFooterDirectoryExpandOpenAndSeenToggle(tt *testing.T) {
	a := multiDirApp(tt)
	a.selectDir("internal/app")
	p := t.NewPilot(tt, a, 120, 30)
	require.Equal(tt, filesTreeID, p.FocusedID())

	// Expanded directory advertises Enter open + m seen.
	footer := pilotFooterLine(p)
	require.Contains(tt, footer, "Enter open")
	require.Contains(tt, footer, "m seen")
	require.NotContains(tt, footer, "j/k hunks")

	// Collapsing the directory changes Enter open -> Enter expand.
	tp := a.dirTreePaths["internal/app"]
	a.tree.Collapse(tp)
	a.bump()
	p.Advance(time.Millisecond)
	collapsedFooter := pilotFooterLine(p)
	require.Contains(tt, collapsedFooter, "Enter expand")
	require.NotContains(tt, collapsedFooter, "Enter open")

	// Pressing Enter expands it and updates the footer back to Enter open.
	p.Press("enter")
	require.False(tt, a.tree.IsCollapsed(tp))
	require.Contains(tt, pilotFooterLine(p), "Enter open")

	// Marking the directory seen toggles m seen -> m unseen.
	p.Press("m")
	require.Contains(tt, pilotFooterLine(p), "m unseen")
}

func TestFooterLineCursorEscStepsBackAndFilterOrder(tt *testing.T) {
	a := calcApp(tt)
	a.filter.SetText("calc")
	a.onFilterChange()
	p := t.NewPilot(tt, a, 120, 24)
	t.RequestFocus(viewerScrollID)
	p.Advance(time.Millisecond)

	p.Press("j")
	p.Press("enter")
	require.True(tt, a.lineCursor)
	lineFooter := pilotFooterLine(p)
	require.Contains(tt, lineFooter, "Shift+↑/↓ extend")
	require.Contains(tt, lineFooter, "Enter hunks")
	require.Contains(tt, lineFooter, "Esc back")
	require.NotContains(tt, lineFooter, "Esc clear")

	// First Esc in line mode steps back to hunk mode (keeping the selection and filter).
	p.Press("escape")
	require.False(tt, a.lineCursor)
	require.True(tt, a.cursorValid())
	require.Equal(tt, "calc", a.filter.GetText())
	require.Contains(tt, pilotFooterLine(p), "Esc clear")

	// Second Esc clears the selection before clearing the file filter.
	p.Press("escape")
	require.False(tt, a.cursorValid())
	require.Equal(tt, "calc", a.filter.GetText())
	require.Contains(tt, pilotFooterLine(p), "Esc clear filter")

	// Third Esc clears the file filter.
	p.Press("escape")
	require.Empty(tt, a.filter.GetText())
}

func TestFooterPromptsSuppressUnusableKeysAndCTAs(tt *testing.T) {
	a := multiDirApp(tt)
	a.selectFile("internal/app/app.go")
	// Add a pending draft and stale fingerprint so both right-hand CTAs exist.
	r, err := a.store.Publish(a.review.ID, localUser, []AnnotationInput{
		{Key: "d1", Snapshot: a.review.Current, Path: "internal/app/app.go", Side: "new", Start: 4, End: 4, Kind: "feedback", Body: "Draft note"},
	}, false)
	require.NoError(tt, err)
	a.apply(r)
	a.captured = "old"
	a.setWorktrees([]worktreeEntry{
		{Worktree: Worktree{Path: a.review.Repo, Main: true}, Project: "aside", ReviewID: a.review.ID, Fingerprint: "new"},
	})
	p := t.NewPilot(tt, a, 120, 30)
	t.RequestFocus(viewerScrollID)
	p.Advance(time.Millisecond)
	require.Contains(tt, pilotFooterLine(p), "^r Refresh")
	require.Contains(tt, pilotFooterLine(p), "f Submit (1)")

	// 1. File filter prompt: shows filter keys, hides f Submit, keeps ^r Refresh,
	//    and dims ^p Commands (clicking it does not open palette).
	p.Press("/")
	require.Equal(tt, filterID, p.FocusedID())
	filterFooter := pilotFooterLine(p)
	require.Contains(tt, filterFooter, "Enter browse")
	require.Contains(tt, filterFooter, "↑/↓ files")
	require.Contains(tt, filterFooter, "Esc close")
	require.NotContains(tt, filterFooter, "j/k hunks")
	require.NotContains(tt, filterFooter, "c comment")
	require.NotContains(tt, filterFooter, "f Submit (1)")
	require.Contains(tt, filterFooter, "^r Refresh")
	p.Click("aside-footer-palette")
	require.False(tt, a.palette.Visible.Peek(), "^p Commands must be disabled while filter prompt has focus")

	p.Type("app")
	require.Contains(tt, pilotFooterLine(p), "Esc clear filter")
	p.Press("escape")
	require.Equal(tt, filesTreeID, p.FocusedID())

	// 2. Find in file prompt: hides Enter next/prev until matches exist, hides f Submit,
	//    dims ^p Commands (since diffSearch binds ctrl+p to Previous match).
	t.RequestFocus(viewerScrollID)
	p.Advance(time.Millisecond)
	p.Press("ctrl+f")
	require.Equal(tt, diffSearchID, p.FocusedID())
	emptySearchFooter := pilotFooterLine(p)
	require.Contains(tt, emptySearchFooter, "Esc close")
	require.NotContains(tt, emptySearchFooter, "Enter next")
	require.NotContains(tt, emptySearchFooter, "f Submit (1)")
	p.Click("aside-footer-palette")
	require.False(tt, a.palette.Visible.Peek())

	p.Type("package")
	matchFooter := pilotFooterLine(p)
	require.Contains(tt, matchFooter, "Match 1/")
	require.Contains(tt, matchFooter, "Enter next")
	require.Contains(tt, matchFooter, "Shift+Enter prev")
	p.Press("escape")

	// 3. Go to line prompt: hides f Submit and disables ^p Commands.
	p.Press("ctrl+g")
	require.Equal(tt, jumpLineID, p.FocusedID())
	jumpLineFooter := pilotFooterLine(p)
	require.Contains(tt, jumpLineFooter, "line or old:N")
	require.Contains(tt, jumpLineFooter, "Enter jump")
	require.Contains(tt, jumpLineFooter, "Esc cancel")
	require.NotContains(tt, jumpLineFooter, "f Submit (1)")
	p.Click("aside-footer-palette")
	require.False(tt, a.palette.Visible.Peek())
	p.Press("escape")
}

func TestFooterDividerResizePaletteAndSwitcher(tt *testing.T) {
	a := navigatorFixture(tt, 2)
	a.setWorktrees([]worktreeEntry{
		{Worktree: Worktree{Path: a.review.Repo, Main: true}, Project: "fixture", ReviewID: a.review.ID},
		{Worktree: Worktree{Path: "/other", Branch: "other"}, Project: "fixture", ReviewID: "other"},
	})
	p := t.NewPilot(tt, a, 120, 30)

	// Sidebar divider resize shows ←/→ resize + Esc done, not j/k hunks.
	p.Press("d")
	require.Equal(tt, "aside-split", p.FocusedID())
	splitFooter := pilotFooterLine(p)
	require.Contains(tt, splitFooter, "←/→ resize")
	require.Contains(tt, splitFooter, "Esc done")
	require.NotContains(tt, splitFooter, "j/k hunks")
	p.Press("escape")
	require.Equal(tt, filesTreeID, p.FocusedID())

	// Review navigator divider resize shows ↑/↓ resize + Esc done.
	a.resizeReviewNavigator()
	p.Advance(time.Millisecond)
	require.Equal(tt, reviewSplitID, p.FocusedID())
	revSplitFooter := pilotFooterLine(p)
	require.Contains(tt, revSplitFooter, "↑/↓ resize")
	require.Contains(tt, revSplitFooter, "Esc done")
	p.Press("escape")
	require.Equal(tt, reviewListID, p.FocusedID())

	// Command palette shows navigation hints and switches Esc close -> Esc back in submenus.
	p.Press("ctrl+p")
	require.True(tt, a.palette.Visible.Peek())
	palFooter := pilotFooterLine(p)
	require.Contains(tt, palFooter, "↑/↓ navigate")
	require.Contains(tt, palFooter, "Enter select")
	require.Contains(tt, palFooter, "Esc close")
	require.NotContains(tt, palFooter, "j/k")
	a.openThemes()
	p.Advance(time.Millisecond)
	require.Contains(tt, pilotFooterLine(p), "Esc back")
	p.Press("escape")
	p.Press("escape")
	require.False(tt, a.palette.Visible.Peek())

	// Opening Switcher while composing shows switcher hints, not Draft open.
	selectNewLine(a)
	p.Press("c")
	require.True(tt, a.editing.Peek())
	p.Press("ctrl+t")
	require.True(tt, a.switcher.Visible.Peek())
	swFooter := pilotFooterLine(p)
	require.Contains(tt, swFooter, "Enter switch")
	require.Contains(tt, swFooter, "Esc close")
	require.NotContains(tt, swFooter, "Draft open")
	require.NotContains(tt, swFooter, "save draft")
	p.Press("escape")
}

func TestFooterComposerCtrlEnterWorksOnComposerButtons(tt *testing.T) {
	a := appFixture(tt)
	a.copyFeedback = func(string) error { return nil }
	p := t.NewPilot(tt, a, 120, 30)
	selectNewLine(a)
	p.Press("c")
	p.Type("Submit from button focus.")

	// Tab to the Save button: footer still advertises ^Enter add & submit, and it works.
	p.Press("tab")
	require.Equal(tt, "aside-save-comment", p.FocusedID())
	require.Contains(tt, pilotFooterLine(p), "^Enter add & submit")
	p.Press("ctrl+enter")
	require.False(tt, a.editing.Peek())
	require.Len(tt, a.review.Threads, 1)
	require.True(tt, a.review.Threads[0].Submitted, "ctrl+enter on composer button must save and submit")
}

func TestFooterLargeDiffEmptyFileAndBinarySingleFile(tt *testing.T) {
	tt.Run("large-diff", func(tt *testing.T) {
		store, r := largeDiffFixture(tt)
		a := NewAside(store, r, DefaultAsideInitialState())
		a.selectFile("big.go")
		p := t.NewPilot(tt, a, 120, 24)
		t.RequestFocus(viewerScrollID)
		p.Advance(time.Millisecond)
		largeFooter := pilotFooterLine(p)
		require.Contains(tt, largeFooter, "Enter show diff")
		require.NotContains(tt, largeFooter, "j/k hunks")
		require.NotContains(tt, largeFooter, "c comment")

		// Also in file tree on big.go: Enter show diff.
		t.RequestFocus(filesTreeID)
		p.Advance(time.Millisecond)
		require.Contains(tt, pilotFooterLine(p), "Enter show diff")
		require.NotContains(tt, pilotFooterLine(p), "j/k hunks")
	})

	tt.Run("single-binary", func(tt *testing.T) {
		binStore := ReviewStore{Dir: tt.TempDir()}
		binDiff := "diff --git a/logo.png b/logo.png\nBinary files a/logo.png and b/logo.png differ\n"
		binRev, err := binStore.Open("/bin", "Binary", "worktree", ReviewSnapshot{Diff: binDiff, Base: "b", Head: "h", Files: []string{"logo.png"}})
		require.NoError(tt, err)
		binApp := NewAside(binStore, binRev, DefaultAsideInitialState())
		binApp.selectFile("logo.png")
		bp := t.NewPilot(tt, binApp, 120, 24)
		t.RequestFocus(viewerScrollID)
		bp.Advance(time.Millisecond)
		binFooter := pilotFooterLine(bp)
		require.Contains(tt, binFooter, "C comment on file")
		require.NotContains(tt, binFooter, "n/p files")
	})
}

func TestFooterEmptyStatesAndOverviewFocusTruthfulness(tt *testing.T) {
	a := multiDirApp(tt)
	p := t.NewPilot(tt, a, 120, 30)

	// Review Overview: focusing the file tree (empty cursor) does NOT show dead Enter review.
	require.Equal(tt, filesTreeID, p.FocusedID())
	require.NotContains(tt, pilotFooterLine(p), "Enter review")

	// Focusing the overview primary button shows Enter start reviewing.
	t.RequestFocus(viewerScrollID)
	p.Advance(time.Millisecond)
	require.Contains(tt, pilotFooterLine(p), "Enter start reviewing")

	// Empty filter state: shows clear filter, not clean-tree refresh.
	a.filter.SetText("zzz-no-match")
	a.onFilterChange()
	t.RequestFocus(viewerScrollID)
	p.Advance(time.Millisecond)
	emptyFilterFooter := pilotFooterLine(p)
	require.Contains(tt, emptyFilterFooter, "clear filter")
	require.Contains(tt, emptyFilterFooter, "search all files")

	// When allFiles is already true, empty filter does NOT advertise all files.
	a.toggleAllFiles()
	p.Advance(time.Millisecond)
	require.NotContains(tt, pilotFooterLine(p), "all files")

	// Empty compare state (no files in compare) shows show full review, not all files.
	a.clearFilter()
	a.allFiles.Set(false)
	a.compareFrom = a.review.Current
	a.files = map[string]*DiffFile{}
	a.paths = nil
	a.active = ""
	a.activeDir = ""
	a.bump()
	t.RequestFocus(viewerScrollID)
	p.Advance(time.Millisecond)
	cmpFooter := pilotFooterLine(p)
	require.Contains(tt, cmpFooter, "show full review")
	require.NotContains(tt, cmpFooter, "all files")

	// Whitespace-only empty state shows show whitespace, not all files.
	a.compareFrom = ""
	a.ignoreWhitespace.Set(true)
	a.bump()
	t.RequestFocus(viewerScrollID)
	p.Advance(time.Millisecond)
	wsFooter := pilotFooterLine(p)
	require.Contains(tt, wsFooter, "show whitespace")
	require.NotContains(tt, wsFooter, "all files")
}

func TestFooterReviewNavigatorWalkthroughAndDiscardCleanup(tt *testing.T) {
	tt.Run("walkthrough-and-navigator", func(tt *testing.T) {
		store := ReviewStore{Dir: tt.TempDir()}
		r, err := store.Open("/wt", "Walkthrough review", "worktree", ReviewSnapshot{
			Diff:  twoFileFixture,
			Base:  "base",
			Head:  "working-tree",
			Files: []string{"alpha.go", "beta.go"},
		})
		require.NoError(tt, err)
		r, err = store.PublishWalkthrough(r.ID, "agent", &WalkthroughInput{
			Key:   "wt-1",
			Title: "Trace",
		}, []AnnotationInput{
			{Key: "s1", Title: "First", Snapshot: r.Current, Path: "alpha.go", Side: "new", Start: 2, End: 2, Kind: "explanation", Body: "Step 1"},
			{Key: "s2", Title: "Second", Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Step 2"},
		}, true)
		require.NoError(tt, err)
		// Resolve step 2 so we can verify Walkthrough tab shows x reopen (not x resolve).
		r, err = store.SetStatus(r.ID, r.Threads[1].ID, "resolved", localUser)
		require.NoError(tt, err)

		a := NewAside(store, r, DefaultAsideInitialState())
		p := t.NewPilot(tt, a, 120, 30)
		a.startWalkthrough()
		p.Advance(time.Millisecond)

		// Step 1 untouched guide on Walkthrough tab -> x done.
		require.Contains(tt, pilotFooterLine(p), "[/] step 1/2")
		require.Contains(tt, pilotFooterLine(p), "x done")
		require.Contains(tt, pilotFooterLine(p), "T comments")

		// Mark step 1 done -> x unread.
		p.Press("x")
		require.Contains(tt, pilotFooterLine(p), "x unread")

		// Hide resolved comments so the Comments tab is empty, then switch to Comments tab
		// while the untouched guide thread is still active: [/] must NOT be shown.
		a.hideResolved.Set(true)
		a.syncReviewNavigator()
		p.Press("T")
		require.Equal(tt, navTabComments, a.navTab)
		require.NotContains(tt, pilotFooterLine(p), "[/]")

		// Back to Walkthrough tab, step 2 (resolved finding) -> x reopen.
		p.Press("T")
		p.Press("]")
		require.Contains(tt, pilotFooterLine(p), "[/] step 2/2")
		require.Contains(tt, pilotFooterLine(p), "x reopen")

		// Focusing the review navigator list shows j/k + Enter view + h/l comments without duplicating [/] or T.
		t.RequestFocus(reviewListID)
		p.Advance(time.Millisecond)
		navFooter := pilotFooterLine(p)
		require.Contains(tt, navFooter, "j/k step 2/2")
		require.Contains(tt, navFooter, "Enter view")
		require.Contains(tt, navFooter, "h/l comments")
		require.NotContains(tt, navFooter, "[/]")
		require.NotContains(tt, navFooter, "T comments")
	})

	tt.Run("focused-card-overrides-active-thread", func(tt *testing.T) {
		a2 := appFixture(tt)
		r2, err := a2.store.Publish(a2.review.ID, localUser, []AnnotationInput{annotation(a2.review, "draft-one")}, false)
		require.NoError(tt, err)
		r2, err = a2.store.Publish(a2.review.ID, "agent", []AnnotationInput{{Key: "sub-two", Snapshot: r2.Current, Path: "main.go", Side: "new", Start: 6, End: 6, Kind: "finding", Body: "Submitted finding"}}, true)
		require.NoError(tt, err)
		a2.apply(r2)
		a2.focusComment(r2.Threads[0].ID) // draft thread is active (e edit / x discard)
		p2 := t.NewPilot(tt, a2, 120, 36)
		t.RequestFocus("reply-" + r2.Threads[1].ID) // focus submitted thread's Reply button
		p2.Advance(time.Millisecond)
		cardFooter := pilotFooterLine(p2)
		require.Contains(tt, cardFooter, "Enter/e reply")
		require.Contains(tt, cardFooter, "x resolve")
		require.NotContains(tt, cardFooter, "edit")
		require.NotContains(tt, cardFooter, "discard")
	})

	tt.Run("discard-cleared-on-navigation", func(tt *testing.T) {
		da := draftFixture(tt)
		da.nextThread(1)
		da.discardDraft()
		require.NotEmpty(tt, da.discarding)
		da.selectFile("README.md")
		require.Empty(tt, da.discarding, "selectFile must clear stale discard confirmation")
		dp := t.NewPilot(tt, da, 120, 24)
		require.NotContains(tt, pilotFooterLine(dp), "confirm discard")
	})
}

func TestFooterJumpModeHidesUnusedBackspaceAndDimsCTAs(tt *testing.T) {
	a := draftFixture(tt)
	a.captured = "before"
	a.setWorktrees([]worktreeEntry{
		{Worktree: Worktree{Path: a.review.Repo, Main: true}, Project: "fixture", ReviewID: a.review.ID, Fingerprint: "after"},
	})
	p := t.NewPilot(tt, a, 120, 24)

	p.Press("ctrl+o")
	require.True(tt, a.jump.IsActive())
	jf := pilotFooterLine(p)
	require.Contains(tt, jf, "Jump")
	require.Contains(tt, jf, "a–z / 0–9 jump")
	require.Contains(tt, jf, "Esc cancel")
	require.NotContains(tt, jf, "Backspace undo", "Backspace is a no-op before typing a prefix")
	// Right-hand CTAs remain mounted (for Jump target 5 on aside-stale) but non-clickable.
	p.Click("aside-footer-palette")
	require.False(tt, a.palette.Visible.Peek())
}
