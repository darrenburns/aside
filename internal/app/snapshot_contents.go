package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// SnapshotFile records the full text of both sides of a changed file. Old and
// New name blobs in the review store; an empty name means that side does not
// exist (an added or deleted file). Missing explains why text was not captured.
type SnapshotFile struct {
	Path    string `json:"path"`
	Old     string `json:"old,omitempty"`
	New     string `json:"new,omitempty"`
	Missing string `json:"missing,omitempty"`
}

const maxContentBytes = 2 * 1024 * 1024

var blobIDPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// Blobs are content-addressed and immutable, so concurrent writers of the same
// text are harmless and a blob never changes after a review refers to it.
func (s ReviewStore) blobPath(id string) (string, error) {
	if !blobIDPattern.MatchString(id) {
		return "", errors.New("invalid blob ID")
	}
	return filepath.Join(s.Dir, "blobs", id[:2], id), nil
}
func blobID(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func (s ReviewStore) putBlob(data []byte) (string, error) {
	id := blobID(data)
	path, _ := s.blobPath(id)
	if _, err := os.Stat(path); err == nil {
		return id, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".blob-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	return id, err
}
func (s ReviewStore) getBlob(id string) ([]byte, error) {
	path, err := s.blobPath(id)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if blobID(data) != id {
		return nil, errors.New("stored file contents are corrupt")
	}
	return data, nil
}

// splitLines matches the diff parser, which normalises CRLF and omits the
// final newline.
func splitLines(text string) []string {
	if text == "" {
		return []string{}
	}
	lines := strings.Split(strings.TrimSuffix(stripEscapes(text), "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return lines
}
func isBinary(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0
}

// contentSource reads one side of a snapshot: a commit, or the working tree.
type contentSource struct {
	rev      string
	worktree bool
	missing  string // why this side cannot be read at all
}

// captureContents reads both sides of every text file in a diff. Text that
// disagrees with the diff (for example a file edited during capture) is not
// kept: anchors and context must always describe exactly what was reviewed.
func captureContents(ctx context.Context, repo string, doc *DiffDocument, oldSide, newSide contentSource) ([]SnapshotFile, map[string][]byte) {
	blobs := map[string][]byte{}
	var files []SnapshotFile
	oldSpecs, newSpecs := []string{}, []string{}
	for _, file := range doc.Files {
		if file.IsBinary {
			continue
		}
		if file.OldPath != "" && oldSide.rev != "" {
			oldSpecs = append(oldSpecs, oldSide.rev+":"+file.OldPath)
		}
		if file.NewPath != "" && newSide.rev != "" && !newSide.worktree {
			newSpecs = append(newSpecs, newSide.rev+":"+file.NewPath)
		}
	}
	oldBlobs, oldErr := catFiles(ctx, repo, oldSpecs)
	newBlobs, newErr := catFiles(ctx, repo, newSpecs)
	for _, file := range doc.Files {
		entry := SnapshotFile{Path: file.DisplayPath}
		files = append(files, entry)
		record := func(reason string) { files[len(files)-1].Missing = reason }
		if file.IsBinary {
			record("binary file")
			continue
		}
		read := func(path string, side contentSource, cached map[string]blobResult, err error) ([]byte, string) {
			switch {
			case path == "":
				return nil, ""
			case side.missing != "":
				return nil, side.missing
			case side.worktree:
				return readWorktreeFile(repo, path)
			case err != nil:
				return nil, "could not read " + path + " from Git"
			}
			result, ok := cached[side.rev+":"+path]
			if !ok || result.missing {
				return nil, path + " is not in commit " + shortID(side.rev)
			}
			if result.tooLarge {
				return nil, "file is larger than 2 MiB"
			}
			return result.data, ""
		}
		oldData, oldWhy := read(file.OldPath, oldSide, oldBlobs, oldErr)
		newData, newWhy := read(file.NewPath, newSide, newBlobs, newErr)
		if oldWhy != "" || newWhy != "" {
			record(firstNonEmpty(oldWhy, newWhy))
			continue
		}
		if (oldData != nil && isBinary(oldData)) || (newData != nil && isBinary(newData)) {
			record("binary file")
			continue
		}
		var oldLines, newLines []string
		if file.OldPath != "" {
			oldLines = splitLines(string(oldData))
		}
		if file.NewPath != "" {
			newLines = splitLines(string(newData))
		}
		if _, ok := alignFileRows(file, oldLines, newLines, file.OldPath != "", file.NewPath != ""); !ok {
			record("file changed while it was being captured; press Ctrl+R to capture again")
			continue
		}
		if file.OldPath != "" {
			id := blobID(oldData)
			blobs[id] = oldData
			files[len(files)-1].Old = id
		}
		if file.NewPath != "" {
			id := blobID(newData)
			blobs[id] = newData
			files[len(files)-1].New = id
		}
	}
	return files, blobs
}
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
func shortID(id string) string { return id[:min(8, len(id))] }

func readWorktreeFile(repo, path string) ([]byte, string) {
	full := filepath.Join(repo, path)
	info, err := os.Lstat(full)
	if err != nil {
		return nil, "file was removed while it was being captured"
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, "symbolic link"
	}
	if !info.Mode().IsRegular() {
		return nil, "not a regular file"
	}
	if info.Size() > maxContentBytes {
		return nil, "file is larger than 2 MiB"
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, "could not read the working-tree file"
	}
	return data, ""
}

type blobResult struct {
	data     []byte
	missing  bool
	tooLarge bool
}

// catFiles reads many Git blobs with two long-lived processes: sizes first,
// then the contents of blobs small enough to keep.
func catFiles(ctx context.Context, repo string, specs []string) (map[string]blobResult, error) {
	results := map[string]blobResult{}
	var valid []string
	for _, spec := range specs {
		if strings.ContainsAny(spec, "\n\r") {
			results[spec] = blobResult{missing: true}
			continue
		}
		valid = append(valid, spec)
	}
	if len(valid) == 0 {
		return results, nil
	}
	check, err := gitBatch(ctx, repo, "--batch-check", valid)
	if err != nil {
		return nil, err
	}
	var small []string
	reader := bufio.NewReader(bytes.NewReader(check))
	for _, spec := range valid {
		line, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[1] != "blob" {
			results[spec] = blobResult{missing: true}
			continue
		}
		size, _ := strconv.Atoi(fields[2])
		if size > maxContentBytes {
			results[spec] = blobResult{tooLarge: true}
			continue
		}
		small = append(small, spec)
	}
	if len(small) == 0 {
		return results, nil
	}
	out, err := gitBatch(ctx, repo, "--batch", small)
	if err != nil {
		return nil, err
	}
	reader = bufio.NewReader(bytes.NewReader(out))
	for _, spec := range small {
		header, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		fields := strings.Fields(header)
		if len(fields) != 3 {
			results[spec] = blobResult{missing: true}
			continue
		}
		size, _ := strconv.Atoi(fields[2])
		data := make([]byte, size+1) // content plus Git's trailing newline
		if _, err = io.ReadFull(reader, data); err != nil {
			return nil, err
		}
		results[spec] = blobResult{data: data[:size]}
	}
	return results, nil
}
func gitBatch(ctx context.Context, repo, mode string, specs []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", "cat-file", mode)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	cmd.Stdin = strings.NewReader(strings.Join(specs, "\n") + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git cat-file: %s: %w", strings.TrimSpace(stderr.String()), err)
	}
	return out, nil
}

// alignedSegment is either one of the diff's own hunks (Gap < 0) or a run of
// unchanged lines before, between, or after hunks (Gap numbers that run).
type alignedSegment struct {
	Gap    int
	Header string
	Lines  []DiffLine
}

// alignSegments expands a file diff to every line of both sides: the diff's
// own hunks plus the unchanged lines around them. ok is false when the text
// does not agree with the diff.
func alignSegments(file *DiffFile, oldLines, newLines []string, hasOld, hasNew bool) (segments []alignedSegment, ok bool) {
	if !hasOld && len(oldLines) > 0 || !hasNew && len(newLines) > 0 {
		return nil, false
	}
	oldNext, newNext := 1, 1
	gap := func(index, oldEnd, newEnd int) bool {
		if oldEnd-oldNext != newEnd-newNext {
			return false
		}
		segment := alignedSegment{Gap: index}
		for oldNext < oldEnd {
			if !hasOld || !hasNew || oldLines[oldNext-1] != newLines[newNext-1] {
				return false
			}
			segment.Lines = append(segment.Lines, DiffLine{Kind: DiffLineContext, Content: newLines[newNext-1], OldLine: oldNext, NewLine: newNext})
			oldNext++
			newNext++
		}
		if len(segment.Lines) > 0 {
			segments = append(segments, segment)
		}
		return true
	}
	for i, hunk := range file.Hunks {
		oldStart, newStart := max(hunk.OldStart, 1), max(hunk.NewStart, 1)
		if hunk.OldCount == 0 {
			oldStart = hunk.OldStart + 1
		}
		if hunk.NewCount == 0 {
			newStart = hunk.NewStart + 1
		}
		if oldStart < oldNext || newStart < newNext || oldStart > len(oldLines)+1 || newStart > len(newLines)+1 || !gap(i, oldStart, newStart) {
			return nil, false
		}
		for _, line := range hunk.Lines {
			if line.OldLine > 0 {
				if line.OldLine != oldNext || line.OldLine > len(oldLines) || oldLines[line.OldLine-1] != line.Content {
					return nil, false
				}
				oldNext++
			}
			if line.NewLine > 0 {
				if line.NewLine != newNext || line.NewLine > len(newLines) || newLines[line.NewLine-1] != line.Content {
					return nil, false
				}
				newNext++
			}
		}
		segments = append(segments, alignedSegment{Gap: -1, Header: hunk.Header, Lines: hunk.Lines})
	}
	if !gap(len(file.Hunks), len(oldLines)+1, len(newLines)+1) {
		return nil, false
	}
	return segments, true
}
func alignFileRows(file *DiffFile, oldLines, newLines []string, hasOld, hasNew bool) (rows []DiffLine, ok bool) {
	segments, ok := alignSegments(file, oldLines, newLines, hasOld, hasNew)
	if !ok {
		return nil, false
	}
	rows = []DiffLine{}
	for _, segment := range segments {
		rows = append(rows, segment.Lines...)
	}
	return rows, true
}

// FileLines returns every line of one side of a file in a snapshot. Changed
// files use the captured text. Files outside the diff were unchanged, so they
// are read from the snapshot's commit, which is immutable.
func (s ReviewStore) FileLines(r *Review, snapshotID, path, side string) ([]string, error) {
	return s.fileLinesWithDoc(r, snapshotID, path, side, nil)
}

func (s ReviewStore) fileLinesWithDoc(r *Review, snapshotID, path, side string, doc *DiffDocument) ([]string, error) {
	lines, exists, inDiff, err := s.snapshotTextWithDoc(r, snapshotID, path, side, doc)
	if err == nil && !exists && !inDiff {
		err = fmt.Errorf("%s is not in this snapshot", path)
	}
	return lines, err
}

// FileExists reports whether path exists in snapshot (in its stored contents,
// file list, or commit tree). Unlike FileLines, it also accepts binary and
// large files because whole-file comments do not quote file text.
func (s ReviewStore) FileExists(r *Review, snapshotID, path string) (bool, error) {
	if strings.TrimSpace(path) == "" || strings.ContainsAny(path, "\r\n\x1b") {
		return false, nil
	}
	snap, ok := r.Snapshots[snapshotID]
	if !ok {
		return false, errors.New("unknown snapshot")
	}
	for _, entry := range snap.Contents {
		if entry.Path == path {
			return true, nil
		}
	}
	if files, err := s.snapshotFiles(snap); err == nil {
		for _, f := range files {
			if f == path {
				return true, nil
			}
		}
	}
	if r.Repo == "" {
		return false, nil
	}
	if _, err := os.Stat(r.Repo); err != nil {
		return false, nil
	}
	var specs []string
	tree := snapshotTree(snap)
	if tree != "" {
		specs = append(specs, tree+":"+path)
	}
	if base := snapshotOldTree(r, snap); base != "" && base != tree {
		specs = append(specs, base+":"+path)
	}
	if len(specs) == 0 {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := gitBatch(ctx, r.Repo, "--batch-check", specs)
	if err != nil {
		return false, fmt.Errorf("could not check %s in Git: %w", path, err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[1] == "blob" {
			return true, nil
		}
	}
	return false, nil
}

// snapshotText reports whether the file exists on that side, and whether it
// is one of the snapshot's changed files.
func (s ReviewStore) snapshotText(r *Review, snapshotID, path, side string) (lines []string, exists, inDiff bool, err error) {
	return s.snapshotTextWithDoc(r, snapshotID, path, side, nil)
}

func (s ReviewStore) snapshotTextWithDoc(r *Review, snapshotID, path, side string, doc *DiffDocument) (lines []string, exists, inDiff bool, err error) {
	snap, ok := r.Snapshots[snapshotID]
	if !ok {
		return nil, false, false, errors.New("unknown snapshot")
	}
	// Check stored snapshot contents first so modern snapshots never need to
	// re-parse snap.Diff just to read a changed file's blob.
	for _, entry := range snap.Contents {
		if entry.Path != path {
			continue
		}
		if entry.Missing != "" {
			return nil, false, true, fmt.Errorf("full text unavailable: %s", entry.Missing)
		}
		id := entry.New
		if side == "old" {
			id = entry.Old
		}
		if id == "" {
			return []string{}, false, true, nil
		}
		data, err := s.getBlob(id)
		if err != nil {
			return nil, false, true, err
		}
		return splitLines(string(data)), true, true, nil
	}
	if doc == nil {
		var err error
		doc, err = s.snapshotDocument(snap)
		if err != nil {
			return nil, false, false, err
		}
	}
	var renamedTo string
	for _, file := range doc.Files {
		if file.DisplayPath != path {
			if file.OldPath == path {
				renamedTo = file.DisplayPath
			}
			continue
		}
		if (side == "old" && file.OldPath == "") || (side == "new" && file.NewPath == "") {
			return []string{}, false, true, nil
		}
		return nil, false, true, errors.New("full text unavailable: snapshot predates stored text")
	}
	// A rename is stored under its destination. The old name is gone on
	// the new side unless a separate entry above has reclaimed it.
	if renamedTo != "" {
		if side == "new" {
			return []string{}, false, true, nil
		}
		if r.IsPR() && snap.MergeBase == "" {
			return s.snapshotTextWithDoc(r, snapshotID, renamedTo, "old", doc)
		}
	}
	if r.Repo == "" {
		return nil, false, false, errors.New("full text unavailable: no local repository for this PR")
	}
	rev := snapshotTree(snap)
	if side == "old" {
		rev = snapshotOldTree(r, snap)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	found, err := catFiles(ctx, r.Repo, []string{rev + ":" + path})
	if err != nil {
		return nil, false, false, fmt.Errorf("full text unavailable: could not read %s from Git", path)
	}
	result := found[rev+":"+path]
	switch {
	case result.missing:
		return []string{}, false, false, nil
	case result.tooLarge:
		return nil, true, false, errors.New("full text unavailable: file is larger than 2 MiB")
	case isBinary(result.data):
		return nil, true, false, errors.New("full text unavailable: binary file")
	}
	return splitLines(string(result.data)), true, false, nil
}

func snapshotOldTree(r *Review, snap ReviewSnapshot) string {
	if !r.IsPR() {
		return snap.Base
	}
	if snap.MergeBase != "" {
		return snap.MergeBase
	}
	// For older and diff-only PR snapshots the base tip may have advanced
	// independently. Files outside the PR diff agree with the head.
	return snap.Head
}

// snapshotTree is the commit holding the snapshot's unchanged files.
func snapshotTree(snap ReviewSnapshot) string {
	if snap.Head == "working-tree" {
		return snap.Base
	}
	return snap.Head
}
