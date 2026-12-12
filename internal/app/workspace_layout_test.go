package app

import (
	"testing"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestCachedWorkspaceUsesCurrentLayout(tt *testing.T) {
	a := draftFixture(tt)
	other, err := a.store.OpenPR("", "Other", PRMeta{Number: 42, URL: "https://github.com/example/demo/pull/42", State: "OPEN"}, ReviewSnapshot{Diff: reviewFixture, Base: "base", Head: "other"})
	require.NoError(tt, err)
	here := worktreeEntry{Worktree: Worktree{Path: "/fixture", Main: true}, Project: "fixture", ReviewID: a.review.ID, Source: a.review.Source}
	there := worktreeEntry{Project: "other", ReviewID: other.ID, Source: other.Source, PR: other.PR}
	a.setWorktrees([]worktreeEntry{there, here})
	p := t.NewPilot(tt, a, 145, 48)
	switchTo := func(entry worktreeEntry) {
		tt.Helper()
		p.Press("ctrl+t")
		p.Type(entry.Project)
		p.Press("enter")
		require.Equal(tt, entry.ReviewID, a.review.ID)
	}
	checkDraft := func(mode DiffLayoutMode) {
		tt.Helper()
		require.Equal(tt, mode, a.displayMode())
		require.Contains(tt, p.ScreenText(), "Please handle empty input.")
		require.Contains(tt, p.ScreenText(), "everyone")
	}

	switchTo(there)
	p.Press("n", "v")
	switchTo(here)
	checkDraft(DiffLayoutSideBySide)

	// A resize can also change the effective layout while a workspace is hidden.
	switchTo(there)
	p.Resize(76, 48)
	switchTo(here)
	checkDraft(DiffLayoutUnified)

	switchTo(there)
	p.Resize(145, 48)
	switchTo(here)
	checkDraft(DiffLayoutSideBySide)
	switchTo(there)
	p.Press("v")
	switchTo(here)
	checkDraft(DiffLayoutUnified)
}

func TestResizingSplitWithFocusedDraft(tt *testing.T) {
	a := draftFixture(tt)
	p := t.NewPilot(tt, a, 125, 42)
	a.focusComment(a.review.Threads[0].ID)
	p.Press("v")
	require.Equal(tt, DiffLayoutSideBySide, a.displayMode())
	for _, width := range []int{76, 125, 79, 80} {
		p.Resize(width, 42)
		require.Equal(tt, width < minSplitViewerWidth, a.displayMode() == DiffLayoutUnified)
		require.Contains(tt, p.ScreenText(), "Please handle empty input.")
		require.Contains(tt, p.ScreenText(), "everyone")
	}
}
