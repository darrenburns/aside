package app

import (
	"fmt"
	"strings"
)

// Octicons Nerd Font glyphs (Symbols Nerd Font Mono, bundled by libghostty).
const (
	nfGitBranch = "\uf418"
	nfGitPR     = "\uf407"
	nfMail      = "\uf42f"
)

type nerdFontsMode int

const (
	nerdFontsAuto nerdFontsMode = iota
	nerdFontsOn
	nerdFontsOff
)

func parseNerdFontsMode(value string) (nerdFontsMode, error) {
	switch normalizeCLIValue(value) {
	case "", "auto":
		return nerdFontsAuto, nil
	case "true", "on", "yes", "1":
		return nerdFontsOn, nil
	case "false", "off", "no", "0":
		return nerdFontsOff, nil
	default:
		return nerdFontsAuto, fmt.Errorf("invalid --nerd-fonts value %q (expected \"auto\", \"true\", or \"false\")", value)
	}
}

// detectLibghostty reports whether the current environment indicates a
// libghostty-based terminal (such as Ghostty or Herdr), which bundles
// Symbols Nerd Font fallback natively.
func detectLibghostty(getenv func(string) string) bool {
	if getenv == nil {
		return false
	}
	termProgram := strings.ToLower(strings.TrimSpace(getenv("TERM_PROGRAM")))
	switch termProgram {
	case "ghostty", "herdr", "herder":
		return true
	}
	if strings.Contains(strings.ToLower(getenv("TERM")), "ghostty") {
		return true
	}
	for _, key := range []string{
		"GHOSTTY_RESOURCES_DIR",
		"GHOSTTY_BIN_DIR",
		"HC_TERMINAL_ID",
		"HC_SESSION",
		"HC_SOCKET",
		"HERDR_SESSION",
	} {
		if strings.TrimSpace(getenv(key)) != "" {
			return true
		}
	}
	return false
}

func resolveNerdFontsEnabled(mode nerdFontsMode, getenv func(string) string) bool {
	switch mode {
	case nerdFontsOn:
		return true
	case nerdFontsOff:
		return false
	default:
		return detectLibghostty(getenv)
	}
}
