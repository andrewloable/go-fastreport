package engine

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/expr"
)

// applyBandFilter evaluates the Filter of db for every row and, until the
// returned function is called, replaces the band's data source with a view of
// the matching rows. Mirrors C# DataSourceBase.InitShared, which filters the
// rows before the band or its groups see them (DataSourceBase.cs:585-600).
func (e *ReportEngine) applyBandFilter(db *band.DataBand) (restore func(), err error) {
	orig := db.DataSourceRef()
	if orig == nil || strings.TrimSpace(db.Filter()) == "" {
		return func() {}, nil
	}
	full, ok := orig.(data.DataSource)
	if !ok {
		full = &bandDataSource{DataSource: orig}
	}
	view, err := data.NewFilteredDataSourceFunc(full, func() (bool, error) { return e.evalBandFilter(db) })
	if err != nil {
		return func() {}, fmt.Errorf("filter of band %q: %w", db.Name(), err)
	}
	db.SetDataSource(view)
	return func() { db.SetDataSource(orig) }, nil
}

// bandDataSource completes a minimal band.DataSource to a data.DataSource.
type bandDataSource struct {
	band.DataSource
	row int
}

func (d *bandDataSource) Name() string      { return "" }
func (d *bandDataSource) Alias() string     { return "" }
func (d *bandDataSource) Init() error       { return nil }
func (d *bandDataSource) Close() error      { return nil }
func (d *bandDataSource) CurrentRowNo() int { return d.row }
func (d *bandDataSource) First() error      { d.row = 0; return d.DataSource.First() }
func (d *bandDataSource) Next() error       { d.row++; return d.DataSource.Next() }

// evalBandFilter evaluates the filter expression of db on the current row of
// its data source. It returns true when the row passes, when no filter is set,
// or when the result is not a bool (C#: only `match is bool && !match` drops a
// row). An expression that cannot be evaluated is an error, as in C#.
//
// The expression is evaluated with Report.Calc, so it may use parameters,
// totals, system variables and related columns as well as the band's columns.
func (e *ReportEngine) evalBandFilter(db *band.DataBand) (bool, error) {
	filterExpr := strings.TrimSpace(db.Filter())
	if filterExpr == "" {
		return true, nil
	}
	ds := db.DataSourceRef()

	var val any
	var err error
	switch {
	case e.report == nil && ds == nil:
		return true, nil
	case e.report == nil:
		val, err = evalColumnFilter(filterExpr, ds)
	default:
		val, err = e.calcFilter(filterExpr, ds)
	}
	if err != nil {
		return false, err
	}
	b, ok := val.(bool)
	return b || !ok, nil
}

// calcFilter evaluates filterExpr with Report.Calc on the current row of ds.
func (e *ReportEngine) calcFilter(filterExpr string, ds band.DataSource) (any, error) {
	if ds == nil {
		return e.report.Calc(filterExpr)
	}

	prefix, colTypes := ".", map[string]string(nil)
	if full, ok := ds.(data.DataSource); ok {
		saved := e.report.CalcContext()
		e.report.SetCalcContext(full)
		defer e.report.SetCalcContext(saved)
		prefix = full.Alias() + "."
		if cds, ok := ds.(interface{ Columns() []data.Column }); ok && len(cds.Columns()) > 0 {
			colTypes = make(map[string]string)
			for _, c := range cds.Columns() {
				colTypes[c.Name] = c.DataType
			}
		}
	}

	texts := make(map[string]string) // text columns; Calc turns "12" into 12
	hasNull := false
	for _, name := range extractBracketedNames(filterExpr) {
		key := sanitizeFilterIdent(name)
		defer e.report.SetExtraCalcVar(key, nil)
		col := strings.TrimPrefix(name, prefix)
		typ, known := colTypes[col]
		switch {
		case known:
			v, _ := ds.GetValue(col)
			if s, ok := v.(string); ok {
				texts[key] = s
			}
			if v == nil && e.report.ConvertNulls {
				e.report.SetExtraCalcVar(key, nullDefault(typ))
			}
			hasNull = hasNull || v == nil || v == ""
		case colTypes == nil:
			// Calc cannot see the columns of this source, so supply them here.
			v, _ := ds.GetValue(col[strings.LastIndex(col, ".")+1:])
			e.report.SetExtraCalcVar(key, coerceValue(v))
			hasNull = hasNull || v == nil
		case col != name:
			// A column of a related source.
			v, err := e.report.Calc("[" + name + "]")
			hasNull = hasNull || (err == nil && v == nil)
		}
	}

	val, err := e.report.Calc(filterExpr)
	if err != nil && len(texts) > 0 {
		// [Code] == "AB" fails on a row where Code is "12": compare as text.
		for key, s := range texts {
			e.report.SetExtraCalcVar(key, s)
		}
		if v, err2 := e.report.Calc(filterExpr); err2 == nil {
			return v, nil
		}
	}
	if err != nil && hasNull {
		return false, nil // null does not compare with the other operand
	}
	return val, err
}

// nullDefault returns the value C# substitutes for a null of the given column
// type when Report.ConvertNulls is set, or nil when the type is not known.
func nullDefault(dataType string) any {
	switch strings.ToLower(strings.TrimPrefix(dataType, "System.")) {
	case "int", "int16", "int32", "int64", "uint16", "uint32", "uint64", "byte",
		"decimal", "double", "single", "float", "float32", "float64":
		return 0
	case "bool", "boolean":
		return false
	case "string":
		return ""
	}
	return nil
}

// evalColumnFilter evaluates filterExpr when there is no report: every
// [Name] is a column of ds.
func evalColumnFilter(filterExpr string, ds band.DataSource) (any, error) {
	env := make(expr.Env)
	for _, qualName := range extractBracketedNames(filterExpr) {
		val, _ := ds.GetValue(qualName[strings.LastIndex(qualName, ".")+1:])
		env[sanitizeFilterIdent(qualName)] = coerceValue(val)
	}
	return expr.NewEvaluator(env).Eval(sanitizeFilterExpr(filterExpr))
}

// extractBracketedNames returns all identifiers found inside [brackets] in s.
func extractBracketedNames(s string) []string {
	var names []string
	for {
		start := strings.Index(s, "[")
		if start == -1 {
			break
		}
		end := strings.Index(s[start:], "]")
		if end == -1 {
			break
		}
		name := s[start+1 : start+end]
		if name != "" {
			names = append(names, name)
		}
		s = s[start+end+1:]
	}
	return names
}

// convertBracketExpr replaces [Name] tokens with bare Name identifiers so the
// expr-lang evaluator can resolve them as environment variables.
func convertBracketExpr(s string) string {
	var b strings.Builder
	for {
		start := strings.Index(s, "[")
		if start == -1 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:start])
		end := strings.Index(s[start:], "]")
		if end == -1 {
			b.WriteString(s[start:])
			break
		}
		b.WriteString(s[start+1 : start+end])
		s = s[start+end+1:]
	}
	return b.String()
}

// sanitizeFilterIdent converts a potentially qualified name like
// "Order Details.OrderID" to a safe identifier "Order_Details_OrderID".
func sanitizeFilterIdent(s string) string {
	s = strings.ReplaceAll(s, ".", "_")
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, "-", "_")
	s = strings.ReplaceAll(s, "#", "_")
	return s
}

// coerceValue attempts to convert a string value to its natural numeric type
// so that filter expressions like [OrderID] == 10278 evaluate correctly when
// the underlying datasource stores everything as strings (e.g. XML datasource).
func coerceValue(v any) any {
	s, ok := v.(string)
	if !ok {
		return v // already a non-string type — return as-is
	}
	// Try integer first.
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i
	}
	// Try float.
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	return s
}

// sanitizeFilterExpr replaces [Name] tokens in a filter expression with their
// sanitised identifier equivalents so the expr-lang evaluator can find them.
func sanitizeFilterExpr(s string) string {
	var b strings.Builder
	for {
		start := strings.Index(s, "[")
		if start == -1 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:start])
		end := strings.Index(s[start:], "]")
		if end == -1 {
			b.WriteString(s[start:])
			break
		}
		inner := s[start+1 : start+end]
		b.WriteString(sanitizeFilterIdent(inner))
		s = s[start+end+1:]
	}
	return b.String()
}
