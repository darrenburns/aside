package app

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	uv "github.com/darrenburns/ultraviolet"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func publishSampleWalkthrough(tt *testing.T, store ReviewStore, r *Review) *Review {
	tt.Helper()
	// Intentional non-alphabetical, interleaved order: beta:4 -> alpha:2 (finding) -> beta:2.
	r, err := store.PublishWalkthrough(r.ID, "claude", &WalkthroughInput{
		Key:     "round-1-walkthrough",
		Title:   "Beta & Alpha bug trace",
		Summary: "Follow `Size` in `beta.go` into the `Name` bug in `alpha.go`, then check the comment in `beta.go`.",
	}, []AnnotationInput{
		{Key: "step-beta-size", Title: "Beta size constant", Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 4, End: 4, Body: "Starts with the size constant in beta."},
		{Key: "step-alpha-bug", Title: "Alpha rename defect", Snapshot: r.Current, Path: "alpha.go", Old: &LineRange{2, 2}, New: &LineRange{2, 2}, Kind: "finding", Body: "Changing `a` to `alpha` breaks callers expecting single-letter codes."},
		{Key: "step-beta-comment", Title: "Beta doc comment", Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 2, End: 2, Kind: "explanation", Body: "Documents the new beta module."},
	}, true)
	require.NoError(tt, err)
	return r
}

func TestWalkthroughPublishValidationAndIdempotency(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)

	r = publishSampleWalkthrough(tt, store, r)
	require.Len(tt, r.Walkthroughs, 1)
	require.Len(tt, r.Threads, 3)
	// First annotation omitted Kind -> defaulted to "explanation".
	require.Equal(tt, "explanation", r.Threads[0].Kind)
	require.Equal(tt, "finding", r.Threads[1].Kind)
	require.Equal(tt, "explanation", r.Threads[2].Kind)

	wt := r.Walkthroughs[0]
	require.Equal(tt, r.Current, wt.Snapshot)
	require.Equal(tt, "Beta & Alpha bug trace", wt.Title)
	require.Equal(tt, []WalkthroughStep{
		{ThreadID: r.Threads[0].ID, Title: "Beta size constant"},
		{ThreadID: r.Threads[1].ID, Title: "Alpha rename defect"},
		{ThreadID: r.Threads[2].ID, Title: "Beta doc comment"},
	}, wt.Steps)

	// Retrying the exact same walkthrough is idempotent.
	r = publishSampleWalkthrough(tt, store, r)
	require.Len(tt, r.Walkthroughs, 1)
	require.Len(tt, r.Threads, 3)

	// Reusing the same walkthrough key with different content fails atomically.
	_, err = store.PublishWalkthrough(r.ID, "claude", &WalkthroughInput{
		Key:   "round-1-walkthrough",
		Title: "Different title",
	}, []AnnotationInput{
		{Key: "step-beta-size", Title: "Beta size constant", Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 4, End: 4, Body: "Starts with the size constant in beta."},
	}, true)
	require.ErrorContains(tt, err, "different content")

	// Draft walkthroughs are rejected.
	_, err = store.PublishWalkthrough(r.ID, "claude", &WalkthroughInput{Key: "draft-wt"}, []AnnotationInput{
		{Key: "k-draft", Snapshot: r.Current, Path: "alpha.go", Side: "new", Start: 2, End: 2, Body: "Body"},
	}, false)
	require.Error(tt, err)

	// Empty key, multiline title, duplicate keys in one walkthrough, and mixed snapshots are rejected.
	_, err = store.PublishWalkthrough(r.ID, "claude", &WalkthroughInput{Key: ""}, []AnnotationInput{
		{Key: "k1", Snapshot: r.Current, Path: "alpha.go", Side: "new", Start: 2, End: 2, Body: "Body"},
	}, true)
	require.Error(tt, err)

	_, err = store.PublishWalkthrough(r.ID, "claude", &WalkthroughInput{Key: "bad-title", Title: "Line 1\nLine 2"}, []AnnotationInput{
		{Key: "k1", Snapshot: r.Current, Path: "alpha.go", Side: "new", Start: 2, End: 2, Body: "Body"},
	}, true)
	require.Error(tt, err)

	_, err = store.PublishWalkthrough(r.ID, "claude", &WalkthroughInput{Key: "dup-steps"}, []AnnotationInput{
		{Key: "dup-k", Snapshot: r.Current, Path: "alpha.go", Side: "new", Start: 2, End: 2, Body: "Same"},
		{Key: "dup-k", Snapshot: r.Current, Path: "alpha.go", Side: "new", Start: 2, End: 2, Body: "Same"},
	}, true)
	require.ErrorContains(tt, err, "distinct keys")

	// Add a second snapshot and verify mixed-snapshot walkthrough fails atomically.
	snap1 := r.Current
	r2Diff := strings.ReplaceAll(twoFileFixture, "const Size = 2", "const Size = 3")
	r, err = store.Open(r.Repo, r.Title, r.Source, ReviewSnapshot{Diff: r2Diff, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	snap2 := r.Current
	require.NotEqual(tt, snap1, snap2)

	_, err = store.PublishWalkthrough(r.ID, "claude", &WalkthroughInput{Key: "mixed-snaps"}, []AnnotationInput{
		{Key: "mix-1", Snapshot: snap1, Path: "alpha.go", Side: "new", Start: 2, End: 2, Body: "Snap 1"},
		{Key: "mix-2", Snapshot: snap2, Path: "beta.go", Side: "new", Start: 4, End: 4, Body: "Snap 2"},
	}, true)
	require.ErrorContains(tt, err, "same snapshot")

	// Atomic rollback check: none of the failed attempts mutated the review.
	loaded, err := store.Read(r.ID)
	require.NoError(tt, err)
	require.Len(tt, loaded.Walkthroughs, 1)
	require.Len(tt, loaded.Threads, 3)

	// Corrupt walkthrough referencing an unknown thread fails parseReview.
	corrupt := *loaded
	corrupt.Walkthroughs = []ReviewWalkthrough{{
		ID:       digest("bad-wt"),
		Key:      "bad",
		Snapshot: snap2,
		Author:   "claude",
		Steps:    []WalkthroughStep{{ThreadID: digest("missing-thread")}},
	}}
	raw, err := json.Marshal(&corrupt)
	require.NoError(tt, err)
	path, err := store.path(r.ID)
	require.NoError(tt, err)
	require.NoError(tt, os.WriteFile(path, raw, 0600))
	_, err = store.Read(r.ID)
	require.Error(tt, err)
}

func TestWalkthroughMCPAndCLIAndFeedbackFiltering(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)

	ctx := context.Background()
	server := newMCPServer(store, mcpScope{repo: r.Repo, bound: true})
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	s, c := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, s, nil)
	require.NoError(tt, err)
	defer ss.Close()
	cs, err := client.Connect(ctx, c, nil)
	require.NoError(tt, err)
	defer cs.Close()

	call := func(name string, input ReviewRequest) *mcp.CallToolResult {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: input})
		require.NoError(tt, err)
		return res
	}

	pub := call("aside_publish", ReviewRequest{
		ID:     r.ID,
		Author: "claude",
		Walkthrough: &WalkthroughInput{
			Key:     "mcp-guide",
			Title:   "MCP guided tour",
			Summary: "Two steps.",
		},
		Annotations: []AnnotationInput{
			{Key: "exp-1", Title: "Beta intro", Snapshot: r.Current, Path: "beta.go", Side: "new", Start: 2, End: 2, Kind: "explanation", Body: "Untouched explanation stop."},
			{Key: "find-1", Title: "Alpha defect", Snapshot: r.Current, Path: "alpha.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Actionable finding stop."},
		},
	})
	require.False(tt, pub.IsError)

	// aside_feedback excludes untouched explanation walkthrough stops, but keeps finding stops.
	fb := call("aside_feedback", ReviewRequest{ID: r.ID})
	require.False(tt, fb.IsError)
	var fbRes FeedbackResult
	require.NoError(tt, json.Unmarshal([]byte(fb.Content[0].(*mcp.TextContent).Text), &fbRes))
	require.Len(tt, fbRes.Threads, 1)
	require.Equal(tt, "Actionable finding stop.", fbRes.Threads[0].Messages[0].Body)
	require.NotContains(tt, fbRes.Markdown, "Untouched explanation stop.")

	// A local draft reply on the explanation stop must still stay private.
	loaded, err := store.Read(r.ID)
	require.NoError(tt, err)
	expID := loaded.Threads[0].ID
	_, err = store.DraftReply(r.ID, expID, localUser, "Private question?")
	require.NoError(tt, err)

	fb = call("aside_feedback", ReviewRequest{ID: r.ID})
	require.NoError(tt, json.Unmarshal([]byte(fb.Content[0].(*mcp.TextContent).Text), &fbRes))
	require.Len(tt, fbRes.Threads, 1, "draft reply must stay excluded until submitted")

	// Submitting the reply promotes the explanation stop into feedback with full context.
	_, err = store.Submit(r.ID)
	require.NoError(tt, err)

	fb = call("aside_feedback", ReviewRequest{ID: r.ID})
	require.NoError(tt, json.Unmarshal([]byte(fb.Content[0].(*mcp.TextContent).Text), &fbRes))
	require.Len(tt, fbRes.Threads, 2)
	require.Contains(tt, fbRes.Markdown, "Untouched explanation stop.")
	require.Contains(tt, fbRes.Markdown, "Private question?")

	// CLI publish with walkthrough also works end-to-end.
	repo := fixtureRepo(tt)
	cliStore := ReviewStore{Dir: tt.TempDir()}
	var out strings.Builder
	require.NoError(tt, runReviewCLI(cliStore, []string{"open", "--repo", repo}, strings.NewReader(""), &out, &out))
	var cliRev Review
	require.NoError(tt, json.Unmarshal([]byte(out.String()), &cliRev))
	req := ReviewRequest{
		ID:     cliRev.ID,
		Author: "claude",
		Walkthrough: &WalkthroughInput{
			Key:   "cli-guide",
			Title: "CLI tour",
		},
		Annotations: []AnnotationInput{
			{Key: "cli-s1", Title: "Greeting change", Snapshot: cliRev.Current, Path: "main.go", Side: "new", Start: 4, End: 5, Kind: "explanation", Body: "Explains the new greeting."},
		},
	}
	payload, err := json.Marshal(req)
	require.NoError(tt, err)
	out.Reset()
	require.NoError(tt, runReviewCLI(cliStore, []string{"publish", "--repo", repo}, strings.NewReader(string(payload)), &out, &out))
	cliLoaded, err := cliStore.Read(cliRev.ID)
	require.NoError(tt, err)
	require.Len(tt, cliLoaded.Walkthroughs, 1)
	require.Equal(tt, "CLI tour", cliLoaded.Walkthroughs[0].Title)
}

func TestWalkthroughTabbedNavigatorOrderAndNoAutovisit(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r = publishSampleWalkthrough(tt, store, r)

	a := NewAside(store, r, DefaultAsideInitialState())
	require.Equal(tt, navTabWalkthrough, a.navTab)
	require.True(tt, a.walkthroughVisible())

	// Navigator items follow exact walkthrough narrative order: beta:4 -> alpha:2 -> beta:2.
	items := a.reviewList.GetItems()
	require.Len(tt, items, 3)
	require.Equal(tt, []string{r.Threads[0].ID, r.Threads[1].ID, r.Threads[2].ID}, []string{items[0].ID, items[1].ID, items[2].ID})

	// revealUnread lands on Step 1 (beta.go:4) rather than alpha.go.
	require.True(tt, a.revealUnread(0))
	require.Equal(tt, "beta.go", a.active)
	require.Equal(tt, r.Threads[0].ID, a.activeThread)

	// Stepping through all 3 stops with ] never auto-marks steps done (no autovisit).
	a.nextThread(1)
	require.Equal(tt, "alpha.go", a.active)
	require.Equal(tt, r.Threads[1].ID, a.activeThread)
	a.nextThread(1)
	require.Equal(tt, "beta.go", a.active)
	require.Equal(tt, r.Threads[2].ID, a.activeThread)
	done, total := a.walkthroughProgress(a.activeWalkthrough())
	require.Equal(tt, 0, done, "visiting steps must never auto-mark them done")
	require.Equal(tt, 3, total)

	// Explicitly marking Step 1 done (x) checks it off, collapses its card, leaves shared thread Status "open", and persists.
	a.nextThread(1) // wraps back to Step 1
	require.Equal(tt, r.Threads[0].ID, a.activeThread)
	a.resolveOrDiscard()
	done, total = a.walkthroughProgress(a.activeWalkthrough())
	require.Equal(tt, 1, done)
	require.Equal(tt, 3, total)
	require.True(tt, a.isThreadCollapsed(r.Threads[0]))
	stored, err := store.Read(r.ID)
	require.NoError(tt, err)
	require.Equal(tt, "open", stored.Threads[0].Status, "local guide check-off must not mutate shared thread status")

	reopened := NewAside(store, stored, DefaultAsideInitialState())
	done, total = reopened.walkthroughProgress(reopened.activeWalkthrough())
	require.Equal(tt, 1, done, "explicit step check-off persists across sessions")
	require.Equal(tt, 3, total)

	// Pressing x again unmarks Step 1.
	a.resolveOrDiscard()
	done, _ = a.walkthroughProgress(a.activeWalkthrough())
	require.Equal(tt, 0, done)
	require.False(tt, a.isThreadCollapsed(r.Threads[0]))

	// Pressing x on Step 2 (a finding) resolves it in the review store and increments walkthrough progress.
	a.nextThread(1)
	require.Equal(tt, r.Threads[1].ID, a.activeThread)
	a.resolveOrDiscard()
	require.Equal(tt, "resolved", a.review.Threads[1].Status)
	done, _ = a.walkthroughProgress(a.activeWalkthrough())
	require.Equal(tt, 1, done)

	// Comments tab contains ONLY the finding (Step 2), not untouched explanation stops.
	a.toggleNavTab()
	require.Equal(tt, navTabComments, a.navTab)
	commentItems := a.reviewList.GetItems()
	require.Len(tt, commentItems, 1)
	require.Equal(tt, r.Threads[1].ID, commentItems[0].ID)

	// Clicking the Walkthrough and Comments tabs via mouse switches between them.
	b := uv.NewBuffer(120, 34)
	renderer := t.NewRenderer(b, 120, 34, t.NewFocusManager(), t.NewAnySignal[t.Focusable](nil), t.NewAnySignal[t.Widget](nil))
	renderer.Render(a)
	wtTab := renderer.WidgetByID(walkthroughTabID)
	require.NotNil(tt, wtTab)
	wtTab.EventWidget.(t.Clickable).OnClick(t.MouseEvent{Button: uv.MouseLeft})
	require.Equal(tt, navTabWalkthrough, a.navTab)

	renderer.Render(a)
	cmTab := renderer.WidgetByID(commentsTabID)
	require.NotNil(tt, cmTab)
	cmTab.EventWidget.(t.Clickable).OnClick(t.MouseEvent{Button: uv.MouseLeft})
	require.Equal(tt, navTabComments, a.navTab)
}

func TestWalkthroughReplyPromotesToCommentsAndSurvivesHide(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r = publishSampleWalkthrough(tt, store, r)

	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("beta.go")
	// Initially beta.go shows both untouched explanation stops (Step 1 and Step 3).
	countThreadCards := func() []string {
		var ids []string
		for _, sec := range a.sections {
			if sec.Thread != nil {
				ids = append(ids, sec.Thread.ID)
			}
		}
		return ids
	}
	require.Len(tt, countThreadCards(), 2)
	require.Len(tt, a.commentRanges(), 2)
	// File comment badge excludes untouched explanation stops on beta.go, counts finding on alpha.go.
	counts := a.fileCommentCounts()
	require.Equal(tt, 0, counts["beta.go"].open+counts["beta.go"].draft)
	require.Equal(tt, 1, counts["alpha.go"].open)

	// User replies on Step 1 (beta.go:4) -> immediately promoted into Comments and file counts.
	r, err = store.DraftReply(r.ID, r.Threads[0].ID, localUser, "Should Size be configurable?")
	require.NoError(tt, err)
	a.apply(r)

	counts = a.fileCommentCounts()
	require.Equal(tt, 1, counts["beta.go"].open)
	cmThreads := a.commentThreads()
	require.Len(tt, cmThreads, 2, "Comments now contains Step 1 (replied) and Step 2 (finding)")

	// Hiding the walkthrough hides untouched Step 3 from beta.go's inline diff and gutter rails,
	// while keeping replied Step 1 and finding Step 2 visible.
	a.hideWalkthrough()
	require.True(tt, a.walkthroughHidden)
	require.Equal(tt, navTabComments, a.navTab)
	require.Equal(tt, []string{r.Threads[0].ID}, countThreadCards(), "only the replied step stays inline in beta.go")
	require.Len(tt, a.commentRanges(), 1)

	a.selectFile("alpha.go")
	require.Equal(tt, []string{r.Threads[1].ID}, countThreadCards(), "finding step stays inline in alpha.go even when walkthrough is hidden")

	// Hidden state persists across restart.
	reopened := NewAside(store, r, DefaultAsideInitialState())
	require.True(tt, reopened.walkthroughHidden)
	require.Equal(tt, navTabComments, reopened.navTab)

	// Restoring the walkthrough via Walkthrough tab brings Step 3 back inline.
	a.selectFile("beta.go")
	a.setNavTab(navTabWalkthrough)
	require.False(tt, a.walkthroughHidden)
	require.Len(tt, countThreadCards(), 2)
	require.Len(tt, a.commentRanges(), 2)
}

func TestWalkthroughMultiRoundAndMultipleWalkthroughs(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	snap1 := r.Current
	r = publishSampleWalkthrough(tt, store, r)
	wt1 := r.Walkthroughs[0]

	a := NewAside(store, r, DefaultAsideInitialState())
	// Reply on Step 1 and submit feedback (marking snap1 as reviewed).
	r, err = store.DraftReply(r.ID, r.Threads[0].ID, localUser, "Please bump Size to 3.")
	require.NoError(tt, err)
	a.apply(r)
	a.copyFeedback = func(string) error { return nil }
	a.exportFeedback()

	// Round 2 arrives WITHOUT a new walkthrough: since snap1 was already reviewed, wt1 auto-folds.
	r2Diff := strings.ReplaceAll(twoFileFixture, "const Size = 2", "const Size = 3")
	r, err = store.Open(r.Repo, r.Title, r.Source, ReviewSnapshot{Diff: r2Diff, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	snap2 := r.Current
	require.NotEqual(tt, snap1, snap2)
	a.apply(r)
	require.True(tt, a.walkthroughHidden, "reviewed Round 1 walkthrough auto-folds on Round 2")
	require.Equal(tt, navTabComments, a.navTab)
	// Untouched Round 1 explanation (Step 3) is hidden from beta.go; replied Step 1 stays visible.
	a.selectFile("beta.go")
	var betaCardIDs []string
	for _, sec := range a.sections {
		if sec.Thread != nil {
			betaCardIDs = append(betaCardIDs, sec.Thread.ID)
		}
	}
	require.Equal(tt, []string{r.Threads[0].ID}, betaCardIDs)
	require.Len(tt, a.commentThreads(), 2, "Comments tab keeps replied Step 1 and finding Step 2")

	// Round 2 publishes a NEW walkthrough (wt2) -> auto-activates cleanly with 1/2, 2/2 numbering.
	r, err = store.PublishWalkthrough(r.ID, "claude", &WalkthroughInput{
		Key:     "round-2-walkthrough",
		Title:   "Round 2 fixes",
		Summary: "Updated Size to 3.",
	}, []AnnotationInput{
		{Key: "r2-size", Title: "Updated Size constant", Snapshot: snap2, Path: "beta.go", Side: "new", Start: 4, End: 4, Kind: "explanation", Body: "Bumped Size from 2 to 3 as requested."},
		{Key: "r2-alpha", Title: "Alpha unchanged check", Snapshot: snap2, Path: "alpha.go", Side: "new", Start: 2, End: 2, Kind: "explanation", Body: "Confirmed alpha behavior."},
	}, true)
	require.NoError(tt, err)
	wt2 := r.Walkthroughs[1]
	a.apply(r)

	require.Equal(tt, wt2.ID, a.activeWalkthroughID)
	require.False(tt, a.walkthroughHidden)
	require.Equal(tt, navTabWalkthrough, a.navTab)
	require.Len(tt, a.reviewList.GetItems(), 2, "new walkthrough has clean 2-step sequence without Round 1 collisions")
	require.Equal(tt, r.Threads[3].ID, a.reviewList.GetItems()[0].ID)

	// Walkthrough picker lists newest first and can switch back to Round 1's walkthrough.
	pickerItems := a.walkthroughItems()
	require.Len(tt, pickerItems, 2)
	require.Equal(tt, "Round 2 fixes", pickerItems[0].Label)
	require.Equal(tt, "Beta & Alpha bug trace", pickerItems[1].Label)

	a.selectWalkthrough(wt1.ID)
	require.Equal(tt, wt1.ID, a.activeWalkthroughID)
	require.False(tt, a.walkthroughHidden)
	require.Len(tt, a.reviewList.GetItems(), 3)

	// Unreviewed snapshot case: if user NEVER reviewed snap1 and snap2 arrives without a new walkthrough,
	// wt1 stays visible (marked Outdated) so nothing vanishes before being read.
	store2 := ReviewStore{Dir: tt.TempDir()}
	u, err := store2.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	u = publishSampleWalkthrough(tt, store2, u)
	au := NewAside(store2, u, DefaultAsideInitialState())
	u, err = store2.Open(u.Repo, u.Title, u.Source, ReviewSnapshot{Diff: r2Diff, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	au.apply(u)
	require.False(tt, au.walkthroughHidden, "unreviewed earlier walkthrough stays visible until read or dismissed")
	require.Equal(tt, navTabWalkthrough, au.navTab)
}

func TestWalkthroughOverviewAndCardsRender(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r = publishSampleWalkthrough(tt, store, r)

	a := NewAside(store, r, DefaultAsideInitialState())
	// Start on Review Overview: renders walkthrough summary, step list, and Start walkthrough button.
	overview := t.RenderToPlainString(a, 120, 36)
	require.Contains(tt, overview, "Start walkthrough")
	require.Contains(tt, overview, "Beta & Alpha bug trace")
	require.Contains(tt, overview, "Beta size constant")
	require.Contains(tt, overview, "Alpha rename defect")

	// Start walkthrough lands on Step 1 in beta.go with Step 1/3 card header and [/] step 1/3 in footer.
	a.startWalkthrough()
	require.Equal(tt, "beta.go", a.active)
	require.Equal(tt, r.Threads[0].ID, a.activeThread)
	diffScreen := t.RenderToPlainString(a, 120, 36)
	require.Contains(tt, diffScreen, "Step 1/3")
	require.Contains(tt, diffScreen, "Beta size constant")
	require.Contains(tt, diffScreen, "[/] step 1/3")
	require.Contains(tt, diffScreen, "Mark done")

	// Step 2 (finding) shows Finding badge and Resolve action.
	a.nextThread(1)
	findingScreen := t.RenderToPlainString(a, 120, 36)
	require.Contains(tt, findingScreen, "Step 2/3")
	require.Contains(tt, findingScreen, "Finding")
	require.Contains(tt, findingScreen, "[/] step 2/3")

	// Narrow width compacts both tabs gracefully so neither gets clipped off.
	narrowScreen := t.RenderToPlainString(a, 65, 24)
	require.Contains(tt, narrowScreen, "G 0/3")
	require.Contains(tt, narrowScreen, "C 1")
}

func TestWalkthroughTabUnderlineAnimation(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "")
	t.SetTheme(t.ThemeNameObsidianTide)
	theme, ok := t.GetTheme(t.ThemeNameObsidianTide)
	require.True(tt, ok)

	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r = publishSampleWalkthrough(tt, store, r)

	a := NewAside(store, r, DefaultAsideInitialState())
	p := t.NewPilot(tt, a, 120, 34)

	wtBounds, ok := p.Bounds(walkthroughTabID)
	require.True(tt, ok)
	cmBounds, ok := p.Bounds(commentsTabID)
	require.True(tt, ok)
	require.Equal(tt, wtBounds.Y, cmBounds.Y)
	trackY := wtBounds.Y + 1

	fgAt := func(x, y int) t.Color {
		cell := p.Buffer().CellAt(x, y)
		require.NotNil(tt, cell)
		require.Equal(tt, "━", cell.Content)
		return t.FromANSI(cell.Style.Fg)
	}

	// Initially settled under Walkthrough.
	require.Equal(tt, theme.Primary, fgAt(wtBounds.X, trackY))
	require.Equal(tt, theme.Primary, fgAt(wtBounds.X+wtBounds.Width-1, trackY))
	require.Equal(tt, theme.Border, fgAt(cmBounds.X, trackY))

	// Click Comments tab: underline animates across the gap with paint-only frames.
	p.Click(commentsTabID)
	require.Equal(tt, navTabComments, a.navTab)
	require.True(tt, p.HasActiveAnimations())

	p.Advance(110 * time.Millisecond)
	require.Equal(tt, 0, p.Stats().BuildCount)
	require.Equal(tt, 0, p.Stats().LayoutCount)
	// Mid-flight, the elastic underline covers the gap between tabs.
	require.Equal(tt, theme.Primary, fgAt(wtBounds.X+wtBounds.Width, trackY))

	p.Advance(time.Second)
	require.False(tt, p.HasActiveAnimations())
	require.Equal(tt, theme.Border, fgAt(wtBounds.X, trackY))
	require.Equal(tt, theme.Primary, fgAt(cmBounds.X, trackY))
	require.Equal(tt, theme.Primary, fgAt(cmBounds.X+cmBounds.Width-1, trackY))

	// Tab positions stay stationary across selection changes.
	wtAfter, ok := p.Bounds(walkthroughTabID)
	require.True(tt, ok)
	cmAfter, ok := p.Bounds(commentsTabID)
	require.True(tt, ok)
	require.Equal(tt, wtBounds, wtAfter)
	require.Equal(tt, cmBounds, cmAfter)

	// Switch back to Walkthrough via click.
	p.Click(walkthroughTabID)
	require.Equal(tt, navTabWalkthrough, a.navTab)
	require.True(tt, p.HasActiveAnimations())
	p.Advance(time.Second)
	require.False(tt, p.HasActiveAnimations())
	require.Equal(tt, theme.Primary, fgAt(wtBounds.X, trackY))
	require.Equal(tt, theme.Border, fgAt(cmBounds.X, trackY))
}

func TestWalkthroughTabUnderlineReducedMotion(tt *testing.T) {
	tt.Setenv("ASIDE_REDUCED_MOTION", "1")
	t.SetTheme(t.ThemeNameObsidianTide)
	theme, ok := t.GetTheme(t.ThemeNameObsidianTide)
	require.True(tt, ok)

	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r = publishSampleWalkthrough(tt, store, r)

	a := NewAside(store, r, DefaultAsideInitialState())
	p := t.NewPilot(tt, a, 120, 34)

	wtBounds, ok := p.Bounds(walkthroughTabID)
	require.True(tt, ok)
	cmBounds, ok := p.Bounds(commentsTabID)
	require.True(tt, ok)
	trackY := wtBounds.Y + 1

	p.Click(commentsTabID)
	require.Equal(tt, navTabComments, a.navTab)
	require.False(tt, p.HasActiveAnimations())
	require.Equal(tt, theme.Border, t.FromANSI(p.Buffer().CellAt(wtBounds.X, trackY).Style.Fg))
	require.Equal(tt, theme.Primary, t.FromANSI(p.Buffer().CellAt(cmBounds.X, trackY).Style.Fg))
}
