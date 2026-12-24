package slicex

import (
	"slices"
	"strconv"
	"testing"
)

func TestMap(t *testing.T) {
	if got := Map([]int{3, 1, 2}, strconv.Itoa); !slices.Equal(got, []string{"3", "1", "2"}) {
		t.Errorf("Map = %v", got)
	}
	if got := Map[int](nil, strconv.Itoa); got == nil || len(got) != 0 {
		t.Errorf("Map(nil) = %#v, want an empty non-nil slice", got)
	}
}

func TestIndexOr(t *testing.T) {
	xs := []string{"a", "b"}
	if got := IndexOr(xs, "b", 0); got != 1 {
		t.Errorf("present: %d", got)
	}
	if got := IndexOr(xs, "z", 5); got != 5 {
		t.Errorf("absent: %d", got)
	}
}
