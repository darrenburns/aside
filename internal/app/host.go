package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ErrHostUnavailable indicates no terminal multiplexer host can execute the operation.
var ErrHostUnavailable = errors.New("no terminal host active")

// errSiblingsUnsupported marks hosts that do not support listing same-tab siblings.
var errSiblingsUnsupported = errors.New("siblings unsupported")

// HostEndpoint identifies an agent or Aside terminal in a host-neutral way.
type HostEndpoint struct {
	Host     string `json:"host,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
}

func (e HostEndpoint) Empty() bool {
	return e.Host == "" || e.Endpoint == ""
}

func (e HostEndpoint) Key() string {
	return e.Host + ":" + e.Endpoint
}

// TerminalHost isolates terminal-multiplexer specifics (identity, same-tab
// sibling discovery, splitting, focusing, and waking a paired agent) so
// Aside's registry, socket protocol, and bindings stay host-agnostic.
type TerminalHost interface {
	Name() string
	Self() (endpoint string, ok bool)
	Siblings(ctx context.Context, self string) ([]string, error)
	SpawnRight(ctx context.Context, self string, argv []string, dir string, focus bool) (string, error)
	Focus(ctx context.Context, endpoint string) error
	SendPrompt(ctx context.Context, endpoint, text string) error
}

type hostConfig struct {
	Launcher        string // auto, hc, custom, none
	OpenCommand     string
	FocusCommand    string
	SendCommand     string
	SiblingsCommand string
	ReuseScope      string // tab (default), global
}

func resolveTerminalHost(cfg hostConfig) TerminalHost {
	mode := normalizeCLIValue(cfg.Launcher)
	switch mode {
	case "hc":
		return hcHost{}
	case "custom":
		return customHost{cfg: cfg}
	case "none":
		return noneHost{}
	case "", "auto":
		if strings.TrimSpace(cfg.OpenCommand) != "" || strings.TrimSpace(cfg.SendCommand) != "" {
			return customHost{cfg: cfg}
		}
		if strings.TrimSpace(os.Getenv("HC_TERMINAL_ID")) != "" ||
			strings.TrimSpace(os.Getenv("HC_SESSION")) != "" ||
			strings.TrimSpace(os.Getenv("HC_SOCKET")) != "" {
			return hcHost{}
		}
		return noneHost{}
	default:
		return noneHost{}
	}
}

func hostByName(name string, cfg hostConfig) TerminalHost {
	switch normalizeCLIValue(name) {
	case "hc":
		return hcHost{}
	case "custom":
		return customHost{cfg: cfg}
	case "none", "":
		return noneHost{}
	default:
		return resolveTerminalHost(cfg)
	}
}

// noneHost serves plain terminals (Ghostty, iTerm2, Terminal.app, etc.).
type noneHost struct{}

func (noneHost) Name() string         { return "none" }
func (noneHost) Self() (string, bool) { return "", false }
func (noneHost) Siblings(context.Context, string) ([]string, error) {
	return nil, fmt.Errorf(`%w: active host is "none" — run inside Herder or set launcher: hc/custom in ~/.config/aside/config.yaml`, errSiblingsUnsupported)
}
func (noneHost) SpawnRight(context.Context, string, []string, string, bool) (string, error) {
	return "", ErrHostUnavailable
}
func (noneHost) Focus(context.Context, string) error { return nil }
func (noneHost) SendPrompt(context.Context, string, string) error {
	return ErrHostUnavailable
}

// customHost delegates host operations to shell command templates configured in
// aside/config.yaml so any terminal multiplexer can integrate without Go code.
type customHost struct {
	cfg hostConfig
}

func (customHost) Name() string { return "custom" }

func (customHost) Self() (string, bool) {
	id := strings.TrimSpace(os.Getenv("ASIDE_ENDPOINT"))
	return id, id != ""
}

func (h customHost) Siblings(ctx context.Context, self string) ([]string, error) {
	if strings.TrimSpace(h.cfg.SiblingsCommand) == "" {
		return nil, fmt.Errorf(`%w: active host is "custom" without siblings-command — set siblings-command in ~/.config/aside/config.yaml`, errSiblingsUnsupported)
	}
	cmdStr := expandCommandTemplate(h.cfg.SiblingsCommand, map[string]string{
		"self":     self,
		"endpoint": self,
	})
	out, err := runLauncherShell(ctx, "", cmdStr)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, line := range strings.Split(out, "\n") {
		if id := strings.TrimSpace(line); id != "" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (h customHost) SpawnRight(ctx context.Context, self string, argv []string, dir string, _ bool) (string, error) {
	if strings.TrimSpace(h.cfg.OpenCommand) == "" {
		return "", errors.New("launcher is custom but open-command is empty")
	}
	bin, reviewID, owner, instance := "", "", "", ""
	if len(argv) > 0 {
		bin = argv[0]
	}
	for i := 1; i < len(argv)-1; i++ {
		switch argv[i] {
		case "--review":
			reviewID = argv[i+1]
		case "--owner":
			owner = argv[i+1]
		case "--instance":
			instance = argv[i+1]
		}
	}
	var quotedArgs []string
	if dataDir := os.Getenv("ASIDE_DATA_DIR"); dataDir != "" {
		quotedArgs = append(quotedArgs, "ASIDE_DATA_DIR="+shellQuote(dataDir))
	}
	for _, arg := range argv {
		quotedArgs = append(quotedArgs, shellQuote(arg))
	}
	cmdStr := expandCommandTemplate(h.cfg.OpenCommand, map[string]string{
		"aside":     bin,
		"review_id": reviewID,
		"repo":      dir,
		"owner":     owner,
		"instance":  instance,
		"self":      self,
		"command":   strings.Join(quotedArgs, " "),
	})
	out, err := runLauncherShell(ctx, dir, cmdStr)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func (h customHost) Focus(ctx context.Context, endpoint string) error {
	if endpoint == "" || strings.TrimSpace(h.cfg.FocusCommand) == "" {
		return nil
	}
	cmdStr := expandCommandTemplate(h.cfg.FocusCommand, map[string]string{
		"endpoint": endpoint,
		"pane_id":  endpoint,
	})
	_, err := runLauncherShell(ctx, "", cmdStr)
	return err
}

func (h customHost) SendPrompt(ctx context.Context, endpoint, text string) error {
	if strings.TrimSpace(h.cfg.SendCommand) == "" {
		return ErrHostUnavailable
	}
	cmdStr := expandCommandTemplate(h.cfg.SendCommand, map[string]string{
		"endpoint": endpoint,
		"pane_id":  endpoint,
		"text":     text,
	})
	_, err := runLauncherShell(ctx, "", cmdStr)
	return err
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func expandCommandTemplate(tmpl string, vars map[string]string) string {
	out := tmpl
	for k, v := range vars {
		// {{command}} is already shell-quoted per argument.
		if k == "command" {
			out = strings.ReplaceAll(out, "{{"+k+"}}", v)
			continue
		}
		out = strings.ReplaceAll(out, "{{"+k+"}}", shellQuote(v))
	}
	return out
}

func runCommandWithEnv(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	if env != nil {
		cmd.Env = env
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("%s %s: %s: %w", name, strings.Join(args, " "), msg, err)
		}
		return nil, fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return out, nil
}

func runLauncherShell(ctx context.Context, dir, script string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", script)
	if dir != "" {
		cmd.Dir = dir
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return "", fmt.Errorf("launcher: %s: %w", msg, err)
		}
		return "", fmt.Errorf("launcher: %w", err)
	}
	return string(out), nil
}

func stripEnvVar(env []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env))
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			continue
		}
		out = append(out, entry)
	}
	return out
}
