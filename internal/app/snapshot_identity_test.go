package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseSuppressedBlankContext(t *testing.T) {
	doc, err := parseUnifiedDiff("diff --git a/file b/file\n@@ -7,3 +8,3 @@\n first\n\n-old\n+new\n\n")
	require.NoError(t, err)
	rows := doc.Files[0].Hunks[0].Lines
	require.Len(t, rows, 5)
	require.Equal(t, DiffLineContext, rows[1].Kind)
	require.Equal(t, 9, rows[2].OldLine)
	require.Equal(t, 10, rows[3].NewLine)
	require.Equal(t, DiffLineMeta, rows[4].Kind)
}

func TestCaptureOverridesGitDiffFormatting(t *testing.T) {
	repo := fixtureRepo(t)
	// These settings also reach the no-index diff run outside the checkout.
	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", "diff.mnemonicPrefix")
	t.Setenv("GIT_CONFIG_VALUE_0", "true")
	t.Setenv("GIT_CONFIG_KEY_1", "diff.suppressBlankEmpty")
	t.Setenv("GIT_CONFIG_VALUE_1", "true")
	check := func(snap ReviewSnapshot) {
		t.Helper()
		require.Empty(t, contentsFor(snap, "main.go").Missing)
		got, err := anchorFor(snap, "main.go", "new", 4, 4, nil)
		require.NoError(t, err)
		require.Equal(t, "    // Welcome everyone.", got.Quote)
	}
	working, err := captureWorkingTree(repo)
	require.NoError(t, err)
	check(working)
	base := testGit(t, repo, "rev-parse", "HEAD")
	testGit(t, repo, "commit", "-qam", "change")
	head := testGit(t, repo, "rev-parse", "HEAD")
	committed, err := captureRange(repo, base, head)
	require.NoError(t, err)
	check(committed)
	file, err := diffTexts("example.txt", []string{"first", "", "old", "last"}, []string{"first", "", "new", "last"}, true, true)
	require.NoError(t, err)
	anchor, err := anchorForDoc("id", &DiffDocument{Files: []*DiffFile{file}}, "example.txt", "new", 3, 3, nil)
	require.NoError(t, err)
	require.Equal(t, "new", anchor.Quote)
	t.Logf("Worktree and committed range agree on main.go line 4. Round comparison quotes example.txt line 3 as %q.", anchor.Quote)

	t.Setenv("ASIDE_BASE", base)
	t.Setenv("ASIDE_HEAD", head)
	writeMockGH(t, `#!/bin/sh
printf '{"number":5,"baseRefOid":"%s","headRefOid":"%s","url":"https://github.com/team/project/pull/5"}\n' "$ASIDE_BASE" "$ASIDE_HEAD"
`)
	pr, _, _, err := capturePR(repo, "5")
	require.NoError(t, err)
	check(pr)
}

func TestPRComparisonTrees(t *testing.T) {
	project, linked := worktreeFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(project, "main.go"), []byte("package main\n\nfunc greeting() string {\n    return \"main only\"\n}\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(project, "unrelated.go"), []byte("package unrelated\n"), 0600))
	testGit(t, project, "add", "main.go", "unrelated.go")
	testGit(t, project, "commit", "-qm", "main diverges")
	t.Setenv("ASIDE_BASE", testGit(t, project, "rev-parse", "main"))
	t.Setenv("ASIDE_HEAD", testGit(t, linked, "rev-parse", "HEAD"))
	writeMockGH(t, `#!/bin/sh
printf '{"number":5,"baseRefOid":"%s","headRefOid":"%s","url":"https://github.com/team/project/pull/5"}\n' "$ASIDE_BASE" "$ASIDE_HEAD"
`)
	store := ReviewStore{Dir: t.TempDir()}
	opened, err := openReview(store, project, "", "", "5")
	require.NoError(t, err)
	r, err := store.Read(opened.ID)
	require.NoError(t, err)
	snap := r.Snapshots[r.Current]
	require.Equal(t, testGit(t, project, "merge-base", snap.Base, snap.Head), snap.MergeBase)
	for _, capture := range []string{"local", "legacy"} {
		if capture == "legacy" {
			snap.MergeBase = ""
			r.Snapshots[r.Current] = snap
		}
		lines, err := store.FileLines(r, r.Current, "main.go", "old")
		require.NoError(t, err)
		exists, err := store.FileExists(r, r.Current, "unrelated.go")
		require.NoError(t, err)
		t.Logf("%s PR old line 4 = %q, main-only file exists = %v", capture, strings.TrimSpace(lines[3]), exists)
		require.Equal(t, `return "Hello"`, strings.TrimSpace(lines[3]))
		require.False(t, exists)
	}
}

func TestPRNumberCacheRequiresUnambiguousRemote(t *testing.T) {
	t.Setenv("GH_REPO", "")
	t.Setenv("GH_HOST", "")
	project, linked := worktreeFixture(t)
	testGit(t, project, "remote", "add", "origin", "git@github.com:fork/demo.git")
	t.Setenv("ASIDE_BASE", testGit(t, project, "rev-parse", "main"))
	t.Setenv("ASIDE_HEAD", testGit(t, linked, "rev-parse", "HEAD"))
	writeMockGH(t, `#!/bin/sh
case "$3" in
  */fork/*) owner=fork ;;
  42) owner=upstream ;;
  *) exit 1 ;;
esac
printf '{"number":42,"baseRefOid":"%s","headRefOid":"%s","url":"https://github.com/%s/demo/pull/42"}\n' "$ASIDE_BASE" "$ASIDE_HEAD" "$owner"
`)
	store := ReviewStore{Dir: t.TempDir()}
	fork, err := openReview(store, project, "", "", "https://github.com/fork/demo/pull/42")
	require.NoError(t, err)
	require.NotNil(t, findCachedPR(store, project, "#42"))
	t.Setenv("GH_REPO", "upstream/demo")
	require.Nil(t, findCachedPR(store, project, "#42"))
	t.Setenv("GH_REPO", "")
	testGit(t, project, "config", "remote.origin.gh-resolved", "upstream/demo")
	require.Nil(t, findCachedPR(store, project, "#42"))
	testGit(t, project, "config", "--unset", "remote.origin.gh-resolved")
	testGit(t, project, "remote", "add", "upstream", "https://github.com/upstream/demo.git")
	require.Nil(t, findCachedPR(store, project, "#42"), "even one cached match can belong to the wrong remote")
	require.NotNil(t, findCachedPR(store, project, fork.PR.URL))
	opened, err := openReview(store, project, "", "", "#42")
	require.NoError(t, err)
	t.Logf("Cached URL = %s, numeric #42 opens %s", fork.PR.URL, opened.PR.URL)
	require.Equal(t, "https://github.com/upstream/demo/pull/42", opened.PR.URL)
	require.Nil(t, findCachedPR(store, project, "#42"))
}

func TestLegacyPRRenameKeepsOldText(t *testing.T) {
	repo, _, _ := contentRepo(t)
	testGit(t, repo, "mv", "helper.txt", "new.txt")
	testGit(t, repo, "commit", "-qm", "rename")
	snap, err := captureRange(repo, "HEAD^", "HEAD")
	require.NoError(t, err)
	store := ReviewStore{Dir: t.TempDir()}
	r, err := store.OpenPR(repo, "Rename", PRMeta{URL: "https://github.com/team/project/pull/7"}, snap)
	require.NoError(t, err)
	for _, path := range []string{"helper.txt", "new.txt"} {
		lines, err := store.FileLines(r, r.Current, path, "old")
		require.NoError(t, err)
		require.Equal(t, []string{"alpha", "beta", "gamma"}, lines)
	}
}

func TestCompareWorktreeRenameRespectsBothPaths(t *testing.T) {
	repo, _, _ := contentRepo(t)
	store := ReviewStore{Dir: t.TempDir()}
	before, err := openReview(store, repo, "", "", "")
	require.NoError(t, err)
	testGit(t, repo, "mv", "helper.txt", "new.txt")
	after, err := openReview(store, repo, "", "", "")
	require.NoError(t, err)
	for _, pair := range []struct{ from, to, old, new string }{
		{before.Current, after.Current, "helper.txt", "new.txt"},
		{after.Current, before.Current, "new.txt", "helper.txt"},
	} {
		doc, err := compareSnapshots(store, after, pair.from, pair.to)
		require.NoError(t, err)
		var oldPaths, newPaths []string
		for _, file := range doc.Files {
			oldPaths = append(oldPaths, file.OldPath)
			newPaths = append(newPaths, file.NewPath)
		}
		t.Logf("Round comparison old = %q, new = %q", oldPaths, newPaths)
		require.Contains(t, oldPaths, pair.old)
		require.Contains(t, newPaths, pair.new)
	}
	in := AnnotationInput{Key: "gone", Snapshot: after.Current, Path: "helper.txt", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Check this line"}
	_, err = store.Publish(after.ID, "agent", []AnnotationInput{in}, true)
	require.Error(t, err)
	t.Logf("Retired new-side path rejected with %v", err)

	// A separate untracked file can reclaim the old name after a staged rename.
	require.NoError(t, os.WriteFile(filepath.Join(repo, "helper.txt"), []byte("replacement\n"), 0600))
	reused, err := openReview(store, repo, "", "", "")
	require.NoError(t, err)
	lines, err := store.FileLines(reused, reused.Current, "helper.txt", "new")
	require.NoError(t, err)
	require.Equal(t, []string{"replacement"}, lines)
}
