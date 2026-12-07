package metrics

import (
	"slices"
	"testing"
)

func TestRing(t *testing.T) {
	r := NewRing[int](3)
	if _, ok := r.Last(); ok {
		t.Fatal("empty ring has a last value")
	}
	for i := 1; i <= 5; i++ {
		r.Push(i)
	}
	if got := r.Values(); !slices.Equal(got, []int{3, 4, 5}) {
		t.Fatalf("Values = %v", got)
	}
	if v, _ := r.Last(); v != 5 {
		t.Fatalf("Last = %d", v)
	}
	r.Resize(2)
	if got := r.Values(); !slices.Equal(got, []int{4, 5}) {
		t.Fatalf("after shrink Values = %v", got)
	}
	r.Resize(4)
	r.Push(6)
	if got := r.Values(); !slices.Equal(got, []int{4, 5, 6}) || r.Cap() != 4 {
		t.Fatalf("after grow Values = %v cap %d", got, r.Cap())
	}
}
