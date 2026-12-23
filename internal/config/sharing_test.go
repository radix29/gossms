package config

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// holdBriefly opens path in another process with no sharing, as a file being
// replaced on Windows looks to a reader, and lets go shortly after returning.
// ReadWrite, because Windows lets other readers past a read-only holder.
func holdBriefly(t *testing.T, path string) {
	t.Helper()
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
		`$f = [IO.File]::Open($env:HOLD_PATH, 'Open', 'ReadWrite', 'None'); 'held'; [void][Console]::In.ReadLine(); $f.Close()`)
	cmd.Env = append(os.Environ(), "HOLD_PATH="+path)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	done := make(chan struct{})
	go func() {
		defer close(done)
		time.Sleep(50 * time.Millisecond)
		in.Close()
		_ = cmd.Wait()
	}()
	t.Cleanup(func() { <-done })
	if err != nil {
		t.Fatalf("the holder said %q: %v", line, err)
	}
}

// Every read of a file another instance may be replacing rides out Windows's
// sharing violation. Taken for an unreadable file, it started gossms with no
// saved settings and a config that refused to save.
func TestReadsRideOutASharingViolation(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("sharing violations are Windows-only")
	}
	dir := scratchConfigDir(t)
	cfgPath, keyPath := filepath.Join(dir, "config.json"), filepath.Join(dir, keyFileName)
	cfg := &Config{}
	cfg.AddOrUpdate(Connection{Server: "srv", User: "sa", Password: "s3cr3t!", RememberPassword: true})
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T, c *Config) {
		t.Helper()
		if len(c.Connections) != 1 || c.Connections[0].Password != "s3cr3t!" {
			t.Errorf("connections = %d, want the saved one with its password", len(c.Connections))
		}
	}
	for name, path := range map[string]string{"config": cfgPath, "key": keyPath} {
		t.Run("Load/"+name, func(t *testing.T) {
			holdBriefly(t, path)
			check(t, Load())
		})
		t.Run("LoadReadOnly/"+name, func(t *testing.T) {
			holdBriefly(t, path)
			c, err := LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			check(t, c)
		})
	}
	t.Run("Save", func(t *testing.T) {
		c := Load()
		c.IndentWidth = 7
		holdBriefly(t, cfgPath)
		if err := c.Save(); err != nil {
			t.Fatal(err)
		}
		if got := Load(); got.IndentWidth != 7 {
			t.Errorf("IndentWidth = %d, want 7", got.IndentWidth)
		}
	})
	t.Run("tracked queries", func(t *testing.T) {
		path := trackedPath(t)
		if _, err := toggleSaved(LoadTrackedQueriesFrom(path), "srv", "db", 42); err != nil {
			t.Fatal(err)
		}
		holdBriefly(t, path)
		if got := LoadTrackedQueriesFrom(path).IDs("srv", "db"); len(got) != 1 {
			t.Errorf("IDs = %v, want the saved one", got)
		}
	})
}
