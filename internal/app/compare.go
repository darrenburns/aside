package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// compareSnapshots diffs the reviewed text of two snapshots: for every file
// that differs, the earlier snapshot's version is the old side and the later
// snapshot's version is the new side. It shows what changed between review
// rounds, such as an agent's response to feedback.
func compareSnapshots(store ReviewStore, r *Review, fromID, toID string) (*DiffDocument, error) {
	doc := &DiffDocument{}
	if _, err := compareSnapshotChanges(store, r, fromID, toID, doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// compareSnapshotChanges counts differing paths and optionally appends their
// diffs to doc. The round banner passes nil to avoid running Git for hunks.
func compareSnapshotChanges(store ReviewStore, r *Review, fromID, toID string, doc *DiffDocument) (int, error) {
	from, ok := r.Snapshots[fromID]
	to, ok2 := r.Snapshots[toID]
	if !ok || !ok2 {
		return 0, errors.New("unknown snapshot")
	}
	fromDoc, err := store.snapshotDocument(from)
	if err != nil {
		return 0, err
	}
	toDoc, err := store.snapshotDocument(to)
	if err != nil {
		return 0, err
	}
	paths := map[string]bool{}
	// A rename changes two paths even when its contents are identical.
	for _, doc := range []*DiffDocument{fromDoc, toDoc} {
		for _, file := range doc.Files {
			if file.OldPath != "" {
				paths[file.OldPath] = true
			}
			if file.NewPath != "" {
				paths[file.NewPath] = true
			}
		}
	}
	// Files outside both diffs can still differ when the base commit moved.
	if fromTree, toTree := snapshotTree(from), snapshotTree(to); fromTree != toTree && r.Repo != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		out, err := runGit(ctx, r.Repo, "-c", "core.quotePath=false", "diff", "--name-only", "-z", "--no-renames", fromTree, toTree, "--")
		cancel()
		if err != nil {
			return 0, errors.New("cannot compare: a snapshot's commit is no longer in this repository")
		}
		for _, path := range strings.Split(out, "\x00") {
			if path != "" {
				paths[path] = true
			}
		}
	}
	sorted := make([]string, 0, len(paths))
	for path := range paths {
		sorted = append(sorted, path)
	}
	sort.Strings(sorted)

	// Fast lookup of stored blob IDs so unchanged files with identical blob IDs
	// skip disk reads and diffing altogether.
	fromBlobs := make(map[string]SnapshotFile, len(from.Contents))
	for _, entry := range from.Contents {
		fromBlobs[entry.Path] = entry
	}
	toBlobs := make(map[string]SnapshotFile, len(to.Contents))
	for _, entry := range to.Contents {
		toBlobs[entry.Path] = entry
	}

	type compareResult struct {
		changed bool
		file    *DiffFile
		err     error
	}
	results := make([]compareResult, len(sorted))
	workers := min(len(sorted), max(1, min(8, runtime.GOMAXPROCS(0)*2)))
	jobs := make(chan int, len(sorted))
	for i := range sorted {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				path := sorted[idx]
				fe, hasFE := fromBlobs[path]
				te, hasTE := toBlobs[path]
				if hasFE && hasTE && fe.Missing == "" && te.Missing == "" && fe.New == te.New {
					continue
				}
				fromLines, fromExists, _, fromErr := store.snapshotTextWithDoc(r, fromID, path, "new", fromDoc)
				toLines, toExists, _, toErr := store.snapshotTextWithDoc(r, toID, path, "new", toDoc)
				if fromErr == nil && toErr == nil && fromExists == toExists && slices.Equal(fromLines, toLines) {
					continue
				}
				// Unavailable text also counts: the comparison shows a note for this path.
				results[idx].changed = true
				if doc == nil {
					continue
				}
				if err := errors.Join(fromErr, toErr); err != nil {
					results[idx].file = &DiffFile{DisplayPath: path, OldPath: path, NewPath: path, Note: "Cannot compare this file: " + strings.TrimPrefix(err.Error(), "full text unavailable: ")}
					continue
				}
				results[idx].file, results[idx].err = diffTexts(path, fromLines, toLines, fromExists, toExists)
			}
		}()
	}
	wg.Wait()

	count := 0
	for _, res := range results {
		if res.err != nil {
			return 0, res.err
		}
		if res.changed {
			count++
		}
		if res.file != nil {
			doc.Files = append(doc.Files, res.file)
		}
	}
	return count, nil
}

// diffTexts uses Git's own diff (outside any repository) so comparisons match
// the algorithm and hunk shapes of the captured diffs.
func diffTexts(path string, oldLines, newLines []string, hasOld, hasNew bool) (*DiffFile, error) {
	if !hasOld && hasNew {
		file := &DiffFile{DisplayPath: path, NewPath: path, Additions: len(newLines)}
		if len(newLines) > 0 {
			hunk := DiffHunk{Header: fmt.Sprintf("@@ -0,0 +1,%d @@", len(newLines)), OldStart: 0, OldCount: 0, NewStart: 1, NewCount: len(newLines), Lines: make([]DiffLine, len(newLines))}
			for i, l := range newLines {
				hunk.Lines[i] = DiffLine{Kind: DiffLineAdd, Content: l, NewLine: i + 1}
			}
			file.Hunks = []DiffHunk{hunk}
		}
		return file, nil
	}
	if hasOld && !hasNew {
		file := &DiffFile{DisplayPath: path, OldPath: path, Deletions: len(oldLines)}
		if len(oldLines) > 0 {
			hunk := DiffHunk{Header: fmt.Sprintf("@@ -1,%d +0,0 @@", len(oldLines)), OldStart: 1, OldCount: len(oldLines), NewStart: 0, NewCount: 0, Lines: make([]DiffLine, len(oldLines))}
			for i, l := range oldLines {
				hunk.Lines[i] = DiffLine{Kind: DiffLineRemove, Content: l, OldLine: i + 1}
			}
			file.Hunks = []DiffHunk{hunk}
		}
		return file, nil
	}
	dir, err := os.MkdirTemp("", "aside-compare-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	write := func(name string, lines []string, exists bool) (string, error) {
		if !exists {
			return os.DevNull, nil
		}
		text := strings.Join(lines, "\n")
		if len(lines) > 0 {
			text += "\n"
		}
		return name, os.WriteFile(filepath.Join(dir, name), []byte(text), 0600)
	}
	oldName, err := write("old", oldLines, hasOld)
	if err != nil {
		return nil, err
	}
	newName, err := write("new", newLines, hasNew)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", gitDiffArgs("--no-index", "--", oldName, newName)...)
	cmd.Dir = dir
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return nil, err
	}
	parsed, err := parseUnifiedDiff(string(out))
	if err != nil {
		return nil, err
	}
	file := &DiffFile{DisplayPath: path}
	if len(parsed.Files) > 0 {
		file = parsed.Files[0]
		file.Headers = nil
		file.DisplayPath = path
	}
	file.OldPath, file.NewPath = "", ""
	if hasOld {
		file.OldPath = path
	}
	if hasNew {
		file.NewPath = path
	}
	return file, nil
}

// previousSnapshot is the snapshot that was current before this one.
func previousSnapshot(r *Review) string {
	for i := len(r.History) - 1; i > 0; i-- {
		if r.History[i] == r.Current {
			for j := i - 1; j >= 0; j-- {
				if r.History[j] != r.Current {
					return r.History[j]
				}
			}
		}
	}
	earlier := earlierSnapshots(r)
	if len(earlier) > 0 {
		return earlier[0]
	}
	return ""
}

// earlierSnapshots lists every other snapshot, most recently current first.
func earlierSnapshots(r *Review) []string {
	rank := map[string]int{}
	for i, id := range r.History {
		rank[id] = i + 1
	}
	var ids []string
	for id := range r.Snapshots {
		if id != r.Current {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := r.Snapshots[ids[i]], r.Snapshots[ids[j]]
		if rank[ids[i]] != rank[ids[j]] {
			return rank[ids[i]] > rank[ids[j]]
		}
		if a.Captured != b.Captured {
			return a.Captured > b.Captured
		}
		return ids[i] < ids[j]
	})
	return ids
}
