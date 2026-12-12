package app

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSubmitKeepsDisplayedRoundAndIncomingReply(t *testing.T) {
	for _, action := range []string{"submit from editor", "submit saved draft"} {
		t.Run(action, func(t *testing.T) {
			store := ReviewStore{Dir: t.TempDir()}
			meta := PRMeta{URL: "https://github.com/example/demo/pull/42", Number: 42, State: "OPEN"}
			capture := func(head string) *Review {
				r, err := store.OpenPR("", "Demo", meta, ReviewSnapshot{
					Base: "base", Head: head, Diff: strings.ReplaceAll(reviewFixture, "everyone", head),
				})
				require.NoError(t, err)
				return r
			}
			first := capture("one")
			a := NewAside(store, first, DefaultAsideInitialState())
			a.copyFeedback = func(string) error { return nil }
			a.exportFeedback()

			// Start with an older pinned baseline. This submission should move
			// it forward only as far as the round on screen.
			shown := capture("two")
			shown, err := store.Publish(shown.ID, "agent", []AnnotationInput{
				annotation(shown, "discuss"), annotation(shown, "other"),
			}, true)
			require.NoError(t, err)
			a.receiveReview(shown)
			otherID := shown.Threads[1].ID
			a.focusComment(otherID)
			a.focusComment(shown.Threads[0].ID)
			a.beginReply()
			a.editor.SetText("Feedback on round two")
			if action == "submit saved draft" {
				a.saveComment()
			}

			next := capture("three")
			next, err = store.Reply(next.ID, otherID, "agent", "Updated while you were writing")
			require.NoError(t, err)
			if action == "submit from editor" {
				a.receiveReview(next)
				require.Equal(t, shown.Current, a.review.Current)
				a.saveAndSubmitComment()
			} else {
				// The store advanced before the next poll.
				a.exportFeedback()
			}

			st := store.LoadReviewUIState(shown.ID)
			t.Logf("Displayed round 2, pinned round %d, latest round %d, unread replies %d",
				snapshotRound(a.review, st.LastReviewedSnapshot), snapshotRound(a.review, a.review.Current), len(st.UnreadThreads))
			require.Equal(t, shown.Current, st.LastReviewedSnapshot)
			require.Equal(t, next.Current, a.review.Current)
			require.Equal(t, next.Current, st.LastSeenSnapshot)
			require.Equal(t, 0, pendingSubmitCount(a.review))
			require.NotNil(t, a.roundBanner)
			require.Equal(t, shown.Current, a.roundBanner.FromSnapshot)
			require.Equal(t, next.Current, a.roundBanner.ToSnapshot)
			require.Equal(t, 1, a.roundBanner.Replies)
			require.True(t, a.isThreadUnread(a.review.Threads[1]))
			require.Equal(t, next.Revision, st.UnreadThreads[otherID])
			a.receiveReview(capture("four"))
			require.Equal(t, shown.Current, a.turnBaselineSnapshot())
		})
	}
}

func TestSavingDraftKeepsIncomingReplyUnread(t *testing.T) {
	a := navigatorFixture(t, 2)
	a.focusComment(a.review.Threads[0].ID)
	a.beginReply()
	a.editor.SetText("Pending reply")
	otherID := a.review.Threads[1].ID
	r, err := a.store.Reply(a.review.ID, otherID, "agent", "A separate update")
	require.NoError(t, err)
	a.receiveReview(r)
	a.saveComment()

	require.Equal(t, 1, pendingSubmitCount(a.review))
	require.True(t, a.isThreadUnread(a.review.Threads[1]))
	require.Equal(t, r.Revision, a.store.LoadReviewUIState(r.ID).UnreadThreads[otherID])
	require.Nil(t, a.roundBanner)
}
