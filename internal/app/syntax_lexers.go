package app

import (
	"path"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// Chroma matches lexers by filename alone, and several common names resolve
// to the wrong language or to none. The tables below are consulted first.

// lexerByFilename maps exact base names to chroma lexer names.
var lexerByFilename = map[string]string{
	"go.mod":          goModLexerName,
	"go.work":         goModLexerName,
	"go.sum":          goSumLexerName,
	"go.work.sum":     goSumLexerName,
	"Cargo.lock":      "TOML",
	"poetry.lock":     "TOML",
	"uv.lock":         "TOML",
	"Pipfile.lock":    "JSON",
	".envrc":          "Bash",
	"Jenkinsfile":     "Groovy",
	"Brewfile":        "Ruby",
	"Podfile":         "Ruby",
	"Procfile":        procfileLexerName,
	"dockerfile":      "Docker",
	".gitignore":      ignoreLexerName,
	".dockerignore":   ignoreLexerName,
	".npmignore":      ignoreLexerName,
	".prettierignore": ignoreLexerName,
	".eslintignore":   ignoreLexerName,
	".helmignore":     ignoreLexerName,
	".gitattributes":  gitAttributesLexerName,
	"CODEOWNERS":      gitAttributesLexerName,
}

// lexerBySuffix maps name endings to chroma lexer names, compared without
// regard to case. Longer endings come first.
var lexerBySuffix = []struct{ suffix, lexer string }{
	{".html.tmpl", "Go HTML Template"},
	{".html.erb", "HTML"},
	{".go.tmpl", "Go Text Template"},
	{".gotmpl", "Go Text Template"},
	{".tmpl", "Go Text Template"},
	{".dockerfile", "Docker"},
	{".tfvars", "Terraform"},
	{".jinja2", "Django/Jinja"},
	{".jinja", "Django/Jinja"},
	{".j2", "Django/Jinja"},
	{".json5", "JavaScript"},
	{".glsl", "GLSL"},
	{".less", "SCSS"},
	{".fsx", "FSharp"},
	{".fs", "FSharp"},
	{".sql", "SQL"},
	{".mdx", "markdown"},
	{".gql", "GraphQL"},
}

// lexerByInterpreter maps the program named on a #! line to a lexer.
var lexerByInterpreter = map[string]string{
	"sh": "Bash", "bash": "Bash", "zsh": "Bash", "dash": "Bash", "ksh": "Bash", "ash": "Bash",
	"fish":   "Fish",
	"python": "Python", "python2": "Python", "python3": "Python", "pypy": "Python", "pypy3": "Python", "uv": "Python",
	"node": "JavaScript", "nodejs": "JavaScript", "bun": "JavaScript",
	"deno": "TypeScript", "ts-node": "TypeScript", "tsx": "TypeScript",
	"ruby": "Ruby", "perl": "Perl", "php": "PHP", "lua": "Lua",
	"awk": "Awk", "gawk": "Awk", "make": "Makefile", "tclsh": "Tcl",
	"Rscript": "R", "pwsh": "PowerShell", "groovy": "Groovy",
}

// lexerHints is what is known about a file beyond its name.
type lexerHints struct {
	// text is the start of the file, when available.
	text string
	// cppSources reports that the same change contains C++ sources, so a
	// bare .h header is more likely C++ than C.
	cppSources bool
	matches    lexerMatchCache
}

// Chroma tries every registered filename glob, including backup suffixes,
// on each Match. Only the raw basename match is stable across snapshots:
// shebangs and language overrides must still use the current file's hints.
type lexerMatchCache map[string]chroma.Lexer

func (cache lexerMatchCache) match(base string) chroma.Lexer {
	if lexer, ok := cache[base]; ok {
		return lexer
	}
	lexer := lexers.Match(base)
	if cache != nil && len(base) <= 255 {
		if len(cache) >= 512 {
			clear(cache)
		}
		// The name may be a substring of an entire diff.
		cache[strings.Clone(base)] = lexer
	}
	return lexer
}

// lexerHintTextBytes is how much of a file content detection looks at.
const lexerHintTextBytes = 8 << 10

func chooseLexer(file *DiffFile) chroma.Lexer {
	name := file.NewPath
	if name == "" {
		name = file.OldPath
	}
	return lexerForPath(name, lexerHints{})
}

// lexerForPath picks the lexer for a file, or nil for plain text.
func lexerForPath(name string, hints lexerHints) chroma.Lexer {
	if name == "" {
		return nil
	}
	base := path.Base(name)
	lower := strings.ToLower(base)
	var lexer chroma.Lexer
	if found, ok := lexerByFilename[base]; ok {
		lexer = lexers.Get(found)
	} else if strings.HasPrefix(base, "Jenkinsfile.") {
		lexer = lexers.Get("Groovy")
	}
	if lexer == nil {
		for _, entry := range lexerBySuffix {
			if strings.HasSuffix(lower, entry.suffix) {
				lexer = lexers.Get(entry.lexer)
				break
			}
		}
	}
	if lexer == nil {
		switch {
		case strings.HasSuffix(base, ".h"):
			if hints.cppSources || looksLikeCPP(hints.text) {
				lexer = lexers.Get("C++")
			} else {
				lexer = lexers.Get("C")
			}
		case strings.HasSuffix(lower, ".v"):
			// Coq, Verilog and V share the extension; chroma's own choice
			// stands when the content does not settle it.
			if found := dotVLexerName(hints.text); found != "" {
				lexer = lexers.Get(found)
			}
		}
	}
	if lexer == nil {
		lexer = hints.matches.match(base)
	}
	if lexer == nil || lexer.Config().Name == "plaintext" {
		if found := lexerForShebang(hints.text); found != nil {
			lexer = found
		}
	}
	if lexer == nil {
		return nil
	}
	return prepareLexer(lexer, jsxForPath(lower))
}

func jsxForPath(lower string) bool {
	return !strings.HasSuffix(lower, ".ts") && !strings.HasSuffix(lower, ".mts") && !strings.HasSuffix(lower, ".cts")
}

// A prepared TypeScript lexer can use different token refinements for
// identical source in .ts and .tsx files.
func lexerMode(lexer chroma.Lexer, name string) string {
	mode := lexerName(lexer)
	switch mode {
	case "TypeScript", "JavaScript", "react":
		if jsxForPath(strings.ToLower(name)) {
			mode += "+jsx"
		}
	}
	return mode
}

// lexerForLanguage picks the lexer for a language name, as written on a
// Markdown code fence.
func lexerForLanguage(language string) chroma.Lexer {
	language = strings.TrimSpace(language)
	if language == "" {
		return nil
	}
	lexer := lexers.Get(language)
	if lexer == nil {
		return nil
	}
	switch strings.ToLower(language) {
	case "ts", "typescript", "mts", "cts":
		return prepareLexer(lexer, false)
	}
	return prepareLexer(lexer, true)
}

// prepareLexer wraps a registered lexer for use by the renderer.
func prepareLexer(lexer chroma.Lexer, jsx bool) chroma.Lexer {
	switch lexer.Config().Name {
	case "TypeScript", "JavaScript", "react":
		lexer = scriptLexer{Lexer: lexer, jsx: jsx}
	}
	return chroma.Coalesce(boundedLexer{lexer})
}

// boundedLexer ends a token stream that stops making progress. Some of
// chroma's lexers (Jungle, JSONata) can emit empty tokens forever, and
// Coalesce skips those in its own loop, which would hang the app. Lines left
// without tokens are drawn as plain text.
type boundedLexer struct{ chroma.Lexer }

func (l boundedLexer) Tokenise(options *chroma.TokeniseOptions, text string) (chroma.Iterator, error) {
	iterator, err := l.Lexer.Tokenise(options, text)
	if err != nil {
		return nil, err
	}
	const maxEmptyTokens = 1000
	empty := 0
	return func() chroma.Token {
		if empty > maxEmptyTokens {
			return chroma.EOF
		}
		token := iterator()
		if token.Value == "" {
			empty++
		} else {
			empty = 0
		}
		return token
	}, nil
}

// lexerName returns the language name before any script refinements.
func lexerName(lexer chroma.Lexer) string {
	if lexer == nil || lexer.Config() == nil {
		return ""
	}
	return lexer.Config().Name
}

// lexerForShebang reads an interpreter line such as "#!/usr/bin/env python3".
func lexerForShebang(text string) chroma.Lexer {
	if !strings.HasPrefix(text, "#!") {
		return nil
	}
	line, _, _ := strings.Cut(text[2:], "\n")
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return nil
	}
	program := path.Base(fields[0])
	if program == "env" {
		program = ""
		for _, field := range fields[1:] {
			// Skip env's own flags and VAR=value assignments.
			if strings.HasPrefix(field, "-") || strings.Contains(field, "=") {
				continue
			}
			program = path.Base(field)
			break
		}
	}
	if program == "" {
		return nil
	}
	found, ok := lexerByInterpreter[program]
	if !ok {
		// Versioned names: python3.12, ruby3.3, lua5.4.
		trimmed := strings.TrimRight(program, "0123456789.")
		found, ok = lexerByInterpreter[trimmed]
	}
	if !ok {
		return nil
	}
	return lexers.Get(found)
}

func looksLikeCPP(text string) bool {
	for _, marker := range []string{"namespace ", "template <", "template<", "class ", "std::", "public:", "private:", "protected:", "constexpr ", "nullptr", "#include <string>", "#include <vector>", "#include <memory>"} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func dotVLexerName(text string) string {
	if text == "" {
		return ""
	}
	contains := func(markers ...string) bool {
		for _, marker := range markers {
			if strings.Contains(text, marker) {
				return true
			}
		}
		return false
	}
	switch {
	case contains("endmodule", "`timescale", "always @", "always_ff", "always_comb", "`define", "`include"):
		return "verilog"
	case contains("Require Import", "Require Export", "Theorem ", "Lemma ", "Proof.", "Qed.", "Inductive ", "Fixpoint ", "Definition "):
		return "Coq"
	case contains("\nfn ", "module main", "\nimport ", "\npub fn ", "println(") || strings.HasPrefix(text, "fn ") || strings.HasPrefix(text, "import "):
		return "V"
	}
	return ""
}

const (
	goModLexerName         = "Go Module"
	goSumLexerName         = "Go Checksums"
	ignoreLexerName        = "Ignore List"
	gitAttributesLexerName = "Git Attributes"
	procfileLexerName      = "Procfile"
)

// Small lexers for files chroma has none for. Registering them also makes
// them available to code fences by alias.
func init() {
	lexers.Register(chroma.MustNewLexer(
		&chroma.Config{Name: goModLexerName, Aliases: []string{"gomod", "go-mod", "gowork"}},
		func() chroma.Rules {
			return chroma.Rules{"root": {
				{Pattern: `//[^\n]*`, Type: chroma.CommentSingle},
				{Pattern: `^(\s*)(module|go|toolchain|require|replace|exclude|retract|use|godebug|tool|ignore)\b`, Type: chroma.ByGroups(chroma.Text, chroma.Keyword)},
				{Pattern: `=>`, Type: chroma.Operator},
				{Pattern: `[()\[\],]`, Type: chroma.Punctuation},
				{Pattern: `"[^"\n]*"|` + "`[^`]*`", Type: chroma.LiteralString},
				{Pattern: `v\d+\.\d+\.\d+[-+.\w]*`, Type: chroma.LiteralNumber},
				{Pattern: `\d+(\.\d+)*[-+.\w]*`, Type: chroma.LiteralNumber},
				{Pattern: `\s+`, Type: chroma.Text},
				{Pattern: `[^\s()\[\],"=]+|=`, Type: chroma.NameNamespace},
			}}
		},
	))
	lexers.Register(chroma.MustNewLexer(
		&chroma.Config{Name: goSumLexerName, Aliases: []string{"gosum", "go-sum"}},
		func() chroma.Rules {
			return chroma.Rules{"root": {
				{Pattern: `^(\S+)([ \t]+)(v[^\s/]+)(/go\.mod)?([ \t]+)(\S+)`, Type: chroma.ByGroups(chroma.NameNamespace, chroma.Text, chroma.LiteralNumber, chroma.NameAttribute, chroma.Text, chroma.Comment)},
				{Pattern: `[^\n]+`, Type: chroma.Text},
				{Pattern: `\n`, Type: chroma.Text},
			}}
		},
	))
	// Glob syntax shared by ignore files and the pattern column of
	// .gitattributes and CODEOWNERS.
	glob := []chroma.Rule{
		{Pattern: `\\.`, Type: chroma.LiteralStringEscape},
		{Pattern: `\*\*|\*|\?`, Type: chroma.LiteralStringRegex},
		{Pattern: `\[[^\]\s]*\]`, Type: chroma.LiteralStringRegex},
		{Pattern: `/`, Type: chroma.Punctuation},
	}
	lexers.Register(chroma.MustNewLexer(
		&chroma.Config{Name: ignoreLexerName, Aliases: []string{"gitignore", "ignore", "dockerignore"}},
		func() chroma.Rules {
			root := []chroma.Rule{
				{Pattern: `^[ \t]*#[^\n]*`, Type: chroma.CommentSingle},
				{Pattern: `^!`, Type: chroma.Keyword},
			}
			root = append(root, glob...)
			root = append(root,
				chroma.Rule{Pattern: `[^\\*?\[/\n]+`, Type: chroma.Text},
				chroma.Rule{Pattern: `\[|\n`, Type: chroma.Text},
			)
			return chroma.Rules{"root": root}
		},
	))
	lexers.Register(chroma.MustNewLexer(
		&chroma.Config{Name: gitAttributesLexerName, Aliases: []string{"gitattributes", "codeowners"}},
		func() chroma.Rules {
			pattern := append([]chroma.Rule{}, glob...)
			pattern = append(pattern,
				chroma.Rule{Pattern: `[ \t]+`, Type: chroma.Text, Mutator: chroma.Push("values")},
				chroma.Rule{Pattern: `\n`, Type: chroma.Text, Mutator: chroma.Pop(1)},
				chroma.Rule{Pattern: `[^\\*?\[/\s]+|\[`, Type: chroma.Text},
			)
			return chroma.Rules{
				"root": {
					{Pattern: `^[ \t]*#[^\n]*`, Type: chroma.CommentSingle},
					{Pattern: `\s+`, Type: chroma.Text},
					{Pattern: `(?=\S)`, Type: chroma.Text, Mutator: chroma.Push("pattern")},
				},
				"pattern": pattern,
				"values": {
					{Pattern: `\n`, Type: chroma.Text, Mutator: chroma.Pop(2)},
					{Pattern: `[ \t]+`, Type: chroma.Text},
					{Pattern: `#[^\n]*`, Type: chroma.CommentSingle},
					{Pattern: `@[^\s#]+`, Type: chroma.NameDecorator},
					{Pattern: `[^\s@=#]+@[^\s#]+`, Type: chroma.LiteralString},
					{Pattern: `([-!]?)([^\s=#]+)(=)([^\s#]*)`, Type: chroma.ByGroups(chroma.Operator, chroma.NameAttribute, chroma.Operator, chroma.LiteralString)},
					{Pattern: `([-!]?)([^\s=#]+)`, Type: chroma.ByGroups(chroma.Operator, chroma.NameAttribute)},
					{Pattern: `\S`, Type: chroma.Text},
				},
			}
		},
	))
	lexers.Register(chroma.MustNewLexer(
		&chroma.Config{Name: procfileLexerName, Aliases: []string{"procfile"}},
		func() chroma.Rules {
			return chroma.Rules{"root": {
				{Pattern: `^[ \t]*#[^\n]*`, Type: chroma.CommentSingle},
				{Pattern: `^([A-Za-z0-9_-]+)(:)([^\n]*)`, Type: chroma.ByGroups(chroma.NameTag, chroma.Punctuation, chroma.Using("Bash"))},
				{Pattern: `[^\n]+`, Type: chroma.Text},
				{Pattern: `\n`, Type: chroma.Text},
			}}
		},
	))
}

// scriptLexer refines chroma's TypeScript, JavaScript and JSX lexers, which
// report nearly every identifier as NameOther, leaving code one flat colour.
type scriptLexer struct {
	chroma.Lexer
	// jsx is false for files that cannot contain JSX (.ts), where anything
	// the lexer reports as a tag is really a type argument.
	jsx bool
}

func (l scriptLexer) Tokenise(options *chroma.TokeniseOptions, text string) (chroma.Iterator, error) {
	iterator, err := l.Lexer.Tokenise(options, text)
	if err != nil {
		return nil, err
	}
	return chroma.Literator(refineScriptTokens(iterator.Tokens(), l.jsx)...), nil
}

// scriptTypeKeywords are followed by the name of a type.
var scriptTypeKeywords = map[string]bool{
	"class": true, "interface": true, "type": true, "enum": true,
	"new": true, "extends": true, "implements": true,
}

// refineScriptTokens names functions and types from their immediate context.
// It only ever changes identifier tokens: keywords, strings, comments and
// template text are separate token types and are left alone.
//
//   - an identifier directly followed by "(" is a function, so in foo.bar(x)
//     only bar is;
//   - an identifier after class, interface, type, enum, new, extends or
//     implements is a type (the last name of a dotted one);
//   - where JSX cannot occur, a "tag" is a type argument. Where it can, tags
//     stay tags, except one written straight after a name, as in useState<T>(),
//     which is also a call.
func refineScriptTokens(tokens []chroma.Token, jsx bool) []chroma.Token {
	out := make([]chroma.Token, 0, len(tokens)+8)
	for _, token := range tokens {
		if token.Value == "" {
			continue
		}
		// The TypeScript lexer reports "name() {" as one identifier.
		if name, ok := strings.CutSuffix(token.Value, "() {"); ok && token.Type == chroma.NameOther && name != "" {
			if dot := strings.LastIndexByte(name, '.'); dot >= 0 && dot < len(name)-1 {
				out = append(out, chroma.Token{Type: chroma.NameOther, Value: name[:dot]}, chroma.Token{Type: chroma.Punctuation, Value: "."})
				name = name[dot+1:]
			}
			out = append(out,
				chroma.Token{Type: chroma.NameOther, Value: name},
				chroma.Token{Type: chroma.Punctuation, Value: "()"},
				chroma.Token{Type: chroma.Text, Value: " "},
				chroma.Token{Type: chroma.Punctuation, Value: "{"},
			)
			continue
		}
		out = append(out, token)
	}

	isSpace := func(i int) bool {
		return out[i].Type.InCategory(chroma.Text) && strings.TrimSpace(out[i].Value) == ""
	}
	// previous and next skip whitespace, returning -1 at either end.
	previous := func(i int) int {
		for i--; i >= 0 && isSpace(i); i-- {
		}
		return i
	}
	next := func(i int) int {
		for i++; i < len(out) && isSpace(i); i++ {
		}
		if i >= len(out) {
			return -1
		}
		return i
	}
	isName := func(i int) bool {
		return i >= 0 && i < len(out) && out[i].Type == chroma.NameOther && isScriptIdentifier(out[i].Value)
	}
	isDot := func(i int) bool {
		return i >= 0 && i < len(out) && out[i].Type == chroma.Punctuation && out[i].Value == "."
	}

	typed := make(map[int]bool)
	for i := range out {
		token := out[i]
		if !token.Type.InCategory(chroma.Keyword) || !scriptTypeKeywords[token.Value] {
			continue
		}
		// "type" is also an ordinary property name: x.type, { type: T }.
		if p := previous(i); token.Value == "type" && isDot(p) {
			continue
		}
		for name := next(i); isName(name); {
			// Walk a dotted name to its last part: extends React.Component.
			for isDot(name+1) && isName(name+2) {
				name += 2
			}
			typed[name] = true
			out[name].Type = chroma.NameClass
			// extends A, B and implements A, B list several types.
			comma := next(name)
			if token.Value != "extends" && token.Value != "implements" || comma < 0 ||
				out[comma].Type != chroma.Punctuation || out[comma].Value != "," {
				break
			}
			name = next(comma)
		}
	}

	for i := range out {
		switch out[i].Type {
		case chroma.NameOther:
			if typed[i] || !isScriptIdentifier(out[i].Value) || i+1 >= len(out) {
				continue
			}
			if following := out[i+1]; following.Type == chroma.Punctuation && strings.HasPrefix(following.Value, "(") {
				out[i].Type = chroma.NameFunction
			}
		case chroma.NameTag:
			// "<" straight after a name opens type arguments, not an element.
			afterName := i >= 2 && out[i-1].Type == chroma.Punctuation && out[i-1].Value == "<" &&
				(out[i-2].Type == chroma.NameOther || out[i-2].Type == chroma.NameFunction || out[i-2].Type == chroma.NameClass)
			if jsx && !afterName {
				continue
			}
			out[i].Type = chroma.NameClass
			// A call with one type argument: useState<number>(0).
			if afterName && out[i-2].Type == chroma.NameOther && isScriptIdentifier(out[i-2].Value) && !typed[i-2] && i+2 < len(out) &&
				out[i+1].Type == chroma.Punctuation && out[i+1].Value == ">" &&
				out[i+2].Type == chroma.Punctuation && strings.HasPrefix(out[i+2].Value, "(") {
				out[i-2].Type = chroma.NameFunction
			}
		case chroma.NameAttribute:
			if !jsx {
				out[i].Type = chroma.NameClass
			}
		}
	}
	return out
}

func isScriptIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c == '_' || c == '$' || c >= 0x80:
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}
