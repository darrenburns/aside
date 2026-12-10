package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestDetectLibghosttyAndNerdFontsConfig(tt *testing.T) {
	envOf := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}

	require.False(tt, detectLibghostty(envOf(map[string]string{"TERM": "xterm-256color"})))
	require.True(tt, detectLibghostty(envOf(map[string]string{"TERM_PROGRAM": "ghostty"})))
	require.True(tt, detectLibghostty(envOf(map[string]string{"TERM_PROGRAM": "herdr"})))
	require.True(tt, detectLibghostty(envOf(map[string]string{"GHOSTTY_RESOURCES_DIR": "/Applications/Ghostty.app"})))
	require.True(tt, detectLibghostty(envOf(map[string]string{"TERM": "xterm-ghostty"})))
	require.True(tt, detectLibghostty(envOf(map[string]string{"HC_TERMINAL_ID": "t1"})))

	require.True(tt, resolveNerdFontsEnabled(nerdFontsOn, envOf(nil)))
	require.False(tt, resolveNerdFontsEnabled(nerdFontsOff, envOf(map[string]string{"TERM_PROGRAM": "ghostty"})))
	require.True(tt, resolveNerdFontsEnabled(nerdFontsAuto, envOf(map[string]string{"TERM_PROGRAM": "ghostty"})))
	require.False(tt, resolveNerdFontsEnabled(nerdFontsAuto, envOf(map[string]string{"TERM": "xterm-256color"})))

	mode, err := parseNerdFontsMode("auto")
	require.NoError(tt, err)
	require.Equal(tt, nerdFontsAuto, mode)
	mode, err = parseNerdFontsMode("true")
	require.NoError(tt, err)
	require.Equal(tt, nerdFontsOn, mode)
	mode, err = parseNerdFontsMode("false")
	require.NoError(tt, err)
	require.Equal(tt, nerdFontsOff, mode)
	_, err = parseNerdFontsMode("maybe")
	require.Error(tt, err)

	// saveStartupConfig preserves nerd-fonts when saving other view defaults.
	cfgPath := filepath.Join(tt.TempDir(), "aside", "config.yaml")
	nf := "true"
	require.NoError(tt, saveStartupConfig(cfgPath, startupConfig{NerdFonts: &nf}))
	wrap := false
	require.NoError(tt, saveStartupConfig(cfgPath, startupConfig{Wrap: &wrap}))
	reloaded, err := readStartupConfig(cfgPath, true)
	require.NoError(tt, err)
	require.NotNil(tt, reloaded.NerdFonts)
	require.Equal(tt, "true", *reloaded.NerdFonts)
}

func TestHeaderNerdFontIconsAndFlushDocking(tt *testing.T) {
	tt.Cleanup(func() { t.SetNerdFontsEnabled(false) })
	a := appFixture(tt)
	a.meta = worktreeEntry{Worktree: Worktree{Path: "/fixture/retry", Branch: "feat/retry"}, Project: "relay", ReviewID: a.review.ID, Source: "branch:main"}
	a.review.Source = "branch:main"
	a.incoming = []incomingReview{{ReviewID: "inc-77", Label: "PR #77"}}
	a.setWorktrees([]worktreeEntry{
		a.meta,
		{Worktree: Worktree{Path: "/other", Branch: "other"}, Project: "relay", ReviewID: "other", Unread: 2},
	})

	t.SetNerdFontsEnabled(false)
	plainHeader := strings.Split(t.RenderToPlainString(a, 120, 20), "\n")[0]
	require.Contains(tt, plainHeader, "▸ PR #77 ready")
	require.True(tt, strings.HasSuffix(plainHeader, " ● 2 new "), "expected unread badge flush-right: %q", plainHeader)
	require.NotContains(tt, plainHeader, nfMail)

	t.SetNerdFontsEnabled(true)
	nfHeader := strings.Split(t.RenderToPlainString(a, 120, 20), "\n")[0]
	require.Contains(tt, nfHeader, nfGitBranch+" retry")
	require.Contains(tt, nfHeader, nfGitPR+" #77")
	require.True(tt, strings.HasSuffix(nfHeader, " "+nfMail+" 2 "), "expected Nerd Font mail badge flush-right: %q", nfHeader)
}

func TestFooterRefreshShimmerAndCtrlRInPrompts(tt *testing.T) {
	a := appFixture(tt)
	a.captured = "before"
	a.setWorktrees([]worktreeEntry{
		{Worktree: Worktree{Path: "/fixture", Main: true}, Project: "fixture", ReviewID: a.review.ID, Fingerprint: "after"},
	})
	require.False(tt, a.refreshShimmer.IsRunning())
	staleFooter := strings.Split(t.RenderToPlainString(a, 110, 20), "\n")[19]
	require.Contains(tt, staleFooter, "^r Refresh")
	require.NotContains(tt, staleFooter, "Refreshing")

	// Activating refresh starts the shimmer and swaps ^r Refresh -> Refreshing.
	a.refreshingLocal = a.review.ID
	a.bump()
	require.True(tt, a.refreshShimmer.IsRunning(), "shimmer must run while refreshing")
	refreshFooter := strings.Split(t.RenderToPlainString(a, 110, 20), "\n")[19]
	require.Contains(tt, refreshFooter, "Refreshing")
	require.NotContains(tt, refreshFooter, "^r Refresh")

	// Clearing refresh stops the shimmer cleanly.
	a.refreshingLocal = ""
	a.bump()
	require.False(tt, a.refreshShimmer.IsRunning(), "shimmer must stop once refresh finishes")

	// ^r and ^t stay active when a text prompt (like file filter) is focused.
	a.filtering.Set(true)
	keys := keyNames(a.Keybinds())
	require.Contains(tt, keys, "ctrl+r")
	require.Contains(tt, keys, "ctrl+t")
	a.filtering.Set(false)

	// Guard refresh when composer is open.
	selectNewLine(a)
	a.beginComment()
	a.refresh()
	require.True(tt, a.editing.Peek())
	require.Contains(tt, a.status.Peek(), "before refreshing")
}

func TestFooterLiveAnchorPreviewAndClickActions(tt *testing.T) {
	a := appFixture(tt)
	p := t.NewPilot(tt, a, 120, 24)
	selectNewLine(a)
	a.bump()
	p.Advance(time.Millisecond)

	lines := strings.Split(p.ScreenText(), "\n")
	footer := lines[len(lines)-1]
	require.Contains(tt, footer, "NEW L5 · 1 line")
	require.Contains(tt, footer, "c comment")
	require.True(tt, strings.HasSuffix(footer, "^p Commands "), "expected Commands flush-right: %q", footer)

	// Clicking ^p Commands in the footer opens the command palette.
	p.Click("aside-footer-palette")
	require.True(tt, a.palette.Visible.Peek())
}

func TestToastsNotifyAndSuppressNavigationChatter(tt *testing.T) {
	a := calcApp(tt)
	require.Equal(tt, 0, a.toasts.Len())

	// Category 2 navigation and cursor toggling should NOT fire toasts.
	a.moveCursor(1, false)
	a.toggleCursorMode()
	a.moveCursor(1, false)
	require.Equal(tt, 0, a.toasts.Len(), "hunk and line cursor navigation should not spawn toasts")

	// Category 2 saving a draft and arming discard confirmation should NOT fire toasts.
	a.beginComment()
	a.editor.SetText("Check boundary condition.")
	a.saveComment()
	require.Equal(tt, 0, a.toasts.Len(), "explicitly saving a comment should not spawn a toast")
	a.discardDraft()
	require.Equal(tt, 0, a.toasts.Len(), "arming discard confirmation should not spawn a toast")
	a.cancelDiscard()
	require.Equal(tt, 0, a.toasts.Len())

	// Category 3 view toggle fires an info toast and renders above the footer.
	a.toggleWrap()
	require.Equal(tt, 1, a.toasts.Len())
	screen := t.RenderToPlainString(a, 110, 24)
	require.Contains(tt, screen, "Line wrap off")
}
