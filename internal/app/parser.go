package app

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var hunkHeaderPattern = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

func parseUnifiedDiff(raw string) (*DiffDocument, error) {
	normalized := normalizeDiffInput(raw)
	if strings.TrimSpace(normalized) == "" {
		return &DiffDocument{}, nil
	}

	lines := strings.Split(normalized, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	doc := &DiffDocument{}

	deleted := map[string]*DiffFile{}
	var currentFile *DiffFile
	var currentHunk *DiffHunk
	var oldLineCursor int
	var newLineCursor int

	flushHunk := func() {
		if currentFile == nil || currentHunk == nil {
			return
		}
		currentFile.Hunks = append(currentFile.Hunks, *currentHunk)
		currentHunk = nil
	}

	flushFile := func() {
		if currentFile == nil {
			return
		}
		flushHunk()
		currentFile.DisplayPath = chooseDisplayPath(currentFile)
		if old := deleted[currentFile.DisplayPath]; old != nil && mergeReplacedFile(old, currentFile) {
			currentFile = nil
			return
		}
		if currentFile.NewPath == "" {
			deleted[currentFile.DisplayPath] = currentFile
		}
		doc.Files = append(doc.Files, currentFile)
		currentFile = nil
	}

	for _, line := range lines {
		if strings.HasPrefix(line, "diff --git ") {
			flushFile()
			oldPath, newPath := parseDiffGitPaths(line)
			currentFile = &DiffFile{
				OldPath: oldPath,
				NewPath: newPath,
				Headers: []string{line},
			}
			continue
		}

		if currentFile == nil {
			continue
		}

		if strings.HasPrefix(line, "@@ ") {
			flushHunk()
			hunk, err := parseHunkHeader(line)
			if err != nil {
				return nil, err
			}
			oldLineCursor = hunk.OldStart
			newLineCursor = hunk.NewStart
			currentHunk = &hunk
			continue
		}

		if currentHunk != nil {
			// Older captures with diff.suppressBlankEmpty omit the leading
			// space on blank context lines. A separator after the hunk must
			// not advance either source cursor.
			if line == "" && oldLineCursor-currentHunk.OldStart < currentHunk.OldCount &&
				newLineCursor-currentHunk.NewStart < currentHunk.NewCount {
				line = " "
			}
			diffLine := parseHunkLine(line, &oldLineCursor, &newLineCursor)
			switch diffLine.Kind {
			case DiffLineAdd:
				currentFile.Additions++
			case DiffLineRemove:
				currentFile.Deletions++
			}
			currentHunk.Lines = append(currentHunk.Lines, diffLine)
			continue
		}

		currentFile.Headers = append(currentFile.Headers, line)
		applyFileHeaderMetadata(currentFile, line)
	}

	flushFile()
	return doc, nil
}

// A type change (file to symlink), or a file untracked with git rm --cached,
// appears as a deletion and an addition of one path. Files are keyed by path, so show it as one change.
func mergeReplacedFile(old, new *DiffFile) bool {
	if old.NewPath != "" || new.OldPath != "" || old.OldPath != new.NewPath {
		return false
	}
	old.NewPath = new.NewPath
	old.Headers = append(old.Headers, new.Headers...)
	old.IsBinary = old.IsBinary || new.IsBinary
	old.Additions += new.Additions
	if len(old.Hunks) == 1 && len(new.Hunks) == 1 {
		a, b := &old.Hunks[0], new.Hunks[0]
		a.NewStart, a.NewCount = b.NewStart, b.NewCount
		a.Lines = append(a.Lines, b.Lines...)
		a.Header = fmt.Sprintf("@@ -%d,%d +%d,%d @@", a.OldStart, a.OldCount, a.NewStart, a.NewCount)
	} else {
		old.Hunks = append(old.Hunks, new.Hunks...)
	}
	return true
}

func normalizeDiffInput(raw string) string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	return stripEscapes(normalized)
}

var sgrPattern = regexp.MustCompile("\x1b\\[[0-9;:]*m")

// stripEscapes drops colour codes and shows any other escape as a symbol. It
// never consumes ordinary text: an unterminated OSC or DCS string in a source
// file would otherwise swallow the rest of the diff.
func stripEscapes(text string) string {
	if strings.IndexByte(text, 0x1b) == -1 {
		return text
	}
	return strings.ReplaceAll(sgrPattern.ReplaceAllString(text, ""), "\x1b", "\u241b")
}

func parseDiffGitPaths(line string) (oldPath string, newPath string) {
	paths := strings.TrimPrefix(line, "diff --git ")
	if strings.HasPrefix(paths, `"`) {
		for i := 1; i < len(paths); i++ {
			if paths[i] == '\\' {
				i++
				continue
			}
			if paths[i] == '"' {
				return parseDiffPath(paths[:i+1]), parseDiffPath(strings.TrimPrefix(paths[i+1:], " "))
			}
		}
	}
	// Ordinary modified/binary/empty files have identical paths. Prefer that
	// exact split even when a filename itself contains the text " b/".
	for i := 1; i < len(paths); i++ {
		if paths[i] == ' ' && parseDiffPath(paths[:i]) == parseDiffPath(paths[i+1:]) {
			return parseDiffPath(paths[:i]), parseDiffPath(paths[i+1:])
		}
	}
	if i := strings.Index(paths, " b/"); i >= 0 {
		return parseDiffPath(paths[:i]), parseDiffPath(paths[i+1:])
	}
	if i := strings.Index(paths, ` "b/`); i >= 0 {
		return parseDiffPath(paths[:i]), parseDiffPath(paths[i+1:])
	}
	return "", ""
}
func unquoteGitPath(path string) string {
	if strings.HasPrefix(path, `"`) {
		if value, err := strconv.Unquote(path); err == nil {
			return value
		}
	}
	return path
}
func parseDiffPath(path string) string {
	// Git appends a tab to unquoted ---/+++ paths containing spaces.
	path = unquoteGitPath(strings.TrimSuffix(path, "\t"))
	if path == "/dev/null" {
		return ""
	}
	if strings.HasPrefix(path, "a/") || strings.HasPrefix(path, "b/") {
		return path[2:]
	}
	return path
}

func parseHunkHeader(header string) (DiffHunk, error) {
	matches := hunkHeaderPattern.FindStringSubmatch(header)
	if matches == nil {
		return DiffHunk{}, fmt.Errorf("invalid hunk header: %q", header)
	}

	oldStart, _ := strconv.Atoi(matches[1])
	oldCount := 1
	if matches[2] != "" {
		oldCount, _ = strconv.Atoi(matches[2])
	}

	newStart, _ := strconv.Atoi(matches[3])
	newCount := 1
	if matches[4] != "" {
		newCount, _ = strconv.Atoi(matches[4])
	}

	return DiffHunk{
		Header:   header,
		OldStart: oldStart,
		OldCount: oldCount,
		NewStart: newStart,
		NewCount: newCount,
	}, nil
}

func parseHunkLine(line string, oldCursor *int, newCursor *int) DiffLine {
	if line == "" {
		return DiffLine{Kind: DiffLineMeta, Content: ""}
	}

	prefix := line[0]
	content := ""
	if len(line) > 1 {
		content = line[1:]
	}

	switch prefix {
	case ' ':
		old := *oldCursor
		newLine := *newCursor
		*oldCursor = *oldCursor + 1
		*newCursor = *newCursor + 1
		return DiffLine{Kind: DiffLineContext, Content: content, OldLine: old, NewLine: newLine}
	case '+':
		newLine := *newCursor
		*newCursor = *newCursor + 1
		return DiffLine{Kind: DiffLineAdd, Content: content, NewLine: newLine}
	case '-':
		old := *oldCursor
		*oldCursor = *oldCursor + 1
		return DiffLine{Kind: DiffLineRemove, Content: content, OldLine: old}
	case '\\':
		return DiffLine{Kind: DiffLineMeta, Content: line}
	default:
		return DiffLine{Kind: DiffLineMeta, Content: line}
	}
}

func applyFileHeaderMetadata(file *DiffFile, line string) {
	switch {
	case strings.HasPrefix(line, "--- "):
		file.OldPath = parseDiffPath(strings.TrimPrefix(line, "--- "))
	case strings.HasPrefix(line, "+++ "):
		file.NewPath = parseDiffPath(strings.TrimPrefix(line, "+++ "))
	case strings.HasPrefix(line, "rename from "):
		file.OldPath = unquoteGitPath(strings.TrimPrefix(line, "rename from "))
	case strings.HasPrefix(line, "rename to "):
		file.NewPath = unquoteGitPath(strings.TrimPrefix(line, "rename to "))
	// An empty added or deleted file has no ---/+++ lines to name the missing side.
	case strings.HasPrefix(line, "new file mode "):
		file.OldPath = ""
	case strings.HasPrefix(line, "deleted file mode "):
		file.NewPath = ""
	case strings.HasPrefix(line, "Binary files "), strings.HasPrefix(line, "GIT binary patch"):
		file.IsBinary = true
	}
}

func chooseDisplayPath(file *DiffFile) string {
	if file.NewPath != "" {
		return file.NewPath
	}
	if file.OldPath != "" {
		return file.OldPath
	}
	return "(unknown file)"
}
