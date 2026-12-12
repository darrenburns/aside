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

// Lexing runs on the UI goroutine at about 2 MB/s, so it is bounded. A file
// side over these limits (large, or with very long lines, as minified and
// generated files have) is highlighted hunk by hunk as before; a hunk side
// over its own limits is shown as plain text.
const (
	maxFullLexBytes     = 256 << 10
	maxFullLexLineBytes = 4 << 10
	maxHunkLexBytes     = 512 << 10
	maxHunkLexLineBytes = 16 << 10

	// The cache is dropped when it holds this much source text.
	maxSyntaxCacheBytes = 16 << 20
)

// fileSyntax is the highlighting for one file being rendered.
type fileSyntax struct {
	lexer chroma.Lexer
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

type syntaxCacheEntry struct {
	lines [][]RenderedSegment
}

// sideSyntax highlights (and caches) one side of a file in a snapshot.
// Snapshots are immutable, so an entry never goes stale; the lexer is part of
// the key because the same path can be read as C or C++ depending on the
// files around it.
func (a *Aside) sideSyntax(lexer chroma.Lexer, snapshotID, filePath, side string, lines []string) [][]RenderedSegment {
	key := snapshotID + "\x00" + filePath + "\x00" + side + "\x00" + lexerName(lexer)
	if cached, ok := a.syntaxCache[key]; ok {
		return cached.lines
	}
	lexed := lexFullText(lexer, lines)
	size := 0
	for _, line := range lines {
		size += len(line) + 1
	}
	if a.syntaxCache == nil || a.syntaxCacheBytes+size > maxSyntaxCacheBytes {
		a.syntaxCache, a.syntaxCacheBytes = map[string]syntaxCacheEntry{}, 0
	}
	a.syntaxCache[key] = syntaxCacheEntry{lines: lexed}
	a.syntaxCacheBytes += size
	return lexed
}

// fileSyntax returns the highlighting for the active document, following the
// same choice of sides as displayTexts.
func (a *Aside) fileSyntax(file *DiffFile) *fileSyntax {
	if file == nil {
		return nil
	}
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
	syntax := &fileSyntax{lexer: lexerForPath(name, hints)}
	if syntax.lexer == nil {
		return syntax
	}
	if newText.err == nil && len(newText.lines) > 0 {
		syntax.new = a.sideSyntax(syntax.lexer, current, file.DisplayPath, "new", newText.lines)
	}
	if oldText.err == nil && len(oldText.lines) > 0 {
		syntax.old = a.sideSyntax(syntax.lexer, oldSnapshot, file.DisplayPath, oldSide, oldText.lines)
	}
	return syntax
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
