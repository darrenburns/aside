package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

// largeDiffFixture adds big.go at the collapse threshold and edge.go just below it.
func largeDiffFixture(tt *testing.T) (ReviewStore, *Review) {
	tt.Helper()
	var b strings.Builder
	b.WriteString("diff --git a/small.go b/small.go\n--- a/small.go\n+++ b/small.go\n@@ -1,3 +1,3 @@\n package x\n-var a = 1\n+var a = 2\n // end\n")
	for _, f := range []struct {
		name  string
		lines int
	}{{"big.go", largeDiffLines}, {"edge.go", largeDiffLines - 1}} {
		fmt.Fprintf(&b, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", f.name, f.name, f.name, f.lines)
		for i := 1; i <= f.lines; i++ {
			fmt.Fprintf(&b, "+var v%d = %d\n", i, i)
		}
	}
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/fixture", "Large review", "worktree", ReviewSnapshot{Diff: b.String(), Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	return store, r
}

func unifiedText(a *Aside) string {
	var lines []string
	for _, line := range a.fileUnified.Lines {
		var text strings.Builder
		for _, segment := range line.Segments {
			text.WriteString(segment.Text)
		}
		lines = append(lines, text.String())
	}
	return strings.Join(lines, "\n")
}

func TestAsideCollapsesLargeDiffsUntilShown(tt *testing.T) {
	store, r := largeDiffFixture(tt)
	a := NewAside(store, r, DefaultAsideInitialState())

	a.selectFile("edge.go")
	require.Greater(tt, len(a.fileUnified.Lines), largeDiffLines-1, "a diff below the threshold renders")

	a.selectFile("big.go")
	require.Len(tt, a.fileUnified.Lines, 1)
	require.Contains(tt, unifiedText(a), "Large diff not shown · 2000 changed lines (+2000 −0)")

	a.toggleCursorMode() // Enter
	require.Greater(tt, len(a.fileUnified.Lines), largeDiffLines)
	require.False(tt, a.lineCursor, "Enter shows the diff before it toggles the cursor")

	a.selectFile("small.go")
	a.selectFile("big.go")
	require.Greater(tt, len(a.fileUnified.Lines), largeDiffLines, "a shown diff stays shown")
}

func TestAsideEnterInFileTreeShowsLargeDiff(tt *testing.T) {
	store, r := largeDiffFixture(tt)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("big.go")
	require.Len(tt, a.fileUnified.Lines, 1)
	a.openTreeFile(DiffTreeNodeData{Path: "big.go"})
	require.Greater(tt, len(a.fileUnified.Lines), largeDiffLines)
}

func TestAsideWholeFileShowsLargeDiff(tt *testing.T) {
	// The whole file needs captured text, so this review comes from a repository.
	repo := fixtureRepo(tt)
	lines := make([]string, largeDiffLines)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i)
	}
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "big.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0600))
	testGit(tt, repo, "add", "big.txt")
	testGit(tt, repo, "commit", "-qm", "big file")
	for i := 0; i < len(lines); i += 2 {
		lines[i] += " changed"
	}
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "big.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0600))
	snap, err := captureWorkingTree(repo)
	require.NoError(tt, err)
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open(repo, "Large review", "worktree", snap)
	require.NoError(tt, err)

	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("big.txt")
	require.Len(tt, a.fileUnified.Lines, 1)
	a.toggleWholeFile()
	require.Greater(tt, len(a.fileUnified.Lines), largeDiffLines)
}

func TestAsideCommentNavigationShowsLargeDiff(tt *testing.T) {
	store, r := largeDiffFixture(tt)
	r, err := store.Publish(r.ID, "agent", []AnnotationInput{{Key: "k", Snapshot: r.Current, Path: "big.go", Side: "new", Start: 1500, End: 1500, Kind: "finding", Body: "Check this."}}, false)
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("small.go")
	a.nextThread(1)
	require.Equal(tt, "big.go", a.active)
	require.Greater(tt, len(a.fileUnified.Lines), largeDiffLines)
}

func TestSnapshotAsideLargeDiffCollapsed(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	store, r := largeDiffFixture(tt)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("big.go")
	t.AssertSnapshot(tt, a, 100, 20, "A 2000-line diff is collapsed behind a Show diff button")
}
