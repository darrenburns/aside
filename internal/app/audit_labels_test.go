package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuditNarrowSidebarKeepsNamesAndStatus(tt *testing.T) {
	body := strings.Repeat("line\n", 200)
	a := auditApp(tt, auditFiles{"handler.go": "a\n", "server.go": "a\n"}, auditFiles{"handler.go": body, "server.go": body}, nil)
	screen := auditScreen(a, 70, 16)
	for _, name := range []string{"handler", "server"} {
		require.Contains(tt, screen, "M "+name+".go")
	}
}

func TestAuditModeOnlyChangeIsLabelled(tt *testing.T) {
	a := auditApp(tt, auditFiles{"run.sh": "echo hi\n"}, nil, func(dir string) {
		require.NoError(tt, os.Chmod(filepath.Join(dir, "run.sh"), 0o755))
	})
	require.Equal(tt, []string{"run.sh"}, a.paths)
	status, _ := diffFileStatus(a.files["run.sh"])
	require.Equal(tt, "M", status)
	require.Contains(tt, auditScreen(a, 120, 16), "Mode changed 100644 → 100755")
	a.toggleIgnoreWhitespace()
	require.Equal(tt, []string{"run.sh"}, a.paths, "a mode change is not a whitespace change")
}

func TestAuditLargeUntrackedFileIsAdded(tt *testing.T) {
	a := auditApp(tt, auditFiles{"a.txt": "a\n"}, nil, func(dir string) {
		require.NoError(tt, os.WriteFile(filepath.Join(dir, "big.txt"), make([]byte, maxContentBytes+1), 0o644))
	})
	status, _ := diffFileStatus(a.files["big.txt"])
	require.Equal(tt, "A", status)
}

func TestAuditUnreadableFileDoesNotHideOthers(tt *testing.T) {
	a := auditApp(tt, auditFiles{"a.txt": "a\n"}, auditFiles{"b.txt": "b\n"}, func(dir string) {
		secret := filepath.Join(dir, "secret.txt")
		require.NoError(tt, os.WriteFile(secret, []byte("s\n"), 0o000))
		if _, err := os.ReadFile(secret); err == nil {
			tt.Skip("this user can read every file")
		}
	})
	require.ElementsMatch(tt, []string{"b.txt", "secret.txt"}, a.paths)
}

func TestAuditEmptySHA256Repository(tt *testing.T) {
	dir := tt.TempDir()
	if out, err := exec.Command("git", "init", "-q", "--object-format=sha256", dir).CombinedOutput(); err != nil {
		tt.Skip(string(out))
	}
	require.NoError(tt, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644))
	snap, err := captureWorkingTree(dir)
	require.NoError(tt, err)
	require.Contains(tt, snap.Diff, "a.txt")
}
