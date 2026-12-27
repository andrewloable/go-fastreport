package sql_test

import (
	"net/url"
	"testing"

	sqldata "github.com/andrewloable/go-fastreport/data/sql"
)

const trickyPassword = `p@ss w'rd/1`

func TestPostgresConnection_BuildDSN_Escapes(t *testing.T) {
	c := sqldata.NewPostgresConnection()
	c.User, c.Password, c.Database = `o'brien\x`, trickyPassword, "shop sslmode=require"
	c.BuildDSN()
	want := `host='localhost' port=5432 user='o\'brien\\x' password='p@ss w\'rd/1' dbname='shop sslmode=require' sslmode='disable'`
	if c.ConnectionString != want {
		t.Errorf("got  %s\nwant %s", c.ConnectionString, want)
	}
}

func TestMySQLConnection_BuildDSN_Escapes(t *testing.T) {
	c := sqldata.NewMySQLConnection()
	c.User, c.Password, c.Database = "app", trickyPassword, "a/b?allowAllFiles=true"
	c.BuildDSN()
	// The driver takes user and password literally, and unescapes the database name.
	want := `app:p@ss w'rd/1@tcp(localhost:3306)/a%2Fb%3FallowAllFiles=true?parseTime=true`
	if c.ConnectionString != want {
		t.Errorf("got  %s\nwant %s", c.ConnectionString, want)
	}
}

func TestMSSQLConnection_BuildDSN_Escapes(t *testing.T) {
	for _, tc := range []struct {
		instance   string
		port       int
		host, path string
	}{
		{"", 1433, "db.example.com:1433", ""},
		{"SQLEXPRESS", 1433, "db.example.com", "/SQLEXPRESS"},
		{"SQLEXPRESS", 1500, "db.example.com:1500", "/SQLEXPRESS"},
	} {
		c := sqldata.NewMSSQLConnection()
		c.Host, c.Port, c.Instance = "db.example.com", tc.port, tc.instance
		c.User, c.Password, c.Database = `dom\us:er`, trickyPassword, "shop&encrypt=disable"
		c.BuildDSN()
		u, err := url.Parse(c.ConnectionString)
		if err != nil {
			t.Fatal(err)
		}
		pw, _ := u.User.Password()
		if u.Scheme != "sqlserver" || u.User.Username() != c.User || pw != c.Password ||
			u.Host != tc.host || u.Path != tc.path {
			t.Errorf("wrong parts in %+v", u)
		}
		if q := u.Query(); len(q) != 1 || q.Get("database") != c.Database {
			t.Errorf("query = %v", q)
		}
	}
}
