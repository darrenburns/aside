package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// compareSnapshots diffs the reviewed text of two snapshots: for every file
// that differs, the earlier snapshot's version is the old side and the later
// snapshot's version is the new side. It shows what changed between review
// rounds, such as an agent's response to feedback.
func compareSnapshots(store ReviewStore, r *Review, fromID, toID string) (*DiffDocument, error) {
	from, ok := r.Snapshots[fromID]
	to, ok2 := r.Snapshots[toID]
	if !ok || !ok2 {
		return nil, errors.New("unknown snapshot")
	}
	paths := map[string]bool{}
	for _, snap := range []ReviewSnapshot{from, to} {
		doc, err := snapshotDocument(snap)
		if err != nil {
			return nil, err
		}
		for _, file := range doc.Files {
			paths[file.DisplayPath] = true
		}
	}
	// Files outside both diffs can still differ when the base commit moved.
	if fromTree, toTree := snapshotTree(from), snapshotTree(to); fromTree != toTree {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		out, err := runGit(ctx, r.Repo, "-c", "core.quotePath=false", "diff", "--name-only", "-z", "--no-renames", fromTree, toTree, "--")
		cancel()
		if err != nil {
			return nil, errors.New("cannot compare: a snapshot's commit is no longer in this repository")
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
	doc := &DiffDocument{}
	for _, path := range sorted {
		fromLines, fromExists, _, fromErr := store.snapshotText(r, fromID, path, "new")
		toLines, toExists, _, toErr := store.snapshotText(r, toID, path, "new")
		if err := errors.Join(fromErr, toErr); err != nil {
			doc.Files = append(doc.Files, &DiffFile{DisplayPath: path, OldPath: path, NewPath: path, Note: "Cannot compare this file: " + strings.TrimPrefix(err.Error(), "full text unavailable: ")})
			continue
		}
		if fromExists == toExists && strings.Join(fromLines, "\n") == strings.Join(toLines, "\n") {
			continue
		}
		file, err := diffTexts(path, fromLines, toLines, fromExists, toExists)
		if err != nil {
			return nil, err
		}
		doc.Files = append(doc.Files, file)
	}
	return doc, nil
}

// diffTexts uses Git's own diff (outside any repository) so comparisons match
// the algorithm and hunk shapes of the captured diffs.
func diffTexts(path string, oldLines, newLines []string, hasOld, hasNew bool) (*DiffFile, error) {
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
	cmd := exec.CommandContext(ctx, "git", "-c", "core.quotePath=false", "diff", "--no-index", "--no-color", "--no-ext-diff", "--no-textconv", "--", oldName, newName)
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
