/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
**/

// Package sqlitedb opens SQLite databases for the server, the feeders and the tools.
//
// It uses modernc.org/sqlite, which is written in Go, so building does not need a C compiler and does not give
// the C compiler warnings of the C implementation. All components open their database here, so that they
// behave in the same way when they use the same file, as the feeders and the server do for the state storage.
package sqlitedb

import (
	"database/sql"
	"fmt"
	"strings"

	_ "modernc.org/sqlite" // registers the driver "sqlite"
)

// DriverName is the name that the driver is registered with in database/sql.
const DriverName = "sqlite"

// BusyTimeoutMs is how long a connection waits for a lock that another connection or process holds, before it
// gives up with SQLITE_BUSY (database is locked). The previous C driver waited 5 seconds by default, and the driver
// that is used now does not wait at all unless it is told to, which would make concurrent writers fail.
const BusyTimeoutMs = 5000

// DSN returns the data source name for a database file, or ":memory:".
func DSN(file string) (string, error) {
	if file == "" {
		return "", fmt.Errorf("no database file given")
	}
	// The part after a question mark is taken as options by the driver, and file: is a URI that has other rules.
	if strings.ContainsAny(file, "?#") || strings.HasPrefix(file, "file:") {
		return "", fmt.Errorf("the database file name %q must not start with file: or contain ? or #", file)
	}
	return fmt.Sprintf("%s?_pragma=busy_timeout(%d)", file, BusyTimeoutMs), nil
}

// Open returns a handle to the database file. Like sql.Open it does not connect until the database is used,
// and it creates the file when it is first used if it does not exist.
func Open(file string) (*sql.DB, error) {
	dsn, err := DSN(file)
	if err != nil {
		return nil, err
	}
	return sql.Open(DriverName, dsn)
}
