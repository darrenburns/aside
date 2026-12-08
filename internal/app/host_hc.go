package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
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
	PaneID     string
	TabID      string
	TerminalID string
	App        string
	Name       string
	Status     string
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

func (hcHost) listPanes(ctx context.Context) ([]herdrAppPane, error) {
	out, err := runCommandWithEnv(ctx, nil, "herdr-app", "ls")
	if err != nil {
		return nil, err
	}
	return parseHerdrAppPanes(out)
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
	tabID := ""
	for _, p := range panes {
		if p.TerminalID == self {
			tabID = p.TabID
			break
		}
	}
	if tabID == "" {
		return nil, fmt.Errorf("terminal %q not found in herdr-app ls", self)
	}
	var siblings []siblingOption
	seen := map[string]bool{}
	for _, p := range panes {
		if p.TabID != tabID || p.TerminalID == "" || seen[p.TerminalID] {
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

func (h hcHost) SpawnRight(ctx context.Context, self string, argv []string, dir string, focus bool) (string, error) {
	panes, err := h.listPanes(ctx)
	if err != nil {
		return "", fmt.Errorf("herdr-app unavailable: %w", err)
	}
	callerPane := ""
	for _, p := range panes {
		if p.TerminalID == self {
			callerPane = p.PaneID
			break
		}
	}
	if callerPane == "" {
		return "", fmt.Errorf("herdr-app pane not found for terminal %q", self)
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
	out, err := runCommandWithEnv(ctx, nil, "herdr-app", "do", "pane.split", string(raw))
	if err != nil {
		return "", fmt.Errorf("herdr-app do pane.split failed: %w", err)
	}
	termID := parseHerdrAppSplitTerminal(out)
	// pane.split focuses the newly created pane; restore caller focus unless asked to focus Aside.
	if !focus {
		if focusRaw, err := json.Marshal(map[string]string{"pane": callerPane}); err == nil {
			_, _ = runCommandWithEnv(ctx, nil, "herdr-app", "do", "pane.focus", string(focusRaw))
		}
	}
	return termID, nil
}

func (hcHost) Focus(ctx context.Context, endpoint string) error {
	if endpoint == "" {
		return nil
	}
	raw, err := json.Marshal(map[string]string{"terminal": endpoint})
	if err != nil {
		return err
	}
	_, err = runCommandWithEnv(ctx, nil, "herdr-app", "do", "pane.focus", string(raw))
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
	_, err := runCommandWithEnv(ctx, env, "hc", "send", endpoint, text)
	return err
}

type rawHerdrPane struct {
	ID         string `json:"id"`
	PaneID     string `json:"pane_id"`
	Pane       string `json:"pane"`
	TabID      string `json:"tab_id"`
	Tab        string `json:"tab"`
	Terminal   string `json:"terminal"`
	TerminalID string `json:"terminal_id"`
	App        string `json:"app"`
	Name       string `json:"name"`
	Status     string `json:"status"`
}

func (p rawHerdrPane) normalize(defaultTab string) herdrAppPane {
	paneID := firstNonEmpty(p.ID, p.PaneID, p.Pane)
	tabID := firstNonEmpty(p.TabID, p.Tab, defaultTab)
	termID := firstNonEmpty(p.Terminal, p.TerminalID)
	return herdrAppPane{PaneID: paneID, TabID: tabID, TerminalID: termID, App: p.App, Name: p.Name, Status: p.Status}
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
			if norm := p.normalize(""); norm.PaneID != "" || norm.TerminalID != "" {
				out = append(out, norm)
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	type rawTab struct {
		ID        string         `json:"id"`
		TabID     string         `json:"tab_id"`
		Panes     []rawHerdrPane `json:"panes"`
		Terminals []rawHerdrPane `json:"terminals"`
	}
	type rawContainer struct {
		ID    string         `json:"id"`
		Tabs  []rawTab       `json:"tabs"`
		Panes []rawHerdrPane `json:"panes"`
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
	collectTab := func(tab rawTab, fallbackID string) []herdrAppPane {
		tabID := firstNonEmpty(tab.ID, tab.TabID, fallbackID)
		var out []herdrAppPane
		for _, p := range tab.Terminals {
			if norm := p.normalize(tabID); norm.PaneID != "" || norm.TerminalID != "" {
				out = append(out, norm)
			}
		}
		for _, p := range tab.Panes {
			if norm := p.normalize(tabID); norm.PaneID != "" || norm.TerminalID != "" {
				out = append(out, norm)
			}
		}
		return out
	}
	collect := func(panes []rawHerdrPane, tabs []rawTab, spaces, windows []rawContainer) []herdrAppPane {
		var out []herdrAppPane
		for _, p := range panes {
			if norm := p.normalize(""); norm.PaneID != "" || norm.TerminalID != "" {
				out = append(out, norm)
			}
		}
		for i, tab := range tabs {
			out = append(out, collectTab(tab, fmt.Sprintf("tab-%d", i))...)
		}
		for si, sp := range spaces {
			prefix := firstNonEmpty(sp.ID, fmt.Sprintf("s%d", si))
			for ti, tab := range sp.Tabs {
				tabFallback := fmt.Sprintf("%s-tab-%d", prefix, ti)
				out = append(out, collectTab(tab, tabFallback)...)
			}
			for _, p := range sp.Panes {
				if norm := p.normalize(prefix); norm.PaneID != "" || norm.TerminalID != "" {
					out = append(out, norm)
				}
			}
		}
		for wi, w := range windows {
			prefix := firstNonEmpty(w.ID, fmt.Sprintf("w%d", wi))
			for ti, tab := range w.Tabs {
				out = append(out, collectTab(tab, fmt.Sprintf("%s-tab-%d", prefix, ti))...)
			}
			for _, p := range w.Panes {
				if norm := p.normalize(prefix); norm.PaneID != "" || norm.TerminalID != "" {
					out = append(out, norm)
				}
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
