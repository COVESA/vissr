/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
**/

package main

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// DomainSummary describes an imported domain.
type DomainSummary struct {
	Name    string `json:"name"`
	Signals int    `json:"signals"`
	// Number of signals that define capture periods. Only relevant for a vehicle domain.
	WithCapture int `json:"withCapture"`
}

func (d *DCT) domainSummaries() ([]DomainSummary, error) {
	names, err := d.getDomainTableNames()
	if err != nil {
		return nil, err
	}
	list := make([]DomainSummary, 0, len(names))
	for _, n := range names {
		s := DomainSummary{Name: n}
		err = d.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(normalCapture IS NOT NULL OR fastCapture IS NOT NULL), 0) FROM `+quoteIdent(n)).Scan(&s.Signals, &s.WithCapture)
		if err != nil {
			return nil, fmt.Errorf("reading domain %s: %w", n, err)
		}
		list = append(list, s)
	}
	return list, nil
}

// SignalPage is a page of signals of a domain.
type SignalPage struct {
	Total   int          `json:"total"` // number of signals matching the filter
	Offset  int          `json:"offset"`
	Signals []DomainData `json:"signals"`
}

// listSignals returns a page of the signals of a domain whose name or description contains the filter text.
func (d *DCT) listSignals(domain string, filter string, offset int, limit int) (*SignalPage, error) {
	names, err := d.getDomainTableNames()
	if err != nil {
		return nil, err
	}
	if !domainTable(names, domain) {
		return nil, fmt.Errorf("%s is not an existing domain", domain)
	}
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	where, args := "", []interface{}{}
	if filter != "" {
		like := "%" + escapeLike(filter) + "%"
		where = ` WHERE name LIKE ? ESCAPE '\' OR COALESCE(description,'') LIKE ? ESCAPE '\' OR COALESCE(unit,'') LIKE ? ESCAPE '\'`
		args = append(args, like, like, like)
	}
	page := &SignalPage{Offset: offset, Signals: []DomainData{}}
	if err = d.db.QueryRow(`SELECT COUNT(*) FROM `+quoteIdent(domain)+where, args...).Scan(&page.Total); err != nil {
		return nil, err
	}
	rows, err := d.db.Query(`SELECT name, COALESCE(type,''), COALESCE(unit,''), COALESCE(datatype,''), COALESCE(enumValues,''), `+
		`COALESCE(min,''), COALESCE(max,''), COALESCE(deflt,''), COALESCE(uid,''), COALESCE(description,''), COALESCE(comment,''), normalCapture, fastCapture `+
		`FROM `+quoteIdent(domain)+where+` ORDER BY name ASC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n DomainData
		var normal, fast sql.NullInt64
		if err = rows.Scan(&n.Path, &n.Type, &n.Unit, &n.Datatype, &n.EnumValues, &n.Min, &n.Max, &n.Default, &n.Uid, &n.Description, &n.Comment, &normal, &fast); err != nil {
			return nil, err
		}
		n.NormalCapture, n.FastCapture = nullToPtr(normal), nullToPtr(fast)
		page.Signals = append(page.Signals, n)
	}
	return page, rows.Err()
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// PairInfo is one joined signal pair.
type PairInfo struct {
	North        string `json:"north"`
	South        string `json:"south"`
	Datatype     string `json:"datatype"`
	Type         string `json:"type"`
	Conversion   string `json:"conversion"`   // none, boolean, enum, linear or failed
	ConvertIndex int    `json:"convertIndex"` // 65535 for a failed conversion
	Note         string `json:"note"`
	NormalMs     *int   `json:"normalMs"`
	FastMs       *int   `json:"fastMs"`
}

// PairPage is a page of the pairs of the latest join.
type PairPage struct {
	NorthDomain string     `json:"northDomain"`
	SouthDomain string     `json:"southDomain"`
	Total       int        `json:"total"`
	Failed      int        `json:"failed"`
	Pairs       []PairInfo `json:"pairs"`
}

// listPairs returns the pairs of the latest join. onlyFailed restricts it to the pairs without a conversion.
// The names of the domains of the join are in the result also if there are no pairs.
func (d *DCT) listPairs(filter string, onlyFailed bool, offset int, limit int) (*PairPage, error) {
	nbd, sbd, err := d.getInternalToolNames()
	if err != nil {
		return nil, err
	}
	page := &PairPage{NorthDomain: nbd, SouthDomain: sbd, Pairs: []PairInfo{}}
	if nbd == "" {
		return page, nil
	}
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	// join writes the northbound record of a pair before the southbound record, so it has the lower id.
	base := `FROM "ConversionPreparation" n JOIN "ConversionPreparation" s ON s.mapIndex = n.mapIndex AND s.id > n.id WHERE 1=1`
	where := ""
	args := []interface{}{}
	if onlyFailed {
		where += ` AND n.conversionIndex = 65535`
	}
	if filter != "" {
		like := "%" + escapeLike(filter) + "%"
		where += ` AND (n.name LIKE ? ESCAPE '\' OR s.name LIKE ? ESCAPE '\')`
		args = append(args, like, like)
	}
	if err = d.db.QueryRow(`SELECT COUNT(*) `+base+where, args...).Scan(&page.Total); err != nil {
		return nil, err
	}
	if err = d.db.QueryRow(`SELECT COUNT(*) ` + base + ` AND n.conversionIndex = 65535`).Scan(&page.Failed); err != nil {
		return nil, err
	}
	rows, err := d.db.Query(`SELECT n.name, s.name, COALESCE(n.datatype,''), COALESCE(n.type,''), n.conversionIndex, COALESCE(n.note,''), n.captureMs, s.captureMs `+
		base+where+` ORDER BY n.id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p PairInfo
		var fast, normal sql.NullInt64
		if err = rows.Scan(&p.North, &p.South, &p.Datatype, &p.Type, &p.ConvertIndex, &p.Note, &fast, &normal); err != nil {
			return nil, err
		}
		p.FastMs, p.NormalMs = nullToPtr(fast), nullToPtr(normal)
		p.Conversion = conversionKind(p.ConvertIndex, p.Note)
		page.Pairs = append(page.Pairs, p)
	}
	return page, rows.Err()
}

func conversionKind(convIdx int, note string) string {
	switch {
	case convIdx == MAXUINT16:
		return "failed"
	case convIdx == convNone:
		return "none"
	case convIdx == convBoolean:
		return "boolean"
	case strings.HasPrefix(note, "enum"):
		return "enum"
	case strings.HasPrefix(note, "linear"):
		return "linear"
	}
	return "scaled"
}

// ---- recognising the files of the user ----

// FileInfo tells what DCT can find out about a file by reading it.
type FileInfo struct {
	Path    string `json:"path"`
	Kind    string `json:"kind"` // domain, mapping, unitscaling, cvt, scaling, datamodel, yaml, other
	Domain  string `json:"domain,omitempty"`
	North   string `json:"north,omitempty"`
	South   string `json:"south,omitempty"`
	Signals int    `json:"signals,omitempty"` // signals of a domain file, pairs of a mapping file
	Capture int    `json:"capture,omitempty"` // signals of a domain file that define capture periods
	Format  int    `json:"format,omitempty"`  // of a cvt file
	Error   string `json:"error,omitempty"`
}

const maxInspectBytes = 64 << 20

// inspectFile finds out what kind of file path is. It only reads the file.
func inspectFile(path string) FileInfo {
	info := FileInfo{Path: path, Kind: "other"}
	st, err := os.Stat(path)
	if err != nil {
		info.Error = err.Error()
		return info
	}
	if st.IsDir() {
		info.Kind = "directory"
		return info
	}
	if st.Size() > maxInspectBytes {
		return info
	}
	b, err := os.ReadFile(path)
	if err != nil {
		info.Error = err.Error()
		return info
	}
	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".cvt"):
		info.Kind = "cvt"
		if f, err := decodeCvt(b); err != nil {
			info.Error = err.Error()
		} else {
			info.Format, info.Signals = f.Format, len(f.Records)
		}
		return info
	case strings.HasSuffix(lower, ".json"):
		if strings.HasPrefix(strings.ToLower(baseName(path)), "scaling-") {
			info.Kind = "scaling"
		}
		return info
	case !strings.HasSuffix(lower, ".yaml") && !strings.HasSuffix(lower, ".yml"):
		return info
	}
	info.Kind = "yaml"
	var doc yaml.Node
	if err = yaml.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &doc); err != nil {
		info.Error = "not valid YAML: " + firstLine(err.Error())
		return info
	}
	if len(doc.Content) == 0 {
		return info
	}
	switch root := doc.Content[0]; root.Kind {
	case yaml.SequenceNode:
		if isUnitScaling(root) {
			info.Kind = "unitscaling"
			info.Signals = len(root.Content)
		}
	case yaml.MappingNode:
		describeMappingFile(&info, &doc)
	}
	return info
}

func isUnitScaling(seq *yaml.Node) bool {
	if len(seq.Content) == 0 {
		return false
	}
	for _, e := range seq.Content {
		if e.Kind != yaml.MappingNode {
			return false
		}
		found := false
		for i := 0; i+1 < len(e.Content); i += 2 {
			if e.Content[i].Value == "unit1" {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func describeMappingFile(info *FileInfo, doc *yaml.Node) {
	root := doc.Content[0]
	var mapping *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		switch root.Content[i].Value {
		case "NorthBoundDomain":
			info.North = root.Content[i+1].Value
		case "SouthBoundDomain":
			info.South = root.Content[i+1].Value
		case "Mapping":
			mapping = root.Content[i+1]
		}
	}
	if info.North != "" || info.South != "" || mapping != nil {
		info.Kind = "mapping"
		if mapping != nil {
			info.Signals = len(mapping.Content)
		}
		return
	}
	domain, signals, _, err := parseDomainDoc(doc, discardWriter{})
	if err != nil {
		info.Error = firstLine(err.Error())
		return
	}
	if domain != "" || len(signals) > 0 {
		info.Kind, info.Domain, info.Signals = "domain", domain, len(signals)
		for _, s := range signals {
			if s.NormalCapture != nil || s.FastCapture != nil {
				info.Capture++
			}
		}
	}
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func baseName(path string) string {
	path = strings.ReplaceAll(path, "\\", "/")
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		return path[i+1:]
	}
	return path
}

// MappingPreview is what a join of a mapping file would find, without changing anything.
type MappingPreview struct {
	North    string   `json:"north"`
	South    string   `json:"south"`
	Pairs    int      `json:"pairs"`
	Missing  []string `json:"missing"`  // signals of the mapping that are not in the imported domains
	Problems []string `json:"problems"` // errors that make the join fail
}

const maxPreviewMessages = 50

// previewMapping reads a mapping file and compares it with the imported domains.
func (d *DCT) previewMapping(file string) (*MappingPreview, error) {
	nbd, sbd, list, err := readSignalMappingFile(file)
	if err != nil {
		return nil, err
	}
	p := &MappingPreview{North: nbd, South: sbd, Missing: []string{}, Problems: []string{}}
	list, err = validateMapping(list)
	if err != nil {
		p.Problems = append(p.Problems, err.Error())
	}
	p.Pairs = len(list)
	names, err := d.getDomainTableNames()
	if err != nil {
		return nil, err
	}
	for _, n := range []string{nbd, sbd} {
		if !domainTable(names, n) {
			p.Problems = append(p.Problems, fmt.Sprintf("the domain %s has not been imported", n))
		}
	}
	if nbd == sbd {
		p.Problems = append(p.Problems, "northbound and southbound domain must be different")
	}
	if len(p.Problems) > 0 && (!domainTable(names, nbd) || !domainTable(names, sbd)) {
		return p, nil
	}
	missing := 0
	for _, m := range list {
		for _, c := range []struct{ domain, name string }{{nbd, m.North}, {sbd, m.South}} {
			var one int
			err = d.db.QueryRow(`SELECT 1 FROM `+quoteIdent(c.domain)+` WHERE name=?`, c.name).Scan(&one)
			if errors.Is(err, sql.ErrNoRows) {
				missing++
				if len(p.Missing) < maxPreviewMessages {
					p.Missing = append(p.Missing, fmt.Sprintf("%s (%s)", c.name, c.domain))
				}
			} else if err != nil {
				return nil, err
			}
		}
	}
	if missing > len(p.Missing) {
		p.Missing = append(p.Missing, fmt.Sprintf("and %d more", missing-len(p.Missing)))
	}
	return p, nil
}
