package app

import (
	"testing"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestOpenEditorPreventsSubmittingStaleDraft(tt *testing.T) {
	a := draftFixture(tt)
	a.beginFileComment()
	a.editor.SetText("Second draft")
	a.saveComment()
	first, second := a.review.Threads[0], a.review.Threads[1]
	var copied string
	a.copyFeedback = func(s string) error { copied = s; return nil }
	p := t.NewPilot(tt, a, 135, 55)
	_, visible := p.Bounds("submit-" + second.ID)
	require.True(tt, visible)
	p.Click("edit-" + first.ID)
	p.Press("ctrl+a")
	p.Type("Replacement")
	_, visible = p.Bounds("submit-" + second.ID)
	require.False(tt, visible, "other cards must not offer submission while composing")
	a.exportFeedback()
	require.Empty(tt, copied)
	saved, err := a.store.Read(a.review.ID)
	require.NoError(tt, err)
	require.Equal(tt, 2, pendingSubmitCount(saved))
	require.Equal(tt, "Replacement", a.editor.GetText())
	p.Press("ctrl+enter")
	require.Contains(tt, copied, "Replacement")
	require.Contains(tt, copied, "Second draft")
	require.NotContains(tt, copied, first.Messages[0].Body)
}

func TestPendingReplyResumesAfterNavigation(tt *testing.T) {
	a := navigatorFixture(tt, 1)
	a.toggleAllFiles()
	var copied string
	a.copyFeedback = func(s string) error { copied = s; return nil }
	p := t.NewPilot(tt, a, 115, 44)
	p.Press("]", "e")
	p.Type("Unfinished thought")
	clickSidebarText(tt, p, "README.md")
	require.False(tt, a.editing.Peek())
	require.Equal(tt, 1, pendingSubmitCount(a.review))
	require.NotContains(tt, feedbackMarkdown(a.review, 0), "Unfinished thought")
	p.Press("]", "e")
	require.Equal(tt, "Unfinished thought", a.editor.GetText())
	p.Press("ctrl+a")
	p.Type("Final thought")
	p.Press("ctrl+enter")
	require.Contains(tt, copied, "Final thought")
	require.NotContains(tt, copied, "Unfinished thought")
	require.Len(tt, a.review.Threads[0].Messages, 2)
}

func TestPendingReplyEditAndDiscardPreserveAgentReplies(tt *testing.T) {
	a := navigatorFixture(tt, 1)
	id := a.review.Threads[0].ID
	a.focusComment(id)
	a.beginReply()
	a.editor.SetText("Temporary")
	a.saveComment()
	r, err := a.store.Reply(a.review.ID, id, "agent", "New information")
	require.NoError(tt, err)
	a.apply(r)
	public := submittedThread(r.Threads[0])
	p := t.NewPilot(tt, a, 115, 44)
	p.Click("edit-" + id)
	require.Equal(tt, "Temporary", a.editor.GetText())
	require.Contains(tt, p.ScreenText(), "New information")
	p.Press("ctrl+a")
	p.Type("Still private")
	p.Press("ctrl+s")
	require.Equal(tt, public, submittedThread(a.review.Threads[0]))
	require.Equal(tt, 1, pendingSubmitCount(a.review))
	p.Click("discard-" + id)
	require.Contains(tt, p.ScreenText(), "Discard this pending reply?")
	p.Press("escape", "e")
	require.Equal(tt, "Still private", a.editor.GetText())
	p.Press("escape", "x", "x")
	saved, err := a.store.Read(r.ID)
	require.NoError(tt, err)
	require.Equal(tt, []ReviewThread{public}, saved.Threads)
	require.Empty(tt, userFeedback(saved, r.Revision))
}

func TestResolvedThreadReopensOnlyOnReplySubmission(tt *testing.T) {
	a := navigatorFixture(tt, 1)
	id := a.review.Threads[0].ID
	a.focusComment(id)
	a.toggleResolved()
	resolved := a.review.Threads[0]
	a.replyOrEdit()
	a.editor.SetText("Still failing")
	a.saveComment()
	require.Equal(tt, resolved, submittedThread(a.review.Threads[0]))
	a.hideResolved.Set(true)
	require.Len(tt, a.navigatorThreads(), 1, "a resolved thread with a pending reply stays editable")
	require.False(tt, a.isThreadCollapsed(a.review.Threads[0]))
	require.Empty(tt, userFeedback(a.review, resolved.Revision))
	require.NotContains(tt, feedbackMarkdown(a.review, 0), "Still failing")
	var copied string
	a.copyFeedback = func(s string) error { copied = s; return nil }
	a.exportFeedback()
	require.Contains(tt, copied, "Still failing")
	feedback := userFeedback(a.review, resolved.Revision)
	require.Len(tt, feedback, 1)
	require.Equal(tt, "open", feedback[0].Status)
	require.Equal(tt, "Still failing", feedback[0].Messages[1].Body)
}

func TestPendingReplyLegacyFragmentsRequireReview(tt *testing.T) {
	a := navigatorFixture(tt, 1)
	id := a.review.Threads[0].ID
	// Older stores allowed several drafts interleaved with agent responses.
	r, err := a.store.Update(a.review.ID, nil, func(r *Review) error {
		r.Threads[0].Messages = append(r.Threads[0].Messages,
			ReviewMessage{Author: localUser, Body: "Partial", Draft: true},
			ReviewMessage{Author: "agent", Body: "More context"},
			ReviewMessage{Author: localUser, Body: "Second attempt", Draft: true})
		return nil
	})
	require.NoError(tt, err)
	a.apply(r)
	a.focusComment(id)
	var copied string
	a.copyFeedback = func(s string) error { copied = s; return nil }
	a.exportFeedback()
	require.Empty(tt, copied)
	require.Contains(tt, a.status.Peek(), "multiple pending replies")
	a.replyOrEdit()
	require.Equal(tt, "Partial\n\nSecond attempt", a.editor.GetText())
	require.True(tt, a.stashComposer())
	require.Equal(tt, 2, pendingSubmitCount(a.review), "leaving an unchanged editor preserves both fragments")
	a.replyOrEdit()
	a.editor.SetText("Final answer")
	a.saveAndSubmitComment()
	require.NotContains(tt, copied, "Partial")
	require.NotContains(tt, copied, "Second attempt")
	require.Contains(tt, copied, "Final answer")
	require.Len(tt, a.review.Threads[0].Messages, 3)
	require.Equal(tt, "More context", a.review.Threads[0].Messages[1].Body)
	require.Equal(tt, "Final answer", a.review.Threads[0].Messages[2].Body)
}

func TestPendingReplyRejectsStaleEditsAndDiscards(tt *testing.T) {
	a := navigatorFixture(tt, 1)
	id := a.review.Threads[0].ID
	a.focusComment(id)
	a.beginReply()
	a.editor.SetText("Initial version")
	a.saveComment()
	a.replyOrEdit()
	a.editor.SetText("My correction")
	_, err := a.store.DraftReply(a.review.ID, id, localUser, "Accidental duplicate")
	require.ErrorContains(tt, err, "already exists")
	_, err = a.store.EditDraft(a.review.ID, id, "Newer correction")
	require.NoError(tt, err)
	a.saveAndSubmitComment()
	require.True(tt, a.editing.Peek())
	require.Equal(tt, "My correction", a.editor.GetText())
	require.Contains(tt, a.status.Peek(), "changed elsewhere")
	a.cancelComment()
	a.resolveOrDiscard()
	a.resolveOrDiscard()
	require.Contains(tt, a.status.Peek(), "changed elsewhere")
	saved, err := a.store.Read(a.review.ID)
	require.NoError(tt, err)
	require.Equal(tt, 1, pendingSubmitCount(saved))
	require.Equal(tt, "Newer correction", saved.Threads[0].Messages[1].Body)
	require.NotContains(tt, feedbackMarkdown(saved, 0), "correction")
}

func TestPendingReplyPublishedAfterNewerAgentMessages(tt *testing.T) {
	a := navigatorFixture(tt, 1)
	id := a.review.Threads[0].ID
	_, err := a.store.DraftReply(a.review.ID, id, localUser, "Keep this visible")
	require.NoError(tt, err)
	before, err := a.store.Reply(a.review.ID, id, "agent", "Status update")
	require.NoError(tt, err)
	after, err := a.store.Submit(a.review.ID)
	require.NoError(tt, err)
	feedback := userFeedback(after, before.Revision)
	require.Len(tt, feedback, 1)
	require.Len(tt, feedback[0].Messages, 3)
	require.Equal(tt, submittedThread(before.Threads[0]).Messages, feedback[0].Messages[:2])
	require.Equal(tt, ReviewMessage{Author: localUser, Body: "Keep this visible"}, feedback[0].Messages[2])
}
