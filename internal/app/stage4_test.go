package app

import (
	"strings"
	"testing"

	uv "github.com/darrenburns/ultraviolet"
	terma "github.com/darrenburns/terma"
)

func TestGutterClickAndDragBothOpenComposer(t *testing.T) {
	a := appFixture(t)
	a.renderActive(false)
	a.view.SetViewport(120, 30, 0)

	// Opening or closing the composer re-splits the code, so each gesture gets
	// a view of the current section, as a rebuild gives the real widget.
	newView := func() DiffView {
		a.view.SetViewport(120, 30, 0)
		return DiffView{
			State:            a.view,
			LayoutMode:       DiffLayoutUnified,
			Embedded:         true,
			OnSelectionStart: func() { a.diffPressed(a.view) },
			OnGutterSelect:   a.commentOnGutterSelection,
		}
	}
	view := newView()

	line4 := rowWhere(a, func(_, new int) bool { return new == 4 })
	line5 := rowWhere(a, func(_, new int) bool { return new == 5 })
	if line4 < 0 || line5 <= line4 {
		t.Fatalf("unexpected rows: line4=%d line5=%d", line4, line5)
	}

	// 1. Dragging down the gutter selects the range and, on release, opens the
	// composer beneath it, as a click does for one line.
	view.OnMouseDown(terma.MouseEvent{LocalX: 0, LocalY: line4, Button: uv.MouseLeft})
	view.OnMouseMove(terma.MouseEvent{LocalX: 0, LocalY: line5})
	if a.editing.Peek() {
		t.Fatal("the composer must wait for the drag to be released")
	}
	view.OnMouseUp(terma.MouseEvent{LocalX: 0, LocalY: line5})
	if !a.editing.Peek() {
		t.Fatal("expected releasing a gutter drag to open the inline composer")
	}
	if a.pending.Start != 4 || a.pending.End != 5 {
		t.Fatalf("expected composer anchored to lines 4-5, got %+v", a.pending)
	}
	rendered := terma.RenderToPlainString(a, 120, 24)
	if strings.Contains(rendered, "+ Comment") {
		t.Fatalf("the file header must no longer offer a '+ Comment' button, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "New comment") {
		t.Fatalf("expected the composer on screen after a gutter drag, got:\n%s", rendered)
	}
	a.cancelComment()

	// 2. Dragging upwards opens the same composer.
	a.clearSelection()
	view = newView()
	view.OnMouseDown(terma.MouseEvent{LocalX: 0, LocalY: line5, Button: uv.MouseLeft})
	view.OnMouseMove(terma.MouseEvent{LocalX: 0, LocalY: line4})
	view.OnMouseUp(terma.MouseEvent{LocalX: 0, LocalY: line4})
	if !a.editing.Peek() || a.pending.Start != 4 || a.pending.End != 5 {
		t.Fatalf("expected an upward drag to anchor lines 4-5, editing=%v pending=%+v", a.editing.Peek(), a.pending)
	}
	a.cancelComment()

	// 3. Single-click on a line number in the gutter immediately opens the inline composer.
	a.clearSelection()
	view = newView()
	view.OnMouseDown(terma.MouseEvent{LocalX: 0, LocalY: line5, Button: uv.MouseLeft})
	view.OnMouseUp(terma.MouseEvent{LocalX: 0, LocalY: line5})
	if !a.editing.Peek() {
		t.Fatal("expected single click on gutter line number to open inline composer")
	}
	if a.pending.Start != 5 || a.pending.End != 5 {
		t.Fatalf("expected composer anchored to line 5, got %+v", a.pending)
	}

	// 4. A gutter press while a comment is being written must not replace it.
	a.editor.SetText("half-written thought")
	view.OnMouseDown(terma.MouseEvent{LocalX: 0, LocalY: line4, Button: uv.MouseLeft})
	view.OnMouseUp(terma.MouseEvent{LocalX: 0, LocalY: line4})
	if a.editor.GetText() != "half-written thought" || a.pending.Start != 5 {
		t.Fatalf("a gutter click replaced the open comment: text=%q pending=%+v", a.editor.GetText(), a.pending)
	}
	a.cancelComment()

	// 5. Dragging across the code itself selects text to copy, not a comment.
	a.clearSelection()
	view = newView()
	gutter := renderedGutterWidth(a.view.Rendered.Peek(), false)
	view.OnMouseDown(terma.MouseEvent{LocalX: gutter + 2, LocalY: line4, Button: uv.MouseLeft})
	view.OnMouseMove(terma.MouseEvent{LocalX: gutter + 6, LocalY: line5})
	view.OnMouseUp(terma.MouseEvent{LocalX: gutter + 6, LocalY: line5})
	if a.editing.Peek() {
		t.Fatal("a text selection in the code must not open the composer")
	}
	_ = terma.RenderToPlainString(a, 100, 20)
}

func TestOpenPRInGitHub(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	pr := seedTestPRReview(t, store, "", 42, "OPEN")
	a := NewAside(store, pr, DefaultAsideInitialState())

	var opened string
	a.openURL = func(u string) error { opened = u; return nil }
	a.openPRInGitHub()
	if opened != "https://github.com/acme/widget/pull/42" {
		t.Fatalf("openPRInGitHub opened %q, want PR #42 URL", opened)
	}
	if !strings.Contains(a.status.Peek(), "in GitHub") {
		t.Fatalf("unexpected status: %q", a.status.Peek())
	}

	// Non-PR review reports clear message and does not launch browser.
	opened = ""
	nonPR := appFixture(t)
	nonPR.openURL = func(u string) error { opened = u; return nil }
	nonPR.openPRInGitHub()
	if opened != "" || !strings.Contains(nonPR.status.Peek(), "not a GitHub PR") {
		t.Fatalf("expected non-PR guard, opened=%q status=%q", opened, nonPR.status.Peek())
	}
}

func TestCopyPRLinkPaletteItem(t *testing.T) {
	hasCopyPRLink := func(a *Aside) (terma.CommandPaletteItem, bool) {
		for _, item := range a.paletteItems() {
			if item.Label == "Copy PR link" {
				return item, true
			}
		}
		return terma.CommandPaletteItem{}, false
	}

	// Non-PR review omits the palette item and guards direct calls.
	nonPR := appFixture(t)
	if _, ok := hasCopyPRLink(nonPR); ok {
		t.Fatal("Copy PR link must not appear in the command palette for a non-PR review")
	}
	var copied string
	nonPR.copyFeedback = func(s string) error { copied = s; return nil }
	nonPR.copyPRLink()
	if copied != "" || !strings.Contains(nonPR.status.Peek(), "not a GitHub PR") {
		t.Fatalf("expected non-PR guard, copied=%q status=%q", copied, nonPR.status.Peek())
	}

	// Open PR review exposes Copy PR link in the palette and copies the PR URL.
	store := ReviewStore{Dir: t.TempDir()}
	pr := seedTestPRReview(t, store, "", 42, "OPEN")
	a := NewAside(store, pr, DefaultAsideInitialState())
	a.copyFeedback = func(s string) error { copied = s; return nil }

	item, ok := hasCopyPRLink(a)
	if !ok {
		t.Fatal("expected Copy PR link in command palette when a PR is open")
	}
	a.openPalette()
	item.Action()
	if copied != "https://github.com/acme/widget/pull/42" {
		t.Fatalf("copied %q, want PR #42 URL", copied)
	}
	if a.palette.Visible.Peek() {
		t.Fatal("expected command palette to close after copying PR link")
	}
	if a.status.Peek() != "Copied PR #42 link" {
		t.Fatalf("unexpected status: %q", a.status.Peek())
	}

	// End-to-end through the command palette UI.
	copied = ""
	a.status.Set("")
	p := terma.NewPilot(t, a, 120, 30)
	p.Press("ctrl+p")
	p.Type("copy pr link")
	p.Press("enter")
	if copied != "https://github.com/acme/widget/pull/42" {
		t.Fatalf("palette selection copied %q, want PR #42 URL", copied)
	}
	if a.status.Peek() != "Copied PR #42 link" {
		t.Fatalf("unexpected status after palette selection: %q", a.status.Peek())
	}
}

func TestOutdatedCodeHiddenUntilToggledAndAuthorColorsDiffer(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	prURL := "https://github.com/acme/widget/pull/55"
	meta := PRMeta{Number: 55, URL: prURL, Repo: "acme/widget", HeadRef: "feat/turn", BaseRef: "main", State: "OPEN"}
	snap1 := ReviewSnapshot{ID: digest("old1"), Diff: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n package a\n+// old line\n", Base: "base1", Head: "head1"}
	r1, err := store.OpenPR("", "Test outdated toggle", meta, snap1)
	if err != nil {
		t.Fatal(err)
	}
	r1, err = store.Publish(r1.ID, "agent", []AnnotationInput{
		{Key: "k1", Snapshot: r1.Current, Path: "a.go", Side: "new", Start: 2, End: 2, Kind: "finding", Body: "Needs cleanup."},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	snap2 := ReviewSnapshot{ID: digest("new2"), Diff: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n package a\n+// new line\n", Base: "base1", Head: "head2"}
	r2, err := store.OpenPR("", "Test outdated toggle", meta, snap2)
	if err != nil {
		t.Fatal(err)
	}

	a := NewAside(store, r2, DefaultAsideInitialState())
	// Before pressing O: card header shows outdated, but old snippet is completely hidden.
	before := terma.RenderToPlainString(a, 110, 24)
	if !strings.Contains(before, "outdated") {
		t.Fatalf("expected outdated tag in border header, got:\n%s", before)
	}
	if strings.Contains(before, "// old line") || strings.Contains(before, "Original code") {
		t.Fatalf("outdated snippet must be hidden before pressing O, got:\n%s", before)
	}

	// Focus and press O -> reveals original code snippet.
	a.focusComment(r2.Threads[0].ID)
	a.toggleOutdatedCode()
	after := terma.RenderToPlainString(a, 110, 26)
	if !strings.Contains(after, "Original code · Round 1") || !strings.Contains(after, "// old line") {
		t.Fatalf("expected original code snippet after pressing O, got:\n%s", after)
	}

	// Press O again -> hides it completely again.
	a.toggleOutdatedCode()
	hiddenAgain := terma.RenderToPlainString(a, 110, 24)
	if strings.Contains(hiddenAgain, "// old line") || strings.Contains(hiddenAgain, "Original code ·") {
		t.Fatalf("expected original code hidden again after second O, got:\n%s", hiddenAgain)
	}

	// Author colors for `you` and `agent` must be distinct.
	theme, _ := terma.GetTheme(terma.ThemeNameObsidianTide)
	if messageAuthorColor(theme, localUser) == messageAuthorColor(theme, "agent") {
		t.Fatal("expected distinct colors for you and agent")
	}
}
