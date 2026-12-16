package app

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func setupTestHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	return home
}

func TestSetupInstallsAndUpdatesBundledSkill(t *testing.T) {
	want, err := os.ReadFile("../../skills/aside-review/SKILL.md")
	require.NoError(t, err)
	home := setupTestHome(t)
	t.Setenv("PATH", "")
	t.Chdir(t.TempDir())
	path := filepath.Join(home, ".claude", "skills", "aside-review", "SKILL.md")
	setup := func(status string) os.FileInfo {
		t.Helper()
		var out strings.Builder
		require.NoError(t, run([]string{"setup"}, nil, &out, io.Discard))
		require.Contains(t, out.String(), status)
		require.Contains(t, out.String(), path)
		content, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, want, content)
		info, err := os.Stat(path)
		require.NoError(t, err)
		return info
	}

	installed := setup("Installed")
	require.True(t, os.SameFile(installed, setup("up to date")), "an identical skill should not be rewritten")
	require.NoError(t, os.WriteFile(path, []byte("old skill"), 0600))
	other := filepath.Join(filepath.Dir(path), "notes.md")
	require.NoError(t, os.WriteFile(other, []byte("keep me"), 0600))
	setup("Updated")
	data, err := os.ReadFile(other)
	require.NoError(t, err)
	require.Equal(t, "keep me", string(data))
}

func TestSetupClaudeConfigDir(t *testing.T) {
	home := setupTestHome(t)
	t.Chdir(t.TempDir())
	config := filepath.Join(t.TempDir(), "work profile")
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	var out strings.Builder
	require.NoError(t, run([]string{"setup"}, nil, &out, io.Discard))
	require.FileExists(t, filepath.Join(config, "skills", "aside-review", "SKILL.md"))
	require.NoFileExists(t, filepath.Join(config, "settings.json"))
	require.NoDirExists(t, filepath.Join(home, ".claude"))

	t.Setenv("CLAUDE_CONFIG_DIR", "relative")
	require.ErrorContains(t, run([]string{"setup"}, nil, io.Discard, io.Discard), "absolute")
}

func TestSetupPreservesLinkedSkills(t *testing.T) {
	setupTestHome(t)
	for _, linkFile := range []bool{false, true} {
		name := "directory"
		if linkFile {
			name = "file"
		}
		t.Run(name, func(t *testing.T) {
			config := t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", config)
			clone := t.TempDir()
			source := filepath.Join(clone, "SKILL.md")
			dest := filepath.Join(config, "skills", "aside-review")
			target := clone
			if linkFile {
				dest = filepath.Join(dest, "SKILL.md")
				target = source
			}
			require.NoError(t, os.MkdirAll(filepath.Dir(dest), 0700))
			require.NoError(t, os.Symlink(target, dest))
			setup := func() error { return run([]string{"setup"}, nil, io.Discard, io.Discard) }
			require.ErrorContains(t, setup(), "symlink")
			require.NoFileExists(t, source)
			require.NoError(t, os.WriteFile(source, []byte("local edits"), 0600))
			require.ErrorContains(t, setup(), "symlink")
			data, err := os.ReadFile(source)
			require.NoError(t, err)
			require.Equal(t, "local edits", string(data))

			current, err := os.ReadFile("../../skills/aside-review/SKILL.md")
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(source, current, 0600))
			require.NoError(t, setup())
			got, err := os.Readlink(dest)
			require.NoError(t, err)
			require.Equal(t, target, got)
		})
	}
}

func TestSetupHelpAndInvalidArgumentsDoNotInstall(t *testing.T) {
	home := setupTestHome(t)
	for _, args := range [][]string{{"--help"}, {"setup", "--help"}} {
		var help strings.Builder
		require.NoError(t, run(args, nil, io.Discard, &help))
		require.Contains(t, help.String(), "aside setup")
		require.Contains(t, help.String(), "Claude Code")
	}
	for _, arg := range []string{"--unknown", "unexpected"} {
		require.Error(t, run([]string{"setup", arg}, nil, io.Discard, io.Discard))
	}
	require.NoDirExists(t, filepath.Join(home, ".claude"))
}
