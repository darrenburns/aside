package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Repository access is read-only. Review writes go exclusively to ReviewStore.
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_PAGER=cat")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %s: %w", strings.Join(args, " "), strings.TrimSpace(stderr.String()), err)
	}
	return string(data), nil
}
func repoRoot(dir string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	value, err := runGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(strings.TrimSpace(value))
}
func captureWorkingTree(repo string) (ReviewSnapshot, error) {
	return captureWorkingTreeSince(repo, "")
}

// captureBranchWork captures everything a worktree's branch changed since it
// forked from baseRef: commits, staged, unstaged, and untracked files.
func captureBranchWork(repo, baseRef string) (ReviewSnapshot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	base, err := runGit(ctx, repo, "merge-base", "--end-of-options", baseRef, "HEAD")
	if err != nil {
		return ReviewSnapshot{}, err
	}
	return captureWorkingTreeSince(repo, strings.TrimSpace(base))
}

// captureWorkingTreeSince compares the working tree with base, or HEAD when
// base is empty.
func captureWorkingTreeSince(repo, base string) (ReviewSnapshot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	head, err := base, error(nil)
	if head == "" {
		head, err = runGit(ctx, repo, "rev-parse", "--verify", "HEAD")
	}
	if err != nil {
		// Empty repositories have no HEAD; compare against Git's empty tree.
		head = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	}
	head = strings.TrimSpace(head)
	diff, err := runGit(ctx, repo, "-c", "core.quotePath=false", "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--find-renames", head, "--")
	if err != nil {
		return ReviewSnapshot{}, err
	}
	untracked, err := runGit(ctx, repo, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return ReviewSnapshot{}, err
	}
	var diffBuf strings.Builder
	diffBuf.WriteString(diff)
	for _, path := range strings.Split(untracked, "\x00") {
		if path == "" {
			continue
		}
		full := filepath.Join(repo, path)
		info, err := os.Lstat(full)
		if err != nil {
			return ReviewSnapshot{}, err
		}
		if info.IsDir() {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		} // Never follow untracked symlinks.
		if info.Size() > 2*1024*1024 {
			fmt.Fprintf(&diffBuf, "diff --git %s %s\nBinary files /dev/null and %s differ\n", strconv.Quote("a/"+path), strconv.Quote("b/"+path), strconv.Quote("b/"+path))
			continue
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return ReviewSnapshot{}, err
		}
		appendUntrackedFileDiff(&diffBuf, path, data)
	}
	diff = diffBuf.String()
	files, err := runGit(ctx, repo, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if err != nil {
		return ReviewSnapshot{}, err
	}
	unique := map[string]bool{}
	var paths []string
	for _, path := range strings.Split(files, "\x00") {
		if path != "" && !unique[path] {
			paths = append(paths, path)
			unique[path] = true
		}
	}
	sort.Strings(paths)
	snapshot := ReviewSnapshot{Diff: diff, Base: head, Head: "working-tree", Files: paths}
	return withContents(ctx, repo, snapshot, contentSource{rev: head}, contentSource{worktree: true})
}

// appendUntrackedFileDiff formats a new-file unified diff in-process without
// spawning a git subprocess per untracked file.
func appendUntrackedFileDiff(b *strings.Builder, path string, data []byte) {
	aPath := formatDiffHeaderPath("a/", path)
	bPath := formatDiffHeaderPath("b/", path)
	fmt.Fprintf(b, "diff --git %s %s\nnew file mode 100644\n", aPath, bPath)
	if len(data) == 0 {
		return
	}
	if isBinary(data) {
		fmt.Fprintf(b, "Binary files /dev/null and %s differ\n", bPath)
		return
	}
	lines := splitLines(string(data))
	fmt.Fprintf(b, "--- /dev/null\n+++ %s\n@@ -0,0 +1,%d @@\n", bPath, len(lines))
	for _, line := range lines {
		b.WriteByte('+')
		b.WriteString(line)
		b.WriteByte('\n')
	}
	if data[len(data)-1] != '\n' {
		b.WriteString("\\ No newline at end of file\n")
	}
}

func formatDiffHeaderPath(prefix, path string) string {
	full := prefix + path
	for i := 0; i < len(full); i++ {
		c := full[i]
		if c == '"' || c == '\\' || c < 0x20 || c == 0x7f {
			return strconv.Quote(full)
		}
	}
	if strings.Contains(full, " ") {
		return strconv.Quote(full)
	}
	return full
}

// withContents captures the full text behind a diff; see captureContents.
func withContents(ctx context.Context, repo string, snapshot ReviewSnapshot, oldSide, newSide contentSource) (ReviewSnapshot, error) {
	doc, err := snapshotDocument(snapshot)
	if err != nil {
		return ReviewSnapshot{}, err
	}
	snapshot.Contents, snapshot.blobs = captureContents(ctx, repo, doc, oldSide, newSide)
	return snapshot, nil
}
func captureRange(repo, base, head string) (ReviewSnapshot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resolve := func(ref string) (string, error) {
		v, e := runGit(ctx, repo, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
		return strings.TrimSpace(v), e
	}
	b, err := resolve(base)
	if err != nil {
		return ReviewSnapshot{}, err
	}
	h, err := resolve(head)
	if err != nil {
		return ReviewSnapshot{}, err
	}
	b, err = runGit(ctx, repo, "merge-base", b, h)
	if err != nil {
		return ReviewSnapshot{}, err
	}
	b = strings.TrimSpace(b)
	diff, err := runGit(ctx, repo, "-c", "core.quotePath=false", "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--find-renames", b, h, "--")
	if err != nil {
		return ReviewSnapshot{}, err
	}
	return withContents(ctx, repo, ReviewSnapshot{Diff: diff, Base: b, Head: h}, contentSource{rev: b}, contentSource{rev: h})
}
func openReview(store ReviewStore, dir, base, head, pr string) (*Review, error) {
	if pr != "" && base != "" {
		return nil, errors.New("choose either PR or base, not both")
	}
	if base == "" && pr == "" && head != "" && head != "HEAD" {
		return nil, errors.New("head requires a base ref")
	}
	repo, err := repoRoot(dir)
	if err != nil {
		return nil, err
	}
	if pr != "" {
		snapshot, title, source, err := capturePR(repo, pr)
		if err != nil {
			return nil, err
		}
		return store.Open(repo, title, source, snapshot)
	}
	if base != "" {
		if head == "" {
			head = "HEAD"
		}
		snapshot, err := captureRange(repo, base, head)
		if err != nil {
			return nil, err
		}
		return store.Open(repo, base+" → "+head, "range:"+base+"..."+head, snapshot)
	}
	return openLiveReview(store, repo, defaultLiveSource(repo))
}

// Live sources follow the working tree and are recaptured on refresh. The main
// checkout shows working changes; a linked worktree shows its branch's work
// since the default branch, so the UI, CLI, and MCP agree on one review ID.
func defaultLiveSource(repo string) string {
	if !isLinkedWorktree(repo) {
		return "worktree"
	}
	if base := defaultBaseRef(repo); base != "" {
		return "branch:" + base
	}
	return "worktree"
}
func isLiveSource(source string) bool {
	return source == "worktree" || strings.HasPrefix(source, "branch:") || strings.HasPrefix(source, "ref:")
}

// liveSourceBase is the ref a live source compares against, or "" for the
// main checkout's working changes.
func liveSourceBase(source string) string {
	if _, base, ok := parseRefSource(source); ok {
		return base
	}
	if base, ok := strings.CutPrefix(source, "branch:"); ok {
		return base
	}
	return ""
}

// refSource names a local branch that no worktree has checked out; its review
// is read from Git objects alone. Refnames cannot contain ':'.
func refSource(branch, base string) string { return "ref:" + branch + ":" + base }
func parseRefSource(source string) (branch, base string, ok bool) {
	rest, ok := strings.CutPrefix(source, "ref:")
	if !ok {
		return "", "", false
	}
	return strings.Cut(rest, ":")
}
func openLiveReview(store ReviewStore, repo, source string) (*Review, error) {
	if branch, base, ok := parseRefSource(source); ok {
		snapshot, err := captureRange(repo, base, "refs/heads/"+branch)
		if err != nil {
			return nil, err
		}
		return store.Open(repo, filepath.Base(repo)+" · "+branch+" since "+base, source, snapshot)
	}
	if base, ok := strings.CutPrefix(source, "branch:"); ok {
		snapshot, err := captureBranchWork(repo, base)
		if err != nil {
			return nil, err
		}
		title := filepath.Base(repo) + " · Changes since " + base
		if branch := currentBranch(repo); branch != "" {
			title = filepath.Base(repo) + " · " + branch + " since " + base
		}
		return store.Open(repo, title, source, snapshot)
	}
	snapshot, err := captureWorkingTree(repo)
	if err != nil {
		return nil, err
	}
	return store.Open(repo, filepath.Base(repo)+" · Working changes", "worktree", snapshot)
}
func liveReviewID(repo, source string) string { return digest(repo + "\x00" + source) }

// Worktree is one checkout in a repository's worktree family.
type Worktree struct {
	Path     string
	Head     string
	Branch   string // Short branch name; empty when detached.
	Main     bool
	Prunable bool // Git no longer finds the directory.
}

func gitQuick(repo string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := runGit(ctx, repo, args...)
	return strings.TrimSpace(out), err
}

// listWorktrees reads the family containing repo. The main worktree is first;
// a bare repository has no main checkout and is omitted.
func listWorktrees(repo string) ([]Worktree, error) {
	out, err := gitQuick(repo, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	return parseWorktreeList(out), nil
}
func parseWorktreeList(out string) []Worktree {
	var worktrees []Worktree
	var current *Worktree
	records, bare := 0, false
	flush := func() {
		if current != nil && !bare {
			// Git lists the main worktree first; in a bare repository that
			// record is the bare directory itself, so no checkout is main.
			current.Main = records == 1
			worktrees = append(worktrees, *current)
		}
		current, bare = nil, false
	}
	for _, field := range strings.Split(out, "\x00") {
		key, value, _ := strings.Cut(field, " ")
		switch key {
		case "":
			flush()
		case "worktree":
			flush()
			records++
			path := value
			if resolved, err := filepath.EvalSymlinks(path); err == nil {
				path = resolved
			}
			current = &Worktree{Path: path}
		case "HEAD":
			if current != nil {
				current.Head = value
			}
		case "branch":
			if current != nil {
				current.Branch = strings.TrimPrefix(value, "refs/heads/")
			}
		case "bare":
			bare = true
		case "prunable":
			if current != nil {
				current.Prunable = true
			}
		}
	}
	flush()
	return worktrees
}

// gitCommonDir identifies a worktree family: every linked worktree shares it.
func gitCommonDir(repo string) (string, error) {
	out, err := gitQuick(repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(out)
}
func isLinkedWorktree(repo string) bool {
	out, err := gitQuick(repo, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	if err != nil {
		return false
	}
	dirs := strings.Split(out, "\n")
	return len(dirs) == 2 && filepath.Clean(dirs[0]) != filepath.Clean(dirs[1])
}
func currentBranch(repo string) string {
	out, _ := gitQuick(repo, "symbolic-ref", "--quiet", "--short", "HEAD")
	return out
}

// defaultBaseRef prefers the local copy of origin's default branch, then main
// or master. Local branches include work not yet pushed that agents fork from.
func defaultBaseRef(repo string) string {
	exists := func(ref string) bool {
		_, err := gitQuick(repo, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
		return err == nil
	}
	if remote, err := gitQuick(repo, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil && remote != "" {
		if local := strings.TrimPrefix(remote, "origin/"); exists("refs/heads/" + local) {
			return local
		}
		return remote
	}
	for _, name := range []string{"main", "master"} {
		if exists("refs/heads/" + name) {
			return name
		}
	}
	return ""
}

// liveFingerprint changes whenever recapturing a live source could show
// something new.
func liveFingerprint(repo, source string) string {
	if branch, base, ok := parseRefSource(source); ok {
		tip, err := gitQuick(repo, "rev-parse", "--verify", "--end-of-options", "refs/heads/"+branch+"^{commit}")
		if err != nil {
			return ""
		}
		return refFingerprint(repo, base, tip)
	}
	fingerprint, _, _ := worktreeActivity(repo)
	return fingerprint
}

// refFingerprint names the range a branch review captures. Keying on the
// merge-base rather than base keeps the review current while base moves on.
func refFingerprint(repo, base, tip string) string {
	mergeBase, err := gitQuick(repo, "merge-base", "--end-of-options", base, tip)
	if err != nil {
		return ""
	}
	return mergeBase + ".." + tip
}

// authorEmail is who commits in repo, so Aside can tell the user's branches
// from teammates' ones checked out locally.
func authorEmail(repo string) string {
	ident, err := gitQuick(repo, "var", "GIT_AUTHOR_IDENT")
	if err != nil {
		return ""
	}
	_, rest, _ := strings.Cut(ident, "<")
	email, _, _ := strings.Cut(rest, ">")
	return email
}

type branchTip struct{ Name, Tip string }

// unmergedBranches lists local branches with commits base lacks, and resolves
// base so callers compare against the same commit.
func unmergedBranches(repo, base string) (baseOID string, branches []branchTip, err error) {
	baseOID, err = gitQuick(repo, "rev-parse", "--verify", "--end-of-options", base+"^{commit}")
	if err != nil {
		return "", nil, err
	}
	out, err := gitQuick(repo, "for-each-ref", "--no-merged="+baseOID, "--format=%(refname)%00%(objectname)", "refs/heads")
	if err != nil {
		return "", nil, err
	}
	for _, line := range strings.Split(out, "\n") {
		ref, tip, ok := strings.Cut(line, "\x00")
		if name, isBranch := strings.CutPrefix(ref, "refs/heads/"); ok && isBranch {
			branches = append(branches, branchTip{Name: name, Tip: tip})
		}
	}
	return baseOID, branches, nil
}

// branchOrigin reports when the user started branch: its oldest reflog entry or
// their oldest commit since base, whichever is earlier, since reflogs expire
// and reftable repositories may have none. own is false when none of the
// branch's commits since base are by email.
func branchOrigin(repo, baseOID string, b branchTip, email string) (created time.Time, own bool) {
	log, err := gitQuick(repo, "log", "--format=%ae%x00%at", baseOID+".."+b.Tip)
	if err != nil {
		return time.Time{}, false
	}
	for _, line := range strings.Split(log, "\n") {
		author, at, _ := strings.Cut(line, "\x00")
		seconds, err := strconv.ParseInt(at, 10, 64)
		if err != nil || !strings.EqualFold(author, email) {
			continue
		}
		if t := time.Unix(seconds, 0); !own || t.Before(created) {
			created, own = t, true
		}
	}
	if !own {
		return time.Time{}, false
	}
	// %gd with unix dates names each entry's own time, as refs/heads/x@{1700000000};
	// %ct would be the commit's time instead.
	reflog, err := gitQuick(repo, "reflog", "show", "--date=unix", "--format=%gd", "--end-of-options", "refs/heads/"+b.Name)
	if err == nil {
		oldest := reflog[strings.LastIndex(reflog, "\n")+1:]
		if i := strings.LastIndex(oldest, "@{"); i >= 0 {
			if seconds, err := strconv.ParseInt(strings.TrimSuffix(oldest[i+2:], "}"), 10, 64); err == nil && time.Unix(seconds, 0).Before(created) {
				created = time.Unix(seconds, 0)
			}
		}
	}
	return created, true
}

// worktreeActivity fingerprints a checkout's state cheaply and reports its most
// recent change: the HEAD commit time or the newest modified file.
func worktreeActivity(repo string) (fingerprint string, latest time.Time, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Porcelain lines start with a space for unstaged changes; never trim them.
	status, err := runGit(ctx, repo, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return "", time.Time{}, err
	}
	var b strings.Builder
	b.WriteString(status)
	if out, err := gitQuick(repo, "log", "-1", "--format=%H %ct"); err == nil {
		hash, seconds, _ := strings.Cut(out, " ")
		b.WriteString("\x00" + hash)
		if n, err := strconv.ParseInt(seconds, 10, 64); err == nil {
			latest = time.Unix(n, 0)
		}
	}
	entries := strings.Split(status, "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}
		if entry[0] == 'R' || entry[0] == 'C' {
			i++ // Renames and copies are followed by their source path.
		}
		info, err := os.Lstat(filepath.Join(repo, entry[3:]))
		if err != nil {
			continue
		}
		fmt.Fprintf(&b, "\x00%d:%d", info.ModTime().UnixNano(), info.Size())
		if info.ModTime().After(latest) {
			latest = info.ModTime()
		}
	}
	return digest(b.String()), latest, nil
}
func capturePR(repo, pr string) (ReviewSnapshot, string, string, error) {
	if strings.HasPrefix(pr, "-") {
		return ReviewSnapshot{}, "", "", errors.New("invalid PR number or URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	run := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "gh", args...)
		cmd.Dir = repo
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		data, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("gh: %s: %w", strings.TrimSpace(stderr.String()), err)
		}
		return data, nil
	}
	type metadata struct{ BaseRefOid, HeadRefOid, Title, URL string }
	read := func() (metadata, error) {
		var m metadata
		data, err := run("pr", "view", pr, "--json", "baseRefOid,headRefOid,title,url")
		if err == nil {
			err = json.Unmarshal(data, &m)
		}
		return m, err
	}
	before, err := read()
	if err != nil {
		return ReviewSnapshot{}, "", "", err
	}
	if before.BaseRefOid == "" || before.HeadRefOid == "" || before.URL == "" {
		return ReviewSnapshot{}, "", "", errors.New("PR metadata is incomplete")
	}
	diff, err := run("pr", "diff", pr, "--color", "never")
	if err != nil {
		return ReviewSnapshot{}, "", "", err
	}
	after, err := read()
	if err != nil {
		return ReviewSnapshot{}, "", "", err
	}
	if before.BaseRefOid != after.BaseRefOid || before.HeadRefOid != after.HeadRefOid {
		return ReviewSnapshot{}, "", "", errors.New("PR changed while reading; retry to capture a consistent review")
	}
	snapshot := ReviewSnapshot{Diff: string(diff), Base: before.BaseRefOid, Head: before.HeadRefOid}
	// Full text needs the PR's commits locally. Aside never fetches, so a clone
	// without them keeps the diff-only view and says why.
	oldSide := contentSource{missing: "the PR's commits are not in this clone; fetch the PR branch to see whole files"}
	newSide := oldSide
	if mergeBase, err := runGit(ctx, repo, "merge-base", before.BaseRefOid, before.HeadRefOid); err == nil {
		oldSide, newSide = contentSource{rev: strings.TrimSpace(mergeBase)}, contentSource{rev: before.HeadRefOid}
	}
	snapshot, err = withContents(ctx, repo, snapshot, oldSide, newSide)
	return snapshot, before.Title, before.URL, err
}
