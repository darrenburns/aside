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
	"strings"
)

// hcHost adapts herdr-core (hc) and herdr-app to Aside's TerminalHost interface.
// Every hc/herdr-app detail stays encapsulated in this file.
type hcHost struct{}

func (hcHost) Name() string { return "hc" }

func (hcHost) Self() (string, bool) {
	id := strings.TrimSpace(os.Getenv("HC_TERMINAL_ID"))
	return id, id != ""
}

type herdrAppPane struct {
	PaneID      string
	SpaceID     string
	RawTabID    string
	TabID       string
	TerminalID  string
	App         string
	Name        string
	Status      string
	ActiveSpace bool
	ActiveTab   bool
	SubAgent    bool
}

type siblingOption struct {
	Endpoint    string
	Description string
}

// detailedSiblingsHost is optionally implemented by hosts that can return
// sibling endpoints along with human-readable descriptions in one call.
type detailedSiblingsHost interface {
	DetailedSiblings(ctx context.Context, self string) ([]siblingOption, error)
}

func lookupHCBinary(name string) string {
	if path, err := exec.LookPath(name); err == nil && path != "" {
		return path
	}
	var dirs []string
	if dir := strings.TrimSpace(os.Getenv("HC_INSTALL_DIR")); dir != "" {
		dirs = append(dirs, dir)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	for _, dir := range dirs {
		candidate := filepath.Join(dir, name)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
			return candidate
		}
	}
	return name
}

func (hcHost) listPanes(ctx context.Context) ([]herdrAppPane, error) {
	out, err := runCommandWithEnv(ctx, nil, lookupHCBinary("herdr-app"), "ls")
	if err != nil {
		return nil, err
	}
	return parseHerdrAppPanes(out)
}

type herdrAppStatus struct {
	Space       string `json:"space"`
	Tab         string `json:"tab"`
	FocusedPane string `json:"focused_pane"`
	Agent       string `json:"agent"`
}

func (hcHost) readStatus(ctx context.Context) (herdrAppStatus, error) {
	out, err := runCommandWithEnv(ctx, nil, lookupHCBinary("herdr-app"), "status")
	if err != nil {
		return herdrAppStatus{}, err
	}
	var st herdrAppStatus
	if err := json.Unmarshal(bytes.TrimSpace(out), &st); err != nil {
		return herdrAppStatus{}, err
	}
	return st, nil
}

func (hcHost) lookupParentTerminal(ctx context.Context, termID string) string {
	if termID == "" {
		return ""
	}
	out, err := runCommandWithEnv(ctx, nil, lookupHCBinary("hc"), "get", "--json", termID)
	if err != nil {
		return ""
	}
	var resp struct {
		Parent string `json:"parent"`
		Result *struct {
			Parent string `json:"parent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &resp); err != nil {
		return ""
	}
	if resp.Result != nil && resp.Result.Parent != "" {
		return resp.Result.Parent
	}
	return resp.Parent
}

// resolveTerminalPane locates self inside herdr-app ls panes, including nested
// sub_agents and hc child terminals via their parent chain.
func (h hcHost) resolveTerminalPane(ctx context.Context, panes []herdrAppPane, self string) (herdrAppPane, bool) {
	find := func(id string) (herdrAppPane, bool) {
		for _, p := range panes {
			if p.TerminalID == id && !p.SubAgent {
				return p, true
			}
		}
		for _, p := range panes {
			if p.TerminalID == id {
				return p, true
			}
		}
		return herdrAppPane{}, false
	}
	cur := self
	visited := map[string]bool{}
	for hop := 0; hop < 5 && cur != "" && !visited[cur]; hop++ {
		visited[cur] = true
		if p, ok := find(cur); ok {
			return p, true
		}
		cur = h.lookupParentTerminal(ctx, cur)
	}
	return herdrAppPane{}, false
}

func (h hcHost) DetailedSiblings(ctx context.Context, self string) ([]siblingOption, error) {
	if self == "" {
		return nil, errors.New(`active host is "hc" but HC_TERMINAL_ID is not set in this pane`)
	}
	panes, err := h.listPanes(ctx)
	if err != nil {
		return nil, err
	}
	if len(panes) == 0 {
		return nil, errors.New("herdr-app ls returned no terminals")
	}
	selfPane, ok := h.resolveTerminalPane(ctx, panes, self)
	if !ok || selfPane.TabID == "" {
		return nil, fmt.Errorf("terminal %q not found in herdr-app ls", self)
	}
	var siblings []siblingOption
	seen := map[string]bool{}
	for _, p := range panes {
		if p.TabID != selfPane.TabID || p.SubAgent || p.TerminalID == "" || seen[p.TerminalID] {
			continue
		}
		seen[p.TerminalID] = true
		var parts []string
		if p.App != "" {
			parts = append(parts, p.App)
		}
		if p.Name != "" && p.Name != p.App {
			parts = append(parts, p.Name)
		}
		if p.Status != "" {
			parts = append(parts, p.Status)
		}
		siblings = append(siblings, siblingOption{
			Endpoint:    p.TerminalID,
			Description: strings.Join(parts, " · "),
		})
	}
	return siblings, nil
}

func (h hcHost) Siblings(ctx context.Context, self string) ([]string, error) {
	detailed, err := h.DetailedSiblings(ctx, self)
	if err != nil {
		return nil, err
	}
	siblings := make([]string, 0, len(detailed))
	for _, opt := range detailed {
		siblings = append(siblings, opt.Endpoint)
	}
	return siblings, nil
}

// ActiveTabContext identifies the currently visible tab in herdr-app (via
// herdr-app status and ls) when the caller has no HC_TERMINAL_ID.
func (h hcHost) ActiveTabContext(ctx context.Context) (paneID string, anchorEndpoint string, siblings []string, ok bool) {
	panes, err := h.listPanes(ctx)
	if err != nil || len(panes) == 0 {
		return "", "", nil, false
	}
	st, stErr := h.readStatus(ctx)
	tabID := ""
	if stErr == nil {
		if st.Tab != "" {
			for _, p := range panes {
				if p.RawTabID == st.Tab && (st.Space == "" || p.SpaceID == "" || p.SpaceID == st.Space) {
					tabID = p.TabID
					break
				}
			}
		}
		if tabID == "" && st.FocusedPane != "" {
			for _, p := range panes {
				if p.PaneID == st.FocusedPane {
					tabID = p.TabID
					break
				}
			}
		}
		if tabID == "" && st.Agent != "" {
			if p, found := h.resolveTerminalPane(ctx, panes, st.Agent); found {
				tabID = p.TabID
			}
		}
	}
	if tabID == "" {
		for _, p := range panes {
			if p.ActiveSpace && p.ActiveTab && p.TabID != "" {
				tabID = p.TabID
				break
			}
		}
	}
	if tabID == "" {
		for _, p := range panes {
			if p.ActiveTab && p.TabID != "" {
				tabID = p.TabID
				break
			}
		}
	}
	if tabID == "" {
		return "", "", nil, false
	}

	seen := map[string]bool{}
	firstPane := ""
	firstTerm := ""
	for _, p := range panes {
		if p.TabID != tabID || p.SubAgent {
			continue
		}
		if firstPane == "" && p.PaneID != "" {
			firstPane = p.PaneID
		}
		if firstTerm == "" && p.TerminalID != "" {
			firstTerm = p.TerminalID
		}
		if st.FocusedPane != "" && p.PaneID == st.FocusedPane {
			paneID = p.PaneID
			if p.TerminalID != "" {
				anchorEndpoint = p.TerminalID
			}
		}
		if st.Agent != "" && p.TerminalID == st.Agent {
			if paneID == "" {
				paneID = p.PaneID
			}
			anchorEndpoint = p.TerminalID
		}
		if p.TerminalID != "" && !seen[p.TerminalID] {
			seen[p.TerminalID] = true
			siblings = append(siblings, p.TerminalID)
		}
	}
	if paneID == "" {
		paneID = firstPane
	}
	if anchorEndpoint == "" {
		anchorEndpoint = firstTerm
	}
	return paneID, anchorEndpoint, siblings, paneID != "" || len(siblings) > 0
}

func (h hcHost) SpawnRightPane(ctx context.Context, callerPane string, argv []string, focus bool) (string, error) {
	if callerPane == "" {
		return "", errors.New("herdr-app pane ID is empty")
	}
	// herdr-app do pane.split strictly accepts direction, pane, argv, mod, props.
	// Propagate ASIDE_DATA_DIR through env(1) in argv when present.
	spawnArgv := append([]string(nil), argv...)
	if dataDir := os.Getenv("ASIDE_DATA_DIR"); dataDir != "" && len(spawnArgv) > 0 {
		spawnArgv = append([]string{"env", "ASIDE_DATA_DIR=" + dataDir}, spawnArgv...)
	}
	payload := map[string]any{
		"pane":      callerPane,
		"direction": "right",
		"argv":      spawnArgv,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	out, err := runCommandWithEnv(ctx, nil, lookupHCBinary("herdr-app"), "do", "pane.split", string(raw))
	if err != nil {
		return "", fmt.Errorf("herdr-app do pane.split failed: %w", err)
	}
	termID := parseHerdrAppSplitTerminal(out)
	// pane.split focuses the newly created pane; restore caller focus unless asked to focus Aside.
	if !focus {
		if focusRaw, err := json.Marshal(map[string]string{"pane": callerPane}); err == nil {
			_, _ = runCommandWithEnv(ctx, nil, lookupHCBinary("herdr-app"), "do", "pane.focus", string(focusRaw))
		}
	}
	return termID, nil
}

func (h hcHost) SpawnRight(ctx context.Context, self string, argv []string, dir string, focus bool) (string, error) {
	panes, err := h.listPanes(ctx)
	if err != nil {
		return "", fmt.Errorf("herdr-app unavailable: %w", err)
	}
	callerPane := ""
	if self != "" {
		if p, ok := h.resolveTerminalPane(ctx, panes, self); ok {
			callerPane = p.PaneID
		}
	} else if activePane, _, _, ok := h.ActiveTabContext(ctx); ok {
		callerPane = activePane
	}
	if callerPane == "" {
		return "", fmt.Errorf("herdr-app pane not found for terminal %q", self)
	}
	return h.SpawnRightPane(ctx, callerPane, argv, focus)
}

func (hcHost) Focus(ctx context.Context, endpoint string) error {
	if endpoint == "" {
		return nil
	}
	raw, err := json.Marshal(map[string]string{"terminal": endpoint})
	if err != nil {
		return err
	}
	_, err = runCommandWithEnv(ctx, nil, lookupHCBinary("herdr-app"), "do", "pane.focus", string(raw))
	return err
}

// SendPrompt wakes the paired agent via hc send with HC_TERMINAL_ID unset so
// the message arrives as a direct user send rather than a <hc from=...> helper
// report, while keeping hc send's draft_wait and blocked-agent safety.
func (hcHost) SendPrompt(ctx context.Context, endpoint, text string) error {
	if endpoint == "" {
		return errors.New("missing hc terminal endpoint")
	}
	env := stripEnvVar(os.Environ(), "HC_TERMINAL_ID")
	_, err := runCommandWithEnv(ctx, env, lookupHCBinary("hc"), "send", endpoint, text)
	return err
}

type rawHerdrPane struct {
	ID         string            `json:"id"`
	PaneID     string            `json:"pane_id"`
	Pane       string            `json:"pane"`
	TabID      string            `json:"tab_id"`
	Tab        string            `json:"tab"`
	Terminal   string            `json:"terminal"`
	TerminalID string            `json:"terminal_id"`
	App        string            `json:"app"`
	Name       string            `json:"name"`
	Status     string            `json:"status"`
	SubAgents  []json.RawMessage `json:"sub_agents"`
}

func (p rawHerdrPane) normalize(spaceID, rawTabID, scopedTabID string, activeSpace, activeTab bool) herdrAppPane {
	paneID := firstNonEmpty(p.ID, p.PaneID, p.Pane)
	rawTab := firstNonEmpty(p.TabID, p.Tab, rawTabID)
	tabID := scopedTabID
	if tabID == "" {
		if spaceID != "" && rawTab != "" {
			tabID = spaceID + "/" + rawTab
		} else {
			tabID = rawTab
		}
	}
	termID := firstNonEmpty(p.Terminal, p.TerminalID)
	return herdrAppPane{
		PaneID:      paneID,
		SpaceID:     spaceID,
		RawTabID:    rawTab,
		TabID:       tabID,
		TerminalID:  termID,
		App:         p.App,
		Name:        p.Name,
		Status:      p.Status,
		ActiveSpace: activeSpace,
		ActiveTab:   activeTab,
	}
}

func expandHerdrPane(p rawHerdrPane, spaceID, rawTabID, scopedTabID string, activeSpace, activeTab bool) []herdrAppPane {
	norm := p.normalize(spaceID, rawTabID, scopedTabID, activeSpace, activeTab)
	var out []herdrAppPane
	if norm.PaneID != "" || norm.TerminalID != "" {
		out = append(out, norm)
	}
	var collectSubs func(raws []json.RawMessage)
	collectSubs = func(raws []json.RawMessage) {
		for _, raw := range raws {
			trimmed := bytes.TrimSpace(raw)
			if len(trimmed) == 0 {
				continue
			}
			if trimmed[0] == '"' {
				var termID string
				if json.Unmarshal(trimmed, &termID) == nil && termID != "" {
					out = append(out, herdrAppPane{
						PaneID:      norm.PaneID,
						SpaceID:     norm.SpaceID,
						RawTabID:    norm.RawTabID,
						TabID:       norm.TabID,
						TerminalID:  termID,
						ActiveSpace: norm.ActiveSpace,
						ActiveTab:   norm.ActiveTab,
						SubAgent:    true,
					})
				}
				continue
			}
			var sub rawHerdrPane
			if json.Unmarshal(trimmed, &sub) == nil {
				subNorm := sub.normalize(norm.SpaceID, norm.RawTabID, norm.TabID, norm.ActiveSpace, norm.ActiveTab)
				if subNorm.PaneID == "" {
					subNorm.PaneID = norm.PaneID
				}
				subNorm.SubAgent = true
				if subNorm.TerminalID != "" {
					out = append(out, subNorm)
				}
				collectSubs(sub.SubAgents)
			}
		}
	}
	collectSubs(p.SubAgents)
	return out
}

// parseHerdrAppPanes accepts herdr-app ls's spaces → tabs → terminals JSON,
// as well as flat pane arrays and nested window/tab layouts.
func parseHerdrAppPanes(data []byte) ([]herdrAppPane, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, nil
	}
	var flat []rawHerdrPane
	if trimmed[0] == '[' && json.Unmarshal(trimmed, &flat) == nil {
		out := make([]herdrAppPane, 0, len(flat))
		for _, p := range flat {
			out = append(out, expandHerdrPane(p, "", "", "", false, false)...)
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	type rawTab struct {
		ID        string         `json:"id"`
		TabID     string         `json:"tab_id"`
		Active    bool           `json:"active"`
		Panes     []rawHerdrPane `json:"panes"`
		Terminals []rawHerdrPane `json:"terminals"`
	}
	type rawContainer struct {
		ID     string         `json:"id"`
		Active bool           `json:"active"`
		Tabs   []rawTab       `json:"tabs"`
		Panes  []rawHerdrPane `json:"panes"`
	}
	type envelope struct {
		Panes   []rawHerdrPane `json:"panes"`
		Tabs    []rawTab       `json:"tabs"`
		Spaces  []rawContainer `json:"spaces"`
		Windows []rawContainer `json:"windows"`
		Result  *struct {
			Panes   []rawHerdrPane `json:"panes"`
			Tabs    []rawTab       `json:"tabs"`
			Spaces  []rawContainer `json:"spaces"`
			Windows []rawContainer `json:"windows"`
		} `json:"result"`
	}
	var env envelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, err
	}
	collectTab := func(spaceID string, activeSpace bool, tab rawTab, fallbackID string) []herdrAppPane {
		rawTabID := firstNonEmpty(tab.ID, tab.TabID, fallbackID)
		scopedTabID := rawTabID
		if spaceID != "" && rawTabID != "" {
			scopedTabID = spaceID + "/" + rawTabID
		}
		var out []herdrAppPane
		for _, p := range tab.Terminals {
			out = append(out, expandHerdrPane(p, spaceID, rawTabID, scopedTabID, activeSpace, tab.Active)...)
		}
		for _, p := range tab.Panes {
			out = append(out, expandHerdrPane(p, spaceID, rawTabID, scopedTabID, activeSpace, tab.Active)...)
		}
		return out
	}
	collect := func(panes []rawHerdrPane, tabs []rawTab, spaces, windows []rawContainer) []herdrAppPane {
		var out []herdrAppPane
		for _, p := range panes {
			out = append(out, expandHerdrPane(p, "", "", "", false, false)...)
		}
		for i, tab := range tabs {
			out = append(out, collectTab("", false, tab, fmt.Sprintf("tab-%d", i))...)
		}
		for si, sp := range spaces {
			prefix := firstNonEmpty(sp.ID, fmt.Sprintf("s%d", si))
			for ti, tab := range sp.Tabs {
				tabFallback := fmt.Sprintf("tab-%d", ti)
				out = append(out, collectTab(prefix, sp.Active, tab, tabFallback)...)
			}
			for _, p := range sp.Panes {
				out = append(out, expandHerdrPane(p, prefix, prefix, prefix, sp.Active, true)...)
			}
		}
		for wi, w := range windows {
			prefix := firstNonEmpty(w.ID, fmt.Sprintf("w%d", wi))
			for ti, tab := range w.Tabs {
				out = append(out, collectTab(prefix, w.Active, tab, fmt.Sprintf("tab-%d", ti))...)
			}
			for _, p := range w.Panes {
				out = append(out, expandHerdrPane(p, prefix, prefix, prefix, w.Active, true)...)
			}
		}
		return out
	}
	if env.Result != nil {
		if out := collect(env.Result.Panes, env.Result.Tabs, env.Result.Spaces, env.Result.Windows); len(out) > 0 {
			return out, nil
		}
	}
	return collect(env.Panes, env.Tabs, env.Spaces, env.Windows), nil
}

func parseHerdrAppSplitTerminal(data []byte) string {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return ""
	}
	extractPaneObj := func(raw json.RawMessage) string {
		if len(raw) == 0 || raw[0] != '{' {
			return ""
		}
		var p struct {
			Terminal   string `json:"terminal"`
			TerminalID string `json:"terminal_id"`
		}
		if json.Unmarshal(raw, &p) == nil {
			return firstNonEmpty(p.Terminal, p.TerminalID)
		}
		return ""
	}
	var resp struct {
		Terminal   string          `json:"terminal"`
		TerminalID string          `json:"terminal_id"`
		Pane       json.RawMessage `json:"pane"`
		Result     *struct {
			Terminal   string          `json:"terminal"`
			TerminalID string          `json:"terminal_id"`
			Pane       json.RawMessage `json:"pane"`
		} `json:"result"`
	}
	if err := json.Unmarshal(trimmed, &resp); err != nil {
		return ""
	}
	if resp.Result != nil {
		if id := extractPaneObj(resp.Result.Pane); id != "" {
			return id
		}
		if id := firstNonEmpty(resp.Result.Terminal, resp.Result.TerminalID); id != "" {
			return id
		}
	}
	if id := extractPaneObj(resp.Pane); id != "" {
		return id
	}
	return firstNonEmpty(resp.Terminal, resp.TerminalID)
}
