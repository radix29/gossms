package version

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// Channel is how this gossms binary was installed, which decides what Help >
// Check for Updates offers.
type Channel int

const (
	// ChannelRelease is a release archive from GitHub, `go install`, or a
	// build from source: the update check links to the releases page.
	ChannelRelease Channel = iota
	// ChannelStore is a Microsoft Store (MSIX) install (StoreInstall): the
	// Store owns updates, so the update check makes no request and says so.
	ChannelStore
	// ChannelHomebrew is a Homebrew install (radix29/homebrew-tap): the
	// update check shows UpgradeCommand instead of a download link.
	ChannelHomebrew
	// ChannelAPT is a Debian package from radix29/apt: the update check
	// shows UpgradeCommand instead of a download link.
	ChannelAPT
)

// dpkgList is the file dpkg keeps the paths the gossms package installed in.
const dpkgList = "/var/lib/dpkg/info/gossms.list"

// InstallChannel reports how this process's executable was installed.
// Homebrew and APT install the very archive the release page offers, so no
// build-time flag tells them apart: the executable's resolved path does. A
// variable so tests can stand in another channel. Evaluated once.
var InstallChannel = sync.OnceValue(func() Channel {
	if StoreInstall() {
		return ChannelStore
	}
	exe, err := os.Executable()
	if err != nil {
		return ChannelRelease
	}
	paths := []string{exe}
	// Homebrew runs gossms through a bin/ symlink into the Cellar, and macOS
	// reports the path the binary was started by, not its target.
	if real, err := filepath.EvalSymlinks(exe); err == nil && real != exe {
		paths = append(paths, real)
	}
	return detectChannel(runtime.GOOS, paths, dpkgList)
})

// detectChannel classifies an executable known by paths (as started, and
// with symlinks resolved) on goos, reading the dpkg file list at list.
func detectChannel(goos string, paths []string, list string) Channel {
	if goos == "windows" {
		return ChannelRelease
	}
	if slices.ContainsFunc(paths, inCellar) {
		return ChannelHomebrew
	}
	if goos == "linux" && dpkgListed(list, paths) {
		return ChannelAPT
	}
	return ChannelRelease
}

// inCellar reports whether path lies in Homebrew's keg for gossms,
// <prefix>/Cellar/gossms/<version>/... — the layout on macOS and Linux alike.
// The keg name, not just "Cellar", so a gossms copied into some other
// formula's keg doesn't count.
func inCellar(path string) bool {
	parts := strings.Split(filepath.ToSlash(filepath.Clean(path)), "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "Cellar" && parts[i+1] == Name {
			return true
		}
	}
	return false
}

// dpkgListed reports whether any of paths is a line of the dpkg file list at
// list: the executable is the one the gossms package installed (/usr/bin/gossms),
// not a release archive unpacked somewhere else on a Debian system. A missing
// list means the package isn't installed.
func dpkgListed(list string, paths []string) bool {
	f, err := os.Open(list)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if slices.Contains(paths, sc.Text()) {
			return true
		}
	}
	return false
}

// UpgradeCommand returns the shell command that updates gossms installed
// through c, or "" when c has none for the user to run (a release archive is
// replaced by hand; the Store updates itself).
func (c Channel) UpgradeCommand() string {
	switch c {
	case ChannelHomebrew:
		return "brew upgrade " + Name
	case ChannelAPT:
		return "sudo apt update && sudo apt install --only-upgrade " + Name
	}
	return ""
}

// Manager names the package manager behind c, for display; "" for none.
func (c Channel) Manager() string {
	switch c {
	case ChannelHomebrew:
		return "Homebrew"
	case ChannelAPT:
		return "APT"
	}
	return ""
}
