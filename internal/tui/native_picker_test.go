package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// fakeZenity stands in for the desktop's file picker: a zenity first on PATH
// that stays open until pick, leaving the test to change the App under it as a
// user can. It goes through tuikit's real ShowNative*, whose own seam is
// unexported.
type fakeZenity struct{ dir string }

// newFakeZenity installs the fake for one test. Only Linux and the BSDs run
// zenity: elsewhere the prompt would open a real window.
func newFakeZenity(t *testing.T) *fakeZenity {
	t.Helper()
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Skip("the desktop picker is not zenity here")
	}
	z := &fakeZenity{dir: t.TempDir()}
	// It gives up once the test has removed its directory.
	script := `#!/bin/sh
cd "${0%/*}" || exit 2
until [ -e picked ]; do
  [ -e zenity ] || exit 2
  sleep 0.01
done
cat picked
rm picked
`
	if err := os.WriteFile(filepath.Join(z.dir, "zenity"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", z.dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	// TestMain made this an SSH session: only a forwarded display is usable.
	t.Setenv("DISPLAY", "fake:0")
	return z
}

// pick chooses path in the picker that is up and returns once the App has taken
// the choice in, whether it used it or dropped it.
func (z *fakeZenity) pick(t *testing.T, a *App, path string) {
	t.Helper()
	if !pickerUp(a) {
		t.Fatal("no desktop picker is up")
	}
	// Renamed into place: the script must not read half a path.
	tmp := filepath.Join(z.dir, "tmp")
	if err := os.WriteFile(tmp, []byte(path+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(z.dir, "picked")); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(uiTimeout); pickerUp(a); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the picker's choice")
		}
		a.drainPending()
	}
}

// pickerUp reports whether a desktop picker's outcome is still to come: tuikit
// then refuses a second prompt, and otherwise shows the File dialog at once,
// as NoNative asks.
func pickerUp(a *App) bool {
	d := a.fileDialog()
	d.NoNative = true
	defer func() { d.NoNative = false }()
	if !d.ShowNativeOpen(a.runner(), "", "", func(string) {}, nil) {
		return true
	}
	d.Hide()
	return false
}
