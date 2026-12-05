package tui

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"
	"github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

func TestPanelRefreshRenderingHasVisibleThemeHighlight(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	am := newTestActivityMonitor(80, 6)
	defer am.Close()
	am.act.sampleAt = time.Now()
	db := NewDetailBrowser("Object Explorer Details")
	for _, palette := range []theme.Palette{theme.Default, theme.Light, theme.MC, theme.MCRetro} {
		theme.SetPalette(palette)
		for _, active := range []bool{false, true} {
			am.SetActive(active)
			db.SetActive(active)
			for _, disabled := range []bool{false, true} {
				am.act.collecting = !disabled
				db.OnRefresh = func() {}
				if disabled {
					db.OnRefresh = nil
				}
				for _, size := range [][2]int{{8, 6}, {9, 6}, {80, 6}, {80, 0}} {
					w, h := size[0], size[1]
					am.SetBounds(3, 2, w, h)
					db.SetBounds(3, 2, w, h)
					a, b := core.NewBuffer(w+6, 10), core.NewBuffer(w+6, 10)
					am.Draw(a)
					db.Draw(b)
					if am.refreshRect != db.refreshRect {
						t.Fatalf("size %v: drawing and hit areas differ between panels", size)
					}
					if w < 9 || h == 0 {
						if !am.refreshRect.IsZero() {
							t.Fatalf("size %v: refresh hit area exists without a visible button", size)
						}
						continue
					}
					if w == 80 && (!strings.Contains(a.Row(am.rect.Y), "SQLDEMO01") ||
						!strings.Contains(b.Row(db.rect.Y), db.title)) {
						t.Fatal("shared rendering must preserve both panels' title labels")
					}
					r := am.refreshRect
					if r.W != 5 || r.Right() != am.rect.Right()-1 {
						t.Fatal("refresh must have symmetric padding and a one-column right inset")
					}
					titleStyle := theme.StyleTitleInactive()
					if active {
						titleStyle = theme.StyleTitleActive()
					}
					for i, want := range []string{"[", " ", "⟳", " ", "]"} {
						ac, as, _ := a.Get(r.X+i, r.Y)
						bc, bs, _ := b.Get(r.X+i, r.Y)
						if ac != want || bc != want || as != bs {
							t.Fatalf("active %v disabled %v: column %d differs between refresh buttons", active, disabled, i)
						}
						br, bg, bb := as.GetBackground().RGB()
						tr, tg, tb := titleStyle.GetBackground().RGB()
						deltas := []int32{br - tr, bg - tg, bb - tb}
						maxChange := int32(0)
						for _, delta := range deltas {
							maxChange = max(maxChange, delta, -delta)
							if delta < -64 || delta > 64 {
								t.Fatal("refresh tint must stay close to the title background")
							}
						}
						if maxChange < 30 || as.GetForeground() != titleStyle.GetForeground() {
							t.Fatal("refresh needs a visible tint with the existing title foreground")
						}
						if panelRefreshContrast(as) < min(4.5, panelRefreshContrast(titleStyle)) {
							t.Fatalf("active %v: refresh contrast %.2f (title %.2f), foreground %#x, background %#x",
								active, panelRefreshContrast(as), panelRefreshContrast(titleStyle),
								as.GetForeground().Hex(), as.GetBackground().Hex())
						}
						if !as.HasBold() || as.HasUnderline() {
							t.Fatal("refresh must be bold without an underline")
						}

						if as.HasDim() != disabled {
							t.Fatal("refresh availability must be reflected in both panels")
						}
					}
					for _, buf := range []*core.Buffer{a, b} {
						_, style, _ := buf.Get(r.Right(), r.Y)
						if style != titleStyle {
							t.Fatal("refresh styling leaked into the surrounding title bar")
						}
					}
				}
			}
		}
	}
}

func panelRefreshContrast(style tcell.Style) float64 {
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
	fg, bg := luminance(style.GetForeground()), luminance(style.GetBackground())
	return (max(fg, bg) + 0.05) / (min(fg, bg) + 0.05)
}

func TestDetailBrowserConnectionHeadingKeepsTabTitle(t *testing.T) {
	for _, tc := range []struct {
		name, server, profile, want string
		edition                     gosmo.EngineEdition
		port                        int
	}{
		{"native server", "sql.example.com", "", "sql.example.com (SQL Server 16.0.1200.3)", gosmo.EngineEnterprise, 0},
		{"native profile", "sql.example.com", "Daily", "Daily (SQL Server 16.0.1200.3)", gosmo.EngineEnterprise, 0},
		{"Fabric server", "warehouse.example.com", "", "warehouse (Fabric DW)", gosmo.EngineAzureSynapseSrvls, 0},
		{"Fabric profile", "warehouse.example.com", "Daily", "Daily (Fabric DW)", gosmo.EngineAzureSynapseSrvls, 0},
		{"Azure SQL", "sql.example.com", "", "sql (Azure SQL Database)", gosmo.EngineAzureSQLDatabase, 0},
		{"Managed Instance", "mi.example.com", "", "mi (Azure SQL Managed Instance)", gosmo.EngineAzureManagedInst, 0},
		{"native port 1500", "sql.example.com", "", "sql.example.com:1500 (SQL Server 16.0.1200.3)", gosmo.EngineEnterprise, 1500},
		{"native port 1600", "sql.example.com", "", "sql.example.com:1600 (SQL Server 16.0.1200.3)", gosmo.EngineEnterprise, 1600},
		{"Fabric port", "warehouse.example.com", "", "warehouse:1500 (Fabric DW)", gosmo.EngineAzureSynapseSrvls, 1500},
		{"embedded Azure port", "sql.example.com,1500", "", "sql:1500 (Azure SQL Database)", gosmo.EngineAzureSQLDatabase, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			sc, _ := newGConnWith(t, func(info *gosmotest.Info) {
				info.EngineEdition, info.ProductVersion = tc.edition, "16.0.1200.3"
			})
			sc.Opts.Server, sc.Opts.Database, sc.Opts.Port = tc.server, "app", tc.port
			if tc.profile != "" {
				a.cfg.AddOrUpdate(sc.Opts)
				if err := a.cfg.SetProfile(sc.Opts.GeneratedName(), tc.profile, config.AllowRead); err != nil {
					t.Fatal(err)
				}
			}

			am := NewActivityMonitor(a, sc)
			defer am.Close()
			am.SetBounds(0, 0, 140, 20)
			db := NewDetailBrowser("Object Explorer Details")
			db.SetBounds(0, 0, 140, 20)
			root := &explorerNode{label: tc.server, data: nodeData{Type: NodeServer, conn: sc}}
			node := &explorerNode{label: "Tables", explorerItem: explorerItem{Parent: root}, data: nodeData{Type: NodeTables}}
			db.cache[root] = &detailResult{cols: []string{"Name"}}
			db.ShowNodeDetails(a, root)
			if db.title != tc.want || db.Title() != "Object Explorer Details" {
				t.Fatalf("server root must show only connection identity, got %q", db.title)
			}
			db.cache[node] = &detailResult{cols: []string{"Name"}}
			db.ShowNodeDetails(a, node)
			if db.Title() != "Object Explorer Details" {
				t.Fatal("selecting an object changed the fixed tab label")
			}
			details, monitor := core.NewBuffer(140, 20), core.NewBuffer(140, 20)
			db.Draw(details)
			am.Draw(monitor)
			if !strings.Contains(details.Row(0), tc.want+" — Tables") ||
				!strings.Contains(monitor.Row(0), tc.want) {
				t.Fatalf("connection identity differs: details %q, monitor %q", details.Row(0), monitor.Row(0))
			}
			node.label = "Views"
			db.Retitle(a, node)
			if db.title != tc.want+" — Views" || db.Title() != "Object Explorer Details" {
				t.Fatal("retitling must update the selected object, not the tab label")
			}
			db.ShowNodeDetails(a, nil)
			if db.title != "Object Explorer Details" || db.Title() != "Object Explorer Details" {
				t.Fatal("clearing the selection left the previous connection identity")
			}
		})
	}
}
