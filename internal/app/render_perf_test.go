package app

import (
	"fmt"
	"testing"
)

// BenchmarkRenderCachedDiff models reopening a file or changing the context
// shown around a hunk after Aside has cached both sides' syntax.
func BenchmarkRenderCachedDiff(b *testing.B) {
	benchmarkRenderDiff(b, true, false)
}

// BenchmarkRenderColdDiff includes language detection and initial tokenisation.
// File contents are already loaded, so neither benchmark includes disk I/O.
func BenchmarkRenderColdDiff(b *testing.B) {
	benchmarkRenderDiff(b, false, false)
}

// BenchmarkRenderFirstDiff measures the initial, interactive model only.
// Large files defer Chroma until layout. Their eventual highlighting is
// additional work, excluded from this timing.
func BenchmarkRenderFirstDiff(b *testing.B) {
	benchmarkRenderDiff(b, false, true)
}

func benchmarkRenderDiff(b *testing.B, cached, background bool) {
	for _, tc := range []struct {
		name   string
		lines  int
		suffix string
	}{
		{"OnePair", 1, ""},
		{"500Pairs", 500, ""},
		{"500PairsUnicode", 500, " // 🚀 élève"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			old, added := make([]string, tc.lines), make([]string, tc.lines)
			hunk := DiffHunk{Header: fmt.Sprintf("@@ -1,%d +1,%d @@", tc.lines, tc.lines)}
			for i := range old {
				old[i] = fmt.Sprintf("\titems[%d] = format(oldValue, options)%s", i, tc.suffix)
				hunk.Lines = append(hunk.Lines, DiffLine{Kind: DiffLineRemove, OldLine: i + 1, Content: old[i]})
			}
			for i := range added {
				added[i] = fmt.Sprintf("\titems[%d] = format(newValue, options)%s", i, tc.suffix)
				hunk.Lines = append(hunk.Lines, DiffLine{Kind: DiffLineAdd, NewLine: i + 1, Content: added[i]})
			}
			file := &DiffFile{DisplayPath: "format.go", NewPath: "format.go", OldPath: "format.go", Hunks: []DiffHunk{hunk}}
			review := &Review{Current: "snapshot"}
			files := map[string]*DiffFile{file.DisplayPath: file}
			texts := map[string]textResult{
				"snapshot\x00format.go\x00old": {lines: old, exists: true},
				"snapshot\x00format.go\x00new": {lines: added, exists: true},
			}
			newApp := func() *Aside {
				return &Aside{workspace: &workspace{review: review, files: files, texts: texts}, backgroundSyntax: background}
			}
			a := newApp()
			if syntax := a.fileSyntax(file); syntax.old == nil || syntax.new == nil {
				b.Fatal("expected full-text syntax for both sides")
			}
			b.ReportAllocs()
			for b.Loop() {
				if !cached {
					a = newApp()
				}
				a.renderWithSyntax(file, file)
			}
		})
	}
}

func TestFileSyntaxRechecksHintsForCachedNames(t *testing.T) {
	a := &Aside{workspace: &workspace{review: &Review{}, texts: make(map[string]textResult)}}
	for i, tc := range []struct {
		name, source, want string
		cppSources         bool
	}{
		{"bin/deploy", "#!/usr/bin/env python3", "Python", false},
		{"tools/deploy", "#!/bin/bash", "Bash", false},
		{"bin/deploy", "echo plain", "", false},
		{"format.go", "package main", "Go", false},
		{"format.go", "#!/bin/bash", "Go", false},
		{"shared.h", "struct foo;", "C", false},
		{"shared.h", "struct foo;", "C++", true},
		{"shared.h", "namespace foo {}", "C++", false},
		{"shared.h", "struct foo;", "C", false},
		{"source.v", "module top; endmodule", "verilog", false},
		{"source.v", "Require Import Arith.", "Coq", false},
	} {
		file := &DiffFile{DisplayPath: tc.name, NewPath: tc.name, OldPath: tc.name}
		a.files = map[string]*DiffFile{tc.name: file}
		if tc.cppSources {
			a.files["support.cpp"] = &DiffFile{DisplayPath: "support.cpp"}
		}
		a.review.Current = fmt.Sprint(i)
		key := a.review.Current + "\x00" + tc.name + "\x00new"
		a.texts[key] = textResult{lines: []string{tc.source}, exists: true}
		if got := lexerName(a.fileSyntax(file).lexer); got != tc.want {
			t.Fatalf("snapshot %d, %s: got %q, want %q", i, tc.name, got, tc.want)
		}
	}
}

func TestIntralineRunClearsMarksAndKeepsGraphemes(t *testing.T) {
	// A long pair followed by an empty pair and a shorter identical pair
	// exercises scratch buffers that shrink and grow again.
	cases := []struct{ old, added, removedMark, addedMark string }{
		{"old setting for 🐙", "updated setting for 🐙", "old", "updated"},
		{"", "", "", ""},
		{"identical", "identical", "", ""},
		{"🧑‍💻 cafe\u0301 ending", "🧑‍💻 tea ending", "cafe\u0301", "tea"},
		{"read the old value here", "read the new value here", "old", "new"},
	}
	old, added := make([]RenderedDiffLine, len(cases)), make([]RenderedDiffLine, len(cases))
	for i, tc := range cases {
		old[i] = renderedLineFromDiffLine(DiffLine{Kind: DiffLineRemove, Content: tc.old}, nil)
		added[i] = renderedLineFromDiffLine(DiffLine{Kind: DiffLineAdd, Content: tc.added}, nil)
	}
	markIntralinePairedLines(old, added)
	check := func(line RenderedDiffLine, mark IntralineMarkKind, text, want string) {
		t.Helper()
		var marked string
		for _, seg := range line.Segments {
			if seg.Intraline == mark {
				marked += seg.Text
			}
		}
		if got := renderedLineText(line); got != text || marked != want {
			t.Fatalf("got %q, marking %q; want %q, marking %q", got, marked, text, want)
		}
	}
	for i, tc := range cases {
		check(old[i], IntralineMarkRemove, tc.old, tc.removedMark)
		check(added[i], IntralineMarkAdd, tc.added, tc.addedMark)
	}
}
