package matrix_test

import (
	"testing"

	"github.com/andrewloable/go-fastreport/matrix"
)

// Header values of mixed types must keep one consistent order, or the binary
// search misses existing items. nil sorts first (C# MatrixHeaderItem.cs:166-184).
func TestMatrixHeader_MixedValuesOrder(t *testing.T) {
	values := []any{10, "1a", int64(9), nil, "b", 2.5, 100, "10b", nil, 9.0, "1a"}
	for _, c := range []struct {
		sort matrix.SortOrder
		want []any
	}{
		{matrix.SortOrderAscending, []any{nil, 2.5, int64(9), 10, 100, "10b", "1a", "b"}},
		{matrix.SortOrderDescending, []any{"b", "1a", "10b", 100, 10, int64(9), 2.5, nil}},
	} {
		h := matrix.NewMatrixHeader()
		d := matrix.NewHeaderDescriptor("[x]")
		d.Sort = c.sort
		h.Descriptors = append(h.Descriptors, d)
		for i, v := range values {
			h.Find([]any{v}, true, i)
		}
		if len(h.Root.Children) != len(c.want) {
			t.Errorf("%v: %d items, want %d", c.sort, len(h.Root.Children), len(c.want))
			continue
		}
		for i, item := range h.Root.Children {
			if got := matrix.ItemAnyValue(item); got != c.want[i] {
				t.Errorf("%v: item %d = %#v, want %#v", c.sort, i, got, c.want[i])
			}
		}
	}
}
