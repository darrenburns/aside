package app

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func publishGapComment(tt *testing.T, a *Aside) *Review {
	tt.Helper()
	r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{{
		Key: "gap", Snapshot: a.review.Current, Path: "long.txt", Side: "new",
		Start: 18, End: 18, Kind: "finding", Body: "Check the folded context.",
	}}, true)
	require.NoError(tt, err)
	return r
}

func TestSelectionSurvivesRevealedContext(tt *testing.T) {
	for _, tc := range []struct {
		name       string
		mode       DiffLayoutMode
		start, end int
		side       string
	}{
		{"new", DiffLayoutUnified, 30, 30, "new"},
		{"old", DiffLayoutUnified, 30, 30, "old"},
		{"reverse", DiffLayoutUnified, 32, 30, "new"},
		{"split reverse", DiffLayoutSideBySide, 32, 30, "new"},
		{"split forward", DiffLayoutSideBySide, 30, 32, "new"},
	} {
		tt.Run(tc.name, func(tt *testing.T) {
			a, _ := contentApp(tt)
			a.mode.Set(tc.mode)
			a.renderActive(false)
			find := func(number int) int {
				row, exact := a.findFileRowForLine(tc.side, number)
				require.True(tt, exact)
				return row
			}
			a.lineCursor = true
			a.setCursor(find(tc.start), find(tc.end))
			before, err := a.selectionAnchor()
			require.NoError(tt, err)
			update := publishGapComment(tt, a)
			a.receiveReview(update)
			require.Equal(tt, update.Revision, a.review.Revision)
			find(18)
			require.Equal(tt, find(tc.start), a.cursor.Anchor)
			require.Equal(tt, find(tc.end), a.cursor.Head)

			a.beginComment()
			a.editor.SetText("Keep the original selection")
			a.saveComment()
			stored, err := a.store.Read(a.review.ID)
			require.NoError(tt, err)
			require.Len(tt, stored.Threads, 2)
			require.Equal(tt, before, stored.Threads[1].Anchor)
		})
	}
}

func TestSelectedContextSurvivesRemovalOfItsComment(tt *testing.T) {
	a, _ := contentApp(tt)
	a.receiveReview(publishGapComment(tt, a))
	start, exact := a.findFileRowForLine("new", 17)
	require.True(tt, exact)
	a.lineCursor = true
	a.setCursor(start, start+2)
	before := a.selectedText()
	r, err := a.store.Update(a.review.ID, nil, func(r *Review) error {
		r.Threads = nil
		return nil
	})
	require.NoError(tt, err)
	a.receiveReview(r)
	require.Equal(tt, r.Revision, a.review.Revision)
	require.Equal(tt, before, a.selectedText())

	// An incoming thread on a previously absent path rebuilds the file list
	// even though no more comments changed in the active file.
	r, err = a.store.Publish(a.review.ID, "agent", []AnnotationInput{{
		Key: "helper", Snapshot: a.review.Current, Path: "helper.txt", Side: "new",
		Start: 2, End: 2, Kind: "finding", Body: "Check this other file.",
	}}, true)
	require.NoError(tt, err)
	a.receiveReview(r)
	require.Equal(tt, r.Revision, a.review.Revision)
	require.Equal(tt, before, a.selectedText())
}

func TestIncomingSnapshotWaitsForLineSelection(tt *testing.T) {
	a := calcApp(tt)
	a.moveCursor(1, false)
	before, err := a.selectionAnchor()
	require.NoError(tt, err)
	update, err := a.store.Open(a.review.Repo, a.review.Title, a.review.Source, ReviewSnapshot{Diff: "", Base: "new", Head: "working-tree"})
	require.NoError(tt, err)
	require.NotEqual(tt, before.Snapshot, update.Current)
	a.receiveReview(update)
	after, err := a.selectionAnchor()
	require.NoError(tt, err)
	require.Equal(tt, before, after)
	a.escape()
	a.receiveReview(update)
	require.Equal(tt, update.Current, a.review.Current)
}
