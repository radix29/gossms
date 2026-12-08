package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"testing"
)

func TestSettingsMapsMergeOnlyChangedEntries(t *testing.T) {
	base := &Config{
		XEventViewSettings: map[string]XEventViewSetting{
			"edit": {Hidden: []string{"old"}}, "remove": {}, "untouched": {},
		},
		XEventHiddenColumns: map[string][]string{"edit": {"old"}, "remove": {"old"}},
		TreeStyles:          map[ColorTheme]TreeStyle{ThemeDark: TreeStylePlus},
	}
	cur, dst := base.settingsSnapshot(), base.settingsSnapshot()
	cur.XEventViewSettings["edit"].Hidden[0] = "local"
	delete(cur.XEventViewSettings, "remove")
	cur.XEventViewSettings["add"] = XEventViewSetting{Hidden: []string{"local"}}
	dst.XEventViewSettings["edit"] = XEventViewSetting{Hidden: []string{"peer"}}
	dst.XEventViewSettings["peer"] = XEventViewSetting{Hidden: []string{"peer"}}
	delete(dst.XEventViewSettings, "untouched")
	cur.XEventHiddenColumns = nil
	dst.XEventHiddenColumns["peer"] = []string{"keep"}
	cur.TreeStyles = map[ColorTheme]TreeStyle{ThemeDark: TreeStyleLines}
	dst.TreeStyles[ThemeLight] = TreeStylePlus
	mergeSettings(cur, base, dst)
	if want := map[string]XEventViewSetting{
		"edit": {Hidden: []string{"local"}}, "add": {Hidden: []string{"local"}},
		"peer": {Hidden: []string{"peer"}},
	}; !reflect.DeepEqual(dst.XEventViewSettings, want) {
		t.Errorf("named settings merge: %v, want %v", dst.XEventViewSettings, want)
	}
	if !reflect.DeepEqual(dst.XEventHiddenColumns, map[string][]string{"peer": {"keep"}}) {
		t.Errorf("clear removed another instance's new entry: %v", dst.XEventHiddenColumns)
	}
	if dst.TreeStyles[ThemeDark] != TreeStyleLines || dst.TreeStyles[ThemeLight] != TreeStylePlus {
		t.Errorf("theme map lost independent changes: %v", dst.TreeStyles)
	}
	empty := new(Config)
	mergeSettings(&Config{XEventViewSettings: map[string]XEventViewSetting{"new": {}}}, nil, empty)
	if _, ok := empty.XEventViewSettings["new"]; !ok {
		t.Fatal("first map entry was not added to a nil destination")
	}
	empty.XEventViewSettings = nil
	mergeSettings(new(Config), base, empty)
	if len(empty.XEventViewSettings) != 0 {
		t.Fatal("deleting entries from an already cleared map restored them")
	}
	dst.XEventViewSettings["edit"].Hidden[0] = "destination-only"
	if cur.XEventViewSettings["edit"].Hidden[0] != "local" ||
		base.XEventViewSettings["edit"].Hidden[0] != "old" {
		t.Fatal("merge aliased the local settings or their baseline")
	}
}

// S13: two gossms instances each load config.json at start and save whenever
// they connect. These pin that a save replays only its own process's changes
// onto the file as it is now, instead of writing back the list it loaded.

func serversOf(conns []Connection) []string {
	var out []string
	for _, c := range conns {
		out = append(out, c.Server)
	}
	slices.Sort(out)
	return out
}

func TestSaveKeepsAConnectionAnotherInstanceSaved(t *testing.T) {
	scratchConfigDir(t)
	a, b := Load(), Load()

	a.AddOrUpdate(Connection{Server: "from-a", User: "sa", Password: "pa", RememberPassword: true})
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	b.AddOrUpdate(Connection{Server: "from-b", User: "sa", Password: "pb", RememberPassword: true})
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}

	got := Load()
	if s := serversOf(got.Connections); !slices.Equal(s, []string{"from-a", "from-b"}) {
		t.Fatalf("saved connections = %v, want both instances'", s)
	}
	for _, c := range got.Connections {
		if want := map[string]string{"from-a": "pa", "from-b": "pb"}[c.Server]; c.Password != want {
			t.Errorf("%s password = %q, want %q", c.Server, c.Password, want)
		}
	}
	// b's own list picks the other instance's entry up, password opened.
	if s := serversOf(b.Connections); !slices.Equal(s, []string{"from-a", "from-b"}) {
		t.Errorf("b's in-memory list after Save = %v, want both", s)
	}
	for _, c := range b.Connections {
		if c.Server == "from-a" && c.Password != "pa" {
			t.Errorf("from-a password in b = %q, want pa", c.Password)
		}
	}
}

func TestSaveDoesNotResurrectAConnectionAnotherInstanceRemoved(t *testing.T) {
	scratchConfigDir(t)
	seed := Load()
	seed.AddOrUpdate(Connection{Server: "doomed", User: "sa"})
	if err := seed.Save(); err != nil {
		t.Fatal(err)
	}

	a, b := Load(), Load()
	if !a.RemoveConnection(a.Connections[0].Name) {
		t.Fatal("setup: nothing removed")
	}
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	b.AddOrUpdate(Connection{Server: "kept", User: "sa"})
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}

	if s := serversOf(Load().Connections); !slices.Equal(s, []string{"kept"}) {
		t.Errorf("saved connections = %v, want [kept] — b wrote back the entry a removed", s)
	}
}

func TestSaveKeepsASettingAnotherInstanceChanged(t *testing.T) {
	scratchConfigDir(t)
	a, b := Load(), Load()

	a.IconStyle = IconStylePortable
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	b.IndentWidth = 2
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}

	got := Load()
	if got.IconStyle != IconStylePortable || got.IndentWidth != 2 {
		t.Errorf("IconStyle %v, IndentWidth %d; want both instances' changes", got.IconStyle, got.IndentWidth)
	}
	// A later save by a, who never touched IndentWidth, keeps b's value.
	a.AddOrUpdate(Connection{Server: "x"})
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	if got := Load(); got.IndentWidth != 2 {
		t.Errorf("IndentWidth = %d after a's next save, want b's 2", got.IndentWidth)
	}
}

// A failed save keeps the pending operations for the next one.
func TestSaveFailureKeepsPendingChanges(t *testing.T) {
	dir := scratchConfigDir(t)
	a := Load()
	a.AddOrUpdate(Connection{Server: "pending"})
	// A directory where config.json should be makes the write fail.
	if err := os.MkdirAll(filepath.Join(dir, "config.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := a.Save(); err == nil {
		t.Fatal("Save over a directory succeeded")
	}
	if err := os.Remove(filepath.Join(dir, "config.json")); err != nil {
		t.Fatal(err)
	}
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	if s := serversOf(Load().Connections); !slices.Equal(s, []string{"pending"}) {
		t.Errorf("saved connections = %v, want [pending]", s)
	}
}

// First run with two instances: both find no key and generate one. Exactly one
// key may end up in use, or the loser's passwords are sealed with a key that
// is no longer on disk.
func TestConcurrentFirstRunsAgreeOnOneKey(t *testing.T) {
	for range 20 {
		dir := t.TempDir()
		const n = 8
		keys := make([][]byte, n)
		errs := make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() { keys[i], errs[i] = loadOrCreateKey(dir) })
		}
		wg.Wait()
		onDisk, err := os.ReadFile(filepath.Join(dir, keyFileName))
		if err != nil {
			t.Fatal(err)
		}
		for i := range n {
			if errs[i] != nil {
				t.Fatalf("loadOrCreateKey #%d: %v", i, errs[i])
			}
			if !bytes.Equal(keys[i], onDisk) {
				t.Fatalf("caller #%d got a key that is not the one on disk", i)
			}
		}
	}
}

func TestTrackedSaveKeepsAnotherInstancesPins(t *testing.T) {
	path := trackedPath(t)
	a, b := LoadTrackedQueriesFrom(path), LoadTrackedQueriesFrom(path)

	if _, err := toggleSaved(a, "srv", "db", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := toggleSaved(b, "srv", "db", 2); err != nil {
		t.Fatal(err)
	}
	if got := LoadTrackedQueriesFrom(path).IDs("srv", "db"); !slices.Equal(got, []int64{1, 2}) {
		t.Fatalf("tracked on disk = %v, want [1 2]", got)
	}
	if got := b.IDs("srv", "db"); !slices.Equal(got, []int64{1, 2}) {
		t.Errorf("b's set after its save = %v, want [1 2] — a's pin adopted", got)
	}

	// a unpins its own 1; b's next save must not bring it back.
	if tracked, err := toggleSaved(a, "srv", "db", 1); err != nil || tracked {
		t.Fatalf("a's unpin: tracked %v, err %v", tracked, err)
	}
	if _, err := toggleSaved(b, "srv", "db", 3); err != nil {
		t.Fatal(err)
	}
	if got := LoadTrackedQueriesFrom(path).IDs("srv", "db"); !slices.Equal(got, []int64{2, 3}) {
		t.Errorf("tracked on disk = %v, want [2 3]", got)
	}
}

// U9: two instances saving at the same instant. Each keeps re-saving its own
// connection with a new ExtraProperties (outside the dedup name); after every save its latest value must be
// on disk. Without the file lock the other instance's re-read can predate
// this write and its own write then drops it.
func TestConcurrentSavesDoNotLoseEachOther(t *testing.T) {
	scratchConfigDir(t)
	const rounds = 200
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for g := range 2 {
		wg.Go(func() {
			c := Load()
			server := fmt.Sprintf("inst%d", g)
			for i := range rounds {
				c.AddOrUpdate(Connection{Server: server, ExtraProperties: strconv.Itoa(i)})
				if err := c.Save(); err != nil {
					errs[g] = err
					return
				}
				if got := extraOf(Load().Connections, server); got != strconv.Itoa(i) {
					errs[g] = fmt.Errorf("%s round %d: on disk ExtraProperties = %q, want %d — a concurrent save dropped it", server, i, got, i)
					return
				}
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func extraOf(conns []Connection, server string) string {
	for _, c := range conns {
		if c.Server == server {
			return c.ExtraProperties
		}
	}
	return "<missing>"
}

// U9 for tracked_queries.json: each instance pins its own ids; every pin
// must survive.
func TestConcurrentTrackedSavesDoNotLoseEachOther(t *testing.T) {
	path := trackedPath(t)
	const rounds = 200
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for g := range 2 {
		wg.Go(func() {
			tq := LoadTrackedQueriesFrom(path)
			for i := range rounds {
				if _, err := toggleSaved(tq, "srv", "db", int64(g*rounds+i)); err != nil {
					errs[g] = err
					return
				}
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := len(LoadTrackedQueriesFrom(path).IDs("srv", "db")); got != 2*rounds {
		t.Errorf("%d pins on disk, want %d — a concurrent save dropped some", got, 2*rounds)
	}
}

// S1: base is a deep copy, so a setting changed in place — a map entry, or a
// slice inside one — still differs from it and is saved. A shallow snapshot
// shares the map, compares equal to itself, and drops the change.
func TestSaveKeepsASettingChangedInPlace(t *testing.T) {
	scratchConfigDir(t)
	c := Load()
	c.XEventHiddenColumns = map[string][]string{"s": {"name"}}
	c.XEventViewSettings = map[string]XEventViewSetting{"v": {Hidden: []string{"a"}}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}

	c.XEventHiddenColumns["s"][0] = "timestamp"
	c.XEventHiddenColumns["t"] = []string{"action:x"}
	c.XEventViewSettings["v"].Hidden[0] = "b"
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}

	got := Load()
	if h := got.XEventHiddenColumns; !slices.Equal(h["s"], []string{"timestamp"}) || !slices.Equal(h["t"], []string{"action:x"}) {
		t.Errorf("XEventHiddenColumns = %v, want s:[timestamp] t:[action:x]", h)
	}
	if v := got.XEventViewSettings["v"].Hidden; !slices.Equal(v, []string{"b"}) {
		t.Errorf("XEventViewSettings[v].Hidden = %v, want [b]", v)
	}
}
