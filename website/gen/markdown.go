package main

import (
	"bytes"
	"fmt"
	"html"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"gopkg.in/yaml.v3"
)

// ShotAnnotation defines an interactive callout hotspot overlaid on a page screenshot.
type ShotAnnotation struct {
	ID      int     `yaml:"id"`
	X       float64 `yaml:"x"`
	Y       float64 `yaml:"y"`
	PairX   float64 `yaml:"pair_x"`
	PairY   float64 `yaml:"pair_y"`
	Pointer string  `yaml:"pointer"`
	Side    string  `yaml:"side"`
	Short   string  `yaml:"short"`
	Title   string  `yaml:"title"`
	Body    string  `yaml:"body"`
}

// Frontmatter holds standard YAML frontmatter for a documentation page.
type Frontmatter struct {
	Title       string           `yaml:"title"`
	Description string           `yaml:"description"`
	Section     string           `yaml:"section"`
	Order       int              `yaml:"order"`
	Annotations []ShotAnnotation `yaml:"annotations"`
}

// TOCItem represents a heading entry for the "On This Page" rail.
type TOCItem struct {
	ID    string
	Text  string
	Level int
}

// LinkRef captures an internal link found in Markdown so the build can validate it.
type LinkRef struct {
	SourceFile string
	TargetSlug string
	Anchor     string
	AssetPath  string
	Raw        string
}

// HeroImage captures the leading screenshot image extracted from index.md.
type HeroImage struct {
	Src string
	Alt string
}

// SearchSection holds a plain-text slice of a page for client-side search.
type SearchSection struct {
	Heading string
	Anchor  string
	Text    string
}

// RenderResult is the structured output of parsing one Markdown document.
type RenderResult struct {
	Frontmatter Frontmatter
	HTML        string
	TOC         []TOCItem
	HeadingIDs  map[string]bool
	Links       []LinkRef
	HeroImage   *HeroImage
	PlainText   string
	Sections    []SearchSection
}

// splitFrontmatter extracts leading YAML frontmatter delimited by --- lines.
func splitFrontmatter(src []byte) (Frontmatter, []byte, error) {
	var fm Frontmatter
	s := strings.ReplaceAll(string(src), "\r\n", "\n")
	if !strings.HasPrefix(s, "---\n") {
		return fm, []byte(s), nil
	}
	rest := s[4:]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		if strings.HasSuffix(rest, "\n---") {
			end = len(rest) - 4
			if err := yaml.Unmarshal([]byte(rest[:end]), &fm); err != nil {
				return fm, nil, fmt.Errorf("parse frontmatter: %w", err)
			}
			return fm, nil, nil
		}
		return fm, nil, fmt.Errorf("unterminated YAML frontmatter")
	}
	if err := yaml.Unmarshal([]byte(rest[:end]), &fm); err != nil {
		return fm, nil, fmt.Errorf("parse frontmatter: %w", err)
	}
	body := rest[end+5:]
	return fm, []byte(body), nil
}

// renderMarkdown converts one Markdown document into Lantern Studio HTML plus TOC,
// link validation refs, and plain-text search chunks.
func renderMarkdown(sourceFile, slug string, isHome bool, rootPrefix string, raw []byte, themeMap map[string]ThemeSpec) (*RenderResult, error) {
	fm, body, err := splitFrontmatter(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", sourceFile, err)
	}

	md := goldmark.New(
		goldmark.WithExtensions(
			extension.Table,
			extension.Strikethrough,
			extension.TaskList,
			extension.Linkify,
		),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
		),
		goldmark.WithRendererOptions(
			gmhtml.WithUnsafe(),
			renderer.WithNodeRenderers(
				util.Prioritized(&lanternNodeRenderer{
					themeMap: themeMap,
				}, 100),
			),
		),
	)

	doc := md.Parser().Parse(text.NewReader(body))

	res := &RenderResult{
		Frontmatter: fm,
		HeadingIDs:  make(map[string]bool),
	}

	// 1. Strip the leading H1 (templates render H1 + frontmatter description cleanly).
	//    On index.md, record the leading screenshot metadata for lightbox links while
	//    keeping it in the overview section below the animated hero stage.
	var toRemove []ast.Node
	strippedH1 := false
	for child := doc.FirstChild(); child != nil; child = child.NextSibling() {
		if !strippedH1 {
			if h, ok := child.(*ast.Heading); ok && h.Level == 1 {
				if res.Frontmatter.Title == "" {
					res.Frontmatter.Title = strings.TrimSpace(extractNodeText(h, body))
				}
				toRemove = append(toRemove, child)
				strippedH1 = true
				continue
			}
		}
		if isHome && res.HeroImage == nil {
			if p, ok := child.(*ast.Paragraph); ok && p.ChildCount() == 1 {
				if img, ok := p.FirstChild().(*ast.Image); ok {
					dest := string(img.Destination)
					rewritten, _ := rewriteDestination(sourceFile, rootPrefix, dest, true)
					res.HeroImage = &HeroImage{
						Src: rewritten,
						Alt: strings.TrimSpace(extractNodeText(img, body)),
					}
				}
			}
		}
	}
	for _, n := range toRemove {
		doc.RemoveChild(doc, n)
	}

	// 2. Collect headings with unique GitHub-style slug IDs, rewrite links/images,
	//    and annotate tables for keycap / theme-swatch rendering.
	usedIDs := make(map[string]int)
	var plainParts []string
	var sections []SearchSection
	curSec := SearchSection{Heading: fm.Title}

	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Heading:
			headingText := strings.TrimSpace(extractNodeText(node, body))
			id := uniqueSlug(headingText, usedIDs)
			node.SetAttributeString("id", []byte(id))
			res.HeadingIDs[id] = true
			if node.Level == 2 || node.Level == 3 {
				res.TOC = append(res.TOC, TOCItem{
					ID:    id,
					Text:  headingText,
					Level: node.Level,
				})
			}
			if node.Level == 2 {
				if strings.TrimSpace(curSec.Text) != "" {
					sections = append(sections, curSec)
				}
				curSec = SearchSection{Heading: headingText, Anchor: id}
			}
		case *ast.Link:
			dest := string(node.Destination)
			rewritten, ref := rewriteDestination(sourceFile, rootPrefix, dest, false)
			node.Destination = []byte(rewritten)
			if ref != nil {
				res.Links = append(res.Links, *ref)
			}
		case *ast.Image:
			dest := string(node.Destination)
			rewritten, ref := rewriteDestination(sourceFile, rootPrefix, dest, true)
			node.Destination = []byte(rewritten)
			if ref != nil {
				res.Links = append(res.Links, *ref)
			}
		case *extast.Table:
			annotateTable(node, body)
		case *ast.Paragraph:
			txt := strings.TrimSpace(extractNodeText(node, body))
			if txt != "" {
				plainParts = append(plainParts, txt)
				if curSec.Text != "" {
					curSec.Text += " "
				}
				curSec.Text += txt
			}
		case *ast.ListItem:
			// Capture first text block inside list items for search relevance.
			if first := node.FirstChild(); first != nil {
				if tb, ok := first.(*ast.TextBlock); ok {
					txt := strings.TrimSpace(extractNodeText(tb, body))
					if txt != "" {
						plainParts = append(plainParts, txt)
						if curSec.Text != "" {
							curSec.Text += " "
						}
						curSec.Text += txt
					}
				}
			}
		}
		return ast.WalkContinue, nil
	})
	if strings.TrimSpace(curSec.Text) != "" {
		sections = append(sections, curSec)
	}
	res.PlainText = strings.Join(plainParts, " ")
	res.Sections = sections

	// 3. Render AST to HTML.
	var buf bytes.Buffer
	if err := md.Renderer().Render(&buf, body, doc); err != nil {
		return nil, fmt.Errorf("%s: render html: %w", sourceFile, err)
	}
	rendered := buf.String()
	// Wrap GFM tables in responsive scroll containers without disturbing Goldmark's tbody logic.
	rendered = strings.ReplaceAll(rendered, "<table>", `<div class="table-wrap"><table>`)
	rendered = strings.ReplaceAll(rendered, "</table>", "</table></div>")
	// Upgrade the leading screenshot paragraph into an interactive annotated figure when configured.
	if len(fm.Annotations) > 0 && res.HeroImage != nil {
		rendered = upgradeAnnotatedScreenshot(rendered, res.HeroImage, fm.Annotations)
	}
	res.HTML = rendered
	return res, nil
}

var inlineCodeRE = regexp.MustCompile("`([^`]+)`")

func formatAnnotationBody(raw string) string {
	escaped := html.EscapeString(raw)
	return inlineCodeRE.ReplaceAllString(escaped, `<kbd class="keycap">$1</kbd>`)
}

func upgradeAnnotatedScreenshot(rendered string, img *HeroImage, annotations []ShotAnnotation) string {
	imgTag := `<p><img src="` + html.EscapeString(img.Src) + `" alt="` + html.EscapeString(img.Alt) + `"></p>`
	if !strings.Contains(rendered, imgTag) {
		return rendered
	}

	var b strings.Builder
	b.WriteString(`<figure class="annotated-shot" data-annotated-shot>`)
	b.WriteString(`<div class="annotated-shot-stage">`)
	b.WriteString(`<img src="` + html.EscapeString(img.Src) + `" alt="` + html.EscapeString(img.Alt) + `" class="annotated-shot-img" loading="eager">`)

	for _, ann := range annotations {
		idStr := fmt.Sprintf("%d", ann.ID)
		ptr := ann.Pointer
		if ptr == "" {
			ptr = "right"
		}
		side := ann.Side
		if side == "" {
			side = "left"
		}
		bodyHTML := formatAnnotationBody(ann.Body)

		fmt.Fprintf(&b,
			`<button type="button" class="shot-pin" data-pin-id="%s" data-pointer="%s" data-side="%s" data-title="%s" data-body-html="%s" style="left:%.2f%%;top:%.2f%%;" aria-expanded="false" aria-label="%s. %s">`+
				`<span class="shot-pin-pulse" aria-hidden="true"></span>`+
				`<span class="shot-pin-num">%s</span>`+
				`</button>`,
			idStr,
			html.EscapeString(ptr),
			html.EscapeString(side),
			html.EscapeString(ann.Title),
			html.EscapeString(bodyHTML),
			ann.X, ann.Y,
			idStr, html.EscapeString(ann.Title),
			idStr,
		)

		if ann.PairX > 0 && ann.PairY > 0 {
			fmt.Fprintf(&b,
				`<button type="button" class="shot-pin shot-pin--pair" data-pin-id="%s" data-pointer="%s" data-side="%s" data-title="%s" data-body-html="%s" style="left:%.2f%%;top:%.2f%%;" aria-expanded="false" aria-label="%s. %s (destination)">`+
					`<span class="shot-pin-num">%s</span>`+
					`</button>`,
				idStr,
				html.EscapeString(ptr),
				html.EscapeString(side),
				html.EscapeString(ann.Title),
				html.EscapeString(bodyHTML),
				ann.PairX, ann.PairY,
				idStr, html.EscapeString(ann.Title),
				idStr,
			)
		}
	}

	b.WriteString(`<div class="shot-popover" role="tooltip" hidden>`)
	b.WriteString(`<div class="shot-popover-hdr"><span class="shot-popover-num"></span><strong class="shot-popover-title"></strong></div>`)
	b.WriteString(`<p class="shot-popover-body"></p>`)
	b.WriteString(`</div>`)
	b.WriteString(`</div>`)

	b.WriteString(`<figcaption class="annotated-shot-bar">`)
	b.WriteString(`<div class="annotated-shot-meta">`)
	b.WriteString(`<span class="annotated-shot-hint">Hover or click any pin to explore the UI</span>`)
	b.WriteString(`<button type="button" class="stage-shot-btn" data-lightbox-src="` + html.EscapeString(img.Src) + `" data-lightbox-alt="` + html.EscapeString(img.Alt) + `">Full size ↗</button>`)
	b.WriteString(`</div>`)
	b.WriteString(`<div class="annotated-shot-chips" role="list">`)
	for _, ann := range annotations {
		idStr := fmt.Sprintf("%d", ann.ID)
		label := ann.Short
		if label == "" {
			label = ann.Title
		}
		fmt.Fprintf(&b,
			`<button type="button" class="shot-chip" data-pin-id="%s" aria-pressed="false">`+
				`<span class="shot-chip-num">%s</span><span>%s</span>`+
				`</button>`,
			idStr, idStr, html.EscapeString(label),
		)
	}
	b.WriteString(`</div>`)
	b.WriteString(`<div class="annotated-shot-detail" aria-live="polite" hidden></div>`)
	b.WriteString(`</figcaption>`)
	b.WriteString(`</figure>`)

	return strings.Replace(rendered, imgTag, b.String(), 1)
}

// annotateTable inspects the first header cell of a GFM table and marks first-column
// body cells so keybinding tables render sculpted <kbd> chips and theme tables render
// live clickable swatches.
func annotateTable(tbl *extast.Table, src []byte) {
	var firstHeader string
	for row := tbl.FirstChild(); row != nil; row = row.NextSibling() {
		if hdr, ok := row.(*extast.TableHeader); ok {
			if cell := hdr.FirstChild(); cell != nil {
				firstHeader = strings.ToLower(strings.TrimSpace(extractNodeText(cell, src)))
			}
			break
		}
	}

	mode := ""
	switch firstHeader {
	case "key", "keys":
		mode = "kbd"
	case "theme":
		mode = "theme"
	default:
		return
	}

	for row := tbl.FirstChild(); row != nil; row = row.NextSibling() {
		tr, ok := row.(*extast.TableRow)
		if !ok {
			continue
		}
		firstCell := tr.FirstChild()
		if firstCell == nil {
			continue
		}
		_ = ast.Walk(firstCell, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			if entering {
				if cs, ok := n.(*ast.CodeSpan); ok {
					cs.SetAttributeString("data-cell-mode", []byte(mode))
				}
			}
			return ast.WalkContinue, nil
		})
	}
}

func rewriteDestination(sourceFile, rootPrefix, raw string, isImage bool) (string, *LinkRef) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "mailto:") {
		return trimmed, nil
	}
	if strings.HasPrefix(trimmed, "#") {
		return trimmed, &LinkRef{
			SourceFile: sourceFile,
			Anchor:     strings.TrimPrefix(trimmed, "#"),
			Raw:        raw,
		}
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return trimmed, nil
	}
	cleanPath := path.Clean(u.Path)
	cleanPath = strings.TrimPrefix(cleanPath, "./")

	if isImage || strings.HasPrefix(cleanPath, "assets/") {
		target := joinRel(rootPrefix, cleanPath)
		return target, &LinkRef{
			SourceFile: sourceFile,
			AssetPath:  cleanPath,
			Raw:        raw,
		}
	}

	if strings.HasSuffix(cleanPath, ".md") {
		slug := strings.TrimSuffix(cleanPath, ".md")
		var target string
		if slug == "index" {
			if rootPrefix == "." {
				target = "./"
			} else {
				target = rootPrefix + "/"
			}
		} else {
			target = joinRel(rootPrefix, slug) + "/"
		}
		if u.Fragment != "" {
			target += "#" + u.Fragment
		}
		return target, &LinkRef{
			SourceFile: sourceFile,
			TargetSlug: slug,
			Anchor:     u.Fragment,
			Raw:        raw,
		}
	}

	return trimmed, nil
}

func joinRel(prefix, rel string) string {
	rel = strings.TrimPrefix(rel, "/")
	if prefix == "" || prefix == "." {
		return rel
	}
	return strings.TrimSuffix(prefix, "/") + "/" + rel
}

var nonSlugChars = regexp.MustCompile(`[^a-z0-9\s-]`)

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "`", "")
	s = nonSlugChars.ReplaceAllString(s, "")
	var out strings.Builder
	prevDash := false
	for _, r := range s {
		if unicode.IsSpace(r) || r == '-' {
			if !prevDash && out.Len() > 0 {
				out.WriteByte('-')
				prevDash = true
			}
			continue
		}
		out.WriteRune(r)
		prevDash = false
	}
	res := strings.Trim(out.String(), "-")
	if res == "" {
		return "section"
	}
	return res
}

func uniqueSlug(heading string, used map[string]int) string {
	base := slugify(heading)
	n := used[base]
	used[base] = n + 1
	if n == 0 {
		return base
	}
	return fmt.Sprintf("%s-%d", base, n)
}

func extractNodeText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(cur ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := cur.(type) {
		case *ast.Text:
			b.Write(node.Segment.Value(src))
			if node.SoftLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(node.Value)
		case *ast.CodeSpan:
			// Children of CodeSpan are ast.Text nodes; let walker visit them.
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// lanternNodeRenderer customizes headings, code blocks, tables, links, blockquotes,
// and special inline code spans for Lantern Studio styling.
type lanternNodeRenderer struct {
	themeMap map[string]ThemeSpec
}

func (r *lanternNodeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindHeading, r.renderHeading)
	reg.Register(ast.KindFencedCodeBlock, r.renderFencedCodeBlock)
	reg.Register(ast.KindBlockquote, r.renderBlockquote)
	reg.Register(ast.KindCodeSpan, r.renderCodeSpan)
	reg.Register(ast.KindLink, r.renderLink)
}

func (r *lanternNodeRenderer) renderHeading(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	h := node.(*ast.Heading)
	idVal, _ := h.AttributeString("id")
	id := ""
	if b, ok := idVal.([]byte); ok {
		id = string(b)
	}
	if entering {
		fmt.Fprintf(w, "<h%d", h.Level)
		if id != "" {
			fmt.Fprintf(w, ` id="%s"`, html.EscapeString(id))
		}
		w.WriteString(">")
	} else {
		if id != "" && (h.Level == 2 || h.Level == 3) {
			fmt.Fprintf(w, `<a class="heading-anchor" href="#%s" aria-label="Link to section">#</a>`, html.EscapeString(id))
		}
		fmt.Fprintf(w, "</h%d>\n", h.Level)
	}
	return ast.WalkContinue, nil
}

func (r *lanternNodeRenderer) renderLink(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	l := node.(*ast.Link)
	if entering {
		dest := string(l.Destination)
		fmt.Fprintf(w, `<a href="%s"`, html.EscapeString(dest))
		if len(l.Title) > 0 {
			fmt.Fprintf(w, ` title="%s"`, html.EscapeString(string(l.Title)))
		}
		if strings.HasPrefix(dest, "http://") || strings.HasPrefix(dest, "https://") {
			w.WriteString(` target="_blank" rel="noopener noreferrer"`)
		}
		w.WriteString(">")
	} else {
		w.WriteString("</a>")
	}
	return ast.WalkContinue, nil
}

func (r *lanternNodeRenderer) renderCodeSpan(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	cs := node.(*ast.CodeSpan)
	var textBuf bytes.Buffer
	for c := cs.FirstChild(); c != nil; c = c.NextSibling() {
		if seg, ok := c.(*ast.Text); ok {
			textBuf.Write(seg.Segment.Value(src))
		}
	}
	raw := textBuf.String()
	modeAttr, _ := cs.AttributeString("data-cell-mode")
	mode := ""
	if b, ok := modeAttr.([]byte); ok {
		mode = string(b)
	}

	switch mode {
	case "kbd":
		fmt.Fprintf(w, `<kbd class="keycap">%s</kbd>`, html.EscapeString(raw))
		return ast.WalkSkipChildren, nil
	case "theme":
		if th, ok := r.themeMap[raw]; ok {
			fmt.Fprintf(w,
				`<button type="button" class="theme-inline-chip" data-set-theme="%s" title="Preview %s theme"><span class="theme-inline-dot" style="background:%s;box-shadow:inset 0 0 0 2px %s"></span><code>%s</code></button>`,
				html.EscapeString(th.Name),
				html.EscapeString(th.Label),
				html.EscapeString(th.Primary),
				html.EscapeString(th.Background),
				html.EscapeString(raw),
			)
			return ast.WalkSkipChildren, nil
		}
	}

	fmt.Fprintf(w, "<code>%s</code>", html.EscapeString(raw))
	return ast.WalkSkipChildren, nil
}

var alertMarkerRE = regexp.MustCompile(`^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*`)

func (r *lanternNodeRenderer) renderBlockquote(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	bq := node.(*ast.Blockquote)
	if entering {
		kind := "note"
		label := "Note"
		if firstP, ok := bq.FirstChild().(*ast.Paragraph); ok {
			// Goldmark may split "[" into its own ast.Text node before "!TIP]".
			// Collect leading ast.Text nodes up to the first line break and check for [!KIND].
			var leading []*ast.Text
			var combined strings.Builder
			for c := firstP.FirstChild(); c != nil; c = c.NextSibling() {
				txt, ok := c.(*ast.Text)
				if !ok {
					break
				}
				leading = append(leading, txt)
				combined.Write(txt.Segment.Value(src))
				if txt.SoftLineBreak() || txt.HardLineBreak() {
					break
				}
			}
			line := combined.String()
			if m := alertMarkerRE.FindStringSubmatchIndex(line); m != nil {
				tag := strings.ToUpper(line[m[2]:m[3]])
				kind = strings.ToLower(tag)
				label = strings.ToUpper(kind[:1]) + kind[1:]

				// Trim the matched marker bytes across the leading text nodes.
				remaining := m[1]
				for _, txt := range leading {
					segLen := txt.Segment.Len()
					if remaining >= segLen {
						remaining -= segLen
						firstP.RemoveChild(firstP, txt)
					} else {
						txt.Segment = text.NewSegment(txt.Segment.Start+remaining, txt.Segment.Stop)
						remaining = 0
						break
					}
				}
			}
		}
		fmt.Fprintf(w, `<aside class="thread-callout thread-callout--%s"><div class="thread-callout-hdr"><span class="thread-callout-title">%s</span><span class="thread-callout-tag">aside</span></div><div class="thread-callout-body">`,
			html.EscapeString(kind),
			html.EscapeString(label),
		)
	} else {
		w.WriteString("</div></aside>\n")
	}
	return ast.WalkContinue, nil
}

func (r *lanternNodeRenderer) renderFencedCodeBlock(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	cb := node.(*ast.FencedCodeBlock)
	lang := strings.TrimSpace(string(cb.Language(src)))
	var codeBuf bytes.Buffer
	for i := 0; i < cb.Lines().Len(); i++ {
		seg := cb.Lines().At(i)
		codeBuf.Write(seg.Value(src))
	}
	code := strings.TrimRight(codeBuf.String(), "\n")
	displayLang := lang
	if displayLang == "" {
		displayLang = "text"
	}

	highlighted := highlightCode(lang, code)

	w.WriteString(`<div class="code-panel">`)
	fmt.Fprintf(w, `<div class="code-panel-hdr"><span class="code-lang">%s</span><button type="button" class="code-copy-btn" data-copy-code>Copy</button></div>`, html.EscapeString(displayLang))
	fmt.Fprintf(w, `<pre class="code-pre"><code class="language-%s">%s</code></pre>`, html.EscapeString(displayLang), highlighted)
	w.WriteString("</div>\n")
	return ast.WalkSkipChildren, nil
}

// highlightCode tokenizes code with Chroma and emits semantic .tok-* CSS spans
// mapped directly to the active Aside theme's CSS variables.
func highlightCode(lang, code string) string {
	if lang == "" || lang == "text" || lang == "plaintext" {
		return html.EscapeString(code)
	}
	lexer := lexers.Get(lang)
	if lexer == nil {
		return html.EscapeString(code)
	}
	lexer = chroma.Coalesce(lexer)
	it, err := lexer.Tokenise(nil, code)
	if err != nil {
		return html.EscapeString(code)
	}
	var out strings.Builder
	for tok := it(); tok != chroma.EOF; tok = it() {
		escaped := html.EscapeString(tok.Value)
		cls := tokenClass(tok.Type)
		if cls == "" {
			out.WriteString(escaped)
		} else {
			fmt.Fprintf(&out, `<span class="%s">%s</span>`, cls, escaped)
		}
	}
	return out.String()
}

func tokenClass(tt chroma.TokenType) string {
	switch {
	case tt == chroma.KeywordType || tt == chroma.NameClass || tt == chroma.NameNamespace:
		return "tok-type"
	case tt.InCategory(chroma.Keyword):
		return "tok-kw"
	case tt == chroma.NameFunction || tt == chroma.NameFunctionMagic || tt == chroma.NameBuiltin || tt == chroma.NameBuiltinPseudo:
		return "tok-fn"
	case tt == chroma.NameTag || tt == chroma.NameProperty:
		return "tok-tag"
	case tt == chroma.NameAttribute || tt == chroma.NameDecorator || tt == chroma.NameVariable || tt == chroma.NameVariableGlobal:
		return "tok-attr"
	case tt.InCategory(chroma.LiteralString):
		return "tok-str"
	case tt.InCategory(chroma.LiteralNumber):
		return "tok-num"
	case tt.InCategory(chroma.Comment):
		return "tok-cmt"
	case tt == chroma.GenericInserted:
		return "tok-add"
	case tt == chroma.GenericDeleted:
		return "tok-del"
	case tt.InCategory(chroma.Operator):
		return "tok-op"
	default:
		return ""
	}
}
