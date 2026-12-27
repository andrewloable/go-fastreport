package export_test

import (
	"slices"
	"testing"

	"github.com/andrewloable/go-fastreport/export"
)

func TestParsePageNumbers_LimitedToTotalPages(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []int
	}{
		{"1-20000000", []int{0, 1, 2}},
		{"1-2000000000", []int{0, 1, 2}},
		{"2000000000-2", []int{1, 2}},
		{"3-", []int{2}},
		{"3-2", []int{2 - 1, 2}},
		{"3,1", []int{2, 0}}, // input order is kept
		{"2,2", []int{1}},
		{"0,1", []int{0}},
		// Out of range is "no pages"; nil would mean "all pages".
		{"99", []int{}},
		{"50-60", []int{}},
	} {
		got, err := export.ParsePageNumbers(tc.in, 3)
		if err != nil || got == nil || !slices.Equal(got, tc.want) {
			t.Errorf("ParsePageNumbers(%q, 3) = %#v, %v; want %v", tc.in, got, err, tc.want)
		}
	}
	if _, err := export.ParsePageNumbers("x", 3); err == nil {
		t.Error(`"x": want an error`)
	}
}
