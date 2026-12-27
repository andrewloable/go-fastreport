package json_test

import (
	"fmt"
	"testing"

	jsondata "github.com/andrewloable/go-fastreport/data/json"
)

func loadJSON(t *testing.T, js string, simple bool) *jsondata.JSONDataSource {
	t.Helper()
	ds := jsondata.New("d")
	ds.SimpleStructure = simple
	ds.SetJSON(js)
	if err := ds.Init(); err != nil {
		t.Fatal(err)
	}
	if err := ds.First(); err != nil {
		t.Fatal(err)
	}
	return ds
}

func TestInit_NumbersKeepPrecision(t *testing.T) {
	ds := loadJSON(t, `[{"id":9007199254740993,"f":9.5,"e":1e3,"huge":123456789012345678901,"list":[1,{"n":2.5}]}]`, false)
	for col, want := range map[string]any{
		"id":   int64(9007199254740993),
		"f":    9.5,
		"e":    1000.0,
		"huge": 123456789012345678901.0,
	} {
		if got, _ := ds.GetValue(col); got != want {
			t.Errorf("%s = %v (%T), want %v (%T)", col, got, got, want, want)
		}
	}
	// No json.Number may be left inside nested values.
	list, _ := ds.GetValue("list")
	if got := fmt.Sprintf("%#v", list); got != `[]interface {}{1, map[string]interface {}{"n":2.5}}` {
		t.Errorf("list = %s", got)
	}
}

func TestInit_ColumnsFromAllItems(t *testing.T) {
	for _, tc := range []struct {
		js     string
		simple bool
		want   string
	}{
		{`[{"a":1},{"a":1,"b":2}]`, false, "[a b]"},
		{`[5,{"z":1,"y":1,"x":1},{"w":1,"y":1}]`, false, "[x y z w]"},
		{`[{"a":null},{"a":{"y":1,"x":2}}]`, true, "[a a.x a.y]"},
	} {
		for range 50 {
			var names []string
			for _, c := range loadJSON(t, tc.js, tc.simple).Columns() {
				names = append(names, c.Name)
			}
			if got := fmt.Sprint(names); got != tc.want {
				t.Fatalf("%s: columns = %s, want %s", tc.js, got, tc.want)
			}
		}
	}
}

func TestInit_RejectsBadInput(t *testing.T) {
	for _, js := range []string{`[{"a":1}] trailing`, `[{"a":1}][]`, `[1e999]`, `[`} {
		ds := jsondata.New("d")
		ds.SetJSON(js)
		if err := ds.Init(); err == nil {
			t.Errorf("Init(%s) must fail", js)
		}
	}
}
