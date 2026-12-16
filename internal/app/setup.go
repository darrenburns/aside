package app

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/darrenburns/aside/skills"
)

func runSetupCLI(args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("aside setup", flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() {
		fmt.Fprintln(errOut, `Usage: aside setup

Install or update the bundled aside-review skill for Claude Code.
Writes ~/.claude/skills/aside-review/SKILL.md, using CLAUDE_CONFIG_DIR
in place of ~/.claude when set. Leaves symlinks and MCP settings alone.`)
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

	config := os.Getenv("CLAUDE_CONFIG_DIR")
	if config == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		config = filepath.Join(home, ".claude")
	} else if !filepath.IsAbs(config) {
		return errors.New("CLAUDE_CONFIG_DIR must be an absolute path")
	}
	return installClaudeSkill(config, out)
}

func installClaudeSkill(config string, out io.Writer) error {
	dir := filepath.Join(config, "skills", "aside-review")
	path := filepath.Join(dir, "SKILL.md")
	action := "Installed"
	info, err := os.Stat(path)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		current, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Equal(current, skills.AsideReview) {
			fmt.Fprintf(out, "Claude Code skill is up to date at %s\n", path)
			return nil
		}
		action = "Updated"
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	// Earlier setup instructions linked the skill directory to a checkout.
	// Accept a matching link above, but never update the checkout through it.
	for _, p := range []string{filepath.Dir(dir), dir, path} {
		info, err := os.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symlink. Update the linked skill or move the link aside and rerun 'aside setup'", p)
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := atomicWriteFile(path, skills.AsideReview, ".skill-*"); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s Claude Code skill at %s\n", action, path)
	return nil
}
