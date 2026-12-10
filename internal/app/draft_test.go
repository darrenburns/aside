package app

import (
	"encoding/json"
	"strings"
	"testing"

	uv "github.com/darrenburns/ultraviolet"
	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func draftFixture(tt *testing.T) *Aside {
	tt.Helper()
	a := appFixture(tt)
	selectNewLine(a)
	a.beginComment()
	a.editor.SetText("Please handle empty input.")
	a.saveComment()
	require.Len(tt, a.review.Threads, 1)
	require.False(tt, a.review.Threads[0].Submitted)
	return a
}

func TestReviewStoreEditsAndDiscardsOnlyDrafts(tt *testing.T) {
	store, r := newTestReview(tt)
	input := annotation(r, "draft")
	input.Kind = "feedback"
	r, err := store.Publish(r.ID, "you", []AnnotationInput{input}, false)
	require.NoError(tt, err)
	draft := r.Threads[0]
	before := r.Revision

	r, err = store.EditDraft(r.ID, draft.ID, "  Rewritten before sending.  ")
	require.NoError(tt, err)
	require.Equal(tt, "Rewritten before sending.", r.Threads[0].Messages[0].Body)
	require.Equal(tt, draft.Anchor, r.Threads[0].Anchor, "editing text never moves the anchor")
	require.Greater(tt, r.Revision, before)

	_, err = store.EditDraft(r.ID, draft.ID, " \n ")
	require.ErrorContains(tt, err, "comment must contain")
	_, err = store.EditDraft(r.ID, "000000000000000000000000", "x")
	require.ErrorContains(tt, err, "draft not found")

	agent, err := store.Publish(r.ID, "agent", []AnnotationInput{annotation(r, "finding")}, true)
	require.NoError(tt, err)
	submitted := agent.Threads[1]
	_, err = store.EditDraft(r.ID, submitted.ID, "Rewrite history")
	require.ErrorContains(tt, err, "already submitted")
	_, err = store.DiscardDraft(r.ID, submitted.ID)
	require.ErrorContains(tt, err, "already submitted")

	r, err = store.DiscardDraft(r.ID, draft.ID)
	require.NoError(tt, err)
	require.Len(tt, r.Threads, 1)
	require.Equal(tt, submitted.ID, r.Threads[0].ID)
	_, err = store.DiscardDraft(r.ID, draft.ID)
	require.ErrorContains(tt, err, "draft not found")

	// The stored file stays valid after removal.
	reread, err := store.Read(r.ID)
	require.NoError(tt, err)
	require.Equal(tt, r.Revision, reread.Revision)
}

func TestDraftEditingNeverReachesAgentInterfaces(tt *testing.T) {
	store, r := newTestReview(tt)
	input := annotation(r, "draft")
	input.Kind = "feedback"
	r, err := store.Publish(r.ID, "you", []AnnotationInput{input}, false)
	require.NoError(tt, err)
	r, err = store.EditDraft(r.ID, r.Threads[0].ID, "Private edit")
	require.NoError(tt, err)
	for _, op := range []string{"feedback", "read", "list"} {
		result, err := reviewOperation(store, "/fixture", op, ReviewRequest{ID: r.ID})
		require.NoError(tt, err)
		data, err := json.Marshal(result)
		require.NoError(tt, err)
		require.NotContains(tt, string(data), "Private edit", op)
	}
}

func TestAsideEditDraftInPlace(tt *testing.T) {
	a := draftFixture(tt)
	a.nextThread(1)
	a.replyOrEdit()
	require.True(tt, a.editing.Peek())
	require.Equal(tt, composeEdit, a.compose)
	require.Equal(tt, "Please handle empty input.", a.editor.GetText(), "the editor starts from the saved draft")
	for _, section := range a.sections {
		require.False(tt, section.Composer, "editing stays inside the card rather than opening a new-comment editor")
	}

	a.editor.SetText("Please handle empty and whitespace-only input.")
	a.saveComment()
	require.False(tt, a.editing.Peek())
	require.Len(tt, a.review.Threads, 1)
	require.Equal(tt, "Please handle empty and whitespace-only input.", a.review.Threads[0].Messages[0].Body)
	require.Len(tt, a.review.Threads[0].Messages, 1)
	require.Equal(tt, "Comment updated · f submits review", a.status.Peek())

	var clipboard string
	a.copyFeedback = func(s string) error { clipboard = s; return nil }
	a.exportFeedback()
	require.Contains(tt, clipboard, "whitespace-only input")
	require.NotContains(tt, clipboard, "Please handle empty input.\n")
}

func TestAsideEditDraftCancelAndEmptyText(tt *testing.T) {
	a := draftFixture(tt)
	a.nextThread(1)
	a.beginEditDraft()
	a.editor.SetText("   ")
	a.saveComment()
	require.True(tt, a.editing.Peek(), "an empty edit keeps the editor open")
	require.Contains(tt, a.status.Peek(), "Comment is empty")
	require.Equal(tt, "Please handle empty input.", a.review.Threads[0].Messages[0].Body)

	a.editor.SetText("Unsaved rewrite")
	a.cancelComment()
	require.False(tt, a.editing.Peek())
	reread, err := a.store.Read(a.review.ID)
	require.NoError(tt, err)
	require.Equal(tt, "Please handle empty input.", reread.Threads[0].Messages[0].Body)
}

func TestAsideDiscardDraftNeedsConfirmation(tt *testing.T) {
	a := draftFixture(tt)
	a.nextThread(1)
	id := a.activeThread

	a.resolveOrDiscard()
	require.Equal(tt, id, a.discarding)
	require.Len(tt, a.review.Threads, 1, "the first x only asks for confirmation")
	a.escape()
	require.Empty(tt, a.discarding)
	require.Equal(tt, "Draft kept", a.status.Peek())
	require.Len(tt, a.review.Threads, 1)

	a.resolveOrDiscard()
	a.resolveOrDiscard()
	require.Empty(tt, a.review.Threads)
	require.Empty(tt, a.activeThread)
	require.Equal(tt, "Draft discarded", a.status.Peek())
	reread, err := a.store.Read(a.review.ID)
	require.NoError(tt, err)
	require.Empty(tt, reread.Threads)
}

func TestAsideDiscardConfirmationClearsWhenContextChanges(tt *testing.T) {
	a := draftFixture(tt)
	first := a.review.Threads[0].ID
	selectNewLine(a)
	a.beginComment()
	a.editor.SetText("Second draft")
	a.saveComment()
	second := a.activeThread

	a.focusComment(first)
	a.discardDraft()
	require.Equal(tt, first, a.discarding)
	a.focusComment(second)
	require.Empty(tt, a.discarding, "selecting another comment disarms the confirmation")
	a.discardDraft()
	a.exportFeedback()
	require.Empty(tt, a.discarding, "submitting makes the armed draft permanent")
	a.discardDraft()
	require.Len(tt, a.review.Threads, 2, "submitted comments cannot be discarded")
}

func TestAsideSubmittedThreadsKeepReplyAndResolve(tt *testing.T) {
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "finding")}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.nextThread(1)
	a.replyOrEdit()
	require.Equal(tt, composeReply, a.compose)
	require.Empty(tt, a.editor.GetText())
	a.cancelComment()
	a.beginEditDraft()
	require.False(tt, a.editing.Peek())
	require.Contains(tt, a.status.Peek(), "Only pending comments can be edited")
	a.resolveOrDiscard()
	require.Equal(tt, "resolved", a.review.Threads[0].Status)
}

func TestAsideDraftPaletteCommands(tt *testing.T) {
	a := draftFixture(tt)
	labels := func() []string {
		var out []string
		for _, item := range a.paletteItems() {
			out = append(out, item.Label)
		}
		return out
	}
	a.activeThread = ""
	require.NotContains(tt, labels(), "Edit pending comment")
	a.nextThread(1)
	require.Contains(tt, labels(), "Edit pending comment")
	require.Contains(tt, labels(), "Discard pending comment")
	require.NoError(tt, func() error { _, err := a.store.Submit(a.review.ID); return err }())
	r, err := a.store.Read(a.review.ID)
	require.NoError(tt, err)
	a.apply(r)
	require.NotContains(tt, labels(), "Edit pending comment")
}

func TestAsideEditFailsCleanlyWhenDraftWasSubmittedElsewhere(tt *testing.T) {
	a := draftFixture(tt)
	a.nextThread(1)
	a.beginEditDraft()
	a.editor.SetText("Late edit")
	_, err := a.store.Submit(a.review.ID)
	require.NoError(tt, err)
	a.saveComment()
	require.True(tt, a.editing.Peek(), "the unsaved text stays in the editor")
	require.Contains(tt, a.status.Peek(), "already submitted")
}

func TestAsideEditorErrorsAppearInStatusBar(tt *testing.T) {
	a := draftFixture(tt)
	a.nextThread(1)
	a.beginEditDraft()
	require.Empty(tt, a.status.Peek(), "opening an editor clears stale status text")
	a.editor.SetText("")
	a.saveComment()
	width, height := 110, 32
	buffer := uv.NewBuffer(width, height)
	renderer := t.NewRenderer(buffer, width, height, t.NewFocusManager(), t.NewAnySignal[t.Focusable](nil), t.NewAnySignal[t.Widget](nil))
	renderer.Render(a)
	screen := reviewBufferText(buffer, width, height)
	lines := strings.Split(screen, "\n")
	require.Contains(tt, lines[height-1], "^s save draft")
	require.Contains(tt, lines[height-1], "^p Commands")
	require.Contains(tt, screen, "Comment is empty")
	a.cancelComment()
	require.Equal(tt, "Edit cancelled · pending comment unchanged", a.status.Peek())
}

func TestSnapshotAsideDraftActions(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := draftFixture(tt)
	a.nextThread(1)
	t.AssertSnapshot(tt, a, 110, 32, "A draft card offers Edit (e), Discard (x) and Submit feedback (f) instead of Reply and Resolve")
}

func TestSnapshotAsideDraftDiscardConfirmation(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := draftFixture(tt)
	a.nextThread(1)
	a.discardDraft()
	t.AssertSnapshot(tt, a, 110, 32, "Discard asks for confirmation inside the card: Discard draft (x) or Keep (Esc)")
}

func TestSnapshotAsideDraftEditor(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := draftFixture(tt)
	a.nextThread(1)
	a.beginEditDraft()
	t.AssertSnapshot(tt, a, 110, 32, "Editing a draft replaces its text with a prefilled editor inside the same card")
}
