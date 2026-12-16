package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const moveDiff = `diff --git a/queue.go b/queue.go
--- a/queue.go
+++ b/queue.go
@@ -1,12 +1,9 @@
 package queue

-func flush(q *Queue) {
-	q.drain()
-	q.reset()
-}
-
 func process(q *Queue) {
-	q.collect()
-	q.validate()
-	q.publish()
+	if q.ready() {
+		q.collect()
+		q.validate()
+		q.publish()
+	}
 }
@@ -40,3 +37,8 @@
 func stop(q *Queue) {
     q.close()
 }
+
+func flush(q *Queue) {
+	q.drain()
+	q.reset()
+}
`

func TestMovedBlocksAcrossHunksAndAroundWrapper(t *testing.T) {
	doc, err := parseUnifiedDiff(moveDiff)
	require.NoError(t, err)
	file := doc.Files[0]
	original := fmt.Sprintf("%#v", *file)
	for _, intraline := range []bool{true, false} {
		u, s := buildRenderedPair(file, intraline)
		require.Len(t, u.moveHunks, 2)
		require.Len(t, s.moveHunks, 2)
		moved := map[int]*movedBlock{}
		for _, l := range u.Lines {
			if l.Move == nil {
				continue
			}
			for _, seg := range l.Segments {
				require.Equal(t, IntralineMarkNone, seg.Intraline)
			}
			switch l.Kind {
			case RenderedLineRemove:
				moved[-l.OldLine] = l.Move
			case RenderedLineAdd:
				moved[l.NewLine] = l.Move
			default:
				t.Fatalf("unexpected move on %v", l)
			}
		}
		require.Len(t, moved, 14)
		for _, want := range []movedBlock{
			{oldStart: 3, newStart: 41, oldHunk: 1, newHunk: 2, length: 4},
			{oldStart: 9, newStart: 5, oldHunk: 1, newHunk: 1, length: 3, reindented: true},
		} {
			require.Equal(t, want, *moved[-want.oldStart])
			for i := 0; i < want.length; i++ {
				require.Same(t, moved[-want.oldStart], moved[-want.oldStart-i])
				require.Same(t, moved[-want.oldStart], moved[want.newStart+i])
			}
		}
		for _, row := range s.Rows {
			if row.Left != nil {
				require.Same(t, moved[-row.Left.LineNumber], row.Left.Move)
			}
			if row.Right != nil {
				require.Same(t, moved[row.Right.LineNumber], row.Right.Move)
			}
		}
	}
	require.Equal(t, original, fmt.Sprintf("%#v", *file))
}

func moveFixture(old, added []string) *DiffFile {
	del, add := DiffHunk{}, DiffHunk{}
	for i, text := range old {
		del.Lines = append(del.Lines, DiffLine{Kind: DiffLineRemove, Content: text, OldLine: 50 + i})
	}
	for i, text := range added {
		add.Lines = append(add.Lines, DiffLine{Kind: DiffLineAdd, Content: text, NewLine: 3 + i})
	}
	return &DiffFile{Hunks: []DiffHunk{add, del}}
}

func TestDetectMoves(t *testing.T) {
	const a, b = "validateOrder()", "publishOrder()"
	for _, tc := range []struct {
		name, lang string
		old, added []string
		length     int
	}{
		{"exact", "Python", []string{a, b}, []string{a, b}, 2},
		{"nested", "Go", []string{a, "  " + b}, []string{"  " + a, "    " + b}, 2},
		{"outdent", "Go", []string{"\t" + a, "", "\t\t" + b}, []string{a, "", "\t" + b}, 3},
		{"unicode", "", []string{"確認された内容を保存する()", "確認された内容を表示する()"}, []string{"確認された内容を保存する()", "確認された内容を表示する()"}, 2},
		{"one line", "", []string{a + b, "}"}, []string{a + b, "}"}, 0},
		{"trivial", "", []string{"if err != nil {", "return err", "}"}, []string{"if err != nil {", "return err", "}"}, 0},
		{"uneven indent", "", []string{a, b}, []string{"  " + a, " " + b}, 0},
		{"mixed prefixes", "", []string{a, b}, []string{" " + a, "\t" + b}, 0},
		{"internal whitespace", "", []string{a, b}, []string{"validate Order()", b}, 0},
		{"trailing whitespace", "", []string{a, b}, []string{a + " ", b}, 0},
		{"ambiguous source", "", []string{a, b, a, b}, []string{a, b}, 0},
		{"ambiguous destination", "", []string{a, b}, []string{a, b, a, b}, 0},
		{"spaces in python", "Python", []string{a, b}, []string{"  " + a, "  " + b}, 0},
		{"tabs in makefile", "Makefile", []string{a, b}, []string{"\t" + a, "\t" + b}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := moveFixture(tc.old, tc.added)
			moves := detectMoves(f, tc.lang)
			require.Len(t, moves, 2*tc.length)
			for i := 0; i < tc.length; i++ {
				m := moves[&f.Hunks[0].Lines[i]]
				require.NotNil(t, m)
				require.Equal(t, tc.length, m.length)
				require.Same(t, m, moves[&f.Hunks[1].Lines[i]])
			}
		})
	}
}

func TestMovesNeverBridgeContextOrHunkBoundaries(t *testing.T) {
	lines := []string{"readFullConfiguration()", "applyConfiguration()"}
	f := moveFixture(lines, lines)
	before, after := f.Hunks[0].Lines[0], f.Hunks[0].Lines[1]
	f.Hunks[0].Lines = []DiffLine{before, {Kind: DiffLineContext}, after}
	require.Empty(t, detectMoves(f, ""))
	f.Hunks = []DiffHunk{{Lines: []DiffLine{before}}, {Lines: []DiffLine{after}}, f.Hunks[1]}
	require.Empty(t, detectMoves(f, ""))
}

func TestMoveUsesUniqueLinesInsideRepeatedScaffolding(t *testing.T) {
	const start, end = "if ready {", "}"
	original := []string{start, "publishRequest()", end, start, "discardRequest()", end}
	swapped := []string{start, "discardRequest()", end, start, "publishRequest()", end}
	f := moveFixture(original, swapped)
	moves := detectMoves(f, "Go")
	require.Len(t, moves, 12)
	for i := range original {
		old := &f.Hunks[1].Lines[i]
		added := &f.Hunks[0].Lines[(i+3)%6]
		require.Same(t, moves[old], moves[added])
		require.Equal(t, 3, moves[old].length)
	}
}

func TestMoveRejectsIndentationChangesByFileType(t *testing.T) {
	lines := []string{"validateOrder()", "publishOrder()"}
	indented := []string{"  " + lines[0], "  " + lines[1]}
	for _, path := range []string{"queue.py", "job.yaml", "job.yml", "Makefile", "build.mk", "Queue.hs"} {
		t.Run(path, func(t *testing.T) {
			f := moveFixture(lines, indented)
			f.OldPath, f.NewPath = path, path
			u, s := buildRenderedPair(f, true)
			require.Empty(t, u.moveHunks, lexerName(chooseLexer(f)))
			require.Empty(t, s.moveHunks)
			f = moveFixture(lines, lines)
			f.OldPath, f.NewPath = path, path
			u, s = buildRenderedPair(f, true)
			require.NotEmpty(t, u.moveHunks)
			require.NotEmpty(t, s.moveHunks)
		})
	}
}

func BenchmarkDetectMoves(b *testing.B) {
	for _, mode := range []string{"repeated", "unique"} {
		b.Run(mode, func(b *testing.B) {
			lines := strings.Split(strings.Repeat("processRequest(context)\n", 10000), "\n")
			if mode == "unique" {
				for i := range lines {
					lines[i] = fmt.Sprintf("processRequest(context, %d)", i)
				}
			}
			f := moveFixture(lines, lines)
			b.ReportAllocs()
			for b.Loop() {
				detectMoves(f, "Go")
			}
		})
	}
}
