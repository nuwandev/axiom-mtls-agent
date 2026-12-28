package jobs

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// Whatever the state file holds, loading it must not panic, and anything it
// accepts must survive being written back: a file the agent wrote itself must
// never stop its next start.
func FuzzStateFile(f *testing.F) {
	f.Add([]byte(goodLine(idA) + "\n"))
	f.Add([]byte(goodLine(idA) + "\n" + `{"type":"job","id":"01B`))
	f.Add([]byte(`{"type":"key","requested_by":"ci","action":"a","key":"k","params_hash":"00","job_id":"` + idA + `","expires":"2099-01-01T00:00:00Z"}` + "\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(t.TempDir(), "jobs.state")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		now := func() time.Time { return stateEpoch }
		s, recs, err := openStateStore(path, 10, now)
		if err != nil {
			return
		}
		if err := s.rewrite(recs); err != nil {
			t.Fatalf("accepted records could not be written back: %v", err)
		}
		if err := s.close(); err != nil {
			t.Fatal(err)
		}
		_, again, err := openStateStore(path, 10, now)
		if err != nil {
			t.Fatalf("the agent cannot read its own file: %v", err)
		}
		if !reflect.DeepEqual(ids(recs, recordJob), ids(again, recordJob)) || !reflect.DeepEqual(ids(recs, recordKey), ids(again, recordKey)) {
			t.Fatalf("records changed on a round trip:\n%+v\n%+v", recs, again)
		}
	})
}
