package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMultiLineBlockCommentHighlightedAcrossHunkLines(tt *testing.T) {
	raw := strings.Join([]string{
		"diff --git a/main.go b/main.go",
		"index 1111111..2222222 100644",
		"--- a/main.go",
		"+++ b/main.go",
		"@@ -1,5 +1,5 @@",
		" package main",
		"+/*",
		"+inside block comment",
		"+*/",
		" func main() {}",
		"",
	}, "\n")
	doc, err := parseUnifiedDiff(raw)
	require.NoError(tt, err)
	require.Len(tt, doc.Files, 1)

	unified, split := buildRenderedPair(doc.Files[0], true)
	require.NotNil(tt, unified)
	require.NotNil(tt, split)

	foundMiddle := false
	for _, line := range unified.Lines {
		if renderedLineText(line) == "inside block comment" {
			foundMiddle = true
			require.NotEmpty(tt, line.Segments)
			require.Equal(tt, TokenRoleSyntaxComment, line.Segments[0].Role)
		}
	}
	require.True(tt, foundMiddle, "middle line of multi-line block comment should be rendered as a syntax comment")
}

func TestWrapPrefixSumsMatchLinearLookup(tt *testing.T) {
	raw := strings.Join([]string{
		"diff --git a/wrap.go b/wrap.go",
		"index 1111111..2222222 100644",
		"--- a/wrap.go",
		"+++ b/wrap.go",
		"@@ -1,4 +1,5 @@",
		" short",
		"-this is a much longer removed line that wraps across several narrow terminal rows easily",
		"+this is a much longer added line that also wraps across several narrow terminal rows easily",
		"+",
		" tail line with moderate length",
		"",
	}, "\n")
	doc, err := parseUnifiedDiff(raw)
	require.NoError(tt, err)
	unified, split := buildRenderedPair(doc.Files[0], true)
	state := NewDiffViewStatePair(unified, split)

	const wrapWidth = 20
	uOffsets := state.unifiedWrapPrefixSums(unified, wrapWidth)
	totalU := wrappedContentHeight(unified.Lines, wrapWidth)
	require.Equal(tt, totalU, uOffsets[len(uOffsets)-1])
	for row := 0; row < totalU; row++ {
		wantIdx, _, wantWrap, wantOK := wrappedLineAtRowWithIndex(unified.Lines, wrapWidth, row)
		gotIdx, gotWrap, gotOK := lookupWrapOffset(uOffsets, row)
		require.Equal(tt, wantOK, gotOK, "row %d", row)
		require.Equal(tt, wantIdx, gotIdx, "row %d", row)
		require.Equal(tt, wantWrap, gotWrap, "row %d", row)
	}

	const splitWidth = 50
	panes := sideBySidePaneLayout(splitWidth, split, false, 0.5)
	sOffsets := state.splitWrapPrefixSums(split, splitWidth, false, 0.5, panes)
	totalS := wrappedSideContentHeight(split.Rows, panes, splitWidth)
	require.Equal(tt, totalS, sOffsets[len(sOffsets)-1])
	for row := 0; row < totalS; row++ {
		wantIdx, _, wantWrap, wantOK := wrappedSideRowAtRowWithIndex(split.Rows, panes, splitWidth, row)
		gotIdx, gotWrap, gotOK := lookupWrapOffset(sOffsets, row)
		require.Equal(tt, wantOK, gotOK, "split row %d", row)
		require.Equal(tt, wantIdx, gotIdx, "split row %d", row)
		require.Equal(tt, wantWrap, gotWrap, "split row %d", row)
	}
}

func TestSynthesizedUntrackedDiffHandlesTextNoNewlineEmptyAndBinary(tt *testing.T) {
	dir := tt.TempDir()
	require.NoError(tt, os.WriteFile(filepath.Join(dir, "normal.txt"), []byte("one\ntwo\n"), 0600))
	require.NoError(tt, os.WriteFile(filepath.Join(dir, "nonewline.txt"), []byte("alpha\nbeta"), 0600))
	require.NoError(tt, os.WriteFile(filepath.Join(dir, "empty.txt"), nil, 0600))
	require.NoError(tt, os.WriteFile(filepath.Join(dir, "bin.dat"), []byte{0x89, 0x50, 0x00, 0x01}, 0600))

	var b strings.Builder
	for _, name := range []string{"normal.txt", "nonewline.txt", "empty.txt", "bin.dat"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(tt, err)
		appendUntrackedFileDiff(&b, name, "100644", data)
	}
	doc, err := parseUnifiedDiff(b.String())
	require.NoError(tt, err)
	require.Len(tt, doc.Files, 4)

	byPath := map[string]*DiffFile{}
	for _, f := range doc.Files {
		byPath[f.DisplayPath] = f
	}
	require.Equal(tt, 2, byPath["normal.txt"].Additions)
	require.Equal(tt, 2, byPath["nonewline.txt"].Additions)
	require.Equal(tt, 0, byPath["empty.txt"].Additions)
	require.True(tt, byPath["bin.dat"].IsBinary)
}

func TestBlobBackedSnapshotsAndLegacyInlineCompatibility(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	diff := strings.Join([]string{
		"diff --git a/a.go b/a.go",
		"index 1111111..2222222 100644",
		"--- a/a.go",
		"+++ b/a.go",
		"@@ -1,2 +1,2 @@",
		" package a",
		"-const v = 1",
		"+const v = 2",
		"",
	}, "\n")
	files := []string{"a.go", "b.go", "c.go"}
	r, err := store.Open("/tmp/blob-repo", "Blob test", "worktree", ReviewSnapshot{
		Diff:  diff,
		Base:  "1111111",
		Head:  "working-tree",
		Files: files,
	})
	require.NoError(tt, err)

	// In-memory return keeps Diff populated for callers, while the JSON file
	// stores compact blob references instead of repeating the diff and file list.
	snap := r.Snapshots[r.Current]
	require.Equal(tt, diff, snap.Diff)
	require.NotEmpty(tt, snap.DiffBlob)
	require.NotEmpty(tt, snap.FilesBlob)

	jsonPath, err := store.path(r.ID)
	require.NoError(tt, err)
	rawJSON, err := os.ReadFile(jsonPath)
	require.NoError(tt, err)
	require.NotContains(tt, string(rawJSON), "const v = 2")
	require.NotContains(tt, string(rawJSON), "c.go")

	// Read loads metadata without inline blobs; helpers resolve blobs lazily.
	reloaded, err := store.Read(r.ID)
	require.NoError(tt, err)
	reSnap := reloaded.Snapshots[reloaded.Current]
	require.Empty(tt, reSnap.Diff)
	require.Empty(tt, reSnap.Files)

	gotDiff, err := store.snapshotDiff(reSnap)
	require.NoError(tt, err)
	require.Equal(tt, diff, gotDiff)

	gotFiles, err := store.snapshotFiles(reSnap)
	require.NoError(tt, err)
	require.Equal(tt, files, gotFiles)

	// Publishing an annotation against a blob-backed snapshot resolves anchors.
	pub, err := store.Publish(r.ID, "agent", []AnnotationInput{{
		Key:      "k1",
		Snapshot: reloaded.Current,
		Path:     "a.go",
		Side:     "new",
		Start:    2,
		End:      2,
		Kind:     "finding",
		Body:     "Check value.",
	}}, true)
	require.NoError(tt, err)
	require.Len(tt, pub.Threads, 1)
	require.Equal(tt, "const v = 2", pub.Threads[0].Anchor.Quote)

	// Legacy inline snapshots (Diff/Files present, no DiffBlob/FilesBlob) still work.
	legacy := ReviewSnapshot{ID: "legacy1", Diff: diff, Files: files}
	legacyDiff, err := store.snapshotDiff(legacy)
	require.NoError(tt, err)
	require.Equal(tt, diff, legacyDiff)
	legacyFiles, err := store.snapshotFiles(legacy)
	require.NoError(tt, err)
	require.Equal(tt, files, legacyFiles)

	// List filters by repo without losing matching reviews.
	listed, err := store.List("/tmp/blob-repo")
	require.NoError(tt, err)
	require.Len(tt, listed, 1)
	require.Equal(tt, r.ID, listed[0].ID)

	other, err := store.List("/tmp/other-repo")
	require.NoError(tt, err)
	require.Empty(tt, other)
}

func TestAsyncFinishGuardsDropStaleCompletions(tt *testing.T) {
	a, _ := contentApp(tt)
	a.refreshID = 5
	beforeSnap := a.review.Current
	a.finishRefresh(4, a.review.ID, a.review.Current, true, "fp", nil, nil)
	require.Equal(tt, beforeSnap, a.review.Current, "stale refresh sequence must be ignored")

	a.compareID = 7
	a.finishCompare(6, a.review.ID, "earlier", a.review.Current, &DiffDocument{}, nil)
	require.Empty(tt, a.compareFrom, "stale compare sequence must be ignored")
}

func TestSetWorktreesSkipsIdleBumpWhenChromeUnchanged(tt *testing.T) {
	a := appFixture(tt)
	now := time.Now()
	cur := worktreeEntry{
		Worktree: Worktree{Path: a.review.Repo, Branch: "main", Main: true},
		Project:  "proj",
		Source:   "worktree",
		ReviewID: a.review.ID,
		Activity: now,
	}
	other := worktreeEntry{
		Worktree: Worktree{Path: "/other/wt", Branch: "feat"},
		Project:  "proj",
		Source:   "branch:main",
		ReviewID: "other-id",
		Activity: now,
	}
	a.setWorktrees([]worktreeEntry{cur, other})
	v1 := a.version.Peek()

	// Background activity timestamp tick on another worktree must update a.worktrees
	// without triggering a full UI rebuild while the switcher is closed.
	otherUpdated := other
	otherUpdated.Activity = now.Add(5 * time.Second)
	a.setWorktrees([]worktreeEntry{cur, otherUpdated})
	require.Equal(tt, v1, a.version.Peek(), "idle background activity update should not bump UI version")
	require.Equal(tt, otherUpdated.Activity, a.worktrees[1].Activity)

	// An unread alert change MUST bump the UI so header alerts update immediately.
	otherUnread := otherUpdated
	otherUnread.Unread = 2
	a.setWorktrees([]worktreeEntry{cur, otherUnread})
	require.Greater(tt, a.version.Peek(), v1, "unread change must bump UI version")
}
