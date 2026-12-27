package expr

import (
	"reflect"

	"github.com/expr-lang/expr/ast"
)

// intToFloatArgs converts integer arguments of functions that take a float64,
// as C# does implicitly. Without it Round([Quantity]) fails for int columns.
type intToFloatArgs struct{}

// Visit implements ast.Visitor.
func (intToFloatArgs) Visit(node *ast.Node) {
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
		if param.Kind() != reflect.Float64 || t == nil {
			continue
		}
		if v := reflect.Zero(t); v.CanInt() || v.CanUint() {
			ast.Patch(&call.Arguments[i], &ast.BuiltinNode{Name: "float", Arguments: []ast.Node{arg}})
		}
	}
}
