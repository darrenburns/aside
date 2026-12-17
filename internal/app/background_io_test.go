package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func countIOGit(t *testing.T) func(string) int {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX Git fixture")
	}
	git, err := exec.LookPath("git")
	require.NoError(t, err)
	dir := t.TempDir()
	log := filepath.Join(dir, "git.log")
	t.Setenv("ASIDE_TEST_LOG", log)
	t.Setenv("ASIDE_TEST_GIT", git)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$ASIDE_TEST_LOG\"\nexec \"$ASIDE_TEST_GIT\" \"$@\"\n"), 0700))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func(prefix string) int {
		data, err := os.ReadFile(log)
		require.NoError(t, err)
		n := 0
		for line := range strings.SplitSeq(string(data), "\n") {
			if strings.HasPrefix(line, prefix) {
				n++
			}
		}
		return n
	}
}

func TestIOScopedListPreservesCheckoutBoundaries(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	project, linked := worktreeFixture(t)
	other := fixtureRepo(t)
	for i := 1; i <= 7; i++ {
		seedTestPRReview(t, store, project, i, "OPEN")
	}
	_, err := openLiveReview(store, project, "worktree")
	require.NoError(t, err)
	count := countIOGit(t)
	const common = "rev-parse --path-format=absolute --git-common-dir"
	rows, err := store.List(linked)
	require.NoError(t, err)
	require.Len(t, rows, 7)
	for _, r := range rows {
		require.True(t, r.IsPR())
	}
	require.Equal(t, 2, count(common))
	rows, err = store.List(other)
	require.NoError(t, err)
	require.Empty(t, rows)
	require.Equal(t, 4, count(common))
}

func TestIOBatchChecksOnlyExactRemoteHeads(t *testing.T) {
	repo := fixtureRepo(t)
	head := testGit(t, repo, "rev-parse", "HEAD")
	testGit(t, repo, "update-ref", "refs/remotes/origin/topic/x", head)
	testGit(t, repo, "update-ref", "refs/remotes/origin/topic/y", head)
	count := countIOGit(t)
	got := remoteBranchHeads(repo, []string{"missing", "topic", "topic/x", "topic/y"})
	require.Empty(t, got["missing"])
	require.Empty(t, got["topic"])
	require.Equal(t, head, got["topic/x"])
	require.Equal(t, head, got["topic/y"])
	require.Equal(t, 1, count("for-each-ref"))
	require.Zero(t, count("rev-parse"))
}

func TestIOAllFilesListsUntrackedWithoutStatus(t *testing.T) {
	repo := fixtureRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("*.skip\n"), 0600))
	require.NoError(t, os.Mkdir(filepath.Join(repo, "folder"), 0700))
	for _, p := range []string{"a file", "bad.skip"} {
		require.NoError(t, os.WriteFile(filepath.Join(repo, "folder", p), []byte("value"), 0600))
	}
	count := countIOGit(t)
	files, err := listSnapshotFiles(repo, ReviewSnapshot{Head: "working-tree"})
	require.NoError(t, err)
	require.Contains(t, files, "main.go")
	require.Contains(t, files, "folder/a file")
	require.NotContains(t, files, "folder/bad.skip")
	require.Zero(t, count("status"))
}

func TestIOOfflineStatusSkipsFieldRetries(t *testing.T) {
	log := filepath.Join(t.TempDir(), "gh.log")
	t.Setenv("ASIDE_TEST_LOG", log)
	writeMockGH(t, "#!/bin/sh\necho view >> \"$ASIDE_TEST_LOG\"\necho 'error connecting to api.github.com' >&2\nexit 1\n")
	meta := PRMeta{URL: "https://github.com/acme/widget/pull/42", State: "OPEN"}
	live := fetchPRStatus(context.Background(), meta, time.Now())
	require.True(t, live.unavailable)
	require.True(t, live.offline)
	_, err := readGHPR(t.Context(), "", meta.URL, true)
	require.Error(t, err)
	data, err := os.ReadFile(log)
	require.NoError(t, err)
	require.Equal(t, "view\nview\n", string(data))
}

func TestIOReadMarkersAndControlFollowActiveRepo(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	repo := fixtureRepo(t)
	r := seedTestPRReview(t, store, repo, 41, "OPEN")
	a := NewAside(store, r, DefaultAsideInitialState())
	a.markRead()
	before, err := os.Stat(store.reviewStatePath())
	require.NoError(t, err)
	a.markRead()
	after, err := os.Stat(store.reviewStatePath())
	require.NoError(t, err)
	require.True(t, os.SameFile(before, after), "an unchanged read marker needs no write")

	a.control = &controlServer{infoPath: filepath.Join(t.TempDir(), "instance.json"), info: instanceInfo{Repo: "previous", GitCommonDir: "old"}}
	a.syncControlInfo()
	require.Equal(t, repo, a.control.info.Repo)
	require.Empty(t, a.control.info.GitCommonDir)
	a.setWorktrees([]worktreeEntry{{ReviewID: r.ID, Worktree: Worktree{Path: repo}, commonDir: "discovered"}})
	require.Equal(t, "discovered", a.control.info.GitCommonDir)
	a.setOwner(HostEndpoint{Host: "example", Endpoint: "pane-1"})
	require.Equal(t, "discovered", a.control.info.GitCommonDir)
	require.Equal(t, "pane-1", a.control.info.OwnerEndpoint)
}

func TestIOFileListingIgnoresStaleResults(t *testing.T) {
	a, _ := contentApp(t)
	w := a.workspace
	w.allFiles.Set(true)
	w.listingFiles = true
	a.finishListing(w, ReviewSnapshot{ID: "not-current"}, []string{"wrong.txt"}, nil)
	require.False(t, w.listingFiles)
	require.NotContains(t, a.paths, "wrong.txt")
	w.allFiles.Set(false)
	a.rebuildFiles()
	w.listingFiles = true
	a.finishListing(w, w.review.Snapshots[w.review.Current], []string{"late.txt"}, nil)
	require.False(t, w.allFiles.Peek())
	require.NotContains(t, a.paths, "late.txt")
	a.toggleAllFiles()
	require.Contains(t, a.paths, "late.txt")
}
