package app

import (
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	terma "github.com/darrenburns/terma"
)

func TestGutterSingleClickOpensComposerAndDragShowsCommentPill(t *testing.T) {
	a := appFixture(t)
	a.renderActive(false)
	a.view.SetViewport(120, 30, 0)

	view := DiffView{
		State:            a.view,
		LayoutMode:       DiffLayoutUnified,
		Embedded:         true,
		OnSelectionStart: func() { a.cursor = nil; a.mouseSelected = true; a.selectCode(a.view); a.bump() },
		OnGutterClick:    func() { a.beginComment() },
	}

	line4 := rowWhere(a, func(_, new int) bool { return new == 4 })
	line5 := rowWhere(a, func(_, new int) bool { return new == 5 })
	if line4 < 0 || line5 <= line4 {
		t.Fatalf("unexpected rows: line4=%d line5=%d", line4, line5)
	}

	// 1. Multi-line gutter drag preserves selection without immediately opening composer,
	// and shows the clickable "+ Comment (c)" pill in the viewer title bar.
	view.OnMouseDown(terma.MouseEvent{LocalX: 0, LocalY: line4, Button: uv.MouseLeft})
	view.OnMouseMove(terma.MouseEvent{LocalX: 0, LocalY: line5})
	view.OnMouseUp(terma.MouseEvent{LocalX: 0, LocalY: line5})
	if a.editing.Peek() {
		t.Fatal("multi-line gutter drag must not immediately open composer")
	}
	rendered := terma.RenderToPlainString(a, 120, 24)
	if !strings.Contains(rendered, "+ Comment (c)") {
		t.Fatalf("expected clickable '+ Comment (c)' pill after multi-line gutter drag, got:\n%s", rendered)
	}

	// 2. Single-click on a line number in the gutter immediately opens the inline composer.
	a.clearSelection()
	view.OnMouseDown(terma.MouseEvent{LocalX: 0, LocalY: line5, Button: uv.MouseLeft})
	view.OnMouseUp(terma.MouseEvent{LocalX: 0, LocalY: line5})
	if !a.editing.Peek() {
		t.Fatal("expected single click on gutter line number to open inline composer")
	}
	if a.pending.Start != 5 || a.pending.End != 5 {
		t.Fatalf("expected composer anchored to line 5, got %+v", a.pending)
	}
	a.cancelComment()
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
