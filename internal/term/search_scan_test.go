// Derived from Motty 0.5.18 (internal/term/search.go), Copyright 2026 Motty contributors.
// Modified for pshell in 2026 under the Apache License, Version 2.0.

package term

import (
	"slices"
	"testing"
)

func TestSearchScanSoftWrapAndOrdering(t *testing.T) {
	screen := New(5, 3, 50)
	screen.Write([]byte("abcde界F\r\nabcde界F\r\nabcde界F\r\nabcde界F"))
	for _, back := range []bool{true, false} {
		for _, limit := range []int{1, 3, 10} {
			want, index, trunc := screen.SearchFrom(nil, "e界f", limit, 3, back)
			if len(want) != min(4, limit) {
				t.Fatalf("fixture %v", want)
			}
			var scan SearchScan
			scan.Begin(nil, "e界f", limit, 3, back)
			for !scan.Advance(screen, 1) {
			}
			got, i, cut := scan.Results()
			if !slices.Equal(got, want) || i != index || cut != trunc {
				t.Fatalf("got %v %d %v want %v %d %v", got, i, cut, want, index, trunc)
			}
		}
	}
}

func TestSearchScanSelection(t *testing.T) {
	screen := New(5, 5, 2)
	screen.Write([]byte("abcde界F\r\nabcde界F\r\nabcde"))
	p := func(row, col int) Point { return Point{screen.RetainedLine(row), col} }
	for _, tc := range []struct {
		query string
		a, b  Point
		block bool
		want  int
	}{
		{"e界f", p(3, 2), p(2, 4), false, 2},
		{"e界f", p(0, 0), p(3, 4), true, -1},
		{"界", p(1, 0), p(1, 0), false, -1},
		{"界", p(1, 0), p(1, 1), false, 1},
		{"abc", p(0, 1), p(4, 1), false, 2},
		{"abc", p(4, 1), p(0, 4), true, -1},
		{"Fa", p(0, 0), p(4, 4), false, -1},
	} {
		scope, ok := screen.SelectionRange(tc.a, tc.b, tc.block)
		if !ok {
			t.Fatal(tc)
		}
		var scan SearchScan
		scan.Begin(nil, tc.query, 1, 0, false)
		scan.LimitTo(scope)
		for !scan.Advance(screen, 1) {
		}
		hits, _, cut := scan.Results()
		if cut || tc.want < 0 && len(hits) != 0 || tc.want >= 0 && (len(hits) != 1 || hits[0].Start.Line != tc.want) {
			t.Errorf("%+v got %v truncated=%v", tc, hits, cut)
		}
	}
	a, b := p(0, 0), p(1, 2)
	screen.Write([]byte("\r\n1\r\n2\r\n3\r\n4"))
	if _, ok := screen.SelectionRange(a, b, false); ok {
		t.Fatal("evicted selection still valid")
	}
}
