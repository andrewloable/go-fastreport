package expr

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"

	exprlib "github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/vm"
	"github.com/expr-lang/expr/vm/runtime"

	"github.com/andrewloable/go-fastreport/format"
	"github.com/andrewloable/go-fastreport/functions"
)

// addFunc is called for "+" unless both operands are known to be numbers or both
// to be strings. Unlike the expression language itself, C# lets a string be
// added to a value of any type ("Printed on " + [Date], "Qty: " + [Quantity]).
var addFunc = exprlib.Function("__add", func(args ...any) (any, error) {
	a, b := args[0], args[1]
	for _, v := range args {
		if _, err := checkValue("+", v); err != nil {
			return nil, err
		}
	}
	_, aIsString := a.(string)
	_, bIsString := b.(string)
	if aIsString || bIsString {
		return format.ToText(a) + format.ToText(b), nil
	}
	return runtime.Add(a, b), nil // panics like the built-in "+"
}, new(func(string, any) string), new(func(any, string) string), new(func(any, any) any))

// addValues replaces "+" by a call of addFunc.
type addValues struct{}

// Visit implements ast.Visitor.
func (addValues) Visit(node *ast.Node) {
	sum, ok := (*node).(*ast.BinaryNode)
	if !ok || sum.Operator != "+" {
		return
	}
	l, r := sum.Left.Type(), sum.Right.Type()
	if isNumber(l) && isNumber(r) || l != nil && l == r && l.Kind() == reflect.String {
		return
	}
	ast.Patch(node, &ast.CallNode{
		Callee:    &ast.IdentifierNode{Value: "__add"},
		Arguments: []ast.Node{sum.Left, sum.Right},
	})
}

// Env is the evaluation environment (variable bindings).
type Env map[string]any

// EvalResult holds the result of expression evaluation.
type EvalResult struct {
	Value any
	Err   error
}

// ProgramCache holds compiled expressions. Give the same cache to several
// Evaluators (NewEvaluatorWithCache) to compile each expression once. It is not
// safe for concurrent use.
type ProgramCache map[string]*vm.Program

// maxCachedPrograms bounds a ProgramCache; a full cache is cleared.
const maxCachedPrograms = 1000

// Evaluator compiles and evaluates FastReport expressions.
type Evaluator struct {
	env   Env
	cache ProgramCache
}

// NewEvaluator creates a new Evaluator with the given environment.
func NewEvaluator(env Env) *Evaluator {
	return NewEvaluatorWithCache(env, make(ProgramCache))
}

// NewEvaluatorWithCache creates a new Evaluator that takes compiled programs
// from cache, which must not be nil, and adds new ones to it.
func NewEvaluatorWithCache(env Env, cache ProgramCache) *Evaluator {
	if env == nil {
		env = make(Env)
	}
	return &Evaluator{
		env:   env,
		cache: cache,
	}
}

// SetVar sets a variable in the evaluation environment.
func (e *Evaluator) SetVar(name string, value any) {
	e.env[name] = value
	// Invalidate cached programs because env shape may have changed.
	e.cache = make(ProgramCache)
}

// GetVar gets a variable from the environment.
func (e *Evaluator) GetVar(name string) (any, bool) {
	v, ok := e.env[name]
	return v, ok
}

// Eval evaluates an expression string and returns the result.
// For simple variable references (identifiers without operators), it first
// looks up env directly for performance. For complex expressions it uses
// expr-lang/expr with a merged environment that includes built-in functions.
func (e *Evaluator) Eval(expression string) (any, error) {
	expression = strings.TrimSpace(expression)
	if expression == "" {
		return nil, nil
	}

	// Fast path: simple identifier lookup (no spaces, no operators).
	if isSimpleIdent(expression) {
		if v, ok := e.env[expression]; ok {
			return checkValue(expression, v)
		}
	}

	// Build a merged environment: standard functions (base) + built-in
	// expr-specific wrappers (override) + user variables (highest priority).
	stdFns := functions.All()
	merged := make(map[string]any, len(e.env)+len(stdFns)+len(BuiltinFunctions()))
	for k, v := range stdFns {
		merged[k] = v
	}
	// BuiltinFunctions overrides entries from functions.All() where signatures
	// differ (e.g. DateDiff argument order, error-returning Int/Float).
	for k, v := range BuiltinFunctions() {
		merged[k] = v
	}
	for k, v := range e.env {
		merged[k] = v
	}

	// Try the cache first.
	key := programKey(expression, merged)
	prog, ok := e.cache[key]
	if !ok {
		var err error
		prog, err = exprlib.Compile(expression, exprlib.Env(merged),
			addFunc, exprlib.Patch(addValues{}), wholeNumberFunc, exprlib.Patch(convertNumberArgs{}))
		if err != nil {
			return nil, fmt.Errorf("expr compile %q: %w", expression, err)
		}
		if len(e.cache) >= maxCachedPrograms {
			clear(e.cache)
		}
		e.cache[key] = prog
	}

	result, err := exprlib.Run(prog, merged)
	if err != nil {
		return nil, fmt.Errorf("expr eval %q: %w", expression, err)
	}
	return checkValue(expression, result)
}

// checkValue rejects a function as the result of expression: "[Year]" without a
// column of that name is an unknown name, not the address of the function Year.
func checkValue(expression string, v any) (any, error) {
	if v != nil && reflect.TypeOf(v).Kind() == reflect.Func {
		return nil, fmt.Errorf("expr eval %q: the result is a function", expression)
	}
	return v, nil
}

// identRE matches every word of an expression that can be a variable name.
var identRE = regexp.MustCompile(`[\p{L}_$][\p{L}\p{N}_$]*`)

// programKey returns the cache key of expression: its text and the types of the
// variables it names. The compiler checks and converts operands by their static
// types, so a program is only valid for the types it was compiled with.
func programKey(expression string, env map[string]any) string {
	var sb strings.Builder
	sb.WriteString(expression)
	for _, name := range identRE.FindAllString(expression, -1) {
		sb.WriteByte(0)
		if v, ok := env[name]; !ok {
			sb.WriteByte('?')
		} else if v != nil {
			sb.WriteString(reflect.TypeOf(v).String())
		}
	}
	return sb.String()
}

// EvalText evaluates all [expressions] in text, replacing them with their
// string representations and returning the full evaluated string.
func (e *Evaluator) EvalText(text string) (string, error) {
	tokens := Parse(text)
	if len(tokens) == 0 {
		return text, nil
	}

	var sb strings.Builder
	for _, tok := range tokens {
		if !tok.IsExpr {
			sb.WriteString(tok.Value)
			continue
		}
		val, err := e.Eval(tok.Value)
		if err != nil {
			return "", err
		}
		sb.WriteString(fmt.Sprintf("%v", val))
	}
	return sb.String(), nil
}

// isSimpleIdent returns true when s looks like a plain Go/FastReport identifier
// (letters, digits, underscores, dots — no operators or spaces).
func isSimpleIdent(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !isIdentRune(r) {
			return false
		}
	}
	return true
}

func isIdentRune(r rune) bool {
	return (r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') ||
		r == '_' || r == '.'
}
