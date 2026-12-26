package app

import (
	"bytes"
	"context"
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

var (
	gitQuickTimeout    = 5 * time.Second
	gitActivityTimeout = 15 * time.Second
	gitCaptureTimeout  = 60 * time.Second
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
		msg := strings.TrimSpace(stderr.String())
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			if msg != "" {
				return "", fmt.Errorf("git %s timed out: %s: %w", strings.Join(args, " "), msg, context.DeadlineExceeded)
			}
			return "", fmt.Errorf("git %s timed out: %w", strings.Join(args, " "), context.DeadlineExceeded)
		}
		if msg != "" {
			return "", fmt.Errorf("git %s: %s: %w", strings.Join(args, " "), msg, err)
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(data), nil
}
func repoRoot(dir string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitQuickTimeout)
	defer cancel()
	value, err := runGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(strings.TrimSpace(value))
}

// gitDiffArgs fixes the path prefixes and blank context markers that the
// unified diff parser uses to identify files and count source lines.
func gitDiffArgs(args ...string) []string {
	return append([]string{
		"-c", "core.quotePath=false", "-c", "diff.suppressBlankEmpty=false", "-c", "diff.submodule=short",
		"diff", "--src-prefix=a/", "--dst-prefix=b/",
		"--no-ext-diff", "--no-textconv", "--no-color",
	}, args...)
}

func captureWorkingTree(repo string) (ReviewSnapshot, error) {
	snap, _, err := captureWorkingTreeSinceWithFingerprint(repo, "")
	return snap, err
}

func captureWorkingTreeWithFingerprint(repo string) (ReviewSnapshot, string, error) {
	return captureWorkingTreeSinceWithFingerprint(repo, "")
}

// captureBranchWork captures everything a worktree's branch changed since it
// forked from baseRef: commits, staged, unstaged, and untracked files.
func captureBranchWork(repo, baseRef string) (ReviewSnapshot, error) {
	snap, _, err := captureBranchWorkWithFingerprint(repo, baseRef)
	return snap, err
}

func captureBranchWorkWithFingerprint(repo, baseRef string) (ReviewSnapshot, string, error) {
	started := time.Now().UTC()
	ctx, cancel := context.WithTimeout(context.Background(), gitActivityTimeout)
	defer cancel()
	base, err := runGit(ctx, repo, "merge-base", "--end-of-options", baseRef, "HEAD")
	if err != nil {
		return ReviewSnapshot{}, "", err
	}
	snapshot, fingerprint, err := captureWorkingTreeSinceWithFingerprint(repo, strings.TrimSpace(base))
	snapshot.started = started
	return snapshot, fingerprint, err
}

// captureWorkingTreeSince compares the working tree with base, or HEAD when
// base is empty.
func captureWorkingTreeSince(repo, base string) (ReviewSnapshot, error) {
	snap, _, err := captureWorkingTreeSinceWithFingerprint(repo, base)
	return snap, err
}

func captureWorkingTreeSinceWithFingerprint(repo, base string) (ReviewSnapshot, string, error) {
	started := time.Now().UTC()
	head, err := base, error(nil)
	if head == "" {
		headCtx, headCancel := context.WithTimeout(context.Background(), gitQuickTimeout)
		head, err = runGit(headCtx, repo, "rev-parse", "--verify", "HEAD")
		headCancel()
	}
	if err != nil {
		// Empty repositories have no HEAD; compare against Git's empty tree.
		// Its ID depends on the repository's object format.
		if head, err = gitQuick(repo, "hash-object", "-t", "tree", "/dev/null"); err != nil {
			head = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
		}
	}
	head = strings.TrimSpace(head)

	// Run status before diff so the returned fingerprint conservatively reflects
	// the working tree before diff capture, and reuse the same scan for both
	// untracked discovery and activity fingerprinting (using Git's untracked cache
	// and fsmonitor instead of full-tree `git ls-files --others`).
	statusCtx, statusCancel := context.WithTimeout(context.Background(), gitCaptureTimeout)
	statusRes, err := readWorktreeStatus(statusCtx, repo, gitCaptureTimeout)
	statusCancel()
	if err != nil {
		return ReviewSnapshot{}, "", err
	}

	diffCtx, diffCancel := context.WithTimeout(context.Background(), gitCaptureTimeout)
	diff, err := runGit(diffCtx, repo, gitDiffArgs("--find-renames", head, "--")...)
	diffCancel()
	if err != nil {
		return ReviewSnapshot{}, "", err
	}

	var diffBuf strings.Builder
	diffBuf.WriteString(diff)
	for _, path := range statusRes.untracked {
		if path == "" {
			continue
		}
		full := filepath.Join(repo, path)
		info, err := os.Lstat(full)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if errors.Is(err, os.ErrPermission) {
				appendUnshownFileDiff(&diffBuf, path, "100644")
				continue
			}
			return ReviewSnapshot{}, "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			// Like Git, record where the link points and never follow it.
			target, err := os.Readlink(full)
			if err != nil {
				continue
			}
			appendUntrackedFileDiff(&diffBuf, path, "120000", []byte(target))
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		mode := "100644"
		if info.Mode()&0100 != 0 {
			mode = "100755"
		}
		if info.Size() > maxContentBytes {
			appendUnshownFileDiff(&diffBuf, path, mode)
			continue
		}
		data, err := os.ReadFile(full)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			// One unreadable file must not hide the rest of the review.
			if errors.Is(err, os.ErrPermission) {
				appendUnshownFileDiff(&diffBuf, path, mode)
				continue
			}
			return ReviewSnapshot{}, "", err
		}
		appendUntrackedFileDiff(&diffBuf, path, mode, data)
	}
	diff = diffBuf.String()

	contentsCtx, contentsCancel := context.WithTimeout(context.Background(), gitCaptureTimeout)
	defer contentsCancel()
	snapshot := ReviewSnapshot{Diff: diff, Base: head, Head: "working-tree", started: started}
	snapshot, err = withContents(contentsCtx, repo, snapshot, contentSource{rev: head}, contentSource{worktree: true})
	if err != nil {
		return ReviewSnapshot{}, "", err
	}
	return snapshot, statusRes.fingerprint, nil
}

// listSnapshotFiles resolves the full repository file list on demand when the
// user toggles all-files browsing, avoiding an eager index dump and sparse-index
// expansion on every capture.
func listSnapshotFiles(repo string, snap ReviewSnapshot) ([]string, error) {
	if repo == "" {
		return nil, nil
	}
	unique := map[string]bool{}
	var paths []string
	add := func(p string) {
		if p != "" && !unique[p] {
			unique[p] = true
			paths = append(paths, p)
		}
	}
	if snap.Head == "working-tree" {
		ctx, cancel := context.WithTimeout(context.Background(), gitCaptureTimeout)
		// The file browser only needs names. Listing tracked and untracked
		// files together avoids computing status for every modified path.
		cached, err := runGit(ctx, repo, "ls-files", "--cached", "--others", "--exclude-standard", "--sparse", "-z")
		if err != nil && ctx.Err() == nil && strings.Contains(strings.ToLower(err.Error()), "sparse") {
			// Git < 2.38 does not accept --sparse on ls-files.
			cached, err = runGit(ctx, repo, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
		}
		cancel()
		if err != nil {
			return nil, err
		}
		for _, p := range strings.Split(cached, "\x00") {
			// Skip sparse directory markers so only checked-out files appear.
			if p == "" || strings.HasSuffix(p, "/") {
				continue
			}
			add(p)
		}
		sort.Strings(paths)
		return paths, nil
	}
	rev := snapshotTree(snap)
	if rev == "" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitCaptureTimeout)
	defer cancel()
	out, err := runGit(ctx, repo, "ls-tree", "-r", "--name-only", "-z", "--end-of-options", rev)
	if err != nil {
		return nil, err
	}
	for _, p := range strings.Split(out, "\x00") {
		add(p)
	}
	sort.Strings(paths)
	return paths, nil
}

// appendUntrackedFileDiff formats a new-file unified diff in-process without
// spawning a git subprocess per untracked file.
// appendUnshownFileDiff lists an untracked file whose contents are not shown.
func appendUnshownFileDiff(b *strings.Builder, path, mode string) {
	bPath := formatDiffHeaderPath("b/", path)
	fmt.Fprintf(b, "diff --git %s %s\nnew file mode %s\nBinary files /dev/null and %s differ\n", formatDiffHeaderPath("a/", path), bPath, mode, bPath)
}

func appendUntrackedFileDiff(b *strings.Builder, path, mode string, data []byte) {
	aPath := formatDiffHeaderPath("a/", path)
	bPath := formatDiffHeaderPath("b/", path)
	fmt.Fprintf(b, "diff --git %s %s\nnew file mode %s\n", aPath, bPath, mode)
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
	started := time.Now().UTC()
	resolve := func(ref string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), gitActivityTimeout)
		defer cancel()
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
	mbCtx, mbCancel := context.WithTimeout(context.Background(), gitActivityTimeout)
	b, err = runGit(mbCtx, repo, "merge-base", b, h)
	mbCancel()
	if err != nil {
		return ReviewSnapshot{}, err
	}
	b = strings.TrimSpace(b)
	diffCtx, diffCancel := context.WithTimeout(context.Background(), gitCaptureTimeout)
	diff, err := runGit(diffCtx, repo, gitDiffArgs("--find-renames", b, h, "--")...)
	diffCancel()
	if err != nil {
		return ReviewSnapshot{}, err
	}
	contentsCtx, contentsCancel := context.WithTimeout(context.Background(), gitCaptureTimeout)
	defer contentsCancel()
	return withContents(contentsCtx, repo, ReviewSnapshot{Diff: diff, Base: b, Head: h, started: started}, contentSource{rev: b}, contentSource{rev: h})
}
func openReview(store ReviewStore, dir, base, head, pr string) (*Review, error) {
	if pr != "" && base != "" {
		return nil, errors.New("choose either PR or base, not both")
	}
	if base == "" && pr == "" && head != "" && head != "HEAD" {
		return nil, errors.New("head requires a base ref")
	}
	if pr != "" {
		return openPRReview(store, dir, pr)
	}
	repo, err := repoRoot(dir)
	if err != nil {
		return nil, err
	}
	if base != "" {
		if head == "" {
			head = "HEAD"
		}
		return retryCapture(func() (*Review, error) {
			snapshot, err := captureRange(repo, base, head)
			if err != nil {
				return nil, err
			}
			return store.Open(repo, base+" → "+head, "range:"+base+"..."+head, snapshot)
		})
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
	r, _, err := openLiveReviewWithFingerprint(store, repo, source)
	return r, err
}

func openLiveReviewWithFingerprint(store ReviewStore, repo, source string) (*Review, string, error) {
	var fingerprint string
	r, err := retryCapture(func() (*Review, error) {
		r, fp, err := captureLiveReview(store, repo, source)
		fingerprint = fp
		return r, err
	})
	return r, fingerprint, err
}

func captureLiveReview(store ReviewStore, repo, source string) (*Review, string, error) {
	if branch, base, ok := parseRefSource(source); ok {
		snapshot, err := captureRange(repo, base, "refs/heads/"+branch)
		if err != nil {
			return nil, "", err
		}
		r, err := store.Open(repo, filepath.Base(repo)+" · "+branch+" since "+base, source, snapshot)
		return r, snapshot.Base + ".." + snapshot.Head, err
	}
	if base, ok := strings.CutPrefix(source, "branch:"); ok {
		snapshot, fingerprint, err := captureBranchWorkWithFingerprint(repo, base)
		if err != nil {
			return nil, "", err
		}
		title := filepath.Base(repo) + " · Changes since " + base
		if branch := currentBranch(repo); branch != "" {
			title = filepath.Base(repo) + " · " + branch + " since " + base
		}
		r, err := store.Open(repo, title, source, snapshot)
		return r, fingerprint, err
	}
	snapshot, fingerprint, err := captureWorkingTreeWithFingerprint(repo)
	if err != nil {
		return nil, "", err
	}
	r, err := store.Open(repo, filepath.Base(repo)+" · Working changes", "worktree", snapshot)
	return r, fingerprint, err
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
	ctx, cancel := context.WithTimeout(context.Background(), gitQuickTimeout)
	defer cancel()
	out, err := runGit(ctx, repo, args...)
	return strings.TrimSpace(out), err
}

// remoteBranchHeads checks local tracking refs only. Name the exact refs
// instead of listing every remote branch in a large clone.
func remoteBranchHeads(repo string, branches []string) map[string]string {
	const prefix = "refs/remotes/origin/"
	heads := make(map[string]string)
	if len(branches) == 1 {
		branch := branches[0]
		heads[branch], _ = gitQuick(repo, "rev-parse", "--verify", "--quiet", prefix+branch)
		return heads
	}
	for len(branches) > 0 {
		args := []string{"for-each-ref", "--format=%(refname)%00%(objectname)", "--"}
		// Leave space in the Windows command line for the executable and flags.
		for size := 0; len(branches) > 0 && size < 24000; {
			ref := prefix + branches[0]
			branches = branches[1:]
			args = append(args, ref)
			size += len(ref) + 1
		}
		out, err := gitQuick(repo, args...)
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(out, "\n") {
			ref, sha, ok := strings.Cut(line, "\x00")
			if ok && strings.HasPrefix(ref, prefix) {
				heads[strings.TrimPrefix(ref, prefix)] = sha
			}
		}
	}
	return heads
}

// listWorktrees reads the family containing repo. The main worktree is first;
// a bare repository has no main checkout and is omitted.
func listWorktrees(repo string) ([]Worktree, error) {
	out, err := gitQuick(repo, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	worktrees := parseWorktreeList(out)
	// For a submodule or a separate Git directory, Git names the Git directory
	// as the main worktree. Use the checkout, which is where reviews live.
	if len(worktrees) > 0 && worktrees[0].Main {
		if _, err := os.Lstat(filepath.Join(worktrees[0].Path, ".git")); errors.Is(err, os.ErrNotExist) {
			if root, ok := mainCheckout(repo); ok {
				worktrees[0].Path = root
			}
		}
	}
	return worktrees, nil
}

// mainCheckout is repo's root when repo is its family's main checkout.
func mainCheckout(repo string) (string, bool) {
	gitDir, err := gitQuick(repo, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", false
	}
	common, err := gitCommonDir(repo)
	if err != nil {
		return "", false
	}
	dir, err := filepath.EvalSymlinks(strings.TrimSpace(gitDir))
	if err != nil || dir != common {
		return "", false
	}
	root, err := repoRoot(repo)
	return root, err == nil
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

type worktreeStatusResult struct {
	untracked   []string
	fingerprint string
	latest      time.Time
}

// expandUntrackedDirs expands only the untracked directories reported by
// `git status --untracked-files=normal`, avoiding a full-repository walk.
func expandUntrackedDirs(repo string, dirs []string, timeout time.Duration) ([]string, error) {
	const maxChunkDirs = 256
	const maxChunkBytes = 32 * 1024
	var out []string
	for start := 0; start < len(dirs); {
		end, size := start, 0
		for end < len(dirs) && end-start < maxChunkDirs {
			if end > start && size+len(dirs[end])+1 > maxChunkBytes {
				break
			}
			size += len(dirs[end]) + 1
			end++
		}
		chunkCtx, cancel := context.WithTimeout(context.Background(), timeout)
		args := make([]string, 0, 6+(end-start))
		args = append(args, "--literal-pathspecs", "ls-files", "--others", "--exclude-standard", "-z", "--")
		args = append(args, dirs[start:end]...)
		raw, err := runGit(chunkCtx, repo, args...)
		cancel()
		if err != nil {
			return nil, err
		}
		for _, p := range strings.Split(raw, "\x00") {
			if p != "" {
				out = append(out, p)
			}
		}
		start = end
	}
	return out, nil
}

// readWorktreeStatus inspects the checkout with `git status --untracked-files=normal`
// so Git can reuse its untracked cache, fsmonitor daemon, and sparse index.
func readWorktreeStatus(ctx context.Context, repo string, expandTimeout time.Duration) (worktreeStatusResult, error) {
	// Porcelain lines start with a space for unstaged changes; never trim them.
	status, err := runGit(ctx, repo, "status", "--porcelain=v1", "-z", "--untracked-files=normal", "--no-renames", "--ignore-submodules=dirty")
	if err != nil {
		return worktreeStatusResult{}, err
	}
	var trackedPaths []string
	var untrackedFiles []string
	var untrackedDirs []string
	entries := strings.Split(status, "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}
		x, y, path := entry[0], entry[1], entry[3:]
		if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
			i++ // Renames and copies are followed by their source path.
		}
		if x == '?' && y == '?' {
			if strings.HasSuffix(path, "/") {
				untrackedDirs = append(untrackedDirs, path)
			} else {
				untrackedFiles = append(untrackedFiles, path)
			}
			continue
		}
		trackedPaths = append(trackedPaths, path)
		// Git does not report a new directory that took a deleted file's place.
		if y == 'D' {
			if info, err := os.Lstat(filepath.Join(repo, path)); err == nil && info.IsDir() {
				untrackedDirs = append(untrackedDirs, path+"/")
			}
		}
	}
	if len(untrackedDirs) > 0 {
		expanded, err := expandUntrackedDirs(repo, untrackedDirs, expandTimeout)
		if err != nil {
			return worktreeStatusResult{}, err
		}
		untrackedFiles = append(untrackedFiles, expanded...)
	}
	sort.Strings(untrackedFiles)

	var b strings.Builder
	var latest time.Time
	b.WriteString(status)
	if out, err := gitQuick(repo, "log", "-1", "--format=%H %ct"); err == nil {
		hash, seconds, _ := strings.Cut(out, " ")
		b.WriteString("\x00" + hash)
		if n, err := strconv.ParseInt(seconds, 10, 64); err == nil {
			latest = time.Unix(n, 0)
		}
	}
	statPath := func(path string) {
		info, err := os.Lstat(filepath.Join(repo, path))
		if err != nil {
			return
		}
		fmt.Fprintf(&b, "\x00%d:%d", info.ModTime().UnixNano(), info.Size())
		if info.ModTime().After(latest) {
			latest = info.ModTime()
		}
	}
	for _, path := range trackedPaths {
		statPath(path)
	}
	for _, path := range untrackedFiles {
		b.WriteByte('\x00')
		b.WriteString(path)
		statPath(path)
	}
	return worktreeStatusResult{
		untracked:   untrackedFiles,
		fingerprint: digest(b.String()),
		latest:      latest,
	}, nil
}

// worktreeActivity fingerprints a checkout's state cheaply and reports its most
// recent change: the HEAD commit time or the newest modified file.
func worktreeActivity(repo string) (fingerprint string, latest time.Time, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitActivityTimeout)
	defer cancel()
	res, err := readWorktreeStatus(ctx, repo, gitActivityTimeout)
	if err != nil {
		return "", time.Time{}, err
	}
	return res.fingerprint, res.latest, nil
}
