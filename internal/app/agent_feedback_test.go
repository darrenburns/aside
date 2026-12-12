package app

import (
	"context"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestReviewCLIReservesResolutionForUI(t *testing.T) {
	repo := fixtureRepo(t)
	store := ReviewStore{Dir: t.TempDir()}
	r, err := openReview(store, repo, "", "", "")
	require.NoError(t, err)
	in := annotation(r, "question")
	in.Kind = "feedback"
	r, err = store.Publish(r.ID, localUser, []AnnotationInput{in}, true)
	require.NoError(t, err)
	thread := r.Threads[0].ID
	status := func(value string) error {
		return runReviewCLI(store, []string{"status", "--repo", repo, "--id", r.ID, "--thread", thread, "--status", value}, strings.NewReader(""), io.Discard, io.Discard)
	}
	require.ErrorContains(t, status("resolved"), "resolve")
	saved, err := store.Read(r.ID)
	require.NoError(t, err)
	require.Equal(t, r.Revision, saved.Revision)
	require.Equal(t, r.Threads, saved.Threads)
	require.Len(t, userFeedback(saved, 0), 1)

	require.NoError(t, status("addressed"))
	require.NoError(t, status("open"))
	saved, err = store.SetStatus(r.ID, thread, "resolved", localUser)
	require.NoError(t, err)
	require.Empty(t, feedbackThreads(saved, 0))
}

func TestAgentWritesReserveLocalUser(t *testing.T) {
	store, r := newTestReview(t)
	r, err := store.Publish(r.ID, "reviewer", []AnnotationInput{annotation(r, "finding")}, true)
	require.NoError(t, err)
	for _, op := range []string{"publish", "reply", "status"} {
		_, err = reviewOperation(store, r.Repo, op, ReviewRequest{
			ID: r.ID, Thread: r.Threads[0].ID, Author: localUser,
			Body: "Follow up", Status: "open", Annotations: []AnnotationInput{annotation(r, "second")},
		})
		require.ErrorContains(t, err, "reserved", op)
	}
	saved, err := store.Read(r.ID)
	require.NoError(t, err)
	require.Equal(t, r.Revision, saved.Revision)
	require.Empty(t, userFeedback(saved, 0))
}

func TestMCPWaitIncludesFeedbackSinceLastPoll(t *testing.T) {
	store, r := newTestReview(t)
	r, err := store.Publish(r.ID, localUser, []AnnotationInput{annotation(r, "pending")}, false)
	require.NoError(t, err)

	// Put the deadline strictly between polls, with a submission in that gap.
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
		defer cancel()
		done := make(chan waitOutcome, 1)
		go func() {
			result, err := mcpWait(ctx, store, r.Repo, ReviewRequest{ID: r.ID, Since: r.Revision})
			done <- waitOutcome{result, err}
		}()
		time.Sleep(850 * time.Millisecond)
		saved, err := store.Submit(r.ID)
		require.NoError(t, err)
		got := requireWoken(t, done)
		require.False(t, got.TimedOut)
		require.Equal(t, saved.Revision, got.Revision)
		require.Equal(t, userFeedback(saved, r.Revision), got.Threads)
		require.Contains(t, got.Markdown, saved.Threads[0].Messages[0].Body)
	})
}
