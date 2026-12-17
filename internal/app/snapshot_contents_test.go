package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

// contentRepo has a 40-line file with changes near the top and bottom, and an
// unchanged helper file.
func contentRepo(tt *testing.T) (repo string, before, after string) {
	tt.Helper()
	repo = fixtureRepo(tt)
	var lines []string
	for i := 1; i <= 40; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	before = strings.Join(lines, "\n") + "\n"
	lines[2] = "line 03 changed"
	lines[29] = "line 30 changed"
	after = strings.Join(lines, "\n") + "\n"
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "long.txt"), []byte(before), 0600))
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "helper.txt"), []byte("alpha\nbeta\ngamma\n"), 0600))
	testGit(tt, repo, "add", "long.txt", "helper.txt")
	testGit(tt, repo, "commit", "-qm", "long file")
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "long.txt"), []byte(after), 0600))
	return repo, before, after
}

func contentsFor(snap ReviewSnapshot, path string) SnapshotFile {
	for _, file := range snap.Contents {
		if file.Path == path {
			return file
		}
	}
	return SnapshotFile{}
}

func TestCaptureStoresBothSidesOfChangedFiles(tt *testing.T) {
	repo, before, after := contentRepo(tt)
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "new.txt"), []byte("fresh\n"), 0600))
	require.NoError(tt, os.Remove(filepath.Join(repo, "helper.txt")))
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "image.bin"), []byte{0, 1, 2, 0}, 0600))
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := openReview(store, repo, "", "", "")
	require.NoError(tt, err)
	snap := r.Snapshots[r.Current]

	long := contentsFor(snap, "long.txt")
	require.Empty(tt, long.Missing)
	old, err := store.getBlob(long.Old)
	require.NoError(tt, err)
	require.Equal(tt, before, string(old))
	current, err := store.getBlob(long.New)
	require.NoError(tt, err)
	require.Equal(tt, after, string(current))

	added := contentsFor(snap, "new.txt")
	require.Empty(tt, added.Old, "an added file has no old side")
	require.NotEmpty(tt, added.New)
	deleted := contentsFor(snap, "helper.txt")
	require.NotEmpty(tt, deleted.Old)
	require.Empty(tt, deleted.New, "a deleted file has no new side")
	require.Equal(tt, "binary file", contentsFor(snap, "image.bin").Missing)

	lines, err := store.FileLines(r, r.Current, "long.txt", "new")
	require.NoError(tt, err)
	require.Len(tt, lines, 40)
	require.Equal(tt, "line 30 changed", lines[29])
	lines, err = store.FileLines(r, r.Current, "helper.txt", "new")
	require.NoError(tt, err)
	require.Empty(tt, lines)

	// Blobs are content-addressed; tampering is detected rather than displayed.
	path, _ := store.blobPath(long.New)
	require.NoError(tt, os.WriteFile(path, []byte("tampered\n"), 0600))
	_, err = store.FileLines(r, r.Current, "long.txt", "new")
	require.ErrorContains(tt, err, "corrupt")
}

func TestCaptureSkipsGitReadsForKnownBinaryFiles(tt *testing.T) {
	repo := fixtureRepo(tt)
	for _, version := range []byte{1, 2} {
		require.NoError(tt, os.WriteFile(filepath.Join(repo, "image.bin"), []byte{0, version}, 0600))
		testGit(tt, repo, "add", "image.bin")
		testGit(tt, repo, "commit", "-qm", "update image")
	}
	trace := filepath.Join(tt.TempDir(), "git.trace")
	tt.Setenv("GIT_TRACE", trace)

	snap, err := captureRange(repo, "HEAD~1", "HEAD")
	require.NoError(tt, err)
	require.Equal(tt, []SnapshotFile{{Path: "image.bin", Missing: "binary file"}}, snap.Contents)
	require.Empty(tt, snap.blobs)
	log, err := os.ReadFile(trace)
	require.NoError(tt, err)
	require.NotContains(tt, string(log), "git cat-file")
}

func TestCaptureDetectsUnmarkedBinaryContent(tt *testing.T) {
	repo := tt.TempDir()
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "data"), []byte{1, 0, 2}, 0600))
	doc := &DiffDocument{Files: []*DiffFile{{DisplayPath: "data", NewPath: "data"}}}

	files, blobs := captureContents(tt.Context(), repo, doc, contentSource{}, contentSource{worktree: true})
	require.Equal(tt, []SnapshotFile{{Path: "data", Missing: "binary file"}}, files)
	require.Empty(tt, blobs)
}

func TestCaptureEmptyAddedAndDeletedFiles(tt *testing.T) {
	repo, _, _ := contentRepo(tt)
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "gone.txt"), nil, 0600))
	testGit(tt, repo, "add", "gone.txt")
	testGit(tt, repo, "commit", "-qm", "empty file")
	require.NoError(tt, os.Remove(filepath.Join(repo, "gone.txt")))
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "untracked-empty.txt"), nil, 0600))
	testGit(tt, repo, "checkout", "-qb", "feature")
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "committed-empty.txt"), nil, 0600))
	testGit(tt, repo, "add", "committed-empty.txt")
	testGit(tt, repo, "commit", "-qm", "add empty")

	snap, err := captureWorkingTree(repo)
	require.NoError(tt, err)
	for _, path := range []string{"gone.txt", "untracked-empty.txt"} {
		entry := contentsFor(snap, path)
		require.Empty(tt, entry.Missing, path)
	}
	require.NotEmpty(tt, contentsFor(snap, "gone.txt").Old)
	require.Empty(tt, contentsFor(snap, "gone.txt").New, "a deleted file has no new side")
	require.Empty(tt, contentsFor(snap, "untracked-empty.txt").Old, "an added file has no old side")
	require.NotEmpty(tt, contentsFor(snap, "untracked-empty.txt").New)

	branch, err := captureRange(repo, "HEAD~1", "HEAD")
	require.NoError(tt, err)
	require.Empty(tt, contentsFor(branch, "committed-empty.txt").Missing, "an empty file added in a commit has no old side to read")
}

func TestCaptureRejectsTextThatDisagreesWithTheDiff(tt *testing.T) {
	repo, _, _ := contentRepo(tt)
	head := testGit(tt, repo, "rev-parse", "HEAD")
	diff := testGit(tt, repo, "diff", head) + "\n"
	doc, err := parseUnifiedDiff(diff)
	require.NoError(tt, err)
	// The file changes again between the diff and reading its text.
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "long.txt"), []byte("rewritten\n"), 0600))
	files, blobs := captureContents(context.Background(), repo, doc, contentSource{rev: head}, contentSource{worktree: true})
	require.Len(tt, files, 2)
	long := files[0]
	if long.Path != "long.txt" {
		long = files[1]
	}
	require.Contains(tt, long.Missing, "changed while it was being captured")
	require.Empty(tt, long.Old, "no text is kept for the inconsistent file")
	require.Len(tt, blobs, 2, "only main.go's two sides")
}

func TestCaptureLimitsAndSymlinks(tt *testing.T) {
	repo, _, _ := contentRepo(tt)
	big := strings.Repeat("x\n", maxContentBytes/2+10)
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "big.txt"), []byte(big[:maxContentBytes-1]+"\n"), 0600))
	require.NoError(tt, os.Symlink("long.txt", filepath.Join(repo, "link.txt")))
	testGit(tt, repo, "add", "big.txt", "link.txt")
	testGit(tt, repo, "commit", "-qm", "big")
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "big.txt"), []byte(big), 0600))
	require.NoError(tt, os.Remove(filepath.Join(repo, "link.txt")))
	require.NoError(tt, os.Symlink("helper.txt", filepath.Join(repo, "link.txt")))
	snap, err := captureWorkingTree(repo)
	require.NoError(tt, err)
	require.Equal(tt, "file is larger than 2 MiB", contentsFor(snap, "big.txt").Missing)
	require.Equal(tt, "symbolic link", contentsFor(snap, "link.txt").Missing)
	require.Empty(tt, contentsFor(snap, "long.txt").Missing)
}

func TestBranchCaptureReadsCommits(tt *testing.T) {
	repo, _, after := contentRepo(tt)
	testGit(tt, repo, "checkout", "-qb", "feature")
	testGit(tt, repo, "commit", "-qam", "change")
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := openReview(store, repo, "main", "feature", "")
	if err != nil {
		r, err = openReview(store, repo, "master", "feature", "")
	}
	require.NoError(tt, err)
	lines, err := store.FileLines(r, r.Current, "long.txt", "new")
	require.NoError(tt, err)
	require.Equal(tt, strings.Split(strings.TrimSuffix(after, "\n"), "\n"), lines)
	// An unchanged file is read from the snapshot's head commit.
	lines, err = store.FileLines(r, r.Current, "helper.txt", "new")
	require.NoError(tt, err)
	require.Equal(tt, []string{"alpha", "beta", "gamma"}, lines)
	_, err = store.FileLines(r, r.Current, "missing.txt", "new")
	require.ErrorContains(tt, err, "not in this snapshot")
}

func TestAnchorsOutsideHunksUseTheFullText(tt *testing.T) {
	repo, _, _ := contentRepo(tt)
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := openReview(store, repo, "", "", "")
	require.NoError(tt, err)
	publish := func(path, side string, start, end int) (*Review, error) {
		return store.Publish(r.ID, "agent", []AnnotationInput{{Key: fmt.Sprintf("%s-%s-%d", path, side, start), Snapshot: r.Current, Path: path, Side: side, Start: start, End: end, Kind: "explanation", Body: "Context"}}, true)
	}
	r, err = publish("long.txt", "new", 18, 20)
	require.NoError(tt, err, "a gap between hunks")
	require.Equal(tt, "line 18\nline 19\nline 20", r.Threads[0].Anchor.Quote)
	r, err = publish("long.txt", "old", 30, 30)
	require.NoError(tt, err)
	require.Equal(tt, "line 30", r.Threads[1].Anchor.Quote, "the old side quotes the old text")
	r, err = publish("helper.txt", "new", 2, 3)
	require.NoError(tt, err, "an unchanged file")
	require.Equal(tt, "beta\ngamma", r.Threads[2].Anchor.Quote)
	_, err = publish("long.txt", "new", 40, 41)
	require.ErrorContains(tt, err, "outside this diff snapshot")
	_, err = publish("nowhere.txt", "new", 1, 1)
	require.ErrorContains(tt, err, "not in this snapshot")
}

func TestOlderSnapshotsWithoutContentsStayDiffOnly(tt *testing.T) {
	a := appFixture(tt)
	_, err := a.store.FileLines(a.review, a.review.Current, "main.go", "new")
	require.ErrorContains(tt, err, "snapshot predates stored text")
	view, _ := a.viewFile(a.files["main.go"])
	require.Equal(tt, a.files["main.go"].Hunks, view.Hunks, "the captured diff is shown unchanged")
	_, err = a.store.Publish(a.review.ID, "agent", []AnnotationInput{{Key: "outside", Snapshot: a.review.Current, Path: "main.go", Side: "new", Start: 20, End: 20, Kind: "finding", Body: "x"}}, true)
	require.ErrorContains(tt, err, "outside the diff and full text unavailable")
	a.toggleWholeFile()
	require.False(tt, a.wholeFile["main.go"])
	require.Equal(tt, "Whole file unavailable · snapshot predates stored text · ^r recaptures", a.status.Peek())
}

func contentApp(tt *testing.T) (*Aside, string) {
	tt.Helper()
	repo, _, _ := contentRepo(tt)
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := openReview(store, repo, "", "", "")
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("long.txt")
	return a, repo
}

func renderedHeaders(a *Aside) []string {
	var headers []string
	for _, section := range a.sections {
		if section.Code == nil {
			continue
		}
		for _, line := range section.Code.Rendered.Peek().Lines {
			if line.Kind == RenderedLineHunkHeader {
				headers = append(headers, renderedLineText(line))
			}
		}
	}
	return headers
}
func renderedNewLines(a *Aside) []int {
	var numbers []int
	for _, section := range a.sections {
		if section.Code == nil {
			continue
		}
		for _, line := range section.Code.Rendered.Peek().Lines {
			if line.NewLine > 0 {
				numbers = append(numbers, line.NewLine)
			}
		}
	}
	return numbers
}

func TestCollapsedViewIsTheCapturedDiffWithGapHeaders(tt *testing.T) {
	a, _ := contentApp(tt)
	collapsed := []int{1, 2, 3, 4, 5, 6, 27, 28, 29, 30, 31, 32, 33}
	headers := renderedHeaders(a)
	require.Len(tt, headers, 3)
	require.Equal(tt, "@@ -1,6 +1,6 @@", headers[0])
	require.True(tt, strings.HasPrefix(headers[1], "↕ Show 20 lines · @@ -27,7 +27,7 @@"), headers[1])
	require.Equal(tt, "↕ Show 7 lines to the end of the file", headers[2])
	require.Equal(tt, collapsed, renderedNewLines(a))

	a.expandGap(1)
	require.Equal(tt, []string{"@@ -1,33 +1,33 @@", "↕ Show 7 lines to the end of the file"}, renderedHeaders(a))
	require.Len(tt, renderedNewLines(a), 33)
	a.expandGap(2)
	require.Equal(tt, []string{"@@ -1,40 +1,40 @@"}, renderedHeaders(a))

	a.toggleWholeFile()
	a.toggleWholeFile()
	require.Equal(tt, collapsed, renderedNewLines(a), "collapsing also closes opened gaps")
}

func TestWholeFileAndCommentsInGaps(tt *testing.T) {
	a, _ := contentApp(tt)
	a.toggleWholeFile()
	require.Len(tt, renderedNewLines(a), 40)
	require.Equal(tt, "Showing the whole file · z shows only the changes", a.status.Peek())

	// Comment on a line that is hidden once the view collapses again.
	for i, section := range a.sections {
		if section.Code == nil {
			continue
		}
		for row, line := range section.Code.Rendered.Peek().Lines {
			if line.NewLine == 20 {
				a.selectCode(a.sections[i].Code)
				a.view.StartSelection(DiffSelectionTrackUnified, DiffSelectionPoint{Row: row, Lane: DiffSelectionLaneUnified})
				a.view.StopSelectionDrag()
			}
		}
	}
	a.beginComment()
	require.True(tt, a.editing.Peek(), a.status.Peek())
	a.editor.SetText("Why is this line here?")
	a.saveComment()
	require.Equal(tt, "line 20", a.review.Threads[0].Anchor.Quote)
	a.toggleWholeFile()
	require.Equal(tt, []int{1, 2, 3, 4, 5, 6, 18, 19, 20, 21, 22, 27, 28, 29, 30, 31, 32, 33}, renderedNewLines(a), "a comment keeps two lines of context visible")
	commentAfter := -1
	for i, section := range a.sections {
		if section.Thread != nil {
			lines := a.sections[i-1].Code.Rendered.Peek().Lines
			commentAfter = lines[len(lines)-1].NewLine
		}
	}
	require.Equal(tt, 20, commentAfter, "the card follows its line")
}

func TestUnchangedFilesShowTheirTextAndTakeComments(tt *testing.T) {
	a, _ := contentApp(tt)
	a.toggleAllFiles()
	a.selectFile("helper.txt")
	require.Equal(tt, []string{"No changes in this snapshot · 3 lines"}, renderedHeaders(a))
	require.Equal(tt, []int{1, 2, 3}, renderedNewLines(a))
	rows := a.view.Rendered.Peek().Lines
	for i, line := range rows {
		if line.NewLine == 2 {
			a.view.StartSelection(DiffSelectionTrackUnified, DiffSelectionPoint{Row: i, Lane: DiffSelectionLaneUnified})
			a.view.StopSelectionDrag()
		}
	}
	anchor, err := a.selectionAnchor()
	require.NoError(tt, err)
	require.Equal(tt, "beta", anchor.Quote)
}

func TestCompareShowsOnlyTheNextRoundAndPlacesEarlierComments(tt *testing.T) {
	a, repo := contentApp(tt)
	first := a.review.Current
	r, err := a.store.Publish(a.review.ID, localUser, []AnnotationInput{{Key: "q", Snapshot: first, Path: "long.txt", Side: "new", Start: 30, End: 30, Kind: "feedback", Body: "Rename this"}}, true)
	require.NoError(tt, err)
	a.apply(r)
	require.Empty(tt, previousSnapshot(a.review), "no earlier snapshot yet")
	a.toggleCompare()
	require.Contains(tt, a.status.Peek(), "No earlier snapshot")

	// The agent's round: change line 37 again and line 20.
	text, err := os.ReadFile(filepath.Join(repo, "long.txt"))
	require.NoError(tt, err)
	next := strings.Replace(strings.Replace(string(text), "line 30 changed", "line 30 renamed", 1), "line 20\n", "line 20 touched\n", 1)
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "long.txt"), []byte(next), 0600))
	a.refresh()
	require.NotEqual(tt, first, a.review.Current)
	require.Equal(tt, []string{first, a.review.Current}, a.review.History)
	require.Equal(tt, first, previousSnapshot(a.review))

	a.toggleCompare()
	require.Equal(tt, first, a.compareFrom)
	require.Equal(tt, []string{"long.txt"}, a.paths)
	file := a.files["long.txt"]
	require.Equal(tt, 2, file.Additions)
	require.Equal(tt, 2, file.Deletions, "only the second round's edits, not the first round's")
	anchor, ok := a.displayAnchor(a.review.Threads[0].Anchor)
	require.True(tt, ok)
	require.Equal(tt, "old", anchor.Side, "the earlier comment sits beside the text it was written about")
	placed := false
	for i, section := range a.sections {
		if section.Thread != nil {
			lines := a.sections[i-1].Code.Rendered.Peek().Lines
			placed = lines[len(lines)-1].OldLine == 30
		}
	}
	require.True(tt, placed)

	// Only the current version takes new comments.
	for i, line := range a.view.Rendered.Peek().Lines {
		if line.Kind == RenderedLineRemove {
			a.view.StartSelection(DiffSelectionTrackUnified, DiffSelectionPoint{Row: i, Lane: DiffSelectionLaneUnified})
			a.view.StopSelectionDrag()
			break
		}
	}
	_, err = a.selectionAnchor()
	require.ErrorContains(tt, err, "current version")

	a.toggleCompare()
	require.Empty(tt, a.compareFrom)
	require.Contains(tt, a.paths, "long.txt")
}

func TestCompareIncludesFilesChangedByNewCommits(tt *testing.T) {
	a, repo := contentApp(tt)
	first := a.review.Current
	// The agent commits its first round and edits the helper file.
	testGit(tt, repo, "commit", "-qam", "round one")
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "helper.txt"), []byte("alpha\nBETA\ngamma\n"), 0600))
	testGit(tt, repo, "commit", "-qam", "round two")
	a.refresh()
	doc, err := compareSnapshots(a.store, a.review, first, a.review.Current)
	require.NoError(tt, err)
	var paths []string
	for _, file := range doc.Files {
		paths = append(paths, file.DisplayPath)
	}
	require.Equal(tt, []string{"helper.txt"}, paths, "long.txt is identical in both; helper.txt changed in a commit")
}

func TestSnapshotPickerListsEarlierSnapshots(tt *testing.T) {
	a, repo := contentApp(tt)
	require.Empty(tt, a.snapshotItems())
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "helper.txt"), []byte("changed\n"), 0600))
	a.refresh()
	items := a.snapshotItems()
	require.Len(tt, items, 1)
	require.Regexp(tt, `^snapshot [0-9a-f]{8} · .+ · 0 comments$`, items[0].Label)
	labels := []string{}
	for _, item := range a.paletteItems() {
		labels = append(labels, item.Label)
	}
	require.Contains(tt, labels, "Compare with last snapshot")
	require.Contains(tt, labels, "Compare with an earlier snapshot…")
	require.Contains(tt, labels, "Show the whole file")
}

func TestSnapshotAsideGapHeaders(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	tt.Cleanup(func() { t.RequestFocus("") })
	a := stableContentApp(tt)
	t.RequestFocus(viewerScrollID)
	t.AssertSnapshot(tt, a, 100, 26, "Hidden unchanged runs become ↕ Show N lines headers; the collapsed view is exactly the captured diff")
}

func TestSnapshotAsideCompareSnapshots(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := stableContentApp(tt)
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{{Key: "q", Snapshot: a.review.Current, Path: "long.txt", Side: "new", Start: 30, End: 30, Kind: "finding", Body: "Use a clearer name."}}, true)
	require.NoError(tt, err)
	a.apply(r)
	text, err := os.ReadFile(filepath.Join(a.review.Repo, "long.txt"))
	require.NoError(tt, err)
	require.NoError(tt, os.WriteFile(filepath.Join(a.review.Repo, "long.txt"), []byte(strings.Replace(string(text), "line 30 changed", "line 30 renamed", 1)), 0600))
	a.refresh()
	a.toggleCompare()
	a.status.Set("")
	a.toasts.Clear()
	t.RequestFocus(filesTreeID)
	t.AssertSnapshot(tt, a, 100, 26, "Comparing snapshots shows only the second round; the earlier comment sits beside the old text")
}

func TestSnapshotAsideOutdatedCommentsFollowCode(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := stableContentApp(tt)
	first := a.review.Current
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{
		{Key: "renamed", Snapshot: first, Path: "long.txt", Side: "new", Start: 30, End: 30, Kind: "finding", Body: "Use a clearer name."},
		{Key: "kept", Snapshot: first, Path: "long.txt", Side: "new", Start: 32, End: 32, Kind: "finding", Body: "This line is fine."},
	}, true)
	require.NoError(tt, err)
	a.apply(r)
	// The next round moves every line down two and rewrites line 30.
	text, err := os.ReadFile(filepath.Join(a.review.Repo, "long.txt"))
	require.NoError(tt, err)
	next := "new 1\nnew 2\n" + strings.Replace(string(text), "line 30 changed", "line 30 renamed", 1)
	require.NoError(tt, os.WriteFile(filepath.Join(a.review.Repo, "long.txt"), []byte(next), 0600))
	a.refresh()
	a.focusComment(r.Threads[1].ID)
	a.status.Set("")
	a.toasts.Clear()
	t.AssertSnapshot(tt, a, 110, 44, "Outdated comments stay beside their code: the unchanged line keeps its rail at its new number; the rewritten line's card follows its replacement, unconnected")
}

// stableContentApp fixes the snapshot capture time and repository name so
// goldens do not depend on the clock or temporary paths.
func stableContentApp(tt *testing.T) *Aside {
	// Fixed commit dates make commit and snapshot IDs reproducible.
	tt.Setenv("GIT_AUTHOR_DATE", "2026-09-28T09:00:00Z")
	tt.Setenv("GIT_COMMITTER_DATE", "2026-09-28T09:00:00Z")
	a, _ := contentApp(tt)
	a.review.Title = "fixture · Working changes"
	for id, snap := range a.review.Snapshots {
		snap.Captured = "2026-09-28T09:00:00Z"
		a.review.Snapshots[id] = snap
	}
	return a
}
