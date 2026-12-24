// Package slicex holds the slice helpers the standard library's slices package
// leaves out. Standard library only.
package slicex

import "slices"

// Map returns f of each element of xs, in order; never nil.
func Map[T, U any](xs []T, f func(T) U) []U {
	out := make([]U, len(xs))
	for i, x := range xs {
		out[i] = f(x)
	}
	return out
}

// IndexOr is slices.Index, or def when v is not in xs: a dropdown's selection
// for a value its list may not hold.
func IndexOr[T comparable](xs []T, v T, def int) int {
	if i := slices.Index(xs, v); i >= 0 {
		return i
	}
	return def
}
