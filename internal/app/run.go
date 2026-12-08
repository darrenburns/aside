package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/adrg/xdg"
	t "github.com/darrenburns/terma"
)

var version = "dev"

// Main runs the aside command line and exits with a non-zero status on failure.
func Main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "aside:", err)
		code := 1
		var exit exitError
		if errors.As(err, &exit) {
			code = exit.code
		}
		os.Exit(code)
	}
}

// exitError carries a distinct process status, such as a wait timeout.
type exitError struct {
	code int
	err  error
}

func (e exitError) Error() string { return e.err.Error() }
func (e exitError) Unwrap() error { return e.err }
func run(args []string, in io.Reader, out, errOut io.Writer) error {
	store := defaultReviewStore()
	if len(args) > 0 && args[0] == "review" {
		return runReviewCLI(store, args[1:], in, out, errOut)
	}
	if len(args) > 0 && args[0] == "mcp" {
		flags := flag.NewFlagSet("aside mcp", flag.ContinueOnError)
		flags.SetOutput(errOut)
		repo := flags.String("repo", "", "bind the server to this repository and its worktrees (default: any repository the agent names)")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		scope := mcpScope{bound: *repo != ""}
		if scope.bound {
			root, err := repoRoot(*repo)
			if err != nil {
				return err
			}
			scope.repo = root
		} else if root, err := repoRoot("."); err == nil {
			scope.repo = root
		}
		return serveMCP(context.Background(), store, scope)
	}
	flags := flag.NewFlagSet("aside", flag.ContinueOnError)
	flags.SetOutput(errOut)
	repo := flags.String("repo", ".", "repository to browse (read only)")
	reviewID := flags.String("review", "", "open a saved review ID")
	base := flags.String("base", "", "compare the merge-base of this ref with --head")
	head := flags.String("head", "HEAD", "head ref for --base")
	pr := flags.String("pr", "", "load a PR number or URL using gh (no checkout)")
	sidebar := flags.Bool("sidebar", true, "show the file sidebar")
	symbols := flags.Bool("show-symbols", true, "show +/- change signs")
	wrap := flags.Bool("wrap", true, "wrap long code lines")
	ignoreWhitespace := flags.Bool("w", false, "ignore whitespace changes")
	ignoreWhitespaceLong := flags.Bool("ignore-whitespace", false, "ignore whitespace changes")
	view := flags.String("view", "unified", "unified or split")
	intraline := flags.String("intraline-style", "background", "background, underline, or off")
	theme := flags.String("theme", t.ThemeNameObsidianTide, "theme name")
	config := flags.String("config", "", "configuration file")
	noConfig := flags.Bool("no-config", false, "ignore configuration")
	all := flags.Bool("all-files", false, "show all tracked and unignored files")
	openUnread := flags.Bool("open-unread", true, "without --repo, start in the review with the newest unread agent comment")
	showVersion := flags.Bool("version", false, "print version")
	flags.Usage = func() {
		fmt.Fprintln(errOut, "Aside — a read-only diff browser with inline review feedback.\n\nUsage: aside [options]\n       aside review <open|list|read|publish|feedback|wait|reply|status> [options]\n       aside mcp [--repo path]\n\nKeys: ctrl+p commands, ctrl+r switch, t themes, j/k hunks, enter line cursor, c comment,\n      f submit/copy feedback, [/] comments, e reply or edit a draft,\n      x resolve or discard a draft, v layout, w wrap, b sidebar, i intraline,\n      y copy code/path, m seen, M clear seen, / filter, a all/changed files,\n      r refresh, z whole file, s compare with the previous snapshot, q quit.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if *showVersion {
		fmt.Fprintf(out, "Aside %s\n", version)
		return nil
	}
	cfg, err := loadStartupConfig(xdg.ConfigHome, *config, *noConfig)
	if err != nil {
		return err
	}
	explicit := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	ignoreWS := *ignoreWhitespace || *ignoreWhitespaceLong
	values := applyStartupConfig(startupFlagValues{ViewMode: *view, ThemeName: *theme, IntralineStyle: *intraline, SidebarVisible: *sidebar, ShowSymbols: *symbols, Wrap: *wrap, IgnoreWhitespace: ignoreWS, OpenUnread: *openUnread}, cfg, explicit)
	initial, err := startupInitialStateFromFlags(values.ViewMode, values.ThemeName, values.IntralineStyle)
	if err != nil {
		return err
	}
	initial.HideSidebar, initial.HideChangeSigns, initial.NoWrap, initial.IgnoreWhitespace = !values.SidebarVisible, !values.ShowSymbols, !values.Wrap, values.IgnoreWhitespace
	var review *Review
	fingerprint, jumped := "", ""
	refreshCachedPR := false
	seeds := []string{}
	if *reviewID != "" {
		review, err = store.Read(*reviewID)
	} else {
		root, rootErr := repoRoot(*repo)
		if rootErr == nil {
			seeds = append(seeds, root)
		}
		// With nothing named, start where an agent is waiting on you.
		if values.OpenUnread && !explicit["repo"] && *base == "" && *pr == "" {
			review, fingerprint, jumped = openNewestUnread(store)
		}
		if review == nil && *pr != "" && *base == "" {
			// Render an already-captured PR immediately, then refresh in the background.
			if cached := findCachedPR(store, *repo, *pr); cached != nil {
				review = cached
				fingerprint = cached.Snapshots[cached.Current].Head
				refreshCachedPR = true
			}
		}
		if review == nil {
			if rootErr == nil && *base == "" && *pr == "" {
				fingerprint, _, _ = worktreeActivity(root)
			}
			review, err = openReview(store, *repo, *base, *head, *pr)
			if err == nil && review.IsPR() {
				fingerprint = review.Snapshots[review.Current].Head
			}
		}
	}
	if err != nil {
		return err
	}
	t.SetTheme(initial.ThemeName)
	app := NewAside(store, review, initial)
	if resolvedCfg := resolveStartupConfigPath(xdg.ConfigHome, *config, false); resolvedCfg.Path != "" {
		app.configPath = resolvedCfg.Path
	}
	if *all {
		app.allFiles.Set(true)
		app.rebuildFiles()
	}
	app.revealUnread(store.SeenRevisions()[review.ID])
	app.markRead()
	if jumped != "" {
		app.status.Set(jumped)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	app.captured = fingerprint
	app.async = true
	app.Watch(ctx)
	if refreshCachedPR {
		app.refreshPR(true)
	}
	// Start in the diff so j/k move between hunks straight away.
	t.RequestFocus(viewerScrollID)
	if review.Repo != "" {
		seeds = append(seeds, review.Repo)
	}
	app.WatchWorktrees(ctx, seeds)
	go func() { <-ctx.Done(); t.Quit() }()
	return t.Run(app)
}

type ReviewRequest struct {
	Repo        string            `json:"repo,omitempty" jsonschema:"absolute path of your working directory (a checkout or worktree); defaults to the server's repository"`
	ID          string            `json:"id,omitempty" jsonschema:"review ID; read, feedback and wait default to this checkout's review with the newest pending feedback"`
	Base        string            `json:"base,omitempty"`
	Head        string            `json:"head,omitempty"`
	PR          string            `json:"pr,omitempty"`
	Author      string            `json:"author,omitempty"`
	Annotations []AnnotationInput `json:"annotations,omitempty"`
	Thread      string            `json:"thread,omitempty"`
	Body        string            `json:"body,omitempty"`
	Status      string            `json:"status,omitempty"`
	Since       int               `json:"since,omitempty"`
	// Snapshot selects which snapshot's diff a read includes.
	Snapshot string `json:"snapshot,omitempty" jsonschema:"read: the snapshot whose diff to include; defaults to the current one"`
	// Timeout bounds an MCP wait, in seconds.
	Timeout int `json:"timeout,omitempty"`
}

func reviewOperation(store ReviewStore, repo, operation string, input ReviewRequest) (any, error) {
	switch operation {
	case "open":
		r, err := openReview(store, repo, input.Base, input.Head, input.PR)
		if err != nil {
			return nil, err
		}
		return agentReview(store, r, "", true)
	case "list":
		reviews, err := store.List(repo)
		if err != nil {
			return nil, err
		}
		return summarizeReviews(reviews), nil
	case "read", "feedback":
		id, err := resolveReviewID(store, repo, input.ID)
		if err != nil {
			return nil, err
		}
		input.ID = id
	case "publish", "reply", "status":
		if input.ID == "" {
			return nil, errors.New("pass id: the review ID")
		}
	default:
		return nil, fmt.Errorf("unknown review operation %q", operation)
	}
	r, err := store.Read(input.ID)
	if err != nil {
		return nil, err
	}
	if !reviewAccessibleFrom(r, repo) {
		return nil, fmt.Errorf("review belongs to a different repository")
	}
	if operation == "reply" || operation == "status" {
		found := false
		for _, thread := range r.Threads {
			if thread.ID == input.Thread && thread.Submitted {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("submitted thread not found")
		}
	}
	if input.Author == "" {
		input.Author = "agent"
	}
	switch operation {
	case "read":
		return agentReview(store, r, input.Snapshot, true)
	case "feedback":
		if input.Since < 0 {
			return nil, fmt.Errorf("since must be nonnegative")
		}
		threads := []ReviewThread{}
		for _, thread := range r.Threads {
			if thread.Submitted && thread.Revision > input.Since && thread.Status != "resolved" {
				threads = append(threads, thread)
			}
		}
		return FeedbackResult{ID: r.ID, Revision: r.Revision, Threads: threads, Markdown: feedbackMarkdown(r, input.Since)}, nil
	case "publish":
		r, err = store.Publish(input.ID, input.Author, input.Annotations, true)
	case "reply":
		r, err = store.Reply(input.ID, input.Thread, input.Author, input.Body)
	case "status":
		r, err = store.SetStatus(input.ID, input.Thread, input.Status, input.Author)
	}
	if err != nil {
		return nil, err
	}
	// Writes answer with the saved threads; the agent already has the diff.
	return agentReview(store, r, "", false)
}
func runReviewCLI(store ReviewStore, args []string, in io.Reader, out, errOut io.Writer) error {
	const usage = "usage: aside review <open|list|read|publish|feedback|wait|reply|status> [options]\n       aside review <operation> -h lists an operation's options"
	if len(args) == 0 {
		return errors.New(usage)
	}
	op := args[0]
	switch op {
	case "help", "-h", "-help", "--help":
		_, err := fmt.Fprintln(out, usage)
		return err
	case "open", "list", "read", "publish", "feedback", "wait", "reply", "status":
	default:
		return fmt.Errorf("unknown review operation %q\n%s", op, usage)
	}
	flags := flag.NewFlagSet("aside review "+op, flag.ContinueOnError)
	flags.SetOutput(errOut)
	var req ReviewRequest
	flags.StringVar(&req.ID, "id", "", "review ID")
	flags.StringVar(&req.Base, "base", "", "base ref")
	flags.StringVar(&req.Head, "head", "HEAD", "head ref")
	flags.StringVar(&req.PR, "pr", "", "PR number or URL")
	flags.StringVar(&req.Author, "author", "agent", "comment author")
	flags.StringVar(&req.Thread, "thread", "", "thread ID")
	flags.StringVar(&req.Body, "body", "", "reply body")
	bodyFile := flags.String("body-file", "", "reply: read the body from this file (- reads stdin), keeping Markdown free of shell quoting")
	flags.StringVar(&req.Snapshot, "snapshot", "", "read: the snapshot whose diff to include (default: current)")
	flags.StringVar(&req.Status, "status", "addressed", "open, addressed, or resolved")
	flags.IntVar(&req.Since, "since", 0, "feedback revision cursor")
	timeout := flags.Duration("timeout", 30*time.Minute, "wait: give up after this long (0 waits indefinitely)")
	repo := flags.String("repo", ".", "repository")
	input := flags.String("input", "-", "JSON request file for publish (- reads stdin)")
	format := flags.String("format", "json", "json or markdown (feedback and wait)")
	if err := flags.Parse(args[1:]); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if *bodyFile != "" {
		if req.Body != "" {
			return errors.New("pass --body or --body-file, not both")
		}
		var data []byte
		var err error
		if *bodyFile == "-" {
			data, err = io.ReadAll(io.LimitReader(in, 2*1024*1024))
		} else {
			data, err = os.ReadFile(*bodyFile)
		}
		if err != nil {
			return err
		}
		req.Body = string(data)
	}
	if op == "publish" {
		reader := in
		if *input != "-" {
			f, err := os.Open(*input)
			if err != nil {
				return err
			}
			defer f.Close()
			reader = f
		}
		decoder := json.NewDecoder(io.LimitReader(reader, 2*1024*1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil {
			return err
		}
		var extra any
		if err := decoder.Decode(&extra); err != io.EOF {
			return fmt.Errorf("expected one JSON request")
		}
	}
	repoExplicit := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "repo" {
			repoExplicit = true
		}
	})
	root, err := repoRoot(*repo)
	if err != nil {
		// PR URLs and repo-less PR reviews can be used outside a local checkout.
		allowNoRepo := false
		if !repoExplicit {
			if op == "open" && req.PR != "" && isPRURL(req.PR) {
				allowNoRepo = true
			} else if req.ID != "" && op != "open" && op != "list" {
				if existing, readErr := store.Read(req.ID); readErr == nil && existing.IsPR() && existing.Repo == "" {
					allowNoRepo = true
				}
			}
		}
		if !allowNoRepo {
			return err
		}
		root = ""
	}
	if req.Since < 0 {
		return fmt.Errorf("since must be nonnegative")
	}
	if op == "wait" {
		if req.ID, err = resolveReviewID(store, root, req.ID); err != nil {
			return err
		}
		return runWaitCLI(store, root, req, *timeout, *format, out)
	}
	if *format == "markdown" {
		if op != "feedback" {
			return fmt.Errorf("markdown is only available for feedback and wait")
		}
		if req.ID, err = resolveReviewID(store, root, req.ID); err != nil {
			return err
		}
		r, err := store.Read(req.ID)
		if err != nil {
			return err
		}
		if !reviewAccessibleFrom(r, root) {
			return fmt.Errorf("review belongs to a different repository")
		}
		_, err = fmt.Fprint(out, feedbackMarkdown(r, req.Since))
		return err
	}
	if *format != "json" {
		return fmt.Errorf("format must be json or markdown")
	}
	result, err := reviewOperation(store, root, op, req)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}

// Agent-facing results expose only feedback the user has submitted.
func submittedReview(r *Review) *Review {
	if r == nil {
		return nil
	}
	copy := *r
	copy.Threads = []ReviewThread{}
	for _, thread := range r.Threads {
		if thread.Submitted {
			copy.Threads = append(copy.Threads, thread)
		}
	}
	return &copy
}
