package tui

import (
	"net/netip"
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/dashboard"
	"github.com/radix29/tuikit/controls"
)

const refreshButtonLabel = "[ ⟳ ]"

// newRefreshHeader is a connection title whose ⟳ action runs onAction. The
// header owns the action's geometry and its click (controls.HeaderBar), so a
// host gives it presses and never hit-tests the button itself.
func newRefreshHeader(onAction func()) *controls.HeaderBar {
	return &controls.HeaderBar{Title: true, ActionLabel: refreshButtonLabel, OnAction: onAction}
}

// setRefreshHeader refreshes bar's data from h, keeping its bounds and action.
func setRefreshHeader(bar *controls.HeaderBar, h dashboard.Header, active, disabled bool) {
	next := panelHeader(h, active, true, disabled)
	next.OnAction = bar.OnAction
	r := bar.Bounds()
	*bar = *next
	bar.SetBounds(r.X, r.Y, r.W, r.H)
}

// panelHeader is the data of a panel's connection title: lit while active, with
// the refresh action when refresh is set.
func panelHeader(h dashboard.Header, active, refresh, disabled bool) *controls.HeaderBar {
	bar := dashboard.MonitorHeader(h)
	bar.Title, bar.Active, bar.ActionDisabled = true, active, disabled
	if refresh {
		bar.ActionLabel = refreshButtonLabel
	}
	return bar
}

func connectionHeader(app *App, sc *dbconn.ServerConn) dashboard.Header {
	if sc == nil {
		return dashboard.Header{}
	}
	h := dashboard.Header{Instance: config.ConnectionAddress(sc.Opts)}
	shortenHost := sc.IsFabricDW()
	if sc.Server != nil && sc.Server.Info() != nil {
		info := sc.Server.Info()
		// SQL Edge shares Azure version gates, but its host can be on-premises.
		shortenHost = shortenHost || info.IsAzure() && info.EngineEdition != gosmo.EngineAzureSQLEdge
		switch {
		case info.IsManagedInstance():
			h.Version = "Azure SQL Managed Instance"
		case info.EngineEdition == gosmo.EngineAzureSQLDatabase:
			h.Version = "Azure SQL Database"
		case info.IsAzure():
			h.Version = info.EngineEdition.String()
		default:
			h.Version = "SQL Server " + info.ProductVersion
		}
	}
	if sc.IsFabricDW() {
		h.Version = "Fabric DW"
	}
	if profile := app.profileOf(sc.Opts); profile != "" {
		h.Instance = profile
	} else if shortenHost {
		host, _, port := gosmo.ParseServerAddress(h.Instance)
		if _, err := netip.ParseAddr(strings.Trim(host, "[]")); err != nil {
			h.Instance, _, _ = strings.Cut(host, ".")
			h.Instance = config.ResolveServer(h.Instance, port)
		}
	}
	return h
}
