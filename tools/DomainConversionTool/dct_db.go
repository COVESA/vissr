/**
* (C) 2023 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
**/

package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	_ "modernc.org/sqlite" // a pure Go driver, so DCT needs no C compiler and builds without C warnings
)

// The name of the database/sql driver, see the import above.
const sqlDriver = "sqlite"

// Tables that are not domain tables.
var otherTables []string = []string{"ConversionPreparation", "InternalTool"}

// The struct definitions are stored in the InternalTool table as documentation of the conversion file records.
const structDefGo = `// Conversion file format 2. A file starts with the header {0xFF, 0xFF, 0x00, 'C', 'V', 'T', formatVersion uint8, recordCount uint16}.
// All integers are little endian. Format 1 has no header and no CapturePeriod.
type  FeederConversionData struct {
	MapIndex uint16
	Name string // preceded by its length as uint8
	Type int8
	Datatype int8
	ConvertIndex uint16
	CapturePeriod uint16 // 0: no read requests, <15000: milliseconds, >15000: seconds after subtracting 15000
}`

const structDefC = `/* Conversion file format 2. A file starts with the header {0xFF, 0xFF, 0x00, 'C', 'V', 'T', formatVersion uint8, recordCount uint16}.
   All integers are little endian. Format 1 has no header and no capturePeriod. */
typedef struct {
	uint16 mapIndex;
	char name[MAXPATHLEN];
	int8 type;
	int8 datatype;
	uint16 ConvertIndex;
	uint16 capturePeriod; /* 0: no read requests, <15000: milliseconds, >15000: seconds after subtracting 15000 */
} FeederConversionData;`

const createConversionPreparationSQL = `CREATE TABLE "ConversionPreparation" ("id" INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT, "name" TEXT NOT NULL, "mapIndex" INTEGER, "type" TEXT, "datatype" TEXT, "conversionIndex" INTEGER, "captureMs" INTEGER, "note" TEXT)`

const createDomainTableSQL = ` ("name" TEXT NOT NULL UNIQUE,  "type" TEXT, "datatype" TEXT, "unit" TEXT NOT NULL, "enumValues" TEXT, "min" TEXT, "max" TEXT, "deflt" TEXT, "uid" TEXT, "description" TEXT, "comment" TEXT, "normalCapture" INTEGER, "fastCapture" INTEGER)`

// Columns that have been added to tables created by earlier versions of the tool.
var domainTableAddedColumns = []string{"normalCapture", "fastCapture"}

// openDB opens (and if needed initializes or upgrades) the DCT database file.
func openDB(dbFile string) (*sql.DB, error) {
	db, err := sql.Open(sqlDriver, dbFile)
	if err != nil {
		return nil, fmt.Errorf("unable to open db %s: %w", dbFile, err)
	}
	if err = db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("unable to open db %s: %w", dbFile, err)
	}
	if err = createTables(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// createTables creates the DCT bookkeeping tables if they do not exist, and adds columns that are missing
// in tables created by earlier versions of the tool. Existing data is kept.
func createTables(db *sql.DB) error {
	stmts := []string{
		strings.Replace(createConversionPreparationSQL, "CREATE TABLE", "CREATE TABLE IF NOT EXISTS", 1),
		`CREATE TABLE IF NOT EXISTS "InternalTool" ("nbdTableName" TEXT, "sbdTableName" TEXT, "structDef_Go" TEXT, "structDef_C" TEXT)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			return fmt.Errorf("creating bookkeeping tables: %w", err)
		}
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM "InternalTool"`).Scan(&count); err != nil {
		return fmt.Errorf("reading InternalTool table: %w", err)
	}
	if count == 0 {
		if _, err := db.Exec(`INSERT INTO "InternalTool" (structDef_Go, structDef_C) VALUES (?, ?)`, structDefGo, structDefC); err != nil {
			return fmt.Errorf("initializing InternalTool table: %w", err)
		}
	} else if _, err := db.Exec(`UPDATE "InternalTool" SET structDef_Go=?, structDef_C=? WHERE rowid=1`, structDefGo, structDefC); err != nil {
		return fmt.Errorf("updating InternalTool table: %w", err)
	}
	for _, c := range [][2]string{{"captureMs", "INTEGER"}, {"note", "TEXT"}} {
		if err := addColumnIfMissing(db, "ConversionPreparation", c[0], c[1]); err != nil {
			return err
		}
	}
	tables, err := listDomainTables(db)
	if err != nil {
		return err
	}
	for _, t := range tables {
		for _, c := range domainTableAddedColumns {
			if err = addColumnIfMissing(db, t, c, "INTEGER"); err != nil {
				return err
			}
		}
	}
	return nil
}

// addColumnIfMissing adds a column of the given SQL type to a table, if the table does not have it.
func addColumnIfMissing(db *sql.DB, table string, column string, sqlType string) error {
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return fmt.Errorf("reading the columns of %s: %w", table, err)
	}
	found := false
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		if name == column {
			found = true
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	if found {
		return nil
	}
	if _, err = db.Exec(`ALTER TABLE ` + quoteIdent(table) + ` ADD COLUMN ` + quoteIdent(column) + ` ` + sqlType); err != nil {
		return fmt.Errorf("upgrading table %s: %w", table, err)
	}
	return nil
}

// quoteIdent quotes an SQL identifier, e.g. a domain table name.
func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// validateDomainName checks that a name can be used both as a table name and in generated file names.
func validateDomainName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("domain name is empty")
	}
	if !domainTableName(name) {
		return fmt.Errorf("domain name %q is reserved", name)
	}
	if strings.HasPrefix(strings.ToLower(name), "sqlite_") {
		return fmt.Errorf("domain name %q is reserved by SQLite", name)
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("domain name %q must not contain path separators", name)
	}
	return nil
}

func domainTable(tableNames []string, name string) bool {
	for i := 0; i < len(tableNames); i++ {
		if tableNames[i] == name {
			return true
		}
	}
	return false
}

func getTableNameList(nameArray []string) string {
	return strings.Join(nameArray, ", ")
}

func domainTableName(tableName string) bool {
	for i := 0; i < len(otherTables); i++ {
		if strings.EqualFold(otherTables[i], tableName) {
			return false
		}
	}
	return true
}

func (d *DCT) getDomainTableNames() ([]string, error) {
	return listDomainTables(d.db)
}

type queryer interface {
	Query(query string, args ...interface{}) (*sql.Rows, error)
}

func listDomainTables(db queryer) ([]string, error) {
	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY rowid;")
	if err != nil {
		return nil, fmt.Errorf("listing domain tables: %w", err)
	}
	defer rows.Close()
	var nameArray []string
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("listing domain tables: %w", err)
		}
		if domainTableName(name) {
			nameArray = append(nameArray, name)
		}
	}
	return nameArray, rows.Err()
}

// readDomain returns all signals of a domain table, ordered by name.
func (d *DCT) readDomain(tableName string) ([]DomainData, error) {
	rows, err := d.db.Query(`SELECT name, COALESCE(type,''), COALESCE(unit,''), COALESCE(datatype,''), COALESCE(enumValues,''), ` +
		`COALESCE(min,''), COALESCE(max,''), COALESCE(deflt,''), COALESCE(uid,''), COALESCE(description,''), COALESCE(comment,''), normalCapture, fastCapture ` +
		`FROM ` + quoteIdent(tableName) + ` ORDER BY name ASC;`)
	if err != nil {
		return nil, fmt.Errorf("reading domain %s: %w", tableName, err)
	}
	defer rows.Close()
	var nodeArray []DomainData
	for rows.Next() {
		var node DomainData
		var normal, fast sql.NullInt64
		if err = rows.Scan(&node.Path, &node.Type, &node.Unit, &node.Datatype, &node.EnumValues,
			&node.Min, &node.Max, &node.Default, &node.Uid, &node.Description, &node.Comment, &normal, &fast); err != nil {
			return nil, fmt.Errorf("reading domain %s: %w", tableName, err)
		}
		node.NormalCapture, node.FastCapture = nullToPtr(normal), nullToPtr(fast)
		nodeArray = append(nodeArray, node)
	}
	return nodeArray, rows.Err()
}

// getInternalToolNames returns the northbound and southbound domain names of the latest join.
func (d *DCT) getInternalToolNames() (string, string, error) {
	var nbd, sbd string
	err := d.db.QueryRow(`SELECT COALESCE(nbdTableName,''), COALESCE(sbdTableName,'') FROM "InternalTool" WHERE rowid=1`).Scan(&nbd, &sbd)
	if err != nil {
		return "", "", fmt.Errorf("reading domain names of the latest join: %w", err)
	}
	return nbd, sbd, nil
}

func nullToPtr(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

func ptrToNull(p *int) interface{} {
	if p == nil {
		return nil
	}
	return *p
}
