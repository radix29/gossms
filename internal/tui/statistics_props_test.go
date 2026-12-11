package tui

import (
	"testing"

	gosmo "github.com/radix29/gosmo"
)

// The Details page's Sampling method is the last update's actual ratio,
// RowsSampled/Rows — never PersistedSamplePercent, the policy a later
// automatic update reuses.
func TestStatisticSamplingMethodUsesActualRatio(t *testing.T) {
	for _, tc := range []struct {
		name string
		hdr  gosmo.StatisticHeader
		want string
	}{
		{"never updated", gosmo.StatisticHeader{}, "Not yet computed"},
		{"half sampled, no persisted policy", gosmo.StatisticHeader{Updated: "x", Rows: 100, RowsSampled: 50}, "Sample 50.0 %"},
		{"half sampled, other persisted policy", gosmo.StatisticHeader{Updated: "x", Rows: 100, RowsSampled: 50, PersistedSamplePercent: 25}, "Sample 50.0 %"},
		{"full scan", gosmo.StatisticHeader{Updated: "x", Rows: 100, RowsSampled: 100, PersistedSamplePercent: 25}, "Full scan"},
		{"just short of full never rounds up", gosmo.StatisticHeader{Updated: "x", Rows: 100000, RowsSampled: 99999}, "Sample 99.9 %"},
		{"empty table", gosmo.StatisticHeader{Updated: "x"}, "No rows"},
		{"nothing sampled", gosmo.StatisticHeader{Updated: "x", Rows: 100}, "No rows sampled"},
	} {
		if got := statisticSamplingMethod(&tc.hdr); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
