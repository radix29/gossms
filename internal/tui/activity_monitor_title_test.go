package tui

import (
	"testing"

	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
)

func TestActivityMonitorTitleNamesServerOnlyWhenSeveral(t *testing.T) {
	a := newTestApp()
	one := NewActivityMonitor(a, &db.ServerConn{Opts: config.Connection{Server: "alpha"}})
	a.panels.AddPanel(one)
	if got := one.Title(); got != "Activity Monitor" {
		t.Errorf("single title = %q", got)
	}
	if got := one.ListPreview(); got != "Activity Monitor - alpha" {
		t.Errorf("preview = %q", got)
	}
	two := NewActivityMonitor(a, &db.ServerConn{Opts: config.Connection{Server: "beta"}})
	a.panels.AddPanel(two)
	if got := one.Title(); got != "ActMon — alpha" {
		t.Errorf("first title = %q", got)
	}
	if got := two.Title(); got != "ActMon — beta" {
		t.Errorf("second title = %q", got)
	}
}
