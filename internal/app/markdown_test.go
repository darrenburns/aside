package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	uv "github.com/darrenburns/ultraviolet"
	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

// renderMarkdown draws a comment body at a fixed width and returns its rows.
func renderMarkdown(tt *testing.T, body string, width int) (string, *uv.Buffer) {
	tt.Helper()
	theme, _ := t.GetTheme(t.ThemeNameObsidianTide)
	height := 40
	buffer := uv.NewBuffer(width, height)
	renderer := t.NewRenderer(buffer, width, height, t.NewFocusManager(), t.NewAnySignal[t.Focusable](nil), t.NewAnySignal[t.Widget](nil))
	renderer.Render(t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Flex(1)}, Children: []t.Widget{markdownBody(body, theme)}})
	var rows []string
	for _, row := range strings.Split(reviewBufferText(buffer, width, height), "\n") {
		rows = append(rows, strings.TrimRight(row, " "))
	}
	return strings.TrimRight(strings.Join(rows, "\n"), "\n"), buffer
}

func cellWith(buffer *uv.Buffer, width, height int, text string) *uv.Cell {
	for y := 0; y < height; y++ {
		var row strings.Builder
		for x := 0; x < width; x++ {
			row.WriteString(buffer.CellAt(x, y).Content)
		}
		if i := strings.Index(row.String(), text); i >= 0 {
			return buffer.CellAt(len([]rune(row.String()[:i])), y)
		}
	}
	return nil
}

func TestMarkdownBlocks(tt *testing.T) {
	body := strings.Join([]string{
		"## Summary",
		"",
		"Names with **only spaces** become `\"\"` and the _greeting_ breaks. See [the spec](https://example.test/spec) or https://example.test/raw.",
		"",
		"1. Trim the name",
		"2. Fall back to `friend`",
		"",
		"- [x] regression test",
		"- [ ] docs",
		"",
		"> Quoted context that is long enough to wrap onto a second line inside the quote.",
		"",
		"```go",
		"func Greeting(name string) string {",
		"\treturn \"Hello\"",
		"}",
		"```",
		"",
		"| Input | Output |",
		"| --- | --- |",
		"| `\"  \"` | ~~Hello,~~ friend |",
		"",
		"---",
	}, "\n")
	out, buffer := renderMarkdown(tt, body, 60)
	for _, want := range []string{
		"Summary",
		"Names with only spaces become \"\" and the greeting breaks.",
		"the spec (https://example.test/spec)",
		"1. Trim the name",
		"2. Fall back to friend",
		"☑ regression test",
		"☐ docs",
		"▎ Quoted context that is long enough to wrap onto a second",
		"▎ line inside the quote.",
		"func Greeting(name string) string {",
		"    return \"Hello\"",
		"Input │ Output",
		"\"  \" │ Hello, friend",
		"────────",
	} {
		require.Contains(tt, out, want)
	}
	for _, syntax := range []string{"##", "**", "_greeting_", "```", "[x]", "](", "~~", "- [ ]"} {
		require.NotContains(tt, out, syntax, "Markdown syntax is rendered, not shown")
	}
	require.True(tt, cellWith(buffer, 60, 40, "only spaces").Style.Attrs&uv.AttrBold != 0, "strong text is bold")
	require.True(tt, cellWith(buffer, 60, 40, "greeting breaks").Style.Attrs&uv.AttrItalic != 0, "emphasis is italic")
	require.True(tt, cellWith(buffer, 60, 40, "Hello, friend").Style.Attrs&uv.AttrStrikethrough != 0, "strikethrough")
	require.NotEqual(tt, cellWith(buffer, 60, 40, "func Greeting").Style.Fg, cellWith(buffer, 60, 40, "Greeting(name").Style.Fg, "code blocks are highlighted")
}

func TestMarkdownIsDisplayedNotExecuted(tt *testing.T) {
	out, _ := renderMarkdown(tt, "<script>alert(1)</script>\n\nInline <b>tag</b> and ![diagram](https://example.test/x.png)\n\nBell \x07 and escape \x1b[31m", 70)
	require.Contains(tt, out, "<script>alert(1)</script>", "raw HTML is shown as text")
	require.Contains(tt, out, "Inline <b>tag</b>")
	require.Contains(tt, out, "[image: diagram] (https://example.test/x.png)", "images are described, never fetched")
	require.Contains(tt, out, "Bell � and escape �[31m", "control characters are neutralised")
}

func TestMarkdownPlainTextIsUnchanged(tt *testing.T) {
	out, _ := renderMarkdown(tt, "Handle an empty name before formatting.", 70)
	require.Equal(tt, "Handle an empty name before formatting.", out)
	out, _ = renderMarkdown(tt, "First line\nsecond line of the same paragraph", 70)
	require.Equal(tt, "First line second line of the same paragraph", out, "soft breaks join like Markdown")
	out, _ = renderMarkdown(tt, "Line one  \nLine two", 70)
	require.Equal(tt, "Line one\nLine two", out, "hard breaks are kept")
	out, _ = renderMarkdown(tt, "```\nunterminated fence\nstill code", 70)
	require.Contains(tt, out, "unterminated fence\n still code")
}

func TestMarkdownSummaries(tt *testing.T) {
	cases := map[string]string{
		"**Bug:** empty names break `Greeting`.": "Bug: empty names break Greeting.",
		"## Heading\nBody":                       "Heading",
		"First line\nsecond line":                "First line",
		"```go\nreturn nil\n```":                 "return nil",
		"- [x] done item":                        "done item",
		"[link text](https://example.test)":      "link text",
		"\n\n  indented but not code":            "indented but not code",
	}
	for body, want := range cases {
		require.Equal(tt, want, strings.Join(strings.Fields(markdownSummary(body)), " "), body)
	}
	require.Equal(tt, "Bug: empty names", reviewEntrySummary(ReviewThread{Messages: []ReviewMessage{{Body: "**Bug:** empty names"}}}))
}

func TestSnapshotAsideMarkdownComment(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	a := appFixture(tt)
	body := "**Whitespace-only names** produce `\"Hello, \"`.\n\n1. Trim with `strings.TrimSpace`\n2. Fall back to `friend`\n\n```go\nname = strings.TrimSpace(name)\nif name == \"\" {\n\tname = \"friend\"\n}\n```\n\n> The README promises a greeting for everyone.\n\nSee [issue 42](https://example.test/issues/42)."
	r, err := a.store.Publish(a.review.ID, "review-agent", []AnnotationInput{{Key: "md", Snapshot: a.review.Current, Path: "main.go", Side: "new", Start: 5, End: 5, Kind: "finding", Body: body}}, true)
	require.NoError(tt, err)
	a.apply(r)
	a.nextThread(1)
	t.AssertSnapshot(tt, a, 110, 46, "An agent finding written in Markdown: bold, inline code, a numbered list, a highlighted Go block, a quote and a link")
}

// failingLexer stands in for a lexer that cannot tokenise its input.
type failingLexer struct {
	chroma.Lexer
	panics bool
}

func (l failingLexer) Tokenise(*chroma.TokeniseOptions, string) (chroma.Iterator, error) {
	if l.panics {
		panic("lexer bug")
	}
	return nil, errors.New("cannot tokenise")
}

func TestMarkdownCodeFencesAreLexedAsABlock(tt *testing.T) {
	body := strings.Join([]string{
		"```python",
		"def greet():",
		`    """Return a greeting.`,
		"    import os is prose here",
		`    """`,
		"    return 42",
		"```",
		"",
		"```js",
		"const html = `",
		"  function notCode() {}",
		"`;",
		"```",
	}, "\n")
	out, buffer := renderMarkdown(tt, body, 60)
	require.Contains(tt, out, "    import os is prose here")
	docstring := cellWith(buffer, 60, 40, "Return a greeting").Style.Fg
	require.Equal(tt, docstring, cellWith(buffer, 60, 40, "import os").Style.Fg, "a docstring's later lines are still string-coloured")
	require.NotEqual(tt, docstring, cellWith(buffer, 60, 40, "def greet").Style.Fg)
	require.NotEqual(tt, docstring, cellWith(buffer, 60, 40, "42").Style.Fg, "numbers are not string-coloured")
	require.NotEqual(tt, cellWith(buffer, 60, 40, "return 42").Style.Fg, cellWith(buffer, 60, 40, "42").Style.Fg)
	require.Equal(tt, cellWith(buffer, 60, 40, "const html = `").Style.Fg == cellWith(buffer, 60, 40, "function notCode").Style.Fg, false, "template text is not keyword-coloured")
}

func TestMarkdownDiffFenceIsColoured(tt *testing.T) {
	out, buffer := renderMarkdown(tt, "```diff\n-old line\n+new line\n same line\n```", 60)
	require.Contains(tt, out, "-old line\n +new line\n  same line")
	removed, added, same := cellWith(buffer, 60, 40, "-old line").Style.Fg, cellWith(buffer, 60, 40, "+new line").Style.Fg, cellWith(buffer, 60, 40, "same line").Style.Fg
	require.NotEqual(tt, removed, added)
	require.NotEqual(tt, removed, same)
	require.NotEqual(tt, added, same)
}

func TestMarkdownFenceThatFailsToTokeniseIsPlainNotBlank(tt *testing.T) {
	lines := []string{"first line", "", "third line"}
	for _, lexer := range []chroma.Lexer{failingLexer{Lexer: lexers.Get("go")}, failingLexer{Lexer: lexers.Get("go"), panics: true}} {
		lexed := lexMultiLines(lexer, lines)
		require.Equal(tt, []RenderedSegment{{Text: "first line", Role: TokenRoleSyntaxPlain}}, lexed[0])
		require.Empty(tt, lexed[1])
		require.Equal(tt, []RenderedSegment{{Text: "third line", Role: TokenRoleSyntaxPlain}}, lexed[2])
	}
	// Unknown and attribute-laden fence languages still show their text.
	out, _ := renderMarkdown(tt, "```no-such-language\nkeep this text\n```\n\n```go title=\"main.go\"\nfunc main() {}\n```\n\n```ts\nconst n: number = f<T>(1);\n```", 60)
	require.Contains(tt, out, "keep this text")
	require.Contains(tt, out, "func main() {}")
	require.Contains(tt, out, "const n: number = f<T>(1);")
	require.Equal(tt, "go", fenceLanguage("go title=main.go"))
	require.Equal(tt, "python", fenceLanguage("{.python .numberLines}"))
	require.Nil(tt, lexerForLanguage(""))
}
