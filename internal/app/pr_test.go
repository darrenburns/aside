package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestParsePRURLAndGitRemote(tt *testing.T) {
	parsed, ok := parsePRURL("https://GitHub.com/DarrenBurns/Aside/pull/42/files?w=1#diff-abc")
	require.True(tt, ok)
	require.Equal(tt, "github.com", parsed.Host)
	require.Equal(tt, "DarrenBurns", parsed.Owner)
	require.Equal(tt, "Aside", parsed.Repo)
	require.Equal(tt, 42, parsed.Number)
	require.Equal(tt, "https://github.com/DarrenBurns/Aside/pull/42", parsed.URL)

	// Canonical review ID is case-insensitive across host/owner/repo.
	require.Equal(tt, prReviewID("https://github.com/darrenburns/aside/pull/42"), prReviewID(parsed.URL))

	for _, bad := range []string{
		"",
		"42",
		"-42",
		"https://github.com/darrenburns/aside/issues/42",
		"https://github.com/darrenburns/aside/pull/abc",
		"https://github.com/darrenburns/aside/pull/0",
		"ftp://github.com/darrenburns/aside/pull/42",
	} {
		_, ok := parsePRURL(bad)
		require.False(tt, ok, bad)
	}

	n, ok := parsePRNumber("#42")
	require.True(tt, ok)
	require.Equal(tt, 42, n)
	_, ok = parsePRNumber("-1")
	require.False(tt, ok)

	cases := []struct {
		raw   string
		host  string
		owner string
		repo  string
	}{
		{"https://github.com/DarrenBurns/Aside.git", "github.com", "darrenburns", "aside"},
		{"https://token@github.com/darrenburns/aside", "github.com", "darrenburns", "aside"},
		{"git@github.com:DarrenBurns/Aside.git", "github.com", "darrenburns", "aside"},
		{"ssh://git@github.corp.example:22/Org/Service.git", "github.corp.example", "org", "service"},
	}
	for _, tc := range cases {
		h, o, r, ok := parseGitRemoteRepo(tc.raw)
		require.True(tt, ok, tc.raw)
		require.Equal(tt, tc.host, h)
		require.Equal(tt, tc.owner, o)
		require.Equal(tt, tc.repo, r)
	}
}

// writeMockGH installs a mock gh script on PATH that logs invocations and serves
// PR metadata (and optionally a diff file).
func writeMockGH(tt *testing.T, script string) string {
	tt.Helper()
	if runtime.GOOS == "windows" {
		tt.Skip("POSIX gh fixture")
	}
	dir := tt.TempDir()
	require.NoError(tt, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0700))
	tt.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func TestCapturePRLocalFastPathMakesOneGHCall(tt *testing.T) {
	project, linked := worktreeFixture(tt)
	// Commit a change on linked (the PR head) and also advance main afterwards
	// so we verify the local path uses merge-base (excluding main's later commit).
	require.NoError(tt, os.WriteFile(filepath.Join(linked, "main.go"), []byte("package main\n\nfunc greeting() string {\n    return \"Hello from PR\"\n}\n"), 0600))
	testGit(tt, linked, "add", "main.go")
	testGit(tt, linked, "commit", "-qm", "pr change")
	head := testGit(tt, linked, "rev-parse", "HEAD")

	require.NoError(tt, os.WriteFile(filepath.Join(project, "unrelated.go"), []byte("package main\n"), 0600))
	testGit(tt, project, "add", "unrelated.go")
	testGit(tt, project, "commit", "-qm", "main moves on")
	base := testGit(tt, project, "rev-parse", "main")

	logPath := filepath.Join(tt.TempDir(), "gh.log")
	writeMockGH(tt, `#!/bin/sh
echo "$@" >> "$ASIDE_GH_LOG"
if [ "$2" = diff ]; then
  echo "unexpected gh pr diff call" >&2
  exit 1
fi
printf '{"number":42,"baseRefOid":"%s","headRefOid":"%s","baseRefName":"main","headRefName":"fix/login","title":"Fix login","url":"https://github.com/darrenburns/aside/pull/42","state":"OPEN","isDraft":true}\n' "$ASIDE_BASE" "$ASIDE_HEAD"
`)
	tt.Setenv("ASIDE_GH_LOG", logPath)
	tt.Setenv("ASIDE_BASE", base)
	tt.Setenv("ASIDE_HEAD", head)

	snap, title, meta, err := capturePR(project, "#42")
	require.NoError(tt, err)
	require.Equal(tt, "Fix login", title)
	require.Equal(tt, PRMeta{
		Owner:   "darrenburns",
		Repo:    "aside",
		Number:  42,
		URL:     "https://github.com/darrenburns/aside/pull/42",
		BaseRef: "main",
		HeadRef: "fix/login",
		State:   "OPEN",
		Draft:   true,
	}, meta)
	require.Contains(tt, snap.Diff, "Hello from PR")
	require.NotContains(tt, snap.Diff, "unrelated.go", "three-dot diff excludes commits added to main after merge-base")
	require.NotEmpty(tt, snap.Contents)
	for _, c := range snap.Contents {
		require.Empty(tt, c.Missing, "local fast path stores full text blobs")
	}

	calls, err := os.ReadFile(logPath)
	require.NoError(tt, err)
	lines := strings.Split(strings.TrimSpace(string(calls)), "\n")
	require.Len(tt, lines, 1, "only a single gh pr view call should run when commits are local")
	require.Contains(tt, lines[0], "pr view 42")
}

func TestPRReviewSharedAcrossWorktreeFamily(tt *testing.T) {
	project, linked := worktreeFixture(tt)
	unrelated := fixtureRepo(tt)
	testGit(tt, project, "remote", "add", "origin", "git@github.com:darrenburns/aside.git")
	testGit(tt, unrelated, "remote", "add", "origin", "https://github.com/acme/other.git")

	base := testGit(tt, project, "rev-parse", "main")
	head := testGit(tt, linked, "rev-parse", "HEAD")

	writeMockGH(tt, `#!/bin/sh
printf '{"number":42,"baseRefOid":"%s","headRefOid":"%s","baseRefName":"main","headRefName":"fix/login","title":"Fix login","url":"https://github.com/darrenburns/aside/pull/42","state":"OPEN","isDraft":false}\n' "$ASIDE_BASE" "$ASIDE_HEAD"
`)
	tt.Setenv("ASIDE_BASE", base)
	tt.Setenv("ASIDE_HEAD", head)

	store := ReviewStore{Dir: tt.TempDir()}

	// Claude Code opens PR #42 from the linked worktree; Darren opens it from main.
	fromWorktree, err := openReview(store, linked, "", "", "42")
	require.NoError(tt, err)
	fromMain, err := openReview(store, project, "", "", "#42")
	require.NoError(tt, err)
	require.Equal(tt, prReviewID("https://github.com/darrenburns/aside/pull/42"), fromWorktree.ID)
	require.Equal(tt, fromWorktree.ID, fromMain.ID, "main checkout and linked worktree share one PR review ID")
	require.Equal(tt, project, fromWorktree.Repo, "PR binds to the permanent main checkout")

	// Darren leaves local feedback and submits it.
	input := AnnotationInput{Key: "k1", Snapshot: fromMain.Current, Path: "login.go", Side: "new", Start: 3, End: 3, Kind: "feedback", Body: "Validate empty password."}
	updated, err := store.Publish(fromMain.ID, localUser, []AnnotationInput{input}, true)
	require.NoError(tt, err)

	// Claude Code in the linked worktree can list, resolve without ID, read, wait, and reply.
	listed, err := reviewOperation(store, linked, "list", ReviewRequest{})
	require.NoError(tt, err)
	summaries := listed.([]ReviewSummary)
	require.Len(tt, summaries, 1)
	require.Equal(tt, fromMain.ID, summaries[0].ID)
	require.NotNil(tt, summaries[0].PR)
	require.Equal(tt, 42, summaries[0].PR.Number)

	fb, err := reviewOperation(store, linked, "feedback", ReviewRequest{})
	require.NoError(tt, err)
	fbResult := fb.(FeedbackResult)
	require.Equal(tt, fromMain.ID, fbResult.ID)
	require.Len(tt, fbResult.Threads, 1)
	require.Contains(tt, fbResult.Markdown, "PR: https://github.com/darrenburns/aside/pull/42")

	waited, err := waitForFeedback(context.Background(), store, linked, fromMain.ID, 0, testPoll)
	require.NoError(tt, err)
	require.Len(tt, waited.Threads, 1)

	_, err = reviewOperation(store, linked, "reply", ReviewRequest{ID: fromMain.ID, Thread: updated.Threads[0].ID, Body: "Added empty check."})
	require.NoError(tt, err)

	// An unrelated repository cannot read or wait on this PR review.
	_, err = reviewOperation(store, unrelated, "read", ReviewRequest{ID: fromMain.ID})
	require.ErrorContains(tt, err, "different repository")
	_, err = waitForFeedback(context.Background(), store, unrelated, fromMain.ID, 0, testPoll)
	require.ErrorContains(tt, err, "different repository")

	// Removing the temporary linked worktree leaves full-file reads intact via project.
	testGit(tt, project, "worktree", "remove", "--force", linked)
	lines, err := store.FileLines(updated, updated.Current, "login.go", "new")
	require.NoError(tt, err)
	require.Contains(tt, strings.Join(lines, "\n"), "func login()")
}

func TestPRURLResolvesKnownRepoAndAllowsRepoLessOutsideClone(tt *testing.T) {
	project, linked := worktreeFixture(tt)
	unrelated := fixtureRepo(tt)
	nonGitDir := tt.TempDir()
	testGit(tt, project, "remote", "add", "origin", "https://github.com/darrenburns/aside.git")
	testGit(tt, unrelated, "remote", "add", "origin", "https://github.com/acme/other.git")

	base := testGit(tt, project, "rev-parse", "main")
	head := testGit(tt, linked, "rev-parse", "HEAD")

	diffPath := filepath.Join(tt.TempDir(), "remote.diff")
	require.NoError(tt, os.WriteFile(diffPath, []byte(reviewFixture), 0600))
	writeMockGH(tt, `#!/bin/sh
if [ "$2" = diff ]; then
  cat "$ASIDE_REMOTE_DIFF"
  exit 0
fi
case "$3" in
  *darrenburns/aside*)
    printf '{"number":42,"baseRefOid":"%s","headRefOid":"%s","baseRefName":"main","headRefName":"fix/login","title":"Fix login","url":"https://github.com/darrenburns/aside/pull/42","state":"OPEN"}\n' "$ASIDE_BASE" "$ASIDE_HEAD"
    ;;
  *)
    printf '{"number":99,"baseRefOid":"remote-base","headRefOid":"remote-head","baseRefName":"main","headRefName":"remote-feat","title":"Remote PR","url":"https://github.com/external/repo/pull/99","state":"OPEN"}\n'
    ;;
esac
`)
	tt.Setenv("ASIDE_BASE", base)
	tt.Setenv("ASIDE_HEAD", head)
	tt.Setenv("ASIDE_REMOTE_DIFF", diffPath)

	store := ReviewStore{Dir: tt.TempDir()}

	// Seed the store with project so Aside knows about darrenburns/aside.
	_, err := openReview(store, project, "", "", "")
	require.NoError(tt, err)

	// Opening darrenburns/aside PR URL from an unrelated repo matches project instead of misfiling under unrelated.
	matched, err := openReview(store, unrelated, "", "", "https://github.com/darrenburns/aside/pull/42/files")
	require.NoError(tt, err)
	require.Equal(tt, project, matched.Repo)
	require.Empty(tt, matched.Snapshots[matched.Current].Contents[0].Missing)

	// Cached lookup finds it by URL (including /files) and by number from project, never from unrelated.
	require.NotNil(tt, findCachedPR(store, nonGitDir, "https://github.com/darrenburns/aside/pull/42/files"))
	require.NotNil(tt, findCachedPR(store, linked, "#42"))
	require.Nil(tt, findCachedPR(store, unrelated, "42"))

	// Opening an external PR URL from an unrelated repo does not misfile it under unrelated.
	remote, err := openReview(store, unrelated, "", "", "https://github.com/external/repo/pull/99")
	require.NoError(tt, err)
	require.Empty(tt, remote.Repo)
	require.Contains(tt, remote.Snapshots[remote.Current].Contents[0].Missing, "no local clone")

	// CLI open & feedback work on a repo-less PR URL outside any git directory.
	prevWD, err := os.Getwd()
	require.NoError(tt, err)
	require.NoError(tt, os.Chdir(nonGitDir))
	tt.Cleanup(func() { _ = os.Chdir(prevWD) })

	var out strings.Builder
	require.NoError(tt, runReviewCLI(store, []string{"open", "--pr", "https://github.com/external/repo/pull/99"}, strings.NewReader(""), &out, &out))
	require.Contains(tt, out.String(), remote.ID)

	out.Reset()
	require.NoError(tt, runReviewCLI(store, []string{"feedback", "--id", remote.ID, "--format", "markdown"}, strings.NewReader(""), &out, &out))
	require.Contains(tt, out.String(), "PR: https://github.com/external/repo/pull/99")
}

func TestPRRefreshAndCompareSnapshots(tt *testing.T) {
	project, linked := worktreeFixture(tt)
	base := testGit(tt, project, "rev-parse", "main")
	head1 := testGit(tt, linked, "rev-parse", "HEAD")

	headFile := filepath.Join(tt.TempDir(), "head")
	require.NoError(tt, os.WriteFile(headFile, []byte(head1), 0600))
	writeMockGH(tt, `#!/bin/sh
HEAD=$(cat "$ASIDE_HEAD_FILE")
printf '{"number":42,"baseRefOid":"%s","headRefOid":"%s","baseRefName":"main","headRefName":"fix/login","title":"Fix login","url":"https://github.com/darrenburns/aside/pull/42","state":"OPEN"}\n' "$ASIDE_BASE" "$HEAD"
`)
	tt.Setenv("ASIDE_BASE", base)
	tt.Setenv("ASIDE_HEAD_FILE", headFile)

	store := ReviewStore{Dir: tt.TempDir()}
	r1, err := openReview(store, linked, "", "", "42")
	require.NoError(tt, err)

	a := NewAside(store, r1, DefaultAsideInitialState())
	a.captured = r1.Snapshots[r1.Current].Head

	// Refreshing with no new PR commits reports up to date.
	same, err := refreshPRReview(store, r1.Repo, r1.PR.URL)
	require.NoError(tt, err)
	a.finishRefreshPR(r1.ID, r1.Current, false, same, nil)
	require.Equal(tt, "PR #42 is up to date", a.status.Peek())

	// Claude Code pushes a follow-up fix to the PR branch.
	require.NoError(tt, os.WriteFile(filepath.Join(linked, "login.go"), []byte("package main\n\nfunc login(user string) bool { return user != \"\" }\n"), 0600))
	testGit(tt, linked, "add", "login.go")
	testGit(tt, linked, "commit", "-qm", "validate user")
	head2 := testGit(tt, linked, "rev-parse", "HEAD")
	require.NoError(tt, os.WriteFile(headFile, []byte(head2), 0600))

	r2, err := refreshPRReview(store, r1.Repo, r1.PR.URL)
	require.NoError(tt, err)
	require.Equal(tt, r1.ID, r2.ID)
	require.Len(tt, r2.History, 2)
	a.finishRefreshPR(r1.ID, r1.Current, false, r2, nil)
	require.Contains(tt, a.status.Peek(), "s shows what changed since the previous snapshot")
	require.Equal(tt, head2, a.captured)

	// Pressing s compares round 1 vs round 2 cleanly.
	a.toggleCompare()
	require.Equal(tt, r1.Current, a.compareFrom)
	require.Contains(tt, a.paths, "login.go")
	require.NotContains(tt, a.paths, "main.go", "main.go did not change between PR rounds")
}

func TestPRInSwitcherHeaderAndOpenNewestUnread(tt *testing.T) {
	project, linked := worktreeFixture(tt)
	base := testGit(tt, project, "rev-parse", "main")
	head := testGit(tt, linked, "rev-parse", "HEAD")
	writeMockGH(tt, `#!/bin/sh
printf '{"number":42,"baseRefOid":"%s","headRefOid":"%s","baseRefName":"main","headRefName":"fix/login","title":"Fix login","url":"https://github.com/darrenburns/aside/pull/42","state":"OPEN"}\n' "$ASIDE_BASE" "$ASIDE_HEAD"
`)
	tt.Setenv("ASIDE_BASE", base)
	tt.Setenv("ASIDE_HEAD", head)

	store := ReviewStore{Dir: tt.TempDir()}
	wtReview, err := openReview(store, project, "", "", "")
	require.NoError(tt, err)
	prReview, err := openReview(store, linked, "", "", "42")
	require.NoError(tt, err)
	finding := AnnotationInput{Key: "f1", Snapshot: prReview.Current, Path: "login.go", Side: "new", Start: 3, End: 3, Kind: "finding", Body: "Needs validation."}
	prReview, err = store.Publish(prReview.ID, "agent", []AnnotationInput{finding}, true)
	require.NoError(tt, err)

	// Scanner lists the PR entry with unread count first.
	scanner := newWorktreeScanner(store, []string{project})
	entries := scanner.scan(wtReview.ID)
	require.NotEmpty(tt, entries)
	require.Equal(tt, prReview.ID, entries[0].ReviewID)
	require.True(tt, entries[0].IsPR())
	require.Equal(tt, "#42", entries[0].Name())
	require.Equal(tt, "Fix login", entries[0].PRTitle)
	require.Equal(tt, 1, entries[0].Unread)

	// openNewestUnread opens the PR review directly instead of mistaking it for a live worktree.
	opened, fp, status := openNewestUnread(store)
	require.NotNil(tt, opened)
	require.Equal(tt, prReview.ID, opened.ID)
	require.Equal(tt, head, fp)
	require.Equal(tt, "Opened PR #42: 1 new", status)

	// Switching to the PR in Aside renders the PR header and switcher row cleanly.
	a := NewAside(store, wtReview, DefaultAsideInitialState())
	a.setWorktrees(entries)
	a.switchWorktree(entries[0])
	require.Equal(tt, prReview.ID, a.review.ID)
	header := strings.Split(t.RenderToPlainString(a, 120, 20), "\n")[0]
	require.Contains(tt, header, "aside ▸ #42 Fix login  fix/login → main")

	// Open switcher with another PR having unread comments to verify switcher row rendering.
	pr2, err := store.OpenPR("", "Improve parser", PRMeta{
		Owner:   "darrenburns",
		Repo:    "aside",
		Number:  77,
		URL:     "https://github.com/darrenburns/aside/pull/77",
		BaseRef: "main",
		HeadRef: "feat/parser",
		Draft:   true,
	}, ReviewSnapshot{Diff: reviewFixture, Base: "b", Head: "h"})
	require.NoError(tt, err)
	a.setWorktrees([]worktreeEntry{
		{Worktree: Worktree{Path: "", Branch: "feat/parser"}, Project: "aside", Source: pr2.Source, ReviewID: pr2.ID, PR: pr2.PR, PRTitle: pr2.Title, Activity: time.Now()},
		entries[0],
	})
	a.openSwitcher()
	screen := t.RenderToPlainString(a, 110, 24)
	require.Contains(tt, screen, "aside / #77")
	require.Contains(tt, screen, "Improve parser")
	require.Contains(tt, screen, "draft PR")
}
