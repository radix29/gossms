package fabricdw

import (
	"math"
	"testing"
	"time"
)

func TestFabricNumberFormattingHandlesRoundingEdges(t *testing.T) {
	for _, tc := range []struct {
		value float64
		want  string
	}{
		{math.NaN(), "0"}, {math.Inf(1), "0"}, {math.Inf(-1), "0"},
		{-0.04, "0"}, {-0.16, "-0.2"}, {0.999, "1"},
		{1.49, "1"}, {1.5, "2"}, {1e20, "100000000000000000000"},
	} {
		if got := FormatFabricNumber(tc.value); got != tc.want {
			t.Errorf("format %v: got %q, want %q", tc.value, got, tc.want)
		}
	}
}

func TestFabricWindowCompleteRetention(t *testing.T) {
	now := time.Date(2026, 12, 1, 22, 47, 19, 123000000, time.FixedZone("local", 3600))
	for _, width := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 6 * time.Hour, 24 * time.Hour} {
		w, err := NewFabricWindow(now, width, 100000)
		if err != nil {
			t.Fatal(err)
		}
		if w.From.Before(now.Add(-30*24*time.Hour)) || !w.To.Equal(now.UTC().Add(-15*time.Minute).Truncate(time.Minute)) || w.From.Location() != time.UTC {
			t.Errorf("invalid complete window: %+v", w)
		}
		if width == 24*time.Hour && w.To.Sub(w.From)/width != 29 {
			t.Fatal("daily cutoff synthesized an old thirtieth day")
		}
	}
	w, _ := NewFabricWindow(now, time.Minute, 15)
	if w.To.Sub(w.From) != 15*time.Minute {
		t.Fatalf("15 columns: %+v", w)
	}
	w, _ = NewFabricWindow(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), 24*time.Hour, 100)
	if w.To.Sub(w.From) != 29*24*time.Hour || w.To.Day() != 30 {
		t.Fatalf("midnight: %+v", w)
	}
	for _, tc := range []struct {
		width   time.Duration
		columns int
	}{{2 * time.Minute, 15}, {time.Minute, 0}, {time.Minute, -1}} {
		if _, err := NewFabricWindow(now, tc.width, tc.columns); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
}

func TestFabricWindowLeavesAnIngestionDelayBeforeEveryScale(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 7, 19, 0, time.UTC)
	to := time.Date(2026, 12, 1, 23, 52, 0, 0, time.UTC)
	for _, interval := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 6 * time.Hour, 24 * time.Hour} {
		w, err := NewFabricWindow(now, interval, 100000)
		if err != nil {
			t.Fatal(err)
		}
		if !w.To.Equal(to) || w.From.Before(now.Add(-30*24*time.Hour)) {
			t.Errorf("interval %v: window %+v, want end %v inside retention", interval, w, to)
		}
	}
}

func TestFabricWindowSlidesWithRefreshMinute(t *testing.T) {
	zone := time.FixedZone("local", 3600)
	now := time.Date(2026, 12, 3, 14, 56, 23, 999000000, zone)
	for _, minutes := range []int{0, 5} {
		w, err := NewFabricWindow(now.Add(time.Duration(minutes)*time.Minute), 15*time.Minute, 2)
		if err != nil {
			t.Fatal(err)
		}
		from := time.Date(2026, 12, 3, 14, 11+minutes, 0, 0, zone)
		to := time.Date(2026, 12, 3, 14, 41+minutes, 0, 0, zone)
		if !w.From.Equal(from) || !w.To.Equal(to) || w.From.Location() != time.UTC || w.To.Location() != time.UTC {
			t.Fatalf("refresh %v: got %+v, want UTC window %v - %v", now, w, from, to)
		}
	}
}
