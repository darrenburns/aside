package app

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHunkSyntaxCache(t *testing.T) {
	cache := &hunkSyntaxCache{}
	lexer := lexerForPath("a.go", lexerHints{})
	syntax := &fileSyntax{lexer: lexer, hunkCache: cache, hunkMode: "Go"}
	body := []string{"var greeting = \"hi\""}
	highlight := func(src []string) [][]RenderedSegment {
		return lexHunkSide(lexer, src, syntax)
	}
	first := highlight(body)
	require.Same(t, &first[0], &highlight(body)[0])
	inside := highlight([]string{"/*", body[0], "*/"})
	require.NotEqual(t, first[0], inside[1])
	require.Equal(t, TokenRoleSyntaxComment, inside[1][0].Role)
	syntax.hunkMode = "another lexer mode"
	require.NotSame(t, &first[0], &highlight(body)[0])
	// Whole-cache eviction cannot invalidate a currently displayed line.
	cache.bytes = maxHunkCacheBytes
	highlight([]string{"package main"})
	require.Len(t, cache.entries, 1)
	require.Equal(t, lexMultiLines(lexer, body), first)
}

func BenchmarkRepeatHunkSyntax(b *testing.B) {
	file := &DiffFile{DisplayPath: "sample.go", NewPath: "sample.go", OldPath: "sample.go"}
	var hunk DiffHunk
	for _, kind := range []DiffLineKind{DiffLineRemove, DiffLineAdd} {
		for i := 1; i <= 500; i++ {
			line := DiffLine{Kind: kind, Content: fmt.Sprintf("items[%d] = format(value%d, options)", i, kind)}
			if kind == DiffLineRemove {
				line.OldLine = i
			} else {
				line.NewLine = i
			}
			hunk.Lines = append(hunk.Lines, line)
		}
	}
	file.Hunks = []DiffHunk{hunk}
	for _, enabled := range []bool{false, true} {
		b.Run(fmt.Sprintf("cache=%t", enabled), func(b *testing.B) {
			syntax := &fileSyntax{lexer: chooseLexer(file), hunkMode: "Go"}
			if enabled {
				syntax.hunkCache = &hunkSyntaxCache{}
			}
			buildRenderedPairWithSyntax(file, true, syntax)
			b.ReportAllocs()
			for b.Loop() {
				buildRenderedPairWithSyntax(file, true, syntax)
			}
		})
	}
}
