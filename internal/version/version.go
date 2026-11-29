// Package version holds gossms's version metadata, mirroring gosmo/version.
// Version/Commit/Date are never hand-edited; they resolve in priority order:
//
//  1. -ldflags -X, set by .github/workflows/release.yml from the pushed tag.
//  2. debug.BuildInfo.Main.Version when ldflags didn't set it: the tag for
//     `go install ...@<tag>`, or a pseudo-version for a plain `go build` in a
//     checkout ("v0.0.11-0.20260911113756-cf929d309586", "+dirty" if modified).
//     A pseudo-version is a pre-release of the next patch, so the update check
//     ranks it below that release.
//  3. The literal "(devel)", only with no module version (`go run`,
//     `go build -buildvcs=false`), matching `go version -m`.
//
// Commit/Date come from the VCS info embedded by the toolchain (go help
// buildvcs). Used by cmd/gossms and the About dialog.
package version

import (
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"

	gosmoversion "github.com/radix29/gosmo/version"
)

// Name is gossms's program name, for display purposes.
const Name = "gossms"

// License and Copyright are shown in Help > About (GPL-3.0 requires the
// notice). Keep in step with LICENSE.
const (
	License   = "GPL-3.0-or-later"
	Copyright = "© 2026 Radu Colceriu"
)

var (
	Version = "(devel)"
	Commit  = "unknown"
	Date    = "unknown"
)

// init resolves Version from debug.BuildInfo (source 2) and Commit/Date from
// the embedded VCS info (revision, time, modified). Values set by -ldflags -X
// always win.
func init() {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}
	if Version == "(devel)" && info.Main.Version != "" && info.Main.Version != "(devel)" {
		Version = info.Main.Version
	}
	var revision string
	var dirty bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.time":
			if Date == "unknown" {
				Date = s.Value
			}
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if revision != "" && Commit == "unknown" {
		if len(revision) > 12 {
			revision = revision[:12]
		}
		if dirty {
			revision += "-dirty"
		}
		Commit = revision
	}
}

// Runtime returns the "GOOS/GOARCH" pair the binary was built for.
func Runtime() string {
	return runtime.GOOS + "/" + runtime.GOARCH
}

// StoreInstall reports whether this process runs from a Microsoft Store (MSIX)
// install, whose updates the Store owns: Help > Check for Updates must not send
// such a user to GitHub for a download (Store policy 10.2,
// docs/release/windows_store.md § 7). Evaluated once.
var StoreInstall = sync.OnceValue(func() bool {
	return packageDir() != ""
})

// PackageFamilyName returns the MSIX package family name ("Name_PublisherId")
// of a Store install, or "" when StoreInstall is false or the install folder's
// name does not parse. The family name locates the package's private data
// folder, where Windows redirects the app's %AppData% writes
// (config.OnDiskPath, docs/release/windows_store.md § 7). Evaluated once.
var PackageFamilyName = sync.OnceValue(func() string {
	dir := packageDir()
	if dir == "" {
		return ""
	}
	return familyName(filepath.Base(dir))
})

// packageDir returns the folder gossms.exe runs from when it is an MSIX
// package root, else "".
func packageDir() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if dir := filepath.Dir(exe); isPackageRoot(dir) {
		return dir
	}
	return ""
}

// familyName derives the package family name from a package full name, the
// name Windows gives the install folder under WindowsApps:
// Name_Version_Architecture_ResourceId_PublisherId (ResourceId usually empty,
// hence the "__"). The family name is Name_PublisherId. A package Name cannot
// contain '_', so the split is exact; anything else (a folder registered with
// Add-AppxPackage -Register, say) yields "".
func familyName(fullName string) string {
	parts := strings.Split(fullName, "_")
	if len(parts) != 5 || parts[0] == "" || parts[4] == "" {
		return ""
	}
	return parts[0] + "_" + parts[4]
}

// isPackageRoot reports whether dir is an MSIX package's install folder:
// Windows always deploys the package's AppxManifest.xml at its root, next to
// gossms.exe (packaging/windows), and a zip or source install has none. A
// file check, not GetCurrentPackageFullName, because a Win32 call would need
// a GOOS-suffixed file, and the Store package reuses the release zip's exe
// unchanged, so a build-time flag would not reach it.
func isPackageRoot(dir string) bool {
	fi, err := os.Stat(filepath.Join(dir, "AppxManifest.xml"))
	return err == nil && fi.Mode().IsRegular()
}

// Field is one line of build metadata: Key is the stable machine name (the
// command line's JSON key), Label the human one.
type Field struct {
	Key, Label, Value string
}

// Fields returns the build metadata `gossms --version` prints and the command
// line's `version` reports, in output order. Keep in step with App.showAbout in
// internal/tui/menu.go, which shows the same values with more context.
func Fields() []Field {
	return []Field{
		{"version", "Version", Version},
		{"commit", "Commit", Commit},
		{"built", "Built", Date},
		{"platform", "Platform", Runtime()},
		{"license", "License", License},
		{"gosmo", "gosmo", gosmoversion.Version},
	}
}

// Dependency is the version of the module at path that this binary was built
// with: the required version, "(devel)" when go.mod's replace points it at a
// local checkout (development builds), "" when it is not a dependency.
func Dependency(path string) string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, d := range info.Deps {
		if d.Path != path {
			continue
		}
		if d.Replace != nil {
			// A directory replace records "(devel)"; a module replace its version.
			if d.Replace.Version != "" {
				return d.Replace.Version
			}
			return "(devel)"
		}
		return d.Version
	}
	return ""
}
