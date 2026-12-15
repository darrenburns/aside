package app

import (
	"testing"

	t "github.com/darrenburns/terma"
	uv "github.com/darrenburns/ultraviolet"
	"github.com/stretchr/testify/require"
)

func TestSearchHighlightRows(tt *testing.T) {
	a := &Aside{workspace: &workspace{}}
	for _, m := range []struct {
		section, row int
		side         string
	}{
		{0, 1, "unified"}, {2, 0, "shared"}, {2, 1, "old"}, {2, 1, "new"}, {2, 2, "new"}, {4, 1, "old"},
	} {
		a.appendSegmentMatches(m.section, m.row, m.row, m.side, []RenderedSegment{{Text: "日👩‍💻K"}, {Text: "eyKEY"}}, "key")
	}
	a.searchIndex = 7 // second match on the new side of section 2, row 1
	for _, tc := range []struct {
		section, row int
		side         string
		start, end   int
	}{
		{0, 1, "unified", 0, 2},
		{1, 1, "old", 0, 0},
		{2, 0, "shared", 2, 4},
		{2, 1, "old", 4, 6},
		{2, 1, "new", 6, 8},
		{2, 2, "old", 0, 0},
		{2, 2, "new", 8, 10},
		{4, 1, "old", 10, 12},
		{4, 2, "old", 0, 0},
	} {
		d := DiffView{SearchHighlights: a.sectionSearchHighlights(tc.section)}
		spans := d.searchSpansFor(tc.row, tc.side)
		require.Equal(tt, a.searchMatches[tc.start:tc.end], spans)
		for g := 0; g < 9; g++ {
			got, current := d.searchHighlightAt(spans, g)
			require.Equal(tt, tc.end > tc.start && g >= 2 && g < 8, got)
			require.Equal(tt, tc.start == 6 && g >= 5 && g < 8, current)
		}
	}
}

func TestSearchRetainedView(tt *testing.T) {
	a := appFixture(tt)
	a.mode.Set(DiffLayoutUnified)
	a.renderActive(true)
	a.diffSearch.SetText("hello")
	a.openDiffSearch()
	require.GreaterOrEqual(tt, len(a.searchMatches), 2)
	first := a.searchMatches[0]
	view := DiffView{SearchHighlights: a.sectionSearchHighlights(first.SectionIdx)}
	a.stepSearchMatch(1)
	next := DiffView{SearchHighlights: a.sectionSearchHighlights(first.SectionIdx)}
	a.toggleLayout()
	require.Equal(tt, "old", a.searchMatches[0].Side)
	require.Equal(tt, "new", a.searchMatches[1].Side)
	a.diffSearch.SetText("世界")
	a.updateSearchMatches(false)
	require.Len(tt, a.searchMatches, 1)
	require.Zero(tt, a.searchIndex)
	a.endDiffSearch()
	require.Empty(tt, a.sectionSearchHighlights(0).matches)
	for i, d := range []DiffView{view, next} {
		spans := d.searchSpansFor(first.Row, first.Side)
		require.Equal(tt, []diffSearchMatch{first}, spans)
		matched, current := d.searchHighlightAt(spans, first.Start)
		require.True(tt, matched)
		require.Equal(tt, i == 0, current)
	}
}

func TestWrappedSearchHighlight(tt *testing.T) {
	theme, ok := t.GetTheme(themeLantern)
	require.True(tt, ok)
	file := &DiffFile{DisplayPath: "long.txt", Hunks: []DiffHunk{{Header: "@@ -1 +1 @@", Lines: []DiffLine{
		{Kind: DiffLineRemove, OldLine: 1, Content: "old line long enough to wrap 日Key"},
		{Kind: DiffLineAdd, NewLine: 1, Content: "new line long enough to wrap 日Key"},
	}}}}
	u, s := buildRenderedPair(file, false)
	for _, mode := range []DiffLayoutMode{DiffLayoutUnified, DiffLayoutSideBySide} {
		a := appFixture(tt)
		a.mode.Set(mode)
		a.setSections(u, s)
		a.diffSearch.SetText("key")
		a.openDiffSearch()
		require.Len(tt, a.searchMatches, 2)
		for i := range a.searchMatches {
			a.searchIndex = i
			d := DiffView{State: a.view, LayoutMode: mode, HardWrap: true, Palette: NewThemePalette(theme), commentTheme: theme, SearchHighlights: a.sectionSearchHighlights(0)}
			width := 30
			if mode == DiffLayoutSideBySide {
				width = 54
			}
			buf := uv.NewBuffer(width, 12)
			d.Render(t.NewRenderContext(buf, width, 12, nil, nil, t.BuildContext{}, nil))
			var current []bool
			for y := 0; y < 12; y++ {
				for x := 0; x < width; x++ {
					if c := buf.CellAt(x, y); c != nil && c.Content == "K" {
						require.Greater(tt, y, 1)
						current = append(current, t.FromANSI(c.Style.Bg).Hex() == theme.Warning.Hex())
					}
				}
			}
			require.Equal(tt, []bool{i == 0, i == 1}, current)
		}
	}
}

func BenchmarkSearchNavigation(b *testing.B) {
	for _, tc := range []struct {
		name    string
		mode    DiffLayoutMode
		threads int
	}{
		{"Unified", DiffLayoutUnified, 0}, {"SplitThreads", DiffLayoutSideBySide, 24},
	} {
		b.Run(tc.name, func(b *testing.B) {
			a, r, _ := frameFixture(b, tc.mode, tc.threads)
			a.diffSearch.SetText("e")
			a.openDiffSearch()
			r.Update(a)
			require.Len(b, a.searchMatches, 7200)
			b.ReportAllocs()
			for b.Loop() {
				a.stepSearchMatch(1)
				r.Update(a)
			}
		})
	}
}
