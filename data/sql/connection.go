// Package sql provides SQL database connections for go-fastreport.
// Each connection type wraps DataConnectionBase with a driver-specific DSN format.
//
// Drivers are NOT imported here — the user must blank-import the desired driver:
//
//	import _ "modernc.org/sqlite"                    // SQLite
//	import _ "github.com/jackc/pgx/v5/stdlib"        // PostgreSQL
//	import _ "github.com/go-sql-driver/mysql"         // MySQL
//	import _ "github.com/microsoft/go-mssqldb"        // SQL Server
package sql

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/andrewloable/go-fastreport/data"
)

// ── PostgreSQL ────────────────────────────────────────────────────────────────

// PostgresConnection is a DataConnectionBase configured for PostgreSQL via pgx.
// Driver: "pgx" (requires "github.com/jackc/pgx/v5/stdlib").
type PostgresConnection struct {
	data.DataConnectionBase

	// Host is the server hostname or IP (default: "localhost").
	Host string
	// Port is the server port (default: 5432).
	Port int
	// Database is the target database name.
	Database string
	// User is the login username.
	User string
	// Password is the login password.
	Password string
	// SSLMode is the SSL mode (default: "disable").
	SSLMode string
}

// NewPostgresConnection creates a PostgresConnection with defaults.
func NewPostgresConnection() *PostgresConnection {
	return &PostgresConnection{
		DataConnectionBase: *data.NewDataConnectionBase("pgx"),
		Host:               "localhost",
		Port:               5432,
		SSLMode:            "disable",
	}
}

// BuildDSN builds and sets the DSN from the individual connection fields.
// The DSN contains the password: do not log it.
func (c *PostgresConnection) BuildDSN() {
	c.ConnectionString = fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		quotePostgres(c.Host), c.Port, quotePostgres(c.User), quotePostgres(c.Password),
		quotePostgres(c.Database), quotePostgres(c.SSLMode),
	)
}

var postgresEscaper = strings.NewReplacer(`\`, `\\`, `'`, `\'`)

// quotePostgres quotes a value of a key/value connection string.
func quotePostgres(s string) string { return "'" + postgresEscaper.Replace(s) + "'" }

// ── MySQL ─────────────────────────────────────────────────────────────────────

// MySQLConnection is a DataConnectionBase configured for MySQL.
// Driver: "mysql" (requires "github.com/go-sql-driver/mysql").
type MySQLConnection struct {
	data.DataConnectionBase

	// Host is the server hostname or IP (default: "localhost").
	Host string
	// Port is the server port (default: 3306).
	Port int
	// Database is the target database name.
	Database string
	// User is the login username.
	User string
	// Password is the login password.
	Password string
}

// NewMySQLConnection creates a MySQLConnection with defaults.
func NewMySQLConnection() *MySQLConnection {
	return &MySQLConnection{
		DataConnectionBase: *data.NewDataConnectionBase("mysql"),
		Host:               "localhost",
		Port:               3306,
	}
}

// BuildDSN builds and sets the DSN from the individual connection fields.
// The DSN contains the password: do not log it.
//
// The driver has no escape for the user name, which must not contain ':'. The
// password can hold any character.
func (c *MySQLConnection) BuildDSN() {
	c.ConnectionString = fmt.Sprintf(
		"%s:%s@tcp(%s:%d)/%s?parseTime=true",
		c.User, c.Password, c.Host, c.Port, url.PathEscape(c.Database),
	)
}

// ── SQLite ────────────────────────────────────────────────────────────────────

// SQLiteConnection is a DataConnectionBase configured for SQLite.
// Driver: "sqlite" (requires "modernc.org/sqlite").
type SQLiteConnection struct {
	data.DataConnectionBase

	// FilePath is the path to the SQLite database file.
	// Use ":memory:" for an in-memory database.
	FilePath string
}

// NewSQLiteConnection creates a SQLiteConnection for the given file path.
func NewSQLiteConnection(filePath string) *SQLiteConnection {
	c := &SQLiteConnection{
		DataConnectionBase: *data.NewDataConnectionBase("sqlite"),
		FilePath:           filePath,
	}
	c.ConnectionString = filePath
	return c
}

// SetFilePath updates the file path and the connection string.
func (c *SQLiteConnection) SetFilePath(path string) {
	c.FilePath = path
	c.ConnectionString = path
}

// ── MSSQL (SQL Server) ────────────────────────────────────────────────────────

// MSSQLConnection is a DataConnectionBase configured for Microsoft SQL Server.
// Driver: "sqlserver" (requires "github.com/microsoft/go-mssqldb").
type MSSQLConnection struct {
	data.DataConnectionBase

	// Host is the server hostname or IP (default: "localhost").
	Host string
	// Port is the server port (default: 1433).
	Port int
	// Database is the target database name.
	Database string
	// User is the login username.
	User string
	// Password is the login password.
	Password string
	// Instance is the named instance (empty = default instance).
	Instance string
}

// NewMSSQLConnection creates an MSSQLConnection with defaults.
func NewMSSQLConnection() *MSSQLConnection {
	return &MSSQLConnection{
		DataConnectionBase: *data.NewDataConnectionBase("sqlserver"),
		Host:               "localhost",
		Port:               1433,
	}
}

// BuildDSN builds and sets the DSN from the individual connection fields.
// The DSN contains the password: do not log it.
//
// A port takes precedence over Instance in the driver, so with an Instance the
// default port is left out: the SQL Server Browser service then gives the port.
func (c *MSSQLConnection) BuildDSN() {
	u := url.URL{
		Scheme:   "sqlserver",
		User:     url.UserPassword(c.User, c.Password),
		Host:     fmt.Sprintf("%s:%d", c.Host, c.Port),
		RawQuery: url.Values{"database": {c.Database}}.Encode(),
	}
	if c.Instance != "" {
		u.Path = "/" + c.Instance
		if c.Port == 1433 {
			u.Host = c.Host
		}
	}
	c.ConnectionString = u.String()
}
