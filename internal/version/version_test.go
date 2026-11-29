package version

import (
	"os"
	"path/filepath"
	"testing"
)

// TestIsPackageRoot: only a folder holding an AppxManifest.xml file reads as
// an MSIX install; a plain folder, or a directory by that name, does not.
func TestIsPackageRoot(t *testing.T) {
	plain := t.TempDir()
	if isPackageRoot(plain) {
		t.Error("a folder without AppxManifest.xml read as a package root")
	}

	pkg := t.TempDir()
	if err := os.WriteFile(filepath.Join(pkg, "AppxManifest.xml"), []byte("<Package/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !isPackageRoot(pkg) {
		t.Error("a folder with AppxManifest.xml did not read as a package root")
	}

	dirOnly := t.TempDir()
	if err := os.Mkdir(filepath.Join(dirOnly, "AppxManifest.xml"), 0o755); err != nil {
		t.Fatal(err)
	}
	if isPackageRoot(dirOnly) {
		t.Error("a directory named AppxManifest.xml read as a package root")
	}
}

// TestFamilyName: the family name is the full name's first and last parts;
// a folder name that is not a package full name yields "".
func TestFamilyName(t *testing.T) {
	for in, want := range map[string]string{
		"radix29.goSSMS_1.0.0.0_x64__8wekyb3d8bbwe":   "radix29.goSSMS_8wekyb3d8bbwe",
		"radix29.goSSMS_1.0.0.0_neutral_~_8wekyb3d8b": "radix29.goSSMS_8wekyb3d8b",
		"gossms":                       "",
		"radix29.goSSMS_1.0.0.0_x64":   "",
		"radix29.goSSMS_1.0.0.0_x64__": "",
	} {
		if got := familyName(in); got != want {
			t.Errorf("familyName(%q) = %q, want %q", in, got, want)
		}
	}
}
