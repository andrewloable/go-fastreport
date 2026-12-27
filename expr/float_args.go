package expr

import (
	"fmt"
	"math"
	"reflect"

	exprlib "github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
)

// wholeNumberFunc is called for the numeric arguments of functions that take an
// int. C# needs a cast when the argument is a long or a double; here the values
// of a column are always int64 or float64, so whole numbers are accepted.
var wholeNumberFunc = exprlib.Function("__wholeNumber", func(args ...any) (any, error) {
	switch v := reflect.ValueOf(args[0]); {
	case v.CanInt():
		return int(v.Int()), nil
	case v.CanUint() && v.Uint() <= math.MaxInt64:
		return int(v.Uint()), nil
	case v.CanFloat() && v.Float() == math.Trunc(v.Float()) && math.Abs(v.Float()) < 1<<63:
		return int(v.Float()), nil
	}
	return nil, fmt.Errorf("the function needs a whole number, got %v (%T)", args[0], args[0])
}, new(func(any) int))

// convertNumberArgs converts integer arguments of functions that take a
// float64, as C# does implicitly, and numeric arguments of functions that take
// an int. Without it Round([Quantity]) and MonthName([Month]) fail for int64
// columns.
type convertNumberArgs struct{}

// Visit implements ast.Visitor.
func (convertNumberArgs) Visit(node *ast.Node) {
	call, ok := (*node).(*ast.CallNode)
	if !ok {
		return
	}
	fn := call.Callee.Type()
	if fn == nil || fn.Kind() != reflect.Func {
		return
	}
	for i, arg := range call.Arguments {
		var param reflect.Type
		switch last := fn.NumIn() - 1; {
		case fn.IsVariadic() && i >= last:
			param = fn.In(last).Elem()
		case i <= last:
			param = fn.In(i)
		default:
			return // too many arguments: the compiler reports it
		}
		t := arg.Type()
		if t == nil {
			continue
		}
		switch param.Kind() {
		case reflect.Float64:
			if v := reflect.Zero(t); v.CanInt() || v.CanUint() {
				ast.Patch(&call.Arguments[i], &ast.BuiltinNode{Name: "float", Arguments: []ast.Node{arg}})
			}
		case reflect.Int:
			if t.Kind() == reflect.Interface || t.Kind() != reflect.Int && isNumber(t) {
				node := &ast.CallNode{Callee: &ast.IdentifierNode{Value: "__wholeNumber"}, Arguments: []ast.Node{arg}}
				ast.Patch(&call.Arguments[i], node)
			}
		}
	}
}

// isNumber reports whether t is an integer or floating-point type.
func isNumber(t reflect.Type) bool {
	if t == nil {
		return false
	}
	v := reflect.Zero(t)
	return v.CanInt() || v.CanUint() || v.CanFloat()
}
