package tui

import (
	"net/netip"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/dashboard"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
)

const refreshButtonLabel = "[ ⟳ ]"

func panelRefreshRect(r core.Rect, visible bool) core.Rect {
	if !visible {
		return core.Rect{}
	}
	return layout.TitleBarRightRect(r, refreshButtonLabel)
}

func drawPanelTitle(s tcell.Screen, r core.Rect, h dashboard.Header, active, refresh, disabled bool) {
	bar := dashboard.MonitorHeader(h)
	bar.Title, bar.Active, bar.ActionDisabled = true, active, disabled
	if refresh {
		bar.ActionLabel = refreshButtonLabel
	}
	bar.SetBounds(r.X, r.Y, r.W, min(r.H, 1))
	bar.Draw(s)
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
