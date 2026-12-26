package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	uv "github.com/darrenburns/ultraviolet"
	"github.com/stretchr/testify/require"
)

type auditFiles map[string]string

func auditGit(tt *testing.T, dir string, args ...string) {
	tt.Helper()
	c := exec.Command("git", append([]string{"-c", "user.name=a", "-c", "user.email=a@b", "-c", "commit.gpgsign=false"}, args...)...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	require.NoError(tt, err, string(out))
}

// auditApp commits before, applies after ("<rm>" deletes), and opens the result.
func auditApp(tt *testing.T, before, after auditFiles, mid func(dir string)) *Aside {
	tt.Helper()
	dir := tt.TempDir()
	write := func(files auditFiles) {
		for name, body := range files {
			if body == "<rm>" {
				require.NoError(tt, os.RemoveAll(filepath.Join(dir, name)))
			}
		}
		for name, body := range files {
			if body != "<rm>" {
				require.NoError(tt, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755))
				require.NoError(tt, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644))
			}
		}
	}
	auditGit(tt, dir, "init", "-q")
	write(before)
	auditGit(tt, dir, "add", "-A")
	auditGit(tt, dir, "commit", "-qm", "x", "--allow-empty")
	write(after)
	if mid != nil {
		mid(dir)
	}
	snap, err := captureWorkingTree(dir)
	require.NoError(tt, err)
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open(dir, "T", "worktree", snap)
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	if len(a.paths) > 0 {
		a.selectFile(a.paths[0])
	}
	return a
}
func auditScreen(a *Aside, w, h int) string { b, _ := renderTwice(a, w, h); return bufferText(b) }

func TestAuditHangingLexer(tt *testing.T) {
	for name, body := range map[string]string{
		"monkey.jungle": "project.manifest = manifest.xml\n# a comment\n",
		"q.jsonata":     "a | b\n",
	} {
		tt.Run(name, func(tt *testing.T) {
			done := make(chan struct{})
			go func() {
				defer close(done)
				auditScreen(auditApp(tt, auditFiles{}, auditFiles{name: body}, nil), 100, 14)
			}()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				tt.Fatal("the app never finishes drawing this file")
			}
		})
	}
}
func TestAuditUnterminatedEscape(tt *testing.T) {
	a := auditApp(tt, auditFiles{"a.txt": "one\ntwo\n", "z.txt": "a\n"}, auditFiles{"a.txt": "one\nTITLE=\x1b]0;hi\ntwo\nthree\n", "z.txt": "b\n"}, nil)
	require.Equal(tt, []string{"a.txt", "z.txt"}, a.paths)
	require.Contains(tt, auditScreen(a, 100, 14), "three")
}
func TestAuditColourEscapeLoadsContents(tt *testing.T) {
	a := auditApp(tt, auditFiles{"a.txt": "one\n"}, auditFiles{"a.txt": "one\nRED=\x1b[31m!\n"}, nil)
	for _, f := range a.review.Snapshots[a.review.Current].Contents {
		require.Empty(tt, f.Missing)
	}
}
func TestAuditControlCharacters(tt *testing.T) {
	s := auditScreen(auditApp(tt, auditFiles{"a.c": "int a;\n"}, auditFiles{"a.c": "int a;\nint b;\x07\x08\u009b31m\n"}, nil), 100, 14)
	require.False(tt, strings.ContainsAny(s, "\x07\x08\u009b"), "raw control characters reach the terminal")
}
func TestAuditTypeChangeKeepsDeletion(tt *testing.T) {
	a := auditApp(tt, auditFiles{"l": "important content\n"}, auditFiles{"l": "<rm>"}, func(d string) { require.NoError(tt, os.Symlink("target", filepath.Join(d, "l"))) })
	s := auditScreen(a, 100, 14)
	require.Contains(tt, s, "target")
	require.Contains(tt, s, "important content")
}
func TestAuditFileReplacedByDirectory(tt *testing.T) {
	a := auditApp(tt, auditFiles{"foo": "old foo\n"}, auditFiles{"foo": "<rm>", "foo/bar.txt": "new\n"}, nil)
	paths := slices.Sorted(slices.Values(a.paths))
	require.Equal(tt, []string{"foo", "foo/bar.txt"}, paths)
}
func TestAuditDirectoryReplacedByFile(tt *testing.T) {
	a := auditApp(tt, auditFiles{"foo/bar.txt": "b\n", "foo/baz.txt": "z\n"}, auditFiles{"foo": "<rm>"}, func(d string) { require.NoError(tt, os.WriteFile(filepath.Join(d, "foo"), []byte("f\n"), 0o644)) })
	paths := slices.Sorted(slices.Values(a.paths))
	require.Equal(tt, []string{"foo", "foo/bar.txt", "foo/baz.txt"}, paths)
}
func TestAuditWideCharacterWrap(tt *testing.T) {
	want := strings.Repeat("世界中文", 30)
	for _, w := range []int{100, 101} {
		a := auditApp(tt, auditFiles{"a.txt": "x\n"}, auditFiles{"a.txt": "x\na" + want + "\n"}, nil)
		a.hardWrap.Set(true)
		s := auditScreen(a, w, 20)
		got := 0
		for _, r := range s {
			if strings.ContainsRune("世界中文", r) {
				got++
			}
		}
		require.Equal(tt, 120, got, "characters drawn at width %d", w)
	}
}
func TestAuditLoneCarriageReturn(tt *testing.T) {
	a := auditApp(tt, auditFiles{"a.go": "package a\n"}, auditFiles{"a.go": "package a\nvar x = \"a\rb\"\nvar y = 2\nvar z = 3\n"}, nil)
	for _, l := range strings.Split(auditScreen(a, 100, 14), "\n") {
		if strings.Contains(l, "▊   3 ") {
			require.Contains(tt, l, "var y = 2")
		}
	}
	require.Contains(tt, auditScreen(a, 100, 14), "var z = 3")
}
func TestAuditNoFinalNewlineSplitPairs(tt *testing.T) {
	a := auditApp(tt, auditFiles{"a.txt": "x\n  foo"}, auditFiles{"a.txt": "x\n foo"}, nil)
	a.mode.Set(DiffLayoutSideBySide)
	a.renderActive(false)
	for _, l := range strings.Split(auditScreen(a, 120, 14), "\n") {
		if strings.Contains(l, "2 -") {
			require.Contains(tt, l, "2 +", "old and new last line share a row")
		}
	}
}
func TestAuditNoFinalNewlineIgnoreWhitespace(tt *testing.T) {
	a := auditApp(tt, auditFiles{"a.txt": "x\n  foo"}, auditFiles{"a.txt": "x\nfoo"}, nil)
	a.ignoreWhitespace.Set(true)
	a.rebuildFiles()
	require.Empty(tt, a.paths) // git diff -w prints nothing
}
func TestAuditSearchRevealInWrappedLine(tt *testing.T) {
	a := auditApp(tt, auditFiles{"a.txt": "x\n"}, auditFiles{"a.txt": "x\n" + strings.Repeat("abcdefghi ", 300) + "NEEDLE end\nlast\n"}, nil)
	a.hardWrap.Set(true)
	renderTwice(a, 100, 24)
	a.openDiffSearch()
	a.diffSearch.SetText("needle")
	a.updateSearchMatches(true)
	require.Contains(tt, auditScreen(a, 100, 24), "NEEDLE")
}
func TestAuditSearchCountAcrossLayouts(tt *testing.T) {
	before := "package a\n\nfunc foo() {\n\ta\n\tb\n\tc\n\td\n\te\n\tf\n}\n"
	a := auditApp(tt, auditFiles{"a.go": before}, auditFiles{"a.go": strings.Replace(before, "\tf\n", "\tfoo\n", 1)}, nil)
	var got []int
	for _, m := range []DiffLayoutMode{DiffLayoutUnified, DiffLayoutSideBySide} {
		a.mode.Set(m)
		a.renderActive(false)
		renderTwice(a, 120, 20)
		a.openDiffSearch()
		a.diffSearch.SetText("foo")
		a.updateSearchMatches(true)
		got = append(got, len(a.searchMatches))
	}
	require.Equal(tt, got[0], got[1])
}
func TestAuditCopyKeepsTabs(tt *testing.T) {
	a := auditApp(tt, auditFiles{"Makefile": "all:\n\techo a\n"}, auditFiles{"Makefile": "all:\n\techo b\n"}, nil)
	renderTwice(a, 100, 24)
	a.lineCursor = true
	a.setCursor(3, 3)
	require.Equal(tt, "\techo b", a.selectedText())
}
func auditMarkdown(body string, w, h int) string {
	buf := uv.NewBuffer(w, h)
	r := t.NewRenderer(buf, w, h, t.NewFocusManager(), t.NewAnySignal[t.Focusable](nil), t.NewAnySignal[t.Widget](nil))
	th, _ := t.GetTheme(t.CurrentThemeName())
	r.Render(markdownBody(body, th))
	return bufferText(buf)
}
func TestAuditMarkdownCodeSpanNewline(tt *testing.T) {
	require.Contains(tt, auditMarkdown("Use `foo\nbar` here", 40, 3), "Use foo bar here")
	require.Equal(tt, "Use foo bar here", markdownSummary("Use `foo\nbar` here"))
}
func TestAuditMarkdownHTMLBlockClosure(tt *testing.T) {
	require.Contains(tt, auditMarkdown("<!-- note\nmore\n--> tail text\n\nafter", 40, 7), "tail text")
	require.Contains(tt, auditMarkdown("<pre>\nfoo\n</pre>\n\nafter", 40, 7), "</pre>")
}
func TestAuditMarkdownCRLFFence(tt *testing.T) {
	require.NotContains(tt, auditMarkdown("```go\r\nx := 1\r\n```\r\n", 40, 3), "\ufffd")
}
func TestAuditMarkdownEscapedEntity(tt *testing.T) {
	require.Contains(tt, auditMarkdown("\\&lt;", 40, 1), "&lt;")
}
