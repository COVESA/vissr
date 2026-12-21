/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
**/

package sqlitedb

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDSN(t *testing.T) {
	got, err := DSN("/tmp/x.db")
	if err != nil || got != "/tmp/x.db?_pragma=busy_timeout(5000)" {
		t.Errorf("got %q, %v", got, err)
	}
	if got, err = DSN(":memory:"); err != nil || !strings.HasPrefix(got, ":memory:?") {
		t.Errorf("got %q, %v", got, err)
	}
	for _, bad := range []string{"", "file:x.db", "a?b.db", "a#b.db", "x.db?mode=ro"} {
		if _, err = DSN(bad); err == nil {
			t.Errorf("%q must be rejected, as it would be read as options by the driver", bad)
		}
	}
}

func TestOpenCreatesAndUsesAFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state storage.db") // a space in the name
	db, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE VSS_MAP ("signal_id" INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT, "path" TEXT NOT NULL, "c_value" TEXT, "c_ts" TEXT, "d_value" TEXT, "d_ts" TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO VSS_MAP (path) VALUES (?)", "Vehicle.Speed"); err != nil {
		t.Fatal(err)
	}
	// the statement that the feeders use to write a value
	stmt, err := db.Prepare("UPDATE VSS_MAP SET c_value=?, c_ts=? WHERE `path`=?")
	if err != nil {
		t.Fatalf("the quoting that the feeders use must work: %v", err)
	}
	if _, err = stmt.Exec("42", "2026-01-01T00:00:00Z", "Vehicle.Speed"); err != nil {
		t.Fatal(err)
	}
	var v, ts string
	var d sql.NullString
	if err = db.QueryRow("SELECT c_value, c_ts, d_value FROM VSS_MAP WHERE path=?", "Vehicle.Speed").Scan(&v, &ts, &d); err != nil || v != "42" || ts != "2026-01-01T00:00:00Z" || d.Valid {
		t.Errorf("got %q %q %v %v", v, ts, d, err)
	}
	// NULL columns are read into strings as the earlier driver did, the server relies on it
	var s string
	if err = db.QueryRow("SELECT COALESCE(d_value, '') FROM VSS_MAP").Scan(&s); err != nil || s != "" {
		t.Errorf("%q %v", s, err)
	}
}

// The earlier driver waited for a lock for 5 seconds, this one does not wait at all unless it is told to.
// The feeders and the server write to the same file from different processes, so a writer must wait for the other.
func TestWriterWaitsForALock(t *testing.T) {
	file := filepath.Join(t.TempDir(), "busy.db")
	holder, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	holder.SetMaxOpenConns(1)
	if _, err = holder.Exec("CREATE TABLE t (a)"); err != nil {
		t.Fatal(err)
	}
	tx, err := holder.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("INSERT INTO t VALUES (1)"); err != nil { // takes the write lock
		t.Fatal(err)
	}
	other, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	result := make(chan error, 1)
	start := time.Now()
	go func() { _, err := other.Exec("INSERT INTO t VALUES (2)"); result <- err }()
	time.Sleep(700 * time.Millisecond)
	select {
	case err = <-result:
		t.Fatalf("the writer must wait for the lock, but it returned after %v with %v", time.Since(start), err)
	default:
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = <-result; err != nil {
		t.Errorf("the writer must succeed when the lock is released: %v", err)
	}
	var n int
	other.QueryRow("SELECT COUNT(*) FROM t").Scan(&n)
	if n != 2 {
		t.Errorf("rows: %d", n)
	}
}

// Without the option the driver gives up at once, which is why Open sets it.
func TestPlainDriverDoesNotWait(t *testing.T) {
	file := filepath.Join(t.TempDir(), "nowait.db")
	holder, _ := sql.Open(DriverName, file)
	defer holder.Close()
	holder.SetMaxOpenConns(1)
	holder.Exec("CREATE TABLE t (a)")
	tx, _ := holder.Begin()
	tx.Exec("INSERT INTO t VALUES (1)")
	other, _ := sql.Open(DriverName, file)
	defer other.Close()
	if _, err := other.Exec("INSERT INTO t VALUES (2)"); err == nil {
		t.Skip("this version of the driver waits for locks by itself, the option is then not needed but does no harm")
	}
	tx.Rollback()
}
