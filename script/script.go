// Package script provides a limited C# script evaluator for go-fastreport.
// It parses C# method bodies found in FRX <ScriptText> and executes them
// at report render time to apply BeforePrint event logic.
//
// Only the patterns needed to support cell-indicator scripts are handled;
// unrecognised statements are silently skipped.
package script

import (
	"image/color"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/andrewloable/go-fastreport/format"
	"github.com/andrewloable/go-fastreport/style"
)

// ContextObject allows getting and setting properties on a report object
// from within an executing script method.
type ContextObject interface {
	ScriptGetProperty(name string) interface{}
	ScriptSetProperty(name string, value interface{})
}

// Context is the runtime state during script execution.
type Context struct {
	// SenderName is the name of the "sender" object (e.g. "Cell4").
	SenderName string
	// SenderValue is the current value of the sender object (e.g. Cell4.Value).
	SenderValue interface{}
	// Objects is a map of named child objects that can be read/written by the script.
	Objects map[string]ContextObject
	// Vars holds local variables declared inside the script method.
	Vars map[string]interface{}
	// ClassState is a reference to the Script's shared class-level variable map.
	// Reads and writes to class fields (e.g. "total", "totals") go here so that
	// their values persist across method invocations (first pass → second pass).
	ClassState map[string]interface{}
	// IsFirstPass is true during the first pass of a double-pass report.
	// Mirrors C# Engine.FirstPass property.
	IsFirstPass bool
	// IsFinalPass is true during the second pass of a double-pass report.
	// Mirrors C# Engine.FinalPass property.
	IsFinalPass bool
	// GetVariableValue resolves a named report variable (system var or parameter).
	// Mirrors C# Report.GetVariableValue(name).
	GetVariableValue func(string) interface{}
	// GetTotalValue resolves the current accumulated value of a named total.
	// Mirrors C# Report.GetTotalValue(name).
	GetTotalValue func(string) interface{}
	// GetColumnValue retrieves the current value of a data column by dotted path
	// (e.g. "Products.ProductName"). Mirrors C# Report.GetColumnValue(name).
	GetColumnValue func(string) interface{}
	// ReturnValue holds the value returned by a script method that executes a
	// "return <expr>;" statement. Callers read this after invoking the method.
	ReturnValue interface{}

	loopRounds int // see maxLoopRounds
}

// CompiledMethod is an executable script method.
type CompiledMethod func(ctx *Context)

// Script holds the compiled methods and shared class-level state for a C# script.
// ClassState persists across all method invocations during a report run, allowing
// first-pass handlers to accumulate data that second-pass handlers can read.
type Script struct {
	// Methods maps event method names (e.g. "Cell4_BeforePrint") to closures.
	Methods map[string]CompiledMethod
	// ClassState is the shared mutable state for class-level fields (e.g. int total,
	// List<int> totals). Both methods in the same script share the same map.
	ClassState map[string]interface{}
}

// ParseScript parses a C# script text and returns a Script containing compiled
// methods and shared class-level state. Unrecognised statements are silently skipped.
func ParseScript(scriptText string) (*Script, error) {
	s := &Script{
		Methods:    make(map[string]CompiledMethod),
		ClassState: make(map[string]interface{}),
	}
	tokens := tokenize(scriptText)
	for i := 0; i < len(tokens); i++ {
		decl := trimModifiers(tokens[i])
		if i+1 >= len(tokens) || tokens[i+1] != "{" {
			addClassField(s.ClassState, decl)
			continue
		}
		// Non-void methods support "return <expr>;" and store their return value
		// in Context.ReturnValue after the method is invoked.
		m := methodRE.FindStringSubmatch(decl)
		if m == nil {
			continue // namespace, class or property: look inside it
		}
		methodName := m[1]
		// Derive senderName from method name: "Cell4_BeforePrint" → "Cell4".
		senderName := ""
		if underIdx := strings.Index(methodName, "_"); underIdx >= 0 {
			senderName = methodName[:underIdx]
		}
		end := blockEnd(tokens, i+1)
		s.Methods[methodName] = compileMethod(senderName, tokens[i+2:end], s.ClassState)
		i = end
	}
	return s, nil
}

// methodRE matches a method declaration without its modifiers: "<type> Name(…)".
var methodRE = regexp.MustCompile(`^[\w.]+(?:\s*<.*>)?[\[\]?,\s]*\s(\w+)\s*\(`)

// trimModifiers removes the leading modifiers of a class member declaration.
func trimModifiers(decl string) string {
	for {
		word, rest, _ := strings.Cut(decl, " ")
		switch word {
		case "public", "private", "protected", "internal", "static", "virtual",
			"override", "sealed", "new", "readonly", "const", "async":
			decl = rest
		default:
			return decl
		}
	}
}

// addClassField adds a class-level field declaration to state, initialised to
// its value or a zero value so that evalExpr can read and write it. Handles:
//
//	int fieldName = 5;                            → 5.0 (every numeric type)
//	string fieldName; bool fieldName = true;      → nil, true
//	Hashtable fieldName = new Hashtable();        → map[string]interface{}{}
//	List<T> fieldName = new List<T>();            → []interface{}{}
//	string[] fieldName = new string[] { "Jan" };  → []string{"Jan"}
func addClassField(state map[string]interface{}, decl string) {
	left, init, _ := strings.Cut(strings.TrimSuffix(decl, ";"), "=")
	left = strings.TrimSpace(left)
	space := strings.LastIndex(left, " ")
	if space < 0 {
		return
	}
	typ, name := strings.TrimSpace(left[:space]), left[space+1:]
	value := evalExpr(&Context{ClassState: state}, init)
	switch {
	case typ == "int" || typ == "long" || typ == "decimal" || typ == "double" || typ == "float":
		state[name] = toFloat64(value)
	case typ == "string":
		state[name] = value
	case typ == "bool":
		state[name] = asBool(value)
	case typ == "Hashtable":
		state[name] = map[string]interface{}{}
	case strings.HasPrefix(typ, "List<"):
		state[name] = []interface{}{}
	case typ == "string[]":
		var arr []string
		for i := 0; i < len(init); i++ {
			if end := literalEnd(init, i); end > i {
				if init[i] == '"' {
					arr = append(arr, init[i+1:end-1])
				}
				i = end - 1
			}
		}
		if len(arr) > 0 {
			state[name] = arr
		}
	}
}

// blockEnd returns the index of the "}" that closes the "{" at tokens[open],
// or len(tokens) if there is none.
func blockEnd(tokens []string, open int) int {
	depth := 0
	for i := open; i < len(tokens); i++ {
		switch tokens[i] {
		case "{":
			depth++
		case "}":
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return len(tokens)
}

// compileMethod turns the statement tokens of a method body into a
// CompiledMethod closure. classState is a reference to the shared
// Script.ClassState map; the closure captures it so class-level variables
// persist across method calls.
func compileMethod(senderName string, body []string, classState map[string]interface{}) CompiledMethod {
	stmts := parseStatements(body)

	return func(ctx *Context) {
		// Make sure senderName is set in context.
		if ctx.SenderName == "" {
			ctx.SenderName = senderName
		}
		// Wire the shared class state if the caller didn't already set it.
		// This ensures class-level variables are visible even when Context is
		// constructed by caller code that doesn't know about ClassState.
		if ctx.ClassState == nil {
			ctx.ClassState = classState
		}
		ctx.loopRounds = 0
		executeStatements(ctx, stmts)
	}
}

// ── Tokenizer ────────────────────────────────────────────────────────────────

// tokenize splits C# source into statement-level tokens, whatever its line
// layout: "{", "}", "else", "do", the head of a statement with a condition
// ("if (a > b)"), a declaration in front of a "{", and complete statements
// with their ";". Comments and preprocessor lines are removed, and white space
// outside string literals is reduced to one space.
func tokenize(src string) []string {
	var tokens []string
	var cur strings.Builder
	depth := 0         // nesting of (), [] and of {} inside an expression
	assigned := false  // cur has a top-level "=": a "{" starts an initialiser
	lineStart := true  // only white space since the last newline
	pendingSp := false // white space seen since the last character of cur
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
		}
		cur.Reset()
		depth, assigned, pendingSp = 0, false, false
	}
	add := func(text string) {
		if pendingSp && cur.Len() > 0 {
			cur.WriteByte(' ')
		}
		pendingSp = false
		cur.WriteString(text)
	}

	for i := 0; i < len(src); i++ {
		c := src[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			pendingSp = true
			lineStart = lineStart || c == '\n'
			continue
		}
		if strings.HasPrefix(src[i:], "//") || (c == '#' && lineStart) {
			n := strings.IndexByte(src[i:], '\n')
			if n < 0 {
				break
			}
			i += n - 1
			continue
		}
		if strings.HasPrefix(src[i:], "/*") {
			n := strings.Index(src[i+2:], "*/")
			if n < 0 {
				break
			}
			i += n + 3
			pendingSp = true
			continue
		}
		lineStart = false
		if word := cur.String(); (word == "else" || word == "do") && (pendingSp || !isWordByte(c)) {
			flush()
		}
		if end := literalEnd(src, i); end > i {
			add(src[i:end])
			i = end - 1
			continue
		}

		switch c {
		case '(', '[':
			depth++
		case ')', ']':
			depth = max(depth-1, 0)
			if depth == 0 && c == ')' && isConditionHead(cur.String()) {
				add(")")
				flush()
				continue
			}
		case '{':
			if depth == 0 && !assigned && !strings.HasSuffix(cur.String(), "=>") {
				flush()
				tokens = append(tokens, "{")
				continue
			}
			depth++
		case '}':
			if depth == 0 {
				flush()
				tokens = append(tokens, "}")
				continue
			}
			depth--
		case '=':
			assigned = assigned || depth == 0
		case ';':
			if depth == 0 {
				pendingSp = false
				add(";")
				flush()
				continue
			}
		}
		add(string(src[i : i+1]))
	}
	flush()
	return tokens
}

// isConditionHead reports whether text is a keyword and its condition, after
// which a statement follows: "if (a > b".
func isConditionHead(text string) bool {
	word, _, _ := strings.Cut(text, "(")
	switch strings.TrimSpace(word) {
	case "if", "for", "foreach", "while", "switch", "using", "lock", "catch":
		return true
	}
	return false
}

// isWordByte reports whether c can be part of an identifier.
func isWordByte(c byte) bool {
	return c == '_' || c >= 0x80 || (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

// literalEnd returns the index after the string or character literal that
// starts at s[i], or i if none starts there.
func literalEnd(s string, i int) int {
	j, verbatim := i, false
	for j < len(s) && j < i+2 && (s[j] == '@' || s[j] == '$') {
		verbatim = verbatim || s[j] == '@'
		j++
	}
	if j >= len(s) || (s[j] != '"' && (s[j] != '\'' || j > i)) {
		return i
	}
	quote := s[j]
	for j++; j < len(s); j++ {
		switch {
		case s[j] == quote && verbatim && j+1 < len(s) && s[j+1] == quote:
			j++
		case s[j] == quote:
			return j + 1
		case s[j] == '\\' && !verbatim:
			j++
		case s[j] == '\n' && !verbatim:
			return j // unterminated
		}
	}
	return len(s)
}

// maskLiterals returns expr with every string and character literal replaced
// by the same number of letters, so that a search for operators, brackets and
// separators does not find any inside a literal.
func maskLiterals(expr string) string {
	if !strings.ContainsAny(expr, `"'`) {
		return expr
	}
	b := []byte(expr)
	for i := 0; i < len(b); i++ {
		if end := literalEnd(expr, i); end > i {
			for ; i < end; i++ {
				b[i] = 'x'
			}
			i--
		}
	}
	return string(b)
}

// ── Statement representation ─────────────────────────────────────────────────

type stmtKind int

const (
	stmtAssign     stmtKind = iota // ObjName.Prop = expr  or  varName = expr
	stmtVarDecl                    // type varName = expr
	stmtIf                         // if (cond) stmt|{ stmts } [else stmt|{ stmts }]
	stmtMethodCall                 // obj.Method(args)  — void call, no assignment
	stmtReturn                     // return <expr>
	stmtLoop                       // for, while, do and foreach
	stmtBreak
	stmtContinue
)

type statement struct {
	kind stmtKind

	// For stmtAssign / stmtVarDecl.
	targetObj  string // "" for local var assignment
	targetProp string // property name or var name
	valueExpr  string // raw expression text

	// For stmtIf.
	condExpr string
	thenBody []statement
	elseBody []statement

	// For stmtLoop, which also uses condExpr ("" is true) and thenBody.
	init, step []statement
	bodyFirst  bool   // do … while
	itemVar    string // foreach: the variable; condExpr is the list

	// For stmtMethodCall.
	method string   // method name (e.g. "Add")
	args   []string // raw argument expressions
}

// ── Statement parser ─────────────────────────────────────────────────────────

// parseStatements parses all of the given tokens into statement values.
func parseStatements(tokens []string) []statement {
	var stmts []statement
	for i := 0; i < len(tokens); {
		parsed, next := parseStatement(tokens, i)
		stmts = append(stmts, parsed...)
		i = next
	}
	return stmts
}

// parseStatement parses the statement or block that starts at tokens[i] and
// returns the index of the token after it. A block gives all its statements; a
// statement that is not supported gives none.
func parseStatement(tokens []string, i int) ([]statement, int) {
	if i >= len(tokens) {
		return nil, i
	}
	tok := tokens[i]
	switch {
	case tok == "{":
		end := blockEnd(tokens, i)
		return parseStatements(tokens[i+1 : end]), end + 1

	case tok == "return;":
		return []statement{{kind: stmtReturn}}, i + 1

	case strings.HasPrefix(tok, "return ") || strings.HasPrefix(tok, "return("):
		expr := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(tok, "return"), ";"))
		return []statement{{kind: stmtReturn, valueExpr: expr}}, i + 1

	case tok == "break;":
		return []statement{{kind: stmtBreak}}, i + 1

	case tok == "continue;":
		return []statement{{kind: stmtContinue}}, i + 1

	case tok == "do":
		stmt := statement{kind: stmtLoop, bodyFirst: true}
		stmt.thenBody, i = parseStatement(tokens, i+1)
		if i < len(tokens) && isConditionHead(tokens[i]) {
			_, stmt.condExpr = splitHead(tokens[i])
			i++
		}
		return []statement{stmt}, i

	case !strings.HasSuffix(tok, ";"):
		if !strings.HasSuffix(tok, ")") || !isConditionHead(tok) {
			return nil, i + 1
		}
		word, cond := splitHead(tok)
		stmt := statement{kind: stmtLoop, condExpr: cond}
		switch word {
		case "if":
			stmt.kind = stmtIf
		case "while":
		case "for":
			parts := splitTopLevel(cond, ';')
			if len(parts) != 3 {
				return nil, i + 1
			}
			stmt.init, stmt.condExpr, stmt.step = parseList(parts[0]), parts[1], parseList(parts[2])
		case "foreach":
			m := foreachRE.FindStringSubmatch(cond)
			if m == nil {
				return nil, i + 1
			}
			stmt.itemVar, stmt.condExpr = m[1], m[2]
		case "switch", "catch":
			// Not supported: skip the block, its statements must not all run.
			_, i = parseStatement(tokens, i+1)
			return nil, i
		default:
			return nil, i + 1
		}
		stmt.thenBody, i = parseStatement(tokens, i+1)
		if stmt.kind == stmtIf && i < len(tokens) && tokens[i] == "else" {
			stmt.elseBody, i = parseStatement(tokens, i+1)
		}
		return []statement{stmt}, i
	}
	for _, parse := range []func(string) (statement, bool){tryParseVarDecl, tryParseAssign, tryParseMethodCall} {
		if st, ok := parse(tok); ok {
			return []statement{st}, i + 1
		}
	}
	return nil, i + 1
}

// foreachRE matches the head of a foreach: "<type> <name> in <list>".
var foreachRE = regexp.MustCompile(`^\S.*\s(\w+) in (.+)$`)

// splitHead splits "while (a > b)" into the keyword and the condition.
func splitHead(head string) (word, cond string) {
	word, cond, _ = strings.Cut(strings.TrimSuffix(head, ")"), "(")
	return strings.TrimSpace(word), strings.TrimSpace(cond)
}

// parseList parses the statements of a for head, separated by commas.
func parseList(list string) []statement {
	var stmts []statement
	for _, part := range splitArgs(list) {
		parsed, _ := parseStatement([]string{part + ";"}, 0)
		stmts = append(stmts, parsed...)
	}
	return stmts
}

// tryParseVarDecl tries to parse "type varName = expr;".
// Recognised type keywords: see types.
func tryParseVarDecl(line string) (statement, bool) {
	line = strings.TrimPrefix(strings.TrimRight(line, ";"), "const ")
	types := []string{"var ", "decimal ", "double ", "int ", "long ", "float ", "string ", "Color ", "bool ", "object "}
	for _, typ := range types {
		if strings.HasPrefix(line, typ) {
			rest := strings.TrimPrefix(line, typ)
			eqIdx := strings.Index(rest, "=")
			if eqIdx < 0 {
				continue
			}
			varName := strings.TrimSpace(rest[:eqIdx])
			expr := strings.TrimSpace(rest[eqIdx+1:])
			return statement{
				kind:       stmtVarDecl,
				targetProp: varName,
				valueExpr:  expr,
			}, true
		}
	}
	return statement{}, false
}

// tryParseAssign tries to parse "ObjName.Prop = expr;" or "varName = expr;",
// also with += -= *= /=, and "x++;" and "x--;".
func tryParseAssign(line string) (statement, bool) {
	line = strings.TrimSpace(strings.TrimRight(line, ";"))
	for _, op := range []string{"++", "--"} {
		target, isSuffix := strings.CutSuffix(line, op)
		if !isSuffix {
			target = strings.TrimPrefix(line, op)
		}
		if target != line {
			line = target + op[:1] + "= 1"
			break
		}
	}
	masked := maskLiterals(line)
	// Find the first '=' not preceded by '<', '>', '!', '='.
	eqIdx := -1
	for i := 0; i < len(line); i++ {
		if masked[i] == '=' {
			if i > 0 {
				prev := masked[i-1]
				if prev == '<' || prev == '>' || prev == '!' || prev == '=' {
					continue
				}
			}
			// Skip '==' (look-ahead).
			if i+1 < len(line) && masked[i+1] == '=' {
				i++
				continue
			}
			eqIdx = i
			break
		}
	}
	if eqIdx < 0 {
		return statement{}, false
	}
	lhs := strings.TrimSpace(line[:eqIdx])
	rhs := strings.TrimSpace(line[eqIdx+1:])
	// "target op= value" is "target = target op (value)".
	if n := len(lhs) - 1; n > 0 && strings.IndexByte("+-*/", lhs[n]) >= 0 && rhs != "" {
		op := lhs[n:]
		lhs = strings.TrimSpace(lhs[:n])
		rhs = lhs + " " + op + " (" + rhs + ")"
	}
	if lhs == "" || rhs == "" {
		return statement{}, false
	}

	// Check if lhs is "ObjName.Prop".
	dotIdx := strings.Index(lhs, ".")
	if dotIdx > 0 {
		obj := lhs[:dotIdx]
		prop := lhs[dotIdx+1:]
		return statement{
			kind:       stmtAssign,
			targetObj:  obj,
			targetProp: prop,
			valueExpr:  rhs,
		}, true
	}

	// Plain variable assignment.
	return statement{
		kind:       stmtAssign,
		targetObj:  "",
		targetProp: lhs,
		valueExpr:  rhs,
	}, true
}

// tryParseMethodCall tries to parse a void method-call statement: "obj.Method(args);".
// Used for patterns like "totals.Add(totalValue)".
func tryParseMethodCall(line string) (statement, bool) {
	line = strings.TrimRight(line, ";")
	// Must not contain '=' (would be caught by tryParseAssign).
	if strings.Contains(line, "=") {
		return statement{}, false
	}
	dotIdx := strings.Index(line, ".")
	if dotIdx <= 0 {
		return statement{}, false
	}
	obj := line[:dotIdx]
	rest := line[dotIdx+1:]
	parenIdx := strings.Index(rest, "(")
	if parenIdx <= 0 || !strings.HasSuffix(rest, ")") {
		return statement{}, false
	}
	method := rest[:parenIdx]
	argsStr := strings.TrimSpace(rest[parenIdx+1 : len(rest)-1])
	var args []string
	if argsStr != "" {
		args = []string{argsStr}
	}
	return statement{
		kind:      stmtMethodCall,
		targetObj: obj,
		method:    method,
		args:      args,
	}, true
}

// ── Executor ─────────────────────────────────────────────────────────────────

// flow tells what a statement does to the statements around it.
type flow int

const (
	flowNext flow = iota
	flowBreak
	flowContinue
	flowReturn
)

// maxLoopRounds limits the rounds of all loops in one method call, so that an
// endless loop cannot hang the report. The method ends there.
const maxLoopRounds = 100_000

// executeStatements runs stmts in order until one of them is a "return", "break"
// or "continue", also inside a nested block, and reports which.
func executeStatements(ctx *Context, stmts []statement) flow {
	for _, stmt := range stmts {
		if fl := executeStatement(ctx, stmt); fl != flowNext {
			return fl
		}
	}
	return flowNext
}

// executeLoop runs a for, while, do or foreach loop.
func executeLoop(ctx *Context, stmt statement) flow {
	var items []interface{}
	if stmt.itemVar != "" {
		switch list := evalExpr(ctx, stmt.condExpr).(type) {
		case []interface{}:
			items = list
		case []string:
			for _, s := range list {
				items = append(items, s)
			}
		}
	}
	executeStatements(ctx, stmt.init)
	for round := 0; ; round++ {
		if stmt.itemVar != "" {
			if round >= len(items) {
				return flowNext
			}
			ctx.Vars[stmt.itemVar] = items[round]
		} else if (round > 0 || !stmt.bodyFirst) && stmt.condExpr != "" && !asBool(evalExpr(ctx, stmt.condExpr)) {
			return flowNext
		}
		if ctx.loopRounds++; ctx.loopRounds > maxLoopRounds {
			return flowReturn
		}
		switch executeStatements(ctx, stmt.thenBody) {
		case flowBreak:
			return flowNext
		case flowReturn:
			return flowReturn
		}
		executeStatements(ctx, stmt.step)
	}
}

// executeStatement runs a single statement.
func executeStatement(ctx *Context, stmt statement) flow {
	switch stmt.kind {
	case stmtLoop:
		return executeLoop(ctx, stmt)

	case stmtBreak:
		return flowBreak

	case stmtContinue:
		return flowContinue

	case stmtVarDecl:
		val := evalExpr(ctx, stmt.valueExpr)
		ctx.Vars[stmt.targetProp] = val

	case stmtAssign:
		val := evalExpr(ctx, stmt.valueExpr)
		if stmt.targetObj == "" {
			// Write to class state if this name is a class-level field; otherwise local var.
			// A local variable hides a field of the same name.
			_, isLocal := ctx.Vars[stmt.targetProp]
			if _, isClass := ctx.ClassState[stmt.targetProp]; isClass && !isLocal {
				ctx.ClassState[stmt.targetProp] = val
				break
			}
			ctx.Vars[stmt.targetProp] = val
		} else {
			// Object property assignment.
			if obj, ok := ctx.Objects[stmt.targetObj]; ok {
				obj.ScriptSetProperty(stmt.targetProp, val)
			}
		}

	case stmtIf:
		if asBool(evalExpr(ctx, stmt.condExpr)) {
			return executeStatements(ctx, stmt.thenBody)
		}
		return executeStatements(ctx, stmt.elseBody)

	case stmtMethodCall:
		// "Add" on List (1 arg) or Hashtable (2 args).
		if stmt.method == "Add" && len(stmt.args) == 1 {
			parts := splitArgs(stmt.args[0])
			if len(parts) == 2 {
				// Hashtable.Add(key, value) — store in map[string]interface{}.
				keyVal := evalExpr(ctx, parts[0])
				valVal := evalExpr(ctx, parts[1])
				keyStr := ""
				if s, ok := keyVal.(string); ok {
					keyStr = s
				}
				tryAddToMap := func(m interface{}) bool {
					if hm, ok := m.(map[string]interface{}); ok {
						hm[keyStr] = valVal
						return true
					}
					return false
				}
				if ctx.ClassState != nil {
					if val, ok := ctx.ClassState[stmt.targetObj]; ok {
						tryAddToMap(val)
						break
					}
				}
				tryAddToMap(ctx.Vars[stmt.targetObj])
			} else {
				// List<T>.Add(value)
				argVal := evalExpr(ctx, stmt.args[0])
				if ctx.ClassState != nil {
					if val, ok := ctx.ClassState[stmt.targetObj]; ok {
						if slice, ok := val.([]interface{}); ok {
							ctx.ClassState[stmt.targetObj] = append(slice, argVal)
						}
						break
					}
				}
				if val, ok := ctx.Vars[stmt.targetObj]; ok {
					if slice, ok := val.([]interface{}); ok {
						ctx.Vars[stmt.targetObj] = append(slice, argVal)
					}
				}
			}
		}

	case stmtReturn:
		ctx.ReturnValue = evalExpr(ctx, stmt.valueExpr)
		return flowReturn
	}
	return flowNext
}

// splitArgs splits a comma-separated argument list string, respecting nested
// parentheses and brackets. Returns a slice of trimmed argument strings.
func splitArgs(args string) []string {
	parts := splitTopLevel(args, ',')
	if last := len(parts) - 1; parts[last] == "" {
		parts = parts[:last]
	}
	return parts
}

// splitTopLevel splits text at every sep outside parentheses, brackets and
// literals, and trims the parts.
func splitTopLevel(text string, sep byte) []string {
	var parts []string
	depth, start := 0, 0
	masked := maskLiterals(text)
	for i := 0; i < len(masked); i++ {
		switch masked[i] {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case sep:
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(text[start:i]))
				start = i + 1
			}
		}
	}
	return append(parts, strings.TrimSpace(text[start:]))
}

// ── Expression evaluator ─────────────────────────────────────────────────────

// stripOuterParens removes a single layer of wrapping parentheses if the entire
// expression is enclosed by a matched pair: "(inner)" → "inner".
// "(a)(b)" or "(a>b) + c" are left unchanged.
func stripOuterParens(expr string) string {
	if len(expr) < 2 || expr[0] != '(' {
		return expr
	}
	depth := 0
	for i, ch := range []byte(maskLiterals(expr)) {
		if ch == '(' {
			depth++
		} else if ch == ')' {
			depth--
			if depth == 0 {
				if i == len(expr)-1 {
					return expr[1:i]
				}
				return expr // closing paren before end — not a full wrap
			}
		}
	}
	return expr
}

// evalReportMethodCall handles Report.GetVariableValue(...), Report.GetTotalValue(...),
// and Report.GetColumnValue(...) when the entire expression is exactly one of these calls.
// Returns (value, true) if matched; (nil, false) otherwise.
// Uses balanced-paren matching so that "Report.GetColumnValue(...)).Substring(...)"
// is NOT matched here (instead handled by the method-call-on-expression path).
func evalReportMethodCall(ctx *Context, expr string) (interface{}, bool) {
	type reportCall struct {
		prefix  string
		handler func(string) interface{}
	}
	calls := []reportCall{
		{"Report.GetVariableValue(", func(name string) interface{} {
			if ctx.GetVariableValue != nil {
				return ctx.GetVariableValue(name)
			}
			return nil
		}},
		{"Report.GetTotalValue(", func(name string) interface{} {
			if ctx.GetTotalValue != nil {
				return ctx.GetTotalValue(name)
			}
			return nil
		}},
		{"Report.GetColumnValue(", func(name string) interface{} {
			if ctx.GetColumnValue != nil {
				return ctx.GetColumnValue(name)
			}
			return nil
		}},
	}
	for _, call := range calls {
		if !strings.HasPrefix(expr, call.prefix) {
			continue
		}
		// Find the matching ')' for the opening '(' in the prefix.
		openIdx := len(call.prefix) - 1 // index of '(' at end of prefix
		depth := 0
		closeIdx := -1
		for i := openIdx; i < len(expr); i++ {
			switch expr[i] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					closeIdx = i
				}
			}
			if closeIdx >= 0 {
				break
			}
		}
		// Only match if the closing ')' is at the very end of the expression.
		if closeIdx != len(expr)-1 {
			continue
		}
		argExpr := strings.TrimSpace(expr[openIdx+1 : closeIdx])
		argVal := evalExpr(ctx, argExpr)
		if name, ok := argVal.(string); ok {
			return call.handler(name), true
		}
		return nil, true
	}
	return nil, false
}

// evalExpr evaluates a C# expression string within ctx.
func evalExpr(ctx *Context, expr string) interface{} {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil
	}

	// Strip wrapping parentheses so "((Int32)inner)" → "(Int32)inner".
	if stripped := stripOuterParens(expr); stripped != expr {
		return evalExpr(ctx, stripped)
	}

	// Ternary: expr ? thenExpr : elseExpr
	if val, ok := evalTernary(ctx, expr); ok {
		return val
	}

	// Logical: expr && expr  or  expr || expr  (must precede comparison)
	if val, ok := evalLogical(ctx, expr); ok {
		return val
	}

	// Comparison: expr >= num, expr > num, etc.
	if val, ok := evalComparison(ctx, expr); ok {
		return val
	}

	// Arithmetic: expr + expr, expr - expr, expr * expr, expr / expr
	if val, ok := evalArithmetic(ctx, expr); ok {
		return val
	}

	// Unary operators: !expr, -expr. Numbers such as -5 take this way as well.
	switch expr[0] {
	case '!':
		return !asBool(evalExpr(ctx, expr[1:]))
	case '-':
		return 0 - toFloat64(evalExpr(ctx, expr[1:])) // not -0
	}

	// Array indexing: identifier[indexExpr]
	if val, ok := evalArrayIndex(ctx, expr); ok {
		return val
	}

	// new SolidFill(colorExpr)
	if strings.HasPrefix(expr, "new SolidFill(") && strings.HasSuffix(expr, ")") {
		inner := expr[len("new SolidFill(") : len(expr)-1]
		colorVal := evalExpr(ctx, inner)
		if c, ok := colorVal.(color.RGBA); ok {
			return style.NewSolidFill(c)
		}
		return nil
	}

	// Report method calls: Report.GetVariableValue("name"), GetTotalValue, GetColumnValue.
	// Use balanced-paren matching to avoid triggering when these calls appear inside
	// a larger expression (e.g., wrapped in a cast and followed by .Substring).
	if v, ok := evalReportMethodCall(ctx, expr); ok {
		return v
	}

	// Method calls on arbitrary expressions: <expr>.Method(args)
	// Handles patterns like str.Substring(0,1), map.Contains(key).
	// Must come before the cast check so that "((T)expr).Method()" is handled here
	// (the cast check would otherwise fire on the leading '(' and build a broken inner
	// expression containing the un-stripped outer-paren's closing ')').
	// Scan right-to-left for the last top-level dot before a method call.
	{
		depth := 0
		lastDot := -1
		masked := maskLiterals(expr)
		for i := len(expr) - 1; i >= 0; i-- {
			c := masked[i]
			if c == ')' || c == ']' {
				depth++
			} else if c == '(' || c == '[' {
				depth--
			} else if c == '.' && depth == 0 {
				lastDot = i
				break
			}
		}
		if lastDot > 0 {
			objExpr := expr[:lastDot]
			methodCall := expr[lastDot+1:]
			if parenIdx := strings.Index(methodCall, "("); parenIdx > 0 && strings.HasSuffix(methodCall, ")") {
				methodName := methodCall[:parenIdx]
				argsStr := methodCall[parenIdx+1 : len(methodCall)-1]
				switch methodName {
				case "Substring":
					parts := splitArgs(argsStr)
					objVal := evalExpr(ctx, objExpr)
					if s, ok := objVal.(string); ok {
						start := int(toFloat64(evalExpr(ctx, parts[0])))
						if len(parts) == 2 {
							length := int(toFloat64(evalExpr(ctx, parts[1])))
							if start >= 0 && start+length <= len(s) {
								return s[start : start+length]
							}
						} else if len(parts) == 1 {
							if start >= 0 && start <= len(s) {
								return s[start:]
							}
						}
					}
					return ""
				case "Contains", "ContainsKey":
					keyVal := evalExpr(ctx, argsStr)
					objVal := evalExpr(ctx, objExpr)
					if m, ok := objVal.(map[string]interface{}); ok {
						if ks, ok := keyVal.(string); ok {
							_, exists := m[ks]
							return exists
						}
					}
					return false
				}
			}
		}
	}

	// Cast: (decimal)expr, (double)expr, (int)expr, (Int32)expr, etc.
	// Type name is normalised to lowercase for case-insensitive matching.
	// Note: this must come after the method-call check so that "((T)expr).Method()"
	// is handled by the method-call path (which correctly strips outer parens first).
	if strings.HasPrefix(expr, "(") {
		closeIdx := strings.Index(expr, ")")
		if closeIdx > 1 {
			typeName := strings.ToLower(expr[1:closeIdx])
			inner := strings.TrimSpace(expr[closeIdx+1:])
			switch typeName {
			case "decimal", "double", "float", "float32", "float64", "single":
				inner_val := evalExpr(ctx, inner)
				return toFloat64(inner_val)
			case "int", "int32", "int64", "uint", "uint32", "uint64", "long", "short":
				inner_val := evalExpr(ctx, inner)
				return float64(int64(toFloat64(inner_val)))
			case "string":
				inner_val := evalExpr(ctx, inner)
				if inner_val == nil {
					return ""
				}
				if s, ok := inner_val.(string); ok {
					return s
				}
				return strings.TrimSpace(inner)
			default:
				// Unknown cast — evaluate inner expression.
				return evalExpr(ctx, inner)
			}
		}
	}

	// Convert.ToDouble, Convert.ToDecimal, etc.
	if strings.HasPrefix(expr, "Convert.To") {
		paren := strings.Index(expr, "(")
		if paren >= 0 && strings.HasSuffix(expr, ")") {
			inner := expr[paren+1 : len(expr)-1]
			inner_val := evalExpr(ctx, inner)
			return toFloat64(inner_val)
		}
	}

	// Color constants.
	switch expr {
	case "Color.Red":
		return color.RGBA{R: 255, G: 0, B: 0, A: 255}
	case "Color.Yellow":
		return color.RGBA{R: 255, G: 255, B: 0, A: 255}
	case "Color.Green":
		return color.RGBA{R: 0, G: 128, B: 0, A: 255}
	case "Color.GreenYellow":
		return color.RGBA{R: 173, G: 255, B: 47, A: 255}
	case "Color.Blue":
		return color.RGBA{R: 0, G: 0, B: 255, A: 255}
	case "Color.White":
		return color.RGBA{R: 255, G: 255, B: 255, A: 255}
	case "Color.Black":
		return color.RGBA{R: 0, G: 0, B: 0, A: 255}
	case "Color.Orange":
		return color.RGBA{R: 255, G: 165, B: 0, A: 255}
	case "Color.Pink":
		return color.RGBA{R: 255, G: 192, B: 203, A: 255}
	}

	// Boolean literals.
	if expr == "true" {
		return true
	}
	if expr == "false" {
		return false
	}

	// Null literal.
	if expr == "null" {
		return nil
	}

	// Numeric literal, possibly with a type suffix: 5, 1.5m, 2f, 3L.
	if c := expr[0]; c == '.' || (c >= '0' && c <= '9') {
		if val, err := strconv.ParseFloat(strings.TrimRight(expr, "mMfFdDlLuU"), 64); err == nil {
			return val
		}
	}

	// String literal.
	if strings.HasPrefix(expr, "\"") && strings.HasSuffix(expr, "\"") {
		return expr[1 : len(expr)-1]
	}

	// ObjName.Prop access — e.g. "Cell4.Value", "Shape1.Visible", "Engine.FinalPass"
	if dotIdx := strings.Index(expr, "."); dotIdx > 0 {
		obj := expr[:dotIdx]
		prop := expr[dotIdx+1:]

		// Engine properties — Engine.FinalPass, Engine.FirstPass.
		if obj == "Engine" {
			switch prop {
			case "FinalPass":
				return ctx.IsFinalPass
			case "FirstPass":
				return ctx.IsFirstPass
			}
		}

		// SenderName.Value → ctx.SenderValue
		if obj == ctx.SenderName && prop == "Value" {
			return ctx.SenderValue
		}

		// Other object property reads from Objects map.
		if ctxObj, ok := ctx.Objects[obj]; ok {
			return ctxObj.ScriptGetProperty(prop)
		}

		// .Count property on a slice variable (class state or local var).
		if prop == "Count" {
			var sliceVal interface{}
			if ctx.ClassState != nil {
				sliceVal = ctx.ClassState[obj]
			}
			if sliceVal == nil {
				sliceVal = ctx.Vars[obj]
			}
			switch v := sliceVal.(type) {
			case []interface{}:
				return float64(len(v))
			case []string:
				return float64(len(v))
			}
		}
	}

	// Local variables hide class-level variables (e.g. "total", "totals").
	if val, ok := ctx.Vars[expr]; ok {
		return val
	}
	return ctx.ClassState[expr]
}

// evalTernary tries to evaluate "cond ? thenExpr : elseExpr".
func evalTernary(ctx *Context, expr string) (interface{}, bool) {
	// Find the first top-level '?' and the ':' that belongs to it.
	depth, nested, question := 0, 0, -1
	masked := maskLiterals(expr)
	for i := 0; i < len(masked); i++ {
		switch c := masked[i]; {
		case c == '(' || c == '[':
			depth++
		case c == ')' || c == ']':
			depth--
		case depth != 0:
		case c == '?' && question < 0:
			question = i
		case c == '?':
			nested++
		case c == ':' && question >= 0 && nested > 0:
			nested--
		case c == ':' && question >= 0:
			if asBool(evalExpr(ctx, expr[:question])) {
				return evalExpr(ctx, expr[question+1:i]), true
			}
			return evalExpr(ctx, expr[i+1:]), true
		}
	}
	return nil, false
}

// evalLogical evaluates top-level || and &&; && binds tighter.
func evalLogical(ctx *Context, expr string) (interface{}, bool) {
	if lhs, _, rhs, ok := splitBinary(expr, "||"); ok {
		return asBool(evalExpr(ctx, lhs)) || asBool(evalExpr(ctx, rhs)), true
	}
	if lhs, _, rhs, ok := splitBinary(expr, "&&"); ok {
		return asBool(evalExpr(ctx, lhs)) && asBool(evalExpr(ctx, rhs)), true
	}
	return nil, false
}

// splitBinary splits expr at the last top-level operator of ops, which must have
// the same precedence, so that chains are evaluated from left to right. An
// operator must stand before every other operator that it starts with.
func splitBinary(expr string, ops ...string) (lhs, op, rhs string, ok bool) {
	masked := maskLiterals(expr)
	depth := 0
	for i := len(masked) - 1; i > 0; i-- {
		switch masked[i] {
		case ')', ']':
			depth++
		case '(', '[':
			depth--
		}
		if depth != 0 {
			continue
		}
		for _, op := range ops {
			if !strings.HasPrefix(masked[i:], op) {
				continue
			}
			lhs, rhs := strings.TrimSpace(expr[:i]), strings.TrimSpace(expr[i+len(op):])
			if lhs == "" || rhs == "" || (op == "+" || op == "-") && isSign(strings.TrimSpace(masked[:i])) {
				break
			}
			return lhs, op, rhs, true
		}
	}
	return "", "", "", false
}

// signRE matches the text in front of a "+" or "-" that is a sign: another
// operator, a cast, or the mantissa of a number like 1e-5.
var signRE = regexp.MustCompile(`(?i)[-+*/%=<>!&|?:(,\[]$|(?:^|[^\w.)\]])(?:[\d.]+e|\((?:decimal|double|float|single|u?int|u?int32|u?int64|long|short)\))$`)

// isSign reports whether a "+" or "-" after before is a sign.
func isSign(before string) bool { return signRE.MatchString(before) }

// evalComparison tries to evaluate binary comparisons.
// Returns (result, true) if a recognised operator is found.
func evalComparison(ctx *Context, expr string) (interface{}, bool) {
	if lhs, op, rhs, ok := splitBinary(expr, "==", "!="); ok {
		return isEqual(evalExpr(ctx, lhs), evalExpr(ctx, rhs)) == (op == "=="), true
	}
	lhs, op, rhs, ok := splitBinary(expr, ">=", "<=", ">", "<")
	if !ok {
		return nil, false
	}
	lf := toFloat64(evalExpr(ctx, lhs))
	rf := toFloat64(evalExpr(ctx, rhs))
	switch op {
	case ">=":
		return lf >= rf, true
	case "<=":
		return lf <= rf, true
	case ">":
		return lf > rf, true
	}
	return lf < rf, true
}

// isEqual is the C# "==": strings are compared as text, null equals only null,
// everything else is compared as a number.
func isEqual(a, b interface{}) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if as, ok := a.(string); ok {
		if bs, ok := b.(string); ok {
			return as == bs
		}
	}
	return toFloat64(a) == toFloat64(b)
}

// ── Helpers ──────────────────────────────────────────────────────────────────

// asBool converts an interface{} to bool.
func asBool(v interface{}) bool {
	if v == nil {
		return false
	}
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t != 0
	case int:
		return t != 0
	case int64:
		return t != 0
	case string:
		return t != ""
	}
	return false
}

// toFloat64 converts an interface{} to float64.
func toFloat64(v interface{}) float64 {
	if v == nil {
		return 0
	}
	switch t := v.(type) {
	case float64:
		return t
	case float32:
		return float64(t)
	case int:
		return float64(t)
	case int32:
		return float64(t)
	case int64:
		return float64(t)
	case bool:
		if t {
			return 1
		}
		return 0
	case string:
		f, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return 0
		}
		return f
	}
	return 0
}

// evalArithmetic evaluates top-level binary arithmetic. * / % bind tighter
// than + and -.
func evalArithmetic(ctx *Context, expr string) (interface{}, bool) {
	lhs, op, rhs, ok := splitBinary(expr, "+", "-")
	if !ok {
		if lhs, op, rhs, ok = splitBinary(expr, "*", "/", "%"); !ok {
			return nil, false
		}
	}
	lval, rval := evalExpr(ctx, lhs), evalExpr(ctx, rhs)
	lf, rf := toFloat64(lval), toFloat64(rval)
	switch op {
	case "+":
		_, lIsString := lval.(string)
		_, rIsString := rval.(string)
		if lIsString || rIsString {
			return format.ToText(lval) + format.ToText(rval), true
		}
		return lf + rf, true
	case "-":
		return lf - rf, true
	case "*":
		return lf * rf, true
	}
	switch {
	case rf == 0:
		return 0.0, true
	case op == "%":
		return math.Mod(lf, rf), true
	}
	return lf / rf, true
}

// evalArrayIndex evaluates array indexing expressions of the form name[indexExpr].
// Supports []string and []interface{} array values stored in ctx.Vars.
func evalArrayIndex(ctx *Context, expr string) (interface{}, bool) {
	if !strings.HasSuffix(expr, "]") {
		return nil, false
	}
	// Find the matching '[' from the right.
	depth := 0
	bracketIdx := -1
	for i := len(expr) - 1; i >= 0; i-- {
		switch expr[i] {
		case ']':
			depth++
		case '[':
			depth--
			if depth == 0 {
				bracketIdx = i
			}
		}
		if bracketIdx >= 0 {
			break
		}
	}
	if bracketIdx <= 0 {
		return nil, false
	}
	arrExpr := expr[:bracketIdx]
	idxExpr := expr[bracketIdx+1 : len(expr)-1]

	arrVal := evalExpr(ctx, arrExpr)
	idxVal := evalExpr(ctx, idxExpr)

	switch arr := arrVal.(type) {
	case []string:
		idx := int(toFloat64(idxVal))
		if idx >= 0 && idx < len(arr) {
			return arr[idx], true
		}
		return "", true
	case []interface{}:
		idx := int(toFloat64(idxVal))
		if idx >= 0 && idx < len(arr) {
			return arr[idx], true
		}
		return nil, true
	case map[string]interface{}:
		// Hashtable / Dictionary indexing: groupList[groupName]
		if ks, ok := idxVal.(string); ok {
			return arr[ks], true
		}
		return nil, true
	}
	return nil, false
}
