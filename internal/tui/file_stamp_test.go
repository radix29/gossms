package tui

import (
	"os"
	"strings"
	"testing"

	"github.com/radix29/tuikit/dialogs"
)

// A device, a pipe or a socket is no file to open: reading one on the UI
// goroutine can hang goSSMS for good (a pipe nobody writes to, a terminal) or
// never end (/dev/zero). The null device stands in for them, being the one
// every platform has and the one a build without the check still returns from.
func TestSpecialFilesAreNotOpened(t *testing.T) {
	const want = "is a device, pipe or socket, not a file"

	a := newTestApp()
	if qp := a.openPath(os.DevNull); qp != nil {
		t.Error("File > Open opened the null device in a query panel")
	}
	if !strings.Contains(a.statusText, want) {
		t.Errorf("status after File > Open = %q, want %q in it", a.statusText, want)
	}

	installDialog(a, dialogs.NewFileDialog())
	addPlanPanel(t, a, "p", comparePlanXML("IX_date", 10, 1))
	a.compareShowplan()
	a.fileDialog().OnChoose(os.DevNull)
	if !strings.Contains(a.statusText, want) {
		t.Errorf("status after Compare Showplan = %q, want %q in it", a.statusText, want)
	}
}
