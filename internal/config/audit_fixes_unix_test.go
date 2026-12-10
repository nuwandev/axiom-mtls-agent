//go:build unix

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An action or identity with no settings used to be stored as nil and
// dereferenced, panicking the agent at startup or on a SIGHUP reload.
func TestLoad_RejectsEntriesWithNoSettings(t *testing.T) {
	for name, edit := range map[string]func(string) string{
		"action": func(y string) string {
			return strings.Replace(y, "actions:\n", "actions:\n  empty.action:\n", 1)
		},
		"identity": func(y string) string {
			return strings.Replace(y, "  identities:\n", "  identities:\n    empty-identity:\n", 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadWith(t, func(y, _ string) string { return edit(y) })
			if err == nil {
				t.Fatal("Load accepted an entry with no settings")
			}
		})
	}
}

func mkdirMode(t *testing.T, path string, mode os.FileMode) string {
	t.Helper()
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

// A symlinked directory in the path is judged on where it really points,
// including the directories above that target: otherwise a script reached
// through /opt/app -> <untrusted>/app passes while whoever controls
// <untrusted> can swap the real directory.
func TestRequireSecureParentDir_WalksAboveASymlinkedDirectory(t *testing.T) {
	base := t.TempDir()
	secure := mkdirMode(t, filepath.Join(base, "secure"), 0o755)
	open := mkdirMode(t, filepath.Join(base, "open"), 0o777) // writable by anyone, no sticky bit
	real := mkdirMode(t, filepath.Join(open, "real"), 0o755)
	if err := os.Symlink(real, filepath.Join(secure, "scripts")); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(secure, "scripts", "deploy.sh")

	err := requireSecureParentDir(target, true)
	if err == nil || !strings.Contains(err.Error(), open) {
		t.Fatalf("requireSecureParentDir = %v, want an error naming %s", err, open)
	}

	// The same layout without the writable directory above the target passes.
	if err := os.Chmod(open, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := requireSecureParentDir(target, true); err != nil {
		t.Fatalf("secure symlinked layout rejected: %v", err)
	}
}

// The sticky bit stops other users replacing entries, but not the
// directory's owner, so an untrusted owner is still refused.
func TestRequireSecureParentDir_StickyDirectoryStillNeedsATrustedOwner(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("run as a non-root user")
	}
	// Directly under the system temp directory, so every ancestor is
	// root-owned and only the sticky directory itself is in question.
	dir, err := os.MkdirTemp("", "axiom-sticky-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := requireSecureParentDir(dir, false); err != nil {
		t.Skipf("system temp directory is not root-owned here: %v", err)
	}
	if err := os.Chmod(dir, 0o777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "deploy.sh")

	if err := requireSecureParentDir(target, false); err == nil {
		t.Fatal("a sticky directory owned by a non-root user was accepted in strict mode")
	}
	if err := requireSecureParentDir(target, true); err != nil {
		t.Fatalf("with the development opt-in: %v", err)
	}
}

// A directory that does not exist yet is judged by the directories above it,
// including the real ones behind a symlink: whoever can write there decides
// what gets created.
func TestRequireSecureParentDir_MissingDirectoryIsJudgedByItsAncestors(t *testing.T) {
	base := t.TempDir()
	secure := mkdirMode(t, filepath.Join(base, "secure"), 0o755)
	open := mkdirMode(t, filepath.Join(base, "open"), 0o777)

	if err := requireSecureParentDir(filepath.Join(open, "logs", "audit.log"), true); err == nil || !strings.Contains(err.Error(), open) {
		t.Fatalf("missing directory under an open one = %v, want an error naming %s", err, open)
	}

	if err := os.Symlink(filepath.Join(open, "logs"), filepath.Join(secure, "logs")); err != nil {
		t.Fatal(err)
	}
	if err := requireSecureParentDir(filepath.Join(secure, "logs", "audit.log"), true); err == nil {
		t.Fatal("a dangling symlink in the path was accepted")
	}

	real := mkdirMode(t, filepath.Join(open, "real"), 0o755)
	if err := os.Symlink(real, filepath.Join(secure, "data")); err != nil {
		t.Fatal(err)
	}
	if err := requireSecureParentDir(filepath.Join(secure, "data", "sub", "jobs.state"), true); err == nil || !strings.Contains(err.Error(), open) {
		t.Fatalf("missing directory behind a symlink = %v, want an error naming %s", err, open)
	}

	if err := requireSecureParentDir(filepath.Join(secure, "missing", "audit.log"), true); err != nil {
		t.Fatalf("missing directory under trusted ones: %v", err)
	}
}
