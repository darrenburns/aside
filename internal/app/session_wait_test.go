package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func startSessionWait(t *testing.T, store ReviewStore, repo, session string) <-chan waitOutcome {
	t.Helper()
	done := make(chan waitOutcome, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	go func() {
		result, err := waitForRequest(ctx, store, repo, ReviewRequest{Session: session}, testPoll)
		done <- waitOutcome{result, err}
	}()
	return done
}

func sessionDraft(t *testing.T, store ReviewStore, r *Review, body string) *Review {
	t.Helper()
	saved, err := store.Publish(r.ID, localUser, []AnnotationInput{{
		Key: body, Snapshot: r.Current, Path: "a.go", Side: "file", Kind: "feedback", Body: body,
	}}, false)
	require.NoError(t, err)
	return saved
}

func TestSessionWaitFollowsSetAndOnlyWakesTheSelectedAgent(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	r1 := seedTestPRReview(t, store, "", 11, "OPEN")
	r2 := seedTestPRReview(t, store, "", 22, "OPEN")
	r3 := seedTestPRReview(t, store, "", 33, "OPEN")
	show := func(agent string, r *Review, set ...string) {
		out := showReviewInUI(t.Context(), store, r, ShowOptions{Host: noneHost{}, Session: agent, ReviewSet: set})
		require.Equal(t, "pending", out.Action)
	}
	show("alice", r1)
	show("bob", r2)
	a := startSessionWait(t, store, "", "alice")
	b := startSessionWait(t, store, "", "bob")
	waiting := func(r *Review, session string) bool {
		return store.HasActiveWaiter(waiterID(r.ID, session))
	}
	require.Eventually(t, func() bool { return waiting(r1, "alice") && waiting(r2, "bob") }, time.Second, testPoll)
	require.False(t, waiting(r2, "alice"))
	show("alice", r3, r3.ID, r2.ID)
	require.Eventually(t, func() bool { return !waiting(r1, "alice") && waiting(r2, "alice") && waiting(r3, "alice") }, time.Second, testPoll)
	sessionDraft(t, store, r1, "old stack")
	_, err := store.submitToSession(r1.ID, "alice")
	require.NoError(t, err)
	r2 = sessionDraft(t, store, r2, "only alice")
	requireStillWaiting(t, a, "draft on new PR or submit on removed PR")
	ui := NewAside(store, r2, DefaultAsideInitialState())
	ui.host = noneHost{}
	ui.session = "alice"
	ui.copyFeedback = func(string) error { return nil }
	require.NoError(t, store.SaveReviewOwner(r2.ID, "hc", "stale"))
	require.True(t, ui.wakeTarget().forReview(r2.ID).owner.Empty())
	ui.exportFeedback()
	result := requireWoken(t, a)
	require.Equal(t, r2.ID, result.ID)
	require.Len(t, result.Threads, 1)
	require.Contains(t, result.Markdown, "only alice")
	require.Empty(t, result.Threads[0].FeedbackSession)
	require.NotContains(t, ui.status.Peek(), "copied")
	require.False(t, waiting(r2, "alice"))
	require.True(t, waiting(r2, "bob"))
	requireStillWaiting(t, b, "another agent's feedback on the same PR")
	_, err = store.Reply(r2.ID, result.Threads[0].ID, "agent", "Done")
	require.NoError(t, err)
	requireStillWaiting(t, b, "agent reply")
	sessionDraft(t, store, r2, "only bob")
	_, err = store.submitToSession(r2.ID, "bob")
	require.NoError(t, err)
	result = requireWoken(t, b)
	require.Contains(t, result.Markdown, "only bob")
	require.NotContains(t, result.Markdown, "only alice")
	for _, agent := range []string{"alice", "bob"} {
		got, err := reviewOperation(store, "", "feedback", ReviewRequest{Session: agent, ID: r2.ID})
		require.NoError(t, err)
		batch := got.(FeedbackResult)
		require.Len(t, batch.Threads, 1)
		require.Contains(t, batch.Markdown, "only "+agent)
	}
	// These are delivery preferences. An explicit read still sees both
	// submitted threads, without leaking private session metadata.
	view, err := reviewOperation(store, "", "read", ReviewRequest{ID: r2.ID})
	require.NoError(t, err)
	data, err := json.Marshal(view)
	require.NoError(t, err)
	require.NotContains(t, string(data), "feedback_session")
	require.Contains(t, string(data), "only alice")
	require.Contains(t, string(data), "only bob")
}

func TestSessionWaitAndFeedbackRespectRepositoryScope(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	repo := fixtureRepo(t)
	other := fixtureRepo(t)
	r1 := seedTestPRReview(t, store, repo, 31, "OPEN")
	r2 := seedTestPRReview(t, store, other, 32, "OPEN")
	unrelated := seedTestPRReview(t, store, repo, 33, "OPEN")
	res := showReviewInUI(t.Context(), store, r2, ShowOptions{Host: noneHost{}, Session: "one", ReviewSet: []string{r2.ID, r1.ID}})
	require.Equal(t, "pending", res.Action)
	wait := startSessionWait(t, store, repo, "one")
	require.Eventually(t, func() bool { return store.HasActiveWaiter(waiterID(r1.ID, "one")) }, time.Second, testPoll)
	require.False(t, store.HasActiveWaiter(waiterID(r2.ID, "one")))
	for _, outside := range []*Review{r2, unrelated} {
		sessionDraft(t, store, outside, "outside")
		_, err := store.Submit(outside.ID)
		require.NoError(t, err)
	}
	requireStillWaiting(t, wait, "different repo or review outside the stack")
	sessionDraft(t, store, r1, "intended")
	_, err := store.submitToSession(r1.ID, "one")
	require.NoError(t, err)
	require.Equal(t, r1.ID, requireWoken(t, wait).ID)
	got, err := mcpWait(t.Context(), store, repo, ReviewRequest{Session: "one", Timeout: 1})
	require.NoError(t, err)
	require.Equal(t, r1.ID, got.ID)
	require.NotContains(t, got.Markdown, "outside")
	_, err = mcpWait(t.Context(), store, repo, ReviewRequest{Session: "one", Since: 1})
	require.ErrorContains(t, err, "each review")
	_, err = mcpWait(t.Context(), store, fixtureRepo(t), ReviewRequest{Session: "one", Timeout: 1})
	require.ErrorContains(t, err, "no reviews")
	_, err = mcpWait(t.Context(), store, repo, ReviewRequest{Session: "../bad", Timeout: 1})
	require.ErrorContains(t, err, "invalid agent session")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "one")
	for _, op := range []string{"wait", "feedback"} {
		var out bytes.Buffer
		err = runReviewCLI(store, []string{op, "--repo", repo, "--session", "one", "--format", "markdown", "--timeout", "1s"}, nil, &out, io.Discard)
		require.NoError(t, err)
		require.Contains(t, out.String(), "intended")
		require.NotContains(t, out.String(), "outside")
	}
	_, err = store.Submit(unrelated.ID)
	require.NoError(t, err)
	selected, err := reviewOperation(store, repo, "read", ReviewRequest{})
	require.NoError(t, err)
	require.Equal(t, r1.ID, selected.(*Review).ID)
}
