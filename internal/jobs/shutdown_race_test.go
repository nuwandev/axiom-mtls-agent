//go:build unix

package jobs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nuwandev/axiom/internal/config"
)

// A job that took its slot before Shutdown but was recorded after Shutdown
// collected the jobs to cancel is never cancelled. It must still not run:
// run sees the manager stopping and records it as interrupted.
func TestRun_JobAdmittedAcrossShutdownDoesNotExecute(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	action := &config.Action{
		Command: writeScript(t, dir, "touch.sh", "touch "+marker+"\n"),
		Timeout: 5 * time.Second,
	}
	m := newTestManager(t, map[string]*config.Action{"a": action})

	if err := m.acquireSlot(); err != nil {
		t.Fatal(err)
	}
	m.BeginShutdown()
	runCtx, cancel := context.WithCancel(context.Background())
	job := &Job{ID: NewID(), Action: "a", RequestedBy: "ci", status: StatusQueued, cancel: cancel}
	m.recordJob(job)

	m.run(runCtx, cancel, job, action, nil)

	snap := job.Snapshot()
	if snap.Status != StatusCancelled || snap.Error != interruptedReason {
		t.Fatalf("status = %s (%q), want cancelled (%q)", snap.Status, snap.Error, interruptedReason)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the action script ran after shutdown began")
	}
}
