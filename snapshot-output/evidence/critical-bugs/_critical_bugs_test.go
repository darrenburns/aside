// Load with go test -overlay as described in docs/critical-bug-review.md.
// Each test checks the intended behavior, so failures are expected on the reviewed build.
package app

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestCriticalLayoutSwitch(tt *testing.T) {
	a := appFixture(tt)
	other, err := a.store.OpenPR("", "Other", PRMeta{Number: 42, URL: "https://github.com/example/demo/pull/42", State: "OPEN"}, ReviewSnapshot{Diff: reviewFixture, Base: "base", Head: "other"})
	require.NoError(tt, err)
	here := worktreeEntry{Worktree: Worktree{Path: "/fixture", Main: true}, Project: "fixture", ReviewID: a.review.ID, Source: a.review.Source}
	there := worktreeEntry{Project: "other", ReviewID: other.ID, Source: other.Source, PR: other.PR}
	a.setWorktrees([]worktreeEntry{there, here})
	p := t.NewPilot(tt, a, 145, 48)
	v, ok := p.Bounds(viewerScrollID)
	require.True(tt, ok)
	p.ClickAt(v.X+3, v.Y+6)
	require.True(tt, a.editing.Peek())
	p.Type("Pending line comment")
	p.Press("ctrl+s")
	require.Len(tt, a.review.Threads, 1)
	require.False(tt, a.review.Threads[0].Anchor.IsFile())
	p.Press("ctrl+t")
	p.Type("other")
	p.Press("enter")
	require.Equal(tt, other.ID, a.review.ID)
	p.Press("n", "v")
	require.Equal(tt, DiffLayoutSideBySide, a.displayMode())
	p.Press("ctrl+t")
	p.Type("fixture")
	require.NotPanics(tt, func() { p.Press("enter") })
	require.Equal(tt, here.ReviewID, a.review.ID)
	require.Contains(tt, p.ScreenText(), "Pending line comment")
}

func TestCriticalSelection(tt *testing.T) {
	a, _ := contentApp(tt)
	const w, h = 108, 38
	p := t.NewPilot(tt, a, w, h)
	v, ok := p.Bounds(viewerScrollID)
	require.True(tt, ok)
	p.ClickAt(v.X+20, v.Y+3)
	p.Press("j", "j", "enter", "j")
	before, err := a.selectionAnchor()
	require.NoError(tt, err)
	require.Equal(tt, 30, before.Start)
	update, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{{
		Key: "gap", Snapshot: a.review.Current, Path: "long.txt", Side: "new", Start: 18, End: 18, Kind: "finding", Body: "Check this earlier line.",
	}}, true)
	require.NoError(tt, err)
	a.receiveReview(update)
	p.Advance(time.Second)
	p.Press("c")
	p.Type("Please revisit line 30")
	p.Press("ctrl+s")
	r, err := a.store.Read(a.review.ID)
	require.NoError(tt, err)
	require.Len(tt, r.Threads, 2)
	got := r.Threads[1].Anchor
	tt.Logf("Selected %s %q, saved %s %q", before.Label(), before.Quote, got.Label(), got.Quote)
	require.Equal(tt, before, got)
}

func TestCriticalActiveEdit(tt *testing.T) {
	a := draftFixture(tt)
	a.beginFileComment()
	a.editor.SetText("Second draft")
	a.saveComment()
	var copied string
	a.copyFeedback = func(s string) error { copied = s; return nil }
	first, second := a.review.Threads[0], a.review.Threads[1]
	p := t.NewPilot(tt, a, 135, 55)
	p.Click("edit-" + first.ID)
	p.Press("ctrl+a")
	p.Type("Replace the old text")
	require.True(tt, a.editing.Peek())
	require.Equal(tt, "Replace the old text", a.editor.GetText())
	if _, ok := p.Bounds("submit-" + second.ID); !ok {
		return
	}
	p.Click("submit-" + second.ID)
	r, err := a.store.Read(a.review.ID)
	require.NoError(tt, err)
	p.Press("ctrl+s")
	tt.Logf("Submitted %t, stored %q, copied old text %t, save result %q", r.Threads[0].Submitted, r.Threads[0].Messages[0].Body, strings.Contains(copied, first.Messages[0].Body), a.status.Peek())
	require.NotContains(tt, feedbackMarkdown(r, 0), first.Messages[0].Body)
}

func TestCriticalPendingReply(tt *testing.T) {
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "one")}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.toggleAllFiles()
	a.copyFeedback = func(string) error { return nil }
	p := t.NewPilot(tt, a, 115, 44)
	p.Press("]", "e")
	p.Type("Half-written, do not send")
	clickSidebarText(tt, p, "README.md")
	require.False(tt, a.editing.Peek())
	require.Equal(tt, 1, pendingSubmitCount(a.review))
	require.NotContains(tt, feedbackMarkdown(a.review, 0), "Half-written")
	p.Press("]", "e")
	tt.Logf("Editor on return %q", a.editor.GetText())
	p.Press("ctrl+a")
	p.Type("Corrected text")
	p.Press("ctrl+enter")
	saved, err := a.store.Read(r.ID)
	require.NoError(tt, err)
	tt.Logf("Messages after submission %+v", saved.Threads[0].Messages)
	require.Contains(tt, feedbackMarkdown(saved, 0), "Corrected text")
	require.NotContains(tt, feedbackMarkdown(saved, 0), "Half-written")
}

func TestCriticalResolvedReply(tt *testing.T) {
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "one")}, true)
	require.NoError(tt, err)
	a.apply(r)
	var copied string
	a.copyFeedback = func(s string) error { copied = s; return nil }
	p := t.NewPilot(tt, a, 115, 44)
	p.Press("]", "x")
	require.Equal(tt, "resolved", a.review.Threads[0].Status)
	since := a.review.Revision
	p.Press("e")
	if !a.editing.Peek() {
		return
	}
	p.Type("This still fails")
	p.Press("ctrl+enter")
	saved, err := a.store.Read(r.ID)
	require.NoError(tt, err)
	tt.Logf("UI %q, messages %+v, pending %d, copied reply %t, feedback %d, wait %d", a.status.Peek(), saved.Threads[0].Messages, pendingSubmitCount(saved), strings.Contains(copied, "This still fails"), len(feedbackThreads(saved, since)), len(userFeedback(saved, since)))
	if !a.editing.Peek() && pendingSubmitCount(saved) == 0 {
		require.Contains(tt, feedbackMarkdown(saved, since), "This still fails")
		require.Len(tt, userFeedback(saved, since), 1)
	}
}

func TestCriticalDeferredRound(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	meta := PRMeta{URL: "https://github.com/example/demo/pull/42", Number: 42, State: "OPEN"}
	capture := func(head string) *Review {
		r, err := store.OpenPR("", "Demo", meta, ReviewSnapshot{Base: "base", Head: head, Diff: strings.ReplaceAll(reviewFixture, "everyone", head)})
		require.NoError(tt, err)
		return r
	}
	first := capture("one")
	first, err := store.Publish(first.ID, "agent", []AnnotationInput{annotation(first, "one")}, true)
	require.NoError(tt, err)
	a := NewAside(store, first, DefaultAsideInitialState())
	a.copyFeedback = func(string) error { return nil }
	a.focusComment(first.Threads[0].ID)
	a.beginReply()
	require.True(tt, a.editing.Peek())
	a.editor.SetText("Feedback on round one")
	second := capture("two")
	a.receiveReview(second)
	require.Equal(tt, first.Current, a.review.Current)
	a.saveAndSubmitComment()
	st := store.LoadReviewUIState(first.ID)
	tt.Logf("Reviewed round %d, pinned round %d, banner %+v", snapshotRound(a.review, first.Current), snapshotRound(a.review, st.LastReviewedSnapshot), a.roundBanner)
	a.receiveReview(capture("three"))
	tt.Logf("Round 3 comparison starts at round %d", snapshotRound(a.review, a.turnBaselineSnapshot()))
	require.Equal(tt, first.Current, a.turnBaselineSnapshot())
}

func TestCriticalGitSettings(tt *testing.T) {
	for _, setting := range []string{"diff.mnemonicPrefix", "diff.suppressBlankEmpty"} {
		tt.Run(setting, func(tt *testing.T) {
			repo := fixtureRepo(tt)
			store := ReviewStore{Dir: tt.TempDir()}
			path := filepath.Join(repo, "example.txt")
			require.NoError(tt, os.WriteFile(path, []byte("first\n\nold\nlast\n"), 0600))
			testGit(tt, repo, "add", "example.txt")
			testGit(tt, repo, "commit", "-qm", "add example")
			require.NoError(tt, os.WriteFile(path, []byte("first\n\nnew\nlast\n"), 0600))
			testGit(tt, repo, "config", setting, "true")
			r, err := openReview(store, repo, "", "", "")
			require.NoError(tt, err)
			in := AnnotationInput{Key: "check", Snapshot: r.Current, Path: "example.txt", Side: "new", Start: 3, End: 3, Kind: "finding", Body: "Look at the change"}
			r, err = store.Publish(r.ID, "agent", []AnnotationInput{in}, true)
			require.NoError(tt, err)
			got := r.Threads[0].Anchor
			tt.Logf("Requested example.txt new line 3, received %q", got.Quote)
			require.Equal(tt, "new", got.Quote)
		})
	}
}

func TestCriticalRename(tt *testing.T) {
	a, repo := contentApp(tt)
	first := a.review.Current
	testGit(tt, repo, "mv", "helper.txt", "new.txt")
	a.refresh()
	require.NotEqual(tt, first, a.review.Current)
	doc, err := compareSnapshots(a.store, a.review, first, a.review.Current)
	require.NoError(tt, err)
	var sources []string
	for _, file := range doc.Files {
		tt.Logf("Comparison old=%q new=%q", file.OldPath, file.NewPath)
		sources = append(sources, file.OldPath)
	}
	in := AnnotationInput{Key: "gone", Snapshot: a.review.Current, Path: "helper.txt", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Check this line"}
	saved, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{in}, true)
	if err == nil {
		tt.Errorf("Accepted vanished path %s, quote %q", in.Path, saved.Threads[0].Anchor.Quote)
	}
	require.Contains(tt, sources, "helper.txt")
}

// The PR metadata is synthetic. Both branches and all file contents are real Git objects.
func TestCriticalPRBase(tt *testing.T) {
	project, linked := worktreeFixture(tt)
	require.NoError(tt, os.WriteFile(filepath.Join(project, "main.go"), []byte("package main\n\nfunc greeting() string {\n    return \"main only\"\n}\n"), 0600))
	require.NoError(tt, os.WriteFile(filepath.Join(project, "unrelated.go"), []byte("package unrelated\n"), 0600))
	testGit(tt, project, "add", "main.go", "unrelated.go")
	testGit(tt, project, "commit", "-qm", "advance main")
	base := testGit(tt, project, "rev-parse", "main")
	head := testGit(tt, linked, "rev-parse", "HEAD")
	mb := testGit(tt, project, "merge-base", base, head)
	for _, commit := range []string{mb, head} {
		require.Empty(tt, testGit(tt, project, "ls-tree", commit, "--", "unrelated.go"))
		require.Contains(tt, testGit(tt, project, "show", commit+":main.go"), "Hello")
	}
	tt.Setenv("ASIDE_BASE", base)
	tt.Setenv("ASIDE_HEAD", head)
	writeMockGH(tt, `#!/bin/sh
printf '{"number":42,"baseRefOid":"%s","headRefOid":"%s","title":"Demo","url":"https://github.com/example/demo/pull/42"}\n' "$ASIDE_BASE" "$ASIDE_HEAD"
`)
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := openReview(store, project, "", "", "42")
	require.NoError(tt, err)
	input := annotation(r, "old")
	input.Side, input.Start, input.End = "old", 4, 4
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{input}, true)
	require.NoError(tt, err)
	if got := strings.TrimSpace(r.Threads[0].Anchor.Quote); got != `return "Hello"` {
		tt.Errorf("Old line 4 quotes %q", got)
	}
	file := AnnotationInput{Key: "file", Snapshot: r.Current, Path: "unrelated.go", Side: "file", Kind: "finding", Body: "Check this file"}
	_, err = store.Publish(r.ID, "agent", []AnnotationInput{file}, true)
	require.Error(tt, err, "unrelated.go exists only on main")
}

func TestCriticalAgentResolution(tt *testing.T) {
	repo := fixtureRepo(tt)
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := openReview(store, repo, "", "", "")
	require.NoError(tt, err)
	in := annotation(r, "human")
	in.Kind = "feedback"
	r, err = store.Publish(r.ID, localUser, []AnnotationInput{in}, true)
	require.NoError(tt, err)
	require.Len(tt, feedbackThreads(r, 0), 1)
	cliErr := runReviewCLI(store, []string{"status", "--repo", repo, "--id", r.ID, "--thread", r.Threads[0].ID, "--status", "resolved"}, strings.NewReader(""), io.Discard, io.Discard)
	r, err = store.Read(r.ID)
	require.NoError(tt, err)
	tt.Logf("CLI error %v, status %q, actor %q, visible threads %d", cliErr, r.Threads[0].Status, r.Threads[0].UpdatedBy, len(feedbackThreads(r, 0)))
	require.Error(tt, cliErr)
	require.Len(tt, feedbackThreads(r, 0), 1)
}

func TestCriticalWaitCursor(tt *testing.T) {
	s, r := newTestReview(tt)
	r, err := s.Publish(r.ID, localUser, []AnnotationInput{annotation(r, "pending")}, false)
	require.NoError(tt, err)
	done := make(chan waitOutcome, 1)
	go func() {
		result, err := mcpWait(context.Background(), s, r.Repo, ReviewRequest{ID: r.ID, Since: r.Revision, Timeout: 1})
		done <- waitOutcome{result, err}
	}()
	require.Eventually(tt, func() bool { return s.HasActiveWaiter(r.ID) }, 200*time.Millisecond, time.Millisecond)
	// Submit between the 750 ms poll and the one-second deadline.
	time.Sleep(850 * time.Millisecond)
	saved, err := s.Submit(r.ID)
	require.NoError(tt, err)
	got := <-done
	require.NoError(tt, got.err)
	tt.Logf("Since %d, submitted %d, timed out %t, returned cursor %d, threads %d", r.Revision, saved.Revision, got.result.TimedOut, got.result.Revision, len(got.result.Threads))
	if len(got.result.Threads) == 0 {
		require.Len(tt, userFeedback(saved, got.result.Revision), 1, "retry cannot see the submission")
	}
}

func TestCriticalOverlappingCapture(tt *testing.T) {
	repo := fixtureRepo(tt)
	s := ReviewStore{Dir: tt.TempDir()}
	path := filepath.Join(repo, "main.go")
	require.NoError(tt, os.WriteFile(path, []byte("version one\n"), 0600))
	dir := tt.TempDir()
	git, err := exec.LookPath("git")
	require.NoError(tt, err)
	tt.Setenv("ASIDE_REAL_GIT", git)
	tt.Setenv("ASIDE_BARRIER", dir)
	// Hold only the first capture after git diff has already read its bytes.
	wrapper := `#!/bin/sh
case " $* " in
  *" diff "*)
    if mkdir "$ASIDE_BARRIER/first" 2>/dev/null; then
      "$ASIDE_REAL_GIT" "$@" || exit 1
      touch "$ASIDE_BARRIER/ready"
      i=0
      while [ ! -f "$ASIDE_BARRIER/release" ] && [ "$i" -lt 250 ]; do
        sleep 0.02
        i=$((i+1))
      done
      exit 0
    fi
    ;;
esac
exec "$ASIDE_REAL_GIT" "$@"
`
	require.NoError(tt, os.WriteFile(filepath.Join(dir, "git"), []byte(wrapper), 0700))
	tt.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	done := make(chan error, 1)
	go func() {
		_, err := openReview(s, repo, "", "", "")
		done <- err
	}()
	require.Eventually(tt, func() bool { _, err := os.Stat(filepath.Join(dir, "ready")); return err == nil }, 3*time.Second, 5*time.Millisecond)
	require.NoError(tt, os.WriteFile(path, []byte("version two\n"), 0600))
	newer, secondErr := openReview(s, repo, "", "", "")
	require.NoError(tt, os.WriteFile(filepath.Join(dir, "release"), nil, 0600))
	firstErr := <-done
	require.NoError(tt, secondErr)
	current, err := s.Read(newer.ID)
	require.NoError(tt, err)
	diff, err := s.snapshotDiff(current.Snapshots[current.Current])
	require.NoError(tt, err)
	tt.Logf("First capture error %v, current diff after both finished\n%s", firstErr, diff)
	require.Contains(tt, diff, "+version two")
}

func TestCriticalPRNumber(tt *testing.T) {
	project, linked := worktreeFixture(tt)
	testGit(tt, project, "remote", "add", "origin", "https://github.com/fork/demo.git")
	testGit(tt, project, "remote", "add", "upstream", "https://github.com/upstream/demo.git")
	tt.Setenv("ASIDE_BASE", testGit(tt, project, "rev-parse", "main"))
	tt.Setenv("ASIDE_HEAD", testGit(tt, linked, "rev-parse", "HEAD"))
	// Model gh with upstream as the default for numeric requests.
	writeMockGH(tt, `#!/bin/sh
case "$3" in
  */fork/*) owner=fork ;;
  *) owner=upstream ;;
esac
printf '{"number":42,"baseRefOid":"%s","headRefOid":"%s","title":"%s","url":"https://github.com/%s/demo/pull/42"}\n' "$ASIDE_BASE" "$ASIDE_HEAD" "$owner" "$owner"
`)
	store := ReviewStore{Dir: tt.TempDir()}
	expected, err := openReview(store, project, "", "", "42")
	require.NoError(tt, err)
	fork, err := openReview(store, project, "", "", "https://github.com/fork/demo/pull/42")
	require.NoError(tt, err)
	require.NotEqual(tt, expected.ID, fork.ID)
	cached := findCachedPR(store, project, "42")
	if cached == nil {
		return
	} // Uncached numeric requests use gh directly.
	refreshed, err := refreshPRReview(store, cached.Repo, cached.PR.URL)
	require.NoError(tt, err)
	tt.Logf("Numeric lookup %q, cache %q, refresh %q", expected.PR.URL, cached.PR.URL, refreshed.PR.URL)
	require.Equal(tt, expected.ID, refreshed.ID)
}
