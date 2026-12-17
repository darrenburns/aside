package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gofrs/flock"
)

// ShowResult reports how a review was pulled up in the Aside UI.
type ShowResult struct {
	ReviewID     string `json:"review_id"`
	Action       string `json:"action"` // switched, already_open, queued, spawned, pending, unavailable
	Session      string `json:"session,omitempty"`
	FeedbackMode string `json:"feedback_mode,omitempty"` // host or wait
	OpenCommand  string `json:"open_command,omitempty"`
	WaitCommand  string `json:"wait_command,omitempty"`
	InstanceID   string `json:"instance_id,omitempty"`
	Host         string `json:"host,omitempty"`
	Endpoint     string `json:"endpoint,omitempty"`
	Focused      bool   `json:"focused,omitempty"`
	Error        string `json:"error,omitempty"`
}

// ShowOptions controls how showReviewInUI routes a review to the UI.
type ShowOptions struct {
	Session    string
	sessionSet []string // Existing order when attaching a different pane.
	checkout   string   // PR storage is shared across linked worktrees. Prefer the initiating checkout.
	ReviewSet  []string
	Instance   string // Explicit --instance / ASIDE_INSTANCE override.
	Focus      bool
	NewPane    bool
	Force      bool // Switch even when another open PR is on screen.
	Takeover   bool // Claim pane ownership when sharing a tab.
	HostConfig hostConfig
	Host       TerminalHost // Optional override for tests.
	AsideBin   string       // Optional override for tests.
}

// instanceInfo is the host-neutral registry record for one running Aside UI.
type instanceInfo struct {
	Session          string    `json:"session,omitempty"`
	SupportsSessions bool      `json:"supports_sessions,omitempty"`
	InstanceID       string    `json:"instance_id"`
	PID              int       `json:"pid"`
	Socket           string    `json:"socket"`
	Host             string    `json:"host,omitempty"`
	Endpoint         string    `json:"endpoint,omitempty"`
	OwnerHost        string    `json:"owner_host,omitempty"`
	OwnerEndpoint    string    `json:"owner_endpoint,omitempty"`
	ActiveReviewID   string    `json:"active_review_id,omitempty"`
	Repo             string    `json:"repo,omitempty"`
	GitCommonDir     string    `json:"git_common_dir,omitempty"`
	StartedAt        time.Time `json:"started_at"`
}

type paneBinding struct {
	Host            string    `json:"host"`
	AgentEndpoint   string    `json:"agent_endpoint"`
	AsideInstanceID string    `json:"aside_instance_id,omitempty"`
	AsideEndpoint   string    `json:"aside_endpoint,omitempty"`
	Updated         time.Time `json:"updated"`
}

type reviewOwnerBinding struct {
	Host          string    `json:"host"`
	AgentEndpoint string    `json:"agent_endpoint"`
	Updated       time.Time `json:"updated"`
}

type bindingsFile struct {
	Panes   map[string]paneBinding        `json:"panes,omitempty"`
	Reviews map[string]reviewOwnerBinding `json:"reviews,omitempty"`
}

type controlRequest struct {
	fromPicker     bool     // Local navigation only. A socket cannot interrupt the editor.
	Session        string   `json:"session,omitempty"`
	SessionSet     []string `json:"session_set,omitempty"`
	ReviewSet      []string `json:"review_set,omitempty"`
	Op             string   `json:"op"` // show, ping, pair
	ReviewID       string   `json:"review_id,omitempty"`
	CallerHost     string   `json:"caller_host,omitempty"`
	CallerEndpoint string   `json:"caller_endpoint,omitempty"`
	Force          bool     `json:"force,omitempty"`
	Takeover       bool     `json:"takeover,omitempty"`
}

type controlResponse struct {
	SessionConflict bool   `json:"session_conflict,omitempty"`
	OK              bool   `json:"ok"`
	Action          string `json:"action,omitempty"`
	Error           string `json:"error,omitempty"`
	InstanceID      string `json:"instance_id,omitempty"`
	Host            string `json:"host,omitempty"`
	Endpoint        string `json:"endpoint,omitempty"`
	ReviewID        string `json:"review_id,omitempty"`
}

var instanceIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func sanitizeInstanceID(id string) string {
	id = strings.TrimSpace(id)
	if id != "" && instanceIDPattern.MatchString(id) {
		return id
	}
	return fmt.Sprintf("pid-%d", os.Getpid())
}

func (s ReviewStore) instancesDir() string { return filepath.Join(s.Dir, "ui", "instances") }
func (s ReviewStore) bindingsPath() string { return filepath.Join(s.Dir, "ui", "bindings.json") }

// LoadBindings reads host-neutral pane pairings and review owners.
func (s ReviewStore) LoadBindings() bindingsFile {
	b := bindingsFile{Panes: map[string]paneBinding{}, Reviews: map[string]reviewOwnerBinding{}}
	if s.Dir == "" {
		return b
	}
	if data, err := os.ReadFile(s.bindingsPath()); err == nil {
		_ = json.Unmarshal(data, &b)
		if b.Panes == nil {
			b.Panes = map[string]paneBinding{}
		}
		if b.Reviews == nil {
			b.Reviews = map[string]reviewOwnerBinding{}
		}
	}
	return b
}

func (s ReviewStore) updateBindings(fn func(*bindingsFile)) error {
	if s.Dir == "" {
		return nil
	}
	path := s.bindingsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock := flock.New(path + ".lock")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if ok, err := lock.TryLockContext(ctx, 10*time.Millisecond); err != nil || !ok {
		return errors.New("bindings are busy; retry")
	}
	defer lock.Unlock()
	b := s.LoadBindings()
	fn(&b)
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(path, data, ".bindings-*")
}

func (s ReviewStore) SavePaneBinding(host, agentEndpoint, asideInstanceID, asideEndpoint string) error {
	if host == "" || agentEndpoint == "" || (asideInstanceID == "" && asideEndpoint == "") {
		return nil
	}
	key := (HostEndpoint{Host: host, Endpoint: agentEndpoint}).Key()
	return s.updateBindings(func(b *bindingsFile) {
		// Remove any stale agent pairing pointing at the same Aside instance/endpoint.
		for k, existing := range b.Panes {
			if k == key {
				continue
			}
			sameInst := asideInstanceID != "" && existing.AsideInstanceID == asideInstanceID
			sameEnd := asideEndpoint != "" && existing.Host == host && existing.AsideEndpoint == asideEndpoint
			if sameInst || sameEnd {
				delete(b.Panes, k)
			}
		}
		b.Panes[key] = paneBinding{
			Host:            host,
			AgentEndpoint:   agentEndpoint,
			AsideInstanceID: asideInstanceID,
			AsideEndpoint:   asideEndpoint,
			Updated:         time.Now().UTC(),
		}
	})
}

func (s ReviewStore) DeletePaneBinding(host, agentEndpoint string) error {
	if host == "" || agentEndpoint == "" {
		return nil
	}
	key := (HostEndpoint{Host: host, Endpoint: agentEndpoint}).Key()
	return s.updateBindings(func(b *bindingsFile) {
		delete(b.Panes, key)
	})
}

func (s ReviewStore) SaveReviewOwner(reviewID, host, agentEndpoint string) error {
	return s.saveReviewOwners([]string{reviewID}, host, agentEndpoint)
}

func (s ReviewStore) saveReviewOwners(ids []string, host, endpoint string) error {
	if host == "" || endpoint == "" {
		return nil
	}
	return s.updateBindings(func(b *bindingsFile) {
		owner := reviewOwnerBinding{Host: host, AgentEndpoint: endpoint, Updated: time.Now().UTC()}
		for _, id := range ids {
			if reviewIDPattern.MatchString(id) {
				b.Reviews[id] = owner
			}
		}
	})
}

func (s ReviewStore) OwnerForReview(reviewID string) (HostEndpoint, bool) {
	if reviewID == "" {
		return HostEndpoint{}, false
	}
	return s.LoadBindings().ownerForReview(reviewID)
}

func (b bindingsFile) ownerForReview(reviewID string) (HostEndpoint, bool) {
	if owner, ok := b.Reviews[reviewID]; ok && owner.Host != "" && owner.AgentEndpoint != "" {
		return HostEndpoint{Host: owner.Host, Endpoint: owner.AgentEndpoint}, true
	}
	return HostEndpoint{}, false
}

func (s ReviewStore) OwnerForAside(asideInstanceID, host, asideEndpoint string) (HostEndpoint, bool) {
	return s.LoadBindings().ownerForAside(asideInstanceID, host, asideEndpoint)
}

func (b bindingsFile) ownerForAside(asideInstanceID, host, asideEndpoint string) (HostEndpoint, bool) {
	var best paneBinding
	found := false
	for _, pb := range b.Panes {
		sameInst := asideInstanceID != "" && pb.AsideInstanceID == asideInstanceID
		sameEnd := asideEndpoint != "" && pb.Host == host && pb.AsideEndpoint == asideEndpoint
		if !sameInst && !sameEnd {
			continue
		}
		if !found || pb.Updated.After(best.Updated) {
			best, found = pb, true
		}
	}
	if !found {
		return HostEndpoint{}, false
	}
	return HostEndpoint{Host: best.Host, Endpoint: best.AgentEndpoint}, true
}

func instanceSocketPath(store ReviewStore, instanceID string) string {
	candidate := filepath.Join(store.instancesDir(), instanceID+".sock")
	// macOS limits Unix socket sun_path to 104 bytes; fall back to a short
	// store-scoped path in the OS temp dir when the data dir path is long.
	if len(candidate) <= 95 {
		return candidate
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("aside-%s-%s.sock", digest(store.Dir)[:8], digest(instanceID)[:8]))
}

// controlServer listens on a per-instance Unix domain socket so CLI and MCP
// commands can pull reviews up inside an already-running Aside UI.
type controlServer struct {
	listener net.Listener
	infoPath string
	mu       sync.Mutex
	info     instanceInfo
	once     sync.Once
	closed   bool
}

func startControlServer(ctx context.Context, store ReviewStore, info instanceInfo, handle func(controlRequest) controlResponse) (*controlServer, error) {
	dir := store.instancesDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info.InstanceID = sanitizeInstanceID(info.InstanceID)
	info.SupportsSessions = true
	info.PID = os.Getpid()
	info.StartedAt = time.Now().UTC()
	sockPath := instanceSocketPath(store, info.InstanceID)
	info.Socket = sockPath
	// Never unlink a live UI's socket when another process reuses its name.
	guard := flock.New(filepath.Join(dir, ".registry.lock"))
	lockCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if ok, err := guard.TryLockContext(lockCtx, 10*time.Millisecond); err != nil || !ok {
		return nil, errors.New("Aside registry is busy, retry")
	}
	defer guard.Unlock()
	ln, err := net.Listen("unix", sockPath)
	if errors.Is(err, syscall.EADDRINUSE) {
		conn, dialErr := net.DialTimeout("unix", sockPath, 500*time.Millisecond)
		if dialErr == nil {
			conn.Close()
			return nil, fmt.Errorf("Aside instance %q is already running", info.InstanceID)
		}
		if errors.Is(dialErr, syscall.ECONNREFUSED) {
			if fi, statErr := os.Lstat(sockPath); statErr == nil && fi.Mode()&os.ModeSocket != 0 {
				_ = os.Remove(sockPath)
				ln, err = net.Listen("unix", sockPath)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(sockPath, 0600)

	infoPath := filepath.Join(dir, info.InstanceID+".json")
	srv := &controlServer{listener: ln, infoPath: infoPath, info: info}
	if err := srv.writeInfoLocked(); err != nil {
		ln.Close()
		return nil, err
	}
	go func() {
		<-ctx.Done()
		srv.Close()
	}()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			srv.mu.Lock()
			snap := srv.info
			srv.mu.Unlock()
			go serveControlConn(conn, snap, handle)
		}
	}()
	return srv, nil
}

func (c *controlServer) Update(fn func(*instanceInfo)) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	prev := c.info
	fn(&c.info)
	if prev != c.info {
		_ = c.writeInfoLocked()
	}
}

func (c *controlServer) writeInfoLocked() error {
	data, err := json.Marshal(c.info)
	if err != nil {
		return err
	}
	return atomicWriteFile(c.infoPath, data, ".inst-*")
}

func (c *controlServer) Close() {
	if c == nil {
		return
	}
	c.once.Do(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.closed = true
		_ = os.Remove(c.infoPath)
		_ = c.listener.Close() // UnixListener removes its own socket.
	})
}

func serveControlConn(conn net.Conn, info instanceInfo, handle func(controlRequest) controlResponse) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 4096), 64*1024)
	if !scanner.Scan() {
		return
	}
	var req controlRequest
	var resp controlResponse
	if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
		resp = controlResponse{OK: false, Error: "invalid control request"}
	} else if req.Op == "ping" {
		resp = controlResponse{OK: true, InstanceID: info.InstanceID, Host: info.Host, Endpoint: info.Endpoint}
	} else {
		resp = handle(req)
		if resp.InstanceID == "" {
			resp.InstanceID = info.InstanceID
		}
		if resp.Host == "" {
			resp.Host = info.Host
		}
		if resp.Endpoint == "" {
			resp.Endpoint = info.Endpoint
		}
	}
	out, err := json.Marshal(resp)
	if err != nil {
		return
	}
	_, _ = conn.Write(append(out, '\n'))
}

func sendControlRequest(ctx context.Context, sockPath string, req controlRequest) (controlResponse, error) {
	dialer := net.Dialer{Timeout: 500 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "unix", sockPath)
	if err != nil {
		return controlResponse{}, err
	}
	defer conn.Close()
	deadline := time.Now().Add(3 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	data, err := json.Marshal(req)
	if err != nil {
		return controlResponse{}, err
	}
	if _, err := conn.Write(append(data, '\n')); err != nil {
		return controlResponse{}, err
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return controlResponse{}, err
	}
	var resp controlResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		return controlResponse{}, err
	}
	return resp, nil
}

type discoveredInstance struct {
	info     instanceInfo
	infoPath string
}

func listControlInstances(store ReviewStore) []discoveredInstance {
	dir := store.instancesDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var instances []discoveredInstance
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var info instanceInfo
		if err := json.Unmarshal(data, &info); err != nil || info.Socket == "" {
			_ = os.Remove(path)
			continue
		}
		instances = append(instances, discoveredInstance{info: info, infoPath: path})
	}
	sort.SliceStable(instances, func(i, j int) bool {
		return instances[i].info.StartedAt.After(instances[j].info.StartedAt)
	})
	return instances
}

func isStaleSocket(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED)
}

func removeStaleInstance(inst discoveredInstance, err error) {
	// A timeout or a canceled caller says nothing about the UI's liveness.
	// Only the server that owns the socket can remove it.
	if !isStaleSocket(err) {
		return
	}
	guard := flock.New(filepath.Join(filepath.Dir(inst.infoPath), ".registry.lock"))
	if ok, _ := guard.TryLock(); !ok {
		return
	}
	defer guard.Unlock()
	var current instanceInfo
	if b, readErr := os.ReadFile(inst.infoPath); readErr == nil && json.Unmarshal(b, &current) == nil && current.StartedAt.Equal(inst.info.StartedAt) {
		_ = os.Remove(inst.infoPath)
	}
}

func asideExecutable(override string) string {
	if override != "" {
		return override
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		return exe
	}
	return "aside"
}

// Resolve the agent once, before choosing a pane. Sessionless callers keep
// the original terminal and repository based routing.
func showReviewInUI(ctx context.Context, store ReviewStore, r *Review, opts ShowOptions) ShowResult {
	if r == nil {
		return ShowResult{Action: "unavailable", Error: "review is nil"}
	}
	failed := func(err error) ShowResult {
		return ShowResult{ReviewID: r.ID, Action: "unavailable", Error: err.Error()}
	}
	if opts.Instance == "" {
		opts.Instance = os.Getenv("ASIDE_INSTANCE")
	}
	if opts.Instance != "" {
		if !instanceIDPattern.MatchString(opts.Instance) {
			return failed(errors.New("invalid Aside instance name"))
		}
		if opts.NewPane {
			return failed(errors.New("choose an existing instance or a new pane, not both"))
		}
	}
	session, err := agentSessionID(opts.Session)
	if err != nil {
		return failed(err)
	}
	opts.Session = session
	if opts.Host == nil {
		opts.Host = resolveTerminalHost(opts.HostConfig)
	}
	var out ShowResult
	if session == "" {
		out = routeShow(ctx, store, r, opts)
	} else {
		err = store.updateSession(ctx, session, func(entry *agentSession) error {
			entry.show(r, opts.ReviewSet)
			if opts.checkout != "" && opts.checkout != r.Repo && sameRepoFamily(r.Repo, opts.checkout) {
				entry.Checkout = opts.checkout
			}
			opts.checkout = entry.Checkout
			opts.sessionSet = entry.ReviewSet
			out = routeShow(ctx, store, r, opts)
			if out.Action == "unavailable" {
				return errors.New(out.Error)
			}
			entry.Pending = out.Action == "pending"
			return nil
		})
		if err != nil {
			if out.Action == "" || out.Action == "pending" {
				out = failed(err)
			} else {
				out.Error = err.Error()
			}
		}
		out.Session = session
	}
	if out.Action == "unavailable" {
		return out
	}
	if out.Action == "pending" {
		out.OpenCommand = "aside --session " + session
	}
	if out.Host == "hc" || (out.Host == "custom" && opts.HostConfig.SendCommand != "") {
		out.FeedbackMode = "host"
	} else {
		out.FeedbackMode = "wait"
		out.WaitCommand = "aside review wait --id " + r.ID
		if session != "" {
			out.WaitCommand = "aside review wait --session " + session
		}
	}
	return out
}

func showToInstance(ctx context.Context, store ReviewStore, r *Review, opts ShowOptions, inst discoveredInstance, host TerminalHost, self string, takeover bool) (ShowResult, bool) {
	hasSelf := self != ""
	targetInstance := opts.Instance
	if opts.Session != "" && !inst.info.SupportsSessions {
		return ShowResult{}, false
	}
	req := controlRequest{
		Op:             "show",
		Session:        opts.Session,
		ReviewSet:      opts.ReviewSet,
		ReviewID:       r.ID,
		CallerHost:     host.Name(),
		CallerEndpoint: self,
		Force:          opts.Force || opts.Takeover,
		Takeover:       takeover,
	}
	if opts.Session != inst.info.Session && len(req.ReviewSet) == 0 {
		req.SessionSet = opts.sessionSet
	}
	resp, err := sendControlRequest(ctx, inst.info.Socket, req)
	if err != nil {
		if !isStaleSocket(err) {
			// A request may already have been applied if the reply timed out.
			return ShowResult{ReviewID: r.ID, Action: "unavailable", Error: fmt.Sprintf("contact Aside instance %q: %v", inst.info.InstanceID, err)}, true
		}
		removeStaleInstance(inst, err)
		return ShowResult{}, false
	}
	if resp.SessionConflict && targetInstance == "" {
		return ShowResult{}, false
	}
	if !resp.OK {
		return ShowResult{ReviewID: r.ID, Action: "unavailable", Error: resp.Error}, true
	}
	if hasSelf {
		opts.recordOwners(store, r.ID, host.Name(), self)
	}
	if hasSelf && takeover {
		_ = store.SavePaneBinding(host.Name(), self, resp.InstanceID, resp.Endpoint)
	}
	out := ShowResult{
		ReviewID:   r.ID,
		Action:     resp.Action,
		InstanceID: resp.InstanceID,
		Host:       resp.Host,
		Endpoint:   resp.Endpoint,
	}
	if opts.Focus && out.Endpoint != "" {
		if err := host.Focus(ctx, out.Endpoint); err == nil {
			out.Focused = true
		}
	}
	return out, true
}

func routeShow(ctx context.Context, store ReviewStore, r *Review, opts ShowOptions) ShowResult {
	result := ShowResult{ReviewID: r.ID}
	host := opts.Host
	self, hasSelf := host.Self()
	targetInstance := opts.Instance
	tryInstance := func(inst discoveredInstance, takeover bool) (ShowResult, bool) {
		return showToInstance(ctx, store, r, opts, inst, host, self, takeover)
	}

	instances := listControlInstances(store)
	if host.Name() == "none" && opts.Session != "" && (targetInstance != "" || opts.NewPane) {
		if existing := sessionPane(ctx, opts.Session, targetInstance, instances); existing != "" {
			return ShowResult{ReviewID: r.ID, Action: "unavailable", Error: fmt.Sprintf("session is already open in Aside instance %q", existing)}
		}
	}
	if !opts.NewPane {
		// 1. Explicit --instance / ASIDE_INSTANCE target.
		if targetInstance != "" {
			for _, inst := range instances {
				if inst.info.InstanceID == targetInstance {
					if opts.Session != "" && !inst.info.SupportsSessions {
						return ShowResult{ReviewID: r.ID, Action: "unavailable", Error: "restart the named Aside instance to enable agent sessions"}
					}
					if out, ok := tryInstance(inst, opts.Takeover || hasSelf); ok {
						return out
					}
				}
			}
			return ShowResult{ReviewID: r.ID, Action: "unavailable", Error: fmt.Sprintf("Aside instance %q is not running", targetInstance)}
		}

		// 2 & 3. Same-tab reuse when the caller has a terminal host identity.
		if hasSelf {
			siblings, sibErr := host.Siblings(ctx, self)
			var siblingSet map[string]bool
			if sibErr == nil {
				siblingSet = make(map[string]bool, len(siblings))
				for _, s := range siblings {
					siblingSet[s] = true
				}
			}
			// Only reuse a persisted binding when the target is confirmed to be
			// in the caller's current tab (terminal IDs can be recycled across
			// hc restarts, and panes can move between tabs). Hosts that do not
			// support sibling discovery keep the direct binding match.
			sameTab := func(inst discoveredInstance) bool {
				if inst.info.Host != host.Name() || inst.info.Endpoint == "" {
					return false
				}
				if siblingSet != nil {
					return siblingSet[inst.info.Endpoint]
				}
				return errors.Is(sibErr, errSiblingsUnsupported)
			}

			// 2. Persisted 1:1 pane pairing in ui/bindings.json, verified to
			// remain in the caller's current tab.
			bindings := store.LoadBindings()
			key := (HostEndpoint{Host: host.Name(), Endpoint: self}).Key()
			if pb, ok := bindings.Panes[key]; ok {
				matchedOtherTab := false
				for _, inst := range instances {
					matchInst := pb.AsideInstanceID != "" && inst.info.InstanceID == pb.AsideInstanceID
					matchEnd := pb.AsideEndpoint != "" && inst.info.Host == host.Name() && inst.info.Endpoint == pb.AsideEndpoint
					if !matchInst && !matchEnd {
						continue
					}
					if !sameTab(inst) {
						matchedOtherTab = true
						continue
					}
					if out, ok := tryInstance(inst, true); ok {
						return out
					}
				}
				if matchedOtherTab || siblingSet != nil || errors.Is(sibErr, errSiblingsUnsupported) {
					_ = store.DeletePaneBinding(host.Name(), self)
				}
			}

			// 3. Same-tab sibling discovery via Host.Siblings(self) for manually opened panes
			// and automatic handover when the previous left-pane session exited.
			if len(siblingSet) > 0 {
				for _, inst := range instances {
					if inst.info.Host != host.Name() || !siblingSet[inst.info.Endpoint] {
						continue
					}
					// Claim pane ownership automatically when the Aside has no owner,
					// is already owned by us, its previous owner left the tab, or --takeover.
					ownerAliveInTab := inst.info.OwnerEndpoint != "" && siblingSet[inst.info.OwnerEndpoint]
					claim := opts.Takeover || inst.info.OwnerEndpoint == "" || inst.info.OwnerEndpoint == self || !ownerAliveInTab
					if !claim && r.IsPR() {
						continue
					}
					if out, ok := tryInstance(inst, claim); ok {
						return out
					}
				}
			}
		}

		// 3b. Caller has no HC_TERMINAL_ID, but is running under hc (or only hc
		// instances exist while herdr-app is active): scope to the currently
		// visible Herdr tab rather than hijacking an Aside in a hidden tab.
		globalReuse := normalizeCLIValue(opts.HostConfig.ReuseScope) == "global"
		if !hasSelf && !globalReuse && (host.Name() != "none" || opts.Session == "") {
			if out, ok := tryActiveHCTab(ctx, store, r, host, instances, targetInstance, opts); ok {
				return out
			}
		}

		// 4. Plain-terminal fallback (no host endpoint) or explicit global reuse-scope.
		if !hasSelf || globalReuse {
			if !hasSelf && host.Name() == "none" && opts.Session != "" {
				return routePlainSession(ctx, r, opts, instances, tryInstance)
			}
			reviewFamily := ""
			if r.Repo != "" {
				reviewFamily, _ = gitCommonDir(r.Repo)
			}
			rank := func(inst instanceInfo) int {
				base := 0
				if !globalReuse && !hasSelf && host.Name() == "none" && inst.Host != "" && inst.Host != "none" {
					base = 10
				}
				switch {
				case inst.ActiveReviewID == r.ID:
					return base
				case r.Repo != "" && (inst.Repo == r.Repo || (reviewFamily != "" && inst.GitCommonDir == reviewFamily)):
					return base + 1
				default:
					return base + 2
				}
			}
			candidates := append([]discoveredInstance(nil), instances...)
			sort.SliceStable(candidates, func(i, j int) bool {
				ri, rj := rank(candidates[i].info), rank(candidates[j].info)
				if ri != rj {
					return ri < rj
				}
				return candidates[i].info.StartedAt.After(candidates[j].info.StartedAt)
			})
			for _, inst := range candidates {
				if out, ok := tryInstance(inst, opts.Takeover); ok {
					return out
				}
			}
		}
	}

	if host.Name() == "none" && opts.Session != "" {
		return ShowResult{ReviewID: r.ID, Action: "pending"}
	}

	// 5. Spawn a sibling Aside to the right via TerminalHost.
	argv := opts.launchArgs(r.ID, targetInstance)
	if hasSelf {
		argv = append(argv, "--owner", self, "--owner-host", host.Name())
	}
	endpoint, err := host.SpawnRight(ctx, self, argv, r.Repo, opts.Focus)
	if err != nil {
		result.Action = "unavailable"
		result.Error = fmt.Sprintf("%v; run: aside --review %s", err, r.ID)
		return result
	}
	if hasSelf {
		opts.recordOwners(store, r.ID, host.Name(), self)
	}
	if hasSelf && endpoint != "" {
		_ = store.SavePaneBinding(host.Name(), self, targetInstance, endpoint)
	}
	result.Action = "spawned"
	result.Host = host.Name()
	result.Endpoint = endpoint
	result.InstanceID = targetInstance
	result.Focused = opts.Focus
	return result
}

// In a plain terminal there is no trustworthy "next pane". A session
// follows its UI even when the reviewer browses elsewhere. On first use,
// only claim an unambiguous matching checkout, PR, or standby UI.
func routePlainSession(ctx context.Context, r *Review, opts ShowOptions, instances []discoveredInstance, try func(discoveredInstance, bool) (ShowResult, bool)) ShowResult {
	eligible := func(info instanceInfo) bool {
		return info.SupportsSessions && (info.Host == "" || info.Host == "none") && info.OwnerEndpoint == ""
	}
	// An established session needs no repository probes or sibling discovery.
	for _, inst := range instances {
		if inst.info.Session == opts.Session && eligible(inst.info) {
			if out, handled := try(inst, false); handled {
				return out
			}
		}
	}
	var candidates []discoveredInstance
	best := 0
	family := sync.OnceValue(func() string { dir, _ := gitCommonDir(r.Repo); return dir })
	for _, inst := range instances {
		info := inst.info
		if info.Session != "" || !eligible(info) {
			continue
		}
		rank := 0
		switch {
		case opts.checkout != "" && info.Repo == opts.checkout:
			rank = 5
		case info.ActiveReviewID == r.ID:
			rank = 4
		case r.Repo != "" && info.Repo == r.Repo:
			rank = 3
		case info.ActiveReviewID == "":
			rank = 1
		case r.Repo != "" && info.GitCommonDir != "" && info.GitCommonDir == family():
			rank = 2
		}
		if rank == 0 || rank < best {
			continue
		}
		if _, err := sendControlRequest(ctx, info.Socket, controlRequest{Op: "ping"}); err != nil {
			removeStaleInstance(inst, err)
			continue
		}
		if rank > best {
			best = rank
			candidates = nil
		}
		candidates = append(candidates, inst)
	}
	if len(candidates) == 1 {
		if out, handled := try(candidates[0], false); handled {
			return out
		}
	}
	return ShowResult{ReviewID: r.ID, Action: "pending"}
}

// activeTabHost is optionally implemented by hosts that can identify the
// currently visible tab and focused pane when the caller lacks a terminal ID.
type activeTabHost interface {
	ActiveTabContext(ctx context.Context) (paneID string, anchorEndpoint string, siblings []string, ok bool)
	SpawnRightPane(ctx context.Context, paneID string, argv []string, focus bool) (string, error)
}

func tryActiveHCTab(
	ctx context.Context,
	store ReviewStore,
	r *Review,
	host TerminalHost,
	instances []discoveredInstance,
	targetInstance string,
	opts ShowOptions,
) (ShowResult, bool) {
	var tabHost activeTabHost
	var focusHost TerminalHost = host
	if h, ok := host.(activeTabHost); ok {
		tabHost = h
	} else if host.Name() == "none" {
		// If an agent inside Herdr called Aside without HC_TERMINAL_ID (for
		// example via an MCP server or daemon that stripped env vars), only
		// probe herdr-app when the live registry only contains hc instances.
		hasPlain, hasHC := false, false
		for _, inst := range instances {
			if inst.info.Host == "hc" {
				hasHC = true
			} else {
				hasPlain = true
			}
		}
		if hasHC && !hasPlain {
			hc := hcHost{}
			tabHost = hc
			focusHost = hc
		}
	}
	if tabHost == nil {
		return ShowResult{}, false
	}
	paneID, anchorEndpoint, siblings, ok := tabHost.ActiveTabContext(ctx)
	if !ok {
		return ShowResult{}, false
	}
	siblingSet := make(map[string]bool, len(siblings))
	for _, s := range siblings {
		siblingSet[s] = true
	}
	for _, inst := range instances {
		if inst.info.Host != "hc" || !siblingSet[inst.info.Endpoint] {
			continue
		}
		ownerAliveInTab := inst.info.OwnerEndpoint != "" && siblingSet[inst.info.OwnerEndpoint]
		claim := anchorEndpoint != "" && (opts.Takeover || inst.info.OwnerEndpoint == "" || inst.info.OwnerEndpoint == anchorEndpoint || !ownerAliveInTab)
		if !claim && anchorEndpoint != "" && r.IsPR() {
			continue
		}
		if out, handled := showToInstance(ctx, store, r, opts, inst, focusHost, anchorEndpoint, claim); handled {
			return out, true
		}
	}
	if paneID == "" {
		return ShowResult{}, false
	}
	argv := opts.launchArgs(r.ID, targetInstance)
	if anchorEndpoint != "" {
		argv = append(argv, "--owner", anchorEndpoint, "--owner-host", "hc")
	}
	endpoint, err := tabHost.SpawnRightPane(ctx, paneID, argv, opts.Focus)
	if err != nil {
		return ShowResult{
			ReviewID: r.ID,
			Action:   "unavailable",
			Error:    fmt.Sprintf("%v; run: aside --review %s", err, r.ID),
		}, true
	}
	if anchorEndpoint != "" {
		opts.recordOwners(store, r.ID, "hc", anchorEndpoint)
	}
	if anchorEndpoint != "" && endpoint != "" {
		_ = store.SavePaneBinding("hc", anchorEndpoint, targetInstance, endpoint)
	}
	return ShowResult{
		ReviewID:   r.ID,
		Action:     "spawned",
		Host:       "hc",
		Endpoint:   endpoint,
		InstanceID: targetInstance,
		Focused:    opts.Focus,
	}, true
}

func (o ShowOptions) launchArgs(id, instance string) []string {
	argv := []string{asideExecutable(o.AsideBin), "--review", id}
	set := o.ReviewSet
	if len(set) == 0 && len(o.sessionSet) > 1 {
		set = o.sessionSet
	}
	if len(set) > 0 {
		argv = append(argv, "--review-set", strings.Join(set, ","))
	}
	if o.Session != "" {
		argv = append(argv, "--session", o.Session)
	}
	if instance != "" {
		argv = append(argv, "--instance", instance)
	}
	return argv
}

func (o ShowOptions) recordOwners(store ReviewStore, id, host, endpoint string) {
	ids := o.ReviewSet
	if len(ids) == 0 {
		ids = []string{id}
	}
	_ = store.saveReviewOwners(ids, host, endpoint)
}
