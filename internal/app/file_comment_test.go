package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	t "github.com/darrenburns/terma"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

const binaryDiffFixture = `diff --git a/logo.png b/logo.png
new file mode 100644
index 0000000..1111111
Binary files /dev/null and b/logo.png differ
diff --git a/main.go b/main.go
index 0000000..1111111 100644
--- a/main.go
+++ b/main.go
@@ -1,3 +1,4 @@
 package main
 
+// Hello greets the caller.
 func main() {}
`

func TestFileCommentValidationPersistenceAndMarkdown(tt *testing.T) {
	store, r := newTestReview(tt)

	// Changed file, unchanged file (present in snap.Files), and idempotent retry all succeed.
	inputs := []AnnotationInput{
		{Key: "file-main", Snapshot: r.Current, Path: "main.go", Side: "file", Kind: "explanation", Body: "Owns the greeting entry point."},
		{Key: "file-readme", Snapshot: r.Current, Path: "README.md", Side: "file", Kind: "finding", Body: "Document the new greeting output here."},
	}
	r, err := store.Publish(r.ID, "agent", inputs, true)
	require.NoError(tt, err)
	require.Len(tt, r.Threads, 2)

	// Retry with identical content is idempotent.
	r, err = store.Publish(r.ID, "agent", inputs, true)
	require.NoError(tt, err)
	require.Len(tt, r.Threads, 2)

	anchor := r.Threads[0].Anchor
	require.True(tt, anchor.IsFile())
	require.Equal(tt, "file", anchor.Side)
	require.Equal(tt, 0, anchor.Start)
	require.Equal(tt, 0, anchor.End)
	require.Empty(tt, anchor.Quote)
	oldR, newR := anchor.Ranges()
	require.False(tt, oldR.valid())
	require.False(tt, newR.valid())
	require.False(tt, anchor.Covers("new", 1))
	require.False(tt, anchor.Covers("old", 1))
	require.Equal(tt, "FILE", anchor.Label())
	require.Equal(tt, "file", compactAnchorLabel(anchor))
	require.Equal(tt, "file", shortStepAnchorLabel(anchor))

	// Round-trips cleanly through JSON persistence.
	loaded, err := (ReviewStore{Dir: store.Dir}).Read(r.ID)
	require.NoError(tt, err)
	require.Equal(tt, r, loaded)

	// Markdown export formats whole-file comments cleanly without a blank code block.
	md := feedbackMarkdown(r, 0)
	require.Contains(tt, md, "## main.go — whole file [open]")
	require.Contains(tt, md, "## README.md — whole file [open]")
	require.Contains(tt, md, "Owns the greeting entry point.")
	require.NotContains(tt, md, "\n    \n")

	// Reject line coordinates combined with side "file".
	for _, bad := range []AnnotationInput{
		{Key: "bad-start", Snapshot: r.Current, Path: "main.go", Side: "file", Start: 1, End: 2, Kind: "finding", Body: "Nope"},
		{Key: "bad-old", Snapshot: r.Current, Path: "main.go", Side: "file", Old: &LineRange{1, 1}, Kind: "finding", Body: "Nope"},
		{Key: "bad-new", Snapshot: r.Current, Path: "main.go", Side: "file", New: &LineRange{1, 1}, Kind: "finding", Body: "Nope"},
		{Key: "bad-missing", Snapshot: r.Current, Path: "missing.go", Side: "file", Kind: "finding", Body: "Nope"},
	} {
		_, err = store.Publish(r.ID, "agent", []AnnotationInput{bad}, true)
		require.Error(tt, err)
	}

	// Corrupt persisted file anchor with stray line numbers fails parseReview.
	corrupt := *loaded
	corrupt.Threads[0].Anchor.Start = 3
	raw, err := json.Marshal(&corrupt)
	require.NoError(tt, err)
	path, err := store.path(r.ID)
	require.NoError(tt, err)
	require.NoError(tt, os.WriteFile(path, raw, 0600))
	_, err = store.Read(r.ID)
	require.Error(tt, err)
}

func TestFileCommentOnGitRepoUnchangedAndBinaryFiles(tt *testing.T) {
	// Real git repository with an unchanged text file and an unchanged binary file.
	repo := fixtureRepo(tt)
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Fixture\n"), 0600))
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "icon.bin"), []byte{0x00, 0x89, 0x50, 0x4e, 0x47}, 0600))
	testGit(tt, repo, "add", "README.md", "icon.bin")
	testGit(tt, repo, "commit", "-qm", "add unchanged files")

	store := ReviewStore{Dir: tt.TempDir()}
	r, err := openReview(store, repo, "", "HEAD", "")
	require.NoError(tt, err)

	// Unchanged text and binary files (neither in diff) both accept whole-file comments.
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{
		{Key: "unchanged-readme", Snapshot: r.Current, Path: "README.md", Side: "file", Kind: "explanation", Body: "Project overview lives here."},
		{Key: "unchanged-icon", Snapshot: r.Current, Path: "icon.bin", Side: "file", Kind: "explanation", Body: "Unchanged binary asset."},
	}, true)
	require.NoError(tt, err)
	require.Len(tt, r.Threads, 2)
	require.True(tt, r.Threads[0].Anchor.IsFile())
	require.True(tt, r.Threads[1].Anchor.IsFile())

	// Nonexistent path in real git repo is rejected.
	_, err = store.Publish(r.ID, "agent", []AnnotationInput{
		{Key: "nope", Snapshot: r.Current, Path: "does-not-exist.go", Side: "file", Kind: "explanation", Body: "Missing"},
	}, true)
	require.ErrorContains(tt, err, "not in this snapshot")

	// Binary file in diff allows whole-file comment (unlike line comments).
	binStore := ReviewStore{Dir: tt.TempDir()}
	br, err := binStore.Open("/binrepo", "Binary review", "worktree", ReviewSnapshot{Diff: binaryDiffFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)

	_, err = binStore.Publish(br.ID, "agent", []AnnotationInput{
		{Key: "bin-line", Snapshot: br.Current, Path: "logo.png", Side: "new", Start: 1, End: 1, Kind: "finding", Body: "Line comment fails"},
	}, true)
	require.ErrorContains(tt, err, "binary")

	br, err = binStore.Publish(br.ID, "agent", []AnnotationInput{
		{Key: "bin-file", Snapshot: br.Current, Path: "logo.png", Side: "file", Kind: "explanation", Body: "New high-DPI logo asset."},
	}, true)
	require.NoError(tt, err)
	require.Len(tt, br.Threads, 1)
	require.True(tt, br.Threads[0].Anchor.IsFile())
}

func TestFileCommentWalkthroughMCPAndUI(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)

	ctx := context.Background()
	server := newMCPServer(store, mcpScope{repo: r.Repo, bound: true})
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	s, c := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, s, nil)
	require.NoError(tt, err)
	defer ss.Close()
	cs, err := client.Connect(ctx, c, nil)
	require.NoError(tt, err)
	defer cs.Close()

	call := func(name string, input ReviewRequest) *mcp.CallToolResult {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: input})
		require.NoError(tt, err)
		return res
	}

	// Publish a walkthrough mixing a whole-file stop and a targeted line finding.
	pub := call("aside_publish", ReviewRequest{
		ID:     r.ID,
		Author: "claude",
		Walkthrough: &WalkthroughInput{
			Key:     "file-wt",
			Title:   "Architecture tour",
			Summary: "Start with beta's role, then inspect the rename defect in alpha.",
		},
		Annotations: []AnnotationInput{
			{Key: "wt-beta-file", Title: "Beta module overview", Snapshot: r.Current, Path: "beta.go", Side: "file", Kind: "explanation", Body: "Defines shared sizing constants used across the package."},
			{Key: "wt-alpha-bug", Title: "Alpha rename defect", Snapshot: r.Current, Path: "alpha.go", Old: &LineRange{2, 2}, New: &LineRange{2, 2}, Kind: "finding", Body: "Renaming `a` to `alpha` breaks external callers."},
		},
	})
	require.False(tt, pub.IsError)

	// Untouched file-level explanation stop stays out of aside_feedback, while the finding stays in.
	fb := call("aside_feedback", ReviewRequest{ID: r.ID})
	require.False(tt, fb.IsError)
	var fbRes FeedbackResult
	require.NoError(tt, json.Unmarshal([]byte(fb.Content[0].(*mcp.TextContent).Text), &fbRes))
	require.Len(tt, fbRes.Threads, 1)
	require.Equal(tt, "alpha.go", fbRes.Threads[0].Anchor.Path)

	r, err = store.Read(r.ID)
	require.NoError(tt, err)

	a := NewAside(store, r, DefaultAsideInitialState())
	// Overview renders walkthrough with file-level step label.
	overview := t.RenderToPlainString(a, 110, 30)
	require.Contains(tt, overview, "Beta module overview")
	require.Contains(tt, overview, "beta.go · file")

	// Start walkthrough lands on Step 1 (whole-file comment) at section 0 before code!
	a.startWalkthrough()
	require.Equal(tt, "beta.go", a.active)
	require.Equal(tt, r.Threads[0].ID, a.activeThread)
	require.NotEmpty(tt, a.sections)
	require.NotNil(tt, a.sections[0].Thread, "file comment card must render before code at section 0")
	require.Equal(tt, r.Threads[0].ID, a.sections[0].Thread.ID)
	require.NotNil(tt, a.sections[1].Code, "code section follows the file comment card")
	require.Empty(tt, a.commentRanges(), "whole-file comments must not paint gutter rails on code lines")

	screen := t.RenderToPlainString(a, 110, 30)
	require.Contains(tt, screen, "Step 1/2 · Beta module overview · file")
	require.Contains(tt, screen, "Defines shared sizing constants")

	// Split view also places the whole-file card at section 0 before code.
	a.toggleLayout()
	require.NotNil(tt, a.sections[0].Thread)
	require.Equal(tt, r.Threads[0].ID, a.sections[0].Thread.ID)
	a.toggleLayout()

	// Marking the file walkthrough step done collapses it into a DONE bar showing FILE.
	a.toggleResolved()
	done, total := a.walkthroughProgress(a.activeWalkthrough())
	require.Equal(tt, 1, done)
	require.Equal(tt, 2, total)
	collapsed := t.RenderToPlainString(a, 110, 30)
	require.Contains(tt, collapsed, "FILE")
	require.Contains(tt, collapsed, "DONE")

	// Reopening and hiding the walkthrough hides the untouched file explanation card.
	a.toggleResolved()
	a.hideWalkthrough()
	require.NotNil(tt, a.sections[0].Code, "hiding walkthrough removes untouched file explanation card")

	// Restoring and replying promotes the file step to Comments and aside_feedback.
	a.showWalkthrough()
	a.focusComment(r.Threads[0].ID)
	a.beginReply()
	a.editor.SetText("Should Size be configurable?")
	a.saveComment()
	r, err = store.Submit(r.ID)
	require.NoError(tt, err)
	a.apply(r)

	fb = call("aside_feedback", ReviewRequest{ID: r.ID})
	require.NoError(tt, json.Unmarshal([]byte(fb.Content[0].(*mcp.TextContent).Text), &fbRes))
	require.Len(tt, fbRes.Threads, 2)
	require.Contains(tt, fbRes.Markdown, "## beta.go — whole file [open]")
	require.Contains(tt, fbRes.Markdown, "Should Size be configurable?")
}

func TestHumanFileCommentComposerSortingAndOutdated(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/binrepo", "Binary and Go", "worktree", ReviewSnapshot{Diff: binaryDiffFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)

	// Add a line comment on main.go first so we can verify whole-file comments sort before line comments.
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{
		{Key: "line-3", Snapshot: r.Current, Path: "main.go", Side: "new", Start: 3, End: 3, Kind: "finding", Body: "Line 3 comment."},
	}, true)
	require.NoError(tt, err)

	a := NewAside(store, r, DefaultAsideInitialState())

	// Overview guards cleanly against C.
	a.beginFileComment()
	require.False(tt, a.editing.Peek())

	// Open binary file and leave a whole-file comment with C.
	a.selectFile("logo.png")
	binScreen := t.RenderToPlainString(a, 110, 24)
	require.Contains(tt, binScreen, "Press C to comment on this file")
	a.beginFileComment()
	require.True(tt, a.editing.Peek())
	require.True(tt, a.pending.IsFile())
	require.True(tt, a.sections[0].Composer, "file comment composer renders at section 0")
	compScreen := t.RenderToPlainString(a, 110, 24)
	require.Contains(tt, compScreen, "New comment · file")
	a.editor.SetText("Check alpha channel transparency.")
	a.saveComment()
	require.False(tt, a.editing.Peek())
	require.NotNil(tt, a.sections[0].Thread)
	require.Equal(tt, "logo.png", a.sections[0].Thread.Anchor.Path)
	require.True(tt, a.sections[0].Thread.Anchor.IsFile())

	// Open main.go and leave a whole-file comment: it sorts before line 3 in Comments and renders at section 0.
	a.selectFile("main.go")
	a.beginFileComment()
	a.editor.SetText("Consider splitting main into smaller helpers.")
	a.saveComment()
	require.NotNil(tt, a.sections[0].Thread)
	require.True(tt, a.sections[0].Thread.Anchor.IsFile())

	threads := a.commentThreads()
	var mainThreads []ReviewThread
	for _, th := range threads {
		if th.Anchor.Path == "main.go" {
			mainThreads = append(mainThreads, th)
		}
	}
	require.Len(tt, mainThreads, 2)
	require.True(tt, mainThreads[0].Anchor.IsFile(), "whole-file comment must sort before line comments in same file")
	require.False(tt, mainThreads[1].Anchor.IsFile())

	// Capture a new snapshot so the file comment becomes outdated; it stays at section 0,
	// shows outdated, and O reports no quoted lines instead of rendering an empty quote box.
	updatedDiff := strings.ReplaceAll(binaryDiffFixture, "// Hello greets the caller.", "// Hello greets every caller.")
	r2, err := store.Open(r.Repo, r.Title, r.Source, ReviewSnapshot{Diff: updatedDiff, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	a.apply(r2)
	a.focusComment(mainThreads[0].ID)
	require.NotNil(tt, a.sections[0].Thread)
	require.Equal(tt, mainThreads[0].ID, a.sections[0].Thread.ID)

	outdatedScreen := t.RenderToPlainString(a, 110, 24)
	require.Contains(tt, outdatedScreen, "outdated")
	require.NotContains(tt, outdatedScreen, "old code")
	a.toggleOutdatedCode()
	require.False(tt, a.shownOutdated[mainThreads[0].ID])
}

func TestSnapshotAsideFileCommentWalkthrough(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/two", "Two files", "worktree", ReviewSnapshot{Diff: twoFileFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r, err = store.PublishWalkthrough(r.ID, "claude", &WalkthroughInput{
		Key:     "file-wt",
		Title:   "Architecture tour",
		Summary: "Start with beta's role, then inspect the rename defect in alpha.",
	}, []AnnotationInput{
		{Key: "wt-beta-file", Title: "Beta module overview", Snapshot: r.Current, Path: "beta.go", Side: "file", Kind: "explanation", Body: "Defines shared sizing constants used across the package."},
		{Key: "wt-alpha-bug", Title: "Alpha rename defect", Snapshot: r.Current, Path: "alpha.go", Old: &LineRange{2, 2}, New: &LineRange{2, 2}, Kind: "finding", Body: "Renaming `a` to `alpha` breaks external callers."},
	}, true)
	require.NoError(tt, err)

	a := NewAside(store, r, DefaultAsideInitialState())
	a.startWalkthrough()
	t.AssertSnapshot(tt, a, 110, 26, "Whole-file walkthrough step rendered at top of file above diff without gutter rails")
}

