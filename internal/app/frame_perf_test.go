package app

import (
	"fmt"
	"strings"
	"testing"

	t "github.com/darrenburns/terma"
	uv "github.com/darrenburns/ultraviolet"
	"github.com/stretchr/testify/require"
)

func queueFixture(tb testing.TB, mode DiffLayoutMode, threads int) *Aside {
	tb.Helper()
	var diff strings.Builder
	diff.WriteString("diff --git a/queue.go b/queue.go\nnew file mode 100644\n--- /dev/null\n+++ b/queue.go\n@@ -0,0 +1,1200 @@\n")
	for i := 1; i <= 1200; i++ {
		fmt.Fprintf(&diff, "+var retry%d = scheduler.After(%d * time.Millisecond)\n", i, i)
	}
	store := ReviewStore{Dir: tb.TempDir()}
	r, err := store.Open("/fixture", "Queue", "worktree", ReviewSnapshot{Diff: diff.String(), Base: "base", Head: "working-tree"})
	require.NoError(tb, err)
	if threads > 0 {
		inputs := make([]AnnotationInput, threads)
		for i := range inputs {
			n := (i + 1) * 1200 / (threads + 1)
			inputs[i] = AnnotationInput{Key: fmt.Sprint(i), Snapshot: r.Current, Path: "queue.go", Side: "new", Start: n, End: n, Kind: "finding", Body: "Check the **retry interval** here."}
		}
		r, err = store.Publish(r.ID, "agent", inputs, true)
		require.NoError(tb, err)
	}
	state := DefaultAsideInitialState()
	state.LayoutMode = mode
	a := NewAside(store, r, state)
	a.selectFile("queue.go")
	return a
}

func frameFixture(tb testing.TB, mode DiffLayoutMode, threads int) (*Aside, *t.Renderer, *uv.Buffer) {
	tb.Helper()
	const width, height = 132, 38
	a := queueFixture(tb, mode, threads)
	buf := uv.NewBuffer(width, height)
	renderer := t.NewRenderer(buf, width, height, t.NewFocusManager(), t.NewAnySignal[t.Focusable](nil), t.NewAnySignal[t.Widget](nil))
	renderer.Update(a)
	renderer.Update(a)
	require.Greater(tb, a.reviewContentHeight, 1100)
	return a, renderer, buf
}

// Exercise the same retained renderer as the UI, excluding startup, input
// delivery and the terminal write. Travel in both directions to avoid edges.
func BenchmarkReviewFrame(b *testing.B) {
	for _, tc := range []struct {
		name    string
		mode    DiffLayoutMode
		threads int
		scroll  bool
	}{
		{"Cursor", DiffLayoutUnified, 0, false},
		{"CursorThreads", DiffLayoutUnified, 24, false},
		{"CursorSplit", DiffLayoutSideBySide, 24, false},
		{"Scroll", DiffLayoutUnified, 0, true},
		{"ScrollThreads", DiffLayoutUnified, 24, true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			a, renderer, _ := frameFixture(b, tc.mode, tc.threads)
			a.lineCursor = true
			if !tc.scroll {
				a.setCursor(32, 32)
				renderer.Update(a)
			}
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				delta := 1
				if i/100%2 != 0 {
					delta = -1
				}
				if tc.scroll {
					a.scroll.SetOffset(a.scroll.GetOffset() + delta)
				} else {
					a.moveCursor(delta, false)
				}
				renderer.Update(a)
			}
		})
	}
}

// Include Terma event dispatch and focus synchronisation as well as rendering.
func BenchmarkTermaWheel(b *testing.B) {
	a := queueFixture(b, DiffLayoutUnified, 0)
	p := t.NewPilot(b, a, 132, 38)
	p.Scroll(70, 10, 3)
	require.Positive(b, a.scroll.GetOffset())
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		delta := 1
		if i/100%2 != 0 {
			delta = -1
		}
		p.Scroll(70, 10, delta)
	}
}

func BenchmarkDiffSearch(b *testing.B) {
	a := queueFixture(b, DiffLayoutUnified, 0)
	a.diffSearch.SetText("RETRY")
	b.ReportAllocs()
	for b.Loop() {
		a.updateSearchMatches(true)
		if len(a.searchMatches) != 1200 {
			b.Fatal("missing search matches")
		}
	}
}

func TestCursorRetainsUnrelatedWidgets(tt *testing.T) {
	for _, mode := range []DiffLayoutMode{DiffLayoutUnified, DiffLayoutSideBySide} {
		a, renderer, buf := frameFixture(tt, mode, 24)
		a.lineCursor = true
		a.setCursor(47, 47)
		renderer.Update(a)
		start := a.scroll.GetOffset()
		version := a.version.Peek()
		for i := 48; i <= 51; i++ {
			a.moveCursor(1, true)
			renderer.Update(a)
			require.Less(tt, renderer.Stats().BuildCount, len(a.sections), "unrelated cards should stay mounted")
			require.Equal(tt, version, a.version.Peek(), "moving the cursor should not invalidate the shell")
			require.Contains(tt, renderedText(buf, 132, 38), fmt.Sprintf("NEW L47–%d", i))
		}
		require.Greater(tt, a.scroll.GetOffset(), start)
		anchor, err := a.selectionAnchor()
		require.NoError(tt, err)
		require.Equal(tt, 47, anchor.Start)
		require.Equal(tt, 51, anchor.End)
		require.NotContains(tt, anchor.Quote, "retry interval")
		require.Contains(tt, renderedText(buf, 132, 38), "retry interval")
	}
}

func TestSearchAcrossTokensAndWideGraphemes(tt *testing.T) {
	for _, tc := range []struct {
		line       string
		first, col int
	}{
		{"abcK", 3, 3},
		{"日e\u0301K", 2, 3},
		{"👩‍💻 K", 2, 3},
	} {
		a := &Aside{workspace: &workspace{}}
		a.appendSegmentMatches(1, 4, 7, "old", []RenderedSegment{{Text: tc.line}, {Text: "eyKEY"}}, "key")
		require.Equal(tt, []diffSearchMatch{
			{SectionIdx: 1, Row: 4, FileRow: 7, Side: "old", Start: tc.first, End: tc.first + 3, StartCol: tc.col},
			{SectionIdx: 1, Row: 4, FileRow: 7, Side: "old", Start: tc.first + 3, End: tc.first + 6, StartCol: tc.col + 3},
		}, a.searchMatches)
	}
}
