package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func trackedPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "tracked_queries.json")
}

// toggleSaved is Toggle then Save, as the Query Store panel does them.
func toggleSaved(tq *TrackedQueries, server, database string, id int64) (bool, error) {
	tracked, err := tq.Toggle(server, database, id)
	if err != nil {
		return tracked, err
	}
	return tracked, tq.Save()
}

// The list must survive a restart, so the second read is fresh from disk.
func TestTrackedQueriesRoundTripThroughTheFile(t *testing.T) {
	path := trackedPath(t)
	tq := LoadTrackedQueriesFrom(path)
	for _, id := range []int64{9, 3} {
		if _, err := toggleSaved(tq, "HOST\\SQL2022", "appdb", id); err != nil {
			t.Fatalf("Toggle: %v", err)
		}
	}
	// A second database on the same server is its own set.
	if _, err := toggleSaved(tq, "HOST\\SQL2022", "otherdb", 100); err != nil {
		t.Fatalf("Toggle: %v", err)
	}

	back := LoadTrackedQueriesFrom(path)
	if got := back.IDs("HOST\\SQL2022", "appdb"); len(got) != 2 || got[0] != 3 || got[1] != 9 {
		t.Errorf("IDs after reload = %v, want [3 9] — sorted, both kept", got)
	}
	if got := back.IDs("HOST\\SQL2022", "otherdb"); len(got) != 1 || got[0] != 100 {
		t.Errorf("the second database's set = %v, want [100]", got)
	}
	if got := back.IDs("HOST\\SQL2022", "nosuchdb"); got != nil {
		t.Errorf("an untracked database answered %v, want nothing", got)
	}
	// Server address is case-insensitive.
	if got := back.IDs("host\\sql2022", "appdb"); len(got) != 2 {
		t.Errorf("a differently-cased server answered %v, want the same two ids", got)
	}
}

// An emptied set is deleted, not written as [].
func TestTrackedQueriesToggleRemovesAndForgetsTheDatabase(t *testing.T) {
	path := trackedPath(t)
	tq := LoadTrackedQueriesFrom(path)
	if tracked, _ := toggleSaved(tq, "srv", "appdb", 7); !tracked {
		t.Error("the first Toggle reported the query untracked")
	}
	if !tq.IsTracked("srv", "appdb", 7) {
		t.Error("IsTracked says no right after tracking")
	}
	if tracked, _ := toggleSaved(tq, "srv", "appdb", 7); tracked {
		t.Error("the second Toggle reported the query tracked")
	}
	if tq.IsTracked("srv", "appdb", 7) {
		t.Error("IsTracked says yes after untracking")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if strings.Contains(string(data), "appdb") {
		t.Errorf("the emptied database is still in the file:\n%s", data)
	}
	if got := LoadTrackedQueriesFrom(path).IDs("srv", "appdb"); got != nil {
		t.Errorf("after reload the emptied set is %v, want nothing", got)
	}
}

// An existing but unreadable file must not be saved over, even when a write
// would succeed.
func TestTrackedQueriesKeepsAFileItCannotRead(t *testing.T) {
	path := trackedPath(t)
	const held = `{"tracked":{"srv":{"appdb":[1,2,3]}}}`
	if err := os.WriteFile(path, []byte(held), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.Chmod(path, 0o200); err != nil { // write-only
		t.Fatalf("chmod: %v", err)
	}
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("this user can read a mode-0200 file (running as root?)")
	}

	tq := LoadTrackedQueriesFrom(path)
	if got := tq.IDs("srv", "appdb"); got != nil {
		t.Fatalf("an unreadable file loaded as %v", got)
	}
	if _, err := toggleSaved(tq, "srv", "appdb", 7); err == nil {
		t.Error("Toggle saved over a file that could not be read")
	}
	// The toggle still applied in memory.
	if !tq.IsTracked("srv", "appdb", 7) {
		t.Error("the refused save also lost the toggle")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatalf("chmod back: %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != held {
		t.Errorf("the file was rewritten as %q, want it untouched", data)
	}
}

// A corrupt file is kept aside as .corrupt-<time>.
func TestTrackedQueriesKeepsACorruptFileAside(t *testing.T) {
	path := trackedPath(t)
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	tq := LoadTrackedQueriesFrom(path)
	if got := tq.IDs("srv", "appdb"); got != nil {
		t.Errorf("a corrupt file loaded as %v", got)
	}
	if got := corruptCopies(t, path); len(got) != 1 || got[0] != "{not json" {
		t.Errorf("the corrupt file was not kept aside: %q", got)
	}
	// Not write-protected: the bytes are safe, so the next toggle saves.
	if _, err := toggleSaved(tq, "srv", "appdb", 7); err != nil {
		t.Errorf("save after a corrupt load: %v", err)
	}
}

// A wrongly typed value costs only itself: the other sets load, the bad
// element is not read as id 0, and the original bytes are kept aside.
func TestTrackedQueriesWronglyTypedValueKeepsTheRest(t *testing.T) {
	path := trackedPath(t)
	raw := `{"tracked":{"srv":{"appdb":[1,"x",3],"bad":"x","other":[4]},"srv2":"x","srv3":{"db":[5]}}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	tq := LoadTrackedQueriesFrom(path)
	for _, c := range []struct {
		server, database string
		want             []int64
	}{
		{"srv", "appdb", []int64{1, 3}},
		{"srv", "bad", nil},
		{"srv", "other", []int64{4}},
		{"srv2", "db", nil},
		{"srv3", "db", []int64{5}},
	} {
		if got := tq.IDs(c.server, c.database); !slices.Equal(got, c.want) {
			t.Errorf("IDs(%s, %s) = %v, want %v", c.server, c.database, got, c.want)
		}
	}
	if got := corruptCopies(t, path); len(got) != 1 || got[0] != raw {
		t.Errorf(".corrupt copies = %q, want one holding the original bytes", got)
	}
	// The save keeps the surviving sets and drops the bad values.
	if _, err := toggleSaved(tq, "srv", "appdb", 7); err != nil {
		t.Fatalf("save after a wrongly typed load: %v", err)
	}
	reread := LoadTrackedQueriesFrom(path)
	if got := reread.IDs("srv", "appdb"); !slices.Equal(got, []int64{1, 3, 7}) {
		t.Errorf("after save, IDs(srv, appdb) = %v, want [1 3 7]", got)
	}
	if got := reread.IDs("srv3", "db"); !slices.Equal(got, []int64{5}) {
		t.Errorf("after save, IDs(srv3, db) = %v, want [5]", got)
	}
}

// Server is folded, database is not: folding the database would merge Sales and
// sales on a case-sensitive collation; not folding the server would split a set
// by typed case.
func TestServerIsFoldedAndDatabaseIsNot(t *testing.T) {
	tq := LoadTrackedQueriesFrom(filepath.Join(t.TempDir(), trackedFileName))
	if _, err := tq.Toggle(`HOST\SQL2022`, "Sales", 7); err != nil {
		t.Fatalf("Toggle: %v", err)
	}

	if got := tq.IDs(`host\sql2022`, "Sales"); len(got) != 1 || got[0] != 7 {
		t.Errorf("IDs(host\\sql2022, Sales) = %v, want [7] — the server address is meant to fold", got)
	}
	if got := tq.IDs(`HOST\SQL2022`, "sales"); len(got) != 0 {
		t.Errorf("IDs(HOST\\SQL2022, sales) = %v, want none — a case-sensitive server has both Sales and sales", got)
	}
}

// A nil set answers readers and refuses writers.
func TestNilTrackedQueriesRefusesToWrite(t *testing.T) {
	var tq *TrackedQueries
	if tq.IsTracked("s", "d", 1) || tq.IDs("s", "d") != nil {
		t.Error("a nil set should read as empty")
	}
	if tracked, err := tq.Toggle("s", "d", 1); err == nil || tracked {
		t.Errorf("Toggle on a nil set = (%v, %v), want (false, an error)", tracked, err)
	}
	if err := tq.Save(); err == nil {
		t.Error("Save on a nil set should report that there is nothing to save")
	}
}

// T60: a file written under the old fold, ToLower(Server), loads into the
// InstanceKey keys, pools sets that now name one instance, and is written back
// in the new keys on the next save.
func TestTrackedQueriesLoadAnOldFormatFile(t *testing.T) {
	path := trackedPath(t)
	const old = `{"tracked":{
		"host\\sql2022,1500": {"appdb": [1, 2]},
		"host\\sql2022":      {"appdb": [2, 3], "Other": [9]},
		"srv,1433":           {"x": [5]},
		"srv,55253":          {"x": [6]}
	}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	tq := LoadTrackedQueriesFrom(path)
	if got := tq.IDs(`HOST\SQL2022`, "appdb"); !slices.Equal(got, []int64{1, 2, 3}) {
		t.Errorf("IDs(HOST\\SQL2022, appdb) = %v, want [1 2 3] — both old spellings merged", got)
	}
	if got := tq.IDs(`host\sql2022`, "Other"); !slices.Equal(got, []int64{9}) {
		t.Errorf("IDs(host\\sql2022, Other) = %v, want [9]", got)
	}
	if got := tq.IDs("SRV", "x"); !slices.Equal(got, []int64{5}) {
		t.Errorf("IDs(SRV, x) = %v, want [5] — srv,1433 is the default instance", got)
	}
	if got := tq.IDs("srv,55253", "x"); !slices.Equal(got, []int64{6}) {
		t.Errorf("IDs(srv,55253, x) = %v, want [6] — another instance, kept apart", got)
	}

	if _, err := toggleSaved(tq, "srv", "x", 7); err != nil {
		t.Fatalf("Toggle: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	for _, gone := range []string{`sql2022,1500`, `srv,1433`} {
		if strings.Contains(string(data), gone) {
			t.Errorf("the saved file still holds the old key %q:\n%s", gone, data)
		}
	}
	if got := LoadTrackedQueriesFrom(path).IDs(`host\sql2022`, "appdb"); !slices.Equal(got, []int64{1, 2, 3}) {
		t.Errorf("after the save, IDs(host\\sql2022, appdb) = %v, want [1 2 3]", got)
	}
}

// T58: Save must not hold the set's mutex while it waits for the file. The
// Query Store panel reads the set on the UI goroutine, and a save waits up to
// two seconds on another instance's lock. A Toggle made meanwhile stays in
// memory and reaches the file on the next save.
func TestTrackedReadersDoNotWaitOnASave(t *testing.T) {
	path := trackedPath(t)
	tq := LoadTrackedQueriesFrom(path)
	if _, err := tq.Toggle("srv", "db", 1); err != nil {
		t.Fatal(err)
	}
	lock := path + ".lock" // another instance mid-save
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- tq.Save() }()
	// Save holds saveMu from its start to its return, so once TryLock fails
	// it is under way — past its brief hold of mu, waiting on the lock file.
	for deadline := time.Now().Add(2 * time.Second); tq.saveMu.TryLock(); {
		tq.saveMu.Unlock()
		if time.Now().After(deadline) {
			t.Fatal("Save never started")
		}
		time.Sleep(time.Millisecond)
	}

	start := time.Now()
	tq.IsTracked("srv", "db", 1)
	if _, err := tq.Toggle("srv", "db", 2); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(start); waited > 500*time.Millisecond {
		t.Errorf("a reader and a Toggle waited %v on a save blocked by the file lock", waited)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got := tq.IDs("srv", "db"); !slices.Equal(got, []int64{1, 2}) {
		t.Errorf("in memory after the save: %v, want [1 2] — the Toggle made during it kept", got)
	}
	if err := tq.Save(); err != nil {
		t.Fatalf("second Save: %v", err)
	}
	if got := LoadTrackedQueriesFrom(path).IDs("srv", "db"); !slices.Equal(got, []int64{1, 2}) {
		t.Errorf("on disk after the next save: %v, want [1 2]", got)
	}
}

// A corrupt file that can't be kept aside is the only copy: not saved over.
func TestTrackedQueriesDoesNotSaveOverACorruptFileItCouldNotKeep(t *testing.T) {
	path := trackedPath(t)
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	failKeepCorrupt(t)
	tq := LoadTrackedQueriesFrom(path)
	if _, err := toggleSaved(tq, "srv", "appdb", 7); err == nil {
		t.Error("Save wrote over a corrupt file that was kept nowhere else")
	}
	if data, _ := os.ReadFile(path); string(data) != "{not json" {
		t.Errorf("the file was rewritten as %q, want it untouched", data)
	}
}
