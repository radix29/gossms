// Package fabricdw reads and models Fabric Warehouse Query Insights history.
package fabricdw

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// FabricWindow covers complete UTC buckets within rolling Query Insights retention.
type FabricWindow struct {
	From, To time.Time
	Interval time.Duration
}

// NewFabricWindow allows for ingestion lag without moving the retention cutoff
// back with it: the oldest complete bucket must still be inside the last 30 days.
func NewFabricWindow(now time.Time, interval time.Duration, columns int) (FabricWindow, error) {
	switch interval {
	case time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 6 * time.Hour, 24 * time.Hour:
	default:
		return FabricWindow{}, fmt.Errorf("unsupported Fabric bucket width: %v", interval)
	}
	if columns <= 0 || now.IsZero() {
		return FabricWindow{}, fmt.Errorf("fabric history needs a server clock and positive plot width")
	}
	now = now.UTC()
	to := now.Add(-15 * time.Minute).Truncate(time.Minute)
	n := min(columns, int(to.Sub(now.Add(-30*24*time.Hour))/interval))
	if n <= 0 {
		return FabricWindow{}, fmt.Errorf("no complete Fabric buckets")
	}
	return FabricWindow{From: to.Add(-time.Duration(n) * interval), To: to, Interval: interval}, nil
}

type FabricSeries struct {
	Name   string
	Values []float64
}

type FabricPool struct {
	Name                   string
	Times                  []time.Time
	Usage, Used, Available []float64
	CacheVnodes            []bool
}

type FabricPoolMetadata struct {
	OptimizedForReads     *bool
	MaxResourcePercentage *float64
}

type FabricDetail struct{ Group, Label, Value string }

func FormatPoolNumber(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "N/A"
	}
	return FormatFabricNumber(v)
}

// FormatFabricNumber keeps one decimal below one, whole numbers otherwise.
func FormatFabricNumber(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) || v == 0 {
		return "0"
	}
	if math.Abs(v) >= 1 {
		return fmt.Sprintf("%.0f", math.Round(v))
	}
	value := strings.TrimSuffix(fmt.Sprintf("%.1f", math.Round(v*10)/10), ".0")
	if value == "-0" {
		return "0"
	}
	return value
}

// FabricSnapshot is replaced on every successful load, never spliced with older
// buckets. Unknown values (including an empty source) are NaN, not measured zero.
type FabricSnapshot struct {
	Window                      FabricWindow
	At                          time.Time
	Database                    string
	WorkspaceCapacity           string // Latest reported SKU, not a bucket value.
	Times                       []time.Time
	Pools                       []FabricPool
	PoolMetadata                map[string]FabricPoolMetadata
	CPU                         []FabricSeries
	Remote, Disk, Memory, Cache []float64
	PoolError, RequestError     error
	PoolRows, RequestRows       int
	Details                     [][]FabricDetail
}
