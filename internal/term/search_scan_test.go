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
