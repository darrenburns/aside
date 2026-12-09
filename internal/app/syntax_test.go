package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/stretchr/testify/require"
)

// roleOf returns the role of the segment containing text on a lexed line.
func roleOf(tt *testing.T, segments []RenderedSegment, text string) TokenRole {
	tt.Helper()
	for _, segment := range segments {
		if strings.Contains(segment.Text, text) {
			return segment.Role
		}
	}
	require.Failf(tt, "no segment", "%q not found in %+v", text, segments)
	return 0
}

func lexSource(tt *testing.T, name, source string) [][]RenderedSegment {
	tt.Helper()
	lexer := lexerForPath(name, lexerHints{text: source})
	require.NotNil(tt, lexer, name)
	return lexMultiLines(lexer, strings.Split(source, "\n"))
}

func TestTokenRoleFromChroma_NumbersAreNotStrings(tt *testing.T) {
	for _, number := range []chroma.TokenType{
		chroma.LiteralNumber, chroma.LiteralNumberInteger, chroma.LiteralNumberFloat,
		chroma.LiteralNumberHex, chroma.LiteralNumberBin, chroma.LiteralNumberOct, chroma.LiteralNumberIntegerLong,
	} {
		require.Equalf(tt, TokenRoleSyntaxNumber, tokenRoleFromChroma(number), "%s", number)
	}
	for _, str := range []chroma.TokenType{
		chroma.LiteralString, chroma.LiteralStringDouble, chroma.LiteralStringBacktick, chroma.LiteralStringDoc,
		chroma.LiteralStringHeredoc, chroma.LiteralStringChar, chroma.LiteralDate,
		// Plain Literal is what YAML uses for unquoted scalars.
		chroma.Literal,
	} {
		require.Equalf(tt, TokenRoleSyntaxString, tokenRoleFromChroma(str), "%s", str)
	}
	require.Equal(tt, TokenRoleSyntaxRegex, tokenRoleFromChroma(chroma.LiteralStringRegex))
	require.Equal(tt, TokenRoleSyntaxStringEscape, tokenRoleFromChroma(chroma.LiteralStringEscape))
}

func TestNumbersHighlightedAcrossLanguages(tt *testing.T) {
	for _, c := range []struct{ name, source, number string }{
		{"main.go", "package x\nvar a = 0x1F + 42", "42"},
		{"main.go", "package x\nvar a = 0x1F + 42", "0x1F"},
		{"a.py", "x = 3.5", "3.5"},
		{"a.ts", "const n = 17;", "17"},
		{"a.yaml", "retries: 3", "3"},
		{"a.json", `{"n": 12}`, "12"},
		{"a.rs", "let x = 7;", "7"},
	} {
		lines := lexSource(tt, c.name, c.source)
		require.Equalf(tt, TokenRoleSyntaxNumber, roleOf(tt, lines[len(lines)-1], c.number), "%s: %s", c.name, c.source)
	}
	// A string stays a string, and a YAML plain scalar is still string-coloured.
	require.Equal(tt, TokenRoleSyntaxString, roleOf(tt, lexSource(tt, "main.go", `var s = "42"`)[0], "42"))
	require.Equal(tt, TokenRoleSyntaxString, roleOf(tt, lexSource(tt, "a.yaml", "name: hello")[0], "hello"))
}

func TestMarkupTokensHaveRoles(tt *testing.T) {
	require.Equal(tt, TokenRoleSyntaxHeading, tokenRoleFromChroma(chroma.GenericHeading))
	require.Equal(tt, TokenRoleSyntaxSubheading, tokenRoleFromChroma(chroma.GenericSubheading))
	require.Equal(tt, TokenRoleSyntaxEmphasis, tokenRoleFromChroma(chroma.GenericEmph))
	require.Equal(tt, TokenRoleSyntaxStrong, tokenRoleFromChroma(chroma.GenericStrong))
	require.Equal(tt, TokenRoleSyntaxInserted, tokenRoleFromChroma(chroma.GenericInserted))
	require.Equal(tt, TokenRoleSyntaxDeleted, tokenRoleFromChroma(chroma.GenericDeleted))
	require.Equal(tt, TokenRoleSyntaxPrompt, tokenRoleFromChroma(chroma.GenericPrompt))
	require.Equal(tt, TokenRoleSyntaxOutput, tokenRoleFromChroma(chroma.GenericOutput))
	require.Equal(tt, TokenRoleSyntaxError, tokenRoleFromChroma(chroma.GenericError))

	markdown := lexSource(tt, "README.md", "# Title\n\n## Sub\n\nSome *emph* and **strong** text.")
	require.Equal(tt, TokenRoleSyntaxHeading, roleOf(tt, markdown[0], "Title"))
	require.Equal(tt, TokenRoleSyntaxSubheading, roleOf(tt, markdown[2], "Sub"))
	require.Equal(tt, TokenRoleSyntaxEmphasis, roleOf(tt, markdown[4], "emph"))
	require.Equal(tt, TokenRoleSyntaxStrong, roleOf(tt, markdown[4], "strong"))

	patch := lexSource(tt, "fix.patch", "--- a/x\n+++ b/x\n@@ -1,2 +1,2 @@\n-old\n+new\n ctx")
	require.Equal(tt, TokenRoleSyntaxSubheading, roleOf(tt, patch[2], "@@"))
	require.Equal(tt, TokenRoleSyntaxDeleted, roleOf(tt, patch[3], "-old"))
	require.Equal(tt, TokenRoleSyntaxInserted, roleOf(tt, patch[4], "+new"))
}

func TestPreprocessorTokensKeepTheirRole(tt *testing.T) {
	lines := lexSource(tt, "main.go", "//go:build linux\n\npackage x\n\n//nolint:errcheck\nfunc f() {}")
	require.Equal(tt, TokenRoleSyntaxPreprocessor, roleOf(tt, lines[0], "go:build"))
	require.Equal(tt, TokenRoleSyntaxPreprocessor, roleOf(tt, lines[4], "nolint"))
}

// fullTextSyntax highlights both sides of a file from their full text.
func fullTextSyntax(tt *testing.T, name, oldText, newText string) *fileSyntax {
	tt.Helper()
	lexer := lexerForPath(name, lexerHints{text: newText})
	require.NotNil(tt, lexer)
	return &fileSyntax{
		lexer: lexer,
		old:   lexFullText(lexer, splitLines(oldText)),
		new:   lexFullText(lexer, splitLines(newText)),
	}
}

// hunkOf builds a hunk of unchanged lines first..last of text, with the line
// at changed replaced by replacement on the new side.
func hunkOf(text string, first, last, changed int, replacement string) DiffHunk {
	lines := splitLines(text)
	hunk := DiffHunk{Header: fmt.Sprintf("@@ -%d,%d +%d,%d @@", first, last-first+1, first, last-first+1), OldStart: first, NewStart: first}
	for n := first; n <= last; n++ {
		if n == changed {
			hunk.Lines = append(hunk.Lines,
				DiffLine{Kind: DiffLineRemove, Content: lines[n-1], OldLine: n},
				DiffLine{Kind: DiffLineAdd, Content: replacement, NewLine: n},
			)
			continue
		}
		hunk.Lines = append(hunk.Lines, DiffLine{Kind: DiffLineContext, Content: lines[n-1], OldLine: n, NewLine: n})
	}
	return hunk
}

func replaceLine(text string, number int, replacement string) string {
	lines := strings.Split(text, "\n")
	lines[number-1] = replacement
	return strings.Join(lines, "\n")
}

func renderedLineByNew(tt *testing.T, rendered *RenderedFile, number int, kind RenderedLineKind) RenderedDiffLine {
	tt.Helper()
	for _, line := range rendered.Lines {
		if line.NewLine == number && line.Kind == kind {
			return line
		}
	}
	require.Failf(tt, "no line", "new line %d", number)
	return RenderedDiffLine{}
}

func TestHunkStartingInsideMultiLineConstructUsesFullText(tt *testing.T) {
	for _, c := range []struct {
		name, text       string
		first, last      int
		changed          int
		replacement      string
		inside           int    // an unchanged line inside the construct
		insideText       string // text on it that would be code if lexed alone
		after            int    // a line of code after the construct
		afterText        string
		afterRole        TokenRole
		aloneLooksLikeIt bool
	}{
		{
			name:  "doc.py",
			text:  "def greet(name):\n    \"\"\"Return a greeting.\n\n    import os is not code here\n    def neither(x): return 1\n    \"\"\"\n    return name\n",
			first: 4, last: 7, changed: 4, replacement: "    import sys is not code here",
			inside: 5, insideText: "def", after: 7, afterText: "return", afterRole: TokenRoleSyntaxKeyword,
		},
		{
			name:  "tpl.js",
			text:  "const html = `\n  <p>function notCode() { return 1 }</p>\n  const still = 'text';\n`;\nconst after = 1;\n",
			first: 2, last: 5, changed: 2, replacement: "  <p>function notCode() { return 2 }</p>",
			inside: 3, insideText: "const", after: 5, afterText: "const", afterRole: TokenRoleSyntaxKeyword,
		},
		{
			name:  "raw.go",
			text:  "package x\n\nvar q = `\nselect 1 from t\nfunc notCode() {}\n`\n\nfunc real() {}\n",
			first: 4, last: 8, changed: 4, replacement: "select 2 from t",
			inside: 5, insideText: "func", after: 8, afterText: "func", afterRole: TokenRoleSyntaxKeyword,
		},
	} {
		tt.Run(c.name, func(tt *testing.T) {
			newText := replaceLine(c.text, c.changed, c.replacement)
			file := &DiffFile{OldPath: c.name, NewPath: c.name, DisplayPath: c.name, Hunks: []DiffHunk{hunkOf(c.text, c.first, c.last, c.changed, c.replacement)}}

			// Lexed alone, the hunk's first lines look like code.
			alone, _ := buildRenderedPair(file, true)
			require.NotEqual(tt, TokenRoleSyntaxString, roleOf(tt, renderedLineByNew(tt, alone, c.inside, RenderedLineContext).Segments, c.insideText))

			unified, split := buildRenderedPairWithSyntax(file, true, fullTextSyntax(tt, c.name, c.text, newText))
			inside := renderedLineByNew(tt, unified, c.inside, RenderedLineContext)
			for _, segment := range inside.Segments {
				require.Equalf(tt, TokenRoleSyntaxString, segment.Role, "inside the construct: %q", segment.Text)
			}
			added := renderedLineByNew(tt, unified, c.changed, RenderedLineAdd)
			for _, segment := range added.Segments {
				require.Equalf(tt, TokenRoleSyntaxString, segment.Role, "added line inside the construct: %q", segment.Text)
			}
			for _, line := range unified.Lines {
				if line.Kind == RenderedLineRemove {
					for _, segment := range line.Segments {
						require.Equalf(tt, TokenRoleSyntaxString, segment.Role, "removed line inside the construct: %q", segment.Text)
					}
				}
			}
			require.Equal(tt, c.afterRole, roleOf(tt, renderedLineByNew(tt, unified, c.after, RenderedLineContext).Segments, c.afterText))

			// Text is unchanged, in both layouts.
			for i, line := range unified.Lines {
				require.Equal(tt, renderedLineText(alone.Lines[i]), renderedLineText(line))
			}
			require.Len(tt, split.Rows, len(unified.Lines)-1)
		})
	}
}

func TestContextLinesUseTheColoursOfTheirSide(tt *testing.T) {
	// The new side opens a block comment the old side did not have, so the
	// unchanged line after it is a comment on the right and code on the left.
	oldText := "package x\n\nvar a = 1\nvar b = 2\n"
	newText := "package x\n/*\nvar a = 1\n*/\nvar b = 2\n"
	file := &DiffFile{OldPath: "x.go", NewPath: "x.go", DisplayPath: "x.go", Hunks: []DiffHunk{{
		Header: "@@ -1,4 +1,5 @@",
		Lines: []DiffLine{
			{Kind: DiffLineContext, Content: "package x", OldLine: 1, NewLine: 1},
			{Kind: DiffLineRemove, Content: "", OldLine: 2},
			{Kind: DiffLineAdd, Content: "/*", NewLine: 2},
			{Kind: DiffLineContext, Content: "var a = 1", OldLine: 3, NewLine: 3},
			{Kind: DiffLineAdd, Content: "*/", NewLine: 4},
			{Kind: DiffLineContext, Content: "var b = 2", OldLine: 4, NewLine: 5},
		},
	}}}
	unified, split := buildRenderedPairWithSyntax(file, true, fullTextSyntax(tt, "x.go", oldText, newText))

	require.Equal(tt, TokenRoleSyntaxComment, roleOf(tt, renderedLineByNew(tt, unified, 3, RenderedLineContext).Segments, "var"), "unified shows the new file")
	var row *SideBySideRenderedRow
	for i := range split.Rows {
		if split.Rows[i].Right != nil && split.Rows[i].Right.LineNumber == 3 {
			row = &split.Rows[i]
		}
	}
	require.NotNil(tt, row)
	require.Equal(tt, TokenRoleSyntaxComment, roleOf(tt, row.Right.Segments, "var"))
	require.Equal(tt, TokenRoleSyntaxKeyword, roleOf(tt, row.Left.Segments, "var"))
	require.Equal(tt, sideCellText(row.Left), sideCellText(row.Right))
}

func TestFullTextSyntaxFallsBackPerLineAndRespectsLimits(tt *testing.T) {
	lexer := lexerForPath("x.go", lexerHints{})
	// Full text that does not match the diff (a stale or foreign text) is not
	// used: the line is highlighted from the hunk instead, never mis-sliced.
	syntax := &fileSyntax{lexer: lexer, new: lexFullText(lexer, []string{"package other", "var z = 9"})}
	file := &DiffFile{NewPath: "x.go", DisplayPath: "x.go", Hunks: []DiffHunk{{Header: "@@ -0,0 +1,2 @@", Lines: []DiffLine{
		{Kind: DiffLineAdd, Content: "package x", NewLine: 1},
		{Kind: DiffLineAdd, Content: "var a = 1", NewLine: 2},
	}}}}
	unified, _ := buildRenderedPairWithSyntax(file, true, syntax)
	require.Equal(tt, "package x", renderedLineText(unified.Lines[1]))
	require.Equal(tt, "var a = 1", renderedLineText(unified.Lines[2]))
	require.Equal(tt, TokenRoleSyntaxKeyword, roleOf(tt, unified.Lines[2].Segments, "var"))

	// CRLF text matches lines whose carriage return the parser kept.
	crlf := lexFullText(lexer, []string{"package x\r", "var a = 1\r"})
	segments, ok := syntaxLine(crlf, 2, "var a = 1\r")
	require.True(tt, ok)
	require.Equal(tt, TokenRoleSyntaxNumber, roleOf(tt, segments, "1"))

	// Oversized text and very long lines are not lexed in full.
	long := strings.Repeat("x", maxFullLexLineBytes+1)
	require.Nil(tt, lexFullText(lexer, []string{"package x", long}))
	many := make([]string, 0, maxFullLexBytes/10+2)
	for i := 0; i <= maxFullLexBytes/10+1; i++ {
		many = append(many, "var a = 1")
	}
	require.Nil(tt, lexFullText(lexer, many))
	// A hunk with an enormous line is plain text rather than a long pause.
	huge := strings.Repeat("a = 1; ", maxHunkLexLineBytes/7+1)
	plain := lexMultiLines(lexer, []string{huge})
	require.Equal(tt, []RenderedSegment{{Text: huge, Role: TokenRoleSyntaxPlain}}, plain[0])
}

func syntaxApp(tt *testing.T, name, before, after string) *Aside {
	tt.Helper()
	repo := fixtureRepo(tt)
	require.NoError(tt, os.WriteFile(filepath.Join(repo, name), []byte(before), 0600))
	testGit(tt, repo, "add", name)
	testGit(tt, repo, "commit", "-qm", "add "+name)
	require.NoError(tt, os.WriteFile(filepath.Join(repo, name), []byte(after), 0600))
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := openReview(store, repo, "", "", "")
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile(name)
	return a
}

func renderedByNewLine(a *Aside) map[int][]RenderedSegment {
	lines := map[int][]RenderedSegment{}
	for _, line := range a.fileUnified.Lines {
		if line.NewLine > 0 && line.Kind != RenderedLineRemove {
			lines[line.NewLine] = line.Segments
		}
	}
	return lines
}

func TestAsideHighlightsFromFullTextAndExpandingKeepsColours(tt *testing.T) {
	// A long docstring: the change is deep inside it, so the hunk starts and
	// ends inside the string, and the gap above hides where it opens.
	var doc []string
	doc = append(doc, "def greet(name):", `    """Return a greeting.`, "")
	for i := 0; i < 30; i++ {
		doc = append(doc, fmt.Sprintf("    for line %d in the docstring: return None", i))
	}
	doc = append(doc, `    """`, "    return name", "")
	before := strings.Join(doc, "\n")
	changed := append([]string{}, doc...)
	changed[18] = "    for a changed line in the docstring: return None"
	a := syntaxApp(tt, "doc.py", before, strings.Join(changed, "\n"))

	collapsed := renderedByNewLine(a)
	require.NotContains(tt, collapsed, 2, "the opening quotes are hidden")
	require.NotEmpty(tt, collapsed)
	for number, segments := range collapsed {
		for _, segment := range segments {
			require.Equalf(tt, TokenRoleSyntaxString, segment.Role, "line %d %q", number, segment.Text)
		}
	}
	require.Len(tt, a.syntaxCache, 2, "each side is lexed once")
	before0 := a.syntaxCache

	a.expandGap(0) // the lines above the hunk
	expanded := renderedByNewLine(a)
	require.Contains(tt, expanded, 2)
	for number, segments := range collapsed {
		require.Equalf(tt, segments, expanded[number], "line %d changed colour when the gap opened", number)
	}
	a.toggleWholeFile()
	whole := renderedByNewLine(a)
	for number, segments := range collapsed {
		require.Equalf(tt, segments, whole[number], "line %d changed colour in the whole file", number)
	}
	require.Equal(tt, TokenRoleSyntaxKeyword, roleOf(tt, whole[35], "return"))
	require.Len(tt, a.syntaxCache, 2, "re-rendering reuses the cached highlighting")
	require.Equal(tt, fmt.Sprintf("%p", before0), fmt.Sprintf("%p", a.syntaxCache))
}

func TestAsideDetectsShebangAndHeaderLanguage(tt *testing.T) {
	a := syntaxApp(tt, "deploy", "#!/usr/bin/env python3\nimport os\nprint(1)\n", "#!/usr/bin/env python3\nimport os\nprint(2)\n")
	syntax := a.fileSyntax(a.files["deploy"])
	require.Equal(tt, "Python", lexerName(syntax.lexer))
	require.Equal(tt, TokenRoleSyntaxNumber, roleOf(tt, renderedByNewLine(a)[3], "2"))

	a.files["engine.cpp"] = &DiffFile{DisplayPath: "engine.cpp"}
	require.True(tt, a.hasCPPSources())
}

func TestLexerOverrides(tt *testing.T) {
	for name, want := range map[string]string{
		"deploy.tmpl":         "Go Text Template",
		"deploy.go.tmpl":      "Go Text Template",
		"deploy.gotmpl":       "Go Text Template",
		"page.html.tmpl":      "Go HTML Template",
		"lib.fs":              "FSharp",
		"script.fsx":          "FSharp",
		"schema.sql":          "SQL",
		"go.mod":              goModLexerName,
		"sub/go.mod":          goModLexerName,
		"go.work":             goModLexerName,
		"go.sum":              goSumLexerName,
		"prod.tfvars":         "Terraform",
		"post.mdx":            "markdown",
		"query.gql":           "GraphQL",
		"config.json5":        "JavaScript",
		"site.less":           "SCSS",
		"shader.glsl":         "GLSL",
		"Cargo.lock":          "TOML",
		"poetry.lock":         "TOML",
		"uv.lock":             "TOML",
		".envrc":              "Bash",
		"Jenkinsfile":         "Groovy",
		"Brewfile":            "Ruby",
		"Procfile":            procfileLexerName,
		".gitignore":          ignoreLexerName,
		"web/.dockerignore":   ignoreLexerName,
		".gitattributes":      gitAttributesLexerName,
		".github/CODEOWNERS":  gitAttributesLexerName,
		"api.dockerfile":      "Docker",
		"Dockerfile":          "Docker",
		"nginx.conf.j2":       "Django/Jinja",
		"page.jinja":          "Django/Jinja",
		"index.html.erb":      "HTML",
		"util.h":              "C",
		"main.go":             "Go",
		"app.tsx":             "TypeScript",
		"README.md":           "markdown",
		"docker-compose.yaml": "YAML",
	} {
		lexer := lexerForPath(name, lexerHints{})
		require.NotNilf(tt, lexer, "%s", name)
		require.Equalf(tt, want, lexerName(lexer), "%s", name)
	}
	// Every lexer named in the tables exists in this chroma version.
	for name, lexer := range lexerByFilename {
		require.NotNilf(tt, lexers.Get(lexer), "%s → %s", name, lexer)
	}
	for _, entry := range lexerBySuffix {
		require.NotNilf(tt, lexers.Get(entry.lexer), "%s → %s", entry.suffix, entry.lexer)
	}
	for program, lexer := range lexerByInterpreter {
		require.NotNilf(tt, lexers.Get(lexer), "%s → %s", program, lexer)
	}

	require.Equal(tt, "C++", lexerName(lexerForPath("util.h", lexerHints{cppSources: true})))
	require.Equal(tt, "C++", lexerName(lexerForPath("util.h", lexerHints{text: "namespace app {\nclass Engine;\n}\n"})))
	require.Equal(tt, "C", lexerName(lexerForPath("util.h", lexerHints{text: "struct engine;\nint run(void);\n"})))
	require.Equal(tt, "verilog", lexerName(lexerForPath("cpu.v", lexerHints{text: "module cpu(input clk);\nendmodule\n"})))
	require.Equal(tt, "V", lexerName(lexerForPath("main.v", lexerHints{text: "module main\n\nfn main() {\n\tprintln('hi')\n}\n"})))
	require.Equal(tt, "Coq", lexerName(lexerForPath("proof.v", lexerHints{text: "Require Import Arith.\nTheorem t : True.\nProof. auto. Qed.\n"})))

	require.Nil(tt, lexerForPath("", lexerHints{}))
	require.Nil(tt, lexerForPath("LICENSE", lexerHints{text: "MIT License\n"}))
}

func TestShebangDetection(tt *testing.T) {
	for line, want := range map[string]string{
		"#!/bin/sh":                   "Bash",
		"#!/bin/bash -eu":             "Bash",
		"#!/usr/bin/env bash":         "Bash",
		"#!/usr/bin/env -S bash -eu":  "Bash",
		"#!/usr/bin/env python3":      "Python",
		"#!/usr/bin/python3.12":       "Python",
		"#! /usr/bin/env node":        "JavaScript",
		"#!/usr/bin/env ruby":         "Ruby",
		"#!/usr/bin/perl -w":          "Perl",
		"#!/usr/bin/env FOO=1 python": "Python",
		"#!/usr/local/bin/fish":       "Fish",
	} {
		lexer := lexerForPath("bin/tool", lexerHints{text: line + "\necho hi\n"})
		require.NotNilf(tt, lexer, "%s", line)
		require.Equalf(tt, want, lexerName(lexer), "%s", line)
	}
	require.Nil(tt, lexerForPath("bin/tool", lexerHints{text: "#!/opt/unknown-interpreter\n"}))
	require.Nil(tt, lexerForPath("bin/tool", lexerHints{text: "echo no shebang\n"}))
	// A known extension wins over the interpreter line.
	require.Equal(tt, "Go", lexerName(lexerForPath("gen.go", lexerHints{text: "#!/usr/bin/env python3\n"})))
}

func TestCustomLexers(tt *testing.T) {
	mod := lexSource(tt, "go.mod", "module example.com/app // main module\n\ngo 1.24\n\nrequire (\n\tgithub.com/a/b v1.2.3 // indirect\n)\n\nreplace example.com/x => ../x")
	require.Equal(tt, TokenRoleSyntaxKeyword, roleOf(tt, mod[0], "module"))
	require.Equal(tt, TokenRoleSyntaxComment, roleOf(tt, mod[0], "main module"))
	require.Equal(tt, TokenRoleSyntaxNumber, roleOf(tt, mod[2], "1.24"))
	require.Equal(tt, TokenRoleSyntaxKeyword, roleOf(tt, mod[4], "require"))
	require.Equal(tt, TokenRoleSyntaxNumber, roleOf(tt, mod[5], "v1.2.3"))
	require.Equal(tt, TokenRoleSyntaxComment, roleOf(tt, mod[5], "indirect"))
	require.Equal(tt, TokenRoleSyntaxOperator, roleOf(tt, mod[8], "=>"))
	require.NotEqual(tt, TokenRoleSyntaxKeyword, roleOf(tt, mod[5], "github.com/a/b"))

	sum := lexSource(tt, "go.sum", "github.com/a/b v1.2.3 h1:abc=\ngithub.com/a/b v1.2.3/go.mod h1:def=")
	require.Equal(tt, TokenRoleSyntaxNumber, roleOf(tt, sum[0], "v1.2.3"))
	require.Equal(tt, TokenRoleSyntaxComment, roleOf(tt, sum[1], "h1:def="))

	ignore := lexSource(tt, ".gitignore", "# build output\n/dist/\n*.log\n!keep.log\nfoo[0-9].txt")
	require.Equal(tt, TokenRoleSyntaxComment, roleOf(tt, ignore[0], "build output"))
	require.Equal(tt, TokenRoleSyntaxRegex, roleOf(tt, ignore[2], "*"))
	require.Equal(tt, TokenRoleSyntaxKeyword, roleOf(tt, ignore[3], "!"))
	require.Equal(tt, TokenRoleSyntaxPlain, roleOf(tt, ignore[3], "keep.log"))
	require.Equal(tt, TokenRoleSyntaxRegex, roleOf(tt, ignore[4], "[0-9]"))

	owners := lexSource(tt, "CODEOWNERS", "# owners\n*.go @org/backend dev@example.com\n/docs/ @writer")
	require.Equal(tt, TokenRoleSyntaxComment, roleOf(tt, owners[0], "owners"))
	require.Equal(tt, TokenRoleSyntaxRegex, roleOf(tt, owners[1], "*"))
	require.Equal(tt, TokenRoleSyntaxAttribute, roleOf(tt, owners[1], "@org/backend"))
	require.Equal(tt, TokenRoleSyntaxString, roleOf(tt, owners[1], "dev@example.com"))
	require.Equal(tt, TokenRoleSyntaxAttribute, roleOf(tt, owners[2], "@writer"))

	attributes := lexSource(tt, ".gitattributes", "*.png binary\n*.go text eol=lf -diff")
	require.Equal(tt, TokenRoleSyntaxAttribute, roleOf(tt, attributes[0], "binary"))
	require.Equal(tt, TokenRoleSyntaxAttribute, roleOf(tt, attributes[1], "eol"))
	require.Equal(tt, TokenRoleSyntaxString, roleOf(tt, attributes[1], "lf"))
	require.Equal(tt, TokenRoleSyntaxAttribute, roleOf(tt, attributes[1], "diff"))

	procfile := lexSource(tt, "Procfile", "web: bundle exec puma -p $PORT\nworker: echo \"hi\"")
	require.Equal(tt, TokenRoleSyntaxTag, roleOf(tt, procfile[0], "web"))
	require.Equal(tt, TokenRoleSyntaxParameter, roleOf(tt, procfile[0], "$PORT"))
	require.Equal(tt, TokenRoleSyntaxString, roleOf(tt, procfile[1], "hi"))

	// Custom lexers reproduce their input exactly.
	for name, source := range map[string]string{
		"go.mod":         "module x\n\nrequire (\n\ta/b v1.0.0\n)\nweird = [ \"x\" ] `raw`\n",
		"go.sum":         "a/b v1.0.0 h1:x=\nnot a sum line\n\n",
		".gitignore":     "a\\ b\n[unclosed\n**/x?y\n  # indented\n\n",
		".gitattributes": "[a-z]*.txt  text   # trailing\n\n@odd =x\n",
		"Procfile":       "# c\nweb: run\nnot a process line\n",
	} {
		var b strings.Builder
		for i, line := range lexSource(tt, name, source) {
			if i > 0 {
				b.WriteByte('\n')
			}
			for _, segment := range line {
				b.WriteString(segment.Text)
			}
		}
		require.Equalf(tt, source, b.String(), "%s", name)
	}
}

func TestScriptRefinement_TypeScript(tt *testing.T) {
	source := strings.Join([]string{
		/* 0 */ `import { useState } from "react";`,
		/* 1 */ `export class UserStore extends BaseStore implements Disposable, Serializable {`,
		/* 2 */ `  private cache = new Map<string, User>();`,
		/* 3 */ `  async load(id: string): Promise<User> {`,
		/* 4 */ `    const user = await this.api.fetchUser(id);`,
		/* 5 */ "    console.log(`loaded ${formatName(user)} call(me)`); // later(x)",
		/* 6 */ `    if (user.type) { return wrap(user)(id); }`,
		/* 7 */ `    return "skip(this)";`,
		/* 8 */ `  }`,
		/* 9 */ `}`,
		/* 10 */ `interface Props { title: string }`,
		/* 11 */ `type Alias = UserStore | null;`,
		/* 12 */ `enum Color { Red }`,
		/* 13 */ `function main() {`,
		/* 14 */ `  const view = new ui.Panel(1);`,
		/* 15 */ `}`,
	}, "\n")
	lines := lexSource(tt, "store.ts", source)

	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, lines[1], "UserStore"))
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, lines[1], "BaseStore"))
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, lines[1], "Disposable"))
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, lines[1], "Serializable"))
	require.Equal(tt, TokenRoleSyntaxKeyword, roleOf(tt, lines[1], "class"))
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, lines[2], "Map"))
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, lines[2], "User"), "type arguments are not JSX in a .ts file")
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, lines[3], "load"))
	require.Equal(tt, TokenRoleSyntaxKeyword, roleOf(tt, lines[3], "async"))

	// A property chain: only the name that is called is a function.
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, lines[4], "fetchUser"))
	require.Equal(tt, TokenRoleSyntaxIdentifier, roleOf(tt, lines[4], "api"))
	require.Equal(tt, TokenRoleSyntaxIdentifier, roleOf(tt, lines[4], "user"))
	require.Equal(tt, TokenRoleSyntaxKeyword, roleOf(tt, lines[4], "await"))

	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, lines[5], "log"))
	require.Equal(tt, TokenRoleSyntaxIdentifier, roleOf(tt, lines[5], "console"))
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, lines[5], "formatName"), "code inside ${} is code")
	require.Equal(tt, TokenRoleSyntaxString, roleOf(tt, lines[5], "call(me)"), "template text is untouched")
	require.Equal(tt, TokenRoleSyntaxComment, roleOf(tt, lines[5], "later(x)"))

	require.Equal(tt, TokenRoleSyntaxKeyword, roleOf(tt, lines[6], "if"), "keywords before ( stay keywords")
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, lines[6], "wrap"))
	require.Equal(tt, TokenRoleSyntaxString, roleOf(tt, lines[7], "skip(this)"))

	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, lines[10], "Props"))
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, lines[11], "Alias"))
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, lines[12], "Color"))
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, lines[13], "main"))
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, lines[14], "Panel"))
	require.Equal(tt, TokenRoleSyntaxIdentifier, roleOf(tt, lines[14], "ui"))

	// The text is reproduced exactly.
	for i, line := range strings.Split(source, "\n") {
		var b strings.Builder
		for _, segment := range lines[i] {
			b.WriteString(segment.Text)
		}
		require.Equal(tt, line, b.String())
	}
}

func TestScriptRefinement_JSXKeepsTags(tt *testing.T) {
	source := strings.Join([]string{
		/* 0 */ `export function App({ title }: Props) {`,
		/* 1 */ `  const [count, setCount] = useState<number>(0);`,
		/* 2 */ `  return (`,
		/* 3 */ `    <Layout title={title} onClick={() => setCount(count + 1)}>`,
		/* 4 */ `      <span className="total">{format(count)}</span>`,
		/* 5 */ `    </Layout>`,
		/* 6 */ `  );`,
		/* 7 */ `}`,
	}, "\n")
	lines := lexSource(tt, "App.tsx", source)
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, lines[0], "App"))
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, lines[1], "useState"))
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, lines[1], "number"), "type arguments straight after a name")
	require.Equal(tt, TokenRoleSyntaxIdentifier, roleOf(tt, lines[1], "setCount"))
	require.Equal(tt, TokenRoleSyntaxTag, roleOf(tt, lines[3], "Layout"), "a PascalCase element stays a tag")
	require.Equal(tt, TokenRoleSyntaxAttribute, roleOf(tt, lines[3], "onClick"))
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, lines[3], "setCount"))
	require.Equal(tt, TokenRoleSyntaxTag, roleOf(tt, lines[4], "span"))
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, lines[4], "format"))
	require.Equal(tt, TokenRoleSyntaxTag, roleOf(tt, lines[5], "Layout"))

	jsx := lexSource(tt, "Card.jsx", "class Card extends React.Component {\n  render() { return <Panel kind=\"x\">{label(this.props)}</Panel>; }\n}")
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, jsx[0], "Card"))
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, jsx[0], "Component"))
	require.Equal(tt, TokenRoleSyntaxIdentifier, roleOf(tt, jsx[0], "React"))
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, jsx[1], "render"))
	require.Equal(tt, TokenRoleSyntaxTag, roleOf(tt, jsx[1], "Panel"))
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, jsx[1], "label"))

	js := lexSource(tt, "util.js", "const fs = require('fs');\nclass A extends B { m() { return new C(1); } }\nfunction go(alpha) { alpha.beta.gamma(1); x.type = 2; }")
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, js[0], "require"))
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, js[1], "A"))
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, js[1], "B"))
	require.Equal(tt, TokenRoleSyntaxType, roleOf(tt, js[1], "C"))
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, js[2], "go"))
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, js[2], "gamma"))
	require.Equal(tt, TokenRoleSyntaxIdentifier, roleOf(tt, js[2], "beta"))

	// Other languages are not post-processed.
	_, wrapped := lexers.Get("Go").(scriptLexer)
	require.False(tt, wrapped)
	goLines := lexSource(tt, "main.go", "package x\nfunc run() { call(1) }")
	require.Equal(tt, TokenRoleSyntaxFunction, roleOf(tt, goLines[1], "run"))
}
