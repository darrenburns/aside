package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRoundBannerCountsComparedPathsWithoutGitDiff(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	blob := func(text string) string {
		id, err := store.putBlob([]byte(text))
		require.NoError(t, err)
		return id
	}
	empty := blob("")
	before := ReviewSnapshot{ID: digest("before"), Contents: []SnapshotFile{
		{Path: "changed", New: blob("old\n")},
		{Path: "normalized", New: blob("same\r\n")},
		{Path: "missing", Missing: "binary file"},
		{Path: "old-name", New: empty},
		{Path: "new-name"},
	}}
	after := ReviewSnapshot{ID: digest("after"), Contents: []SnapshotFile{
		{Path: "changed", New: blob("new\n")},
		{Path: "normalized", New: blob("same\n")},
		{Path: "missing", Missing: "binary file"},
		{Path: "old-name"},
		{Path: "new-name", New: empty},
	}}
	before.Diff = `diff --git a/normalized b/normalized
@@ -1 +1 @@
-original
+same
`
	after.Diff = `diff --git a/changed b/changed
@@ -1 +1 @@
-old
+new
diff --git a/missing b/missing
Binary files a/missing and b/missing differ
diff --git a/old-name b/new-name
similarity index 100%
rename from old-name
rename to new-name
`
	r := &Review{ID: digest("review"), Current: after.ID, Snapshots: map[string]ReviewSnapshot{before.ID: before, after.ID: after}}
	doc, err := compareSnapshots(store, r, before.ID, after.ID)
	require.NoError(t, err)
	var paths []string
	for _, file := range doc.Files {
		paths = append(paths, file.DisplayPath)
	}
	require.Equal(t, []string{"changed", "missing", "new-name", "old-name"}, paths)
	require.Contains(t, doc.Files[1].Note, "binary file")

	// Existing text on both sides normally requires git diff --no-index.
	t.Setenv("PATH", t.TempDir())
	count, err := compareSnapshotChanges(store, r, before.ID, after.ID, nil)
	require.NoError(t, err)
	require.Equal(t, len(doc.Files), count)
	a := &Aside{store: store, workspace: &workspace{}}
	a.recordIncomingUpdate(r, before.ID, 0)
	require.Equal(t, count, a.roundBanner.Files)

	// A missing baseline still falls back to the current snapshot's diff.
	a.recordIncomingUpdate(r, digest("unknown"), 0)
	require.Equal(t, 3, a.roundBanner.Files)
}

// Two rounds modifying one line in each of 64 existing, 200-line files.
func BenchmarkIncomingRoundBanner(b *testing.B) {
	store := ReviewStore{Dir: b.TempDir()}
	var prev, current *Review
	for round := range 2 {
		snap := ReviewSnapshot{Base: "base", Head: "working-tree"}
		var diff strings.Builder
		for i := range 64 {
			path := fmt.Sprintf("pkg/file%03d.go", i)
			line := fmt.Sprintf("var count%d = %d", i, round+1)
			fmt.Fprintf(&diff, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,4 +1,4 @@\n-var count%d = 0\n+%s\n // common\n // common\n // common\n", path, path, path, path, i, line)
			id, err := store.putBlob([]byte(line + "\n" + strings.Repeat("// common\n", 199)))
			require.NoError(b, err)
			snap.Contents = append(snap.Contents, SnapshotFile{Path: path, New: id})
		}
		snap.Diff = diff.String()
		prev = current
		var err error
		current, err = store.Open("/fixture", "Benchmark", "worktree", snap)
		require.NoError(b, err)
	}
	a := &Aside{store: store, workspace: &workspace{review: prev}}
	b.ReportAllocs()
	for b.Loop() {
		a.recordIncomingUpdate(current, prev.Current, prev.Revision)
		if a.roundBanner.Files != 64 {
			b.Fatalf("counted %d changed files", a.roundBanner.Files)
		}
	}
}
