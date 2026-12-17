package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/chroma/v2"
	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestSyntaxCacheContentAndMode(tt *testing.T) {
	a := &Aside{workspace: &workspace{review: &Review{}, texts: map[string]textResult{}}}
	read := func(snapshot, path string, lines []string) *fileSyntax {
		a.review.Current = snapshot
		a.texts[snapshot+"\x00"+path+"\x00new"] = textResult{lines: lines, exists: true}
		return a.fileSyntax(&DiffFile{DisplayPath: path, OldPath: path, NewPath: path})
	}
	src := []string{"const x = <Tag value={42} />"}
	s := read("first", "before.ts", src)
	require.NotEmpty(tt, s.new)
	require.Same(tt, &s.old[0], &s.new[0])
	size := a.syntaxCacheBytes
	again := read("next", "after.ts", src)
	require.Same(tt, &s.new[0], &again.new[0])
	require.Equal(tt, size, a.syntaxCacheBytes)
	require.Nil(tt, read("bad", "huge.ts", []string{strings.Repeat("x", maxFullLexLineBytes+1)}).new)
	require.Equal(tt, size, a.syntaxCacheBytes)
	jsx := read("next", "after.tsx", src)
	require.NotEqual(tt, s.hunkMode, jsx.hunkMode)
	require.Len(tt, a.syntaxCache, 2)
	read("last", "after.ts", []string{"const x = 2"})
	require.Len(tt, a.syntaxCache, 3)
}

func backgroundFixture(tt *testing.T, mode DiffLayoutMode) *Aside {
	tt.Helper()
	var diff strings.Builder
	diff.WriteString("diff --git a/source.go b/source.go\nnew file mode 100644\n--- /dev/null\n+++ b/source.go\n@@ -0,0 +1,360 @@\n")
	for i := 1; i <= 360; i++ {
		fmt.Fprintf(&diff, "+var item%d = read(%d) // 👩‍💻 café\n", i, i)
	}
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/fixture", "syntax", "worktree", ReviewSnapshot{Diff: diff.String(), Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	initial := DefaultAsideInitialState()
	initial.LayoutMode = mode
	a := newAside(store, store.preparePane(r), initial, true)
	a.selectFile("source.go")
	require.NotNil(tt, a.pendingSyntax)
	return a
}

type pausedLexer struct {
	chroma.Lexer
	resume <-chan struct{}
}

func (l pausedLexer) Tokenise(opts *chroma.TokeniseOptions, text string) (chroma.Iterator, error) {
	<-l.resume
	return l.Lexer.Tokenise(opts, text)
}

func TestBackgroundSyntaxPreservesSections(tt *testing.T) {
	for _, mode := range []DiffLayoutMode{DiffLayoutUnified, DiffLayoutSideBySide} {
		tt.Run(fmt.Sprint(mode), func(tt *testing.T) {
			a := backgroundFixture(tt, mode)
			require.Equal(tt, TokenRoleSyntaxPlain, roleOf(tt, a.fileUnified.Lines[1].Segments, "var"))
			resume := make(chan struct{})
			syntax := &a.pendingSyntax.request.syntax
			syntax.lexer = pausedLexer{syntax.lexer, resume}
			p := t.NewPilot(tt, a, 160, 40)
			a.editing.Set(true)
			a.compose = composeNew
			a.pending = ReviewAnchor{Path: a.active, Snapshot: a.review.Current, Side: "new", Start: 100, End: 100}
			a.editor.SetText("Keep this draft")
			a.resectionActive(true)
			require.Len(tt, a.sections, 3)
			require.True(tt, a.sections[1].Composer)
			code := a.sections[2].Code
			code.SelectLines(2, 3)
			selected := code.SelectedText()
			require.NotEmpty(tt, selected)
			a.bump()
			p.Advance(0)
			p.Scroll(90, 10, 4)
			offset := a.scroll.Offset.Peek()
			close(resume)
			require.Positive(tt, offset)
			p.WaitUntil(func() bool { return a.pendingSyntax == nil }, 10*time.Second)
			require.Equal(tt, TokenRoleSyntaxKeyword, roleOf(tt, a.fileUnified.Lines[1].Segments, "var"))
			require.Same(tt, code, a.sections[2].Code)
			require.Equal(tt, selected, code.SelectedText())
			require.Equal(tt, "Keep this draft", a.editor.GetText())
			require.True(tt, a.editing.Peek())
			require.Equal(tt, offset, a.scroll.Offset.Peek())
			if mode == DiffLayoutUnified {
				require.Equal(tt, TokenRoleSyntaxKeyword, roleOf(tt, code.Rendered.Peek().Lines[2].Segments, "var"))
			} else {
				require.Equal(tt, TokenRoleSyntaxKeyword, roleOf(tt, code.SideBySide.Peek().Rows[2].Right.Segments, "var"))
			}
		})
	}
}

func TestBackgroundSyntaxIgnoresSupersededView(tt *testing.T) {
	a := backgroundFixture(tt, DiffLayoutUnified)
	resume := make(chan struct{})
	syntax := &a.pendingSyntax.request.syntax
	syntax.lexer = pausedLexer{syntax.lexer, resume}
	p := t.NewPilot(tt, a, 160, 40)
	require.True(tt, a.syntaxRunning)

	// Switch to a tiny hunk deep inside a large multiline comment while
	// the first file is still tokenising.
	const path = "other.go"
	before := "/*\n" + strings.Repeat("var example = 1\n", 600) + "*/"
	after := replaceLine(before, 300, "var example = 2")
	hunk := hunkOf(before, 299, 301, 300, "var example = 2")
	hunk.OldCount, hunk.NewCount = 3, 3
	a.files[path] = &DiffFile{DisplayPath: path, OldPath: path, NewPath: path, Hunks: []DiffHunk{hunk}}
	key := a.review.Current + "\x00" + path + "\x00"
	a.texts[key+"old"] = textResult{lines: splitLines(before), exists: true}
	a.texts[key+"new"] = textResult{lines: splitLines(after), exists: true}
	a.selectFile(path)
	close(resume)
	require.NotNil(tt, a.pendingSyntax)
	p.WaitUntil(func() bool { return a.pendingSyntax == nil && !a.syntaxRunning }, 10*time.Second)
	require.Equal(tt, path, a.fileUnified.Title)
	line := renderedByNewLine(a)[300]
	require.Equal(tt, TokenRoleSyntaxComment, roleOf(tt, line, "var"))
	a.renderActive(true)
	require.Nil(tt, a.pendingSyntax, "full-text cache hit should render immediately")
	require.Equal(tt, line, renderedByNewLine(a)[300])
}
