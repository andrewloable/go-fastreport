package reportpkg

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/andrewloable/go-fastreport/data"
)

// C# reads the file into a DataSet: TableName names the row element, at any
// depth and without the XML name encoding. Files written for the older meaning
// here, the path of the container, keep working.
func TestLoad_XmlTableNameIsRowElement(t *testing.T) {
	const doc = `<Shop>
	<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="Order_x0020_Details"><xs:complexType><xs:sequence>
		<xs:element name="Unit_x0020_Price"/><xs:element name="Note"/></xs:sequence></xs:complexType></xs:element>
		<xs:element name="Empty"><xs:complexType><xs:sequence><xs:element name="E"/></xs:sequence></xs:complexType></xs:element></xs:schema>
	<Order_x0020_Details><Unit_x0020_Price>1.5</Unit_x0020_Price></Order_x0020_Details>
	<Customer id="1"><Name>Ann</Name><Orders><Order no="10"/><Order no="11"/></Orders></Customer>
	<Order_x0020_Details><Unit_x0020_Price>2.5</Unit_x0020_Price></Order_x0020_Details>
	<Customer xmlns:i="http://www.w3.org/2001/XMLSchema-instance" id="2"><Name i:type="s">Bob</Name><Orders><Order no="12"/></Orders></Customer>
	<Rows><Row a="1"/><Row a="2"/></Rows>
	</Shop>`
	for _, tc := range []struct {
		table, column string
		want          []string
		columns       int
	}{
		{"Customer", "Name", []string{"Ann", "Bob"}, 2},
		{"Customer", "id", []string{"1", "2"}, 2},
		{"customer", "id", []string{"1", "2"}, 2},
		{"Order", "no", []string{"10", "11", "12"}, 1},
		{"Order Details", "Unit Price", []string{"1.5", "2.5"}, 2},
		{"Row", "a", []string{"1", "2"}, 1},
		{"Empty", "E", nil, 1},
		// The container path.
		{"Rows", "a", []string{"1", "2"}, 1},
		{"Customer/Orders", "no", []string{"10", "11"}, 1},
	} {
		t.Run(tc.table+"."+tc.column, func(t *testing.T) {
			dir := writeFiles(t, map[string]string{
				"shop.xml": doc,
				"r.frx": `<Report><Dictionary><XmlDataConnection ConnectionString="XmlFile=shop.xml">` +
					`<TableDataSource Name="T" TableName="` + tc.table + `"/></XmlDataConnection></Dictionary></Report>`,
			})
			r := NewReport()
			if err := r.Load(filepath.Join(dir, "r.frx")); err != nil {
				t.Fatal(err)
			}
			ds := r.Dictionary().FindDataSourceByName("T")
			if err := ds.Init(); err != nil {
				t.Fatal(err)
			}
			var got []string
			if ds.RowCount() > 0 {
				for err := ds.First(); err == nil && !ds.EOF(); err = ds.Next() {
					v, _ := ds.GetValue(tc.column)
					got = append(got, fmt.Sprint(v))
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(tc.want) {
				t.Errorf("rows = %q, want %q", got, tc.want)
			}
			if cols := ds.(interface{ Columns() []data.Column }).Columns(); len(cols) != tc.columns {
				t.Errorf("columns = %v, want %d", cols, tc.columns)
			}
		})
	}
}
