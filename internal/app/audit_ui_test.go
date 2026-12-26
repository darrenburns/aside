package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func runPalette(p *t.Pilot, label string) {
	p.Press("ctrl+p")
	p.Type(label)
	p.Press("enter")
	p.Advance(50 * time.Millisecond)
}

func TestAuditPaletteFilterFocus(tt *testing.T) {
	a := multiDirApp(tt)
	a.selectFile("internal/app/app.go")
	p := t.NewPilot(tt, a, 120, 30)
	runPalette(p, "Filter files")
	require.Equal(tt, filterID, p.FocusedID(), p.ScreenText())
}

func TestAuditMoreCommentsRowOnWalkthroughTab(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r = publishSampleWalkthrough(tt, store, r)
	var in []AnnotationInput
	for i := 0; i < 5; i++ {
		in = append(in, AnnotationInput{Key: fmt.Sprint("f", i), Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: fmt.Sprint("Finding ", i)})
	}
	r, err = store.Publish(r.ID, "agent", in, true)
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	p := t.NewPilot(tt, a, 120, 60)
	rows := a.overview.attention.GetItems()
	require.Equal(tt, overviewMoreCommentsRow, rows[len(rows)-1].kind)
	x, y, ok := findScreenText(p, "more (press o for comments)", 30, 120)
	require.True(tt, ok)
	p.ClickAt(x, y)
	p.Advance(50 * time.Millisecond)
	require.Equal(tt, navTabComments, a.navTab)
}

func TestAuditMorePlural(tt *testing.T) {
	var d strings.Builder
	var files []string
	for i := 0; i < 6; i++ {
		f := fmt.Sprintf("f%d.go", i)
		files = append(files, f)
		fmt.Fprintf(&d, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1 +1 @@\n-a\n+b\n", f, f, f, f)
	}
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/x", "Six", "worktree", ReviewSnapshot{Diff: d.String(), Base: "b", Head: "working-tree", Files: files})
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	p := t.NewPilot(tt, a, 120, 40)
	require.NotContains(tt, p.ScreenText(), "1 more files", p.ScreenText())
}

func TestAuditWhitespaceCleanTree(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/x", "Clean", "worktree", ReviewSnapshot{Diff: "", Base: "b", Head: "working-tree", Files: []string{"a.go"}})
	require.NoError(tt, err)
	init := DefaultAsideInitialState()
	init.IgnoreWhitespace = true
	a := NewAside(store, r, init)
	p := t.NewPilot(tt, a, 120, 30)
	require.NotContains(tt, p.ScreenText(), "Only whitespace changes hidden", p.ScreenText())
}

func TestAuditComposerCJK(tt *testing.T) {
	a := appFixture(tt)
	p := t.NewPilot(tt, a, 110, 40)
	selectNewLine(a)
	p.Press("c")
	p.Paste(strings.Repeat("世", 36*7) + "END")
	p.Advance(50 * time.Millisecond)
	h1 := a.composerHeight()
	a.editor.SetText(strings.Repeat("ab", 36*7) + "END")
	require.Equal(tt, a.composerHeight(), h1)
}

func TestAuditWhitespaceAcrossReviews(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	ws := "diff --git a/w.go b/w.go\n--- a/w.go\n+++ b/w.go\n@@ -1,2 +1,2 @@\n x\n-a b\n+a   b\n"
	r1, err := store.Open("/one", "One", "worktree", ReviewSnapshot{Diff: ws, Base: "b", Head: "working-tree", Files: []string{"w.go"}})
	require.NoError(tt, err)
	r2, err := store.Open("/two", "Two", "worktree", ReviewSnapshot{Diff: ws, Base: "b", Head: "working-tree", Files: []string{"w.go"}})
	require.NoError(tt, err)
	a := NewAside(store, r1, DefaultAsideInitialState())
	a.openReviewInPlace(r2)
	p := t.NewPilot(tt, a, 110, 30)
	p.Press("W")
	require.Empty(tt, a.paths)
	a.openReviewInPlace(r1)
	p.Advance(50 * time.Millisecond)
	require.Contains(tt, p.ScreenText(), "(-w)")
	require.Empty(tt, a.paths, "review one still shows whitespace changes")
}

func TestAuditRefreshMarksReply(tt *testing.T) {
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "k")}, true)
	require.NoError(tt, err)
	a.review.Source = "pinned:x"
	a.refresh()
	require.Len(tt, a.review.Threads, len(r.Threads))
	require.True(tt, a.isThreadUnread(a.review.Threads[0]))
}

func TestAuditPhantomFile(tt *testing.T) {
	a := appFixture(tt)
	a.toggleAllFiles()
	a.selectFile("README.md")
	a.beginFileComment()
	a.editor.SetText("hi")
	a.saveComment()
	a.toggleAllFiles()
	require.Len(tt, a.paths, 2)
	a.focusComment(a.review.Threads[0].ID)
	a.discardDraft()
	a.discardDraft()
	require.Empty(tt, a.review.Threads)
	t.NewPilot(tt, a, 110, 30)
	require.Len(tt, a.paths, 1)
}

func TestAuditCompareWhitespaceMessage(tt *testing.T) {
	a, _ := contentApp(tt)
	repo := a.review.Repo
	p := t.NewPilot(tt, a, 110, 30)
	// whitespace-only edit after the first capture
	path := filepath.Join(repo, a.paths[0])
	b, err := os.ReadFile(path)
	require.NoError(tt, err)
	require.NoError(tt, os.WriteFile(path, []byte(strings.Replace(string(b), "\n", "  \n", 1)), 0o644))
	a.refresh()
	require.Len(tt, a.review.Snapshots, 2)
	p.Press("s")
	require.Len(tt, a.paths, 1)
	p.Press("W")
	p.Advance(10 * time.Millisecond)
	require.NotContains(tt, p.ScreenText(), "identical file contents", p.ScreenText())
}

func TestAuditSaveDefaultsAutoHiddenSidebar(tt *testing.T) {
	a := multiDirApp(tt)
	a.configPath = filepath.Join(tt.TempDir(), "config.yaml")
	p := t.NewPilot(tt, a, 100, 30)
	p.Press("v")
	runPalette(p, "Save view settings")
	b, err := os.ReadFile(a.configPath)
	require.NoError(tt, err)
	require.NotContains(tt, string(b), "sidebar: false")
}

func TestAuditSplitToast(tt *testing.T) {
	a := multiDirApp(tt)
	a.selectFile("internal/app/app.go")
	p := t.NewPilot(tt, a, 105, 30)
	p.Press("v")
	p.Advance(50 * time.Millisecond)
	require.Equal(tt, DiffLayoutSideBySide, a.displayMode())
	require.NotContains(tt, p.ScreenText(), "Split view needs 80+")
}

func TestAuditStepMarkup(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r, err = store.PublishWalkthrough(r.ID, "claude", &WalkthroughInput{Key: "k", Title: "T"}, []AnnotationInput{
		{Key: "b", Title: "Use list[0] here", Snapshot: r.Current, Path: "alpha.go", Side: "new", Start: 2, End: 2, Kind: "explanation", Body: "x"},
	}, true)
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.startWalkthrough()
	p := t.NewPilot(tt, a, 120, 24)
	require.Contains(tt, p.TextOf("anchor-"+r.Threads[0].ID), "Use list[0] here")
}

func TestAuditWhitespaceOffAcrossReviews(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	ws := "diff --git a/w.go b/w.go\n--- a/w.go\n+++ b/w.go\n@@ -1,2 +1,2 @@\n x\n-a b\n+a   b\n"
	snap := ReviewSnapshot{Diff: ws, Base: "b", Head: "working-tree", Files: []string{"w.go"}}
	r1, err := store.Open("/one", "One", "worktree", snap)
	require.NoError(tt, err)
	r2, err := store.Open("/two", "Two", "worktree", snap)
	require.NoError(tt, err)
	init := DefaultAsideInitialState()
	init.IgnoreWhitespace = true
	a := NewAside(store, r1, init)
	a.openReviewInPlace(r2)
	p := t.NewPilot(tt, a, 110, 30)
	p.Press("W")
	require.Equal(tt, []string{"w.go"}, a.paths)
	a.openReviewInPlace(r1)
	p.Advance(50 * time.Millisecond)
	require.Equal(tt, []string{"w.go"}, a.paths)
}

func TestAuditPaletteFilterThenBlur(tt *testing.T) {
	for _, start := range []string{filesTreeID, viewerScrollID} {
		tt.Run(start, func(tt *testing.T) {
			a := multiDirApp(tt)
			a.selectFile("internal/app/app.go")
			p := t.NewPilot(tt, a, 120, 30)
			t.RequestFocus(start)
			p.Advance(10 * time.Millisecond)
			runPalette(p, "Filter files")
			require.Equal(tt, filterID, p.FocusedID())
			p.Type("READ")
			require.Equal(tt, []string{"README.md"}, a.paths)
			p.Press("escape")
			require.False(tt, a.filtering.Peek())
			p.Press("/")
			t.RequestFocus(viewerScrollID)
			p.Advance(10 * time.Millisecond)
			require.False(tt, a.filtering.Peek())
		})
	}
}

func TestAuditClickFirstFileFromOverview(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.showOverview()
	p := t.NewPilot(tt, a, 120, 30)
	x, y, ok := findScreenText(p, "alpha.go", 0, 30)
	require.True(tt, ok, p.ScreenText())
	p.ClickAt(x, y)
	require.Equal(tt, "alpha.go", a.active)
}

func TestAuditClickFoldMarkerFromOverviewOnlyFolds(tt *testing.T) {
	a := multiDirApp(tt)
	a.showOverview()
	p := t.NewPilot(tt, a, 120, 30)
	require.Contains(tt, p.ScreenText(), "main.go")
	require.Contains(tt, strings.Split(p.ScreenText(), "\n")[2], "▼ cmd/aside")
	p.ClickAt(1, 2)
	require.NotContains(tt, strings.Split(p.ScreenText(), "\n")[2], "▼")
	require.Empty(tt, a.activeDir)
}
