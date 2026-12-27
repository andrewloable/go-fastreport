package script_test

import (
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/script"
)

// runBody runs body as a void method of a class with the given fields and
// returns the script variables: locals, overlaid by class fields.
func runBody(t *testing.T, fields, body string) map[string]interface{} {
	t.Helper()
	s, err := script.ParseScript("public class ReportScript\n{\n" + fields +
		"\nprivate void M(object sender, EventArgs e)\n{\n" + body + "\n}\n}")
	if err != nil {
		t.Fatal(err)
	}
	m := s.Methods["M"]
	if m == nil {
		t.Fatal("method M not found")
	}
	ctx := &script.Context{Vars: map[string]interface{}{}}
	m(ctx)
	for k, v := range s.ClassState {
		ctx.Vars[k] = v
	}
	return ctx.Vars
}

func wantVars(t *testing.T, body string, want map[string]interface{}) {
	t.Helper()
	got := runBody(t, "", body)
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s\n%s = %v, want %v", body, k, got[k], w)
		}
	}
}

type vars = map[string]interface{}

func TestIfElse_True(t *testing.T) {
	wantVars(t, `if (1 == 1) { x = "A"; } else { x = "B"; }`, vars{"x": "A"})
	wantVars(t, "if (1 == 1) {\n x = \"A\";\n} else {\n x = \"B\";\n}\ny = 1;", vars{"x": "A", "y": 1.0})
}

func TestIfElse_False(t *testing.T) {
	wantVars(t, `if (1 == 2) { x = "A"; } else { x = "B"; }`, vars{"x": "B"})
	wantVars(t, "if (1 == 2) {\n x = \"A\";\n} else {\n x = \"B\";\n}\ny = 1;", vars{"x": "B", "y": 1.0})
}

func TestIfElseIf_Chain(t *testing.T) {
	wantVars(t, `
if (1 == 2)
{ a = 1; }
else if (1 == 1)
{ b = 1; }
else
{ c = 1; }
d = 1;`, vars{"a": nil, "b": 1.0, "c": nil, "d": 1.0})
}

func TestIfElse_SingleStatements(t *testing.T) {
	for _, body := range []string{
		"if (1 == N)\n  x = \"A\";\nelse\n  x = \"B\";\ny = 1;",
		"if (1 == N) x = \"A\"; else x = \"B\"; y = 1;",
		"if (1 == N) x = \"A\"; // } else {\nelse /* { */ x = \"B\";\ny = 1;",
	} {
		wantVars(t, strings.ReplaceAll(body, "N", "1"), vars{"x": "A", "y": 1.0})
		wantVars(t, strings.ReplaceAll(body, "N", "2"), vars{"x": "B", "y": 1.0})
	}
	// An else belongs to the nearest if.
	wantVars(t, "x = 0;\nif (1 == 2)\n if (1 == 1)\n  x = 1;\n else\n  x = 2;", vars{"x": 0.0})
}

func TestIfElse_AllmanBraces(t *testing.T) {
	body := "if (1 == N)\n{\n  x = \"{A\";\n}\n\n// other case\nelse\n{\n  x = \"B}\";\n}\ny = 1;"
	wantVars(t, strings.ReplaceAll(body, "N", "1"), vars{"x": "{A", "y": 1.0})
	wantVars(t, strings.ReplaceAll(body, "N", "2"), vars{"x": "B}", "y": 1.0})
}

func TestIfElse_ReturnInBranch(t *testing.T) {
	wantVars(t, "if (1 == 1) return; else x = 1;\ny = 1;", vars{"x": nil, "y": nil})
	wantVars(t, "if (1 == 2) { x = 1; } else { return; }\ny = 1;", vars{"x": nil, "y": nil})
}

func TestCompoundAssign_Number(t *testing.T) {
	wantVars(t, "x = 1; x += 2;", vars{"x": 3.0})
	wantVars(t, "x = 6; x *= 1 + 1; y = 6; y /= 1 + 1;", vars{"x": 12.0, "y": 3.0})
	wantVars(t, "x = 1; x++; y = 1; y--; ++x;", vars{"x": 3.0, "y": 0.0})
}

func TestCompoundAssign_String(t *testing.T) {
	wantVars(t, `s = "a"; s += "b";`, vars{"s": "ab"})
	wantVars(t, `s = "a"; s += " - (b"; s += 2.5; s += " <i>? x : y";`, vars{"s": "a - (b2.5 <i>? x : y"})
}

func TestCompoundAssign_Precedence(t *testing.T) {
	wantVars(t, "x = 10; x -= 2 + 3;", vars{"x": 5.0})
}

func TestCompoundAssign_ObjectProperty(t *testing.T) {
	s, _ := script.ParseScript(`private void Cell4_BeforePrint(object sender, EventArgs e) { Cell4.Text += "!"; }`)
	cell := &testCell{text: "Hi"}
	s.Methods["Cell4_BeforePrint"](&script.Context{
		Objects: map[string]script.ContextObject{"Cell4": cell},
		Vars:    map[string]interface{}{},
	})
	if cell.text != "Hi!" {
		t.Errorf("Text = %q", cell.text)
	}
}

func TestCompoundAssign_ClassField(t *testing.T) {
	for _, decl := range []string{"private int sum;", "public int sum = 0;", "decimal sum;"} {
		s, _ := script.ParseScript("class R {\n" + decl + "\nprivate void M() {\n sum += 2;\n}\n}")
		for i := 0; i < 2; i++ {
			s.Methods["M"](&script.Context{Vars: map[string]interface{}{}})
		}
		if s.ClassState["sum"] != 4.0 {
			t.Errorf("%s: sum = %v, want 4", decl, s.ClassState["sum"])
		}
	}
}

func TestParseScript_MethodForms(t *testing.T) {
	for _, src := range []string{
		`public class ReportScript { private int n; private void M(object sender, EventArgs e) { n = 7; } }`,
		"public class ReportScript {\n private int n;\n public void M(object sender, EventArgs e) {\n n = 7;\n }\n}",
		"public class ReportScript {\n private int n;\n void M(object sender, EventArgs e)\n {\n n = 7;\n }\n}",
		"public class ReportScript {\n private int n;\n protected internal static List<int> M(\n object sender,\n EventArgs e)\n {\n n = 7;\n }\n}",
		"#region x\nnamespace FastReport { public class ReportScript : Base {\n private int n; /* void M() { } */\n#endregion\n private void Other() { if (1 == 1) { n = 1; } } private void M() { n = 7; } } }",
	} {
		s, err := script.ParseScript(src)
		if err != nil || s.Methods["M"] == nil {
			t.Errorf("method not found (%v) in:\n%s", err, src)
			continue
		}
		s.Methods["M"](&script.Context{Vars: map[string]interface{}{}})
		if s.ClassState["n"] != 7.0 {
			t.Errorf("n = %v in:\n%s", s.ClassState["n"], src)
		}
		if len(s.Methods) > 2 {
			t.Errorf("extra methods %v in:\n%s", s.Methods, src)
		}
	}
	for _, src := range []string{"", "}", "{", "class", "private void M(", "private void M() { if (", `private void M() { x = "`} {
		if _, err := script.ParseScript(src); err != nil { // must not panic
			t.Errorf("%q: %v", src, err)
		}
	}
}
