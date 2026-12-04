//go:build windows

package winsec

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestEvaluatePrivateKeyReaders(t *testing.T) {
	trusted := []aclEntry{allow(sidAdministrators, maskAll), allow(sidLocalSystem, maskAll)}
	for _, tc := range []struct {
		name    string
		extra   aclEntry
		self    string
		wantErr bool
	}{
		{"service account may read", allow(sidService, maskRead), sidService, false},
		{"Users may not read", allow(sidUsers, maskRead), sidService, true},
		{"Everyone generic read", allow(sidEveryone, 0x80000000), sidService, true},
		{"service read when not running as it", allow(sidService, maskRead), "", true},
		{"inherit-only read is ignored", inheritOnly(sidUsers, maskRead), sidService, false},
		{"deny is ignored", deny(sidUsers, maskRead), sidService, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := fileSec{owner: sidAdministrators, dacl: append(append([]aclEntry{}, trusted...), tc.extra)}
			if err := evaluatePrivateKeyReaders(fs, tc.self); (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}

	// Console mode on an installed host: Axiom runs as an administrator, and
	// the key's ACL grants the service account read.
	fs := fileSec{owner: sidAdministrators, dacl: append(append([]aclEntry{}, trusted...), allow(sidService, maskRead))}
	if err := evaluatePrivateKeyReaders(fs, sidRandomUser, sidService); err != nil {
		t.Errorf("service-account reader refused when running as another account: %v", err)
	}
}

// The service account's write access on a directory is tolerated only for
// callers that ask for it (the audit and state directories).
func TestEvaluateProtectedDir_ServiceWriteNeedsOptIn(t *testing.T) {
	ds := fileSec{owner: sidAdministrators, protected: true, dacl: []aclEntry{
		allow(sidAdministrators, maskAll), allow(sidLocalSystem, maskAll), allow(sidService, maskModify),
	}}
	if err := evaluateProtectedDir(ds, ""); err == nil {
		t.Error("service write accepted without the opt-in")
	}
	if err := evaluateProtectedDir(ds, sidService); err != nil {
		t.Errorf("service write refused with the opt-in: %v", err)
	}
}

// A junction in the directory chain is refused: its security descriptor is
// the target's, but the walk would continue with the junction's own parent.
func TestRequireProtectedAncestry_RejectsJunctionAncestor(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(dir, "junc")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, target).CombinedOutput(); err != nil {
		t.Skipf("cannot create junction for test: %v (%s)", err, out)
	}
	err := RequireProtectedAncestry(filepath.Join(junction, "config.yaml"), false)
	if err == nil || !strings.Contains(err.Error(), "reparse point") {
		t.Fatalf("RequireProtectedAncestry through a junction = %v, want a reparse-point error", err)
	}
}

// Config, certificates and keys get the leaf checks too: a user-owned file
// is refused.
func TestValidateTrustedFile_RejectsUserOwnedFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "server.key")
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []bool{false, true} {
		if err := ValidateTrustedFile(p, key); err == nil {
			t.Errorf("ValidateTrustedFile(privateKey=%v) on a user-owned temp file = nil, want an error", key)
		}
	}
}
