package reportpkg

import (
	"net/http"
	"net/http/httptest"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	jsondata "github.com/andrewloable/go-fastreport/data/json"
	xmldata "github.com/andrewloable/go-fastreport/data/xml"
	"github.com/andrewloable/go-fastreport/serial"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLoad_ConnectionPathsAreRelativeToFRX(t *testing.T) {
	const jsonConn = `<JsonDataConnection ConnectionString="%"><TableDataSource Name="T" TableName=""/></JsonDataConnection>`
	const xmlConn = `<XmlDataConnection ConnectionString="%"><TableDataSource Name="T" TableName="Rows"/></XmlDataConnection>`
	inline := base64.StdEncoding.EncodeToString([]byte(`[{"a":1},{"a":2}]`))
	conn := func(tmpl, cs string) string {
		return `<Report><Dictionary>` + strings.Replace(tmpl, "%", cs, 1) + `</Dictionary></Report>`
	}
	for name, frx := range map[string]string{
		"xml plain":         conn(xmlConn, "my data.xml"),
		"xml keys":          conn(xmlConn, "XsdFile=;XmlFile=my data.xml"),
		"xml quoted keys":   conn(xmlConn, "XsdFile=&quot;&quot;;XmlFile=&quot;my data.xml&quot;"),
		"json plain":        conn(jsonConn, "data.json"),
		"json keys":         conn(jsonConn, "Json=data.json;Encoding=utf-8"),
		"json base64":       conn(jsonConn, "Json=&quot;"+inline+"&quot;"),
		"json inline quote": conn(jsonConn, `Json='[{&quot;a&quot;:&quot;x;y=''z''&quot;},{}]'`),
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeFiles(t, map[string]string{
				"r.frx":       frx,
				"my data.xml": `<R><Rows><Row a="1"/><Row a="2"/></Rows></R>`,
				"data.json":   `[{"a":1},{"a":2}]`,
			})
			r := NewReport()
			if err := r.Load(filepath.Join(dir, "r.frx")); err != nil {
				t.Fatal(err)
			}
			ds := r.Dictionary().FindDataSourceByName("T")
			if ds == nil {
				t.Fatal("data source T not loaded")
			}
			if err := ds.Init(); err != nil {
				t.Fatal(err)
			}
			if ds.RowCount() != 2 {
				t.Errorf("RowCount = %d, want 2", ds.RowCount())
			}
		})
	}
}

func TestLoad_ConnectionURLsAreNotResolved(t *testing.T) {
	dir := writeFiles(t, map[string]string{"r.frx": `<Report><Dictionary>` +
		`<JsonDataConnection ConnectionString="Json=https://example.com/a.json;Header0=K:V"><TableDataSource Name="J"/></JsonDataConnection>` +
		`<XmlDataConnection ConnectionString="XmlFile=http://example.com/a.xml"><TableDataSource Name="X"/></XmlDataConnection>` +
		`</Dictionary></Report>`})
	r := NewReport()
	r.AllowRemoteData = true
	if err := r.Load(filepath.Join(dir, "r.frx")); err != nil {
		t.Fatal(err)
	}
	j := r.Dictionary().FindDataSourceByName("J").(*jsondata.JSONDataSource)
	if j.JSON() != "https://example.com/a.json" || j.FilePath() != "" || j.HTTPHeaders()["K"] != "V" {
		t.Errorf("JSON source = %q, path %q, headers %v", j.JSON(), j.FilePath(), j.HTTPHeaders())
	}
	j = deserializeJsonTableDataSource(serial.NewReader(strings.NewReader("")), "https://example.com/a?k=v", dir).(*jsondata.JSONDataSource)
	if j.JSON() != "https://example.com/a?k=v" {
		t.Errorf("plain URL = %q", j.JSON())
	}
	x := r.Dictionary().FindDataSourceByName("X").(*xmldata.XMLDataSource)
	if x.FilePath() != "http://example.com/a.xml" {
		t.Errorf("XML path = %q", x.FilePath())
	}
}

func TestLoad_InlineCsvTablesKeepReaderBalanced(t *testing.T) {
	table := func(name string) string {
		b64 := base64.StdEncoding.EncodeToString([]byte(`<NewDataSet><t.csv><a>1</a></t.csv></NewDataSet>`))
		return `<TableDataSource Name="` + name + `" TableName="t.csv" StoreData="true" TableData="` + b64 + `"><Column Name="a"/></TableDataSource>`
	}
	rdr := serial.NewReader(strings.NewReader(`<CsvDataConnection>` + table("A") + table("B") + `</CsvDataConnection>`))
	rdr.ReadObjectHeader()
	deserializeCsvConnection(rdr, "")
	if rdr.CurrentName() != "CsvDataConnection" {
		t.Errorf("reader is left at %q, want CsvDataConnection", rdr.CurrentName())
	}

	r := NewReport()
	if err := r.LoadFromString(`<Report><Dictionary><CsvDataConnection Name="c1">` + table("A") + table("B") + `</CsvDataConnection>` +
		`<CsvDataConnection Name="c2">` + table("C") + `</CsvDataConnection><Parameter Name="p"/></Dictionary><ReportPage Name="P"/></Report>`); err != nil {
		t.Fatal(err)
	}
	if got := r.DataSourceNames(); len(got) != 3 {
		t.Errorf("DataSources = %v, want A B C", got)
	}
	if len(r.Dictionary().Connections()) != 2 || len(r.Dictionary().Parameters()) != 1 || r.PageCount() != 1 {
		t.Errorf("connections %d, parameters %d, pages %d", len(r.Dictionary().Connections()), len(r.Dictionary().Parameters()), r.PageCount())
	}
}

// A report file must not make the process send requests by itself, also not
// through its base report.
func TestLoad_RemoteDataIsOptIn(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.Write([]byte(`[{"A":1}]`))
	}))
	defer srv.Close()
	dir := writeFiles(t, map[string]string{
		"r.frx": `<Report><Dictionary><JsonDataConnection ConnectionString="Json=` + srv.URL + `"><TableDataSource Name="J"/></JsonDataConnection></Dictionary></Report>`,
		"c.frx": `<inherited BaseReport="r.frx"/>`,
	})
	for _, file := range []string{"r.frx", "c.frx"} {
		for _, allow := range []bool{false, true} {
			hits = 0
			r := NewReport()
			r.AllowRemoteData = allow
			if err := r.Load(filepath.Join(dir, file)); err != nil {
				t.Fatal(err)
			}
			err := r.Dictionary().FindDataSourceByName("J").Init()
			if blocked := err != nil && hits == 0 && len(r.LoadWarnings()) == 1; blocked == allow {
				t.Errorf("%s, AllowRemoteData=%v: err=%v, %d requests, warnings %q", file, allow, err, hits, r.LoadWarnings())
			}
		}
	}
}
