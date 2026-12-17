package app

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// Terma dispatches inline outside Run. Model its live event loop so that
// callbacks (including a file read started by another callback) can run
// only on the test goroutine, at a point selected by the test.
func testEventLoop(a *Aside) func() {
	var mu sync.Mutex
	var queue []func()
	a.postToUI = func(fn func()) {
		mu.Lock()
		queue = append(queue, fn)
		mu.Unlock()
	}
	return func() {
		mu.Lock()
		ready := queue
		queue = nil
		mu.Unlock()
		for _, fn := range ready {
			fn()
		}
	}
}

// Delay an actual worker until the test is ready to let it finish.
func pauseLane(t *testing.T, q *serialIO) func() {
	t.Helper()
	gate := make(chan struct{})
	q.push(func() { <-gate })
	release := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(func() { release(); q.wait() })
	return release
}

func TestSavingDraftWhileSwitchingWorkspaces(t *testing.T) {
	a := appFixture(t)
	other := seedTestPRReview(t, a.store, "", 54, "OPEN")
	original := a.workspace
	selectNewLine(a)
	a.beginComment()
	a.editor.SetText("private pending feedback")
	dispatch := testEventLoop(a)
	release := pauseLane(t, &a.writes)
	a.saveComment()
	a.saveComment()
	a.cancelComment()
	require.True(t, a.editor.ReadOnly.Peek())
	require.True(t, a.editing.Peek())
	a.openReviewInPlace(other)
	require.Equal(t, other.ID, a.review.ID)
	release()
	a.writes.wait()
	dispatch()
	require.Equal(t, other.ID, a.review.ID)
	require.Empty(t, a.review.Threads)
	saved, err := a.store.Read(original.review.ID)
	require.NoError(t, err)
	require.Len(t, saved.Threads, 1)
	require.False(t, saved.Threads[0].Submitted)
	a.openReviewInPlace(saved)
	require.Same(t, original, a.workspace)
	require.False(t, a.editor.ReadOnly.Peek())
	require.False(t, a.editing.Peek())
	require.Nil(t, a.writing)
	require.Len(t, a.review.Threads, 1)
	require.Equal(t, "private pending feedback", a.review.Threads[0].Messages[0].Body)
	require.NoError(t, a.flushIO())
}

func TestAsyncDraftEditConflictKeepsComposer(t *testing.T) {
	a := appFixture(t)
	selectNewLine(a)
	a.beginComment()
	a.editor.SetText("before")
	a.saveComment()
	a.beginEditDraft()
	a.editor.SetText("my version")
	dispatch := testEventLoop(a)
	release := pauseLane(t, &a.writes)
	a.saveComment()
	moved := false
	require.False(t, a.stashComposer(func() { moved = true }))
	remote, err := a.store.EditDraft(a.review.ID, a.activeThread, "different version")
	require.NoError(t, err)
	a.receiveReview(remote)
	require.Equal(t, "my version", a.editor.GetText())
	release()
	a.writes.wait()
	dispatch()
	require.False(t, moved)
	require.True(t, a.editing.Peek())
	require.False(t, a.editor.ReadOnly.Peek())
	require.Equal(t, "my version", a.editor.GetText())
	disk, err := a.store.Read(a.review.ID)
	require.NoError(t, err)
	require.Equal(t, "different version", disk.Threads[0].Messages[0].Body)
	require.NoError(t, a.flushIO())
}

func TestExitDrainsDraftSubmitAndDelivery(t *testing.T) {
	a := appFixture(t)
	selectNewLine(a)
	a.beginComment()
	a.editor.SetText("save and submit before exit")
	host := &fakeTerminalHost{name: "hc", self: "self", siblings: []string{"agent", "self"}}
	a.host = host
	a.selfEndpoint = HostEndpoint{Host: "hc", Endpoint: "self"}
	var copied string
	a.copyFeedback = func(text string) error { copied = text; return nil }
	id, current := a.review.ID, a.review.Current
	testEventLoop(a)
	release := pauseLane(t, &a.writes)
	a.saveAndSubmitComment()
	a.saveAndSubmitComment()
	a.closed.Store(true)
	release()
	require.NoError(t, a.flushIO())
	disk, err := a.store.Read(id)
	require.NoError(t, err)
	require.Len(t, disk.Threads, 1)
	require.True(t, disk.Threads[0].Submitted)
	require.Contains(t, copied, "save and submit before exit")
	require.Len(t, host.sent, 1)
	require.Equal(t, "agent", host.sent[0].endpoint)
	require.Contains(t, host.sent[0].text, id)
	require.Equal(t, current, a.store.LoadReviewUIState(id).LastReviewedSnapshot)
}

func TestLateDeliveryCannotChangeAnotherReview(t *testing.T) {
	a := appFixture(t)
	other := seedTestPRReview(t, a.store, "", 23, "OPEN")
	selectNewLine(a)
	a.beginComment()
	a.editor.SetText("send this")
	a.saveComment()
	original := a.workspace
	host := &fakeTerminalHost{siblings: []string{"original", "self"}}
	a.host = host
	a.selfEndpoint = HostEndpoint{Host: "hc", Endpoint: "self"}
	a.copyFeedback = func(string) error { return nil }
	dispatch := testEventLoop(a)
	release := pauseLane(t, &a.helpers)
	a.exportFeedback()
	a.writes.wait()
	dispatch()
	a.openReviewInPlace(other)
	a.host = &fakeTerminalHost{siblings: []string{"different", "self"}}
	a.status.Set("Another review")
	release()
	a.helpers.wait()
	dispatch()
	require.Equal(t, "Another review", a.status.Peek())
	require.Nil(t, a.submit)
	require.Len(t, host.sent, 1)
	require.Equal(t, "original", host.sent[0].endpoint)
	require.Contains(t, host.sent[0].text, original.review.ID)
	require.NoError(t, a.flushIO())
}

func TestQueuedStateSnapshotsAndOrdering(t *testing.T) {
	a := appFixture(t)
	testEventLoop(a)
	release := pauseLane(t, &a.preferences)
	a.seen["sample"] = "before"
	a.saveSeenFiles()
	a.seen["sample"] = "later"
	a.updateUIState(a.review.ID, func(st *reviewUIState) { st.Archived = true })
	a.updateUIState(a.review.ID, func(st *reviewUIState) { st.Archived = false; st.LastReviewedSnapshot = "pinned" })
	a.markRead()
	release()
	require.NoError(t, a.flushIO())
	require.Equal(t, "before", a.store.SeenFiles(a.review.ID)["sample"])
	state := a.store.LoadReviewUIState(a.review.ID)
	require.False(t, state.Archived)
	require.Equal(t, "pinned", state.LastReviewedSnapshot)
	require.Equal(t, a.review.Current, state.LastSeenSnapshot)
}
