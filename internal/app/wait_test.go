package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

const testPoll = 5 * time.Millisecond

func TestHasActiveWaiterReapsStalePID(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	id := digest("waiting")
	require.NoError(t, os.MkdirAll(store.waitersDir(), 0700))
	path := filepath.Join(store.waitersDir(), id+"-2147483647.pid")
	require.NoError(t, os.WriteFile(path, []byte("2147483647"), 0600))
	require.False(t, store.HasActiveWaiter(id))
	require.NoFileExists(t, path)
}

type waitOutcome struct {
	result FeedbackResult
	err    error
}

// startWait runs waitForFeedback in the background, as an agent's shell would.
func startWait(t *testing.T, store ReviewStore, r *Review, since int) (<-chan waitOutcome, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	done := make(chan waitOutcome, 1)
	go func() {
		result, err := waitForFeedback(ctx, store, r.Repo, r.ID, since, testPoll)
		done <- waitOutcome{result, err}
	}()
	t.Cleanup(cancel)
	return done, cancel
}

func requireStillWaiting(t *testing.T, done <-chan waitOutcome, why string) {
	t.Helper()
	select {
	case outcome := <-done:
		t.Fatalf("wait ended early (%s): %+v", why, outcome)
	case <-time.After(60 * time.Millisecond):
	}
}

func requireWoken(t *testing.T, done <-chan waitOutcome) FeedbackResult {
	t.Helper()
	select {
	case outcome := <-done:
		require.NoError(t, outcome.err)
		return outcome.result
	case <-time.After(3 * time.Second):
		t.Fatal("wait did not return")
	}
	return FeedbackResult{}
}

func TestWaitWakesOnUserReplyButNotAgentActivity(t *testing.T) {
	store, r := newTestReview(t)
	r, err := store.Publish(r.ID, "review-agent", []AnnotationInput{annotation(r, "finding")}, true)
	require.NoError(t, err)
	thread := r.Threads[0].ID
	done, _ := startWait(t, store, r, r.Revision)

	_, err = store.Reply(r.ID, thread, "review-agent", "Also check tabs.")
	require.NoError(t, err)
	r, err = store.SetStatus(r.ID, thread, "addressed", "review-agent")
	require.NoError(t, err)
	requireStillWaiting(t, done, "agent reply and status change")

	r, err = store.Reply(r.ID, thread, localUser, "Please use strings.Fields.")
	require.NoError(t, err)
	result := requireWoken(t, done)
	require.Equal(t, r.Revision, result.Revision)
	require.Len(t, result.Threads, 1)
	require.Equal(t, localUser, result.Threads[0].UpdatedBy)
	require.Contains(t, result.Markdown, "Please use strings.Fields.")
	require.Contains(t, result.Markdown, "Revision: ")
}

func TestWaitIgnoresDraftsAndResolvedThreads(t *testing.T) {
	store, r := newTestReview(t)
	r, err := store.Publish(r.ID, "review-agent", []AnnotationInput{annotation(r, "finding")}, true)
	require.NoError(t, err)
	done, _ := startWait(t, store, r, r.Revision)

	_, err = store.SetStatus(r.ID, r.Threads[0].ID, "resolved", localUser)
	require.NoError(t, err)
	draft := annotation(r, "draft")
	draft.Kind = "feedback"
	r, err = store.Publish(r.ID, localUser, []AnnotationInput{draft}, false)
	require.NoError(t, err)
	r, err = store.EditDraft(r.ID, r.Threads[1].ID, "Edited privately")
	require.NoError(t, err)
	requireStillWaiting(t, done, "resolve, draft and draft edit")

	r, err = store.Submit(r.ID)
	require.NoError(t, err)
	result := requireWoken(t, done)
	require.Len(t, result.Threads, 1, "the resolved thread is not feedback")
	require.Equal(t, "Edited privately", result.Threads[0].Messages[0].Body)

	// Reopening a resolved thread hands it back to the agent.
	done, _ = startWait(t, store, r, r.Revision)
	requireStillWaiting(t, done, "nothing new")
	_, err = store.SetStatus(r.ID, r.Threads[0].ID, "open", localUser)
	require.NoError(t, err)
	require.Len(t, requireWoken(t, done).Threads, 1)
}

func TestWaitReturnsPendingFeedbackImmediately(t *testing.T) {
	store, r := newTestReview(t)
	input := annotation(r, "question")
	input.Kind = "feedback"
	r, err := store.Publish(r.ID, localUser, []AnnotationInput{input}, true)
	require.NoError(t, err)
	start := time.Now()
	result, err := waitForFeedback(context.Background(), store, r.Repo, r.ID, 0, time.Hour)
	require.NoError(t, err)
	require.Less(t, time.Since(start), time.Second)
	require.Len(t, result.Threads, 1)

	// Once the agent answers, the same thread no longer counts.
	_, err = store.Reply(r.ID, r.Threads[0].ID, "agent", "Done.")
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = waitForFeedback(ctx, store, r.Repo, r.ID, 0, testPoll)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestWaitErrors(t *testing.T) {
	store, r := newTestReview(t)
	ctx := context.Background()
	_, err := waitForFeedback(ctx, store, r.Repo, "not-an-id", 0, testPoll)
	require.ErrorContains(t, err, "invalid review ID")
	_, err = waitForFeedback(ctx, store, r.Repo, digest("missing"), 0, testPoll)
	require.ErrorContains(t, err, "review not found")
	_, err = waitForFeedback(ctx, store, "/elsewhere", r.ID, 0, testPoll)
	require.ErrorContains(t, err, "different repository")
	_, err = waitForFeedback(ctx, store, r.Repo, r.ID, -1, testPoll)
	require.ErrorContains(t, err, "since must be nonnegative")

	// A review deleted while waiting ends the wait instead of spinning.
	done, _ := startWait(t, store, r, r.Revision)
	path, _ := store.path(r.ID)
	require.NoError(t, os.Remove(path))
	select {
	case outcome := <-done:
		require.ErrorContains(t, outcome.err, "review not found")
	case <-time.After(3 * time.Second):
		t.Fatal("wait did not notice the deleted review")
	}
}

func TestWaitUsesLatestMessageAuthorForOlderReviews(t *testing.T) {
	store, r := newTestReview(t)
	r, err := store.Publish(r.ID, "agent", []AnnotationInput{annotation(r, "finding")}, true)
	require.NoError(t, err)
	r, err = store.Reply(r.ID, r.Threads[0].ID, localUser, "Legacy reply")
	require.NoError(t, err)
	// Simulate a review file written before updated_by existed.
	r.Threads[0].UpdatedBy = ""
	data, err := json.Marshal(r)
	require.NoError(t, err)
	path, _ := store.path(r.ID)
	require.NoError(t, os.WriteFile(path, data, 0600))
	result, err := waitForFeedback(context.Background(), store, r.Repo, r.ID, 0, testPoll)
	require.NoError(t, err)
	require.Len(t, result.Threads, 1)
}

func TestReviewWritersRecordUpdatedBy(t *testing.T) {
	store, r := newTestReview(t)
	r, err := store.Publish(r.ID, "review-agent", []AnnotationInput{annotation(r, "finding")}, true)
	require.NoError(t, err)
	require.Equal(t, "review-agent", r.Threads[0].UpdatedBy)
	r, err = store.Reply(r.ID, r.Threads[0].ID, localUser, "Reply")
	require.NoError(t, err)
	require.Equal(t, localUser, r.Threads[0].UpdatedBy)
	result, err := reviewOperation(store, r.Repo, "status", ReviewRequest{ID: r.ID, Thread: r.Threads[0].ID, Status: "addressed", Author: "review-agent"})
	require.NoError(t, err)
	require.Equal(t, "review-agent", result.(*Review).Threads[0].UpdatedBy)
	result, err = reviewOperation(store, r.Repo, "status", ReviewRequest{ID: r.ID, Thread: r.Threads[0].ID, Status: "open"})
	require.NoError(t, err)
	require.Equal(t, "agent", result.(*Review).Threads[0].UpdatedBy, "CLI and MCP default to the agent author")

	a := NewAside(store, r, DefaultAsideInitialState())
	a.activeThread = r.Threads[0].ID
	a.toggleResolved()
	require.Equal(t, localUser, a.review.Threads[0].UpdatedBy)
}

func TestReviewCLIWait(t *testing.T) {
	repo := fixtureRepo(t)
	store := ReviewStore{Dir: t.TempDir()}
	r, err := openReview(store, repo, "", "", "")
	require.NoError(t, err)
	var out strings.Builder
	err = runReviewCLI(store, []string{"wait", "--repo", repo, "--id", r.ID, "--timeout", "30ms"}, strings.NewReader(""), &out, &out)
	var exit exitError
	require.True(t, errors.As(err, &exit))
	require.Equal(t, 2, exit.code)
	require.Contains(t, err.Error(), "no new feedback within 30ms")

	input := AnnotationInput{Key: "q", Snapshot: r.Current, Path: "main.go", Side: "new", Start: 4, End: 4, Kind: "feedback", Body: "Why the comment?"}
	_, err = store.Publish(r.ID, localUser, []AnnotationInput{input}, true)
	require.NoError(t, err)
	out.Reset()
	require.NoError(t, runReviewCLI(store, []string{"wait", "--repo", repo, "--id", r.ID, "--format", "markdown"}, strings.NewReader(""), &out, &out))
	require.Contains(t, out.String(), "# Aside feedback")
	require.Contains(t, out.String(), "Why the comment?")

	out.Reset()
	require.NoError(t, runReviewCLI(store, []string{"wait", "--repo", repo, "--id", r.ID}, strings.NewReader(""), &out, &out))
	var payload FeedbackResult
	require.NoError(t, json.Unmarshal([]byte(out.String()), &payload))
	require.Len(t, payload.Threads, 1)
	require.False(t, payload.TimedOut)

	for _, args := range [][]string{{"--format", "yaml"}, {"--timeout", "-1s"}, {"--since", "-2"}} {
		err = runReviewCLI(store, append([]string{"wait", "--repo", repo, "--id", r.ID}, args...), strings.NewReader(""), &out, &out)
		require.Error(t, err, args)
		require.False(t, errors.As(err, &exit), "argument errors use the ordinary status")
	}
}

func TestMCPWait(t *testing.T) {
	store, r := newTestReview(t)
	ctx := context.Background()
	server := newMCPServer(store, mcpScope{repo: r.Repo, bound: true})
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	s, c := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, s, nil)
	require.NoError(t, err)
	defer ss.Close()
	cs, err := client.Connect(ctx, c, nil)
	require.NoError(t, err)
	defer cs.Close()
	call := func(input ReviewRequest) FeedbackResult {
		result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "aside_wait", Arguments: input})
		require.NoError(t, err)
		require.False(t, result.IsError, result.Content)
		var payload FeedbackResult
		require.NoError(t, json.Unmarshal([]byte(result.Content[0].(*mcp.TextContent).Text), &payload))
		return payload
	}
	timedOut := call(ReviewRequest{ID: r.ID, Timeout: 1})
	require.True(t, timedOut.TimedOut)
	require.Empty(t, timedOut.Threads)
	require.Equal(t, r.Revision, timedOut.Revision)

	input := annotation(r, "question")
	input.Kind = "feedback"
	_, err = store.Publish(r.ID, localUser, []AnnotationInput{input}, true)
	require.NoError(t, err)
	woken := call(ReviewRequest{ID: r.ID, Timeout: 5})
	require.False(t, woken.TimedOut)
	require.Len(t, woken.Threads, 1)
}
