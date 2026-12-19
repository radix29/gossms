package dashboard

import (
	"fmt"
	"strings"
	"testing"

	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

func TestDrawInstanceLimitsBindFormattedFactsInColumnMajorOrder(t *testing.T) {
	v := fullInstance()
	v.Limits = nil
	for i := range 20 {
		v.Limits = append(v.Limits, LimitRow{Label: fmt.Sprintf("Limit %02d", i), Value: fmt.Sprintf("%d MB", 100+i)})
	}
	b := core.NewBuffer(InstanceCanvasW+4, InstanceCanvasH+4)
	r := core.Rect{X: 2, Y: 1, W: InstanceCanvasW, H: InstanceCanvasH}
	DrawInstance(b, r, v)
	heading := -1
	for y, line := range b.Rows() {
		if strings.Contains(line, "INSTANCE LIMITS") {
			heading = y
			break
		}
	}
	if heading < 0 {
		t.Fatal("limits section missing")
	}
	for i := range len(v.Limits) {
		x, y := r.X+1+(i/7)*48, heading+1+i%7
		row := []rune(b.Row(y))
		if got := strings.TrimSpace(string(row[x : x+30])); got != v.Limits[i].Label {
			t.Fatalf("fact %d label = %q, want %q", i, got, v.Limits[i].Label)
		}
		if got := strings.TrimSpace(string(row[x+30 : x+47])); got != v.Limits[i].Value {
			t.Fatalf("fact %d value = %q, want %q", i, got, v.Limits[i].Value)
		}
		if _, style, _ := b.Get(x, y); style != theme.StylePanel().Foreground(theme.Active().TextDim) {
			t.Fatalf("fact %d lost its label style", i)
		}
	}
}

func TestDrawInstanceShortLimitsBodyDoesNotLeakAnotherColumn(t *testing.T) {
	v := fullInstance()
	v.Limits = nil
	for i := range 8 {
		v.Limits = append(v.Limits, LimitRow{Label: fmt.Sprintf("Limit %d", i), Value: fmt.Sprint(i)})
	}
	b := core.NewBuffer(InstanceCanvasW, InstanceCanvasH)
	DrawInstance(b, b.Rect(), v)
	heading := -1
	for y, line := range b.Rows() {
		if strings.Contains(line, "INSTANCE LIMITS") {
			heading = y
			break
		}
	}
	if heading < 0 {
		t.Fatal("limits section missing")
	}
	b.Fill('!', theme.StylePanel())
	DrawInstance(b, core.Rect{W: InstanceCanvasW, H: heading + 3}, v)
	for row := range 2 {
		line := b.Row(heading + 1 + row)
		for col := range 3 {
			if want := fmt.Sprintf("Limit %d", col*2+row); !strings.Contains(line, want) {
				t.Fatalf("short limits row missing %q: %q", want, line)
			}
		}
		for x := 145; x < InstanceCanvasW; x++ {
			if text, _, _ := b.Get(x, heading+1+row); text != " " {
				t.Fatalf("clipped tail leaked an extra column at %d,%d", x, heading+1+row)
			}
		}
	}
	if got := b.Row(heading + 3); strings.Trim(got, "!") != "" {
		t.Fatal("limits body escaped the available height")
	}
}
