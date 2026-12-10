package app

import (
	"fmt"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

// clickSidebarText clicks ASCII text in the sidebar, left of the viewer.
func clickSidebarText(tt *testing.T, p *t.Pilot, text string) {
	tt.Helper()
	x, y, ok := findScreenText(p, text, 0, 26)
	require.True(tt, ok, "%q is not in the sidebar:\n%s", text, p.ScreenText())
	p.ClickAt(x, y)
}

func findScreenText(p *t.Pilot, text string, fromX, toX int) (int, int, bool) {
	buf := p.Buffer()
	for y := 0; y < buf.Height(); y++ {
		for x := fromX; x+len(text) <= min(toX, buf.Width()); x++ {
			match := true
			for i := range len(text) {
				if cell := buf.CellAt(x+i, y); cell == nil || cell.Content != text[i:i+1] {
					match = false
					break
				}
			}
			if match {
				return x, y, true
			}
		}
	}
	return 0, 0, false
}

// rowColors describes the foreground of n cells starting at (x, y).
func rowColors(p *t.Pilot, x, y, n int) string {
	out := ""
	for i := range n {
		out += fmt.Sprint(p.Buffer().CellAt(x+i, y).Style.Fg) + " "
	}
	return out
}

// composerPilot opens a new-comment composer on main.go through the keyboard.
func composerPilot(tt *testing.T) (*Aside, *t.Pilot) {
	tt.Helper()
	a := appFixture(tt)
	a.toggleAllFiles() // README.md is unchanged, so only this lists it.
	require.Equal(tt, "main.go", a.active)
	p := t.NewPilot(tt, a, 110, 32)
	selectNewLine(a)
	p.Press("c")
	require.True(tt, a.editing.Peek(), a.status.Peek())
	require.Equal(tt, editorID, p.FocusedID())
	return a, p
}

func TestComposerHintsAndEscFollowFocus(tt *testing.T) {
	a, p := composerPilot(tt)
	p.Type("Keep this text.")
	require.Contains(tt, p.ScreenText(), "Cancel  Esc")
	require.NotContains(tt, p.ScreenText(), "Esc to edit")

	// Clicking the file already open moves focus to the tree and nothing else.
	clickSidebarText(tt, p, "main.go")
	require.Equal(tt, filesTreeID, p.FocusedID())
	require.True(tt, a.editing.Peek())
	screen := p.ScreenText()
	require.NotContains(tt, screen, "Cancel  Esc", "Esc does not cancel from outside the composer, so it must not say so")
	require.Contains(tt, screen, "Esc to edit")
	require.Contains(tt, screen, "Draft open")
	require.Contains(tt, screen, "Esc return to draft")

	p.Press("escape")
	require.True(tt, a.editing.Peek(), "the first Esc only returns to the composer")
	require.Equal(tt, "Keep this text.", a.editor.GetText())
	require.Equal(tt, editorID, p.FocusedID())
	require.Contains(tt, p.ScreenText(), "Cancel  Esc")

	p.Press("escape")
	require.False(tt, a.editing.Peek(), "Esc cancels once the composer has focus")
	require.Empty(tt, a.review.Threads)
}

func TestUnfocusedComposerButtonsStillWork(tt *testing.T) {
	a, p := composerPilot(tt)
	p.Type("Saved from outside.")
	clickSidebarText(tt, p, "main.go")
	require.Equal(tt, filesTreeID, p.FocusedID())
	p.Press("ctrl+s")
	require.False(tt, a.editing.Peek(), "the Ctrl+S hint stays true without composer focus")
	require.Len(tt, a.review.Threads, 1)
	require.Equal(tt, "Saved from outside.", a.review.Threads[0].Messages[0].Body)

	selectNewLine(a)
	p.Press("c")
	require.True(tt, a.editing.Peek(), a.status.Peek())
	clickSidebarText(tt, p, "main.go")
	p.Click("aside-cancel-comment")
	require.False(tt, a.editing.Peek(), "Cancel works by mouse without composer focus")
	require.Len(tt, a.review.Threads, 1)
}

func TestTreeClickClosesEmptyComposerAndNavigates(tt *testing.T) {
	a, p := composerPilot(tt)
	clickSidebarText(tt, p, "README.md")
	require.Equal(tt, "README.md", a.active)
	require.False(tt, a.editing.Peek())
	require.Empty(tt, a.review.Threads, "an empty composer leaves nothing behind")
	require.Equal(tt, filesTreeID, p.FocusedID())
}

func TestTreeClickKeepsComposerTextAsPendingDraft(tt *testing.T) {
	a, p := composerPilot(tt)
	p.Type("Half-written thought.")
	anchor := a.pending
	clickSidebarText(tt, p, "README.md")
	require.Equal(tt, "README.md", a.active)
	require.False(tt, a.editing.Peek())
	require.Len(tt, a.review.Threads, 1)
	draft := a.review.Threads[0]
	require.False(tt, draft.Submitted, "the text stays private until the review is submitted")
	require.Equal(tt, "Half-written thought.", draft.Messages[0].Body)
	require.Equal(tt, anchor, draft.Anchor)
	require.Contains(tt, a.status.Peek(), "kept as pending")
	require.Contains(tt, p.ScreenText(), "kept as pending")

	// The draft reopens with its text from the file it belongs to.
	a.focusComment(draft.ID)
	a.beginEditDraft()
	require.Equal(tt, "main.go", a.active)
	require.Equal(tt, "Half-written thought.", a.editor.GetText())
}

func TestTreeKeysNavigateLikeClicksWhileComposing(tt *testing.T) {
	a, p := composerPilot(tt)
	p.Type("Typed before arrowing away.")
	clickSidebarText(tt, p, "main.go")
	require.True(tt, a.editing.Peek())
	start := a.active
	for _, key := range []string{"down", "up", "up"} {
		if a.active != start {
			break
		}
		p.Press(key)
	}
	require.NotEqual(tt, start, a.active, "arrow keys in the tree leave the file, as a click does")
	require.False(tt, a.editing.Peek())
	require.Len(tt, a.review.Threads, 1)
	require.Equal(tt, "Typed before arrowing away.", a.review.Threads[0].Messages[0].Body)
}

func TestNavigatingAwayKeepsReplyAndEditText(tt *testing.T) {
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "finding")}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.nextThread(1)
	a.beginReply()
	a.editor.SetText("Reply in progress.")
	a.selectFile("README.md")
	require.Equal(tt, "README.md", a.active)
	require.False(tt, a.editing.Peek())
	messages := a.review.Threads[0].Messages
	require.Len(tt, messages, 2)
	require.True(tt, messages[1].Draft)
	require.Equal(tt, "Reply in progress.", messages[1].Body)

	a = draftFixture(tt)
	a.nextThread(1)
	a.beginEditDraft()
	a.editor.SetText("Rewritten, then navigated away.")
	a.selectDir("docs")
	require.False(tt, a.editing.Peek())
	require.Equal(tt, "Rewritten, then navigated away.", a.review.Threads[0].Messages[0].Body)

	// Emptying an edit is not a request to delete the draft.
	a.selectFile("main.go")
	a.nextThread(1)
	a.beginEditDraft()
	a.editor.SetText("  ")
	a.selectFile("README.md")
	require.False(tt, a.editing.Peek())
	require.Equal(tt, "Rewritten, then navigated away.", a.review.Threads[0].Messages[0].Body)
}

func TestNavigationWaitsWhenComposerTextCannotBeKept(tt *testing.T) {
	a := draftFixture(tt)
	a.nextThread(1)
	a.beginEditDraft()
	a.editor.SetText("Late edit")
	_, err := a.store.Submit(a.review.ID)
	require.NoError(tt, err)
	a.selectFile("README.md")
	require.Equal(tt, "main.go", a.active, "the file stays while its text has nowhere to go")
	require.True(tt, a.editing.Peek())
	require.Equal(tt, "Late edit", a.editor.GetText())
	require.Contains(tt, a.status.Peek(), "already submitted")
}

func TestNavigatorClickKeepsComposerText(tt *testing.T) {
	a := navigatorFixture(tt, 2)
	a.focusComment(a.review.Threads[0].ID)
	a.beginReply()
	a.editor.SetText("Unsent reply")
	other := a.review.Threads[1]
	a.selectReviewEntry(other)
	require.False(tt, a.editing.Peek())
	require.Equal(tt, other.ID, a.activeThread)
	first := a.review.Threads[0].Messages
	require.Equal(tt, "Unsent reply", first[len(first)-1].Body)
	require.True(tt, first[len(first)-1].Draft)
}

func TestAwaitingAgentFollowsTheLatestSubmittedWord(tt *testing.T) {
	store, r := newTestReview(tt)
	input := annotation(r, "mine")
	input.Kind = "feedback"
	r, err := store.Publish(r.ID, localUser, []AnnotationInput{input}, false)
	require.NoError(tt, err)
	require.False(tt, awaitingAgent(r.Threads[0]), "a pending draft has not been sent")
	r, err = store.Submit(r.ID)
	require.NoError(tt, err)
	id := r.Threads[0].ID
	require.True(tt, awaitingAgent(r.Threads[0]))
	r, err = store.Reply(r.ID, id, "agent", "Done.")
	require.NoError(tt, err)
	require.False(tt, awaitingAgent(r.Threads[0]), "the agent replied")
	r, err = store.DraftReply(r.ID, id, localUser, "Not sent yet.")
	require.NoError(tt, err)
	require.False(tt, awaitingAgent(r.Threads[0]), "an unsent reply is not awaited")
	r, err = store.Submit(r.ID)
	require.NoError(tt, err)
	require.True(tt, awaitingAgent(r.Threads[0]))
	r, err = store.SetStatus(r.ID, id, "resolved", localUser)
	require.NoError(tt, err)
	require.False(tt, awaitingAgent(r.Threads[0]), "a resolved thread expects no reply")
}

func TestAwaitingShimmerRunsOnlyWhileAwaitingAgent(tt *testing.T) {
	a := appFixture(tt)
	p := t.NewPilot(tt, a, 110, 32)
	require.False(tt, a.awaitingShimmer.IsRunning(), "nothing is waiting in a review without comments")
	selectNewLine(a)
	p.Press("c")
	p.Type("Please handle empty input.")
	p.Press("ctrl+s")
	require.False(tt, a.awaitingShimmer.IsRunning(), "a pending draft has not been sent")
	require.NotContains(tt, p.ScreenText(), "Awaiting agent reply")

	a.copyFeedback = func(string) error { return nil }
	p.Press("f")
	require.True(tt, a.review.Threads[0].Submitted)
	require.True(tt, a.awaitingShimmer.IsRunning())
	require.Contains(tt, p.ScreenText(), "Awaiting agent reply…")
	x, y, ok := findScreenText(p, "Awaiting agent reply", 26, 110)
	require.True(tt, ok)
	before := rowColors(p, x, y, 20)
	p.Advance(700 * time.Millisecond)
	require.NotEqual(tt, before, rowColors(p, x, y, 20), "the highlight moves while the thread waits")

	r, err := a.store.Reply(a.review.ID, a.review.Threads[0].ID, "agent", "Added a guard.")
	require.NoError(tt, err)
	a.receiveReview(r)
	p.Advance(time.Millisecond)
	require.False(tt, a.awaitingShimmer.IsRunning(), "the reply ends the wait")
	require.NotContains(tt, p.ScreenText(), "Awaiting agent reply")
	settled := p.ScreenText()
	p.Advance(2 * time.Second)
	require.Equal(tt, settled, p.ScreenText())
}
