package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func testGit(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, err := runGit(context.Background(), repo, args...)
	require.NoError(t, err)
	return strings.TrimSpace(out)
}
func fixtureRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	repo, _ = filepath.EvalSymlinks(repo)
	testGit(t, repo, "init", "-q")
	testGit(t, repo, "config", "user.name", "Aside tests")
	testGit(t, repo, "config", "user.email", "aside@example.test")
	testGit(t, repo, "config", "commit.gpgsign", "false")
	testGit(t, repo, "config", "core.hooksPath", "/dev/null")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n\nfunc greeting() string {\n    return \"Hello\"\n}\n"), 0600))
	testGit(t, repo, "add", "main.go")
	testGit(t, repo, "commit", "-qm", "fixture")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n\nfunc greeting() string {\n    // Welcome everyone.\n    return \"Hello, 世界\"\n}\n"), 0600))
	return repo
}
func TestCaptureWorkingTreeReadOnlyAndUntracked(t *testing.T) {
	repo := fixtureRepo(t)
	for path, body := range map[string]string{"space name.txt": "hello\n", "empty.txt": "", "binary.bin": "\x00\xff\x00"} {
		require.NoError(t, os.WriteFile(filepath.Join(repo, path), []byte(body), 0600))
	}
	testGit(t, repo, "add", "main.go")
	before := testGit(t, repo, "status", "--porcelain=v1")
	indexBefore := testGit(t, repo, "diff", "--cached")
	head := testGit(t, repo, "rev-parse", "HEAD")
	snap, err := captureWorkingTree(repo)
	require.NoError(t, err)
	doc, err := snapshotDocument(snap)
	require.NoError(t, err)
	byPath := map[string]*DiffFile{}
	for _, file := range doc.Files {
		byPath[file.DisplayPath] = file
	}
	require.Contains(t, byPath, "main.go")
	require.Contains(t, byPath, "space name.txt")
	require.Contains(t, byPath, "empty.txt")
	require.Contains(t, byPath, "binary.bin")
	require.True(t, byPath["binary.bin"].IsBinary)
	require.Equal(t, before, testGit(t, repo, "status", "--porcelain=v1"))
	require.Equal(t, indexBefore, testGit(t, repo, "diff", "--cached"))
	require.Equal(t, head, testGit(t, repo, "rev-parse", "HEAD"))
}
func TestCaptureUnbornAndDeleted(t *testing.T) {
	repo := t.TempDir()
	testGit(t, repo, "init", "-q")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "new.txt"), []byte("new\n"), 0600))
	snap, err := captureWorkingTree(repo)
	require.NoError(t, err)
	require.Contains(t, snap.Diff, "+new")
	repo = fixtureRepo(t)
	require.NoError(t, os.Remove(filepath.Join(repo, "main.go")))
	snap, err = captureWorkingTree(repo)
	require.NoError(t, err)
	snap.ID = "test"
	anchor, err := anchorFor(snap, "main.go", "old", 4, 4, nil)
	require.NoError(t, err)
	require.Contains(t, anchor.Quote, "Hello")
	_, err = anchorFor(snap, "main.go", "new", 4, 4, nil)
	require.Error(t, err)
}
func TestCaptureRangeIsPinnedWithoutCheckout(t *testing.T) {
	repo := fixtureRepo(t)
	base := testGit(t, repo, "rev-parse", "HEAD")
	testGit(t, repo, "add", ".")
	testGit(t, repo, "commit", "-qm", "change")
	head := testGit(t, repo, "rev-parse", "HEAD")
	before := testGit(t, repo, "status", "--porcelain=v1")
	snap, err := captureRange(repo, base, head)
	require.NoError(t, err)
	require.Equal(t, base, snap.Base)
	require.Equal(t, head, snap.Head)
	require.Contains(t, snap.Diff, "Hello, 世界")
	require.Equal(t, before, testGit(t, repo, "status", "--porcelain=v1"))
	require.Equal(t, head, testGit(t, repo, "rev-parse", "HEAD"))
}

func TestCaptureUnusualPaths(t *testing.T) {
	repo := fixtureRepo(t)
	names := []string{"empty space.txt", "binary space.bin", "tab\tname.txt", "quote\"name.txt", "世界.txt", "line\nname.txt"}
	for _, name := range names {
		body := "hello\n"
		if strings.HasPrefix(name, "empty") {
			body = ""
		}
		if strings.HasPrefix(name, "binary") {
			body = "\x00\xff"
		}
		require.NoError(t, os.WriteFile(filepath.Join(repo, name), []byte(body), 0600))
	}
	snap, err := captureWorkingTree(repo)
	require.NoError(t, err)
	doc, err := snapshotDocument(snap)
	require.NoError(t, err)
	var paths []string
	for _, f := range doc.Files {
		paths = append(paths, f.DisplayPath)
	}
	for _, name := range names {
		require.Contains(t, paths, name)
	}
}

func TestCapturePRConsistency(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX gh fixture")
	}
	for _, moving := range []bool{false, true} {
		t.Run(fmt.Sprint(moving), func(t *testing.T) {
			dir := t.TempDir()
			script := `#!/bin/sh
if [ "$2" = view ]; then
  if [ -f "$ASIDE_GH_COUNTER" ] && [ "$ASIDE_GH_MOVING" = true ]; then head=changed; else head=head; fi
  touch "$ASIDE_GH_COUNTER"
  printf '{"baseRefOid":"base","headRefOid":"%s","title":"Fixture PR","url":"https://example.test/pr/1"}\n' "$head"
else
  cat "$ASIDE_GH_DIFF"
fi
`
			require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0700))
			diffPath := filepath.Join(dir, "diff")
			require.NoError(t, os.WriteFile(diffPath, []byte(reviewFixture), 0600))
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("ASIDE_GH_COUNTER", filepath.Join(dir, "counter"))
			t.Setenv("ASIDE_GH_MOVING", fmt.Sprint(moving))
			t.Setenv("ASIDE_GH_DIFF", diffPath)
			snap, title, meta, err := capturePR(dir, "123")
			if moving {
				require.ErrorContains(t, err, "changed while reading")
				return
			}
			require.NoError(t, err)
			require.Equal(t, "head", snap.Head)
			require.Equal(t, reviewFixture, snap.Diff)
			require.Equal(t, "Fixture PR", title)
			require.Equal(t, "https://example.test/pr/1", meta.URL)
			require.Contains(t, snap.Contents[0].Missing, "not in this clone", "Aside never fetches; the diff-only view explains why")
		})
	}
}

func TestCapturePRUsesLocalCommitsForFullText(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX gh fixture")
	}
	repo := fixtureRepo(t)
	base := testGit(t, repo, "rev-parse", "HEAD")
	testGit(t, repo, "commit", "-qam", "pr change")
	head := testGit(t, repo, "rev-parse", "HEAD")
	diff := testGit(t, repo, "diff", base, head) + "\n"
	dir := t.TempDir()
	script := `#!/bin/sh
if [ "$2" = view ]; then
  printf '{"baseRefOid":"%s","headRefOid":"%s","title":"Local PR","url":"https://example.test/pr/2"}\n' "$ASIDE_BASE" "$ASIDE_HEAD"
else
  cat "$ASIDE_GH_DIFF"
fi
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "diff"), []byte(diff), 0600))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ASIDE_BASE", base)
	t.Setenv("ASIDE_HEAD", head)
	t.Setenv("ASIDE_GH_DIFF", filepath.Join(dir, "diff"))
	snap, _, _, err := capturePR(repo, "2")
	require.NoError(t, err)
	require.Len(t, snap.Contents, 1)
	require.Empty(t, snap.Contents[0].Missing)
	require.NotEmpty(t, snap.Contents[0].Old)
	require.NotEmpty(t, snap.Contents[0].New)
}
func TestCaptureRenameAndSymlink(t *testing.T) {
	repo := fixtureRepo(t)
	testGit(t, repo, "add", ".")
	testGit(t, repo, "commit", "-qm", "baseline")
	testGit(t, repo, "mv", "main.go", "new name.go")
	external := filepath.Join(t.TempDir(), "private-target.txt")
	require.NoError(t, os.WriteFile(external, []byte("target content must stay outside review"), 0600))
	require.NoError(t, os.Symlink(external, filepath.Join(repo, "link")))
	snap, err := captureWorkingTree(repo)
	require.NoError(t, err)
	require.NotContains(t, snap.Diff, "target content must stay outside review")
	doc, err := snapshotDocument(snap)
	require.NoError(t, err)
	require.Equal(t, "new name.go", doc.Files[0].DisplayPath)
	require.Empty(t, snap.Files)
	files, err := listSnapshotFiles(repo, snap)
	require.NoError(t, err)
	require.Contains(t, files, "link")
	require.Contains(t, files, "new name.go")
}

func TestCaptureWorkingTreeUsesPerStepTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX git shim")
	}
	repo := fixtureRepo(t)
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	shimDir := t.TempDir()
	// Two 600 ms delays exceed a shared 1 s budget. Each step still has
	// 400 ms for process startup and Git on a busy machine.
	trace := filepath.Join(shimDir, "delayed")
	t.Setenv("ASIDE_TEST_DELAYED_GIT", trace)
	script := fmt.Sprintf(`#!/bin/sh
case "$*" in
  *status*--porcelain=v1*) echo status >> "$ASIDE_TEST_DELAYED_GIT"; sleep 0.6 ;;
  *diff*--find-renames*) echo diff >> "$ASIDE_TEST_DELAYED_GIT"; sleep 0.6 ;;
esac
exec %q "$@"
`, realGit)
	require.NoError(t, os.WriteFile(filepath.Join(shimDir, "git"), []byte(script), 0700))
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	prev := gitCaptureTimeout
	gitCaptureTimeout = time.Second
	t.Cleanup(func() { gitCaptureTimeout = prev })

	snap, fp, err := captureWorkingTreeWithFingerprint(repo)
	require.NoError(t, err)
	delayed, err := os.ReadFile(trace)
	require.NoError(t, err)
	require.Equal(t, "status\ndiff\n", string(delayed))
	require.Contains(t, snap.Diff, "Hello, 世界")
	require.NotEmpty(t, fp)
}

func TestListSnapshotFilesSparseAndRange(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sparse index trace")
	}
	repo := t.TempDir()
	repo, _ = filepath.EvalSymlinks(repo)
	testGit(t, repo, "init", "-q")
	testGit(t, repo, "config", "user.name", "Aside tests")
	testGit(t, repo, "config", "user.email", "aside@example.test")
	testGit(t, repo, "config", "commit.gpgsign", "false")
	testGit(t, repo, "config", "core.hooksPath", "/dev/null")
	for _, dir := range []string{"included", "excluded"} {
		require.NoError(t, os.MkdirAll(filepath.Join(repo, dir), 0700))
		require.NoError(t, os.WriteFile(filepath.Join(repo, dir, "file.txt"), []byte(dir+"\n"), 0600))
	}
	testGit(t, repo, "add", ".")
	testGit(t, repo, "commit", "-qm", "init")
	base := testGit(t, repo, "rev-parse", "HEAD")

	require.NoError(t, os.WriteFile(filepath.Join(repo, "included", "file.txt"), []byte("changed\n"), 0600))
	testGit(t, repo, "add", ".")
	testGit(t, repo, "commit", "-qm", "second")
	head := testGit(t, repo, "rev-parse", "HEAD")

	// Range snapshots list files lazily from the head commit tree.
	store := ReviewStore{Dir: t.TempDir()}
	rangeRev, err := openReview(store, repo, base, head, "")
	require.NoError(t, err)
	a := NewAside(store, rangeRev, DefaultAsideInitialState())
	require.Equal(t, []string{"included/file.txt"}, a.paths)
	a.toggleAllFiles()
	require.Equal(t, []string{"excluded/file.txt", "included/file.txt"}, a.paths)

	// Sparse working-tree file listing must stay sparse and omit sparse directory markers.
	if _, err := runGit(context.Background(), repo, "sparse-checkout", "init", "--cone", "--sparse-index"); err != nil {
		t.Skipf("git sparse-index unavailable: %v", err)
	}
	testGit(t, repo, "sparse-checkout", "set", "included")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "included", "new.txt"), []byte("new\n"), 0600))

	tracePath := filepath.Join(t.TempDir(), "trace.perf")
	t.Setenv("GIT_TRACE2_PERF", tracePath)

	snap, err := captureWorkingTree(repo)
	require.NoError(t, err)
	files, err := listSnapshotFiles(repo, snap)
	require.NoError(t, err)
	require.Equal(t, []string{"included/file.txt", "included/new.txt"}, files)

	trace, err := os.ReadFile(tracePath)
	require.NoError(t, err)
	require.NotContains(t, string(trace), "ensure_full_index", "lazy all-files listing must not expand a sparse index")
}

func TestCaptureWorkingTreeAvoidsFullRepoLsFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX git shim")
	}
	repo := fixtureRepo(t)
	testGit(t, repo, "config", "status.showUntrackedFiles", "no")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "top-new.txt"), []byte("top\n"), 0600))
	require.NoError(t, os.MkdirAll(filepath.Join(repo, "dir[1]", "nested"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(repo, "dir[1]", "nested", "a.txt"), []byte("nested\n"), 0600))

	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	shimDir := t.TempDir()
	logPath := filepath.Join(shimDir, "git.log")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$*\" >> %q\nexec %q \"$@\"\n", logPath, realGit)
	require.NoError(t, os.WriteFile(filepath.Join(shimDir, "git"), []byte(script), 0700))
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	snap, err := captureWorkingTree(repo)
	require.NoError(t, err)
	doc, err := snapshotDocument(snap)
	require.NoError(t, err)
	var paths []string
	for _, f := range doc.Files {
		paths = append(paths, f.DisplayPath)
	}
	require.Contains(t, paths, "main.go")
	require.Contains(t, paths, "top-new.txt")
	require.Contains(t, paths, "dir[1]/nested/a.txt")
	require.Empty(t, snap.Files, "working-tree capture should not eagerly list every tracked file in the repository")

	logged, err := os.ReadFile(logPath)
	require.NoError(t, err)
	for _, line := range strings.Split(strings.TrimSpace(string(logged)), "\n") {
		if strings.Contains(line, "ls-files") {
			require.NotContains(t, line, "--cached", "working-tree capture must not run git ls-files --cached")
			require.Contains(t, line, " -- ", "untracked ls-files calls must be scoped to specific untracked directories")
		}
	}
}

func TestCaptureWorkingTreeDoesNotExpandSparseIndex(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sparse index trace")
	}
	repo := t.TempDir()
	repo, _ = filepath.EvalSymlinks(repo)
	testGit(t, repo, "init", "-q")
	testGit(t, repo, "config", "user.name", "Aside tests")
	testGit(t, repo, "config", "user.email", "aside@example.test")
	testGit(t, repo, "config", "commit.gpgsign", "false")
	testGit(t, repo, "config", "core.hooksPath", "/dev/null")
	for _, dir := range []string{"included", "excluded"} {
		require.NoError(t, os.MkdirAll(filepath.Join(repo, dir), 0700))
		require.NoError(t, os.WriteFile(filepath.Join(repo, dir, "file.txt"), []byte(dir+"\n"), 0600))
	}
	testGit(t, repo, "add", ".")
	testGit(t, repo, "commit", "-qm", "init")
	if _, err := runGit(context.Background(), repo, "sparse-checkout", "init", "--cone", "--sparse-index"); err != nil {
		t.Skipf("git sparse-index unavailable: %v", err)
	}
	testGit(t, repo, "sparse-checkout", "set", "included")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "included", "file.txt"), []byte("updated\n"), 0600))

	tracePath := filepath.Join(t.TempDir(), "trace.perf")
	t.Setenv("GIT_TRACE2_PERF", tracePath)

	snap, err := captureWorkingTree(repo)
	require.NoError(t, err)
	require.Contains(t, snap.Diff, "+updated")

	trace, err := os.ReadFile(tracePath)
	require.NoError(t, err)
	require.NotContains(t, string(trace), "ensure_full_index", "working-tree capture must not expand a sparse index")
}

func TestRunGitTimeoutReportsDeadlineExceeded(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX git shim")
	}
	shimDir := t.TempDir()
	script := "#!/bin/sh\nsleep 5\n"
	require.NoError(t, os.WriteFile(filepath.Join(shimDir, "git"), []byte(script), 0700))
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := runGit(ctx, shimDir, "status")
	require.Error(t, err)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Contains(t, err.Error(), "timed out")
	require.NotContains(t, err.Error(), ": :")
}
