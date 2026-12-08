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
}

func (hcHost) listPanes(ctx context.Context) ([]herdrAppPane, error) {
	out, err := runCommandWithEnv(ctx, nil, "herdr-app", "ls")
	if err != nil {
		return nil, err
	}
	return parseHerdrAppPanes(out)
}

func (h hcHost) Siblings(ctx context.Context, self string) ([]string, error) {
	if self == "" {
		return nil, nil
	}
	panes, err := h.listPanes(ctx)
	if err != nil {
		return nil, err
	}
	tabID := ""
	for _, p := range panes {
		if p.TerminalID == self {
			tabID = p.TabID
			break
		}
	}
	if tabID == "" {
		return nil, nil
	}
	var siblings []string
	seen := map[string]bool{}
	for _, p := range panes {
		if p.TabID == tabID && p.TerminalID != "" && !seen[p.TerminalID] {
			seen[p.TerminalID] = true
			siblings = append(siblings, p.TerminalID)
		}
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
	payload := map[string]any{
		"pane":      callerPane,
		"direction": "right",
		"argv":      argv,
		"focus":     focus,
	}
	if dir != "" {
		payload["cwd"] = dir
	}
	if dataDir := os.Getenv("ASIDE_DATA_DIR"); dataDir != "" {
		payload["env"] = map[string]string{"ASIDE_DATA_DIR": dataDir}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	out, err := runCommandWithEnv(ctx, nil, "herdr-app", "do", "pane.split", string(raw))
	if err != nil {
		return "", fmt.Errorf("herdr-app do pane.split failed: %w", err)
	}
	return parseHerdrAppSplitTerminal(out), nil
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
}

func (p rawHerdrPane) normalize(defaultTab string) herdrAppPane {
	paneID := firstNonEmpty(p.ID, p.PaneID, p.Pane)
	tabID := firstNonEmpty(p.TabID, p.Tab, defaultTab)
	termID := firstNonEmpty(p.Terminal, p.TerminalID)
	return herdrAppPane{PaneID: paneID, TabID: tabID, TerminalID: termID}
}

// parseHerdrAppPanes accepts flat pane arrays as well as nested window/tab
// layouts returned by herdr-app ls.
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
		ID    string         `json:"id"`
		TabID string         `json:"tab_id"`
		Panes []rawHerdrPane `json:"panes"`
	}
	type rawWindow struct {
		ID    string         `json:"id"`
		Tabs  []rawTab       `json:"tabs"`
		Panes []rawHerdrPane `json:"panes"`
	}
	type envelope struct {
		Panes   []rawHerdrPane `json:"panes"`
		Tabs    []rawTab       `json:"tabs"`
		Windows []rawWindow    `json:"windows"`
		Result  *struct {
			Panes   []rawHerdrPane `json:"panes"`
			Tabs    []rawTab       `json:"tabs"`
			Windows []rawWindow    `json:"windows"`
		} `json:"result"`
	}
	var env envelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, err
	}
	collect := func(panes []rawHerdrPane, tabs []rawTab, windows []rawWindow) []herdrAppPane {
		var out []herdrAppPane
		for _, p := range panes {
			if norm := p.normalize(""); norm.PaneID != "" || norm.TerminalID != "" {
				out = append(out, norm)
			}
		}
		for i, tab := range tabs {
			tabID := firstNonEmpty(tab.ID, tab.TabID, fmt.Sprintf("tab-%d", i))
			for _, p := range tab.Panes {
				if norm := p.normalize(tabID); norm.PaneID != "" || norm.TerminalID != "" {
					out = append(out, norm)
				}
			}
		}
		for wi, w := range windows {
			for ti, tab := range w.Tabs {
				tabID := firstNonEmpty(tab.ID, tab.TabID, fmt.Sprintf("w%d-tab-%d", wi, ti))
				for _, p := range tab.Panes {
					if norm := p.normalize(tabID); norm.PaneID != "" || norm.TerminalID != "" {
						out = append(out, norm)
					}
				}
			}
			for _, p := range w.Panes {
				if norm := p.normalize(w.ID); norm.PaneID != "" || norm.TerminalID != "" {
					out = append(out, norm)
				}
			}
		}
		return out
	}
	if env.Result != nil {
		if out := collect(env.Result.Panes, env.Result.Tabs, env.Result.Windows); len(out) > 0 {
			return out, nil
		}
	}
	return collect(env.Panes, env.Tabs, env.Windows), nil
}

func parseHerdrAppSplitTerminal(data []byte) string {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return ""
	}
	var resp struct {
		Terminal   string `json:"terminal"`
		TerminalID string `json:"terminal_id"`
		Pane       *struct {
			Terminal   string `json:"terminal"`
			TerminalID string `json:"terminal_id"`
		} `json:"pane"`
		Result *struct {
			Terminal   string `json:"terminal"`
			TerminalID string `json:"terminal_id"`
			Pane       *struct {
				Terminal   string `json:"terminal"`
				TerminalID string `json:"terminal_id"`
			} `json:"pane"`
		} `json:"result"`
	}
	if err := json.Unmarshal(trimmed, &resp); err != nil {
		return ""
	}
	if resp.Result != nil {
		if resp.Result.Pane != nil {
			if id := firstNonEmpty(resp.Result.Pane.Terminal, resp.Result.Pane.TerminalID); id != "" {
				return id
			}
		}
		if id := firstNonEmpty(resp.Result.Terminal, resp.Result.TerminalID); id != "" {
			return id
		}
	}
	if resp.Pane != nil {
		if id := firstNonEmpty(resp.Pane.Terminal, resp.Pane.TerminalID); id != "" {
			return id
		}
	}
	return firstNonEmpty(resp.Terminal, resp.TerminalID)
}
