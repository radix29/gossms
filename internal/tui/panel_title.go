package tui

import (
	"math"
	"net/netip"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/dashboard"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
)

const refreshButtonLabel = "[ ⟳ ]"

func panelTabBar(labels []string, active int, onSelect func(int)) *controls.TabBar {
	return &controls.TabBar{
		Labels: labels, Active: active, OnSelect: onSelect,
		Inset: 1, BarStyle: theme.StyleChartSectionText(),
	}
}

func panelRefreshRect(r core.Rect, visible bool) core.Rect {
	if !visible || r.H <= 0 {
		return core.Rect{}
	}
	return layout.TitleBarRightRect(r, refreshButtonLabel)
}

func drawPanelTitle(s tcell.Screen, r core.Rect, h dashboard.Header, active, refresh, disabled bool) {
	right := ""
	if refresh {
		right = refreshButtonLabel
	}
	button := layout.DrawTitleBar(s, r, "", active, right)
	titleStyle := theme.StyleTitleInactive()
	if active {
		titleStyle = theme.StyleTitleActive()
	}
	headerRect := r
	if !button.IsZero() {
		headerRect.W = button.X - r.X
	}
	dashboard.DrawMonitorHeader(s, headerRect, h, titleStyle)
	if !button.IsZero() {
		core.DrawText(s, button.X, button.Y, panelRefreshStyle(titleStyle).Dim(disabled), right)
	}
}

func panelRefreshStyle(title tcell.Style) tcell.Style {
	r, g, b := title.GetBackground().RGB()
	foreground := title.GetForeground()
	fr, _, _ := foreground.RGB()
	if r < 0 || fr < 0 {
		return title.Bold(true)
	}
	bg := title.GetBackground()
	floor := min(4.5, panelTitleContrast(bg, foreground))
	bestChange := int32(0)
	// Prefer the more visible tint that keeps the title's text readable.
	for _, target := range []int32{0, 255} {
		nr, ng, nb := (3*r+target)/4, (3*g+target)/4, (3*b+target)/4
		candidate := color.NewRGBColor(nr, ng, nb)
		if panelTitleContrast(candidate, foreground) < floor {
			continue
		}
		change := max(nr-r, r-nr, ng-g, g-ng, nb-b, b-nb)
		if change > bestChange {
			bg, bestChange = candidate, change
		}
	}
	return theme.On(bg, foreground).Bold(true)
}

func panelTitleContrast(bg, fg color.Color) float64 {
	luminance := func(c color.Color) float64 {
		r, g, b := c.RGB()
		linear := func(v int32) float64 {
			x := float64(v) / 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
	}
	a, b := luminance(bg), luminance(fg)
	return (max(a, b) + 0.05) / (min(a, b) + 0.05)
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
