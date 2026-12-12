package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// PRMeta identifies a GitHub pull request captured in a Review.
type PRMeta struct {
	Owner   string `json:"owner,omitempty"`
	Repo    string `json:"repo,omitempty"`
	Number  int    `json:"number,omitempty"`
	URL     string `json:"url"`
	BaseRef string `json:"base_ref,omitempty"`
	HeadRef string `json:"head_ref,omitempty"`
	State   string `json:"state,omitempty"`
	Draft   bool   `json:"draft,omitempty"`
}

// IsPR reports whether r tracks a GitHub pull request.
func (r *Review) IsPR() bool {
	if r == nil {
		return false
	}
	return r.PR != nil || isPRSource(r.Source)
}

type parsedPRURL struct {
	Host   string
	Owner  string
	Repo   string
	Number int
	URL    string // Canonical https://<host>/<owner>/<repo>/pull/<number>.
}

// parsePRURL parses a GitHub pull request URL, ignoring trailing subpaths
// (/files, /commits, /checks), query parameters, and fragments.
func parsePRURL(raw string) (parsedPRURL, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return parsedPRURL{}, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 4 || parts[2] != "pull" {
		return parsedPRURL{}, false
	}
	owner, repo := parts[0], parts[1]
	number, err := strconv.Atoi(parts[3])
	if owner == "" || repo == "" || err != nil || number <= 0 {
		return parsedPRURL{}, false
	}
	host := strings.ToLower(u.Host)
	canonical := fmt.Sprintf("%s://%s/%s/%s/pull/%d", strings.ToLower(u.Scheme), host, owner, repo, number)
	return parsedPRURL{
		Host:   host,
		Owner:  owner,
		Repo:   repo,
		Number: number,
		URL:    canonical,
	}, true
}

func isPRURL(raw string) bool {
	_, ok := parsePRURL(raw)
	return ok
}

func isPRSource(source string) bool {
	_, ok := parsePRURL(source)
	return ok
}

// parsePRNumber parses a PR number such as "42" or "#42".
func parsePRNumber(raw string) (int, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if s == "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// prReviewID keys a PR review on its canonical URL so every worktree and
// checkout of the repository shares one review and comment history.
func prReviewID(canonicalURL string) string {
	return digest("pr\x00" + strings.ToLower(strings.TrimSpace(canonicalURL)))
}

// parseGitRemoteRepo extracts lowercased host, owner, and repository name from
// HTTPS, SSH, or SCP-style Git remote URLs.
func parseGitRemoteRepo(raw string) (host, owner, repo string, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", "", false
	}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return "", "", "", false
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) < 2 {
			return "", "", "", false
		}
		owner, repo = parts[0], strings.TrimSuffix(parts[1], ".git")
		if owner == "" || repo == "" {
			return "", "", "", false
		}
		return strings.ToLower(u.Hostname()), strings.ToLower(owner), strings.ToLower(repo), true
	}
	// SCP-like syntax: git@github.com:owner/repo.git
	at := strings.IndexByte(raw, '@')
	colon := strings.IndexByte(raw, ':')
	if colon <= 0 || (at >= 0 && colon < at) {
		return "", "", "", false
	}
	host = raw[:colon]
	if at >= 0 {
		host = raw[at+1 : colon]
	}
	path := strings.Trim(raw[colon+1:], "/")
	parts := strings.Split(path, "/")
	if host == "" || len(parts) < 2 {
		return "", "", "", false
	}
	owner, repo = parts[0], strings.TrimSuffix(parts[1], ".git")
	if owner == "" || repo == "" {
		return "", "", "", false
	}
	return strings.ToLower(host), strings.ToLower(owner), strings.ToLower(repo), true
}

func repoMatchesRemote(repo, host, owner, name string) bool {
	if repo == "" || owner == "" || name == "" {
		return false
	}
	out, err := gitQuick(repo, "remote", "-v")
	if err != nil {
		return false
	}
	wantHost := strings.ToLower(host)
	wantOwner := strings.ToLower(owner)
	wantName := strings.ToLower(name)
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		h, o, r, ok := parseGitRemoteRepo(fields[1])
		if !ok {
			continue
		}
		if (wantHost == "" || h == wantHost) && o == wantOwner && r == wantName {
			return true
		}
	}
	return false
}

func repoMatchesPR(repo string, pr *PRMeta) bool {
	if repo == "" || pr == nil {
		return false
	}
	host := ""
	if parsed, ok := parsePRURL(pr.URL); ok {
		host = parsed.Host
	}
	return repoMatchesRemote(repo, host, pr.Owner, pr.Repo)
}

// canonicalPRRepo maps a linked worktree to its permanent main checkout when
// one exists, so a PR review's local repository path survives worktree removal.
func canonicalPRRepo(repo string) string {
	if repo == "" {
		return ""
	}
	if root, err := repoRoot(repo); err == nil {
		repo = root
	}
	worktrees, err := listWorktrees(repo)
	if err != nil {
		return repo
	}
	for _, w := range worktrees {
		if w.Main && !w.Prunable {
			return w.Path
		}
	}
	return repo
}

// sameRepoFamily reports whether a and b are the same checkout or linked
// worktrees sharing one Git common directory.
func sameRepoFamily(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	dirA, errA := gitCommonDir(a)
	dirB, errB := gitCommonDir(b)
	return errA == nil && errB == nil && dirA == dirB
}

// reviewAccessibleFrom enforces repository scoping for CLI, MCP, and wait
// operations. Worktree reviews stay scoped to their own checkout; PR reviews
// are shared across every worktree in the same repository family.
func reviewAccessibleFrom(r *Review, repo string) bool {
	if r == nil {
		return false
	}
	if r.Repo == repo {
		return true
	}
	if !r.IsPR() {
		return false
	}
	if r.Repo != "" {
		return sameRepoFamily(r.Repo, repo)
	}
	return repo == "" || repoMatchesPR(repo, r.PR)
}

// resolvePRRepo picks the local checkout matching pr. A full PR URL matches
// dir only when dir's remotes match that owner/repo, then falls back to known
// repositories in the store, an existing review's attached repo (e.g. a fork
// clone), or "" (diff-only) if no local clone exists.
func resolvePRRepo(store ReviewStore, dir, pr string) (string, error) {
	if parsed, ok := parsePRURL(pr); ok {
		if dir != "" {
			if root, err := repoRoot(dir); err == nil && repoMatchesRemote(root, parsed.Host, parsed.Owner, parsed.Repo) {
				return canonicalPRRepo(root), nil
			}
		}
		if matched := findKnownRepoForPR(store, parsed.Host, parsed.Owner, parsed.Repo); matched != "" {
			return canonicalPRRepo(matched), nil
		}
		if existing, err := store.Read(prReviewID(parsed.URL)); err == nil && existing.Repo != "" {
			if info, err := os.Stat(existing.Repo); err == nil && info.IsDir() {
				return canonicalPRRepo(existing.Repo), nil
			}
		}
		return "", nil
	}
	root, err := repoRoot(dir)
	if err != nil {
		return "", err
	}
	return canonicalPRRepo(root), nil
}

func findKnownRepoForPR(store ReviewStore, host, owner, name string) string {
	reviews, err := store.List("")
	if err != nil {
		return ""
	}
	checked := map[string]bool{}
	for _, r := range reviews {
		if r.Repo == "" {
			continue
		}
		if _, err := os.Stat(r.Repo); err != nil {
			continue
		}
		family, err := gitCommonDir(r.Repo)
		if err != nil {
			family = r.Repo
		}
		if checked[family] {
			continue
		}
		checked[family] = true
		if repoMatchesRemote(r.Repo, host, owner, name) {
			return r.Repo
		}
	}
	return ""
}

// findCachedPR returns a previously captured PR review from the store so the
// UI can render immediately and refresh in the background.
func findCachedPR(store ReviewStore, dir, pr string) *Review {
	if parsed, ok := parsePRURL(pr); ok {
		if r, err := store.Read(prReviewID(parsed.URL)); err == nil {
			return r
		}
		return nil
	}
	num, ok := parsePRNumber(pr)
	if !ok || os.Getenv("GH_REPO") != "" {
		return nil
	}
	root, err := repoRoot(dir)
	if err != nil {
		return nil
	}
	// Only reuse a numeric lookup when every remote identifies the same
	// repository. Otherwise let gh resolve its default, even if only one
	// matching number happens to be cached.
	remotes, err := gitQuick(root, "remote", "-v")
	if err != nil {
		return nil
	}
	var target string
	for _, line := range strings.Split(strings.TrimSpace(remotes), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return nil
		}
		host, owner, repo, ok := parseGitRemoteRepo(fields[1])
		if !ok || (os.Getenv("GH_HOST") != "" && !strings.EqualFold(host, os.Getenv("GH_HOST"))) {
			return nil
		}
		url := fmt.Sprintf("https://%s/%s/%s/pull/%d", host, owner, repo, num)
		if target != "" && target != url {
			return nil
		}
		target = url
	}
	r, err := store.Read(prReviewID(target))
	if err != nil || !reviewAccessibleFrom(r, root) {
		return nil
	}
	// gh can be configured to target an upstream repository even when
	// only the fork has a Git remote.
	if resolved, err := gitQuick(root, "config", "--get-regexp", `^remote\..*\.gh-resolved$`); err == nil {
		for _, setting := range strings.Split(strings.TrimSpace(resolved), "\n") {
			if !strings.HasSuffix(setting, " base") {
				return nil
			}
		}
	}
	return r
}

func openPRReview(store ReviewStore, dir, pr string) (*Review, error) {
	repo, err := resolvePRRepo(store, dir, pr)
	if err != nil {
		return nil, err
	}
	return capturePRReview(store, repo, pr)
}

func refreshPRReview(store ReviewStore, existingRepo, pr string) (*Review, error) {
	repo := existingRepo
	if repo != "" {
		if info, err := os.Stat(repo); err != nil || !info.IsDir() {
			repo = ""
		}
	}
	if repo == "" {
		return openPRReview(store, "", pr)
	}
	return capturePRReview(store, repo, pr)
}

func capturePRReview(store ReviewStore, repo, pr string) (*Review, error) {
	return retryCapture(func() (*Review, error) {
		snapshot, title, meta, err := capturePR(repo, pr)
		if err != nil {
			return nil, err
		}
		return store.OpenPR(repo, title, meta, snapshot)
	})
}

func capturePR(repo, pr string) (ReviewSnapshot, string, PRMeta, error) {
	started := time.Now().UTC()
	prArg := strings.TrimSpace(pr)
	if prArg == "" || strings.HasPrefix(prArg, "-") {
		return ReviewSnapshot{}, "", PRMeta{}, errors.New("invalid PR number or URL")
	}
	if parsed, ok := parsePRURL(prArg); ok {
		prArg = parsed.URL
	} else if num, ok := parsePRNumber(prArg); ok {
		prArg = strconv.Itoa(num)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	runDir := repo
	if runDir == "" {
		runDir = os.TempDir()
	}
	run := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "gh", args...)
		cmd.Dir = runDir
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		data, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("gh: %s: %w", strings.TrimSpace(stderr.String()), err)
		}
		return data, nil
	}
	type metadata struct {
		Number      int    `json:"number"`
		BaseRefOid  string `json:"baseRefOid"`
		HeadRefOid  string `json:"headRefOid"`
		BaseRefName string `json:"baseRefName"`
		HeadRefName string `json:"headRefName"`
		Title       string `json:"title"`
		URL         string `json:"url"`
		State       string `json:"state"`
		IsDraft     bool   `json:"isDraft"`
	}
	read := func() (metadata, error) {
		var m metadata
		data, err := run("pr", "view", prArg, "--json", "number,baseRefOid,headRefOid,baseRefName,headRefName,title,url,state,isDraft")
		if err == nil {
			err = json.Unmarshal(data, &m)
		}
		return m, err
	}
	before, err := read()
	if err != nil {
		return ReviewSnapshot{}, "", PRMeta{}, err
	}
	if before.BaseRefOid == "" || before.HeadRefOid == "" || before.URL == "" {
		return ReviewSnapshot{}, "", PRMeta{}, errors.New("PR metadata is incomplete")
	}
	meta := PRMeta{
		Number:  before.Number,
		URL:     before.URL,
		BaseRef: before.BaseRefName,
		HeadRef: before.HeadRefName,
		State:   before.State,
		Draft:   before.IsDraft,
	}
	if parsed, ok := parsePRURL(before.URL); ok {
		meta.Owner = parsed.Owner
		meta.Repo = parsed.Repo
		if meta.Number == 0 {
			meta.Number = parsed.Number
		}
		meta.URL = parsed.URL
	}
	// Fast local path: when both commits are already in the local Git object
	// store, compute merge-base and diff locally. That avoids gh pr diff,
	// avoids a second gh pr view race check, bypasses GitHub's diff size cap,
	// and guarantees full file text for context expansion and comparisons.
	if repo != "" {
		if mergeBase, err := runGit(ctx, repo, "merge-base", "--end-of-options", before.BaseRefOid, before.HeadRefOid); err == nil {
			mb := strings.TrimSpace(mergeBase)
			if diff, err := runGit(ctx, repo, gitDiffArgs("--find-renames", mb, before.HeadRefOid, "--")...); err == nil {
				snapshot := ReviewSnapshot{Diff: diff, Base: before.BaseRefOid, MergeBase: mb, Head: before.HeadRefOid, started: started}
				snapshot, err = withContents(ctx, repo, snapshot, contentSource{rev: mb}, contentSource{rev: before.HeadRefOid})
				return snapshot, before.Title, meta, err
			}
		}
	}
	diff, err := run("pr", "diff", prArg, "--color", "never")
	if err != nil {
		return ReviewSnapshot{}, "", PRMeta{}, err
	}
	after, err := read()
	if err != nil {
		return ReviewSnapshot{}, "", PRMeta{}, err
	}
	if before.BaseRefOid != after.BaseRefOid || before.HeadRefOid != after.HeadRefOid {
		return ReviewSnapshot{}, "", PRMeta{}, errors.New("PR changed while reading; retry to capture a consistent review")
	}
	snapshot := ReviewSnapshot{Diff: string(diff), Base: before.BaseRefOid, Head: before.HeadRefOid, started: started}
	missing := "the PR's commits are not in this clone; fetch the PR branch to see whole files"
	if repo == "" {
		missing = "no local clone matched this PR; open from a clone with its commits to see whole files"
	}
	oldSide := contentSource{missing: missing}
	newSide := oldSide
	if repo != "" {
		if mergeBase, err := runGit(ctx, repo, "merge-base", "--end-of-options", before.BaseRefOid, before.HeadRefOid); err == nil {
			snapshot.MergeBase = strings.TrimSpace(mergeBase)
			oldSide, newSide = contentSource{rev: snapshot.MergeBase}, contentSource{rev: before.HeadRefOid}
		}
	}
	snapshot, err = withContents(ctx, repo, snapshot, oldSide, newSide)
	return snapshot, before.Title, meta, err
}

func prDisplayTitle(r *Review) string {
	if r == nil {
		return ""
	}
	if r.PR != nil && r.PR.Number > 0 {
		return fmt.Sprintf("PR #%d", r.PR.Number)
	}
	if r.Title != "" {
		return r.Title
	}
	return "PR"
}
