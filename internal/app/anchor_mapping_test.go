package app

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMapLinesFollowsEverySurvivingLine(tt *testing.T) {
	for _, context := range []string{"3", "0"} {
		// Hunk shapes must not depend on the user's diff settings.
		tt.Setenv("GIT_CONFIG_COUNT", "1")
		tt.Setenv("GIT_CONFIG_KEY_0", "diff.context")
		tt.Setenv("GIT_CONFIG_VALUE_0", context)
		rng := rand.New(rand.NewSource(7))
		for round := 0; round < 40; round++ {
			var from []string
			for i := range 1 + rng.Intn(60) {
				from = append(from, fmt.Sprintf("line %d", i+1))
			}
			// Every line is unique, so each survivor must map to its new place.
			var to []string
			want := make([]int, len(from)+1)
			for i, line := range from {
				switch rng.Intn(6) {
				case 0: // removed
					continue
				case 1: // replaced
					to = append(to, fmt.Sprintf("edit %d.%d", round, i))
					continue
				case 2: // inserted before
					to = append(to, fmt.Sprintf("new %d.%d", round, i))
				}
				to = append(to, line)
				want[i+1] = len(to)
			}
			m, err := mapLines(from, to)
			require.NoError(tt, err)
			require.Equal(tt, want, m.to, "context %s, round %d", context, round)
			require.Equal(tt, len(to), m.count)
		}
	}
}

func TestMapRangeKeepsOnlyUnchangedRangesExact(tt *testing.T) {
	// Lines 1–6 map to 3, 4, gone, 6, 7, gone; the target has 9 lines.
	m := lineMap{to: []int{0, 3, 4, 0, 6, 7, 0}, count: 9}
	check := func(r LineRange, want LineRange, exact bool) {
		tt.Helper()
		got, gotExact, ok := m.mapRange(r)
		require.True(tt, ok)
		require.Equal(tt, want, got, "%v", r)
		require.Equal(tt, exact, gotExact, "%v", r)
	}
	check(LineRange{1, 2}, LineRange{3, 4}, true)
	check(LineRange{4, 5}, LineRange{6, 7}, true)
	check(LineRange{2, 4}, LineRange{4, 6}, false) // line 3 changed inside
	check(LineRange{3, 3}, LineRange{5, 5}, false) // replaced by target line 5
	check(LineRange{6, 6}, LineRange{8, 9}, false) // the end was rewritten
	m = lineMap{to: []int{0, 1, 0, 2}, count: 2}
	check(LineRange{2, 2}, LineRange{1, 1}, false) // removed: after the line before
	m = lineMap{to: []int{0, 0, 1}, count: 1}
	check(LineRange{1, 1}, LineRange{1, 1}, false) // removed at the top
	_, _, ok := lineMap{to: []int{0, 0}, count: 0}.mapRange(LineRange{1, 1})
	require.False(tt, ok, "nothing is left to sit beside")
}

// cardsAfter reports the new-side line each card follows (the negated old line
// after a removed row), or 0 when the card sits after the whole file.
func cardsAfter(a *Aside) map[string]int {
	after := map[string]int{}
	for i, section := range a.sections {
		if section.Thread == nil {
			continue
		}
		after[section.Thread.Anchor.Quote] = 0
		for j := i - 1; j >= 0; j-- {
			if code := a.sections[j].Code; code != nil {
				lines := code.Rendered.Peek().Lines
				if j < len(a.sections)-1 && hasCodeAfter(a.sections, i) {
					last := lines[len(lines)-1]
					after[section.Thread.Anchor.Quote] = last.NewLine
					if last.NewLine == 0 {
						after[section.Thread.Anchor.Quote] = -last.OldLine
					}
				}
				break
			}
		}
	}
	return after
}
func hasCodeAfter(sections []reviewSection, i int) bool {
	for _, section := range sections[i+1:] {
		if section.Code != nil && len(section.Code.Rendered.Peek().Lines) > 0 {
			return true
		}
	}
	return false
}

func TestOutdatedCommentsStayBesideTheirCode(tt *testing.T) {
	a, repo := contentApp(tt)
	first := a.review.Current
	note := func(key, side string, line int) AnnotationInput {
		return AnnotationInput{Key: key, Snapshot: first, Path: "long.txt", Side: side, Start: line, End: line, Kind: "feedback", Body: key}
	}
	r, err := a.store.Publish(a.review.ID, localUser, []AnnotationInput{
		note("moved", "new", 35), note("rewritten", "new", 30), note("deleted", "new", 20), note("removed side", "old", 30),
	}, true)
	require.NoError(tt, err)
	a.apply(r)

	// The next round adds two lines at the top, rewrites line 30 again and
	// deletes line 20, so every later line moves.
	text, err := os.ReadFile(filepath.Join(repo, "long.txt"))
	require.NoError(tt, err)
	next := "new 1\nnew 2\n" + strings.Replace(strings.Replace(string(text), "line 30 changed", "line 30 renamed", 1), "line 20\n", "", 1)
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "long.txt"), []byte(next), 0600))
	a.refresh()
	require.NotEqual(tt, first, a.review.Current)

	threads := map[string]ReviewAnchor{}
	for _, thread := range a.review.Threads {
		threads[thread.Messages[0].Body] = thread.Anchor
	}
	placed, ok := a.displayAnchor(threads["moved"])
	require.True(tt, ok, "unchanged code keeps its comment's marks")
	require.Equal(tt, "NEW 36", placed.Label())
	placed, ok = a.displayAnchor(threads["removed side"])
	require.True(tt, ok, "the base did not move, so removed lines are still there")
	require.Equal(tt, "OLD 30", placed.Label())
	for _, key := range []string{"rewritten", "deleted"} {
		_, ok := a.displayAnchor(threads[key])
		require.False(tt, ok, "%s: changed code must not be marked as the commented lines", key)
	}
	require.ElementsMatch(tt, []DiffCommentRange{{New: LineRange{36, 36}}, {Old: LineRange{30, 30}}}, a.commentRanges())

	for _, mode := range []DiffLayoutMode{DiffLayoutUnified, DiffLayoutSideBySide} {
		a.mode.Set(mode)
		a.renderActive(false)
		if mode == DiffLayoutUnified {
			require.Contains(tt, renderedNewLines(a), 36, "the moved line stays visible")
			require.Equal(tt, map[string]int{
				"line 35":         36,  // same code, two lines lower
				"line 30 changed": 31,  // after the code that replaced it
				"line 20":         21,  // where the deleted line used to be
				"line 30":         -30, // still after the removed line
			}, cardsAfter(a))
		}
		connected := map[string]bool{}
		for i, section := range a.sections {
			if section.Thread != nil && i > 0 {
				connected[section.Thread.Anchor.Quote] = a.sectionEndsAt(a.sections[i-1], section.Thread.Anchor)
			}
		}
		require.True(tt, connected["line 35"], "mode %v", mode)
		require.False(tt, connected["line 30 changed"], "mode %v", mode)
		require.False(tt, connected["line 20"], "mode %v", mode)
	}
}
