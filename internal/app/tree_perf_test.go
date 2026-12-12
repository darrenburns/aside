package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func manyFilesFixture(tb testing.TB, count int) *Aside {
	tb.Helper()
	var diff strings.Builder
	for i := range count {
		path := fmt.Sprintf("queue-%04d.go", i)
		fmt.Fprintf(&diff, "diff --git a/%[1]s b/%[1]s\n--- a/%[1]s\n+++ b/%[1]s\n@@ -1 +1 @@\n-old\n+new\n", path)
	}
	store := ReviewStore{Dir: tb.TempDir()}
	r, err := store.Open("/fixture", "Many files", "worktree", ReviewSnapshot{Diff: diff.String(), Base: "base", Head: "working-tree"})
	require.NoError(tb, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("queue-0000.go")
	return a
}

func TestFileTreePaintsNewlyVisibleLabels(tt *testing.T) {
	a := manyFilesFixture(tt, 160)
	p := t.NewPilot(tt, a, 152, 30)
	const scrollID = "aside-tree-scroll"
	require.Contains(tt, p.TextOf(scrollID), "queue-0000.go")
	p.Scroll(6, 5, 8)
	offset := a.treeScroll.GetOffset()
	require.Positive(tt, offset)
	bounds, ok := p.Bounds(scrollID)
	require.True(tt, ok)
	p.ClickAt(bounds.X+5, bounds.Y+1)
	require.Equal(tt, filesTreeID, p.FocusedID())
	require.Equal(tt, fmt.Sprintf("queue-%04d.go", offset+1), a.active)

	p.Press("end")
	p.Advance(time.Second)
	require.Contains(tt, p.TextOf(scrollID), "queue-0159.go")
	p.Resize(86, 30)
	narrow := p.TextOf(scrollID)
	require.Contains(tt, narrow, "… +1 −1")
	p.Resize(152, 80)
	require.Contains(tt, p.TextOf(scrollID), "queue-0159.go")

	// Changing the result set while scrolled must reveal the matching rows.
	a.filter.SetText("queue-002")
	a.onFilterChange()
	p.Advance(0)
	require.Contains(tt, p.TextOf(scrollID), "queue-0020.go")
	require.Contains(tt, p.TextOf(scrollID), "queue-0029.go")
	require.NotContains(tt, p.TextOf(scrollID), "queue-0159.go")
}

// BenchmarkFileTreeResize includes Terma's input routing, layout and repaint
// on every width change. The same file stays open throughout.
func BenchmarkFileTreeResize(b *testing.B) {
	a := manyFilesFixture(b, 1000)
	p := t.NewPilot(b, a, 150, 45)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		p.Resize(151+i%2, 45)
	}
}
