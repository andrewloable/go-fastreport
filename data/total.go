package data

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
)

// TotalType identifies the aggregate function a Total computes.
type TotalType int

const (
	// TotalTypeSum computes the sum of values.
	TotalTypeSum TotalType = iota
	// TotalTypeMin computes the minimum value.
	TotalTypeMin
	// TotalTypeMax computes the maximum value.
	TotalTypeMax
	// TotalTypeAvg computes the average value.
	TotalTypeAvg
	// TotalTypeCount counts non-nil values.
	TotalTypeCount
	// TotalTypeCountDistinct counts distinct non-nil values.
	TotalTypeCountDistinct
)

// AggregateTotal is a richer Total that tracks aggregate state.
// It is the Go equivalent of FastReport.Data.Total.
//
// The simple Total struct in helper.go acts as a name/value pair; this type
// performs the actual accumulation used by the engine.
type AggregateTotal struct {
	// Name is the total's unique identifier (used in expressions like [GrandTotal]).
	Name string
	// TotalType is the aggregate function.
	TotalType TotalType
	// Expression is the value expression evaluated per row (empty for Count).
	Expression string
	// EvaluateCondition is an optional filter expression; empty means always evaluate.
	EvaluateCondition string
	// IncludeInvisibleRows includes rows whose band is hidden.
	IncludeInvisibleRows bool
	// ResetAfterPrint resets the total after it is printed.
	ResetAfterPrint bool
	// ResetOnReprint controls whether the total resets when a band is reprinted
	// (e.g. RepeatOnEveryPage). C# default is true.
	ResetOnReprint bool
	// Evaluator is the name of the DataBand that drives this total.
	Evaluator string
	// PrintOn is the name of the band where the total is printed/reset.
	PrintOn string

	// IsPageFooter mirrors C# Total.IsPageFooter: true when PrintOn is a
	// PageFooterBand, ColumnFooterBand, or a HeaderFooterBandBase with
	// RepeatOnEveryPage.  StartKeep/EndKeep only take effect for page-footer
	// totals; all other totals are unaffected by the keep-together mechanism.
	// Set by the engine during initTotals().
	IsPageFooter bool

	// internal state
	sum            float64
	sumErr         float64 // rounding error lost from sum (Neumaier)
	count          int
	minVal         float64
	maxVal         float64
	distinctValues map[any]struct{}
	initialized    bool

	// keepTotal collects the values added between StartKeep and EndKeep;
	// non-nil while keeping.
	keepTotal *AggregateTotal
}

// NewAggregateTotal creates an AggregateTotal with defaults (TotalTypeSum,
// ResetOnReprint=true matching C# default).
func NewAggregateTotal(name string) *AggregateTotal {
	return &AggregateTotal{
		Name:           name,
		TotalType:      TotalTypeSum,
		ResetOnReprint: true,
		distinctValues: make(map[any]struct{}),
	}
}

// Reset clears the accumulated state. Values collected since StartKeep are not
// part of that state yet and survive, as in C# Total.Clear().
func (t *AggregateTotal) Reset() {
	t.sum = 0
	t.sumErr = 0
	t.count = 0
	t.minVal = math.MaxFloat64
	t.maxVal = -math.MaxFloat64
	t.distinctValues = make(map[any]struct{})
	t.initialized = false
}

// Add accumulates a value into the aggregate.
// value must be convertible to float64 for numeric aggregates.
// While keeping, the value only becomes part of Value() at EndKeep.
func (t *AggregateTotal) Add(value any) error {
	if value == nil {
		return nil
	}
	if t.keepTotal != nil {
		return t.keepTotal.Add(value)
	}
	switch t.TotalType {
	case TotalTypeCount:
		t.count++
		return nil
	case TotalTypeCountDistinct:
		// Values such as []byte cannot be map keys; use their content instead.
		if !reflect.ValueOf(value).Comparable() {
			value = fmt.Sprintf("%#v", value)
		}
		t.distinctValues[value] = struct{}{}
		return nil
	}
	f, err := toFloat64(value)
	if err != nil {
		return fmt.Errorf("AggregateTotal %q: %w", t.Name, err)
	}
	t.addSum(f)
	t.count++
	if !t.initialized || f < t.minVal {
		t.minVal = f
	}
	if !t.initialized || f > t.maxVal {
		t.maxVal = f
	}
	t.initialized = true
	return nil
}

// addSum adds f to the sum with Neumaier compensated summation.
func (t *AggregateTotal) addSum(f float64) {
	s := t.sum + f
	if math.Abs(t.sum) >= math.Abs(f) {
		t.sumErr += (t.sum - s) + f
	} else {
		t.sumErr += (f - s) + t.sum
	}
	t.sum = s
}

// total returns the compensated sum.
func (t *AggregateTotal) total() float64 {
	if math.IsInf(t.sum, 0) {
		return t.sum // the compensation of an infinite sum is NaN
	}
	return t.sum + t.sumErr
}

// roundSum removes binary rounding noise (0.30000000000000004) from a sum.
// C# sums decimals exactly. Whole numbers are returned unchanged.
//
// ponytail: 15 significant digits is the ceiling for fractional sums (cents are
// exact below 10 trillion); use a decimal type if more is needed.
func roundSum(v float64) float64 {
	if v == math.Trunc(v) {
		return v
	}
	r, err := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 15, 64), 64)
	if err != nil {
		return v
	}
	return r
}

// Value returns the computed aggregate result.
func (t *AggregateTotal) Value() any {
	switch t.TotalType {
	case TotalTypeSum:
		return roundSum(t.total())
	case TotalTypeMin:
		if !t.initialized {
			return nil
		}
		return t.minVal
	case TotalTypeMax:
		if !t.initialized {
			return nil
		}
		return t.maxVal
	case TotalTypeAvg:
		if t.count == 0 {
			return nil
		}
		return roundSum(t.total() / float64(t.count))
	case TotalTypeCount:
		return t.count
	case TotalTypeCountDistinct:
		return len(t.distinctValues)
	default:
		return nil
	}
}

// StartKeep makes Add collect values separately until EndKeep, so that a page
// footer printed in between does not include rows that move to the next page.
// Only page-footer totals (IsPageFooter=true) participate in the keep mechanism.
// Mirrors C# Total.StartKeep() which early-returns when !IsPageFooter or already keeping.
func (t *AggregateTotal) StartKeep() {
	if !t.IsPageFooter || t.keepTotal != nil {
		return
	}
	t.keepTotal = t.Clone()
}

// EndKeep merges the values collected since StartKeep into the total.
// Only page-footer totals (IsPageFooter=true) are affected.
// Mirrors C# Total.EndKeep() which early-returns when !IsPageFooter or not keeping.
func (t *AggregateTotal) EndKeep() {
	if !t.IsPageFooter || t.keepTotal == nil {
		return
	}
	k := t.keepTotal
	t.keepTotal = nil
	t.addSum(k.sum)
	t.sumErr += k.sumErr
	t.count += k.count
	if k.initialized {
		if !t.initialized || k.minVal < t.minVal {
			t.minVal = k.minVal
		}
		if !t.initialized || k.maxVal > t.maxVal {
			t.maxVal = k.maxVal
		}
		t.initialized = true
	}
	for v := range k.distinctValues {
		t.distinctValues[v] = struct{}{}
	}
}

// Clone creates a copy of the AggregateTotal with the same configuration
// but fresh (zero) accumulator state. The clone is not keeping.
func (t *AggregateTotal) Clone() *AggregateTotal {
	return &AggregateTotal{
		Name:                 t.Name,
		TotalType:            t.TotalType,
		Expression:           t.Expression,
		EvaluateCondition:    t.EvaluateCondition,
		IncludeInvisibleRows: t.IncludeInvisibleRows,
		ResetAfterPrint:      t.ResetAfterPrint,
		ResetOnReprint:       t.ResetOnReprint,
		Evaluator:            t.Evaluator,
		PrintOn:              t.PrintOn,
		IsPageFooter:         t.IsPageFooter,
		distinctValues:       make(map[any]struct{}),
	}
}

