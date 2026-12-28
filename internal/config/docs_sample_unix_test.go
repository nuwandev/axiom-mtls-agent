//go:build unix

package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var agentYAMLBlock = regexp.MustCompile("(?s)```yaml\n(agent:.*?)```")

// Every complete sample configuration a user is told to start from must be
// accepted by Load once its paths point at real files.
func TestDocumentedSampleConfigsLoad(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, name := range []string{"README.md", "configs/example.yaml"} {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(root, name))
			if err != nil {
				t.Fatal(err)
			}
			sample := string(raw)
			if strings.HasSuffix(name, ".md") {
				m := agentYAMLBlock.FindStringSubmatch(sample)
				if m == nil {
					t.Fatal("no sample configuration found")
				}
				sample = m[1]
			}

			dir := t.TempDir()
			writeFixture(t, dir, "ca.crt", testCertPEM, 0o640)
			writeFixture(t, dir, "server.crt", testCertPEM, 0o640)
			writeFixture(t, dir, "server.key", testKeyPEM, 0o600)
			for _, m := range regexp.MustCompile(`/opt/axiom/actions/([a-z.-]+)`).FindAllStringSubmatch(sample, -1) {
				writeFixture(t, dir, m[1], "#!/bin/sh\n", 0o750)
			}
			sample = strings.NewReplacer(
				"/etc/axiom/certs", dir,
				"/opt/axiom/actions", dir,
				"/var/log/axiom", dir,
				"/var/lib/axiom", dir,
				"\nsecurity:\n", "\nsecurity:\n  allow_service_owned_files: true\n",
			).Replace(sample)
			if !strings.Contains(sample, "\naudit:") {
				sample += "\naudit:\n  path: " + filepath.Join(dir, "audit.log") + "\n"
			}
			if _, err := Load(writeFixture(t, dir, "config.yaml", sample, 0o640)); err != nil {
				t.Fatalf("this sample does not start: %v", err)
			}
		})
	}
}
