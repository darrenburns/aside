package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func typeJumpKey(p *t.Pilot, key string) {
	for _, r := range key {
		p.Press(string(r))
	}
}

// readJumpPills reads all jump overlay pills on row y between [fromX, toX) by
// detecting the accent background used by Jumper labels.
func readJumpPills(p *t.Pilot, y, fromX, toX int) []string {
	buf := p.Buffer()
	theme, _ := t.GetTheme(t.CurrentThemeName())
	ar, ag, ab := theme.Accent.RGB()
	var pills []string
	for x := fromX; x < toX && x < buf.Width(); x++ {
		c := buf.CellAt(x, y)
		if c == nil || c.Style.Bg == nil {
			continue
		}
		// Match cells whose background equals the theme's accent color.
		r, g, b, _ := c.Style.Bg.RGBA()
		if uint8(r>>8) != ar || uint8(g>>8) != ag || uint8(b>>8) != ab {
			continue
		}
		var sb strings.Builder
		for x < toX && x < buf.Width() {
			cell := buf.CellAt(x, y)
			if cell == nil || cell.Style.Bg == nil {
				break
			}
			cr, cg, cb, _ := cell.Style.Bg.RGBA()
			if uint8(cr>>8) != ar || uint8(cg>>8) != ag || uint8(cb>>8) != ab {
				break
			}
			if cell.Content == "" {
				sb.WriteByte(' ')
			} else {
				sb.WriteString(cell.Content)
			}
			x++
		}
		if trimmed := strings.TrimSpace(sb.String()); trimmed != "" {
			pills = append(pills, trimmed)
		}
	}
	return pills
}

func firstDynamicPillForRowWithText(tt *testing.T, p *t.Pilot, text string, fromX, toX int) string {
	tt.Helper()
	_, y, ok := findScreenText(p, text, fromX, toX)
	require.True(tt, ok, "%q not found on screen in [%d,%d):\n%s", text, fromX, toX, p.ScreenText())
	pills := readJumpPills(p, y, fromX, toX)
	require.NotEmpty(tt, pills, "no jump pill found on row %d (%q):\n%s", y, text, p.ScreenText())
	// When a static digit sits on the container's first row, the item's dynamic hint follows it.
	for _, pill := range pills {
		if len(pill) > 0 && (pill[0] < '0' || pill[0] > '9') {
			return pill
		}
	}
	return pills[0]
}

func firstPillAtWidget(tt *testing.T, p *t.Pilot, widgetID string) string {
	tt.Helper()
	b, ok := p.Bounds(widgetID)
	require.True(tt, ok, "widget %q has no bounds", widgetID)
	pills := readJumpPills(p, b.Y, b.X, b.X+b.Width+8)
	require.NotEmpty(tt, pills, "no jump pill on widget %q at (%d,%d):\n%s", widgetID, b.X, b.Y, p.ScreenText())
	return pills[0]
}

func TestJumpModeToggleExitAndStaticTargets(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := navigatorFixture(tt, 2)
	a.toggleAllFiles()
	p := t.NewPilot(tt, a, 120, 32)
	t.RequestFocus(viewerScrollID)
	p.Advance(time.Millisecond)

	// Enter jump mode with Ctrl+O.
	p.Press("ctrl+o")
	require.True(tt, a.jump.IsActive())
	require.Contains(tt, p.ScreenText(), "JUMP")
	require.Contains(tt, p.ScreenText(), "Type a label to jump")

	// Escape leaves jump mode without altering focus or opening anything.
	p.Press("escape")
	require.False(tt, a.jump.IsActive())
	require.Equal(tt, viewerScrollID, p.FocusedID())

	// Toggle key leaves jump mode.
	p.Press("ctrl+o")
	require.True(tt, a.jump.IsActive())
	p.Press("ctrl+o")
	require.False(tt, a.jump.IsActive())

	// Unmatched key (such as 'z' or 'q') exits jump mode without running the underlying command.
	wholeBefore := a.wholeFile[a.active]
	p.Press("ctrl+o")
	p.Press("z")
	require.False(tt, a.jump.IsActive())
	require.Equal(tt, wholeBefore, a.wholeFile[a.active], "unmatched key must be dropped, not passed to toggleWholeFile")

	// Click anywhere leaves jump mode.
	p.Press("ctrl+o")
	require.True(tt, a.jump.IsActive())
	p.ClickAt(40, 10)
	require.False(tt, a.jump.IsActive())

	// Static targets: 1 -> file tree, 3 -> comments navigator, 2 -> diff viewer, 0 -> brand toggles sidebar.
	p.Press("ctrl+o")
	p.Press("1")
	require.False(tt, a.jump.IsActive())
	require.Equal(tt, filesTreeID, p.FocusedID())

	p.Press("ctrl+o")
	p.Press("3")
	require.Equal(tt, reviewListID, p.FocusedID())

	p.Press("ctrl+o")
	p.Press("2")
	require.Equal(tt, viewerScrollID, p.FocusedID())

	require.True(tt, a.sidebarVisible.Peek())
	p.Press("ctrl+o")
	p.Press("0")
	require.False(tt, a.sidebarVisible.Peek(), "0 on Aside header brand toggles sidebar")
	p.Press("ctrl+o")
	p.Press("0")
	require.True(tt, a.sidebarVisible.Peek())
}

func TestJumpModeHeaderAlertsRoundBannerAndResolvedToggle(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := navigatorFixture(tt, 2)
	// Resolve one thread so the navigator shows the resolved toggle.
	r, err := a.store.SetStatus(a.review.ID, a.review.Threads[0].ID, "resolved", localUser)
	require.NoError(tt, err)
	a.apply(r)

	// Set up header alerts and round banner.
	a.worktrees = []worktreeEntry{
		{Worktree: Worktree{Path: "/other", Branch: "feat"}, Project: "other", Source: "worktree", ReviewID: "other-rev", Unread: 2},
	}
	a.incoming = []incomingReview{{ReviewID: "inc-1", Label: "PR #99"}}
	a.roundBanner = &roundUpdateBanner{FromSnapshot: a.review.Current, ToSnapshot: a.review.Current, Round: 2, Files: 1}
	a.captured = "dirty-different-fingerprint"
	a.bump()

	p := t.NewPilot(tt, a, 120, 32)
	// Verify resolved toggle via static key 9.
	require.False(tt, a.hideResolved.Peek())
	p.Press("ctrl+o")
	p.Press("9")
	require.True(tt, a.hideResolved.Peek(), "9 toggles resolved visibility")

	// Verify round banner compare toggle via static key 7 (when snapshot differs) and dismiss via 8.
	a.roundBanner.FromSnapshot = "missing-snap"
	a.bump()
	p.Press("ctrl+o")
	p.Press("8")
	require.Nil(tt, a.roundBanner, "8 dismisses round banner")

	// Add a second snapshot with matching tree ref so round compare ('7') toggles compare mode cleanly.
	snap2Diff := "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1,5 +1,6 @@\n package main\n \n func greeting() string {\n-    return \"Hello\"\n+    // Welcome everyone.\n+    return \"Hello, round 2!\"\n }\n"
	r2, err := a.store.Open(a.review.Repo, a.review.Title, a.review.Source, ReviewSnapshot{Diff: snap2Diff, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	a.roundBanner = &roundUpdateBanner{FromSnapshot: a.review.Current, ToSnapshot: r2.Current, Round: 2, Files: 1}
	a.apply(r2)
	p.Advance(time.Millisecond)
	require.Empty(tt, a.compareFrom)
	p.Press("ctrl+o")
	p.Press("7")
	require.NotEmpty(tt, a.compareFrom, "7 toggles round comparison")

	// Verify header worktree alert via static key 6 opens switcher.
	p.Press("ctrl+o")
	p.Press("6")
	require.True(tt, a.switcher.Visible.Peek(), "6 on unread-elsewhere alert opens switcher")
	// Ctrl+O does not activate Jump mode over Switcher either.
	p.Press("ctrl+o")
	require.False(tt, a.jump.IsActive())
	p.Press("escape")
	require.False(tt, a.switcher.Visible.Peek())

	// Verify queued incoming alert via static key 4 opens the queued review.
	incRev, err := a.store.Open("/queued-repo", "Queued PR", "pr", ReviewSnapshot{Diff: twoFileFixture, Base: "b", Head: "h"})
	require.NoError(tt, err)
	a.incoming = []incomingReview{{ReviewID: incRev.ID, Label: "PR #99"}}
	a.bump()
	p.Advance(time.Millisecond)
	p.Press("ctrl+o")
	p.Press("4")
	require.Equal(tt, incRev.ID, a.review.ID, "4 on incoming alert opens queued review")

	// Verify stale alert via static key 5 triggers refresh on pinned review.
	a.captured = "stale-fingerprint"
	a.worktrees = []worktreeEntry{
		{Worktree: Worktree{Path: a.review.Repo}, ReviewID: a.review.ID, Fingerprint: "newer-fingerprint"},
	}
	a.bump()
	p.Advance(time.Millisecond)
	require.True(tt, a.activeStale())
	p.Press("ctrl+o")
	p.Press("5")
	require.Contains(tt, a.status.Peek(), "Review reloaded")
}

func TestJumpModeDynamicTreeNodesNavigatorCardsAndButtons(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{
		{Key: "alpha", Snapshot: r.Current, Path: "alpha.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Alpha comment"},
		{Key: "beta", Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Beta comment"},
		{Key: "beta-res", Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 4, End: 4, Kind: "finding", Body: "Resolved beta item"},
	}, true)
	require.NoError(tt, err)
	r, err = store.SetStatus(r.ID, r.Threads[2].ID, "resolved", localUser)
	require.NoError(tt, err)

	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("alpha.go")
	p := t.NewPilot(tt, a, 120, 36)
	t.RequestFocus(viewerScrollID)
	p.Advance(time.Millisecond)

	// 1. Dynamic hint on visible tree node switches to beta.go and focuses tree.
	p.Press("ctrl+o")
	betaTreeHint := firstDynamicPillForRowWithText(tt, p, "beta.go", 0, 30)
	typeJumpKey(p, betaTreeHint)
	require.Equal(tt, "beta.go", a.active)
	require.Equal(tt, filesTreeID, p.FocusedID())

	// 2. Dynamic hint on comment list entry (even under a file header) jumps back to alpha.go's thread!
	p.Press("ctrl+o")
	alphaEntryHint := firstPillAtWidget(tt, p, "review-entry-"+r.Threads[0].ID)
	typeJumpKey(p, alphaEntryHint)
	require.Equal(tt, "alpha.go", a.active)
	require.Equal(tt, r.Threads[0].ID, a.activeThread)
	require.Equal(tt, reviewListID, p.FocusedID())

	// 3. Switch to beta.go, clear activeThread via tree, then jump to collapsed resolved bar and expand it.
	a.selectFile("beta.go")
	p.Advance(time.Millisecond)
	p.Press("ctrl+o")
	collapsedHint := firstPillAtWidget(tt, p, "collapsed-"+r.Threads[2].ID)
	typeJumpKey(p, collapsedHint)
	require.Equal(tt, "collapsed-"+r.Threads[2].ID, p.FocusedID())
	require.Equal(tt, r.Threads[2].ID, a.activeThread)
	require.True(tt, a.isThreadCollapsed(a.review.Threads[2]))
	p.Press("enter")
	require.False(tt, a.isThreadCollapsed(a.review.Threads[2]), "Enter expands jumped collapsed bar")

	// 4. Jump to an expanded comment card header focuses that thread and viewerScrollID.
	a.activeThread = ""
	p.Advance(time.Millisecond)
	p.Press("ctrl+o")
	cardHint := firstPillAtWidget(tt, p, "anchor-"+r.Threads[1].ID)
	typeJumpKey(p, cardHint)
	require.Equal(tt, r.Threads[1].ID, a.activeThread)
	require.Equal(tt, viewerScrollID, p.FocusedID())

	// 5. Jump to a Reply button inside the card focuses the button cleanly.
	p.Press("ctrl+o")
	replyHint := firstPillAtWidget(tt, p, "reply-"+r.Threads[1].ID)
	typeJumpKey(p, replyHint)
	require.Equal(tt, "reply-"+r.Threads[1].ID, p.FocusedID())
}

func TestJumpModeAcrossOverviewDirectoryAndStandbyViews(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	tt.Run("overview_and_directory", func(tt *testing.T) {
		a := multiDirApp(tt)
		r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{
			{Key: "k1", Snapshot: a.review.Current, Path: "internal/app/app.go", Side: "new", Start: 4, End: 5, Kind: "finding", Body: "Check initOverview"},
		}, true)
		require.NoError(tt, err)
		a.apply(r)
		p := t.NewPilot(tt, a, 120, 36)

		// Review Overview: static '2' focuses primary Start reviewing button (viewerScrollID).
		require.True(tt, a.showingOverview())
		p.Press("ctrl+o")
		p.Press("2")
		require.Equal(tt, viewerScrollID, p.FocusedID())

		// Dynamic hint on an overview file row selects that row and focuses the overview list.
		p.Press("ctrl+o")
		rowHint := firstDynamicPillForRowWithText(tt, p, "empty_state.go", 32, 118)
		typeJumpKey(p, rowHint)
		require.Equal(tt, overviewFocusPrefix+"files", p.FocusedID())
		p.Press("enter")
		require.Equal(tt, "internal/app/empty_state.go", a.active)

		// Directory Overview: select directory, then jump to Copy path button via dynamic hint.
		a.selectDir("internal/app")
		p.Advance(time.Millisecond)
		p.Press("ctrl+o")
		copyHint := firstPillAtWidget(tt, p, overviewFocusPrefix+"dir-copy-path")
		typeJumpKey(p, copyHint)
		require.Equal(tt, overviewFocusPrefix+"dir-copy-path", p.FocusedID())
	})

	tt.Run("standby", func(tt *testing.T) {
		standbyAside := NewAside(ReviewStore{Dir: tt.TempDir()}, nil, DefaultAsideInitialState())
		standbyAside.worktreesLoaded = true
		standbyAside.worktrees = []worktreeEntry{
			{Worktree: Worktree{Path: "/tmp/repo", Branch: "main", Main: true}, Project: "repo", ReviewID: "rev-1"},
		}
		standbyAside.bump()
		pStandby := t.NewPilot(tt, standbyAside, 100, 26)
		pStandby.Press("ctrl+o")
		pStandby.Press("1")
		require.Equal(tt, "aside-standby-switcher", pStandby.FocusedID())
	})

	tt.Run("standby_empty", func(tt *testing.T) {
		emptyStandby := NewAside(ReviewStore{Dir: tt.TempDir()}, nil, DefaultAsideInitialState())
		emptyStandby.worktreesLoaded = true
		emptyStandby.bump()
		pEmpty := t.NewPilot(tt, emptyStandby, 100, 26)
		pEmpty.Press("ctrl+o")
		require.True(tt, emptyStandby.jump.IsActive())
		pEmpty.Press("escape")
		require.False(tt, emptyStandby.jump.IsActive())
	})
}

func TestJumpModeComposerPromptsAndModalsInteraction(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := appFixture(tt)
	a.toggleAllFiles()
	p := t.NewPilot(tt, a, 120, 32)
	selectNewLine(a)
	p.Press("c")
	require.True(tt, a.editing.Peek())
	require.Equal(tt, editorID, p.FocusedID())
	p.Type("Draft body")

	// 1. Inside composer FocusTrap: Ctrl+O only labels composer controls (not sidebar),
	// and unmatched keys/escape do not insert text into the editor.
	p.Press("ctrl+o")
	require.True(tt, a.jump.IsActive())
	sidebarB, ok := p.Bounds(filesTreeID)
	require.True(tt, ok)
	require.Empty(tt, readJumpPills(p, sidebarB.Y, sidebarB.X, sidebarB.X+sidebarB.Width), "FocusTrap keeps jump targets inside composer")
	p.Press("z")
	require.False(tt, a.jump.IsActive())
	require.Equal(tt, "Draft body", a.editor.GetText())

	// Jump to Save button ('s') inside composer trap.
	p.Press("ctrl+o")
	p.Press("s")
	require.Equal(tt, "aside-save-comment", p.FocusedID())

	// Jump back to editor ('e').
	p.Press("ctrl+o")
	p.Press("e")
	require.Equal(tt, editorID, p.FocusedID())

	// 2. When focus leaves composer to sidebar while editing stays open, 'e' returns to composer.
	clickSidebarText(tt, p, "main.go")
	require.Equal(tt, filesTreeID, p.FocusedID())
	require.True(tt, a.editing.Peek())
	p.Press("ctrl+o")
	p.Press("e")
	require.Equal(tt, editorID, p.FocusedID())
	p.Press("escape")
	require.False(tt, a.editing.Peek())

	// 3. Text prompts (Filter /, Find Ctrl+F, Go to line Ctrl+G):
	// Ctrl+O activates Jump mode without typing into the input; Escape restores input intact;
	// jumping outside closes prompt cleanly without stranding keys.
	p.Press("/")
	p.Type("main")
	require.Equal(tt, filterID, p.FocusedID())
	p.Press("ctrl+o")
	require.True(tt, a.jump.IsActive())
	p.Press("escape")
	require.False(tt, a.jump.IsActive())
	require.Equal(tt, filterID, p.FocusedID())
	require.Equal(tt, "main", a.filter.GetText())

	p.Press("ctrl+o")
	p.Press("2")
	require.Equal(tt, viewerScrollID, p.FocusedID())
	require.False(tt, a.filtering.Peek())
	require.True(tt, hasKeybind(p, "q"), "plain keys work after jumping away from prompt")

	// Clear filter, then verify Ctrl+O works cleanly with Find prompt.
	a.clearFilter()
	p.Advance(time.Millisecond)
	p.Press("ctrl+f")
	p.Type("Hello")
	require.Equal(tt, diffSearchID, p.FocusedID())
	p.Press("ctrl+o")
	p.Press("escape")
	require.Equal(tt, diffSearchID, p.FocusedID())
	require.Equal(tt, "Hello", a.diffSearch.GetText())
	p.Press("ctrl+o")
	p.Press("2")
	require.Equal(tt, viewerScrollID, p.FocusedID())
	require.False(tt, a.searching.Peek())

	// 4. CommandPalette & Switcher: Ctrl+O does not activate Jump mode over modals,
	// and selecting "Jump mode" from CommandPalette activates Jump mode after closing palette.
	p.Press("ctrl+p")
	require.True(tt, a.palette.Visible.Peek())
	p.Press("ctrl+o")
	require.False(tt, a.jump.IsActive(), "Ctrl+O must not open Jump mode over CommandPalette")
	p.Type("Jump mode")
	p.Press("enter")
	require.False(tt, a.palette.Visible.Peek())
	require.True(tt, a.jump.IsActive(), "CommandPalette 'Jump mode' item activates Jump mode")
	p.Press("escape")
	require.False(tt, a.jump.IsActive())
}

func TestJumpModeMultiCharHintsNarrowingAndBackspace(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	var diff strings.Builder
	files := make([]string, 30)
	for i := range files {
		name := fmt.Sprintf("file_%02d.go", i)
		files[i] = name
		fmt.Fprintf(&diff, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1 +1 @@\n-old\n+new\n", name, name, name, name)
	}
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/many", "Many files", "worktree", ReviewSnapshot{Diff: diff.String(), Base: "base", Head: "working-tree", Files: files})
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	p := t.NewPilot(tt, a, 120, 42)

	p.Press("ctrl+o")
	// Locate a two-character hint on one of the tree rows.
	var twoCharHint, targetFile string
	for i := len(files) - 1; i >= 0; i-- {
		if _, y, ok := findScreenText(p, files[i], 0, 30); ok {
			for _, pill := range readJumpPills(p, y, 0, 30) {
				if len(pill) == 2 {
					twoCharHint, targetFile = pill, files[i]
					break
				}
			}
		}
		if twoCharHint != "" {
			break
		}
	}
	require.NotEmpty(tt, twoCharHint, "expected at least one 2-char dynamic hint with 30+ targets")

	p.Press(twoCharHint[:1])
	require.True(tt, a.jump.IsActive())
	require.Equal(tt, twoCharHint[:1], a.jump.Typed())
	require.Contains(tt, p.ScreenText(), fmt.Sprintf("Jump %q", twoCharHint[:1]))

	p.Press("backspace")
	require.Equal(tt, "", a.jump.Typed())

	typeJumpKey(p, twoCharHint)
	require.False(tt, a.jump.IsActive())
	require.Equal(tt, targetFile, a.active)
	require.Equal(tt, filesTreeID, p.FocusedID())
}

func TestSnapshotAsideJumpModeDiffAndOverview(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := navigatorFixture(tt, 2)
	r, err := a.store.SetStatus(a.review.ID, a.review.Threads[1].ID, "resolved", localUser)
	require.NoError(tt, err)
	a.apply(r)
	a.jump.Activate()
	t.AssertSnapshotNamed(tt, "TestSnapshotAsideJumpMode_diff", a, 118, 34, "Jump mode overlay in diff view with static landmark numbers, dynamic tree/navigator/card/button hints, and JUMP status bar")

	o := multiDirApp(tt)
	r2, err := o.store.Publish(o.review.ID, "agent", []AnnotationInput{
		{Key: "k1", Snapshot: o.review.Current, Path: "internal/app/app.go", Side: "new", Start: 4, End: 5, Kind: "finding", Body: "Verify initOverview"},
	}, true)
	require.NoError(tt, err)
	o.apply(r2)
	o.jump.Activate()
	t.AssertSnapshotNamed(tt, "TestSnapshotAsideJumpMode_overview", o, 118, 34, "Jump mode overlay in Review Overview with static and dynamic hints on buttons, rows, tree, and navigator")
}
