/**
* (C) 2023 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
**/

package main

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// FeederConversionData is one record of the .cvt file that the feeder reads.
type FeederConversionData struct {
	MapIndex     uint16
	Name         string
	Type         int8
	Datatype     int8
	ConvertIndex uint16
	// CapturePeriod is only written in format 2. The record of a vehicle domain signal has its normal capture period,
	// and the record of the northbound signal it is paired with has the fast capture period.
	CapturePeriod uint16
}

// Versions of the conversion file format.
//
// Format 1 has no header, and consists of records
//
//	mapIndex uint16, nameLength uint8, name, type uint8, datatype uint8, convertIndex uint16
//
// Format 2 starts with a 9 byte header
//
//	0xFF 0xFF 0x00  'C' 'V' 'T'  formatVersion uint8  recordCount uint16
//
// followed by records that have the format 1 fields, and then capturePeriod uint16. All integers are little endian.
// The first three bytes of the header cannot start a record, as mapIndex 0xFFFF and an empty name do not occur,
// which makes the formats possible to tell apart. A reader must reject a version that it does not know.
const (
	cvtFormatLegacy  = 1
	cvtFormatCurrent = 2
	cvtHeaderSize    = 9
)

var cvtMagic = []byte{0xFF, 0xFF, 0x00, 'C', 'V', 'T'}

func fileExists(filename string) bool {
	info, err := os.Stat(filename)
	if err != nil {
		return false
	}
	return !info.IsDir()
}

// outPath places a generated file in outDir; an empty outDir means the current directory.
func outPath(outDir string, name string) string {
	if outDir == "" {
		return name
	}
	return filepath.Join(outDir, name)
}

// writeFileAtomic writes the complete content to a temporary file that then replaces fileName,
// so that a failure never leaves a truncated or half-updated file behind.
func writeFileAtomic(fileName string, content []byte) error {
	dir := filepath.Dir(fileName)
	tmp, err := os.CreateTemp(dir, ".dct-*.tmp")
	if err != nil {
		return fmt.Errorf("could not create %s: %w", fileName, err)
	}
	tmpName := tmp.Name()
	if _, err = tmp.Write(content); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("could not write %s: %w", fileName, err)
	}
	if err = tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("could not write %s: %w", fileName, err)
	}
	if err = os.Chmod(tmpName, 0644); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err = os.Rename(tmpName, fileName); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("could not write %s: %w", fileName, err)
	}
	return nil
}

func getTypeIndex(VSStype string) int8 {
	// The HIM Data profile node types ro and rw correspond to sensor/attribute and actuator
	// respectively, see the Profiles chapter of the VISSv3.3 Core specification.
	// ro cannot be told apart as sensor or attribute, it is mapped to sensor.
	switch VSStype {
	case "sensor", "ro":
		return 0
	case "actuator", "rw":
		return 1
	case "attribute":
		return 2
	case "not used":
		return -1 //is ok to happen
	}
	return -1
}

var datatypeIndex = map[string]int8{
	"uint8": 0, "uint16": 1, "uint32": 2, "uint64": 3,
	"int8": 4, "int16": 5, "int32": 6, "int64": 7,
	"float": 8, "float32": 8, "double": 9, "float64": 9,
	"boolean": 10, "string": 11,
	"uint8[]": 12, "uint16[]": 13, "uint32[]": 14, "uint64[]": 15,
	"int8[]": 16, "int16[]": 17, "int32[]": 18, "int64[]": 19,
	"float32[]": 20, "float64[]": 21, "boolean[]": 22, "string[]": 23,
	// aliases of the array types
	"float[]": 20, "double[]": 21,
}

func getDatatypeIndex(VSSDatatype string) int8 {
	if i, ok := datatypeIndex[VSSDatatype]; ok {
		return i
	}
	return -1
}

// createFeederFile writes the conversion instruction file for the domains of the latest join.
func (d *DCT) createFeederFile(outDir string) (string, int, []string, error) {
	format := d.cvtFormat
	if format == 0 {
		format = cvtFormatCurrent
	}
	if format != cvtFormatLegacy && format != cvtFormatCurrent {
		return "", 0, nil, fmt.Errorf("unsupported conversion file format %d, supported are %d and %d", format, cvtFormatLegacy, cvtFormatCurrent)
	}
	nbd, sbd, err := d.getInternalToolNames()
	if err != nil {
		return "", 0, nil, err
	}
	if nbd == "" || sbd == "" {
		return "", 0, nil, errors.New("no join has been done, run join before createfiles")
	}
	rows, err := d.db.Query(`SELECT name, COALESCE(type,''), COALESCE(datatype,''), conversionIndex, mapIndex, captureMs FROM "ConversionPreparation" ORDER BY name ASC;`)
	if err != nil {
		return "", 0, nil, fmt.Errorf("reading the conversion preparation table: %w", err)
	}
	defer rows.Close()
	var feederMap []FeederConversionData
	var warnings []string
	for rows.Next() {
		var e FeederConversionData
		var typ, dt string
		var captureMs sql.NullInt64
		if err = rows.Scan(&e.Name, &typ, &dt, &e.ConvertIndex, &e.MapIndex, &captureMs); err != nil {
			return "", 0, nil, err
		}
		if format >= cvtFormatCurrent {
			if !captureMs.Valid {
				return "", 0, nil, errors.New("the latest join was made by an earlier version of the tool and has no capture periods, run join again")
			}
			if e.CapturePeriod, err = encodeCapturePeriod(int(captureMs.Int64)); err != nil {
				return "", 0, nil, fmt.Errorf("%s: %w", e.Name, err)
			}
		}
		e.Type = getTypeIndex(typ)
		e.Datatype = getDatatypeIndex(dt)
		if e.Type < 0 {
			warnings = append(warnings, fmt.Sprintf("%s: unsupported signal type %q", e.Name, typ))
		}
		if e.Datatype < 0 {
			warnings = append(warnings, fmt.Sprintf("%s: unsupported datatype %q", e.Name, dt))
		}
		if e.ConvertIndex == MAXUINT16 {
			warnings = append(warnings, fmt.Sprintf("%s: conversion could not be defined (conversionIndex=65535)", e.Name))
		}
		if len(e.Name) > 255 {
			return "", 0, nil, fmt.Errorf("signal name %q is longer than the 255 bytes the file format supports", e.Name[:40]+"...")
		}
		feederMap = append(feederMap, e)
	}
	if err = rows.Err(); err != nil {
		return "", 0, nil, err
	}
	if len(feederMap) == 0 {
		return "", 0, nil, errors.New("the conversion preparation table is empty")
	}
	if len(feederMap) >= MAXUINT16 {
		return "", 0, nil, fmt.Errorf("too many signals (%d)", len(feederMap))
	}
	if err = reorderMapIndex(feederMap); err != nil {
		return "", 0, nil, err
	}
	fileName := outPath(outDir, nbd+"-"+sbd+".cvt")
	if err = writeFileAtomic(fileName, encodeFeederMap(feederMap, format)); err != nil {
		return "", 0, nil, err
	}
	return fileName, len(feederMap), warnings, nil
}

// reorderMapIndex replaces the pair id (mapIndex) of every element with the array index of its counterpart.
func reorderMapIndex(feederMap []FeederConversionData) error {
	positions := make(map[uint16][]int, len(feederMap)/2)
	for i, e := range feederMap {
		positions[e.MapIndex] = append(positions[e.MapIndex], i)
	}
	reorder := make([]uint16, len(feederMap))
	for i, e := range feederMap {
		p := positions[e.MapIndex]
		if len(p) != 2 {
			return fmt.Errorf("reordering of mapIndex is not possible, signal %s occurs in %d pairs", e.Name, len(p))
		}
		other := p[0]
		if other == i {
			other = p[1]
		}
		reorder[i] = uint16(other)
	}
	for i := range feederMap {
		feederMap[i].MapIndex = reorder[i]
	}
	return nil
}

// encodeFeederMap serializes the records. The order of the fields must be aligned with the reading order in the feeder.
func encodeFeederMap(feederMap []FeederConversionData, format int) []byte {
	var buf bytes.Buffer
	if format >= cvtFormatCurrent {
		buf.Write(cvtMagic)
		buf.WriteByte(uint8(format))
		binary.Write(&buf, binary.LittleEndian, uint16(len(feederMap)))
	}
	for _, e := range feederMap {
		binary.Write(&buf, binary.LittleEndian, e.MapIndex)
		buf.WriteByte(uint8(len(e.Name)))
		buf.WriteString(e.Name)
		buf.WriteByte(uint8(e.Type))
		buf.WriteByte(uint8(e.Datatype))
		binary.Write(&buf, binary.LittleEndian, e.ConvertIndex)
		if format >= cvtFormatCurrent {
			binary.Write(&buf, binary.LittleEndian, e.CapturePeriod)
		}
	}
	return buf.Bytes()
}

// ---- VSS YAML (datamodel) output ----

func decomposePath(path string) []string {
	segments := strings.Split(path, ".")
	branchPaths := make([]string, 0, len(segments)-1)
	for i := 1; i < len(segments); i++ {
		branchPaths = append(branchPaths, strings.Join(segments[:i], "."))
	}
	return branchPaths // all ancestors of the path, excluding the path itself
}

// writeYamlFile writes the nodes in the VSS-tools YAML syntax. If includeBranches is true, the branches
// leading to every node are generated too.
func writeYamlFile(fileName string, nodes []DomainData, includeBranches bool) error {
	var buf bytes.Buffer
	branches := make(map[string]bool)
	leafPaths := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		leafPaths[n.Path] = true
	}
	for _, n := range nodes {
		if includeBranches {
			for _, b := range decomposePath(n.Path) {
				if branches[b] || leafPaths[b] {
					continue
				}
				branches[b] = true
				if err := encodeYamlNode(&buf, b, [][2]interface{}{{"type", "branch"}, {"description", b}}); err != nil {
					return err
				}
			}
		}
		if err := encodeYamlNode(&buf, n.Path, nodeProperties(n)); err != nil {
			return err
		}
	}
	return writeFileAtomic(fileName, buf.Bytes())
}

// nodeProperties returns the properties of a node in output order. Values are either a string or a []string.
func nodeProperties(node DomainData) [][2]interface{} {
	var props [][2]interface{}
	add := func(k string, v interface{}) { props = append(props, [2]interface{}{k, v}) }
	if node.Type != "" {
		add("type", node.Type)
	}
	if node.Datatype != "" {
		datatype := node.Datatype
		if datatype == "state_encoded" {
			datatype = "string"
		}
		add("datatype", datatype)
	}
	if node.Min != "" {
		add("min", scalarNumber(node.Min))
	}
	if node.Max != "" {
		add("max", scalarNumber(node.Max))
	}
	if node.Unit != "" {
		add("unit", node.Unit)
	}
	if node.Default != "" {
		if strings.HasPrefix(node.Default, "[") {
			elems := extractJsonData(node.Default)
			if strings.HasPrefix(node.Datatype, "string") || node.Datatype == "state_encoded" {
				add("default", elems)
			} else {
				add("default", typedList(elems)) // numbers and booleans must not be quoted
			}
		} else {
			add("default", scalarDefault(node.Default, node.Datatype))
		}
	}
	if node.Uid != "" {
		add("uuid", node.Uid)
	}
	if node.EnumValues != "" && node.Datatype != "boolean" {
		add("allowed", extractJsonData(node.EnumValues))
	}
	if node.Description != "" {
		add("description", node.Description)
	} else {
		add("description", node.Path) // mandatory property in VSS-Tools
	}
	if node.Comment != "" {
		add("comment", node.Comment)
	}
	return props
}

// numberValue marks a scalar that shall be written as an unquoted YAML number.
type numberValue string

func scalarNumber(s string) interface{} { return numberValue(s) }

// typedList marks a list whose elements shall be written as unquoted YAML numbers or booleans.
type typedList []string

// scalarDefault keeps booleans and numbers unquoted when the datatype is not a string.
func scalarDefault(value string, datatype string) interface{} {
	if datatype == "string" || datatype == "state_encoded" {
		return value
	}
	if datatype == "boolean" {
		return numberValue(strings.ToLower(value))
	}
	return numberValue(value)
}

func encodeYamlNode(buf *bytes.Buffer, path string, props [][2]interface{}) error {
	str := func(s string) *yaml.Node {
		n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
		if yaml11Special(s) {
			n.Style = yaml.SingleQuotedStyle
		}
		return n
	}
	body := &yaml.Node{Kind: yaml.MappingNode}
	for _, p := range props {
		var val *yaml.Node
		switch v := p[1].(type) {
		case string:
			val = str(v)
			if strings.Contains(v, "\n") {
				val.Style = yaml.LiteralStyle
			}
		case numberValue:
			val = &yaml.Node{Kind: yaml.ScalarNode, Value: string(v)}
			if !looksPlain(string(v)) {
				val.Tag = "!!str"
			}
		case typedList:
			val = &yaml.Node{Kind: yaml.SequenceNode}
			for _, e := range v {
				n := &yaml.Node{Kind: yaml.ScalarNode, Value: strings.ToLower(e)}
				if !looksPlain(n.Value) {
					n.Value, n.Tag = e, "!!str"
				}
				val.Content = append(val.Content, n)
			}
		case []string:
			val = &yaml.Node{Kind: yaml.SequenceNode}
			for _, e := range v {
				n := str(e)
				n.Style = yaml.SingleQuotedStyle // enum values are always quoted, as numbers and YES/NO/ON/OFF could be misread
				val.Content = append(val.Content, n)
			}
		}
		body.Content = append(body.Content, str(p[0].(string)), val)
	}
	root := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{str(path), body}}
	enc := yaml.NewEncoder(buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	buf.WriteString("\n")
	return nil
}

// yaml11Special reports whether a plain string would be read as a boolean or null by a YAML 1.1 parser,
// which is what vss-tools uses. yaml.v3 only quotes the YAML 1.2 forms.
func yaml11Special(s string) bool {
	switch strings.ToLower(s) {
	case "y", "n", "yes", "no", "on", "off", "true", "false", "null", "~":
		return true
	}
	return false
}

// looksPlain reports whether the value is a YAML number or boolean literal that is safe to leave unquoted.
func looksPlain(s string) bool {
	if s == "true" || s == "false" {
		return true
	}
	var n yaml.Node
	if err := yaml.Unmarshal([]byte(s), &n); err != nil || len(n.Content) != 1 {
		return false
	}
	t := n.Content[0].Tag
	return t == "!!int" || t == "!!float" || t == "!!bool"
}

// extractJsonData returns the values of a JSON array of strings, or the sorted keys of a legacy JSON object.
func extractJsonData(jsonLiteral string) []string {
	if len(jsonLiteral) == 0 {
		return nil
	}
	if jsonLiteral[0] == '[' {
		var jsonArray []string
		if err := json.Unmarshal([]byte(jsonLiteral), &jsonArray); err != nil {
			return nil
		}
		return jsonArray
	}
	var jsonMap map[string]interface{}
	if err := json.Unmarshal([]byte(jsonLiteral), &jsonMap); err != nil {
		return nil
	}
	valueArray := make([]string, 0, len(jsonMap))
	for k, v := range jsonMap {
		if _, ok := v.(string); ok {
			valueArray = append(valueArray, k) // key holds the VSS enum value
		}
	}
	sort.Strings(valueArray)
	return valueArray
}
