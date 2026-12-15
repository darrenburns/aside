package app

import (
	"path"
	"strings"

	"github.com/alecthomas/chroma/v2"
)

// Each side of a hunk used to be highlighted alone, as if its first line began
// the file, so a hunk starting inside a docstring, template literal or raw
// string was coloured as code. Instead each side of a file is highlighted once
// from its full text and hunks look their lines up by number. That also keeps
// a line's colours fixed when hidden lines around it are expanded.

// Bound the amount of work done even on a background worker. A file
// side over these limits (large, or with very long lines, as minified and
// generated files have) is highlighted hunk by hunk as before; a hunk side
// over its own limits is shown as plain text.
const (
	maxFullLexBytes     = 256 << 10
	maxFullLexLineBytes = 4 << 10
	maxHunkLexBytes     = 512 << 10
	maxHunkLexLineBytes = 16 << 10

	// Estimated bytes including retained source text and token slices.
	maxSyntaxCacheBytes = 16 << 20
)

// fileSyntax is the highlighting for one file being rendered.
type fileSyntax struct {
	lexer     chroma.Lexer
	hunkCache *hunkSyntaxCache
	hunkMode  string
	// old and new hold segments per line of each side's full text, indexed by
	// line number minus one. A nil side is lexed hunk by hunk.
	old, new [][]RenderedSegment
}

func withinLexLimits(lines []string, maxBytes, maxLineBytes int) bool {
	total := 0
	for _, line := range lines {
		if len(line) > maxLineBytes {
			return false
		}
		total += len(line) + 1
		if total > maxBytes {
			return false
		}
	}
	return true
}

// lexFullText highlights every line of a file side, or returns nil when the
// text is over the limits or the lexer fails.
func lexFullText(lexer chroma.Lexer, lines []string) [][]RenderedSegment {
	if lexer == nil || len(lines) == 0 || !withinLexLimits(lines, maxFullLexBytes, maxFullLexLineBytes) {
		return nil
	}
	out, ok := lexTextLines(lexer, strings.Join(lines, "\n"), len(lines))
	if !ok {
		return nil
	}
	return out
}

// Cache exactly the input to lexTextLines, including the prepared lexer mode.
// Identical sides in different snapshots or files share immutable segments.
type syntaxSource struct {
	mode, text string
	lines      int
}

func fullSource(mode string, side textResult) syntaxSource {
	if side.err != nil || len(side.lines) == 0 || !withinLexLimits(side.lines, maxFullLexBytes, maxFullLexLineBytes) {
		return syntaxSource{}
	}
	text := strings.Join(side.lines, "\n")
	if len(side.lines) == 1 {
		// Join returns its input for one line, possibly part of a much larger diff.
		text = strings.Clone(text)
	}
	return syntaxSource{mode, text, len(side.lines)}
}

func syntaxSize(mode, text string, lines [][]RenderedSegment) int {
	size := 128 + len(mode) + 2*len(text) + 24*cap(lines)
	for _, row := range lines {
		size += 32 * cap(row)
	}
	return size
}

func (a *Aside) cacheSyntax(source syntaxSource, lines [][]RenderedSegment) {
	if lines == nil || a.syntaxCache[source] != nil {
		return
	}
	size := syntaxSize(source.mode, source.text, lines)
	if size > maxSyntaxCacheBytes {
		return
	}
	if a.syntaxCache == nil || size+a.syntaxCacheBytes > maxSyntaxCacheBytes {
		a.syntaxCache = make(map[syntaxSource][][]RenderedSegment)
		a.syntaxCacheBytes = 0
	}
	a.syntaxCache[source] = lines
	a.syntaxCacheBytes += size
}

type syntaxRequest struct {
	syntax   fileSyntax
	old, new syntaxSource
}

func (r *syntaxRequest) highlight() {
	if r.new.lines > 0 && r.syntax.new == nil {
		r.syntax.new, _ = lexTextLines(r.syntax.lexer, r.new.text, r.new.lines)
	}
	if r.old == r.new {
		r.syntax.old = r.syntax.new
	} else if r.old.lines > 0 && r.syntax.old == nil {
		r.syntax.old, _ = lexTextLines(r.syntax.lexer, r.old.text, r.old.lines)
	}
}

func (a *Aside) rememberSyntax(r syntaxRequest) {
	a.cacheSyntax(r.new, r.syntax.new)
	a.cacheSyntax(r.old, r.syntax.old)
}

func (a *Aside) fileSyntax(file *DiffFile) *fileSyntax {
	if file == nil {
		return nil
	}
	r := a.prepareSyntax(file)
	r.highlight()
	a.rememberSyntax(r)
	return &r.syntax
}

// prepareSyntax reads both immutable sides on the UI thread, following
// the same choice of snapshots as displayTexts.
func (a *Aside) prepareSyntax(file *DiffFile) syntaxRequest {
	current := a.review.Current
	oldSnapshot, oldSide := current, "old"
	if a.compareFrom != "" {
		oldSnapshot, oldSide = a.compareFrom, "new"
	}
	newText := a.sideText(current, file.DisplayPath, "new")
	var oldText textResult
	switch {
	case a.compareFrom != "" && file.OldPath == "":
		// Added since the earlier snapshot: there is no old side.
	case a.compareFrom == "" && len(file.Hunks) == 0 && file.OldPath == file.NewPath:
		oldSnapshot, oldSide, oldText = current, "new", newText
	default:
		oldText = a.sideText(oldSnapshot, file.DisplayPath, oldSide)
	}

	name := file.NewPath
	if name == "" {
		name = file.OldPath
	}
	hintLines := newText.lines
	if newText.err != nil || len(hintLines) == 0 {
		hintLines = oldText.lines
		if oldText.err != nil {
			hintLines = nil
		}
	}
	if a.lexerMatches == nil {
		a.lexerMatches = make(lexerMatchCache)
	}
	hints := lexerHints{
		text:       hintText(hintLines),
		cppSources: strings.HasSuffix(name, ".h") && a.hasCPPSources(),
		matches:    a.lexerMatches,
	}
	lexer := lexerForPath(name, hints)
	if lexer == nil {
		return syntaxRequest{}
	}
	mode := lexerMode(lexer, name)
	r := syntaxRequest{
		syntax: fileSyntax{lexer: lexer, hunkCache: &a.hunkSyntax, hunkMode: mode},
		old:    fullSource(mode, oldText),
		new:    fullSource(mode, newText),
	}
	r.syntax.new = a.syntaxCache[r.new]
	r.syntax.old = a.syntaxCache[r.old]
	return r
}

// hintText joins the start of a file for content detection.
func hintText(lines []string) string {
	var b strings.Builder
	for _, line := range lines {
		if b.Len()+len(line) > lexerHintTextBytes {
			break
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

// hasCPPSources reports whether the review's files include C++ sources.
func (a *Aside) hasCPPSources() bool {
	for name := range a.files {
		switch strings.ToLower(path.Ext(name)) {
		case ".cpp", ".cc", ".cxx", ".c++", ".hpp", ".hh", ".hxx", ".h++", ".tpp", ".ipp":
			return true
		}
	}
	return false
}
