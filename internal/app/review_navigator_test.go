package app

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	t "github.com/darrenburns/terma"
	uv "github.com/darrenburns/ultraviolet"
	"github.com/stretchr/testify/require"
)

func navigatorFixture(tt *testing.T, count int) *Aside {
	tt.Helper()
	a := appFixture(tt)
	inputs := make([]AnnotationInput, count)
	for i := range inputs {
		inputs[i] = annotation(a.review, fmt.Sprint(i))
		inputs[i].Body = fmt.Sprintf("Check %d: preserve the greeting and cover empty names.", i+1)
	}
	r, err := a.store.Publish(a.review.ID, "review-agent", inputs, true)
	require.NoError(tt, err)
	a.apply(r)
	return a
}

func TestReviewNavigatorFollowsFileAndActiveThread(tt *testing.T) {
	a := navigatorFixture(tt, 3)
	require.Len(tt, a.reviewList.GetItems(), 3)
	a.focusComment(a.review.Threads[2].ID)
	require.Equal(tt, 2, a.reviewList.CursorIndex.Peek())
	a.nextThread(1)
	require.Equal(tt, 0, a.reviewList.CursorIndex.Peek())
	a.toggleResolved()
	require.Equal(tt, "resolved", a.reviewList.GetItems()[0].Status)
	a.toggleAllFiles()
	a.selectFile("README.md")
	require.Len(tt, a.reviewList.GetItems(), 3, "every comment in the review stays listed")
	require.Empty(tt, a.activeThread)
	b := uv.NewBuffer(100, 30)
	renderer := t.NewRenderer(b, 100, 30, t.NewFocusManager(), t.NewAnySignal[t.Focusable](nil), t.NewAnySignal[t.Widget](nil))
	renderer.Render(a)
	require.NotNil(tt, renderer.WidgetByID(reviewListID), "the navigator stays on files without comments")
	a.selectReviewEntry(a.reviewList.GetItems()[1])
	require.Equal(tt, "main.go", a.active, "choosing a comment opens its file")
	require.Equal(tt, a.reviewList.GetItems()[1].ID, a.activeThread)
	a.filter.SetText("no-such-file")
	a.rebuildFiles()
	require.Len(tt, a.reviewList.GetItems(), 3)
	a.selectReviewEntry(a.reviewList.GetItems()[0])
	require.Empty(tt, a.filter.GetText(), "a filter hiding the comment's file is cleared")
	require.Equal(tt, "main.go", a.active)
	require.Equal(tt, a.reviewList.GetItems()[0].ID, a.activeThread)
}

// Two files, so the navigator's order and cross-file navigation are visible.
const twoFileFixture = "diff --git a/alpha.go b/alpha.go\n" +
	"index 1111111..2222222 100644\n" +
	"--- a/alpha.go\n" +
	"+++ b/alpha.go\n" +
	"@@ -1,3 +1,3 @@\n" +
	" package alpha\n" +
	"-const Name = \"a\"\n" +
	"+const Name = \"alpha\"\n" +
	" const Size = 1\n" +
	"diff --git a/beta.go b/beta.go\n" +
	"index 3333333..4444444 100644\n" +
	"--- a/beta.go\n" +
	"+++ b/beta.go\n" +
	"@@ -1,3 +1,4 @@\n" +
	" package beta\n" +
	"+// Beta is new.\n" +
	" const Name = \"b\"\n" +
	" const Size = 2\n"

func TestReviewNavigatorListsEveryFilesComments(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	// Published out of order: beta first, then alpha's later and earlier lines.
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{
		{Key: "beta", Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Beta comment"},
		{Key: "alpha-late", Snapshot: r.Current, Path: "alpha.go", Side: "new", Start: 3, End: 3, Kind: "finding", Body: "Alpha size"},
		{Key: "alpha-early", Snapshot: r.Current, Path: "alpha.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Alpha name"},
	}, true)
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("alpha.go")
	require.Equal(tt, "alpha.go", a.active)
	var bodies []string
	for _, thread := range a.reviewList.GetItems() {
		bodies = append(bodies, thread.Messages[0].Body)
	}
	require.Equal(tt, []string{"Alpha name", "Alpha size", "Beta comment"}, bodies, "by file as the sidebar lists them, then by line")

	a.nextThread(1)
	require.Equal(tt, "Alpha name", a.reviewList.GetItems()[a.reviewList.CursorIndex.Peek()].Messages[0].Body)
	a.nextThread(1)
	a.nextThread(1)
	require.Equal(tt, "beta.go", a.active, "] continues into the next file's comments")
	require.Equal(tt, 2, a.reviewList.CursorIndex.Peek())

	a.selectReviewEntry(a.reviewList.GetItems()[1])
	require.Equal(tt, "alpha.go", a.active)
	require.Equal(tt, 1, a.reviewList.CursorIndex.Peek())
}

func TestSnapshotAsideReviewNavigatorAllFiles(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{
		{Key: "alpha", Snapshot: r.Current, Path: "alpha.go", Old: &LineRange{2, 2}, New: &LineRange{2, 2}, Kind: "explanation", Body: "Spells the name out."},
		{Key: "beta", Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Say what Beta is for."},
		{Key: "beta-size", Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 4, End: 4, Kind: "finding", Body: "Is 2 still right?"},
	}, true)
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("alpha.go")
	t.AssertSnapshot(tt, a, 110, 24, "The review panel lists every file's comments under file headers; the open file's header is emphasised")
}

func TestReviewNavigatorRetainsIdentityAcrossIncomingUpdates(tt *testing.T) {
	a := navigatorFixture(tt, 3)
	selected := a.review.Threads[1].ID
	a.focusComment(selected)
	r, err := a.store.Update(a.review.ID, nil, func(r *Review) error { r.Threads = r.Threads[1:]; return nil })
	require.NoError(tt, err)
	a.receiveReview(r)
	require.Equal(tt, selected, a.activeThread)
	require.Equal(tt, 0, a.reviewList.CursorIndex.Peek())
	a.beginReply()
	a.editor.SetText("Unsent reply")
	r, err = a.store.Publish(r.ID, "agent", []AnnotationInput{annotation(r, "incoming")}, true)
	require.NoError(tt, err)
	a.receiveReview(r)
	require.Len(tt, a.reviewList.GetItems(), 2, "incoming changes wait until composition finishes")
	require.Equal(tt, selected, a.activeThread)
	require.Equal(tt, "Unsent reply", a.editor.GetText())
	a.cancelComment()
	a.receiveReview(r)
	require.Len(tt, a.reviewList.GetItems(), 3)
	require.Equal(tt, selected, a.activeThread)
}

func TestReviewNavigatorUsesListKeysAndIndependentScroll(tt *testing.T) {
	a := navigatorFixture(tt, 20)
	a.focusReviewNavigator()
	b := uv.NewBuffer(110, 30)
	renderer := t.NewRenderer(b, 110, 30, t.NewFocusManager(), t.NewAnySignal[t.Focusable](nil), t.NewAnySignal[t.Widget](nil))
	renderer.Render(a)
	entry := renderer.WidgetByID(reviewListID)
	require.NotNil(tt, entry)
	list, ok := entry.EventWidget.(reviewNavList)
	require.True(tt, ok, "navigation is supplied by Terma's List via reviewNavList")
	for _, key := range list.Keybinds() {
		if key.Key == "end" {
			key.Action()
			break
		}
	}
	renderer.Render(a)
	require.Equal(tt, a.review.Threads[19].ID, a.activeThread)
	require.Positive(tt, a.reviewListScroll.Offset.Peek())
	require.Zero(tt, a.treeScroll.Offset.Peek(), "review scrolling must not move the file tree")
	require.Contains(tt, reviewBufferText(b, 110, 30), "Check 20:")
	for _, key := range list.Keybinds() {
		if key.Key == "up" {
			key.Action()
			break
		}
	}
	require.Equal(tt, a.review.Threads[18].ID, a.activeThread)
}

func TestReviewNavigatorMouseSelectsThread(tt *testing.T) {
	a := navigatorFixture(tt, 2)
	b := uv.NewBuffer(120, 40)
	renderer := t.NewRenderer(b, 120, 40, t.NewFocusManager(), t.NewAnySignal[t.Focusable](nil), t.NewAnySignal[t.Widget](nil))
	renderer.Render(a)
	row := renderer.WidgetByID("review-entry-" + a.review.Threads[1].ID)
	require.NotNil(tt, row)
	for y := row.Bounds.Y; y < row.Bounds.Y+row.Bounds.Height; y++ {
		for x := row.Bounds.X; x < row.Bounds.X+row.Bounds.Width; x++ {
			a.focusComment(a.review.Threads[0].ID)
			renderer.Render(a)
			entry := renderer.WidgetAt(x, y)
			require.NotNil(tt, entry)
			clickable, ok := entry.EventWidget.(t.Clickable)
			require.True(tt, ok, "row cell (%d, %d) must be clickable", x, y)
			clickable.OnClick(t.MouseEvent{Button: uv.MouseLeft, X: x, Y: y})
			require.Equal(tt, a.review.Threads[1].ID, a.activeThread, "click at (%d, %d) hit %T", x, y, entry.EventWidget)
			require.Equal(tt, 1, a.reviewList.CursorIndex.Peek())
		}
	}
}

func TestReviewNavigatorSummaryHandlesBlankLinesAndControls(tt *testing.T) {
	thread := ReviewThread{Messages: []ReviewMessage{{Body: "\n\t\nPreserve\t greeting 世界\x1b.\nLong explanation follows."}}}
	require.Equal(tt, "Preserve greeting 世界�.", reviewEntrySummary(thread))
	thread.Messages[0].Body = strings.Repeat("Long summary ", 100)
	require.LessOrEqual(tt, len([]rune(reviewEntrySummary(thread))), 160)
	require.Equal(tt, "No comment text", reviewEntrySummary(ReviewThread{}))
}

func TestSnapshotAsideReviewNavigator(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	tt.Cleanup(func() { t.RequestFocus("") })
	a := navigatorFixture(tt, 3)
	r, err := a.store.Update(a.review.ID, nil, func(r *Review) error {
		r.Threads[0].Messages[0].Body = "Handle empty input before formatting."
		r.Threads[1].Kind = "explanation"
		r.Threads[1].Messages[0].Body = "Preserve the greeting prefix."
		r.Threads[1].Status = "resolved"
		r.Threads[2].Submitted = false
		return nil
	})
	require.NoError(tt, err)
	a.apply(r)
	a.focusComment(r.Threads[1].ID)
	a.reviewSplit.SetPosition(.35)
	t.RequestFocus(reviewListID)
	t.AssertSnapshot(tt, a, 120, 40, "Review navigator shows current-file summaries, selected range, resolved state and local draft")
}

func TestSnapshotAsideReviewNavigatorNarrow(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := navigatorFixture(tt, 2)
	a.focusComment(a.review.Threads[1].ID)
	a.reviewSplit.SetPosition(.4)
	t.AssertSnapshot(tt, a, 65, 26, "Narrow navigator wraps metadata, bounds summary height and keeps its active entry visible")
}

func TestUnreadThreadShownInNavigatorAndIntroCardConsistently(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{
		{Key: "alpha", Snapshot: r.Current, Path: "alpha.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Alpha finding"},
		{Key: "beta", Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Beta finding"},
	}, true)
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	// Mark only the first thread unread.
	a.unreadThreads[r.Threads[0].ID] = r.Threads[0].Revision
	a.bump()

	screen := t.RenderToPlainString(a, 120, 32)
	// Extract just the left sidebar (left of the divider '▏') so we assert on the Comments list directly.
	var sidebarLines []string
	for _, line := range strings.Split(screen, "\n") {
		if left, _, ok := strings.Cut(line, "▏"); ok {
			sidebarLines = append(sidebarLines, left)
		}
	}
	sidebar := strings.Join(sidebarLines, "\n")
	require.Contains(tt, screen, "● 1 new", "intro card summarizes unread thread")
	require.Contains(tt, sidebar, "1 new", "comments list header must show unread count")
	foundUnreadRow := false
	for _, line := range sidebarLines {
		if strings.Contains(line, "● Alpha finding") && strings.Contains(line, "new") {
			foundUnreadRow = true
			break
		}
	}
	require.True(tt, foundUnreadRow, "comments list row must mark the unread thread with dot and new badge:\n%s", sidebar)

	// Focusing the unread thread clears it in both the intro card and the comments list.
	a.focusComment(r.Threads[0].ID)
	a.showOverview()
	after := t.RenderToPlainString(a, 120, 32)
	require.NotContains(tt, after, "1 new")
	require.NotContains(tt, after, "● new")
	for _, line := range strings.Split(after, "\n") {
		if left, _, ok := strings.Cut(line, "▏"); ok && strings.Contains(left, "● Alpha finding") {
			require.NotContains(tt, left, "new", "read thread row must clear new badge")
		}
	}
}

func TestUnreadClearsOnUserReplySubmitReopenAndPrunesStaleState(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{
		{Key: "alpha", Snapshot: r.Current, Path: "alpha.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Alpha finding"},
		{Key: "beta", Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Beta finding"},
	}, true)
	require.NoError(tt, err)

	t0, t1 := r.Threads[0], r.Threads[1]
	// Persist stale unread markers for both threads in review_state.json.
	require.NoError(tt, store.UpdateReviewUIState(r.ID, func(st *reviewUIState) {
		st.UnreadThreads = map[string]int{t0.ID: t0.Revision, t1.ID: t1.Revision}
	}))

	// Case A: User writes a local draft reply on t0 -> t0 must no longer appear unread.
	r, err = store.DraftReply(r.ID, t0.ID, localUser, "Will fix")
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	require.False(tt, a.isThreadUnread(a.review.Threads[0]), "thread with a local draft reply must not be unread")
	require.True(tt, a.isThreadUnread(a.review.Threads[1]))

	// Case B: User submits feedback (t0 UpdatedBy becomes "you" with higher Revision) -> still must not be unread.
	r, err = store.Submit(r.ID)
	require.NoError(tt, err)
	a.apply(r)
	require.False(tt, a.isThreadUnread(a.review.Threads[0]), "thread last updated by local user must not be unread")
	// Even reloading a fresh workspace with a stale unread marker must ignore it and prune review_state.json.
	require.NoError(tt, store.UpdateReviewUIState(r.ID, func(st *reviewUIState) {
		st.UnreadThreads = map[string]int{t0.ID: t0.Revision - 1}
	}))
	reopened := NewAside(store, r, DefaultAsideInitialState())
	require.False(tt, reopened.isThreadUnread(reopened.review.Threads[0]))
	require.Empty(tt, store.LoadReviewUIState(r.ID).UnreadThreads, "stale local-user unread marker should be pruned from review_state.json")

	// Case C: Locally reopening a resolved agent thread (DraftReopen) must not resurrect unread state.
	r, err = store.SetStatus(r.ID, t1.ID, "resolved", "agent")
	require.NoError(tt, err)
	r, err = store.DraftReopen(r.ID, t1.ID)
	require.NoError(tt, err)
	_, ok := unreadAt(r, r.Threads[1], 0)
	require.False(tt, ok, "locally pending reopen must not count as unread agent activity")
	reopened.unreadThreads[t1.ID] = 1
	reopened.apply(r)
	require.False(tt, reopened.isThreadUnread(reopened.review.Threads[1]), "pending reopen must not appear unread")

	// Case D: Clicking Reply on an unread thread marks it read even if cancelled.
	r, err = store.Reply(r.ID, t0.ID, "agent", "Updated")
	require.NoError(tt, err)
	reopened.receiveReview(r)
	require.True(tt, reopened.isThreadUnread(reopened.review.Threads[0]))
	reopened.selectFile("alpha.go")
	reopened.activeThread = t0.ID
	reopened.beginReply()
	reopened.cancelComment()
	require.False(tt, reopened.isThreadUnread(reopened.review.Threads[0]), "opening reply composer on an unread thread marks it read")
}

func TestReviewNavigatorConversationRows(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	snap1 := r.Current

	// Single-message finding, single-message old-side feedback, and multi-message thread.
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{
		{Key: "alpha-finding", Snapshot: snap1, Path: "alpha.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Spell out package name"},
		{Key: "beta-reply", Snapshot: snap1, Path: "beta.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Check fallback behavior"},
	}, true)
	require.NoError(tt, err)
	r, err = store.Publish(r.ID, localUser, []AnnotationInput{
		{Key: "alpha-old", Snapshot: snap1, Path: "alpha.go", Side: "old", Start: 2, End: 2, Kind: "feedback", Body: "Why drop the short const?"},
	}, true)
	require.NoError(tt, err)

	// Add a submitted reply from agent, then a draft reply from you on beta-reply.
	var betaID string
	for _, th := range r.Threads {
		if th.Anchor.Path == "beta.go" {
			betaID = th.ID
		}
	}
	r, err = store.Reply(r.ID, betaID, "agent", "**Done:** kept the fallback.")
	require.NoError(tt, err)

	// Capture a second snapshot so earlier threads become outdated.
	r, err = store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base2", Head: "working-tree"})
	require.NoError(tt, err)
	// Add a current-snapshot resolved explanation on beta.go.
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{
		{Key: "beta-exp", Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 4, End: 4, Kind: "explanation", Body: "Keeps size aligned"},
	}, true)
	require.NoError(tt, err)
	var expID string
	for _, th := range r.Threads {
		if th.Kind == "explanation" {
			expID = th.ID
		}
	}
	r, err = store.SetStatus(r.ID, expID, "resolved", localUser)
	require.NoError(tt, err)

	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("alpha.go")

	sidebarOf := func(width, height int) string {
		screen := t.RenderToPlainString(a, width, height)
		var lines []string
		for _, line := range strings.Split(screen, "\n") {
			if left, _, ok := strings.Cut(line, "▏"); ok {
				lines = append(lines, left)
			}
		}
		return strings.Join(lines, "\n")
	}

	sidebar := sidebarOf(130, 36)
	require.NotContains(tt, sidebar, "NEW ", "sidebar rows must not shout NEW")
	require.NotContains(tt, sidebar, "OLD ", "sidebar rows must not shout OLD")
	require.NotContains(tt, sidebar, "Feedback ·", "default Feedback kind should not clutter rows")
	require.Contains(tt, sidebar, "● Spell out package name")
	require.Contains(tt, sidebar, "L2 · outdated")
	require.Contains(tt, sidebar, "● Why drop the sh")
	require.Contains(tt, sidebar, "awaiting")
	require.Contains(tt, sidebar, "old L2 · outdated")
	require.Contains(tt, sidebar, "● Check fallback behavior")
	require.Contains(tt, sidebar, "↳ agent: Done:")
	require.Contains(tt, sidebar, "outdated")
	require.Contains(tt, sidebar, "○ Keeps size alig")
	require.Contains(tt, sidebar, "resolved")
	require.Contains(tt, sidebar, "L4 · explanation")

	// Adding a local draft reply switches status to pending and previews the draft reply.
	r, err = store.DraftReply(r.ID, betaID, localUser, "Please add a unit test too.")
	require.NoError(tt, err)
	a.apply(r)
	sidebarDraft := sidebarOf(130, 36)
	require.Contains(tt, sidebarDraft, "pending")
	require.Contains(tt, sidebarDraft, "↳ you: Please")

	// Every cell of a multi-message outdated row must remain clickable.
	b := uv.NewBuffer(130, 36)
	renderer := t.NewRenderer(b, 130, 36, t.NewFocusManager(), t.NewAnySignal[t.Focusable](nil), t.NewAnySignal[t.Widget](nil))
	renderer.Render(a)
	row := renderer.WidgetByID("review-entry-" + betaID)
	require.NotNil(tt, row)
	for y := row.Bounds.Y; y < row.Bounds.Y+row.Bounds.Height; y++ {
		for x := row.Bounds.X; x < row.Bounds.X+row.Bounds.Width; x++ {
			a.focusComment(expID)
			renderer.Render(a)
			hit := renderer.WidgetAt(x, y)
			require.NotNil(tt, hit)
			clickable, ok := hit.EventWidget.(t.Clickable)
			require.True(tt, ok, "reply row cell (%d, %d) must be clickable", x, y)
			clickable.OnClick(t.MouseEvent{Button: uv.MouseLeft, X: x, Y: y})
			require.Equal(tt, betaID, a.activeThread)
		}
	}

	// File groups are separated by a blank row, and the open file header carries the active bar.
	require.Contains(tt, sidebar, "▎alpha.go")
	alphaLines := strings.Split(sidebar, "\n")
	blankBeforeBeta := false
	for i := 1; i < len(alphaLines); i++ {
		if strings.Contains(alphaLines[i], "beta.go") && strings.TrimSpace(alphaLines[i-1]) == "" {
			blankBeforeBeta = true
			break
		}
	}
	require.True(tt, blankBeforeBeta, "file sections must be separated by a blank row:\n%s", sidebar)

	// Narrow width sheds right-pinned status/outdated words before crushing summaries or replies,
	// and never leaves a dangling middle-dot separator before the ellipsis.
	a.termWidth.Set(72)
	narrowSidebar := sidebarOf(72, 28)
	require.NotContains(tt, narrowSidebar, "old L2 · ")
	require.Contains(tt, narrowSidebar, "old L2…")
	require.Contains(tt, narrowSidebar, "↳ you:")
	require.Contains(tt, narrowSidebar, "● Why dro")
	require.Contains(tt, narrowSidebar, "○ Keeps s")
}

func TestFileRankUsesFirstOccurrence(tt *testing.T) {
	a := &Aside{workspace: &workspace{}}
	a.setFileOrder([]string{"z.go", "a.go", "z.go"})
	require.Equal(tt, 0, a.fileRank("z.go"))
	require.Equal(tt, 1, a.fileRank("a.go"))
	require.Equal(tt, 3, a.fileRank("hidden.go"))
}

func TestCommentOrderFollowsFileFilter(tt *testing.T) {
	a := manyFilesFixture(tt, 3)
	thread := func(id string, file, line int) ReviewThread {
		return ReviewThread{ID: id, Kind: "finding", Anchor: ReviewAnchor{Path: a.paths[file], Side: "new", Start: line, End: line}}
	}
	a.review.Threads = []ReviewThread{
		thread("third", 2, 1), thread("tie-a", 0, 2), thread("second", 1, 1), thread("first", 0, 1), thread("tie-b", 0, 2),
	}
	check := func(filter string, want ...string) {
		tt.Helper()
		a.filter.SetText(filter)
		a.onFilterChange()
		var got []string
		for _, thread := range a.commentThreads() {
			got = append(got, thread.ID)
		}
		require.Equal(tt, want, got)
	}
	check("0001", "second", "first", "tie-a", "tie-b", "third")
	check("0002", "third", "first", "tie-a", "tie-b", "second")
	check("missing", "first", "tie-a", "tie-b", "second", "third")
	check("", "first", "tie-a", "tie-b", "second", "third")
}

func BenchmarkCommentThreads(b *testing.B) {
	for _, tc := range []struct{ threads, files int }{{50, 100}, {250, 1000}, {500, 5000}} {
		b.Run(fmt.Sprintf("%dThreads/%dFiles", tc.threads, tc.files), func(b *testing.B) {
			a := &Aside{workspace: &workspace{review: &Review{}}, hideResolved: t.NewSignal(false)}
			paths := make([]string, tc.files)
			for i := range paths {
				paths[i] = fmt.Sprintf("src/package/file%05d.go", i)
			}
			a.setFileOrder(paths)
			rng := rand.New(rand.NewSource(9))
			for i := range tc.threads {
				path := paths[rng.Intn(tc.files)]
				if i%10 == 0 {
					path = fmt.Sprintf("filtered%03d.go", i)
				}
				line := rng.Intn(200) + 1
				a.review.Threads = append(a.review.Threads, ReviewThread{
					ID: fmt.Sprint(i), Kind: "finding", Submitted: true,
					Anchor: ReviewAnchor{Path: path, Side: "new", Start: line, End: line},
				})
			}
			b.ReportAllocs()
			for b.Loop() {
				a.commentThreads()
			}
		})
	}
}
