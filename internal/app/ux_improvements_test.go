package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	uv "github.com/darrenburns/ultraviolet"
	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func renderTwice(a *Aside, w, h int) (*uv.Buffer, *t.Renderer) {
	buf := uv.NewBuffer(w, h)
	fm := t.NewFocusManager()
	fm.SetRootWidget(a)
	focused := t.NewAnySignal[t.Focusable](nil)
	hovered := t.NewAnySignal[t.Widget](nil)
	r := t.NewRenderer(buf, w, h, fm, focused, hovered)
	focusables := r.Render(a)
	fm.SetFocusables(focusables)
	focused.Set(fm.Focused())
	buf = uv.NewBuffer(w, h)
	r = t.NewRenderer(buf, w, h, fm, focused, hovered)
	r.Render(a)
	return buf, r
}

func bufferText(buf *uv.Buffer) string {
	var b strings.Builder
	bounds := buf.Bounds()
	for y := 0; y < bounds.Dy(); y++ {
		for x := 0; x < bounds.Dx(); x++ {
			cell := buf.CellAt(x, y)
			if cell == nil || cell.Content == "" {
				b.WriteByte(' ')
			} else {
				b.WriteString(cell.Content)
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// --- Item #4: Collapsible resolved threads & tightened card chrome ---

func TestResolvedThreadsCollapseAndToggle(tt *testing.T) {
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{
		{Key: "open-1", Snapshot: a.review.Current, Path: "main.go", Side: "new", Start: 4, End: 4, Kind: "finding", Body: "Keep this open."},
		{Key: "done-1", Snapshot: a.review.Current, Path: "main.go", Side: "new", Start: 5, End: 5, Kind: "finding", Body: "Already fixed this one."},
	}, true)
	require.NoError(tt, err)
	r, err = a.store.SetStatus(r.ID, r.Threads[1].ID, "resolved", localUser)
	require.NoError(tt, err)
	a.apply(r)

	resolvedID := r.Threads[1].ID
	require.False(tt, a.isThreadCollapsed(a.review.Threads[0]))
	require.True(tt, a.isThreadCollapsed(a.review.Threads[1]))

	buf, _ := renderTwice(a, 120, 40)
	// Collapsed resolved card occupies exactly 1 row; open card is multi-row.
	require.Equal(tt, 1, a.threadBounds[resolvedID].Height)
	require.Greater(tt, a.threadBounds[r.Threads[0].ID].Height, 4)
	screen := bufferText(buf)
	require.Contains(tt, screen, "RESOLVED")
	require.Contains(tt, screen, "Already fixed this one.")

	// Focusing resolved thread and pressing Enter expands it.
	a.focusComment(resolvedID)
	a.cursor = nil
	a.toggleCursorMode()
	require.False(tt, a.isThreadCollapsed(a.review.Threads[1]))
	renderTwice(a, 120, 40)
	require.Greater(tt, a.threadBounds[resolvedID].Height, 4)

	// Pressing Enter again collapses it back.
	a.toggleCursorMode()
	require.True(tt, a.isThreadCollapsed(a.review.Threads[1]))
}

func TestHideResolvedToggleFiltersNavigatorAndStepping(tt *testing.T) {
	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{
		{Key: "open-1", Snapshot: a.review.Current, Path: "main.go", Side: "new", Start: 4, End: 4, Kind: "finding", Body: "Open item"},
		{Key: "done-1", Snapshot: a.review.Current, Path: "main.go", Side: "new", Start: 5, End: 5, Kind: "finding", Body: "Resolved item"},
	}, true)
	require.NoError(tt, err)
	r, err = a.store.SetStatus(r.ID, r.Threads[1].ID, "resolved", localUser)
	require.NoError(tt, err)
	a.apply(r)

	require.Len(tt, a.navigatorThreads(), 2)
	a.toggleHideResolved()
	require.True(tt, a.hideResolved.Peek())
	require.Len(tt, a.navigatorThreads(), 1)
	require.Equal(tt, r.Threads[0].ID, a.navigatorThreads()[0].ID)

	// Stepping with nextThread stays on open threads only.
	a.nextThread(1)
	require.Equal(tt, r.Threads[0].ID, a.activeThread)
	a.nextThread(1)
	require.Equal(tt, r.Threads[0].ID, a.activeThread)

	// Navigator still renders the toggle even if all threads are resolved.
	r, err = a.store.SetStatus(r.ID, r.Threads[0].ID, "resolved", localUser)
	require.NoError(tt, err)
	a.apply(r)
	require.Len(tt, a.navigatorThreads(), 0)
	buf, _ := renderTwice(a, 120, 40)
	require.Contains(tt, bufferText(buf), "2 hidden · Show (H)")
}

func TestDedentTextStripsCommonIndentation(tt *testing.T) {
	raw := "\n\t\tif ok {\n\t\t\treturn val\n\t\t}\n\n"
	want := "if ok {\n    return val\n}"
	require.Equal(tt, want, dedentText(raw))
}

func TestDraftButtonsResponsiveRowLayout(tt *testing.T) {
	a := appFixture(tt)
	selectNewLine(a)
	a.beginComment()
	a.editor.SetText("Check this.")
	a.saveComment()

	// Wide terminal: Edit, Discard, Submit feedback share one row.
	bufWide, _ := renderTwice(a, 120, 30)
	require.True(tt, a.wideViewer.Peek())
	foundSingleRow := false
	for _, line := range strings.Split(bufferText(bufWide), "\n") {
		if strings.Contains(line, "Edit") && strings.Contains(line, "Discard") && strings.Contains(line, "Submit review") {
			foundSingleRow = true
			break
		}
	}
	require.True(tt, foundSingleRow, "expected Edit, Discard, and Submit review on one row at 120 cols")

	// Narrow terminal: Submit review wraps cleanly to a second row.
	bufNarrow, _ := renderTwice(a, 65, 30)
	require.False(tt, a.wideViewer.Peek())
	textNarrow := bufferText(bufNarrow)
	require.Contains(tt, textNarrow, "Edit")
	require.Contains(tt, textNarrow, "Discard")
	require.Contains(tt, textNarrow, "Submit review")
}

// --- Item #5: In-diff search & jump-to-line ---

func TestInDiffSearchMatchesAcrossSectionsAndSteps(tt *testing.T) {
	a := appFixture(tt)
	// Add a comment in the middle so main.go is split into two code sections.
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{
		{Key: "mid", Snapshot: a.review.Current, Path: "main.go", Side: "new", Start: 4, End: 4, Kind: "finding", Body: "Mid comment"},
	}, true)
	require.NoError(tt, err)
	a.apply(r)
	renderTwice(a, 110, 35)

	a.openDiffSearch()
	a.diffSearch.SetText("hello")
	a.updateSearchMatches(true)
	require.GreaterOrEqual(tt, len(a.searchMatches), 2, "expected matches in both removed and added Hello lines")

	first := a.searchIndex
	a.stepSearchMatch(1)
	require.Equal(tt, (first+1)%len(a.searchMatches), a.searchIndex)
	a.stepSearchMatch(-1)
	require.Equal(tt, first, a.searchIndex)

	// Search bar displays match counter in rendered output.
	buf, _ := renderTwice(a, 110, 35)
	screen := bufferText(buf)
	require.Contains(tt, screen, "Find")
	require.Contains(tt, screen, fmt.Sprintf("%d/%d", a.searchIndex+1, len(a.searchMatches)))

	// Unicode match works accurately too.
	a.diffSearch.SetText("世界")
	a.updateSearchMatches(true)
	require.Len(tt, a.searchMatches, 1)

	a.closeDiffSearch()
	require.False(tt, a.searching.Peek())
	require.Empty(tt, a.searchMatches)
}

func TestJumpToLineExpandsCollapsedGapAndSupportsOldSide(tt *testing.T) {
	a, _ := contentApp(tt)
	renderTwice(a, 110, 30)

	// Line 15 is inside a hidden gap between hunks in long.txt.
	_, exactBefore := a.findFileRowForLine("new", 15)
	require.False(tt, exactBefore, "line 15 should start hidden in a collapsed gap")

	a.openJumpToLine()
	a.executeJumpToLine("15")
	require.False(tt, a.jumping.Peek())
	row, exactAfter := a.findFileRowForLine("new", 15)
	require.True(tt, exactAfter, "jumping to line 15 should auto-expand its collapsed gap")
	require.NotNil(tt, a.cursor)
	require.Equal(tt, row, a.cursor.Head)

	// Old-side syntax works as well.
	side, num, err := parseJumpTarget("old:30")
	require.NoError(tt, err)
	require.Equal(tt, "old", side)
	require.Equal(tt, 30, num)

	_, _, err = parseJumpTarget("notanumber")
	require.Error(tt, err)
}

// --- Item #7: Compact sidebar directory chains, badges, truncation, responsive switcher ---

func TestBuildDiffTreeCompactsSingleChildDirectoryChains(tt *testing.T) {
	files := []*DiffFile{
		testDiffFile("internal/app/sub/deep/handler.go", 5, 2),
		testDiffFile("internal/app/sub/deep/handler_test.go", 3, 0),
		testDiffFile("cmd/aside/main.go", 1, 0),
	}
	roots, lookup, ordered := buildDiffTree(files)
	require.Len(tt, roots, 2)
	require.Equal(tt, "cmd/aside", roots[0].Data.Name)
	require.Equal(tt, "cmd/aside", roots[0].Data.Path)
	require.Len(tt, roots[0].Children, 1)
	require.Equal(tt, "main.go", roots[0].Children[0].Data.Name)

	require.Equal(tt, "internal/app/sub/deep", roots[1].Data.Name)
	require.Equal(tt, "internal/app/sub/deep", roots[1].Data.Path)
	require.Len(tt, roots[1].Children, 2)
	require.Equal(tt, []int{0, 0}, lookup["cmd/aside/main.go"])
	require.Equal(tt, []string{"cmd/aside/main.go", "internal/app/sub/deep/handler.go", "internal/app/sub/deep/handler_test.go"}, ordered)
}

func TestSidebarFileStatusAndCommentBadges(tt *testing.T) {
	require.Equal(tt, "A", func() string { b, _ := diffFileStatus(&DiffFile{NewPath: "a.go"}); return b }())
	require.Equal(tt, "D", func() string { b, _ := diffFileStatus(&DiffFile{OldPath: "d.go"}); return b }())
	require.Equal(tt, "R", func() string { b, _ := diffFileStatus(&DiffFile{OldPath: "old.go", NewPath: "new.go"}); return b }())
	require.Equal(tt, "M", func() string { b, _ := diffFileStatus(&DiffFile{OldPath: "m.go", NewPath: "m.go", Additions: 1}); return b }())
	require.Equal(tt, "", func() string { b, _ := diffFileStatus(&DiffFile{DisplayPath: "u.go"}); return b }())

	a := appFixture(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{annotation(a.review, "c1")}, true)
	require.NoError(tt, err)
	a.apply(r)
	buf, _ := renderTwice(a, 110, 30)
	screen := bufferText(buf)
	require.Contains(tt, screen, "●1")
	require.Contains(tt, screen, "M main.go")
}

func TestSwitcherResponsiveWidthAndTruncation(tt *testing.T) {
	a := appFixture(tt)
	a.worktrees = []worktreeEntry{
		{
			Worktree: Worktree{Path: "/tmp/wt-1", Branch: "feature/extremely-long-branch-name-that-would-overflow"},
			Project:  "very-long-organization-repository-name",
			ReviewID: a.review.ID,
			Activity: time.Now().Add(-5 * time.Minute),
		},
		{
			Worktree: Worktree{Path: "/tmp/wt-2", Branch: "fix/overflow-regression-test"},
			Project:  "another-super-long-project-name",
			Unread:   3,
			Waiting:  time.Now().Add(-2 * time.Minute),
			Activity: time.Now().Add(-2 * time.Minute),
		},
	}
	a.openSwitcher()
	buf, _ := renderTwice(a, 62, 24)
	screen := bufferText(buf)
	// Right-aligned status & age must remain visible even at 62 columns!
	require.Contains(tt, screen, "current")
	require.Contains(tt, screen, "3 new")
	require.Contains(tt, screen, "5m")
	require.Contains(tt, screen, "2m")
}

// --- Item #9: UI state persistence, config defaults, source-line anchoring, next unseen ---

func TestPersistSeenFilesAndUIPrefsAcrossRestarts(tt *testing.T) {
	a := appFixture(tt)
	a.markSeen()
	require.True(tt, a.isSeen("main.go"))

	a.split.DividerPosition.Set(0.32)
	a.reviewSplit.DividerPosition.Set(0.62)
	a.toggleHideResolved()

	// Create a brand new Aside pointing at the same store and review.
	restarted := NewAside(a.store, a.review, DefaultAsideInitialState())
	require.True(tt, restarted.isSeen("main.go"), "seen file mark should persist across restarts")
	require.InDelta(tt, 0.32, restarted.split.DividerPosition.Peek(), 0.001)
	require.InDelta(tt, 0.62, restarted.reviewSplit.DividerPosition.Peek(), 0.001)
	require.True(tt, restarted.hideResolved.Peek())

	restarted.clearSeen()
	restarted2 := NewAside(a.store, a.review, DefaultAsideInitialState())
	require.False(tt, restarted2.isSeen("main.go"), "clearSeen should clear persisted marks")
}

func TestSaveCurrentDefaultsWritesValidConfigYAML(tt *testing.T) {
	a := appFixture(tt)
	cfgPath := filepath.Join(tt.TempDir(), "aside", "config.yaml")
	require.NoError(tt, os.MkdirAll(filepath.Dir(cfgPath), 0700))
	require.NoError(tt, os.WriteFile(cfgPath, []byte("open-unread: false\n"), 0600))
	a.configPath = cfgPath
	a.mode.Set(DiffLayoutSideBySide)
	a.hardWrap.Set(false)
	a.ignoreWhitespace.Set(true)
	a.sidebarGradient.Set(sidebarGradientOff)
	t.SetTheme(t.ThemeNameCatppuccin)
	tt.Cleanup(func() { t.SetTheme(t.ThemeNameObsidianTide) })

	a.saveCurrentDefaults()
	cfg, err := readStartupConfig(cfgPath, true)
	require.NoError(tt, err)
	require.NotNil(tt, cfg.View)
	require.Equal(tt, "split", *cfg.View)
	require.NotNil(tt, cfg.Wrap)
	require.False(tt, *cfg.Wrap)
	require.NotNil(tt, cfg.IgnoreWhitespace)
	require.True(tt, *cfg.IgnoreWhitespace)
	require.NotNil(tt, cfg.Theme)
	require.Equal(tt, t.ThemeNameCatppuccin, *cfg.Theme)
	require.NotNil(tt, cfg.SidebarGradient)
	require.Equal(tt, sidebarGradientOff, *cfg.SidebarGradient)
	require.NotNil(tt, cfg.OpenUnread)
	require.False(tt, *cfg.OpenUnread, "existing open-unread preference should be preserved")
}

func TestSourceLineScrollAnchoringAcrossLayoutAndWrapToggles(tt *testing.T) {
	a, _ := contentApp(tt)
	a.toggleWholeFile()
	renderTwice(a, 110, 14)

	// Scroll to around line 18 (mid-file, away from EOF clamping).
	a.scroll.Offset.Set(18)
	renderTwice(a, 110, 14)
	before, ok := a.topVisibleSourceLine()
	require.True(tt, ok)
	require.Greater(tt, before.Line, 12)

	// Toggle wrap off: should keep the exact same top visible source line.
	a.toggleWrap()
	renderTwice(a, 110, 14)
	afterWrap, ok := a.topVisibleSourceLine()
	require.True(tt, ok)
	require.Equal(tt, before.Line, afterWrap.Line)

	// Toggle to split view: should still anchor on the exact same source line.
	a.toggleLayout()
	renderTwice(a, 110, 14)
	afterSplit, ok := a.topVisibleSourceLine()
	require.True(tt, ok)
	require.Equal(tt, before.Line, afterSplit.Line)
}

func TestNextUnseenFileCyclesAndReportsCompletion(tt *testing.T) {
	a := appFixture(tt)
	a.allFiles.Set(true)
	a.rebuildFiles()
	require.GreaterOrEqual(tt, len(a.paths), 2)

	first := a.active
	a.markSeen()
	a.nextUnseenFile()
	require.NotEqual(tt, first, a.active)
	require.False(tt, a.isSeen(a.active))

	a.markSeen()
	a.nextUnseenFile()
	require.Equal(tt, "All files marked seen", a.status.Peek())
}

// --- Item #10: Embedded drag autoscroll, auto-grow composer, shared MaxScrollX, -w, narrow split ---

func TestEmbeddedDragAutoscrollScrollsParentViewport(tt *testing.T) {
	a, _ := contentApp(tt)
	a.toggleWholeFile()
	renderTwice(a, 110, 18)

	require.Equal(tt, 0, a.scroll.Offset.Peek())
	sec := a.sections[0].Code
	require.NotNil(tt, sec)
	dv := DiffView{
		State:          sec,
		Embedded:       true,
		EmbeddedScroll: a.embeddedScrollBridge(sec),
		LayoutMode:     DiffLayoutUnified,
		HardWrap:       true,
	}
	// Start selection near top and drag past bottom of 18-row viewport.
	dv.OnMouseDown(t.MouseEvent{LocalX: 12, LocalY: 2, Button: uv.MouseLeft})
	require.True(tt, sec.SelectionDragging())
	dv.OnMouseMove(t.MouseEvent{LocalX: 12, LocalY: 20})
	require.Greater(tt, a.scroll.Offset.Peek(), 0, "dragging past bottom of embedded viewport should scroll parent ScrollState")
	dv.OnMouseUp(t.MouseEvent{LocalX: 12, LocalY: 20, Button: uv.MouseLeft})
	require.False(tt, sec.SelectionDragging())
}

func TestComposerAutoGrowsAndScrollsDiffWhileComposing(tt *testing.T) {
	a, _ := contentApp(tt)
	a.toggleWholeFile()
	renderTwice(a, 110, 24)

	selectNewLine(a)
	a.beginComment()
	require.Equal(tt, 3, a.composerHeight(), "empty composer starts at 3 content lines")

	a.editor.SetText(strings.Repeat("line\n", 7))
	require.Equal(tt, 8, a.composerHeight(), "8 lines of text = 8")

	a.editor.SetText(strings.Repeat("line\n", 25))
	require.Equal(tt, 12, a.composerHeight(), "composer caps at 12 content lines")

	// Ctrl+D / Ctrl+U from inlineComposer scroll the underlying diff.
	a.scroll.Offset.Set(0)
	kb := inlineComposer{app: a}.Keybinds()
	var downAction, upAction func()
	for _, k := range kb {
		if k.Key == "ctrl+d" {
			downAction = k.Action
		}
		if k.Key == "ctrl+u" {
			upAction = k.Action
		}
	}
	require.NotNil(tt, downAction)
	require.NotNil(tt, upAction)
	downAction()
	require.Greater(tt, a.scroll.Offset.Peek(), 0)
	upAction()
	require.Equal(tt, 0, a.scroll.Offset.Peek())
}

func TestHorizontalScrollStaysSynchronizedAcrossCommentSplitSections(tt *testing.T) {
	a := appFixture(tt)
	longLine := strings.Repeat("x", 160)
	diff := strings.Join([]string{
		"diff --git a/main.go b/main.go",
		"--- a/main.go",
		"+++ b/main.go",
		"@@ -1,6 +1,6 @@",
		" package main",
		" func short1() {}",
		"-func old() {}",
		"+func new() {}",
		" func short2() {}",
		"-" + longLine + "A",
		"+" + longLine + "B",
		"",
	}, "\n")
	r, err := a.store.Open(a.review.Repo, a.review.Title, a.review.Source, ReviewSnapshot{Diff: diff, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r, err = a.store.Publish(r.ID, "agent", []AnnotationInput{
		{Key: "split-here", Snapshot: r.Current, Path: "main.go", Side: "new", Start: 3, End: 3, Kind: "finding", Body: "Splits short top section from long bottom section"},
	}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.toggleWrap() // wrap off
	renderTwice(a, 100, 30)

	var codeSections []*DiffViewState
	for _, s := range a.sections {
		if s.Code != nil {
			codeSections = append(codeSections, s.Code)
		}
	}
	require.Len(tt, codeSections, 2)

	// Scroll far right, then back left: both sections stay at exact same ScrollX!
	require.True(tt, a.scrollHorizontal(50))
	require.Equal(tt, codeSections[0].ScrollX.Peek(), codeSections[1].ScrollX.Peek())
	require.Equal(tt, 50, codeSections[0].ScrollX.Peek())

	require.True(tt, a.scrollHorizontal(-20))
	require.Equal(tt, codeSections[0].ScrollX.Peek(), codeSections[1].ScrollX.Peek())
	require.Equal(tt, 30, codeSections[0].ScrollX.Peek())
}

func TestIgnoreWhitespaceFiltersWhitespaceOnlyHunksAndFiles(tt *testing.T) {
	raw := strings.Join([]string{
		"diff --git a/ws_only.go b/ws_only.go",
		"--- a/ws_only.go",
		"+++ b/ws_only.go",
		"@@ -1,3 +1,3 @@",
		" package main",
		"-  func a() {}",
		"+    func a() {}",
		" // end",
		"diff --git a/mixed.go b/mixed.go",
		"--- a/mixed.go",
		"+++ b/mixed.go",
		"@@ -1,5 +1,5 @@",
		" package main",
		"-  func indentOnly() {}",
		"-  return oldVal",
		"+    func indentOnly() {}",
		"+    return newVal",
		" // end",
		"",
	}, "\n")
	doc, err := parseUnifiedDiff(raw)
	require.NoError(tt, err)
	require.Len(tt, doc.Files, 2)

	filtered := filterWhitespaceDocument(doc)
	require.Len(tt, filtered.Files, 1, "whitespace-only file should be excluded under -w")
	require.Equal(tt, "mixed.go", filtered.Files[0].DisplayPath)
	require.Equal(tt, 1, filtered.Files[0].Additions)
	require.Equal(tt, 1, filtered.Files[0].Deletions)
	// Exact source line numbers must remain preserved.
	var foundAdd DiffLine
	for _, l := range filtered.Files[0].Hunks[0].Lines {
		if l.Kind == DiffLineAdd {
			foundAdd = l
		}
	}
	require.Equal(tt, 3, foundAdd.NewLine)
}

func TestNarrowSplitAutoHidesSidebarAndFallsBackBelow80Cols(tt *testing.T) {
	a := appFixture(tt)
	// 94 cols: entering split auto-hides sidebar so split gets full 94 cols.
	renderTwice(a, 94, 30)
	require.True(tt, a.sidebarVisible.Peek())
	a.toggleLayout()
	require.Equal(tt, DiffLayoutSideBySide, a.mode.Peek())
	require.Equal(tt, DiffLayoutSideBySide, a.displayMode())
	require.False(tt, a.sidebarVisible.Peek(), "sidebar should auto-hide below 104 cols in split view")

	// Returning to unified restores the auto-hidden sidebar.
	a.toggleLayout()
	require.Equal(tt, DiffLayoutUnified, a.mode.Peek())
	require.True(tt, a.sidebarVisible.Peek(), "sidebar should restore when returning to unified")

	// 70 cols: even without sidebar it's < 80 cols, so displayMode falls back to unified.
	renderTwice(a, 70, 30)
	a.toggleLayout()
	require.Equal(tt, DiffLayoutSideBySide, a.mode.Peek())
	require.Equal(tt, DiffLayoutUnified, a.displayMode(), "below 80 cols should fall back to unified layout")
}
