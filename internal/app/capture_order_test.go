package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOverlappingLiveCaptureResamplesWithoutRevertingHistory(t *testing.T) {
	repo := fixtureRepo(t)
	store := ReviewStore{Dir: t.TempDir()}
	other := ReviewStore{Dir: store.Dir}
	attempts := 0
	var newer *Review
	r, err := retryCapture(func() (*Review, error) {
		attempts++
		snap, err := captureWorkingTree(repo)
		require.NoError(t, err)
		if attempts == 1 {
			// A second client finishes before our first capture publishes.
			require.NoError(t, os.WriteFile(filepath.Join(repo, "extra.txt"), []byte("added\n"), 0600))
			newer, err = openLiveReview(other, repo, "worktree")
			require.NoError(t, err)
		} else {
			// Comments can arrive during the retry without invalidating it.
			newer, err = other.Publish(newer.ID, "agent", []AnnotationInput{annotation(newer, "late")}, true)
			require.NoError(t, err)
		}
		return store.Open(repo, "Working changes", "worktree", snap)
	})
	require.NoError(t, err)
	require.Equal(t, 2, attempts)
	require.Equal(t, newer.Current, r.Current)
	require.Equal(t, []string{newer.Current}, r.History)
	require.Equal(t, newer.Revision+1, r.Revision)
	require.Len(t, r.Snapshots, 1)
	require.Contains(t, r.Snapshots[r.Current].Diff, "+added")
	require.Equal(t, newer.Threads, r.Threads)
	t.Logf("%d attempts, %d history entry, %d retained thread", attempts, len(r.History), len(r.Threads))
}

func TestOverlappingPRCaptureKeepsNewerMetadata(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	writeMockGH(t, `#!/bin/sh
if [ "$2" = view ]; then
  printf '{"number":42,"url":"https://github.com/acme/demo/pull/42","baseRefOid":"base","headRefOid":"old","title":"Old"}\n'
fi
`)
	older, title, meta, err := capturePR("", "42")
	require.NoError(t, err)
	updated := meta
	updated.State = "MERGED"
	newer, err := store.OpenPR("", "New", updated, ReviewSnapshot{Base: "base", Head: "new"})
	require.NoError(t, err)
	_, err = (ReviewStore{Dir: store.Dir}).OpenPR("", title, meta, older)
	require.ErrorIs(t, err, errCaptureSuperseded)
	loaded, err := store.Read(newer.ID)
	require.NoError(t, err)
	t.Logf("PR head %q, state %q, revision %d", loaded.Snapshots[loaded.Current].Head, loaded.PR.State, loaded.Revision)
	require.Equal(t, newer, loaded)
}

func TestRepeatedCaptureKeepsAvailableFilesAndFillsGaps(t *testing.T) {
	repo := fixtureRepo(t)
	store := ReviewStore{Dir: t.TempDir()}
	require.NoError(t, os.WriteFile(filepath.Join(repo, "extra.txt"), []byte("added\n"), 0600))
	first, err := captureWorkingTree(repo)
	require.NoError(t, err)
	require.Len(t, first.Contents, 2)
	first.Contents[1] = SnapshotFile{Path: "extra.txt", Missing: "read failed"}
	original, err := store.Open(repo, "Working changes", "worktree", first)
	require.NoError(t, err)
	second, err := captureWorkingTree(repo)
	require.NoError(t, err)
	second.Contents[0] = SnapshotFile{Path: "main.go", Missing: "read failed"}
	_, err = store.Open(repo, original.Title, original.Source, second)
	require.NoError(t, err)
	r, err := store.Read(original.ID)
	require.NoError(t, err)
	require.Equal(t, original.History, r.History)
	require.Equal(t, original.Snapshots[original.Current].Captured, r.Snapshots[r.Current].Captured)
	main, mainErr := store.FileLines(r, r.Current, "main.go", "new")
	extra, extraErr := store.FileLines(r, r.Current, "extra.txt", "new")
	t.Logf("main.go has %d lines (%v), extra.txt has %d line (%v)", len(main), mainErr, len(extra), extraErr)
	require.NoError(t, mainErr)
	require.Contains(t, main, "    // Welcome everyone.")
	require.NoError(t, extraErr)
	require.Equal(t, []string{"added"}, extra)
}
