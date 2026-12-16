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

	_ "github.com/mattn/go-sqlite3"
)

// Tables that are not domain tables.
var otherTables []string = []string{"ConversionPreparation", "InternalTool"}

const structDefGo = `type  FeederConversionData struct {
	MapIndex uint16
	Name string
	Type int8
	Datatype int8
	ConvertIndex uint16
}`

const structDefC = `typedef struct {
	uint16 mapIndex;
	char name[MAXPATHLEN];
	int8 type;
	int8 datatype;
	uint16 ConvertIndex;
} FeederConversionData;`

const createConversionPreparationSQL = `CREATE TABLE "ConversionPreparation" ("id" INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT, "name" TEXT NOT NULL, "mapIndex" INTEGER, "type" TEXT, "datatype" TEXT, "conversionIndex" INTEGER)`

// openDB opens (and if needed initializes) the DCT database file.
func openDB(dbFile string) (*sql.DB, error) {
	db, err := sql.Open("sqlite3", dbFile)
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

// createTables creates the DCT bookkeeping tables if they do not exist.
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
	rows, err := d.db.Query("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY rowid;")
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

func (d *DCT) createDomainTable(tableName string) error {
	_, err := d.db.Exec(`CREATE TABLE ` + quoteIdent(tableName) + ` ("name" TEXT NOT NULL UNIQUE,  "type" TEXT, "datatype" TEXT, "unit" TEXT NOT NULL, "enumValues" TEXT, "min" TEXT, "max" TEXT, "deflt" TEXT, "uid" TEXT, "description" TEXT, "comment" TEXT)`)
	if err != nil {
		return fmt.Errorf("creating table %s: %w", tableName, err)
	}
	return nil
}

// readDomain returns all signals of a domain table, ordered by name.
func (d *DCT) readDomain(tableName string) ([]DomainData, error) {
	rows, err := d.db.Query(`SELECT name, COALESCE(type,''), COALESCE(unit,''), COALESCE(datatype,''), COALESCE(enumValues,''), ` +
		`COALESCE(min,''), COALESCE(max,''), COALESCE(deflt,''), COALESCE(uid,''), COALESCE(description,''), COALESCE(comment,'') ` +
		`FROM ` + quoteIdent(tableName) + ` ORDER BY name ASC;`)
	if err != nil {
		return nil, fmt.Errorf("reading domain %s: %w", tableName, err)
	}
	defer rows.Close()
	var nodeArray []DomainData
	for rows.Next() {
		var node DomainData
		if err = rows.Scan(&node.Path, &node.Type, &node.Unit, &node.Datatype, &node.EnumValues,
			&node.Min, &node.Max, &node.Default, &node.Uid, &node.Description, &node.Comment); err != nil {
			return nil, fmt.Errorf("reading domain %s: %w", tableName, err)
		}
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
