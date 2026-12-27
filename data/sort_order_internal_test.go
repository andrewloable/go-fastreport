package data

import (
	"math"
	"slices"
	"sync"
	"testing"
	"time"
)

func sortedColumn(vals ...any) []any {
	ds := NewBaseDataSource("t")
	for _, v := range vals {
		ds.AddRow(map[string]any{"v": v})
	}
	ds.SortRows([]SortSpec{{Column: "v"}})
	out := make([]any, len(ds.rows))
	for i, r := range ds.rows {
		out[i] = r["v"]
	}
	return out
}

func TestSortRows_MixedValues(t *testing.T) {
	dec := time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC)
	jan := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	// Same day as jan in UTC order, but its text starts with "2024".
	west := time.Date(2024, 12, 31, 23, 0, 0, 0, time.FixedZone("W", -5*3600))
	// A year above 9999 is later, but its text sorts first.
	far := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct{ in, want []any }{
		"bool and nil":    {[]any{true, nil, false, nil}, []any{nil, nil, false, true}},
		"mixed numbers":   {[]any{3, 2.5, int64(1), uint8(2), float32(0.5)}, []any{float32(0.5), int64(1), uint8(2), 2.5, 3}},
		"negative number": {[]any{1.5, -2, nil, int64(0)}, []any{nil, -2, int64(0), 1.5}},
		"times":           {[]any{far, west, jan, nil, dec}, []any{nil, dec, jan, west, far}},
		"string, number":  {[]any{"abc", 10, "5", 9}, []any{9, 10, "5", "abc"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := sortedColumn(tc.in...)
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}

// A comparator that is not transitive gives an order that depends on the input.
func TestCompareAny_ConsistentOrder(t *testing.T) {
	type status int
	var nilPtr *int
	vals := []any{
		nil, nilPtr, false, true, 9, 10, "1a", "9", "10", "", int64(1) << 53, int64(1)<<53 + 1,
		float64(1 << 53), uint64(math.MaxUint64), int64(math.MaxInt64), float64(1 << 63),
		-1, 2.5, float32(2.5), math.NaN(), math.Inf(1), math.Inf(-1), status(3),
		time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC), time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		[]byte("x"), struct{ A int }{1},
	}
	for _, a := range vals {
		for _, b := range vals {
			ab := compareAny(a, b)
			if ab != -compareAny(b, a) {
				t.Errorf("not antisymmetric: %v (%T), %v (%T)", a, a, b, b)
			}
			for _, c := range vals {
				if ab <= 0 && compareAny(b, c) <= 0 && compareAny(a, c) > 0 {
					t.Errorf("not transitive: %v (%T) <= %v (%T) <= %v (%T)", a, a, b, b, c, c)
				}
			}
		}
	}
	if compareAny(int64(1)<<53, int64(1)<<53+1) != -1 {
		t.Error("large integers must be compared exactly")
	}
}

// Run with -race: each report sorts its own data, so concurrent sorts must not
// share a collator.
func TestSortRows_ConcurrentCollation(t *testing.T) {
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 50 {
				got := sortedColumn("zèbre", "éclair", "âme", "ete", "été", "azur", "eau")
				want := []any{"âme", "azur", "eau", "éclair", "ete", "été", "zèbre"}
				if !slices.Equal(got, want) {
					t.Errorf("got %v, want %v", got, want)
					return
				}
			}
		})
	}
	wg.Wait()
}

// JSON columns mix int64 and float64: 9 and 9.5 must not be compared as 9 and 9.
func TestFilterCompare_MixedNumbers(t *testing.T) {
	for _, tc := range []struct {
		a, b any
		want int
	}{
		{int64(9), 9.5, -1}, {9.5, int64(9), 1}, {10, 9.5, 1}, {int32(3), 3.0, 0},
		{int64(1)<<53 + 1, int64(1) << 53, 1},
	} {
		if got, ok := compare(tc.a, tc.b); !ok || got != tc.want {
			t.Errorf("compare(%v, %v) = %d, %v, want %d", tc.a, tc.b, got, ok, tc.want)
		}
	}
	if _, ok := compare(1, "1"); ok {
		t.Error("a number and text must not be comparable")
	}
}
