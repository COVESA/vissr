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
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const MAXUINT16 = 65535 // used to indicate that conversion index is uninitialized/failed

// Conversion indices 0 and 1 are reserved for "no conversion" and "boolean". Indices of the scaling data list start at 2.
const (
	convNone    = 0
	convBoolean = 1
	convOffset  = 2
)

type ToolConversionData struct {
	Name       string
	Type       string
	Datatype   string
	Unit       string
	EnumValues string
	// Capture periods in milliseconds as defined in the domain, nil if not defined.
	NormalCapture *int
	FastCapture   *int
}

type UnitScaleElem struct {
	Unit1 string
	Unit2 string
	A     float64
	B     float64
}

type SignalMapElem struct {
	North string
	South string
}

// JoinResult summarizes a join operation.
type JoinResult struct {
	NorthDomain   string
	SouthDomain   string
	Pairs         int      // number of signal pairs that were joined
	Failed        []string // description of pairs that got conversionIndex 65535
	Skipped       []string // description of mapping entries that could not be joined at all
	ScalingFile   string
	DatamodelFile string
	// Capture periods
	NormalDefaulted int      // pairs where the vehicle signal did not define normal-capture
	FastDefaulted   int      // pairs where the vehicle signal did not define fast-capture
	NorthCapture    int      // northbound signals that define capture periods, which are ignored
	CaptureWarnings []string // suspicious capture periods
}

// loadUnitScaling reads the linear unit scaling definitions. Coefficients are: unit2 = A * unit1 + B.
func loadUnitScaling(fileName string) ([]UnitScaleElem, error) {
	data, err := os.ReadFile(fileName)
	if err != nil {
		return nil, fmt.Errorf("reading unit scaling file: %w", err)
	}
	var doc []struct {
		Unit1        string `yaml:"unit1"`
		Unit2        string `yaml:"unit2"`
		Coefficients struct {
			A float64 `yaml:"A"`
			B float64 `yaml:"B"`
		} `yaml:"coefficients"`
	}
	if err = yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", fileName, err)
	}
	list := make([]UnitScaleElem, 0, len(doc))
	for i, e := range doc {
		if e.Unit1 == "" || e.Unit2 == "" {
			return nil, fmt.Errorf("%s: entry %d lacks unit1 or unit2", fileName, i+1)
		}
		if e.Coefficients.A == 0 {
			return nil, fmt.Errorf("%s: entry %d (%s - %s) has coefficient A=0 (or A is missing)", fileName, i+1, e.Unit1, e.Unit2)
		}
		list = append(list, UnitScaleElem{e.Unit1, e.Unit2, e.Coefficients.A, e.Coefficients.B})
	}
	return list, nil
}

// readSignalMappingFile returns the northbound and southbound domain names, and the mapping.
func readSignalMappingFile(fileName string) (string, string, []SignalMapElem, error) {
	data, err := os.ReadFile(fileName)
	if err != nil {
		return "", "", nil, fmt.Errorf("reading mapping file: %w", err)
	}
	var doc struct {
		NorthBoundDomain string `yaml:"NorthBoundDomain"`
		SouthBoundDomain string `yaml:"SouthBoundDomain"`
		Mapping          []struct {
			North string `yaml:"North"`
			South string `yaml:"South"`
		} `yaml:"Mapping"`
	}
	if err = yaml.Unmarshal(data, &doc); err != nil {
		return "", "", nil, fmt.Errorf("parsing %s: %w", fileName, err)
	}
	if doc.NorthBoundDomain == "" || doc.SouthBoundDomain == "" {
		return "", "", nil, fmt.Errorf("%s must define NorthBoundDomain and SouthBoundDomain", fileName)
	}
	list := make([]SignalMapElem, 0, len(doc.Mapping))
	for i, m := range doc.Mapping {
		north, south := strings.TrimSpace(m.North), strings.TrimSpace(m.South)
		if north == "" || south == "" {
			return "", "", nil, fmt.Errorf("%s: mapping entry %d lacks North or South", fileName, i+1)
		}
		list = append(list, SignalMapElem{north, south})
	}
	return doc.NorthBoundDomain, doc.SouthBoundDomain, list, nil
}

// validateMapping drops repeated identical pairs, and fails if a signal is mapped to more than one partner.
func validateMapping(list []SignalMapElem) ([]SignalMapElem, error) {
	northPartner := make(map[string]string)
	southPartner := make(map[string]string)
	result := make([]SignalMapElem, 0, len(list))
	for _, e := range list {
		np, nok := northPartner[e.North]
		sp, sok := southPartner[e.South]
		if nok && sok && np == e.South && sp == e.North {
			continue // exact repetition of an earlier entry
		}
		if nok {
			return nil, fmt.Errorf("northbound signal %s is mapped to both %s and %s", e.North, np, e.South)
		}
		if sok {
			return nil, fmt.Errorf("southbound signal %s is mapped to both %s and %s", e.South, sp, e.North)
		}
		northPartner[e.North] = e.South
		southPartner[e.South] = e.North
		result = append(result, e)
	}
	// The feeder looks up signals by name in one list holding both domains, so names must be unique across them.
	for n := range northPartner {
		if _, ok := southPartner[n]; ok {
			return nil, fmt.Errorf("signal name %s is used in both the northbound and the southbound mapping, the feeder could not tell them apart", n)
		}
	}
	return result, nil
}

// scalingTable collects the scaling entries (enum maps and linear coefficients) referenced by conversion indices.
type scalingTable struct {
	list []string
}

func (s *scalingTable) indexOf(entry string) int {
	for i, e := range s.list {
		if e == entry {
			return i
		}
	}
	s.list = append(s.list, entry)
	return len(s.list) - 1
}

// enumScaling returns the scaling table index of the enum mapping between the two domains' allowed values.
func (s *scalingTable) enumScaling(nbdEnums string, sbdEnums string) (int, error) {
	var nbd, sbd []string
	if err := json.Unmarshal([]byte(nbdEnums), &nbd); err != nil {
		return 0, fmt.Errorf("northbound enum values are not a list: %w", err)
	}
	if err := json.Unmarshal([]byte(sbdEnums), &sbd); err != nil {
		return 0, fmt.Errorf("southbound enum values are not a list: %w", err)
	}
	if len(nbd) != len(sbd) {
		return 0, fmt.Errorf("number of enum values differ, north=%d, south=%d", len(nbd), len(sbd))
	}
	if d := firstDuplicate(nbd); d != "" {
		return 0, fmt.Errorf("northbound enum value %q is repeated", d)
	}
	if d := firstDuplicate(sbd); d != "" {
		return 0, fmt.Errorf("southbound enum value %q is repeated", d)
	}
	var sb strings.Builder
	sb.WriteByte('{')
	for i := range nbd {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(marshalJSON(nbd[i]) + ":" + marshalJSON(sbd[i]))
	}
	sb.WriteByte('}')
	return s.indexOf(sb.String()), nil
}

func firstDuplicate(values []string) string {
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		if seen[v] {
			return v
		}
		seen[v] = true
	}
	return ""
}

// linearScaling returns the scaling table index for northbound to southbound conversion: south = A * north + B.
func (s *scalingTable) linearScaling(unitScales []UnitScaleElem, nbdUnit string, sbdUnit string) (int, error) {
	for _, u := range unitScales {
		var a, b float64
		switch {
		case u.Unit1 == nbdUnit && u.Unit2 == sbdUnit:
			a, b = u.A, u.B
		case u.Unit1 == sbdUnit && u.Unit2 == nbdUnit:
			a, b = 1/u.A, -u.B/u.A // inverse function; A is non-zero (checked at load)
		default:
			continue
		}
		if math.IsInf(a, 0) || math.IsNaN(a) || math.IsInf(b, 0) || math.IsNaN(b) {
			return 0, fmt.Errorf("coefficients for %s - %s are not finite", nbdUnit, sbdUnit)
		}
		return s.indexOf("[" + formatFloat(a) + ", " + formatFloat(b) + "]"), nil
	}
	return 0, fmt.Errorf("no unit scaling defined for %s - %s", nbdUnit, sbdUnit)
}

func formatFloat(f float64) string {
	return strconv.FormatFloat(f, 'g', -1, 64)
}

// conversionIndex decides how the data of the signal pair shall be converted.
// MAXUINT16 is returned, together with a reason, if no conversion could be defined.
func (s *scalingTable) conversionIndex(unitScales []UnitScaleElem, nbd ToolConversionData, sbd ToolConversionData) (int, string) {
	switch {
	case nbd.Datatype == "boolean" && sbd.Datatype == "boolean":
		return convBoolean, ""
	case nbd.Datatype == "boolean" && sbd.EnumValues == "":
		// southbound booleans are represented by the strings "0" and "1", see README
		return convBoolean, ""
	case nbd.Datatype == "boolean" || sbd.Datatype == "boolean":
		return MAXUINT16, fmt.Sprintf("datatypes %s - %s cannot be converted", nbd.Datatype, sbd.Datatype)
	case nbd.EnumValues != "" && sbd.EnumValues != "":
		idx, err := s.enumScaling(nbd.EnumValues, sbd.EnumValues)
		if err != nil {
			return MAXUINT16, err.Error()
		}
		return idx + convOffset, ""
	case nbd.EnumValues != "":
		return MAXUINT16, "allowed values are defined for the northbound signal but not for the southbound signal"
	case nbd.Unit == sbd.Unit:
		return convNone, ""
	case nbd.Unit != "" && sbd.Unit != "":
		idx, err := s.linearScaling(unitScales, nbd.Unit, sbd.Unit)
		if err != nil {
			return MAXUINT16, err.Error()
		}
		return idx + convOffset, ""
	}
	return MAXUINT16, fmt.Sprintf("units %q - %q cannot be converted", nbd.Unit, sbd.Unit)
}

func (d *DCT) getToolData(tx *sql.Tx, tbl string, signalName string) (ToolConversionData, bool, error) {
	var data ToolConversionData
	var normal, fast sql.NullInt64
	err := tx.QueryRow(`SELECT "name", COALESCE("type",''), COALESCE("datatype",''), COALESCE("unit",''), COALESCE("enumValues",''), "normalCapture", "fastCapture" FROM `+
		quoteIdent(tbl)+` WHERE "name"=?`, signalName).Scan(&data.Name, &data.Type, &data.Datatype, &data.Unit, &data.EnumValues, &normal, &fast)
	if errors.Is(err, sql.ErrNoRows) {
		return data, false, nil
	}
	data.NormalCapture, data.FastCapture = nullToPtr(normal), nullToPtr(fast)
	return data, err == nil, err
}

// join populates the ConversionPreparation table according to the mapping file and writes the scaling and datamodel files.
func (d *DCT) join(mappingFile string, outDir string) (*JoinResult, error) {
	nbd, sbd, mapping, err := readSignalMappingFile(mappingFile)
	if err != nil {
		return nil, err
	}
	if mapping, err = validateMapping(mapping); err != nil {
		return nil, err
	}
	tableNames, err := d.getDomainTableNames()
	if err != nil {
		return nil, err
	}
	for _, name := range []string{nbd, sbd} {
		if !domainTable(tableNames, name) {
			return nil, fmt.Errorf("%s is not an existing domain. Existing domains: %s", name, getTableNameList(tableNames))
		}
	}
	if nbd == sbd {
		return nil, errors.New("northbound and southbound domain must be different")
	}
	if 2*len(mapping) >= MAXUINT16 {
		return nil, fmt.Errorf("too many mapping entries (%d), max is %d", len(mapping), MAXUINT16/2-1)
	}

	capture := d.captureDefaults()
	result := &JoinResult{NorthDomain: nbd, SouthDomain: sbd}
	var scaling scalingTable
	tx, err := d.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`DROP TABLE IF EXISTS "ConversionPreparation"`); err != nil {
		return nil, err
	}
	if _, err = tx.Exec(createConversionPreparationSQL); err != nil {
		return nil, err
	}
	stmt, err := tx.Prepare(`INSERT INTO "ConversionPreparation" (name, type, datatype, mapIndex, conversionIndex, captureMs, note) VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()
	var northNames []string
	for _, m := range mapping {
		nData, nFound, err := d.getToolData(tx, nbd, m.North)
		if err != nil {
			return nil, err
		}
		sData, sFound, err := d.getToolData(tx, sbd, m.South)
		if err != nil {
			return nil, err
		}
		if !nFound || !sFound {
			missing := m.North + " (" + nbd + ")"
			if nFound {
				missing = m.South + " (" + sbd + ")"
			} else if !sFound {
				missing += " and " + m.South + " (" + sbd + ")"
			}
			result.Skipped = append(result.Skipped, fmt.Sprintf("%s - %s: %s not found", m.North, m.South, missing))
			continue
		}
		convIdx, reason := scaling.conversionIndex(d.unitScales, nData, sData)
		if reason == "" && nData.Datatype != sData.Datatype && !(nData.Datatype == "boolean" || sData.Datatype == "boolean") {
			fmt.Fprintf(d.out, "Warning: %s - %s: datatypes differ (%s - %s)\n", m.North, m.South, nData.Datatype, sData.Datatype)
		}
		note := reason
		if reason == "" {
			note = describeConversion(convIdx, scaling.list)
		}
		if convIdx == MAXUINT16 {
			result.Failed = append(result.Failed, fmt.Sprintf("%s - %s: %s", m.North, m.South, reason))
		}
		// The capture periods are properties of the vehicle signal. Its own record gets the normal period,
		// and the record of the northbound signal gets the fast period.
		normalMs, fastMs := capture.NormalMs, capture.FastMs
		if sData.NormalCapture != nil {
			normalMs = *sData.NormalCapture
		} else {
			result.NormalDefaulted++
		}
		if sData.FastCapture != nil {
			fastMs = *sData.FastCapture
		} else {
			result.FastDefaulted++
		}
		if nData.NormalCapture != nil || nData.FastCapture != nil {
			result.NorthCapture++
		}
		if normalMs != 0 && fastMs > normalMs {
			result.CaptureWarnings = append(result.CaptureWarnings, fmt.Sprintf("%s: fast capture period %s is longer than the normal period %s",
				sData.Name, formatCapture(fastMs), formatCapture(normalMs)))
		}
		if _, err = stmt.Exec(nData.Name, nData.Type, nData.Datatype, result.Pairs, convIdx, fastMs, note); err != nil {
			return nil, err
		}
		if _, err = stmt.Exec(sData.Name, sData.Type, sData.Datatype, result.Pairs, convIdx, normalMs, note); err != nil {
			return nil, err
		}
		northNames = append(northNames, nData.Name)
		result.Pairs++
	}
	if _, err = tx.Exec(`UPDATE "InternalTool" SET nbdTableName=?, sbdTableName=? WHERE rowid=1`, nbd, sbd); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}

	result.ScalingFile = outPath(outDir, "Scaling-"+nbd+"-"+sbd+".json")
	if err = writeScalingFile(result.ScalingFile, scaling.list); err != nil {
		return nil, err
	}
	sort.Strings(northNames)
	domain, err := d.readDomain(nbd)
	if err != nil {
		return nil, err
	}
	nodes := selectNodes(domain, northNames)
	result.DatamodelFile = outPath(outDir, "Datamodel-"+nbd+"-"+sbd+".yaml")
	if err = writeYamlFile(result.DatamodelFile, nodes, true); err != nil {
		return nil, err
	}
	return result, nil
}

// selectNodes returns the nodes of the sorted domain list whose path is in the sorted name list.
func selectNodes(domain []DomainData, sortedNames []string) []DomainData {
	var nodes []DomainData
	for _, n := range domain {
		i := sort.SearchStrings(sortedNames, n.Path)
		if i < len(sortedNames) && sortedNames[i] == n.Path {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

// writeScalingFile writes the JSON array that the feeder reads. The first element, the boolean conversion, is hardcoded.
func writeScalingFile(fileName string, entries []string) error {
	all := append([]string{`{"false":"0", "true":"1"}`}, entries...)
	return writeFileAtomic(fileName, []byte(marshalJSON(all)+"\n"))
}

// describeConversion gives a short description of what a conversion index stands for.
func describeConversion(convIdx int, scalingList []string) string {
	switch {
	case convIdx == convNone:
		return "no conversion"
	case convIdx == convBoolean:
		return "boolean, false and true are 0 and 1 in the vehicle domain"
	case convIdx-convOffset >= len(scalingList):
		return "unknown"
	}
	entry := scalingList[convIdx-convOffset]
	if strings.HasPrefix(entry, "{") {
		var m map[string]string
		if json.Unmarshal([]byte(entry), &m) == nil {
			return fmt.Sprintf("enum, %d values are paired", len(m))
		}
	}
	var c []float64
	if json.Unmarshal([]byte(entry), &c) == nil && len(c) == 2 {
		return fmt.Sprintf("linear, vehicle value = %s * VSS value + %s", formatFloat(c[0]), formatFloat(c[1]))
	}
	return "unknown"
}
