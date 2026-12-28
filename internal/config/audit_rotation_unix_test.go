//go:build unix

package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func loadWithAudit(t *testing.T, auditLines, rest string) (*Config, error) {
	t.Helper()
	dir := t.TempDir()
	script := writeFixture(t, dir, "deploy.sh", "#!/bin/sh\n", 0o750)
	ca := writeFixture(t, dir, "ca.crt", testCertPEM, 0o640)
	cert := writeFixture(t, dir, "server.crt", testCertPEM, 0o640)
	key := writeFixture(t, dir, "server.key", testKeyPEM, 0o600)
	rest = strings.ReplaceAll(rest, "DIR", dir)
	return Load(writeFixture(t, dir, "config.yaml", baseYAML(dir, script, ca, cert, key)+auditLines+rest, 0o640))
}

func TestLoad_AuditRotationIsOffByDefault(t *testing.T) {
	cfg, err := loadWithAudit(t, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AuditMaxBytes != 0 {
		t.Errorf("AuditMaxBytes = %d, want 0: an upgrade must not start deleting audit records", cfg.AuditMaxBytes)
	}
}

func TestLoad_AuditRotationBounds(t *testing.T) {
	for name, tc := range map[string]struct {
		lines     string
		wantFiles int
		wantErr   string
	}{
		"size alone keeps the default number": {"  max_bytes: 1048576\n", DefaultAuditMaxFiles, ""},
		"both":                                {"  max_bytes: 104857600\n  max_files: 3\n", 3, ""},
		"too small":                           {"  max_bytes: 1048575\n", 0, "audit.max_bytes"},
		"negative":                            {"  max_bytes: -1\n", 0, "audit.max_bytes"},
		"too large":                           {"  max_bytes: 1099511627777\n", 0, "audit.max_bytes"},
		"too many files":                      {"  max_bytes: 1048576\n  max_files: 1001\n", 0, "audit.max_files"},
		"negative files":                      {"  max_bytes: 1048576\n  max_files: -1\n", 0, "audit.max_files"},
		"files without a size":                {"  max_files: 3\n", 0, "audit.max_files has no effect without audit.max_bytes"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := loadWithAudit(t, tc.lines, "")
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want one containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.AuditMaxFiles != tc.wantFiles {
				t.Errorf("AuditMaxFiles = %d, want %d", cfg.AuditMaxFiles, tc.wantFiles)
			}
		})
	}
}

// Rotation would rename the job state file away, or overwrite it.
func TestLoad_StatePathCannotBeARotatedAuditFile(t *testing.T) {
	jobs := "\njobs:\n  state_path: " + filepath.Join("DIR", "audit.log.4") + "\n"
	if _, err := loadWithAudit(t, "  max_bytes: 1048576\n", jobs); err == nil || !strings.Contains(err.Error(), "jobs.state_path") {
		t.Fatalf("err = %v, want jobs.state_path refused", err)
	}
	if _, err := loadWithAudit(t, "", jobs); err != nil {
		t.Fatalf("without rotation the name is free to use: %v", err)
	}
}
