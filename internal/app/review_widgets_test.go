package app

import (
	uv "github.com/darrenburns/ultraviolet"
	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestReviewCardMouseActions(tt *testing.T) {
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "click")}, true)
	require.NoError(tt, err)
	a.apply(r)
	width, height := 120, 45
	renderer := t.NewRenderer(uv.NewBuffer(width, height), width, height, t.NewFocusManager(), t.NewAnySignal[t.Focusable](nil), t.NewAnySignal[t.Widget](nil))
	renderer.Render(a)
	click := func(id string) {
		tt.Helper()
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				e := renderer.WidgetAt(x, y)
				if e != nil && e.ID == id {
					clickable, ok := e.EventWidget.(t.Clickable)
					require.True(tt, ok)
					clickable.OnClick(t.MouseEvent{X: x, Y: y, Button: uv.MouseLeft, WidgetID: id})
					return
				}
			}
		}
		tt.Fatalf("button %s has no mouse hit target", id)
	}
	click("resolve-" + r.Threads[0].ID)
	require.Equal(tt, "resolved", a.review.Threads[0].Status)
	require.True(tt, a.isThreadCollapsed(a.review.Threads[0]))
	renderer.Render(a)
	click("anchor-" + r.Threads[0].ID)
	require.False(tt, a.isThreadCollapsed(a.review.Threads[0]))
	renderer.Render(a)
	click("reply-" + r.Threads[0].ID)
	require.True(tt, a.editing.Peek())
	require.Equal(tt, composeReply, a.compose)
}

func TestInlineComposerStaysWithItsContext(tt *testing.T) {
	a := appFixture(tt)
	selectNewLine(a)
	a.beginComment()
	require.True(tt, a.editing.Peek())
	composerIndex := -1
	for i, s := range a.sections {
		if s.Composer {
			composerIndex = i
		}
	}
	require.Greater(tt, composerIndex, 0)
	before := a.sections[composerIndex-1].Code.Rendered.Peek().Lines
	require.Equal(tt, a.pending.End, before[len(before)-1].NewLine)
	a.editor.SetText("Draft stays on the selected file.")
	a.selectFile("main.go")
	require.True(tt, a.editing.Peek(), "selecting the open file again is not navigation")
	a.selectFile("README.md")
	require.Equal(tt, "README.md", a.active)
	require.False(tt, a.editing.Peek())
	require.Len(tt, a.review.Threads, 1, "leaving the file keeps the text as a pending draft")
	require.Equal(tt, "main.go", a.review.Threads[0].Anchor.Path)
	require.Equal(tt, "Draft stays on the selected file.", a.review.Threads[0].Messages[0].Body)
	a.selectFile("main.go")
	selectNewLine(a)
	a.beginComment()
	a.cancelComment()
	require.False(tt, a.editing.Peek())
	for _, s := range a.sections {
		require.False(tt, s.Composer)
	}
}
func TestSnapshotAsideInlineReply(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "review-agent", []AnnotationInput{annotation(a.review, "reply")}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.nextThread(1)
	a.beginReply()
	a.editor.SetText("Agreed. Please include a whitespace-only regression case.")
	t.AssertSnapshot(tt, a, 110, 38, "Reply editor belongs inside its comment card, after the original message")
}

func TestAsideSelectCodeAfterCommentCard(tt *testing.T) {
	for _, mode := range []DiffLayoutMode{DiffLayoutUnified, DiffLayoutSideBySide} {
		name := "unified"
		if mode == DiffLayoutSideBySide {
			name = "split"
		}
		tt.Run(name, func(tt *testing.T) {
			a := appFixture(tt)
			r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "before-tail")}, true)
			require.NoError(tt, err)
			a.apply(r)
			a.mode.Set(mode)
			a.renderActive(false)
			last := a.sections[len(a.sections)-1].Code
			require.NotNil(tt, last)
			require.NotSame(tt, a.view, last)
			a.selectCode(last)
			track, lane := DiffSelectionTrackUnified, DiffSelectionLaneUnified
			if mode == DiffLayoutSideBySide {
				track, lane = DiffSelectionTrackRight, DiffSelectionLaneRight
			}
			last.StartSelection(track, DiffSelectionPoint{Row: 0, Lane: lane})
			last.StopSelectionDrag()
			anchor, err := a.selectionAnchor()
			require.NoError(tt, err)
			require.Equal(tt, 6, anchor.Start)
			require.Equal(tt, "new", anchor.Side)
			require.Equal(tt, "}", anchor.Quote)
			a.beginComment()
			a.editor.SetText("A comment after an existing card.")
			a.saveComment()
			require.Len(tt, a.review.Threads, 2)
			require.Equal(tt, anchor, a.review.Threads[1].Anchor)
		})
	}
}

func TestThreadShortcutsFollowFocusedCard(tt *testing.T) {
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "first"), annotation(a.review, "second")}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.activeThread = r.Threads[0].ID
	card := reviewCard{app: a, thread: r.Threads[1]}
	for _, key := range card.Keybinds() {
		if key.Key == "e" {
			key.Action()
			break
		}
	}
	require.Equal(tt, r.Threads[1].ID, a.activeThread)
	require.True(tt, a.editing.Peek())
	require.Empty(tt, card.Keybinds())
	a.cancelComment()
	for _, key := range card.Keybinds() {
		if key.Key == "x" {
			key.Action()
			break
		}
	}
	require.Equal(tt, "open", a.review.Threads[0].Status)
	require.Equal(tt, "resolved", a.review.Threads[1].Status)
}

func TestExpandedResolvedCardCollapsesByHeaderButtonAndKeyboard(tt *testing.T) {
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "resolved-toggle")}, true)
	require.NoError(tt, err)
	a.apply(r)
	id := r.Threads[0].ID

	p := t.NewPilot(tt, a, 120, 40)

	// An open comment's header is not collapsible and keeps the default pointer.
	openBounds, ok := p.Bounds("anchor-" + id)
	require.True(tt, ok)
	p.MouseMove(openBounds.X+4, openBounds.Y)
	require.Equal(tt, t.PointerDefault, p.PointerShape())
	p.ClickAt(openBounds.X+4, openBounds.Y)
	require.False(tt, a.isThreadCollapsed(a.review.Threads[0]))

	// Resolve -> collapses to the one-line bar with a hand pointer.
	p.Click("resolve-" + id)
	require.Equal(tt, "resolved", a.review.Threads[0].Status)
	require.True(tt, a.isThreadCollapsed(a.review.Threads[0]))

	// The collapsed bar's left border uses the same reversed edge rail as code
	// borders and expanded comment cards so it aligns flush vertically.
	barBounds, ok := p.Bounds("collapsed-" + id)
	require.True(tt, ok)
	edgeCell := p.Buffer().CellAt(barBounds.X, barBounds.Y)
	require.Equal(tt, commentBoxLeftEdge, edgeCell.Content)
	require.NotZero(tt, edgeCell.Style.Attrs&uv.AttrReverse)
	theme, _ := t.GetTheme(t.CurrentThemeName())
	require.Equal(tt, theme.Background.Hex(), t.FromANSI(edgeCell.Style.Bg).Hex())

	p.Hover("anchor-" + id)
	require.Equal(tt, t.PointerPointer, p.PointerShape())

	// Click the one-line bar -> expands.
	p.Click("anchor-" + id)
	require.False(tt, a.isThreadCollapsed(a.review.Threads[0]))

	// Hovering the top border header shows the hand pointer; hovering inside does not.
	cardBounds, ok := p.Bounds("anchor-" + id)
	require.True(tt, ok)
	require.Greater(tt, cardBounds.Height, 4)
	p.MouseMove(cardBounds.X+4, cardBounds.Y)
	require.Equal(tt, t.PointerPointer, p.PointerShape())
	p.MouseMove(cardBounds.X+4, cardBounds.Y+1)
	require.Equal(tt, t.PointerDefault, p.PointerShape())

	// Clicking inside the card body keeps it expanded.
	p.ClickAt(cardBounds.X+4, cardBounds.Y+1)
	require.False(tt, a.isThreadCollapsed(a.review.Threads[0]))

	// Clicking the top border header (▾ ...) collapses it back to one line.
	p.ClickAt(cardBounds.X+4, cardBounds.Y)
	require.True(tt, a.isThreadCollapsed(a.review.Threads[0]))

	// Expand again, then collapse via the Collapse button.
	p.Click("anchor-" + id)
	require.False(tt, a.isThreadCollapsed(a.review.Threads[0]))
	p.Click("collapse-" + id)
	require.True(tt, a.isThreadCollapsed(a.review.Threads[0]))
	require.Equal(tt, "collapsed-"+id, p.FocusedID())

	// Pressing Enter toggles expand -> collapse cleanly from keyboard focus.
	p.Press("enter")
	require.False(tt, a.isThreadCollapsed(a.review.Threads[0]))
	p.Press("enter")
	require.True(tt, a.isThreadCollapsed(a.review.Threads[0]))
}
