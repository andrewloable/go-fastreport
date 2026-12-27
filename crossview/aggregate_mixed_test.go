package crossview

import "testing"

// JSON measures mix int64 and float64 values.
func TestAggregateAdd_MixedNumbers(t *testing.T) {
	for _, vals := range [][]any{{int64(1), 2.5, int64(3)}, {2.5, int64(1), int64(3)}, {int64(1), int64(3), 2.5}} {
		var sum any
		for _, v := range vals {
			sum = aggregateAdd(sum, v)
		}
		if sum != 6.5 {
			t.Errorf("sum of %v = %v, want 6.5", vals, sum)
		}
	}
}
