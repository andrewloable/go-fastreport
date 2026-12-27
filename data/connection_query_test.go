package data_test

import (
	"context"
	"errors"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/andrewloable/go-fastreport/data"
)

func sqliteTable(t *testing.T, query string, setup ...string) (*data.DataConnectionBase, *data.TableDataSource) {
	t.Helper()
	conn := data.NewDataConnectionBase("sqlite")
	conn.ConnectionString = ":memory:"
	if err := conn.Open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	conn.DB().SetMaxOpenConns(1) // every connection has its own :memory: database
	for _, s := range setup {
		if _, err := conn.DB().Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	ds := conn.CreateTable("t")
	ds.SetSelectCommand(query)
	return conn, ds
}

// Drivers such as MySQL return text and decimals as []byte.
func TestTableDataSource_ByteColumns(t *testing.T) {
	_, ds := sqliteTable(t, "SELECT * FROM t",
		"CREATE TABLE t (txt TEXT, amount DECIMAL(10,2), pic BLOB, bin VARBINARY(4), odd TEXT)",
		"INSERT INTO t VALUES (CAST('12' AS BLOB), CAST('1.50' AS BLOB), CAST('12' AS BLOB), CAST('ab' AS BLOB), x'89FF')")
	if err := ds.Init(); err != nil {
		t.Fatal(err)
	}
	for col, want := range map[string]string{"txt": "12", "amount": "1.50"} {
		if got, _ := ds.GetValue(col); got != want {
			t.Errorf("%s = %#v, want %q", col, got, want)
		}
	}
	// Binary columns, and bytes that are not text, stay bytes.
	for col, want := range map[string]string{"pic": "12", "bin": "ab", "odd": "\x89\xff"} {
		got, _ := ds.GetValue(col)
		if b, ok := got.([]byte); !ok || string(b) != want {
			t.Errorf("%s = %#v, want []byte(%q)", col, got, want)
		}
	}
}

func TestTableDataSource_CommandTimeout(t *testing.T) {
	conn, ds := sqliteTable(t, `WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 1000000000) SELECT count(*) FROM c`)
	conn.CommandTimeout = 1
	start := time.Now()
	err := ds.Init()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Init error = %v, want DeadlineExceeded", err)
	}
	if d := time.Since(start); d > 15*time.Second {
		t.Errorf("Init took %v with a timeout of 1s", d)
	}

	// Rows can be read, repeatedly, when the query is fast enough.
	ds.SetSelectCommand("SELECT 7 AS n")
	for range 2 {
		if err := ds.Init(); err != nil {
			t.Fatal(err)
		}
		if n, _ := ds.GetValue("n"); n != int64(7) {
			t.Errorf("n = %v, want 7", n)
		}
	}
}
