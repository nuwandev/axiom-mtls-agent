package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func jobIDs(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, line := range bytes.Split(data, []byte("\n")) {
		var r Record
		if json.Unmarshal(line, &r) == nil {
			out = append(out, r.JobID)
		}
	}
	return out
}

func writeJob(t *testing.T, l *Logger, id string) {
	t.Helper()
	if err := l.Write(Record{Event: EventFinished, JobID: id}); err != nil {
		t.Fatalf("Write %s: %v", id, err)
	}
}

// A crash or a full disk can leave half a record at the end of the file. The
// next record must not be glued to it, or both are lost to a JSON reader.
func TestOpen_ARecordAfterAPartialLineIsReadable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	if err := os.WriteFile(path, []byte(`{"timestamp":"2026-`), 0o640); err != nil {
		t.Fatal(err)
	}
	l, err := Open(path, "test-agent")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	writeJob(t, l, "after")
	writeJob(t, l, "again")
	if got := fmt.Sprint(jobIDs(t, path)); got != "[after again]" {
		data, _ := os.ReadFile(path)
		t.Fatalf("readable records = %s, want [after again]; file:\n%s", got, data)
	}
}

// recordBytes is the size of one record written by writeJob with a 3-byte ID.
func recordBytes(t *testing.T) int64 {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.log")
	l, err := Open(path, "test-agent")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	writeJob(t, l, "j00")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

func openRotating(t *testing.T, path string, maxFiles int, onError func(error)) *Logger {
	t.Helper()
	// Room for two records and not three; timestamps vary by a few bytes.
	r := Rotation{MaxBytes: recordBytes(t) * 5 / 2, MaxFiles: maxFiles, OnError: onError}
	l, err := OpenRotating(path, "test-agent", r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func failOnRotationError(t *testing.T) func(error) {
	return func(err error) { t.Errorf("unexpected rotation error: %v", err) }
}

func requireJobs(t *testing.T, want map[string]string) {
	t.Helper()
	for path, ids := range want {
		if got := fmt.Sprint(jobIDs(t, path)); got != ids {
			t.Errorf("%s holds %s, want %s", filepath.Base(path), got, ids)
		}
	}
}

func TestRotation_KeepsEveryRecordInOrderUntilMaxFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	l := openRotating(t, path, 2, failOnRotationError(t))
	for i := 1; i <= 6; i++ {
		writeJob(t, l, fmt.Sprintf("j%02d", i))
	}
	requireJobs(t, map[string]string{path: "[j05 j06]", path + ".1": "[j03 j04]", path + ".2": "[j01 j02]"})

	// The seventh record needs a third old file, so the oldest is dropped.
	writeJob(t, l, "j07")
	requireJobs(t, map[string]string{path: "[j07]", path + ".1": "[j05 j06]", path + ".2": "[j03 j04]"})
	if _, err := os.Stat(path + ".3"); err == nil {
		t.Error("more old files kept than max_files")
	}
}

func TestRotation_CountsWhatTheFileHeldBeforeARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	first := openRotating(t, path, 2, failOnRotationError(t))
	writeJob(t, first, "j01")
	writeJob(t, first, "j02")
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	writeJob(t, openRotating(t, path, 2, failOnRotationError(t)), "j03")
	requireJobs(t, map[string]string{path: "[j03]", path + ".1": "[j01 j02]"})
}

// A crash between two renames leaves a gap in the numbering. Only the files
// before the gap need to move, so nothing old is dropped to fill it.
func TestRotation_AGapInTheNumberingDropsNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	if err := os.WriteFile(path+".2", []byte(`{"job_id":"old"}`+"\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	l := openRotating(t, path, 2, failOnRotationError(t))
	for _, id := range []string{"j01", "j02", "j03"} {
		writeJob(t, l, id)
	}
	requireJobs(t, map[string]string{path: "[j03]", path + ".1": "[j01 j02]", path + ".2": "[old]"})
}

// Rotation only bounds disk use. If it fails, the record must still be written
// (refusing would stop every action), and the operator must hear about it.
func TestRotation_AFailureIsReportedAndLosesNoRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	// A non-empty directory in the way makes the rename fail on every platform.
	if err := os.MkdirAll(filepath.Join(path+".1", "x"), 0o750); err != nil {
		t.Fatal(err)
	}
	var reported int
	l := openRotating(t, path, 1, func(error) { reported++ })
	for _, id := range []string{"j01", "j02", "j03"} {
		writeJob(t, l, id)
	}
	requireJobs(t, map[string]string{path: "[j01 j02 j03]"})
	if reported != 1 {
		t.Errorf("rotation failure reported %d times, want once for the one record past the limit", reported)
	}

	if err := os.RemoveAll(path + ".1"); err != nil {
		t.Fatal(err)
	}
	writeJob(t, l, "j04")
	requireJobs(t, map[string]string{path: "[j04]", path + ".1": "[j01 j02 j03]"})
}

func TestOpen_WithoutRotationNeverStartsANewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	l, err := Open(path, "test-agent")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for i := 0; i < 50; i++ {
		writeJob(t, l, "j00")
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("%d files, want only audit.log", len(entries))
	}
}
