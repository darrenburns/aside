package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/gofrs/flock"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

// worktreeFixture makes a project on main with one linked worktree whose
// branch has a commit, an uncommitted edit, and an untracked file.
func worktreeFixture(tt *testing.T) (project, linked string) {
	tt.Helper()
	root, _ := filepath.EvalSymlinks(tt.TempDir())
	project = filepath.Join(root, "project")
	require.NoError(tt, os.Mkdir(project, 0700))
	testGit(tt, project, "init", "-q", "-b", "main")
	testGit(tt, project, "config", "user.name", "Aside tests")
	testGit(tt, project, "config", "user.email", "aside@example.test")
	testGit(tt, project, "config", "commit.gpgsign", "false")
	require.NoError(tt, os.WriteFile(filepath.Join(project, "main.go"), []byte("package main\n\nfunc greeting() string {\n    return \"Hello\"\n}\n"), 0600))
	testGit(tt, project, "add", "main.go")
	testGit(tt, project, "commit", "-qm", "fixture")
	linked = filepath.Join(root, "agent-login")
	testGit(tt, project, "worktree", "add", "-q", "-b", "fix/login", linked)
	require.NoError(tt, os.WriteFile(filepath.Join(linked, "login.go"), []byte("package main\n\nfunc login() {}\n"), 0600))
	testGit(tt, linked, "add", "login.go")
	testGit(tt, linked, "commit", "-qm", "login")
	require.NoError(tt, os.WriteFile(filepath.Join(linked, "main.go"), []byte("package main\n\nfunc greeting() string {\n    return \"Hi\"\n}\n"), 0600))
	require.NoError(tt, os.WriteFile(filepath.Join(linked, "notes.txt"), []byte("todo\n"), 0600))
	return project, linked
}

// commitOnBranch commits a file to branch through a temporary worktree, so the
// branch ends with no checkout.
func commitOnBranch(tt *testing.T, project, branch, path, content string, commitArgs ...string) {
	tt.Helper()
	dir := filepath.Join(tt.TempDir(), "checkout")
	if _, err := runGit(context.Background(), project, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		testGit(tt, project, "worktree", "add", "-q", dir, branch)
	} else {
		testGit(tt, project, "worktree", "add", "-q", "-b", branch, dir)
	}
	require.NoError(tt, os.WriteFile(filepath.Join(dir, path), []byte(content), 0600))
	testGit(tt, dir, "add", path)
	testGit(tt, dir, append([]string{"commit", "-qm", "work on " + branch}, commitArgs...)...)
	testGit(tt, project, "worktree", "remove", "--force", dir)
}

func TestParseWorktreeList(tt *testing.T) {
	list := "worktree /repo\x00HEAD aaa\x00branch refs/heads/main\x00\x00" +
		"worktree /repo-wt\x00HEAD bbb\x00detached\x00\x00" +
		"worktree /gone\x00HEAD ccc\x00branch refs/heads/old\x00prunable gitdir file points to non-existent location\x00\x00"
	got := parseWorktreeList(list)
	require.Equal(tt, []Worktree{
		{Path: "/repo", Head: "aaa", Branch: "main", Main: true},
		{Path: "/repo-wt", Head: "bbb"},
		{Path: "/gone", Head: "ccc", Branch: "old", Prunable: true},
	}, got)
	bare := parseWorktreeList("worktree /repo.git\x00bare\x00\x00worktree /wt\x00HEAD aaa\x00branch refs/heads/x\x00\x00")
	require.Equal(tt, []Worktree{{Path: "/wt", Head: "aaa", Branch: "x"}}, bare)
}

func TestLinkedWorktreeReviewsBranchWorkSinceDefaultBranch(tt *testing.T) {
	project, linked := worktreeFixture(tt)
	store := ReviewStore{Dir: tt.TempDir()}
	require.Equal(tt, "worktree", defaultLiveSource(project))
	require.Equal(tt, "branch:main", defaultLiveSource(linked))

	r, err := openReview(store, linked, "", "", "")
	require.NoError(tt, err)
	require.Equal(tt, "branch:main", r.Source)
	require.Equal(tt, liveReviewID(linked, "branch:main"), r.ID)
	require.Equal(tt, "agent-login · fix/login since main", r.Title)
	diff := r.Snapshots[r.Current].Diff
	require.Contains(tt, diff, "b/login.go", "committed branch work")
	require.Contains(tt, diff, `+    return "Hi"`, "uncommitted edit")
	require.Contains(tt, diff, "b/notes.txt", "untracked file")
	require.Equal(tt, testGit(tt, project, "rev-parse", "main"), r.Snapshots[r.Current].Base)
	require.False(tt, r.Updated.IsZero())

	// Main moving on must not pull its new commits into the branch's review.
	require.NoError(tt, os.WriteFile(filepath.Join(project, "other.go"), []byte("package main\n"), 0600))
	testGit(tt, project, "add", "other.go")
	testGit(tt, project, "commit", "-qm", "main moves")
	r, err = openLiveReview(store, linked, r.Source)
	require.NoError(tt, err)
	require.NotContains(tt, r.Snapshots[r.Current].Diff, "other.go")
}

func TestBranchReviewShowsCommittedWorkWithoutACheckout(tt *testing.T) {
	project, _ := worktreeFixture(tt)
	store := ReviewStore{Dir: tt.TempDir()}
	commitOnBranch(tt, project, "feature/cart", "cart.go", "package main\n\nfunc cart() {}\n")
	forked := testGit(tt, project, "rev-parse", "main")
	moveMain := func(name string) {
		require.NoError(tt, os.WriteFile(filepath.Join(project, name), []byte("package main\n"), 0600))
		testGit(tt, project, "add", name)
		testGit(tt, project, "commit", "-qm", "main moves")
	}
	moveMain("other.go")
	require.NoError(tt, os.WriteFile(filepath.Join(project, "main.go"), []byte("package main\n\nfunc greeting() string {\n    return \"Hey\"\n}\n"), 0600))

	source := refSource("feature/cart", "main")
	require.True(tt, isLiveSource(source))
	r, err := openLiveReview(store, project, source)
	require.NoError(tt, err)
	require.Equal(tt, liveReviewID(project, source), r.ID)
	require.Equal(tt, "project · feature/cart since main", r.Title)
	snapshot := r.Snapshots[r.Current]
	require.Contains(tt, snapshot.Diff, "b/cart.go", "the branch's commit")
	require.NotContains(tt, snapshot.Diff, "other.go", "main's later commits")
	require.NotContains(tt, snapshot.Diff, "Hey", "the main checkout's uncommitted edit")
	require.Equal(tt, forked, snapshot.Base)
	require.Equal(tt, testGit(tt, project, "rev-parse", "feature/cart"), snapshot.Head)

	before := liveFingerprint(project, source)
	require.NotEmpty(tt, before)
	moveMain("more.go")
	require.Equal(tt, before, liveFingerprint(project, source), "main moving on leaves the branch's diff alone")

	commitOnBranch(tt, project, "feature/cart", "cart.go", "package main\n\nfunc cart() int { return 2 }\n")
	require.NotEqual(tt, before, liveFingerprint(project, source))
	r, err = openLiveReview(store, project, source)
	require.NoError(tt, err)
	require.Contains(tt, r.Snapshots[r.Current].Diff, "return 2")
}

func TestWorktreeScannerFindsUnreadActivityAndRemovals(tt *testing.T) {
	project, linked := worktreeFixture(tt)
	store := ReviewStore{Dir: tt.TempDir()}
	scanner := newWorktreeScanner(store, []string{project})
	entries := scanner.scan(liveReviewID(linked, "branch:main"))
	require.Len(tt, entries, 2)
	byPath := map[string]worktreeEntry{}
	for _, e := range entries {
		byPath[e.Path] = e
	}
	require.True(tt, byPath[project].Main)
	require.Equal(tt, "project", byPath[linked].Project)
	require.Equal(tt, "agent-login", byPath[linked].Name())
	require.Equal(tt, "fix/login", byPath[linked].Branch)
	require.Equal(tt, liveReviewID(linked, "branch:main"), byPath[linked].ReviewID)
	require.NotEmpty(tt, byPath[linked].Fingerprint)
	require.Empty(tt, byPath[project].Fingerprint, "discovery leaves the inactive checkout alone")

	// An agent's finding is unread until the user sees that revision.
	r, err := openReview(store, linked, "", "", "")
	require.NoError(tt, err)
	finding := AnnotationInput{Key: "k", Snapshot: r.Current, Path: "login.go", Side: "new", Start: 3, End: 3, Kind: "finding", Body: "Check the password."}
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{finding}, true)
	require.NoError(tt, err)
	entries = scanner.scan(liveReviewID(project, "worktree"))
	require.Equal(tt, linked, entries[0].Path, "unread worktrees sort first")
	require.Equal(tt, 1, entries[0].Unread)
	require.NoError(tt, store.MarkSeen(r.ID, r.Revision))
	require.NoError(tt, store.MarkSeen(r.ID, 1), "markers never move backwards")
	entries = scanner.scan("")
	for _, e := range entries {
		require.Zero(tt, e.Unread)
	}

	testGit(tt, project, "worktree", "remove", "--force", linked)
	entries = scanner.scan("")
	require.Len(tt, entries, 3)
	require.Equal(tt, refSource("fix/login", "main"), entries[1].Source, "its branch outlives the worktree")
	require.Equal(tt, project, entries[1].Path)
	require.Equal(tt, linked, entries[2].Path)
	require.True(tt, entries[2].Removed, "removed worktrees stay listed for the session")
}

func TestWorktreeScannerListsYourBranchesWithoutAWorktree(tt *testing.T) {
	project, _ := worktreeFixture(tt)
	now := time.Now()
	at := func(d time.Duration) string { return "--date=@" + strconv.FormatInt(now.Add(-d).Unix(), 10) }
	commitOnBranch(tt, project, "feature/old", "old.go", "package main\n", at(2*time.Hour), "--author=Aside tests <ASIDE@Example.test>")
	commitOnBranch(tt, project, "feature/new", "new.go", "package main\n", at(time.Hour))
	// Started three hours ago, first committed to just now.
	tt.Setenv("GIT_COMMITTER_DATE", strings.TrimPrefix(at(3*time.Hour), "--date="))
	testGit(tt, project, "branch", "feature/started", "main")
	require.NoError(tt, os.Unsetenv("GIT_COMMITTER_DATE"))
	commitOnBranch(tt, project, "feature/started", "started.go", "package main\n")
	commitOnBranch(tt, project, "teammate/pr", "pr.go", "package main\n", "--author=Teammate <teammate@example.test>")
	commitOnBranch(tt, project, "landed", "landed.go", "package main\n")
	testGit(tt, project, "merge", "-q", "--ff-only", "landed")
	testGit(tt, project, "branch", "empty", "main")

	scanner := newWorktreeScanner(ReviewStore{Dir: tt.TempDir()}, []string{project})
	clock := now
	scanner.now = func() time.Time { return clock }
	entries := scanner.scan("")
	var order []string
	for i, e := range entries {
		if !e.BranchOnly() {
			require.Len(tt, order, 0, "checkouts come before branches")
			continue
		}
		order = append(order, e.Branch)
		require.Equal(tt, project, e.Path, "read through the main checkout")
		require.Equal(tt, e.Branch, e.Name())
		require.Equal(tt, liveReviewID(project, refSource(e.Branch, "main")), e.ReviewID)
		require.Equal(tt, testGit(tt, project, "rev-parse", e.Branch), e.Head)
		require.NotEmpty(tt, e.Fingerprint, "entry %d", i)
	}
	require.Equal(tt, []string{"feature/new", "feature/old", "feature/started"}, order,
		"yours, unmerged, and without a worktree, newest started first")
	require.Equal(tt, now.Add(-time.Hour).Unix(), entries[2].Created.Unix())
	require.Equal(tt, now.Add(-3*time.Hour).Unix(), entries[4].Created.Unix(), "the reflog remembers when it started")

	commitOnBranch(tt, project, "feature/later", "later.go", "package main\n")
	require.Len(tt, scanner.scan(""), 5, "branches are relisted at most every 10 seconds")
	clock = clock.Add(10 * time.Second)
	require.Len(tt, scanner.scan(""), 5, "background discovery reuses the branch list")
	scanner.requested = clock
	require.Len(tt, scanner.scan(""), 6)

	testGit(tt, project, "worktree", "add", "-q", filepath.Join(tt.TempDir(), "later"), "feature/later")
	entries = scanner.scan("")
	require.Len(tt, entries, 6, "a worktree for the branch replaces its row")
	for _, e := range entries {
		require.False(tt, e.Removed)
		require.NotEqual(tt, "feature/later", e.Name())
	}
}

func TestSortWorktrees(tt *testing.T) {
	now := time.Now()
	entries := []worktreeEntry{
		{Worktree: Worktree{Path: "/old"}, ReviewID: "old", Activity: now.Add(-time.Hour)},
		{Worktree: Worktree{Path: "/gone"}, ReviewID: "gone", Activity: now, Removed: true},
		{Worktree: Worktree{Path: "/here"}, ReviewID: "here", Activity: now, Unread: 2},
		{Worktree: Worktree{Path: "/new"}, ReviewID: "new", Activity: now},
		{Worktree: Worktree{Path: "/unread"}, ReviewID: "unread", Activity: now.Add(-2 * time.Hour), Waiting: now.Add(-2 * time.Hour), Unread: 1},
		// Busy editing files, but its message is older than /unread's.
		{Worktree: Worktree{Path: "/busy"}, ReviewID: "busy", Activity: now, Waiting: now.Add(-3 * time.Hour), Unread: 4},
		{Worktree: Worktree{Path: "/repo", Branch: "started"}, Source: "ref:started:main", ReviewID: "started", Activity: now, Created: now.Add(-2 * time.Hour)},
		{Worktree: Worktree{Path: "/repo", Branch: "fresh"}, Source: "ref:fresh:main", ReviewID: "fresh", Created: now.Add(-time.Minute)},
		{Worktree: Worktree{Path: "/repo", Branch: "replied"}, Source: "ref:replied:main", ReviewID: "replied", Created: now.Add(-3 * time.Hour), Waiting: now.Add(-time.Minute), Unread: 1},
	}
	sortWorktrees(entries, "here")
	var order []string
	for _, e := range entries {
		order = append(order, e.ReviewID)
	}
	require.Equal(tt, []string{"replied", "unread", "busy", "new", "old", "here", "fresh", "started", "gone"}, order)
}

func TestOpenNewestUnreadStartsWhereAnAgentIsWaiting(tt *testing.T) {
	project, linked := worktreeFixture(tt)
	store := ReviewStore{Dir: tt.TempDir()}
	r, _, _ := openNewestUnread(store)
	require.Nil(tt, r, "nothing is waiting")

	publish := func(repo string) *Review {
		r, err := openReview(store, repo, "", "", "")
		require.NoError(tt, err)
		path := "login.go"
		if repo == project {
			require.NoError(tt, os.WriteFile(filepath.Join(project, "main.go"), []byte("package main\n\nfunc greeting() string {\n    return \"Hey\"\n}\n"), 0600))
			r, err = openReview(store, repo, "", "", "")
			require.NoError(tt, err)
			path = "main.go"
		}
		finding := AnnotationInput{Key: "k", Snapshot: r.Current, Path: path, Side: "new", Start: 3, End: 3, Kind: "finding", Body: "Look here."}
		r, err = store.Publish(r.ID, "agent", []AnnotationInput{finding}, true)
		require.NoError(tt, err)
		require.Equal(tt, r.Updated, r.Threads[0].Updated, "threads record when they changed")
		return r
	}
	agentLogin := publish(linked)
	r, _, status := openNewestUnread(store)
	require.NotNil(tt, r)
	require.Equal(tt, agentLogin.ID, r.ID)
	require.Equal(tt, "Opened agent-login: 1 new", status)

	main := publish(project)
	r, _, _ = openNewestUnread(store)
	require.Equal(tt, main.ID, r.ID, "the newest message wins")

	require.NoError(tt, store.MarkSeen(main.ID, r.Revision))
	r, _, _ = openNewestUnread(store)
	require.Equal(tt, agentLogin.ID, r.ID, "seen worktrees drop out")

	require.NoError(tt, store.MarkSeen(agentLogin.ID, r.Revision))
	r, _, _ = openNewestUnread(store)
	require.Nil(tt, r)
}

func TestAsideSwitchKeepsEachWorkspaceState(tt *testing.T) {
	a := appFixture(tt)
	other, err := a.store.Open("/fixture-wt", "Other worktree", "branch:main", ReviewSnapshot{Diff: reviewFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	here := worktreeEntry{Worktree: Worktree{Path: "/fixture", Main: true}, Project: "fixture", ReviewID: a.review.ID, Source: "worktree"}
	there := worktreeEntry{Worktree: Worktree{Path: "/fixture-wt", Branch: "fix/login"}, Project: "fixture", ReviewID: other.ID, Source: "branch:main", Removed: true}
	a.setWorktrees([]worktreeEntry{there, here})

	selectNewLine(a)
	a.beginComment()
	a.editor.SetText("half-written thought")
	require.Contains(tt, keyNames(a.Keybinds()), "ctrl+t", "switching stays available while composing")

	a.switchWorktree(there)
	require.Equal(tt, other.ID, a.review.ID)
	require.False(tt, a.editing.Peek())
	require.Empty(tt, a.active, "freshly switched worktree without unread comments opens on its review overview")
	require.True(tt, a.showingOverview())
	a.selectFile("main.go")
	require.Equal(tt, "main.go", a.active)

	a.switchWorktree(here)
	require.True(tt, a.editing.Peek(), "the draft is still open on return")
	require.Equal(tt, "half-written thought", a.editor.GetText())

	a.switchWorktree(there)
	require.Equal(tt, "main.go", a.active, "returning to a visited worktree restores its active file")
}

func TestSwitchingOpensTheNewestUnreadComment(tt *testing.T) {
	a := appFixture(tt)
	diff := "diff --git a/a.go b/a.go\nindex 0000000..1111111 100644\n--- a/a.go\n+++ b/a.go\n@@ -1,1 +1,2 @@\n package a\n+// first\n" + reviewFixture
	other, err := a.store.Open("/fixture-wt", "Other worktree", "branch:main", ReviewSnapshot{Diff: diff, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	publish := func(key, path string, line int) {
		other, err = a.store.Publish(other.ID, "agent", []AnnotationInput{{Key: key, Snapshot: other.Current, Path: path, Side: "new", Start: line, End: line, Kind: "finding", Body: key}}, true)
		require.NoError(tt, err)
	}
	publish("older", "a.go", 2)
	publish("newer", "main.go", 5)
	here := worktreeEntry{Worktree: Worktree{Path: "/fixture", Main: true}, Project: "fixture", ReviewID: a.review.ID, Source: "worktree"}
	there := worktreeEntry{Worktree: Worktree{Path: "/fixture-wt", Branch: "fix/login"}, Project: "fixture", ReviewID: other.ID, Source: "branch:main", Removed: true}
	a.setWorktrees([]worktreeEntry{there, here})

	a.switchWorktree(there)
	require.Equal(tt, "main.go", a.active, "not the first file, but the newest comment's")
	require.Equal(tt, digest("agent\x00newer"), a.activeThread)

	// With nothing new, returning keeps your place.
	a.selectFile("a.go")
	a.switchWorktree(here)
	a.switchWorktree(there)
	require.Equal(tt, "a.go", a.active)

	a.switchWorktree(here)
	publish("newest", "main.go", 4)
	a.switchWorktree(there)
	require.Equal(tt, "main.go", a.active)
	require.Equal(tt, digest("agent\x00newest"), a.activeThread)
}

func TestAsideUnreadElsewhereIgnoresCurrentWorktree(tt *testing.T) {
	a := appFixture(tt)
	a.setWorktrees([]worktreeEntry{
		{Worktree: Worktree{Path: "/a"}, ReviewID: "a", Unread: 2},
		{Worktree: Worktree{Path: "/b"}, ReviewID: "b", Unread: 1},
		{Worktree: Worktree{Path: "/fixture", Main: true}, ReviewID: a.review.ID, Unread: 4},
	})
	threads, worktrees := a.unreadElsewhere()
	require.Equal(tt, 3, threads)
	require.Equal(tt, 2, worktrees)
}

func TestMCPScopeResolvesWorktrees(tt *testing.T) {
	project, linked := worktreeFixture(tt)
	unrelated := fixtureRepo(tt)
	store := ReviewStore{Dir: tt.TempDir()}

	bound := mcpScope{repo: project, bound: true}
	got, err := bound.resolve(linked)
	require.NoError(tt, err)
	require.Equal(tt, linked, got)
	_, err = bound.resolve(unrelated)
	require.ErrorContains(tt, err, "outside the repository")
	_, err = bound.resolve("relative/path")
	require.Error(tt, err)

	global := mcpScope{}
	_, err = global.resolve("")
	require.ErrorContains(tt, err, "pass repo")
	got, err = global.resolve(unrelated)
	require.NoError(tt, err)
	require.Equal(tt, unrelated, got)

	// One global server opens the same review the UI shows for a worktree,
	// and refuses a review from another checkout.
	ctx := context.Background()
	s, c := mcp.NewInMemoryTransports()
	ss, err := newMCPServer(store, global).Connect(ctx, s, nil)
	require.NoError(tt, err)
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "1"}, nil).Connect(ctx, c, nil)
	require.NoError(tt, err)
	defer cs.Close()
	result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "aside_open", Arguments: ReviewRequest{Repo: linked}})
	require.NoError(tt, err)
	require.False(tt, result.IsError, "%v", result.Content)
	require.Contains(tt, result.Content[0].(*mcp.TextContent).Text, liveReviewID(linked, "branch:main"))
	result, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "aside_read", Arguments: ReviewRequest{Repo: unrelated, ID: liveReviewID(linked, "branch:main")}})
	require.NoError(tt, err)
	require.True(tt, result.IsError)
}

func TestSnapshotAsideWorktreeSwitcher(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := appFixture(tt)
	now := time.Now()
	a.meta = worktreeEntry{Worktree: Worktree{Path: "/fixture/agent-login", Branch: "fix/login"}, Project: "aside", ReviewID: a.review.ID, Source: "branch:main"}
	a.review.Source = "branch:main"
	a.setWorktrees([]worktreeEntry{
		{Worktree: Worktree{Path: "/w/theme-contrast", Branch: "theme-contrast"}, Project: "aside", ReviewID: "b", Unread: 3, Activity: now.Add(-2 * time.Minute)},
		{Worktree: Worktree{Path: "/w/tab-badges", Branch: "tab-badges"}, Project: "terma", ReviewID: "c", Unread: 1, Activity: now.Add(-5 * time.Minute)},
		{Worktree: Worktree{Path: "/w/perf-pass", Branch: "perf/pass"}, Project: "dv", ReviewID: "d", Activity: now.Add(-3 * time.Hour)},
		{Worktree: Worktree{Path: "/code/aside", Branch: "main", Main: true}, Project: "aside", ReviewID: "e", Activity: now.Add(-26 * time.Hour)},
		{Worktree: Worktree{Path: "/fixture/agent-login", Branch: "fix/login"}, Project: "aside", ReviewID: a.review.ID, Activity: now.Add(-30 * time.Second)},
		{Worktree: Worktree{Path: "/code/aside", Branch: "scroll-jank"}, Project: "aside", Source: "ref:scroll-jank:main", ReviewID: "g", Created: now.Add(-5 * time.Hour), Activity: now.Add(-time.Minute)},
		{Worktree: Worktree{Path: "/code/terma", Branch: "spike/inline-images"}, Project: "terma", Source: "ref:spike/inline-images:main", ReviewID: "h", Created: now.Add(-74 * time.Hour)},
		{Worktree: Worktree{Path: "/w/old-spike", Branch: "old-spike"}, Project: "aside", ReviewID: "f", Removed: true, Activity: now.Add(-50 * time.Hour)},
	})
	a.openSwitcher()
	t.AssertSnapshot(tt, a, 110, 26, "Ctrl+R lists unread worktrees first across projects, then your branches without a worktree by when you started them; the header shows where you are and activity elsewhere")
}

func TestHeaderNamesABranchWithoutAWorktree(tt *testing.T) {
	a := appFixture(tt)
	source := refSource("spike/inline-images", "main")
	a.review.Source = source
	a.setWorktrees([]worktreeEntry{{Worktree: Worktree{Path: "/code/terma", Branch: "spike/inline-images"}, Project: "terma", Source: source, ReviewID: a.review.ID}})
	header := strings.Split(t.RenderToPlainString(a, 120, 20), "\n")[0]
	require.Contains(tt, header, "terma ▸ spike/inline-images → main")
	require.Equal(tt, 1, strings.Count(header, "spike/inline-images"), "the branch is the row's name")
}

func keyNames(keybinds []t.Keybind) []string {
	var keys []string
	for _, k := range keybinds {
		keys = append(keys, k.Key)
	}
	return keys
}

func TestWorktreeActivityNoticesEditsToAlreadyModifiedFiles(tt *testing.T) {
	_, linked := worktreeFixture(tt)
	before, _, err := worktreeActivity(linked)
	require.NoError(tt, err)
	// main.go is already modified, so git status output stays identical;
	// only its size and modification time reveal the agent's next edit.
	path := filepath.Join(linked, "main.go")
	require.NoError(tt, os.WriteFile(path, []byte("package main\n\nfunc greeting() string {\n    return \"Hi there\"\n}\n"), 0600))
	require.NoError(tt, os.Chtimes(path, time.Now().Add(time.Minute), time.Now().Add(time.Minute)))
	after, latest, err := worktreeActivity(linked)
	require.NoError(tt, err)
	require.NotEqual(tt, before, after)
	require.WithinDuration(tt, time.Now().Add(time.Minute), latest, 2*time.Second)
}

func TestSnapshotAsideWorktreeHeaderAlerts(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := appFixture(tt)
	a.meta = worktreeEntry{Worktree: Worktree{Path: "/fixture/cart-discounts", Branch: "agent/cart-discounts"}, Project: "shop", ReviewID: a.review.ID, Source: "branch:main"}
	a.review.Source = "branch:main"
	a.captured = "before"
	a.setWorktrees([]worktreeEntry{
		{Worktree: Worktree{Path: "/fixture/cart-discounts", Branch: "agent/cart-discounts"}, Project: "shop", ReviewID: a.review.ID, Fingerprint: "after"},
		{Worktree: Worktree{Path: "/w/checkout", Branch: "checkout"}, Project: "shop", ReviewID: "b", Unread: 2},
		{Worktree: Worktree{Path: "/w/tab-badges", Branch: "tab-badges"}, Project: "terma", ReviewID: "c", Unread: 1},
	})
	wide := t.RenderToPlainString(a, 120, 20)
	lines := strings.Split(wide, "\n")
	// Location on the left, unread alert docked flush-right; no theme, layout, or stale alert in header.
	require.Contains(tt, lines[0], "shop ▸ cart-discounts  agent/cart-discounts → main")
	require.Contains(tt, lines[0], "● 3 new")
	require.True(tt, strings.HasSuffix(lines[0], " ● 3 new "), "unread badge should dock flush-right on header: %q", lines[0])
	require.NotContains(tt, lines[0], "Out of date")
	require.NotContains(tt, lines[0], "Obsidian")
	require.NotContains(tt, lines[0], "Unified")
	// Refresh CTA and permanent Commands button dock flush-right in the footer.
	require.Contains(tt, lines[len(lines)-1], "^r Refresh")
	require.Contains(tt, lines[len(lines)-1], "^t switch")
	require.True(tt, strings.HasSuffix(lines[len(lines)-1], "^p Commands "), "Commands pill should dock flush-right on footer: %q", lines[len(lines)-1])
	// Narrow footers drop left hints before right-docked CTAs.
	narrow := strings.Split(t.RenderToPlainString(a, 70, 20), "\n")
	require.Contains(tt, narrow[len(narrow)-1], "^r Refresh")
	require.Contains(tt, narrow[len(narrow)-1], "^p Commands")
	t.AssertSnapshot(tt, a, 120, 20, "Header names the worktree, branch and base with unread alert flush-right; footer holds contextual keys, ^r Refresh CTA, and flush-right ^p Commands")
}

func TestStandbyRepoLessStartupOpensSwitcherAndHandlesFirstRun(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	store := ReviewStore{Dir: tt.TempDir()}

	// 1. First run with nothing saved: stays on standby empty state instead of opening an empty modal.
	emptyApp := NewAside(store, standbyReview(), AsideInitialState{})
	emptyApp.openSwitcherOnReady = true
	require.True(tt, emptyApp.standby())
	loadingScreen := t.RenderToPlainString(emptyApp, 100, 20)
	require.Contains(tt, loadingScreen, "Loading reviews")

	emptyApp.setWorktrees(nil)
	require.False(tt, emptyApp.switcher.Visible.Peek())
	emptyScreen := t.RenderToPlainString(emptyApp, 100, 20)
	require.Contains(tt, emptyScreen, "Not in a git repository")
	require.Contains(tt, emptyScreen, "No saved reviews or known repositories yet.")
	require.Contains(tt, emptyScreen, "aside --pr")
	require.Contains(tt, emptyScreen, "^p Commands")

	// Pressing Ctrl+R with nothing saved explains how to populate the store.
	emptyApp.openSwitcher()
	require.Contains(tt, emptyApp.status.Peek(), "No saved reviews or known repos yet")

	// 2. With a saved PR and a known repo in the store (no current repo / seeds == nil):
	// worktreeScanner discovers both the PR and the repo's sibling worktrees.
	project, linked := worktreeFixture(tt)
	_, err := openLiveReview(store, project, "worktree")
	require.NoError(tt, err)
	pr := seedTestPRReview(tt, store, "", 42, "OPEN")

	entries := newWorktreeScanner(store, nil).scan("")
	var hasPR, hasMain, hasLinked bool
	for _, e := range entries {
		if e.ReviewID == pr.ID && e.IsPR() {
			hasPR = true
		}
		if e.Path == project && e.Main {
			hasMain = true
		}
		if e.Path == linked && !e.Main {
			hasLinked = true
		}
	}
	require.True(tt, hasPR, "scanner with no seeds should discover saved PR reviews")
	require.True(tt, hasMain, "scanner with no seeds should discover known repo main checkout")
	require.True(tt, hasLinked, "scanner with no seeds should expand known repo to sibling worktrees")

	// Standby app with openSwitcherOnReady opens the Reviews switcher on first scan.
	app := NewAside(store, standbyReview(), AsideInitialState{})
	app.openSwitcherOnReady = true
	app.setWorktrees(entries)
	require.True(tt, app.switcher.Visible.Peek(), "repo-less launch should open Reviews switcher when entries exist")
	switcherScreen := t.RenderToPlainString(app, 110, 24)
	require.Contains(tt, switcherScreen, "Reviews")
	require.Contains(tt, switcherScreen, "#42")

	// Selecting the PR from the switcher leaves standby and shows the diff.
	var prEntry worktreeEntry
	for _, e := range entries {
		if e.ReviewID == pr.ID {
			prEntry = e
			break
		}
	}
	app.switcher.Close()
	app.switchWorktree(prEntry)
	require.False(tt, app.standby())
	require.Equal(tt, pr.ID, app.review.ID)
	diffScreen := t.RenderToPlainString(app, 110, 24)
	require.Contains(tt, diffScreen, "#42")
	require.NotContains(tt, diffScreen, "No review open")

	// 3. Incoming `aside show` control request while in standby closes the switcher and opens the PR.
	standby2 := NewAside(store, standbyReview(), AsideInitialState{})
	standby2.openSwitcherOnReady = true
	standby2.setWorktrees(entries)
	require.True(tt, standby2.switcher.Visible.Peek())
	resp := standby2.handleControlRequest(controlRequest{Op: "show", ReviewID: pr.ID})
	require.True(tt, resp.OK)
	require.Equal(tt, "switched", resp.Action)
	require.False(tt, standby2.switcher.Visible.Peek())
	require.False(tt, standby2.standby())
	require.Equal(tt, pr.ID, standby2.review.ID)
}

func TestExplicitRepoOutsideGitStillErrors(tt *testing.T) {
	notRepo := tt.TempDir()
	tt.Setenv("ASIDE_DATA_DIR", tt.TempDir())
	var out, errOut strings.Builder
	err := run([]string{"--repo", notRepo, "--no-config"}, strings.NewReader(""), &out, &errOut)
	require.Error(tt, err)
	require.Contains(tt, err.Error(), "not a git repository")
}

func TestWorktreeActivityNoticesEditsInsideUntrackedDirs(tt *testing.T) {
	_, linked := worktreeFixture(tt)
	nested := filepath.Join(linked, "newdir", "note.txt")
	require.NoError(tt, os.MkdirAll(filepath.Dir(nested), 0700))
	require.NoError(tt, os.WriteFile(nested, []byte("v1\n"), 0600))

	before, _, err := worktreeActivity(linked)
	require.NoError(tt, err)

	require.NoError(tt, os.WriteFile(nested, []byte("v2 updated\n"), 0600))
	require.NoError(tt, os.Chtimes(nested, time.Now().Add(time.Minute), time.Now().Add(time.Minute)))
	after, latest, err := worktreeActivity(linked)
	require.NoError(tt, err)
	require.NotEqual(tt, before, after)
	require.WithinDuration(tt, time.Now().Add(time.Minute), latest, 2*time.Second)

	// Capture and polling must agree on the fingerprint for the same checkout state.
	_, captureFP, err := captureWorkingTreeWithFingerprint(linked)
	require.NoError(tt, err)
	require.Equal(tt, after, captureFP)
}

func recordGitStatus(tt *testing.T) func() []string {
	tt.Helper()
	if runtime.GOOS == "windows" {
		tt.Skip("POSIX git shim")
	}
	realGit, err := exec.LookPath("git")
	require.NoError(tt, err)
	dir := tt.TempDir()
	log := filepath.Join(dir, "calls")
	require.NoError(tt, os.WriteFile(log, nil, 0600))
	shim := fmt.Sprintf(`#!/bin/sh
if [ "$1" = status ]; then
  pwd -P >> %q
  if [ "$ASIDE_TEST_FAIL_STATUS" = 1 ]; then exit 1; fi
fi
exec %q "$@"
`, log, realGit)
	require.NoError(tt, os.WriteFile(filepath.Join(dir, "git"), []byte(shim), 0700))
	tt.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() []string {
		data, err := os.ReadFile(log)
		require.NoError(tt, err)
		if len(data) == 0 {
			return nil
		}
		return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	}
}

func TestPRDiscoverySkipsGitStatus(tt *testing.T) {
	project := fixtureRepo(tt)
	store := ReviewStore{Dir: tt.TempDir()}
	pr := seedTestPRReview(tt, store, project, 42, "OPEN")
	calls := recordGitStatus(tt)
	scanner := newWorktreeScanner(store, []string{project})
	now := time.Now()
	scanner.now = func() time.Time { return now }
	for range 3 {
		entries := scanner.scan(pr.ID)
		require.Len(tt, entries, 2, "the PR and its local checkout remain discoverable")
		now = now.Add(32 * time.Second)
	}
	require.Empty(tt, calls(), "a PR pane must not run git status in the background")
}

func TestLiveStatusOnlyChecksActiveCheckoutAndSharesResult(tt *testing.T) {
	project, linked := worktreeFixture(tt)
	store := ReviewStore{Dir: tt.TempDir()}
	r, captured, err := openLiveReviewWithFingerprint(store, linked, "branch:main")
	require.NoError(tt, err)
	calls := recordGitStatus(tt)
	now := r.LastCapture
	one := newWorktreeScanner(store, []string{project})
	two := newWorktreeScanner(store, []string{linked})
	one.now = func() time.Time { return now }
	two.now = one.now
	check := func(scanner *worktreeScanner) string {
		tt.Helper()
		for _, e := range scanner.scan(r.ID) {
			if e.ReviewID == r.ID {
				return e.Fingerprint
			}
		}
		tt.Fatal("active checkout missing")
		return ""
	}
	check(one)
	now = now.Add(29 * time.Second)
	check(two)
	require.Empty(tt, calls(), "the initial capture already ran status")

	now = now.Add(time.Second)
	require.Equal(tt, captured, check(one))
	require.Equal(tt, captured, check(two))
	require.Equal(tt, []string{linked}, calls(), "two panes should share one status result")

	require.NoError(tt, os.WriteFile(filepath.Join(linked, "new.txt"), []byte("new"), 0600))
	now = now.Add(31 * time.Second)
	changed := check(two)
	require.NotEmpty(tt, changed)
	require.NotEqual(tt, captured, changed)
	require.Equal(tt, changed, check(one))
	require.Equal(tt, []string{linked, linked}, calls())

	now = now.Add(2 * time.Minute)
	one.scan("")
	two.scan(liveReviewID(project, refSource("other", "main")))
	require.Len(tt, calls(), 2, "standby and ref reviews do not check the working tree")
}

func TestGitStatusBackoffStartsAtCompletion(tt *testing.T) {
	start := time.Now()
	poll := polledWorktree{Started: start, Finished: start.Add(3 * time.Second)}
	require.False(tt, poll.due(start.Add(time.Minute), defaultGitStatusInterval))
	require.True(tt, poll.due(poll.Finished.Add(time.Minute), defaultGitStatusInterval))
	require.False(tt, poll.due(start.Add(time.Hour), 0))
	require.False(tt, poll.due(start.Add(time.Minute), 2*time.Minute))
}

func TestDisabledStatusStillCapturesAndRefreshes(tt *testing.T) {
	repo := fixtureRepo(tt)
	store := ReviewStore{Dir: tt.TempDir()}
	calls := recordGitStatus(tt)
	review, err := openLiveReview(store, repo, "worktree")
	require.NoError(tt, err)
	scanner := newWorktreeScanner(store, []string{repo})
	scanner.statusInterval = 0
	scanner.now = func() time.Time { return review.LastCapture.Add(time.Hour) }
	require.NotEmpty(tt, scanner.scan(review.ID))
	require.Equal(tt, []string{repo}, calls())
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "notes.txt"), []byte("new file"), 0600))
	refreshed, err := openLiveReview(store, repo, "worktree")
	require.NoError(tt, err)
	require.Contains(tt, refreshed.Snapshots[refreshed.Current].Diff, "new file")
	require.Equal(tt, []string{repo, repo}, calls())
}

func TestWorktreeScannerBacksOffAfterActivityFailure(tt *testing.T) {
	project := fixtureRepo(tt)
	calls := recordGitStatus(tt)
	store := ReviewStore{Dir: tt.TempDir()}
	clock := time.Now()
	scanner := newWorktreeScanner(store, []string{project})
	scanner.now = func() time.Time { return clock }
	current := liveReviewID(project, "worktree")

	good := scanner.scan(current)[0].Fingerprint
	require.NotEmpty(tt, good)
	tt.Setenv("ASIDE_TEST_FAIL_STATUS", "1")
	clock = clock.Add(35 * time.Second)
	require.Equal(tt, good, scanner.scan(current)[0].Fingerprint, "keep the last good observation")
	require.Len(tt, calls(), 2)

	// A second pane should share the failure delay and the last good result.
	other := newWorktreeScanner(store, []string{project})
	other.now = scanner.now
	clock = clock.Add(35 * time.Second)
	require.Equal(tt, good, other.scan(current)[0].Fingerprint)
	require.Len(tt, calls(), 2)

	tt.Setenv("ASIDE_TEST_FAIL_STATUS", "")
	clock = clock.Add(30 * time.Second)
	other.scan(current)
	require.Len(tt, calls(), 3, "retry once after the minute has elapsed")
}

func TestStatusPollSkipsBusyCheckoutAndRecoversFromBadCache(tt *testing.T) {
	repo := fixtureRepo(tt)
	calls := recordGitStatus(tt)
	store := ReviewStore{Dir: tt.TempDir()}
	scanner := newWorktreeScanner(store, []string{repo})
	id := liveReviewID(repo, "worktree")
	path := filepath.Join(store.Dir, "ui", "status", id+".json")
	require.NoError(tt, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(tt, os.WriteFile(path, []byte("{"), 0600))
	lock := flock.New(path + ".lock")
	require.NoError(tt, lock.Lock())
	entries := scanner.scan(id)
	require.NoError(tt, lock.Unlock())
	require.NotEmpty(tt, entries)
	require.Empty(tt, calls(), "another pane is already checking this checkout")
	require.NotEmpty(tt, scanner.scan(id)[0].Fingerprint)
	require.Equal(tt, []string{repo}, calls())
}

func TestCachedPRRefRefreshesOnDemand(tt *testing.T) {
	repo := fixtureRepo(tt)
	store := ReviewStore{Dir: tt.TempDir()}
	pr := seedTestPRReview(tt, store, repo, 42, "OPEN")
	scanner := newWorktreeScanner(store, []string{repo})
	clock := time.Now()
	scanner.now = func() time.Time { return clock }
	head := func() string {
		for _, e := range scanner.scan("") {
			if e.ReviewID == pr.ID {
				return e.Fingerprint
			}
		}
		tt.Fatal("missing PR")
		return ""
	}
	old := head()
	sha := testGit(tt, repo, "rev-parse", "HEAD")
	testGit(tt, repo, "update-ref", "refs/remotes/origin/feat/pr", sha)
	clock = clock.Add(15 * time.Second)
	require.Equal(tt, old, head(), "a missing remote branch is cached too")
	scanner.requested = clock
	require.Equal(tt, sha, head(), "opening Reviews checks older refs")
	testGit(tt, repo, "update-ref", "-d", "refs/remotes/origin/feat/pr")
	clock = clock.Add(time.Minute)
	require.Equal(tt, old, head(), "the background refresh expires old results")
}
