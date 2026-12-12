package app

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPublishMixedSnapshotsKeepsOriginalQuotes(t *testing.T) {
	store, first := newTestReview(t)
	second, err := store.Open(first.Repo, first.Title, first.Source, ReviewSnapshot{
		Diff: strings.ReplaceAll(reviewFixture, "Hello, 世界", "Greetings"),
		Base: "base", Head: "working-tree",
	})
	require.NoError(t, err)
	inputs := []AnnotationInput{
		annotation(first, "before"),
		bothAnnotation(second, "after"),
		bothAnnotation(first, "back"),
	}
	r, err := store.Publish(first.ID, "agent", inputs, true)
	require.NoError(t, err)
	require.Len(t, r.Threads, 3)
	for i, in := range inputs {
		require.Equal(t, in.Snapshot, r.Threads[i].Anchor.Snapshot)
	}
	require.Contains(t, r.Threads[0].Anchor.Quote, "Hello, 世界")
	require.Contains(t, r.Threads[1].Anchor.Quote, "Greetings")
	require.Contains(t, r.Threads[2].Anchor.Quote, "Hello, 世界")
}

func TestAnchorForDocCombinesDiffAndContext(t *testing.T) {
	doc, err := parseUnifiedDiff(`diff --git a/lines.txt b/lines.txt
@@ -2,2 +2,2 @@
-before
+after
` + " \n" + `@@ -5,1 +5,1 @@
-left
+right
`)
	require.NoError(t, err)
	for _, tc := range []struct{ side, want string }{
		{"old", "top\nbefore\n\ngap\nleft"},
		{"new", "top\nafter\n\ngap\nright"},
	} {
		calls := 0
		a, err := anchorForDoc("snapshot", doc, "lines.txt", tc.side, 1, 5, func() ([]string, error) {
			calls++
			return []string{"top", "ignored", "ignored", "gap"}, nil
		})
		require.NoError(t, err)
		require.Equal(t, tc.want, a.Quote)
		require.Equal(t, 1, calls)
		// The blank third line follows an edit on the opposite side.
		blank, err := anchorForDoc("snapshot", doc, "lines.txt", tc.side, 3, 3, nil)
		require.NoError(t, err)
		require.Empty(t, blank.Quote)
	}
	_, err = anchorForRangesDoc("snapshot", doc, "lines.txt", LineRange{2, 2}, LineRange{5, 5}, nil)
	require.ErrorContains(t, err, "not in the same hunk")
}

func BenchmarkReviewLineAnchor(b *testing.B) {
	diff := "diff --git a/lines.txt b/lines.txt\n@@ -0,0 +1,8000 @@\n" + strings.Repeat("+added line\n", 8000)
	doc, err := parseUnifiedDiff(diff)
	require.NoError(b, err)
	b.ReportAllocs()
	for b.Loop() {
		anchor, err := anchorForDoc("snapshot", doc, "lines.txt", "new", 6000, 6000, nil)
		if err != nil || anchor.Quote != "added line" {
			b.Fatalf("anchor = %v, err = %v", anchor, err)
		}
	}
}

// Eight files, each with 100 small replacements and 1,000 hunk lines.
func BenchmarkReviewPublish(b *testing.B) {
	var diff strings.Builder
	for i := range 8 {
		fmt.Fprintf(&diff, "diff --git a/file%d.go b/file%d.go\n--- a/file%d.go\n+++ b/file%d.go\n", i, i, i, i)
		for j := range 100 {
			start := j*20 + 1
			fmt.Fprintf(&diff, "@@ -%d,9 +%d,9 @@\n", start, start)
			diff.WriteString(" // count\n func count() int {\n     total := 0\n     for _, item := range items {\n-        total++\n+        total += item.Size\n     }\n     return total\n }\n \n")
		}
	}
	for _, count := range []int{1, 32} {
		b.Run(fmt.Sprintf("%dAnnotations", count), func(b *testing.B) {
			store := ReviewStore{Dir: b.TempDir()}
			r, err := store.Open("/fixture", "Benchmark", "worktree", ReviewSnapshot{Diff: diff.String()})
			require.NoError(b, err)
			path, err := store.path(r.ID)
			require.NoError(b, err)
			seed, err := os.ReadFile(path)
			require.NoError(b, err)
			inputs := make([]AnnotationInput, count)
			for i := range inputs {
				n := i*60 + 5
				in := AnnotationInput{
					Key: fmt.Sprint(i), Snapshot: r.Current, Path: fmt.Sprintf("file%d.go", i%8),
					Kind: "finding", Body: "Check this calculation.",
				}
				if i%2 == 0 {
					in.Side, in.Start, in.End = "new", n, n
				} else {
					in.Old, in.New = &LineRange{n, n}, &LineRange{n, n}
				}
				inputs[i] = in
			}
			b.ReportAllocs()
			for b.Loop() {
				// Restore the empty review outside the timed portion so every
				// iteration adds new threads and includes the real atomic write.
				b.StopTimer()
				require.NoError(b, os.WriteFile(path, seed, 0600))
				b.StartTimer()
				published, err := store.Publish(r.ID, "agent", inputs, true)
				if err != nil || len(published.Threads) != count {
					b.Fatalf("publish %d annotations: %v", count, err)
				}
			}
		})
	}
}
