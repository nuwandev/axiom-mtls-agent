//go:build unix

package config

import (
	"os"
	"path/filepath"
	"testing"
)

// Load must refuse a malformed configuration with an error, never a panic: it
// also runs on a reload, where a panic would take down a serving agent.
func FuzzLoad(f *testing.F) {
	dir := f.TempDir()
	write := func(name, content string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			f.Fatal(err)
		}
		return p
	}
	valid := baseYAML(dir, write("deploy.sh", "#!/bin/sh\n", 0o750), write("ca.crt", testCertPEM, 0o640),
		write("server.crt", testCertPEM, 0o640), write("server.key", testKeyPEM, 0o600))
	f.Add([]byte(valid))
	f.Add([]byte(valid + "  max_bytes: 1048576\njobs:\n  state_path: /x\n"))
	f.Add([]byte("actions:\n  a:\nauthorization:\n  identities:\n    b:\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, data, 0o640); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path)
		if err != nil {
			return
		}
		if len(cfg.Actions) == 0 || cfg.ListenPort == 0 {
			t.Fatalf("accepted an unusable configuration: %+v", cfg)
		}
		// A reload compares the running configuration with the new one.
		if changed := cfg.NonReloadableChanges(cfg); len(changed) != 0 {
			t.Fatalf("a configuration differs from itself: %v", changed)
		}
	})
}
