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
	"strings"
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
	if len(args) > 0 && args[0] == "setup" {
		return runSetupCLI(args[1:], out, errOut)
	}
	store := defaultReviewStore()
	if len(args) > 0 && args[0] == "review" {
		return runReviewCLI(store, args[1:], in, out, errOut)
	}
	if len(args) > 0 && args[0] == "show" {
		return runShowCLI(store, args[1:], out, errOut)
	}
	if len(args) > 0 && args[0] == "mcp" {
		flags := flag.NewFlagSet("aside mcp", flag.ContinueOnError)
		flags.SetOutput(errOut)
		repo := flags.String("repo", "", "bind the server to this repository and its worktrees (default: any repository the agent names)")
		if err := flags.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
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
	var refs []string
	bindPRFlags(flags, &refs)
	savedSet := flags.String("review-set", "", "ordered saved PR review IDs, comma separated (with --review)")
	sidebar := flags.Bool("sidebar", true, "show the file sidebar")
	symbols := flags.Bool("show-symbols", true, "show +/- change signs")
	wrap := flags.Bool("wrap", true, "wrap long code lines")
	ignoreWhitespace := flags.Bool("w", false, "ignore whitespace changes")
	ignoreWhitespaceLong := flags.Bool("ignore-whitespace", false, "ignore whitespace changes")
	view := flags.String("view", "unified", "unified or split")
	intraline := flags.String("intraline-style", "background", "background, underline, or off")
	theme := flags.String("theme", defaultThemeName, "theme name")
	sidebarGradient := flags.String(flagNameSidebarGradient, sidebarGradientTheme, "sidebar gradient: theme, off, or a theme name")
	nerdFonts := flags.String("nerd-fonts", "auto", "nerd font icons: auto, true, or false")
	config := flags.String("config", "", "configuration file")
	noConfig := flags.Bool("no-config", false, "ignore configuration")
	all := flags.Bool("all-files", false, "show all tracked and unignored files")
	openUnread := flags.Bool("open-unread", true, "without --repo, start in the review with the newest unread agent comment")
	statusInterval := flags.String(flagNameGitStatusInterval, defaultGitStatusInterval.String(), "minimum time between background git status checks of the active checkout (0 disables polling)")
	session := flags.String("session", os.Getenv("ASIDE_SESSION"), "open an agent session by ID or reserve this pane for it")
	instanceID := flags.String("instance", "", "name this Aside UI instance for control socket targeting (defaults to $ASIDE_INSTANCE or pid)")
	ownerEndpoint := flags.String("owner", "", "terminal endpoint of the agent that owns this Aside instance")
	ownerHost := flags.String("owner-host", "", "terminal host name for --owner")
	showVersion := flags.Bool("version", false, "print version")
	flags.Usage = func() {
		fmt.Fprintln(errOut, "Aside — a read-only diff browser with inline review feedback.\n\nUsage: aside [--session ID] [options]\n       aside show [--id review | --pr num/url | --repo path] [options]\n       aside review <open|list|read|publish|feedback|wait|reply|status> [options]\n       aside mcp [--repo path]\n       aside setup  (install or update the Claude Code skill)\n\nKeys: ctrl+p commands, ctrl+t switch, P/N previous/next PR in set, ctrl+r refresh, ctrl+o jump, t themes, j/k hunks, enter line cursor, c/C comment (lines/file),\n      f submit/copy feedback, [/] comments, e reply or edit a draft,\n      x resolve or discard a draft, v layout, w wrap, b sidebar, i intraline,\n      y copy code/path, m seen, M clear seen, / filter, a all/changed files,\n      z whole file, s compare with the previous snapshot, q quit.")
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
	if *session != "" && !sessionPattern.MatchString(*session) {
		return errors.New("invalid agent session ID")
	}
	if *instanceID == "" {
		*instanceID = os.Getenv("ASIDE_INSTANCE")
	}
	if *instanceID != "" && !instanceIDPattern.MatchString(*instanceID) {
		return errors.New("invalid Aside instance name")
	}
	cfg, err := loadStartupConfig(xdg.ConfigHome, *config, *noConfig)
	if err != nil {
		return err
	}
	explicit := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	ignoreWS := *ignoreWhitespace || *ignoreWhitespaceLong
	values := applyStartupConfig(startupFlagValues{ViewMode: *view, ThemeName: *theme, SidebarGradient: *sidebarGradient, IntralineStyle: *intraline, NerdFonts: *nerdFonts, SidebarVisible: *sidebar, ShowSymbols: *symbols, Wrap: *wrap, IgnoreWhitespace: ignoreWS, OpenUnread: *openUnread, GitStatusInterval: *statusInterval}, cfg, explicit)
	pollInterval, err := parseGitStatusInterval(values.GitStatusInterval)
	if err != nil {
		return err
	}
	initial, err := startupInitialStateFromFlags(values.ViewMode, values.ThemeName, values.IntralineStyle)
	if err != nil {
		return err
	}
	parsedGradient, err := parseSidebarGradient(values.SidebarGradient)
	if err != nil {
		return err
	}
	initial.SidebarGradient = parsedGradient
	nfMode, err := parseNerdFontsMode(values.NerdFonts)
	if err != nil {
		return err
	}
	initial.NerdFontsMode = nfMode
	initial.HideSidebar, initial.HideChangeSigns, initial.NoWrap, initial.IgnoreWhitespace = !values.SidebarVisible, !values.ShowSymbols, !values.Wrap, values.IgnoreWhitespace
	var review *Review
	var set []*Review
	pr := ""
	if len(refs) > 0 {
		pr = refs[0]
	}
	if *savedSet != "" && *reviewID == "" {
		return errors.New("--review-set requires --review")
	}
	if pr != "" && (*reviewID != "" || *base != "" || *head != "HEAD") {
		return errors.New("pass --pr without --review, --base or --head")
	}
	fingerprint, jumped := "", ""
	refreshCachedPR := false
	standbyStart := false
	scanner := newWorktreeScanner(store, nil)
	host := resolveTerminalHost(cfg.hostConfig())
	var pending []agentSession
	if *reviewID == "" && pr == "" && *base == "" && (*session != "" || !explicit["repo"]) && !explicit["head"] {
		if *session == "" && host.Name() == "none" && *instanceID == "" {
			pending = store.pendingSessions(*repo)
			if len(pending) == 1 {
				*session = pending[0].ID
			}
		}
		if *session != "" {
			saved, loadErr := store.loadSession(*session)
			if loadErr == nil {
				*reviewID = saved.ReviewID
				*savedSet = strings.Join(saved.ReviewSet, ",")
			} else if !errors.Is(loadErr, os.ErrNotExist) {
				return loadErr
			}
		}
	}
	if *session != "" && host.Name() == "none" {
		if pane := sessionPane(context.Background(), *session, "", listControlInstances(store)); pane != "" {
			return fmt.Errorf("session is already open in Aside instance %q", pane)
		}
	}
	if len(pending) > 1 {
		review = standbyReview()
		standbyStart = true
	} else if *reviewID != "" {
		review, err = store.Read(*reviewID)
		if err == nil && *savedSet != "" {
			if *session != "" {
				set, err = store.sessionSet(review, strings.Split(*savedSet, ","))
			} else {
				set, err = readSet(store, review, strings.Split(*savedSet, ","))
			}
		}
	} else if len(refs) > 1 {
		set, err = captureSet(store, *repo, refs)
		if err == nil {
			review = set[0]
		}
	} else {
		root, rootErr := repoRoot(*repo)
		if rootErr == nil {
			scanner.seeds = append(scanner.seeds, root)
		}
		// Inside a repo with nothing named, start where an agent is waiting on you.
		if rootErr == nil && *session == "" && values.OpenUnread && !explicit["repo"] && *base == "" && pr == "" {
			review, fingerprint, jumped = scanner.openNewestUnread()
		}
		if review == nil && pr != "" && *base == "" {
			// Render an already-captured PR immediately, then refresh in the background.
			if cached := findCachedPR(store, *repo, pr); cached != nil {
				review = cached
				refreshCachedPR = true
			}
		}
		if review == nil {
			if rootErr != nil && !explicit["repo"] && *base == "" && pr == "" {
				// Plain `aside` outside a git repository starts in standby and opens
				// the Reviews switcher once known repos/PRs are scanned.
				review = standbyReview()
				standbyStart = true
			} else if rootErr == nil && *base == "" && pr == "" && (*head == "" || *head == "HEAD") {
				review, fingerprint, err = openLiveReviewWithFingerprint(store, root, defaultLiveSource(root))
			} else {
				review, err = openReview(store, *repo, *base, *head, pr)
			}
		}
	}
	if err != nil {
		return err
	}
	t.SetTheme(initial.ThemeName)
	t.SetNerdFontsEnabled(resolveNerdFontsEnabled(initial.NerdFontsMode, os.Getenv))
	pane := store.preparePane(review)
	app := newAside(store, pane, initial, true)
	app.postToUI = t.Dispatch
	if len(set) > 0 {
		app.replaceSet(set)
		app.syncOverviewLists()
	}
	if resolvedCfg := resolveStartupConfigPath(xdg.ConfigHome, *config, false); resolvedCfg.Path != "" {
		app.configPath = resolvedCfg.Path
	}
	if standbyStart && len(pending) < 2 {
		app.openSwitcherOnReady = true
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	app.hostCfg = cfg.hostConfig()
	app.host = host
	app.session = *session
	app.sessionReviewID = review.ID
	app.autoApplyUpdates = cfg.autoApplyUpdatesEnabled()
	app.instanceID = sanitizeInstanceID(*instanceID)
	if ep, ok := app.host.Self(); ok {
		app.selfEndpoint = HostEndpoint{Host: app.host.Name(), Endpoint: ep}
	}
	if *ownerEndpoint != "" {
		oHost := *ownerHost
		if oHost == "" {
			oHost = app.host.Name()
		}
		app.owner = HostEndpoint{Host: oHost, Endpoint: *ownerEndpoint}
		owner, instance, self := *ownerEndpoint, app.instanceID, app.selfEndpoint.Endpoint
		app.enqueue(&app.writes, func() { _ = store.SavePaneBinding(oHost, owner, instance, self) })
	}
	if review.IsPR() {
		fingerprint = review.Snapshots[review.Current].Head
	}
	app.captured = fingerprint
	// Start in the diff so j/k move between hunks straight away.
	if !standbyStart {
		t.RequestFocus(viewerScrollID)
	}
	if review.Repo != "" {
		scanner.seeds = append(scanner.seeds, review.Repo)
	}
	// Start dispatching workers only after Terma owns the event loop.
	app.startWithTerma(ctx, func(ctx context.Context) {
		if !standbyStart {
			if *all {
				app.allFiles.Set(true)
				app.rebuildFiles()
				app.bump()
			}
			app.revealUnread(pane.seen)
			app.markRead()
			if jumped != "" {
				app.notifyInfo(jumped)
			}
		}
		app.WatchControl(ctx)
		if len(pending) > 1 {
			app.openPalette()
			app.showSessionChoices(pending)
		}
		app.Watch(ctx)
		app.watchPRStatus(ctx)
		app.WatchWorktrees(ctx, scanner, pollInterval)
		if refreshCachedPR {
			app.refreshPR(true)
		}
	})
	err = t.Run(app)
	app.closed.Store(true)
	cancel()
	return errors.Join(err, app.flushIO())
}

type ReviewRequest struct {
	Repo        string            `json:"repo,omitempty" jsonschema:"absolute path of your working directory (a checkout or worktree); defaults to the server's repository"`
	ID          string            `json:"id,omitempty" jsonschema:"review ID; read, feedback and wait default to this checkout's review with the newest pending feedback"`
	Base        string            `json:"base,omitempty"`
	Head        string            `json:"head,omitempty"`
	PR          string            `json:"pr,omitempty"`
	PRs         []string          `json:"prs,omitempty" jsonschema:"open: ordered PR numbers or URLs for one review set. Use instead of pr. With show this replaces the pane set."`
	Author      string            `json:"author,omitempty"`
	Walkthrough *WalkthroughInput `json:"walkthrough,omitempty" jsonschema:"publish: wrap these annotations as an ordered walkthrough in the order given"`
	Annotations []AnnotationInput `json:"annotations,omitempty"`
	Thread      string            `json:"thread,omitempty"`
	Body        string            `json:"body,omitempty"`
	Status      string            `json:"status,omitempty"`
	Since       int               `json:"since,omitempty"`
	// Snapshot selects which snapshot's diff a read includes.
	Snapshot string `json:"snapshot,omitempty" jsonschema:"read: the snapshot whose diff to include; defaults to the current one"`
	// Timeout bounds an MCP wait, in seconds.
	Timeout int `json:"timeout,omitempty"`
	// Show pulls the opened review up in Aside's UI (reusing a paired pane or spawning a sibling).
	Show     bool   `json:"show,omitempty" jsonschema:"open: pull this review up in Aside's UI (reuses a paired pane or spawns one to the right)"`
	Focus    bool   `json:"focus,omitempty" jsonschema:"open with show: focus the Aside pane after showing"`
	NewPane  bool   `json:"new_pane,omitempty" jsonschema:"open with show: spawn a new Aside pane instead of reusing an existing one"`
	Instance string `json:"instance,omitempty" jsonschema:"open with show: require this running Aside instance"`
	Session  string `json:"session,omitempty" jsonschema:"stable agent conversation ID for show, read, feedback or wait. Without id, wait follows the session's review set in this repository."`
	Takeover bool   `json:"takeover,omitempty" jsonschema:"open with show: claim pane ownership and switch immediately"`
}

func recordCurrentHostOwner(store ReviewStore, ids ...string) {
	if len(ids) == 0 {
		return
	}
	host := resolveTerminalHost(loadHostConfig(xdg.ConfigHome))
	if self, ok := host.Self(); ok {
		_ = store.saveReviewOwners(ids, host.Name(), self)
	}
}

func reviewOperation(store ReviewStore, repo, operation string, input ReviewRequest) (any, error) {
	if input.PRs != nil && operation != "open" {
		return nil, errors.New("prs is only supported for open")
	}
	switch operation {
	case "open":
		opts := ShowOptions{checkout: repo, Session: input.Session, Instance: input.Instance, Focus: input.Focus, NewPane: input.NewPane, Takeover: input.Takeover, HostConfig: loadHostConfig(xdg.ConfigHome)}
		if input.PRs != nil {
			if input.PR != "" || input.Base != "" || (input.Head != "" && input.Head != "HEAD") {
				return nil, errors.New("pass prs without pr, base or head")
			}
			reviews, err := captureSet(store, repo, input.PRs)
			if err != nil {
				return nil, err
			}
			result := reviewSetResult{}
			opts.ReviewSet = reviewIDs(reviews)
			for _, r := range reviews {
				result.Reviews = append(result.Reviews, summarizeReview(r))
			}
			if input.Show {
				res := showReviewInUI(context.Background(), store, reviews[0], opts)
				result.Show = &res
			} else {
				recordCurrentHostOwner(store, opts.ReviewSet...)
			}
			return result, nil
		}
		r, err := openReview(store, repo, input.Base, input.Head, input.PR)
		if err != nil {
			return nil, err
		}
		if !input.Show {
			recordCurrentHostOwner(store, r.ID)
		}
		view, err := agentReview(store, r, "", true)
		if err != nil {
			return nil, err
		}
		if input.Show {
			res := showReviewInUI(context.Background(), store, r, opts)
			view.Show = &res
		}
		return view, nil
	case "list":
		reviews, err := store.List(repo)
		if err != nil {
			return nil, err
		}
		return summarizeReviews(reviews), nil
	case "read", "feedback":
		if err := input.selectReview(store, repo); err != nil {
			return nil, err
		}
	case "publish", "reply", "status":
		if operation == "status" && input.Status == "resolved" {
			return nil, errors.New("only users can resolve threads in Aside. Mark the thread addressed for verification")
		}
		if input.Author == localUser {
			return nil, fmt.Errorf("author %q is reserved for the Aside user", localUser)
		}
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
		threads := sessionFeedback(r, input.Since, input.Session)
		return FeedbackResult{ID: r.ID, Revision: r.Revision, Threads: threads, Markdown: feedbackMarkdownFor(r, threads)}, nil
	case "publish":
		r, err = store.PublishWalkthrough(input.ID, input.Author, input.Walkthrough, input.Annotations, true)
		if err == nil {
			recordCurrentHostOwner(store, r.ID)
		}
	case "reply":
		r, err = store.Reply(input.ID, input.Thread, input.Author, input.Body)
		if err == nil {
			recordCurrentHostOwner(store, r.ID)
		}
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
	var refs []string
	bindPRFlags(flags, &refs)
	flags.StringVar(&req.Author, "author", "agent", "agent name (\"you\" is reserved for the Aside user)")
	flags.StringVar(&req.Thread, "thread", "", "thread ID")
	flags.StringVar(&req.Body, "body", "", "reply body")
	bodyFile := flags.String("body-file", "", "reply: read the body from this file (- reads stdin), keeping Markdown free of shell quoting")
	flags.StringVar(&req.Snapshot, "snapshot", "", "read: the snapshot whose diff to include (default: current)")
	flags.StringVar(&req.Status, "status", "addressed", "open or addressed")
	flags.IntVar(&req.Since, "since", 0, "feedback revision cursor")
	flags.BoolVar(&req.Show, "show", false, "open: pull this review up in Aside's UI")
	flags.BoolVar(&req.Focus, "focus", false, "open --show: focus the Aside pane after showing")
	flags.BoolVar(&req.NewPane, "new-pane", false, "open --show: spawn a new Aside pane instead of reusing one")
	flags.StringVar(&req.Instance, "instance", "", "open --show: require this running Aside instance")
	flags.StringVar(&req.Session, "session", "", "agent session ID for open --show, read, feedback or wait")
	flags.BoolVar(&req.Takeover, "takeover", false, "open --show: claim pane ownership and switch immediately")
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
	if len(refs) == 1 {
		req.PR = refs[0]
	} else {
		req.PRs = refs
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
		if repoExplicit || !allowedWithoutRepo(store, op, req) {
			return err
		}
		root = ""
	}
	if req.Since < 0 {
		return fmt.Errorf("since must be nonnegative")
	}
	if op == "wait" {
		return runWaitCLI(store, root, req, *timeout, *format, out)
	}
	if *format == "markdown" {
		if op != "feedback" {
			return fmt.Errorf("markdown is only available for feedback and wait")
		}
		result, err := reviewOperation(store, root, op, req)
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(out, result.(FeedbackResult).Markdown)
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

func runShowCLI(store ReviewStore, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("aside show", flag.ContinueOnError)
	flags.SetOutput(errOut)
	reviewID := flags.String("id", "", "saved review ID to show")
	var refs []string
	bindPRFlags(flags, &refs)
	base := flags.String("base", "", "base ref")
	head := flags.String("head", "HEAD", "head ref")
	repo := flags.String("repo", ".", "repository")
	session := flags.String("session", "", "agent session ID (defaults to ASIDE_SESSION, CLAUDE_CODE_SESSION_ID or CODEX_THREAD_ID)")
	instance := flags.String("instance", "", "require this running Aside instance")
	focus := flags.Bool("focus", false, "focus the Aside pane after showing")
	newPane := flags.Bool("new-pane", false, "spawn a new Aside pane instead of reusing an existing one")
	force := flags.Bool("force", false, "switch immediately even if another open PR is on screen")
	takeover := flags.Bool("takeover", false, "claim pane ownership and switch immediately")
	configPath := flags.String("config", "", "configuration file")
	noConfig := flags.Bool("no-config", false, "ignore configuration")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	cfg, err := loadStartupConfig(xdg.ConfigHome, *configPath, *noConfig)
	if err != nil {
		return err
	}
	var r *Review
	var set []string
	var checkout string
	if len(refs) > 0 && (*reviewID != "" || *base != "" || *head != "HEAD") {
		return errors.New("pass --pr without --id, --base or --head")
	}
	switch {
	case *reviewID != "":
		r, err = store.Read(*reviewID)
	case len(refs) > 0:
		repoExplicit := false
		flags.Visit(func(f *flag.Flag) {
			if f.Name == "repo" {
				repoExplicit = true
			}
		})
		root, rootErr := repoRoot(*repo)
		if rootErr != nil {
			if repoExplicit || !allPRURLs(refs) {
				return rootErr
			}
			root = ""
		}
		checkout = root
		if len(refs) == 1 {
			r, err = openReview(store, root, "", "", refs[0])
		} else {
			reviews, err := captureSet(store, root, refs)
			if err != nil {
				return err
			}
			set = reviewIDs(reviews)
			r = reviews[0]
		}
	default:
		root, rootErr := repoRoot(*repo)
		if rootErr != nil {
			return rootErr
		}
		r, err = openReview(store, root, *base, *head, "")
	}
	if err != nil {
		return err
	}
	res := showReviewInUI(context.Background(), store, r, ShowOptions{
		checkout:   checkout,
		ReviewSet:  set,
		Session:    *session,
		Instance:   *instance,
		Focus:      *focus,
		NewPane:    *newPane,
		Force:      *force,
		Takeover:   *takeover,
		HostConfig: cfg.hostConfig(),
	})
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(res)
}

// Agent-facing results expose only feedback the user has submitted.
func submittedReview(r *Review) *Review {
	if r == nil {
		return nil
	}
	copy := *r
	copy.LastCapture = time.Time{}
	copy.Threads = []ReviewThread{}
	submittedIDs := map[string]bool{}
	for _, thread := range r.Threads {
		if thread.Submitted {
			copy.Threads = append(copy.Threads, submittedThread(thread))
			submittedIDs[thread.ID] = true
		}
	}
	if len(r.Walkthroughs) > 0 {
		copy.Walkthroughs = nil
		for _, w := range r.Walkthroughs {
			ok := len(w.Steps) > 0
			for _, step := range w.Steps {
				if !submittedIDs[step.ThreadID] {
					ok = false
					break
				}
			}
			if ok {
				copy.Walkthroughs = append(copy.Walkthroughs, w)
			}
		}
	}
	return &copy
}

// allowedWithoutRepo reports whether an operation makes sense outside a local
// checkout: opening a PR by URL, following a session, or using a PR review
// that was opened without a clone.
func allowedWithoutRepo(store ReviewStore, op string, req ReviewRequest) bool {
	switch {
	case op == "open":
		return isPRURL(req.PR) || allPRURLs(req.PRs)
	case op == "list":
		return false
	case req.ID != "":
		existing, err := store.Read(req.ID)
		return err == nil && existing.IsPR() && existing.Repo == ""
	default:
		return req.Session != "" && (op == "read" || op == "feedback" || op == "wait")
	}
}
