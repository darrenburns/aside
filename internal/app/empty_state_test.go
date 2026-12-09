package app

import (
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

const multiDirFixture = "" +
	"diff --git a/cmd/aside/main.go b/cmd/aside/main.go\n" +
	"index 1111111..2222222 100644\n" +
	"--- a/cmd/aside/main.go\n" +
	"+++ b/cmd/aside/main.go\n" +
	"@@ -1,3 +1,5 @@\n" +
	" package main\n" +
	" \n" +
	"+// CLI entry point.\n" +
	" func main() {\n" +
	"+    run()\n" +
	" }\n" +
	"diff --git a/internal/app/app.go b/internal/app/app.go\n" +
	"index 1111111..2222222 100644\n" +
	"--- a/internal/app/app.go\n" +
	"+++ b/internal/app/app.go\n" +
	"@@ -1,4 +1,6 @@\n" +
	" package app\n" +
	" \n" +
	"-func boot() {}\n" +
	"+func boot() {\n" +
	"+    initOverview()\n" +
	"+    initTree()\n" +
	"+}\n" +
	"diff --git a/internal/app/empty_state.go b/internal/app/empty_state.go\n" +
	"new file mode 100644\n" +
	"index 0000000..3333333\n" +
	"--- /dev/null\n" +
	"+++ b/internal/app/empty_state.go\n" +
	"@@ -0,0 +1,4 @@\n" +
	"+package app\n" +
	"+\n" +
	"+func initOverview() {}\n" +
	"+func initTree() {}\n" +
	"diff --git a/internal/app/sub/helper.go b/internal/app/sub/helper.go\n" +
	"index 1111111..2222222 100644\n" +
	"--- a/internal/app/sub/helper.go\n" +
	"+++ b/internal/app/sub/helper.go\n" +
	"@@ -1,3 +1,3 @@\n" +
	" package sub\n" +
	"-func oldHelper() {}\n" +
	"+func newHelper() {}\n" +
	"diff --git a/README.md b/README.md\n" +
	"index 1111111..2222222 100644\n" +
	"--- a/README.md\n" +
	"+++ b/README.md\n" +
	"@@ -1,2 +1,3 @@\n" +
	" # Aside\n" +
	"+Added review and directory overviews.\n"

func multiDirApp(tt *testing.T) *Aside {
	tt.Helper()
	store := ReviewStore{Dir: tt.TempDir()}
	snap := ReviewSnapshot{
		Diff: multiDirFixture,
		Base: "9a8b7c6d",
		Head: "1f2e3d4c",
		Files: []string{
			"README.md",
			"cmd/aside/main.go",
			"internal/app/app.go",
			"internal/app/empty_state.go",
			"internal/app/sub/helper.go",
		},
	}
	r, err := store.Open("/aside", "Improve empty states", "worktree", snap)
	require.NoError(tt, err)
	return NewAside(store, r, DefaultAsideInitialState())
}

func TestAsideStartsOnReviewOverviewAndOpensFirstUnseen(tt *testing.T) {
	a := multiDirApp(tt)
	require.Empty(tt, a.active)
	require.Empty(tt, a.activeDir)
	require.True(tt, a.showingOverview())
	require.Empty(tt, a.tree.CursorPath.Peek())

	// Pressing Enter on the overview opens the first file.
	a.overviewPrimaryAction()
	require.Equal(tt, a.paths[0], a.active)
	require.False(tt, a.showingOverview())

	// Mark first file seen, return to overview, and Enter should open the next unseen file.
	a.markSeen()
	require.True(tt, a.isSeen(a.paths[0]))
	a.showOverview()
	require.True(tt, a.showingOverview())
	a.overviewPrimaryAction()
	require.Equal(tt, a.paths[1], a.active)
}

func TestAsideDirectoryOverviewSelectionAndActions(tt *testing.T) {
	a := multiDirApp(tt)
	a.selectDir("internal/app")
	require.Empty(tt, a.active)
	require.Equal(tt, "internal/app", a.activeDir)
	require.True(tt, a.showingOverview())
	require.Equal(tt, a.dirTreePaths["internal/app"], a.tree.CursorPath.Peek())

	// Copying path while viewing a directory copies "<dir>/".
	var copied string
	a.copyFeedback = func(s string) error { copied = s; return nil }
	a.copySelectionOrPath()
	require.Equal(tt, "internal/app/", copied)

	// Marking seen on a directory toggles seen on all descendant files.
	a.markSeen()
	seen, total := a.dirSeenProgress("internal/app")
	require.Equal(tt, 3, total)
	require.Equal(tt, 3, seen)
	require.False(tt, a.isSeen("README.md"))

	// Pressing m again clears seen marks for that directory only.
	a.markSeen()
	seen, total = a.dirSeenProgress("internal/app")
	require.Equal(tt, 0, seen)
	require.Equal(tt, 3, total)

	// Enter in the tree expands a collapsed directory before opening its first file.
	tp := a.dirTreePaths["internal/app"]
	a.tree.Collapse(tp)
	require.True(tt, a.tree.IsCollapsed(tp))
	a.openTreeFile(DiffTreeNodeData{Path: "internal/app", IsDir: true})
	require.False(tt, a.tree.IsCollapsed(tp))
	require.Equal(tt, "internal/app", a.activeDir)

	// Enter again on the expanded directory opens its first file.
	a.openTreeFile(DiffTreeNodeData{Path: "internal/app", IsDir: true})
	require.Equal(tt, "internal/app/sub/helper.go", a.active)
	require.Empty(tt, a.activeDir)
}

func TestAsideEmptyStatesContextActions(tt *testing.T) {
	a := multiDirApp(tt)

	// Empty filter -> Enter clears filter.
	a.filter.SetText("does-not-exist")
	a.onFilterChange()
	require.Empty(tt, a.paths)
	require.Equal(tt, "No matches", a.emptyStateTag())
	a.overviewPrimaryAction()
	require.Empty(tt, a.filter.GetText())
	require.NotEmpty(tt, a.paths)

	// Clean working tree -> Enter switches to all files.
	r, err := a.store.Open(a.review.Repo, a.review.Title, a.review.Source, ReviewSnapshot{
		Diff:  "",
		Base:  "base1234",
		Head:  "working-tree",
		Files: []string{"README.md"},
	})
	require.NoError(tt, err)
	a.apply(r)
	require.Empty(tt, a.paths)
	require.Equal(tt, "Clean tree", a.emptyStateTag())
	a.overviewPrimaryAction()
	require.True(tt, a.allFiles.Peek())
	require.Equal(tt, []string{"README.md"}, a.paths)
}

func TestAsideOverviewInPaletteAndSearchGuards(tt *testing.T) {
	a := multiDirApp(tt)

	// On overview, search/jump/comment guard cleanly instead of opening broken prompts.
	a.openDiffSearch()
	require.False(tt, a.searching.Peek())
	a.openJumpToLine()
	require.False(tt, a.jumping.Peek())
	a.beginComment()
	require.False(tt, a.editing.Peek())

	// Command palette exposes "Show review overview" once a file or directory is selected.
	hasOverviewCmd := func() bool {
		for _, item := range a.paletteItems() {
			if item.Label == "Show review overview" {
				return true
			}
		}
		return false
	}
	require.False(tt, hasOverviewCmd())
	a.selectDir("internal/app")
	require.True(tt, hasOverviewCmd())
	a.showOverview()
	require.Empty(tt, a.activeDir)
	require.False(tt, hasOverviewCmd())
}

func TestSnapshotAsideReviewOverview(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := multiDirApp(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{
		{Key: "k1", Snapshot: a.review.Current, Path: "internal/app/app.go", Side: "new", Start: 4, End: 5, Kind: "finding", Body: "Verify initOverview handles narrow terminals."},
		{Key: "k2", Snapshot: a.review.Current, Path: "internal/app/empty_state.go", Side: "new", Start: 3, End: 3, Kind: "feedback", Body: "Consider showing scoped comment counts."},
	}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.unreadThreads[r.Threads[0].ID] = r.Threads[0].Revision
	// Mark one file seen to showcase progress bar.
	a.seen["README.md"] = a.fingerprint(a.files["README.md"])
	a.worktrees = []worktreeEntry{
		{Worktree: Worktree{Path: "/aside", Branch: "main", Main: true}, Project: "aside", Source: "worktree", ReviewID: a.review.ID},
		{Worktree: Worktree{Path: "/aside-auth", Branch: "fix-auth"}, Project: "aside", Source: "worktree", ReviewID: "wt-auth", Unread: 2, Waiting: time.Now().Add(-(3*time.Minute + 30*time.Second))},
	}
	a.bump() // Rows derive from the state set directly above.
	a.wideViewer.Set(true)
	t.RequestFocus(viewerScrollID)
	t.AssertSnapshot(tt, a, 118, 36, "Review overview card centered over the plain viewer background")
}

func TestSnapshotAsideDirectoryOverview(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := multiDirApp(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{
		{Key: "k1", Snapshot: a.review.Current, Path: "internal/app/app.go", Side: "new", Start: 4, End: 5, Kind: "finding", Body: "Keep review widgets outside DiffView."},
	}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.seen["internal/app/sub/helper.go"] = a.fingerprint(a.files["internal/app/sub/helper.go"])
	a.selectDir("internal/app")
	a.wideViewer.Set(true)
	t.RequestFocus(filesTreeID)
	t.AssertSnapshot(tt, a, 118, 30, "Directory overview card with contents, proportional bars, and scoped comments")
}

func TestSnapshotAsideDirectoryOverviewNarrow(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := multiDirApp(tt)
	a.selectDir("internal/app")
	a.wideViewer.Set(false)
	t.RequestFocus(filesTreeID)
	t.AssertSnapshot(tt, a, 70, 26, "Directory overview degrades cleanly on narrow terminals")
}

func TestSnapshotAsideEmptyFilter(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := multiDirApp(tt)
	a.filter.SetText("nonexistent")
	a.onFilterChange()
	a.wideViewer.Set(true)
	t.RequestFocus(viewerScrollID)
	t.AssertSnapshot(tt, a, 100, 24, "Empty filter state explains why no files match and offers clear/all actions")
}

func TestAsideOverviewRowListsFollowState(tt *testing.T) {
	tt.Cleanup(func() { t.RequestFocus("") }) // Focus requests must not leak into later snapshots.
	a := multiDirApp(tt)
	files := a.overview.files.GetItems()
	require.Len(tt, files, 5, "every file fits, so there is no trailing more row")
	require.Equal(tt, overviewFileRow, files[len(files)-1].kind)
	require.Zero(tt, a.overview.elsewhere.ItemCount())

	// Another review needing attention appears once a handler re-renders.
	other := worktreeEntry{Worktree: Worktree{Path: "/aside-auth", Branch: "fix-auth"}, Project: "aside", Source: "worktree", ReviewID: "wt-auth", Unread: 2}
	a.worktrees = []worktreeEntry{other}
	a.bump()
	elsewhere := a.overview.elsewhere.GetItems()
	require.Len(tt, elsewhere, 1)
	require.Equal(tt, "wt-auth", elsewhere[0].worktree.ReviewID)

	// A directory shows its own lists, and the review's are emptied.
	a.selectDir("internal/app")
	require.Zero(tt, a.overview.files.ItemCount())
	require.Zero(tt, a.overview.elsewhere.ItemCount())
	contents := a.overview.contents.GetItems()
	require.Len(tt, contents, 3)
	require.Equal(tt, overviewDirRow, contents[0].kind)

	// Activating rows does what clicking them did: open the subdirectory, then a file.
	a.activateOverviewRow(contents[0])
	require.Equal(tt, "internal/app/sub", a.activeDir)
	a.activateOverviewRow(a.overview.contents.GetItems()[0])
	require.Equal(tt, "internal/app/sub/helper.go", a.active)
	require.False(tt, a.showingOverview())
	require.Zero(tt, a.overview.contents.ItemCount(), "lists are emptied once a file is open")
}

func TestAsideOverviewArrowKeysCrossListEnds(tt *testing.T) {
	tt.Cleanup(func() { t.RequestFocus("") }) // Focus requests must not leak into later snapshots.
	a := multiDirApp(tt)
	state := a.overview.files
	nav := &overviewNav{app: a, rows: [][]string{{viewerScrollID, "second"}, {"files"}}, lists: map[string]*t.ListState[overviewRow]{"files": state}}
	list := overviewList{List: t.List[overviewRow]{ID: "files", State: state}, nav: nav, row: 1}
	press := func(key string) {
		tt.Helper()
		for _, bind := range list.Keybinds() {
			if bind.Key == key {
				bind.Action()
				return
			}
		}
		tt.Fatalf("no binding for %q", key)
	}

	// Entering from above lands on the first row; from below, on the last.
	state.SelectIndex(3)
	nav.vertical(0, 1, 1)
	require.Equal(tt, 0, state.CursorIndex.Peek())
	nav.vertical(2, 0, -1)
	require.Equal(tt, 4, state.CursorIndex.Peek())

	// Inside the list the cursor moves; at either end it stays put while focus leaves.
	press("up")
	require.Equal(tt, 3, state.CursorIndex.Peek())
	press("down")
	press("down")
	require.Equal(tt, 4, state.CursorIndex.Peek())
	state.SelectFirst()
	press("up")
	require.Equal(tt, 0, state.CursorIndex.Peek())
}
