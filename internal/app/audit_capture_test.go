package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func commitRepo(t *testing.T, name, body string) string {
	repo := fixtureRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(repo, name), []byte(body), 0600))
	testGit(t, repo, "add", ".")
	testGit(t, repo, "commit", "-qm", "b")
	return repo
}
func openUI(t *testing.T, repo string) *Aside {
	store := ReviewStore{Dir: t.TempDir()}
	r, err := openReview(store, repo, "", "", "")
	require.NoError(t, err)
	return newAside(store, store.preparePane(r), AsideInitialState{}, false)
}

func TestAuditTypeChangeKeepsRemoved(t *testing.T) {
	repo := commitRepo(t, "f.txt", "one\ntwo\n")
	p := filepath.Join(repo, "f.txt")
	os.Remove(p)
	require.NoError(t, os.Symlink("elsewhere", p))
	a := openUI(t, repo)
	f := a.files["f.txt"]
	require.Equal(t, 2, f.Deletions, "removed lines are hidden")
	require.Equal(t, 1, f.Additions)
}

func TestAuditUntrackAfterRmCached(t *testing.T) {
	repo := commitRepo(t, "f.txt", "one\ntwo\n")
	testGit(t, repo, "rm", "-q", "--cached", "f.txt")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "f.txt"), []byte("one\nTWO\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(repo, "a.txt"), []byte("q\n"), 0600))
	a := openUI(t, repo)
	f := a.files["f.txt"]
	for _, c := range a.review.Snapshots[a.review.Current].Contents {
		require.Empty(t, c.Missing)
	}
	require.NotZero(t, f.Deletions, "removed lines are hidden")
}

func TestAuditUntrackedSymlinkListed(t *testing.T) {
	repo := commitRepo(t, "f.txt", "one\n")
	require.NoError(t, os.Symlink("f.txt", filepath.Join(repo, "link")))
	a := openUI(t, repo)
	require.Contains(t, a.files, "link")
}

func TestAuditSubmoduleLog(t *testing.T) {
	repo := commitRepo(t, "f.txt", "one\n")
	sub := filepath.Join(repo, "sub")
	os.Mkdir(sub, 0700)
	testGit(t, sub, "init", "-q")
	testGit(t, sub, "-c", "user.name=a", "-c", "user.email=a", "commit", "-qm", "1", "--allow-empty")
	testGit(t, repo, "add", "sub")
	testGit(t, repo, "commit", "-qm", "sub")
	testGit(t, sub, "-c", "user.name=a", "-c", "user.email=a", "commit", "-qm", "2", "--allow-empty")
	testGit(t, repo, "config", "diff.submodule", "log")
	a := openUI(t, repo)
	require.Contains(t, a.files, "sub")
}

func TestAuditSeparateGitDirEntry(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "wt")
	os.Mkdir(repo, 0700)
	testGit(t, repo, "init", "-q", "--separate-git-dir", filepath.Join(t.TempDir(), "gd"), ".")
	root, _ := repoRoot(repo)
	os.WriteFile(filepath.Join(repo, "x"), []byte("1\n"), 0600)
	store := ReviewStore{Dir: t.TempDir()}
	r, err := openReview(store, root, "", "", "")
	require.NoError(t, err)
	var ids []string
	for _, e := range newWorktreeScanner(store, []string{root}).scan(r.ID) {
		ids = append(ids, e.ReviewID)
		t.Log(e.Path)
		_, err := openLiveReview(store, e.Path, e.Source)
		t.Log(err)
	}
	require.Contains(t, ids, r.ID)
}

func TestAuditMCPRepolessPR(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	r, err := store.OpenPR("", "T", PRMeta{URL: "https://github.com/o/r/pull/1", Owner: "o", Repo: "r", Number: 1}, ReviewSnapshot{Base: "a", Head: "b", Diff: "diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1,2 @@\n a\n+b\n"})
	require.NoError(t, err)
	ctx := context.Background()
	srv := newMCPServer(store, mcpScope{})
	c, s := mcp.NewInMemoryTransports()
	go srv.Run(ctx, s)
	cl, err := mcp.NewClient(&mcp.Implementation{Name: "t"}, nil).Connect(ctx, c, nil)
	require.NoError(t, err)
	res, err := cl.CallTool(ctx, &mcp.CallToolParams{Name: "aside_read", Arguments: map[string]any{"id": r.ID}})
	require.NoError(t, err)
	b, _ := json.Marshal(res.Content)
	require.False(t, res.IsError, string(b))
}

func TestAuditAgentStatusCannotUndoUserResolve(t *testing.T) {
	repo := fixtureRepo(t)
	store := ReviewStore{Dir: t.TempDir()}
	r, err := openReview(store, repo, "", "", "")
	require.NoError(t, err)
	doc, _ := store.snapshotDocument(r.Snapshots[r.Current])
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{{Key: "k", Snapshot: r.Current, Path: doc.Files[0].DisplayPath, Side: "file", Kind: "finding", Body: "x"}}, true)
	require.NoError(t, err)
	id := r.Threads[0].ID
	_, err = store.SetStatus(r.ID, id, "resolved", localUser)
	require.NoError(t, err)
	_, err = reviewOperation(store, repo, "status", ReviewRequest{ID: r.ID, Thread: id, Status: "addressed"})
	got, _ := store.Read(r.ID)
	require.Equal(t, "resolved", got.Threads[0].Status, "err=%v", err)
}

func TestAuditListSurvivesOneBadFile(t *testing.T) {
	repo := fixtureRepo(t)
	store := ReviewStore{Dir: t.TempDir()}
	_, err := openReview(store, repo, "", "", "")
	require.NoError(t, err)
	for _, n := range []string{"0123456789abcdef01234567.json", " notes.json"} {
		t.Run(n, func(t *testing.T) {
			p := filepath.Join(store.Dir, n)
			os.WriteFile(p, []byte("{"), 0600)
			defer os.Remove(p)
			l, err := store.List(repo)
			require.NoError(t, err)
			require.Len(t, l, 1)
		})
	}
}

func TestAuditSaveConfigKeepsSymlink(t *testing.T) {
	d := t.TempDir()
	real := filepath.Join(d, "dot.yaml")
	link := filepath.Join(d, "config.yaml")
	os.WriteFile(real, []byte("# mine\nwrap: true\n"), 0600)
	os.Symlink(real, link)
	w := false
	require.NoError(t, saveStartupConfig(link, startupConfig{Wrap: &w}))
	i, _ := os.Lstat(link)
	require.NotZero(t, i.Mode()&os.ModeSymlink)
}

func TestAuditParserKeepsEsc(t *testing.T) {
	raw := "diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1,2 @@\n a\n+printf '\x1b]0;x'\ndiff --git a/b b/b\n--- a/b\n+++ b/b\n@@ -1 +1,2 @@\n x\n+y\n"
	d, err := parseUnifiedDiff(raw)
	require.NoError(t, err)
	require.Len(t, d.Files, 2)
}
