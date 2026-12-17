package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSubmitQueuesBehindReopen(t *testing.T) {
	a := appFixture(t)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "comment")}, true)
	require.NoError(t, err)
	r, err = a.store.SetStatus(r.ID, r.Threads[0].ID, "resolved", localUser)
	require.NoError(t, err)
	a.apply(r)
	a.activeThread = r.Threads[0].ID
	copies := 0
	a.copyFeedback = func(string) error { copies++; return nil }
	dispatch := testEventLoop(a)
	release := pauseLane(t, &a.writes)
	a.toggleResolved()
	a.exportFeedback()
	a.exportFeedback()
	require.NotNil(t, a.writing.next)
	release()
	a.writes.wait()
	dispatch()
	a.helpers.wait()
	dispatch()
	require.Nil(t, a.writing)
	require.Equal(t, 1, copies)
	require.Equal(t, r.Revision+2, a.review.Revision)
	require.False(t, a.review.Threads[0].PendingReopen)
	require.Equal(t, "open", a.review.Threads[0].Status)
	require.NoError(t, a.flushIO())
}

func TestSaveCompletionRespectsSelectionAndDeliveryOutlivesAnimation(t *testing.T) {
	a := appFixture(t)
	a.copyFeedback = func(string) error { return errors.New("failed clipboard") }
	dispatch := testEventLoop(a)
	release := pauseLane(t, &a.writes)
	send := pauseLane(t, &a.helpers)
	old := a.review
	a.exportFeedback()
	selectNewLine(a)
	require.True(t, a.hasCharSelection())
	release()
	a.writes.wait()
	dispatch()
	require.NotNil(t, a.writing)
	require.True(t, a.hasCharSelection())
	require.Same(t, old, a.review)
	a.view.ClearSelection()
	a.clearSelection()
	a.finishWrites()
	require.Nil(t, a.writing)
	require.NotNil(t, a.submit)
	a.submit.anim.Stop()
	a.submit = nil // expiry while the host is still responding
	send()
	a.helpers.wait()
	dispatch()
	require.Contains(t, a.status.Peek(), "failed clipboard")
	require.NotNil(t, a.submit)
	require.True(t, a.submit.warning)
	require.NoError(t, a.flushIO())
}

func TestRetiredLoopDoesNotAcknowledgeFailedSave(t *testing.T) {
	a := appFixture(t)
	dispatch := testEventLoop(a)
	ctx, cancel := context.WithCancel(t.Context())
	a.lifetime = ctx
	cancel()
	a.writeReview(false, func(*Review) writeResult {
		return writeResult{err: errors.New("write unavailable"), apply: func() { panic("retired UI") }}
	})
	a.writes.wait()
	dispatch()
	require.ErrorContains(t, a.flushIO(), "write unavailable")
}

func TestBackgroundMappingFollowsCommentOnNowUnchangedPath(t *testing.T) {
	repo, _, after := contentRepo(t)
	store := ReviewStore{Dir: t.TempDir()}
	r, err := openReview(store, repo, "", "", "")
	require.NoError(t, err)
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{{Key: "follow", Snapshot: r.Current, Path: "long.txt", Side: "new", Start: 30, End: 30, Kind: "finding", Body: "Follow the moved line."}}, true)
	require.NoError(t, err)
	anchor := r.Threads[0].Anchor
	require.NoError(t, os.WriteFile(filepath.Join(repo, "long.txt"), []byte("inserted\n"+after), 0600))
	testGit(t, repo, "commit", "-qam", "move line")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "other.txt"), []byte("other\n"), 0600))
	r, err = openReview(store, repo, "", "", "")
	require.NoError(t, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	require.False(t, a.allFiles.Peek())
	testEventLoop(a)
	file := a.files["long.txt"]
	require.NotNil(t, file)
	_, _, ok := a.placeAnchor(anchor)
	require.False(t, ok)
	require.Empty(t, a.lineMaps, "pending text must not become a failed mapping")
	job := a.planRead(file)
	require.Len(t, job.mappings, 1)
	a.lineMaps = job.load(store, r, a.parsedDoc)
	a.texts = job.texts
	placed, exact, ok := a.placeAnchor(anchor)
	require.True(t, ok && exact)
	require.Equal(t, 31, placed.Start)
	require.Equal(t, 30, anchor.Start)
	next := a.planRead(file)
	require.Empty(t, next.missing)
	require.Empty(t, next.mappings)
}

func TestPaneReadsDiffOnlyForNewSnapshot(t *testing.T) {
	a := appFixture(t)
	displayed, parsed := a.review, a.parsedDoc
	req := controlRequest{Op: "show", ReviewID: displayed.ID}
	_, err := a.store.Publish(displayed.ID, "agent", []AnnotationInput{annotation(displayed, "note")}, true)
	require.NoError(t, err)
	pane, _, err := a.store.prepareControl(req, displayed)
	require.NoError(t, err)
	same := pane.review.Snapshots[displayed.Current]
	require.Empty(t, same.Diff)
	doc, err := a.snapshotDoc(same)
	require.NoError(t, err)
	require.Same(t, parsed, doc)

	next, err := a.store.Open(displayed.Repo, displayed.Title, displayed.Source, ReviewSnapshot{Diff: reviewFixture, Head: "round2"})
	require.NoError(t, err)
	pane, _, err = a.store.prepareControl(req, displayed)
	require.NoError(t, err)
	require.Equal(t, reviewFixture, pane.review.Snapshots[next.Current].Diff)
	disk, err := a.store.Read(next.ID)
	require.NoError(t, err)
	require.Empty(t, disk.Snapshots[next.Current].Diff, "prefetch must be local to this in-memory copy")
}

func TestDismissedRoundPinsBaselineBeforeWriteCompletes(t *testing.T) {
	a := appFixture(t)
	testEventLoop(a)
	release := pauseLane(t, &a.preferences)
	first := a.review.Current
	a.roundBanner = &roundUpdateBanner{ToSnapshot: first}
	a.dismissRoundBanner()
	for _, head := range []string{"second", "third"} {
		r, err := a.store.Open(a.review.Repo, a.review.Title, a.review.Source, ReviewSnapshot{Diff: reviewFixture, Head: head})
		require.NoError(t, err)
		a.review = r
	}
	require.Empty(t, a.store.LoadReviewUIState(a.review.ID).LastReviewedSnapshot)
	require.Equal(t, first, a.turnBaselineSnapshot())
	release()
	require.NoError(t, a.flushIO())
	require.Equal(t, first, a.store.LoadReviewUIState(a.review.ID).LastReviewedSnapshot)
}

func TestComparisonAllowsExistingSelectionAndProtectsNewSelection(t *testing.T) {
	for _, changed := range []bool{false, true} {
		a := appFixture(t)
		testEventLoop(a)
		selectNewLine(a)
		require.True(t, a.hasCharSelection())
		a.compareSelection = a.currentSelection()
		a.comparingFrom = "earlier"
		if changed {
			a.view.ClearSelection()
			a.clearSelection()
		}
		a.finishCompare(a.compareID, a.review.ID, "earlier", a.review.Current, &DiffDocument{}, nil)
		require.Empty(t, a.comparingFrom)
		if changed {
			require.Empty(t, a.compareFrom)
		} else {
			require.Equal(t, "earlier", a.compareFrom)
		}
		require.NoError(t, a.flushIO())
	}
}

func TestLateRegistrationTracksOwnerAndCannotRecreateClosedPane(t *testing.T) {
	a := appFixture(t)
	dispatch := testEventLoop(a)
	release := pauseLane(t, &a.registry)
	a.WatchControl(t.Context())
	a.setOwner(HostEndpoint{Host: "test", Endpoint: "original"})
	release()
	a.registry.wait()
	dispatch()
	a.registry.wait()
	require.NotNil(t, a.control)
	require.Equal(t, "original", a.control.info.OwnerEndpoint)
	require.FileExists(t, a.control.infoPath)
	release = pauseLane(t, &a.registry)
	a.setOwner(HostEndpoint{Host: "test", Endpoint: "later"})
	a.control.Close()
	release()
	require.NoError(t, a.flushIO())
	require.NoFileExists(t, a.control.infoPath)
}
