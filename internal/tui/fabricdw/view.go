package fabricdw

import (
	"math"
	"slices"
	"time"

	"github.com/gdamore/tcell/v3"
	fabricdata "github.com/radix29/gossms/internal/fabricdw"
	"github.com/radix29/gossms/internal/tui/dashboard"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/theme"
)

func (f *State) PoolNames() []string {
	names := []string{"SELECT", "NONSELECT"}
	if s := f.Snapshot; s != nil {
		for _, p := range s.Pools {
			if p.Name != "" && !slices.Contains(names, p.Name) {
				names = append(names, p.Name)
			}
		}
		for name := range s.PoolMetadata {
			if name != "" && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	if f.Pool != "" && !slices.Contains(names, f.Pool) {
		names = append(names, f.Pool)
	}
	slices.Sort(names[2:])
	return names
}

func (f *State) Header(header dashboard.Header, warehouse string) FabricView {
	v := FabricView{
		Header: header, Database: warehouse, Capacity: "N/A",
	}
	if warehouse == "" {
		v.Database = "(not selected)"
		v.Header.Status = "Select a warehouse in Object Explorer to load activity"
	}
	return v
}

func (f *State) BuildView(header dashboard.Header, warehouse string, warehouseActivity bool) FabricView {
	p := theme.Active()
	cyan, green, yellow, blue, red, purple, neutral := p.ChartCyan, p.ChartGreen, p.ChartYellow, p.ChartBlue, p.ChartRed, p.ChartPurple, p.ChartNeutral
	palette := []tcell.Color{green, yellow, cyan, blue, red, purple, neutral}
	poolColor := green
	for i, name := range f.PoolNames() {
		if name == f.Pool {
			poolColor = palette[i%len(palette)]
			break
		}
	}
	v := f.Header(header, warehouse)
	v.WarehouseActivity = warehouseActivity
	v.Interval, v.MinGutter = Interval, f.Gutter
	v.Pools = []FabricPoolView{
		{Name: f.Pool,
			Series: []charts.Series{{Label: "Vnodes %", Short: "Vnodes", Color: poolColor}},
			Used:   []charts.Series{{Label: "Vnodes used", Short: "Used", Color: poolColor}}},
	}
	v.PoolKPIs = []charts.KPI{
		{Label: "Max usage:", Value: "N/A"},
		{Label: "Read optimized:", Value: "N/A"},
	}
	v.CPU = []charts.Series{{Label: "No pool", Short: "No pool", Color: green}}
	v.IO = []charts.Series{
		{Label: "Remote", Short: "Remote", Color: neutral},
		{Label: "Disk", Short: "Disk", Color: yellow},
		{Label: "Memory", Short: "Memory", Color: purple},
	}
	v.Cache = []charts.Series{{Label: "Memory hit % (MB)", Short: "Memory %", Color: green}}
	s := f.Snapshot
	poolErr, requestErr := error(nil), error(nil)
	if s != nil {
		if s.WorkspaceCapacity != "" {
			v.Capacity = s.WorkspaceCapacity
		}
		poolErr, requestErr = s.PoolError, s.RequestError
	}
	if errs := f.SourceErrors; errs != nil {
		poolErr, requestErr = errs.Pool, errs.Request
	}
	if poolErr != nil {
		v.PoolStatus = "Unavailable: " + poolErr.Error()
	}
	if requestErr != nil {
		v.RequestStatus = "Unavailable: " + requestErr.Error()
	}
	if s == nil {
		return v
	}
	v.Times = make([]time.Time, len(s.Times))
	for i, at := range s.Times {
		v.Times[i] = at.Local()
	}
	v.Interval = s.Window.Interval
	for _, p := range s.Pools {
		if p.Name == f.Pool {
			v.Pools[0].Series[0].Values = p.Usage
			v.Pools[0].Used[0].Values = p.Used
			v.Pools[0].Times = p.Times
			break
		}
	}
	metadata := s.PoolMetadata[f.Pool]
	if value := metadata.OptimizedForReads; value != nil {
		v.PoolKPIs[1].Value = "No"
		if *value {
			v.PoolKPIs[1].Value = "Yes"
		}
	}
	if metadata.MaxResourcePercentage != nil {
		v.PoolKPIs[0].Value = fabricdata.FormatFabricNumber(*metadata.MaxResourcePercentage) + "%"
	}
	v.CPU = nil
	for i, p := range s.CPU {
		v.CPU = append(v.CPU, charts.Series{Label: p.Name, Short: p.Name, Color: palette[i%len(palette)], Values: p.Values})
	}
	if len(v.CPU) == 0 {
		missing := make([]float64, len(s.Times))
		for i := range missing {
			missing[i] = math.NaN()
		}
		v.CPU = []charts.Series{{Label: "No pool", Short: "No pool", Color: green, Values: missing}}
	}
	v.IO[0].Values, v.IO[1].Values, v.IO[2].Values = s.Remote, s.Disk, s.Memory
	v.Cache[0].Values = s.Cache
	if poolErr == nil && s.PoolRows == 0 {
		v.PoolStatus = "No pool rows in window; widen History. Missing events do not prove idle."
	}
	if requestErr == nil && s.RequestRows == 0 {
		v.RequestStatus = "No completed requests overlap this window; widen History. Later arrivals are possible."
	}
	return v
}
