package app

import (
	"fmt"
	"strings"
	"sync"

	t "github.com/darrenburns/terma"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Comment bodies are Markdown written by people and agents. They are parsed
// into Terma widgets, never executed or fetched: links show their target,
// images show their description, and raw HTML is shown as text.
var markdownParser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()

type markdownRenderer struct {
	source  []byte
	theme   t.ThemeData
	palette ThemePalette
	// summary keeps source line breaks so a preview can stop at the first.
	summary bool
}

type markdownBodyCacheKey struct {
	body       string
	themeName  string
	background t.Color
	primary    t.Color
	text       t.Color
	surface    t.Color
}

var (
	markdownCacheMu      sync.RWMutex
	markdownBodyCache    = map[markdownBodyCacheKey]t.Widget{}
	markdownSummaryCache = map[string]string{}
)

// markdownBody renders one comment message.
func markdownBody(body string, theme t.ThemeData) t.Widget {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	key := markdownBodyCacheKey{
		body:       body,
		themeName:  theme.Name,
		background: theme.Background,
		primary:    theme.Primary,
		text:       theme.Text,
		surface:    theme.Surface,
	}
	markdownCacheMu.RLock()
	if cached, ok := markdownBodyCache[key]; ok {
		markdownCacheMu.RUnlock()
		return cached
	}
	markdownCacheMu.RUnlock()

	source := []byte(body)
	r := markdownRenderer{source: source, theme: theme, palette: NewThemePalette(theme)}
	blocks := r.blocks(markdownParser.Parse(text.NewReader(source)), false)
	var widget t.Widget
	if len(blocks) == 1 {
		widget = blocks[0]
	} else {
		widget = t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Children: blocks}
	}

	markdownCacheMu.Lock()
	if len(markdownBodyCache) > 256 {
		clear(markdownBodyCache)
	}
	markdownBodyCache[key] = widget
	markdownCacheMu.Unlock()
	return widget
}

func (r markdownRenderer) blocks(parent ast.Node, tight bool) []t.Widget {
	var out []t.Widget
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		if len(out) > 0 && !tight {
			out = append(out, t.Spacer{Height: t.Cells(1)})
		}
		out = append(out, r.block(n))
	}
	return out
}

func (r markdownRenderer) paragraph(spans []t.Span) t.Widget {
	return t.Text{Spans: spans, Wrap: t.WrapSoft, Style: t.Style{Width: t.Flex(1), ForegroundColor: r.theme.Text}}
}

func (r markdownRenderer) block(n ast.Node) t.Widget {
	switch node := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		return r.paragraph(r.inlines(node, t.SpanStyle{}))
	case *ast.Heading:
		style := t.SpanStyle{Bold: true, Foreground: r.theme.Text}
		if node.Level <= 2 {
			style.Foreground = r.theme.Primary
		}
		return r.paragraph(r.inlines(node, style))
	case *ast.FencedCodeBlock:
		return r.code(node, string(node.Language(r.source)))
	case *ast.CodeBlock:
		return r.code(node, "")
	case *ast.Blockquote:
		// The bar is a backdrop sized by the quoted content.
		return t.Stack{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Children: []t.Widget{
			t.PositionedFill(quoteBar{Color: r.theme.TextMuted}),
			t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto, Padding: t.EdgeInsets{Left: 2}}, Children: r.blocks(node, false)},
		}}
	case *ast.List:
		return r.list(node)
	case *ast.ThematicBreak:
		return t.Text{Content: strings.Repeat("─", 24), Style: t.Style{ForegroundColor: r.theme.TextMuted}}
	case *east.Table:
		return r.table(node)
	default:
		// HTML blocks and anything unrecognised: show the source text.
		source := r.lines(n)
		if html, ok := n.(*ast.HTMLBlock); ok && html.HasClosure() {
			source += string(html.ClosureLine.Value(r.source))
		}
		return t.Text{Content: safeText(strings.TrimRight(source, "\n")), Wrap: t.WrapSoft, Style: t.Style{Width: t.Flex(1), ForegroundColor: r.theme.TextMuted}}
	}
}

func (r markdownRenderer) lines(n ast.Node) string {
	var b strings.Builder
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		segment := lines.At(i)
		b.Write(segment.Value(r.source))
	}
	return b.String()
}

// code highlights a fenced block when its language is known. The block is
// lexed as a whole, so strings and comments that span lines are recognised;
// a block that cannot be tokenised is shown as plain text.
func (r markdownRenderer) code(n ast.Node, language string) t.Widget {
	source := strings.TrimRight(r.lines(n), "\n")
	lines := strings.Split(source, "\n")
	for i, line := range lines {
		lines[i] = strings.ReplaceAll(safeText(line), "\t", "    ")
	}
	lexed := lexMultiLines(lexerForLanguage(fenceLanguage(language)), lines)
	var rows []t.Widget
	for i, line := range lines {
		spans := make([]t.Span, 0, len(lexed[i]))
		for _, segment := range lexed[i] {
			style, _ := r.palette.StyleForRole(segment.Role)
			spans = append(spans, t.StyledSpan(segment.Text, style))
		}
		if line == "" {
			spans = []t.Span{t.PlainSpan(" ")}
		} else if len(spans) == 0 {
			spans = []t.Span{t.PlainSpan(line)}
		}
		rows = append(rows, t.Text{Spans: spans, Wrap: t.WrapSoft, Style: t.Style{Width: t.Flex(1), ForegroundColor: r.theme.Text}})
	}
	return t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto, Padding: t.EdgeInsetsXY(1, 0), BackgroundColor: r.theme.Background}, Children: rows}
}

// fenceLanguage is the language named on a fence, without attributes such as
// the title in "go title=main.go" or the braces in "{.python}".
func fenceLanguage(info string) string {
	fields := strings.FieldsFunc(info, func(r rune) bool { return r == ' ' || r == '\t' || r == ',' || r == '{' || r == '}' })
	if len(fields) == 0 {
		return ""
	}
	return strings.TrimPrefix(fields[0], ".")
}

func (r markdownRenderer) list(list *ast.List) t.Widget {
	var items []t.Widget
	number := list.Start
	width := 2
	if list.IsOrdered() {
		width = len(fmt.Sprint(number+list.ChildCount()-1)) + 2
	}
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		if len(items) > 0 && !list.IsTight {
			items = append(items, t.Spacer{Height: t.Cells(1)})
		}
		marker := "•"
		if list.IsOrdered() {
			marker = fmt.Sprintf("%d%c", number, list.Marker)
			number++
		}
		if box := taskCheckBox(item); box != nil {
			marker = "☐"
			if box.IsChecked {
				marker = "☑"
			}
		}
		items = append(items, t.Row{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Children: []t.Widget{
			t.Text{Content: marker, Style: t.Style{Width: t.Cells(width), ForegroundColor: r.theme.TextMuted}},
			t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Children: r.blocks(item, list.IsTight)},
		}})
	}
	return t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Children: items}
}

// taskCheckBox finds a GFM task marker at the start of a list item.
func taskCheckBox(item ast.Node) *east.TaskCheckBox {
	if first := item.FirstChild(); first != nil {
		if box, ok := first.FirstChild().(*east.TaskCheckBox); ok {
			return box
		}
	}
	return nil
}

// table renders rows with aligned-looking separators; cells wrap as text.
func (r markdownRenderer) table(table *east.Table) t.Widget {
	var rows []t.Widget
	for row := table.FirstChild(); row != nil; row = row.NextSibling() {
		style := t.SpanStyle{}
		if _, header := row.(*east.TableHeader); header {
			style.Bold = true
		}
		var spans []t.Span
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			if len(spans) > 0 {
				spans = append(spans, t.StyledSpan(" │ ", t.SpanStyle{Foreground: r.theme.TextMuted}))
			}
			spans = append(spans, r.inlines(cell, style)...)
		}
		rows = append(rows, r.paragraph(spans))
	}
	return t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Children: rows}
}

func (r markdownRenderer) inlines(parent ast.Node, style t.SpanStyle) []t.Span {
	var spans []t.Span
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		spans = append(spans, r.inline(n, style)...)
	}
	return spans
}

func (r markdownRenderer) span(value string, style t.SpanStyle) t.Span {
	return t.StyledSpan(safeText(value), style)
}

// unescapeMarkdown resolves entities and backslash escapes in one pass, so an
// escaped "\&lt;" stays literal.
func unescapeMarkdown(source []byte) string {
	var b strings.Builder
	flush := func(part []byte) { b.Write(util.ResolveEntityNames(util.ResolveNumericReferences(part))) }
	start := 0
	for i := 0; i+1 < len(source); i++ {
		if source[i] == '\\' && util.IsPunct(source[i+1]) {
			flush(source[start:i])
			b.WriteByte(source[i+1])
			i++
			start = i + 1
		}
	}
	flush(source[start:])
	return b.String()
}

func (r markdownRenderer) inline(n ast.Node, style t.SpanStyle) []t.Span {
	switch node := n.(type) {
	case *ast.Text:
		value := unescapeMarkdown(node.Segment.Value(r.source))
		spans := []t.Span{r.span(value, style)}
		if node.HardLineBreak() || (node.SoftLineBreak() && r.summary) {
			spans = append(spans, t.PlainSpan("\n"))
		} else if node.SoftLineBreak() {
			spans = append(spans, r.span(" ", style))
		}
		return spans
	case *ast.String:
		return []t.Span{r.span(string(node.Value), style)}
	case *ast.CodeSpan:
		code := style
		code.Foreground = r.theme.Accent
		code.Background = r.theme.Background
		var b strings.Builder
		for child := node.FirstChild(); child != nil; child = child.NextSibling() {
			if segment, ok := child.(*ast.Text); ok {
				b.Write(segment.Segment.Value(r.source))
			}
		}
		return []t.Span{r.span(strings.ReplaceAll(b.String(), "\n", " "), code)}
	case *ast.Emphasis:
		if node.Level >= 2 {
			style.Bold = true
		} else {
			style.Italic = true
		}
		return r.inlines(node, style)
	case *east.Strikethrough:
		style.Strikethrough = true
		return r.inlines(node, style)
	case *ast.Link:
		link := style
		link.Foreground, link.Underline = r.theme.Primary, t.UnderlineSingle
		spans := r.inlines(node, link)
		if destination := string(node.Destination); destination != "" && destination != plainText(spans) && !r.summary {
			spans = append(spans, r.span(" ("+destination+")", t.SpanStyle{Foreground: r.theme.TextMuted}))
		}
		return spans
	case *ast.AutoLink:
		link := style
		link.Foreground, link.Underline = r.theme.Primary, t.UnderlineSingle
		return []t.Span{r.span(string(node.URL(r.source)), link)}
	case *ast.Image:
		alt := plainText(r.inlines(node, style))
		return []t.Span{r.span("[image: "+alt+"] ("+string(node.Destination)+")", t.SpanStyle{Foreground: r.theme.TextMuted})}
	case *ast.RawHTML:
		var b strings.Builder
		for i := 0; i < node.Segments.Len(); i++ {
			segment := node.Segments.At(i)
			b.Write(segment.Value(r.source))
		}
		return []t.Span{r.span(b.String(), style)}
	case *east.TaskCheckBox:
		return nil // drawn as the list marker
	default:
		return r.inlines(n, style)
	}
}

func plainText(spans []t.Span) string {
	var b strings.Builder
	for _, span := range spans {
		b.WriteString(span.Text)
	}
	return b.String()
}

// markdownSummary is a one-line preview: the first line of text with Markdown
// syntax removed.
func markdownSummary(body string) string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	markdownCacheMu.RLock()
	if cached, ok := markdownSummaryCache[body]; ok {
		markdownCacheMu.RUnlock()
		return cached
	}
	markdownCacheMu.RUnlock()

	source := []byte(body)
	r := markdownRenderer{source: source, summary: true}
	var line string
	_ = ast.Walk(markdownParser.Parse(text.NewReader(source)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || line != "" {
			return ast.WalkContinue, nil
		}
		switch n.(type) {
		case *ast.Paragraph, *ast.TextBlock, *ast.Heading:
			line = strings.SplitN(plainText(r.inlines(n, t.SpanStyle{})), "\n", 2)[0]
			return ast.WalkSkipChildren, nil
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			line = strings.TrimSpace(strings.SplitN(r.lines(n), "\n", 2)[0])
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})

	markdownCacheMu.Lock()
	if len(markdownSummaryCache) > 512 {
		clear(markdownSummaryCache)
	}
	markdownSummaryCache[body] = line
	markdownCacheMu.Unlock()
	return line
}

// quoteBar draws a block quote's rule down its full height.
type quoteBar struct {
	Color t.Color
}

func (q quoteBar) Build(t.BuildContext) t.Widget { return q }
func (q quoteBar) GetStyle() t.Style             { return t.Style{} }
func (q quoteBar) Render(ctx *t.RenderContext) {
	for y := 0; y < ctx.Height; y++ {
		ctx.DrawStyledText(0, y, "▎", t.Style{ForegroundColor: q.Color})
	}
}
