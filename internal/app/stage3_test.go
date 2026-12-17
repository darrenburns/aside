package app

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	terma "github.com/darrenburns/terma"
)

func TestBatchedRepliesReopensStayHiddenUntilSubmit(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	pr := seedTestPRReview(t, store, "", 42, "OPEN")

	// Seed two submitted threads: one open (for draft reply), one resolved (for draft reopen).
	r, err := store.Publish(pr.ID, "agent", []AnnotationInput{
		{Key: "open-1", Snapshot: pr.Current, Path: "a.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Check line 2."},
		{Key: "res-1", Snapshot: pr.Current, Path: "a.go", Side: "new", Start: 1, End: 1, Kind: "finding", Body: "Resolved item."},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	r, err = store.SetStatus(r.ID, r.Threads[1].ID, "resolved", localUser)
	if err != nil {
		t.Fatal(err)
	}
	baseRev := r.Revision

	a := NewAside(store, r, DefaultAsideInitialState())
	var clipboard string
	a.copyFeedback = func(s string) error { clipboard = s; return nil }

	// 1. Queue a reply on thread 0 (draft).
	a.activeThread = r.Threads[0].ID
	a.beginReply()
	a.editor.SetText("Please use a helper function here.")
	a.saveComment()

	// 2. Queue a reopen on resolved thread 1 (pending reopen).
	a.activeThread = r.Threads[1].ID
	a.toggleResolved()

	// 3. Queue a brand-new draft thread.
	_, err = store.Publish(r.ID, localUser, []AnnotationInput{
		{Key: "draft-new", Snapshot: r.Current, Path: "a.go", Side: "new", Start: 2, End: 2, Kind: "feedback", Body: "Also add a unit test."},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := store.Read(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	a.apply(latest)

	if got := pendingSubmitCount(a.review); got != 3 {
		t.Fatalf("pendingSubmitCount = %d, want 3", got)
	}

	// Agent-facing projections MUST NOT see any of the 3 pending items before f.
	if fb := userFeedback(a.review, baseRev); len(fb) != 0 {
		t.Fatalf("userFeedback leaked unsubmitted batch: %+v", fb)
	}
	sub := submittedReview(a.review)
	if len(sub.Threads) != 2 {
		t.Fatalf("submittedReview exposed draft thread: got %d threads", len(sub.Threads))
	}
	if len(sub.Threads[0].Messages) != 1 {
		t.Fatalf("submittedReview exposed draft reply: got %d messages", len(sub.Threads[0].Messages))
	}
	if sub.Threads[1].Status != "resolved" {
		t.Fatalf("submittedReview exposed pending reopen: status=%q", sub.Threads[1].Status)
	}

	// UI shows pending tags, reopen · pending, and f Submit (3) in the footer.
	rendered := terma.RenderToPlainString(a, 120, 35)
	if !strings.Contains(rendered, "pending") || !strings.Contains(rendered, "f Submit (3)") {
		t.Fatalf("expected pending and f Submit (3) in UI, got:\n%s", rendered)
	}

	// Now press f: all 3 items release atomically in ONE revision!
	a.exportFeedback()
	if got := pendingSubmitCount(a.review); got != 0 {
		t.Fatalf("pendingSubmitCount after f = %d, want 0", got)
	}
	fb := userFeedback(a.review, baseRev)
	if len(fb) != 3 {
		t.Fatalf("userFeedback after f = %d threads, want 3", len(fb))
	}
	rev := fb[0].Revision
	for _, th := range fb {
		if th.Revision != rev {
			t.Fatalf("expected all batched items to share one revision %d, got %d", rev, th.Revision)
		}
	}
	if !strings.Contains(clipboard, "Please use a helper function here.") || !strings.Contains(clipboard, "Also add a unit test.") {
		t.Fatalf("clipboard missing submitted batch:\n%s", clipboard)
	}
	_ = terma.RenderToPlainString(a, 100, 20)
}

func TestPinnedTurnBaselineRoundBannerAndPerThreadUnread(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	prURL := "https://github.com/acme/widget/pull/55"
	meta := PRMeta{Number: 55, URL: prURL, Repo: "acme/widget", HeadRef: "feat/turn", BaseRef: "main", State: "OPEN"}

	snap1 := ReviewSnapshot{ID: digest("round1"), Diff: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n package a\n+// round 1\n", Base: "base0001", Head: "head0001"}
	r, err := store.OpenPR("", "Multi-round PR", meta, snap1)
	if err != nil {
		t.Fatal(err)
	}
	snap1ID := r.Current
	// Seed two agent threads.
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{
		{Key: "t1", Snapshot: snap1ID, Path: "a.go", Side: "new", Start: 1, End: 1, Kind: "finding", Body: "Thread 1"},
		{Key: "t2", Snapshot: snap1ID, Path: "a.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Thread 2"},
	}, true)
	if err != nil {
		t.Fatal(err)
	}

	a := NewAside(store, r, DefaultAsideInitialState())
	a.copyFeedback = func(string) error { return nil }
	// Darren submits Round 1 feedback -> pins LastReviewedSnapshot to snap1!
	a.exportFeedback()

	// Agent pushes TWO snapshots in one turn (Round 2 then Round 3) and replies to both threads.
	snap2 := ReviewSnapshot{ID: digest("round2"), Diff: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n package a\n+// round 2\n", Base: "base0001", Head: "head0002"}
	if _, err := store.OpenPR("", "Multi-round PR", meta, snap2); err != nil {
		t.Fatal(err)
	}
	snap3 := ReviewSnapshot{ID: digest("round3"), Diff: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n package a\n+// round 3\n", Base: "base0001", Head: "head0003"}
	r3, err := store.OpenPR("", "Multi-round PR", meta, snap3)
	if err != nil {
		t.Fatal(err)
	}
	r3, err = store.Reply(r3.ID, r3.Threads[0].ID, "agent", "Fixed in round 3.")
	if err != nil {
		t.Fatal(err)
	}
	r3, err = store.Reply(r3.ID, r3.Threads[1].ID, "agent", "Also addressed.")
	if err != nil {
		t.Fatal(err)
	}

	// Aside receives the update while open on snap1.
	a.receiveReview(r3)

	if a.roundBanner == nil || a.roundBanner.Round != 3 || a.roundBanner.FromSnapshot != snap1ID {
		t.Fatalf("expected Round 3 banner anchored to Round 1 (%s), got %+v", snap1ID, a.roundBanner)
	}
	// Both threads should be marked unread independently.
	if !a.isThreadUnread(a.review.Threads[0]) || !a.isThreadUnread(a.review.Threads[1]) {
		t.Fatalf("expected both threads unread after receiveReview")
	}
	// Visiting thread 0 marks only thread 0 read; thread 1 stays unread!
	a.focusComment(a.review.Threads[0].ID)
	if a.isThreadUnread(a.review.Threads[0]) {
		t.Fatalf("expected thread 0 read after focusComment")
	}
	if !a.isThreadUnread(a.review.Threads[1]) {
		t.Fatalf("expected thread 1 to remain unread until visited")
	}

	// Pressing s compares Round 1 -> Round 3 (skipping intermediate Round 2!);
	// sidebar owns "Since Round 1" while open, header takes over only when sidebar is hidden.
	a.toggleCompare()
	if a.compareFrom != snap1ID {
		t.Fatalf("expected s compare baseline to be pinned Round 1 (%s), got %s", snap1ID, a.compareFrom)
	}
	rendered := terma.RenderToPlainString(a, 120, 28)
	if !strings.Contains(rendered, "Updated to Round 3") || !strings.Contains(rendered, "Since Round 1") {
		t.Fatalf("expected Round 3 banner and 'Since Round 1' sidebar strip, got:\n%s", rendered)
	}
	headerWithSidebar := strings.Split(rendered, "\n")[0]
	if strings.Contains(headerWithSidebar, "Since Round 1") {
		t.Fatalf("expected header not to duplicate 'Since Round 1' while sidebar is visible, got:\n%s", headerWithSidebar)
	}
	if !strings.Contains(rendered, "● new") {
		t.Fatalf("expected ● new badge on unvisited thread 1, got:\n%s", rendered)
	}
	a.toggleSidebar()
	headerWithoutSidebar := strings.Split(terma.RenderToPlainString(a, 120, 28), "\n")[0]
	if !strings.Contains(headerWithoutSidebar, "Δ Since Round 1") {
		t.Fatalf("expected header to take over 'Δ Since Round 1' when sidebar is hidden, got:\n%s", headerWithoutSidebar)
	}
	a.toggleSidebar()
	_ = terma.RenderToPlainString(a, 100, 20)
}

func TestWakeCascadeAndWaiterDeduplication(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	pr42 := seedTestPRReview(t, store, "", 42, "OPEN")
	pr77 := seedTestPRReview(t, store, "", 77, "OPEN")

	// Save hc:t3 as owner of PR #77, while Aside pane belongs to hc:t1.
	if err := store.SaveReviewOwner(pr77.ID, "hc", "t3"); err != nil {
		t.Fatal(err)
	}
	a := NewAside(store, pr77, DefaultAsideInitialState())
	a.owner = HostEndpoint{Host: "hc", Endpoint: "t1"}
	a.copyFeedback = func(string) error { return nil }

	// 1. Active waiter present -> f MUST NOT double-wake via Host.SendPrompt!
	unregister := store.registerWaiter(pr77.ID)
	if !store.HasActiveWaiter(pr77.ID) {
		t.Fatal("expected active waiter to be detected")
	}
	a.exportFeedback()
	if !strings.Contains(a.status.Peek(), "woke waiting agent") {
		t.Fatalf("expected waiter wake status, got %q", a.status.Peek())
	}
	unregister()
	if store.HasActiveWaiter(pr77.ID) {
		t.Fatal("expected waiter to clear after unregister")
	}

	// 2. No active waiter -> resolves review owner (hc:t3) over pane owner (hc:t1).
	_, ep, ok := a.wakeTarget().forReview(pr77.ID).resolveWakeTarget(context.Background())
	if !ok || ep.Host != "hc" || ep.Endpoint != "t3" {
		t.Fatalf("expected review owner hc:t3 for PR #77, got %+v (%v)", ep, ok)
	}

	// 3. Review with no explicit owner -> falls back to paired pane owner (hc:t1).
	_, ep, ok = a.wakeTarget().forReview(pr42.ID).resolveWakeTarget(context.Background())
	if !ok || ep.Host != "hc" || ep.Endpoint != "t1" {
		t.Fatalf("expected pane owner hc:t1 for PR #42, got %+v (%v)", ep, ok)
	}

	// 4. Unpaired pane -> falls back to left sibling via Host.Siblings.
	a.owner = HostEndpoint{}
	a.selfEndpoint = HostEndpoint{Host: "hc", Endpoint: "t2"}
	a.host = &fakeTerminalHost{name: "hc", self: "t2", siblings: []string{"t1", "t2", "t9"}}
	h, ep, ok := a.wakeTarget().forReview(pr42.ID).resolveWakeTarget(context.Background())
	if !ok || h == nil || ep.Endpoint != "t1" {
		t.Fatalf("expected left sibling t1, got %+v (%v)", ep, ok)
	}
	a.openReviewInPlace(pr42)
	a.exportFeedback()
	fake := a.host.(*fakeTerminalHost)
	if len(fake.sent) != 1 || fake.sent[0].endpoint != "t1" || !strings.Contains(fake.sent[0].text, pr42.ID) {
		t.Fatalf("expected SendPrompt to t1 with review ID, got %+v", fake.sent)
	}
	_ = terma.RenderToPlainString(a, 100, 20)
}

func TestPRRemoteRefPushDetectionSinkingAndArchiving(t *testing.T) {
	// Set up a tiny local git repo with a remote-tracking ref refs/remotes/origin/feat/pr.
	repo := t.TempDir()
	runGitCmd := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGitCmd("init")
	runGitCmd("config", "user.email", "test@example.com")
	runGitCmd("config", "user.name", "Test")
	if err := osWriteFile(filepath.Join(repo, "a.go"), "package a\n"); err != nil {
		t.Fatal(err)
	}
	runGitCmd("add", ".")
	runGitCmd("commit", "-m", "init")
	newSHA := runGitCmd("rev-parse", "HEAD")
	runGitCmd("update-ref", "refs/remotes/origin/feat/pr", newSHA)

	store := ReviewStore{Dir: t.TempDir()}
	openPR := seedTestPRReview(t, store, repo, 42, "OPEN")
	mergedPR := seedTestPRReview(t, store, repo, 19, "MERGED")
	// Touch mergedPR newer than openPR to prove merged still sinks below open!
	time.Sleep(5 * time.Millisecond)
	if _, err := store.Update(mergedPR.ID, nil, func(*Review) error { return nil }); err != nil {
		t.Fatal(err)
	}

	scanner := newWorktreeScanner(store, []string{repo})
	entries := scanner.scan("")

	var openEntry, mergedEntry *worktreeEntry
	openIdx, mergedIdx := -1, -1
	for i := range entries {
		if entries[i].ReviewID == openPR.ID {
			openEntry = &entries[i]
			openIdx = i
		}
		if entries[i].ReviewID == mergedPR.ID {
			mergedEntry = &entries[i]
			mergedIdx = i
		}
	}
	if openEntry == nil || mergedEntry == nil {
		t.Fatalf("expected both PR entries in scanner, got %+v", entries)
	}
	if openEntry.Fingerprint != newSHA {
		t.Fatalf("expected local remote-ref SHA %s for open PR fingerprint, got %s", newSHA, openEntry.Fingerprint)
	}
	if !openEntry.Unviewed {
		t.Fatalf("expected never-opened PR #42 to be marked Unviewed")
	}
	if openIdx >= mergedIdx {
		t.Fatalf("expected OPEN PR (idx %d) to sort above MERGED PR (idx %d)", openIdx, mergedIdx)
	}

	// Archive mergedPR -> vanishes from subsequent scans!
	a := NewAside(store, mergedPR, DefaultAsideInitialState())
	a.worktrees = entries
	a.archiveCurrentReview()
	after := newWorktreeScanner(store, []string{repo}).scan("")
	for _, e := range after {
		if e.ReviewID == mergedPR.ID {
			t.Fatalf("expected archived PR %s to be hidden from scanner", mergedPR.ID)
		}
	}
	_ = terma.RenderToPlainString(a, 100, 20)
}

func osWriteFile(path, content string) error {
	return atomicWriteFile(path, []byte(content), ".test-*")
}
