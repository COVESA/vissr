/**
* (C) 2026 Matt Jones
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
* Tests for the Domain Conversion Tool: unit tests of the pure functions, and regression tests that run
* the import, join and createfiles tasks against a temporary database.
**/
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// ---- helpers ----

// workspace is a temporary directory with a DCT instance using a database in it.
type workspace struct {
	t   *testing.T
	dir string
	d   *DCT
	out bytes.Buffer
}

func newWorkspace(t *testing.T) *workspace {
	t.Helper()
	w := &workspace{t: t, dir: t.TempDir()}
	db, err := openDB(filepath.Join(w.dir, "DCT.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	w.d = &DCT{db: db, out: &w.out}
	scales, err := loadUnitScaling("UnitScaling.yaml")
	if err != nil {
		t.Fatal(err)
	}
	w.d.unitScales = scales
	return w
}

func (w *workspace) write(name, content string) string {
	w.t.Helper()
	p := filepath.Join(w.dir, name)
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (w *workspace) read(name string) []byte {
	w.t.Helper()
	b, err := os.ReadFile(filepath.Join(w.dir, name))
	if err != nil {
		w.t.Fatal(err)
	}
	return b
}

func (w *workspace) importYaml(name, content string) *ImportResult {
	w.t.Helper()
	res, err := w.d.importFile(w.write(name, content), "")
	if err != nil {
		w.t.Fatalf("import %s: %v", name, err)
	}
	return res
}

func (w *workspace) join(mapping string) (*JoinResult, error) {
	return w.d.join(w.write("map.yaml", mapping), w.dir)
}

// cvtRecord is a parsed record of the .cvt file.
type cvtRecord struct {
	MapIndex uint16
	Name     string
	Type     uint8
	Datatype uint8
	Convert  uint16
	Capture  uint16 // only in format 2
}

// parseCvtFormat is a reference reader written independently of the encoder, in the way a feeder would read the file
// (little endian, see feeder readElement). It returns the format version and the records.
func parseCvtFormat(t *testing.T, b []byte) (int, []cvtRecord) {
	t.Helper()
	format := 1
	count := -1
	p := 0
	if len(b) >= 3 && b[0] == 0xFF && b[1] == 0xFF && b[2] == 0x00 {
		if len(b) < cvtHeaderSize || string(b[3:6]) != "CVT" {
			t.Fatalf("bad header %v", b[:min(len(b), cvtHeaderSize)])
		}
		format = int(b[6])
		count = int(binary.LittleEndian.Uint16(b[7:]))
		p = cvtHeaderSize
	}
	var recs []cvtRecord
	for p < len(b) {
		if p+3 > len(b) {
			t.Fatalf("truncated record at %d", p)
		}
		var r cvtRecord
		r.MapIndex = binary.LittleEndian.Uint16(b[p:])
		n := int(b[p+2])
		p += 3
		fixed := 4
		if format >= 2 {
			fixed = 6
		}
		if p+n+fixed > len(b) {
			t.Fatalf("truncated record at %d", p)
		}
		r.Name = string(b[p : p+n])
		p += n
		r.Type, r.Datatype = b[p], b[p+1]
		r.Convert = binary.LittleEndian.Uint16(b[p+2:])
		if format >= 2 {
			r.Capture = binary.LittleEndian.Uint16(b[p+4:])
		}
		p += fixed
		recs = append(recs, r)
	}
	if count >= 0 && count != len(recs) {
		t.Fatalf("header says %d records, file has %d", count, len(recs))
	}
	return format, recs
}

func parseCvt(t *testing.T, b []byte) []cvtRecord {
	t.Helper()
	_, recs := parseCvtFormat(t, b)
	return recs
}

const northSimple = `Domain: N

A.T1:
  datatype: float
  type: sensor
  unit: Fahrenheit

A.T2:
  datatype: float
  type: sensor
  unit: Fahrenheit

A.Bool:
  datatype: boolean
  type: actuator
`

const southSimple = `Domain: S

T1:
  datatype: float
  type: sensor
  unit: Celsius

T2:
  datatype: float
  type: sensor
  unit: Celsius

Bool:
  datatype: boolean
  type: actuator
`

func scalingEntries(t *testing.T, b []byte) []string {
	t.Helper()
	var entries []string
	if err := json.Unmarshal(b, &entries); err != nil {
		t.Fatalf("scaling file is not valid JSON: %v\n%s", err, b)
	}
	return entries
}

// ---- pure functions ----

func TestFileExists(t *testing.T) {
	f := filepath.Join(t.TempDir(), "x.txt")
	if fileExists(f) {
		t.Error("missing file reported as existing")
	}
	os.WriteFile(f, nil, 0644)
	if !fileExists(f) {
		t.Error("existing file not found")
	}
	if fileExists(filepath.Dir(f)) {
		t.Error("a directory is not a file")
	}
}

func TestDomainTableHelpers(t *testing.T) {
	tables := []string{"Alpha", "Beta"}
	if !domainTable(tables, "Beta") || domainTable(tables, "Delta") || domainTable(nil, "X") {
		t.Error("domainTable gives wrong result")
	}
	if got := getTableNameList([]string{"A", "B", "C"}); got != "A, B, C" {
		t.Errorf("got %q", got)
	}
	if got := getTableNameList(nil); got != "" {
		t.Errorf("got %q", got)
	}
	for _, n := range otherTables {
		if domainTableName(n) || domainTableName(strings.ToLower(n)) {
			t.Errorf("%s must not be a domain table name", n)
		}
	}
	if !domainTableName("MyDomain") {
		t.Error("MyDomain is a valid domain name")
	}
}

func TestValidateDomainName(t *testing.T) {
	for _, bad := range []string{"", "  ", "InternalTool", "conversionpreparation", "sqlite_master", "a/b", `a\b`} {
		if validateDomainName(bad) == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
	for _, ok := range []string{"VSSv6.1", "CAN-v0.1", "my domain"} {
		if err := validateDomainName(ok); err != nil {
			t.Errorf("%q must be accepted: %v", ok, err)
		}
	}
}

func TestGetTypeIndex(t *testing.T) {
	cases := map[string]int8{"sensor": 0, "ro": 0, "actuator": 1, "rw": 1, "attribute": 2, "not used": -1, "branch": -1}
	for in, want := range cases {
		if got := getTypeIndex(in); got != want {
			t.Errorf("getTypeIndex(%q)=%d, want %d", in, got, want)
		}
	}
}

func TestGetDatatypeIndex(t *testing.T) {
	cases := map[string]int8{"uint8": 0, "int64": 7, "float": 8, "float32": 8, "double": 9, "boolean": 10, "string": 11,
		"uint8[]": 12, "float32[]": 20, "float[]": 20, "double[]": 21, "string[]": 23, "blob": -1, "state_encoded": -1}
	for in, want := range cases {
		if got := getDatatypeIndex(in); got != want {
			t.Errorf("getDatatypeIndex(%q)=%d, want %d", in, got, want)
		}
	}
}

// Regression: decomposePath returned the full path of the signal as the last "branch".
func TestDecomposePath(t *testing.T) {
	got := decomposePath("Vehicle.Body.Lights")
	if strings.Join(got, "|") != "Vehicle|Vehicle.Body" {
		t.Errorf("got %v, want [Vehicle Vehicle.Body]", got)
	}
	if got := decomposePath("Single"); len(got) != 0 {
		t.Errorf("a path without dots has no branches, got %v", got)
	}
}

func TestExtractJsonData(t *testing.T) {
	if extractJsonData("") != nil || extractJsonData("not json") != nil || extractJsonData(`["a"`) != nil {
		t.Error("expected nil for empty or invalid input")
	}
	if got := extractJsonData(`["LOW","HIGH"]`); strings.Join(got, ",") != "LOW,HIGH" {
		t.Errorf("got %v", got)
	}
	if got := extractJsonData(`{"ON":"1","OFF":"0"}`); strings.Join(got, ",") != "OFF,ON" {
		t.Errorf("object keys must be returned sorted, got %v", got)
	}
}

func TestEncodeFeederMapLayout(t *testing.T) {
	rec := []FeederConversionData{{MapIndex: 0x0102, Name: "ab", Type: 1, Datatype: 10, ConvertIndex: 0x0304, CapturePeriod: 0x0506}}
	want1 := []byte{0x02, 0x01, 2, 'a', 'b', 1, 10, 0x04, 0x03}
	if b := encodeFeederMap(rec, cvtFormatLegacy); !bytes.Equal(b, want1) {
		t.Errorf("format 1: got %v, want %v", b, want1)
	}
	want2 := append([]byte{0xFF, 0xFF, 0x00, 'C', 'V', 'T', 2, 1, 0}, 0x02, 0x01, 2, 'a', 'b', 1, 10, 0x04, 0x03, 0x06, 0x05)
	if b := encodeFeederMap(rec, cvtFormatCurrent); !bytes.Equal(b, want2) {
		t.Errorf("format 2: got %v, want %v", b, want2)
	}
}
func TestReorderMapIndex(t *testing.T) {
	fm := []FeederConversionData{{MapIndex: 1, Name: "a"}, {MapIndex: 0, Name: "b"}, {MapIndex: 0, Name: "c"}, {MapIndex: 1, Name: "d"}}
	if err := reorderMapIndex(fm); err != nil {
		t.Fatal(err)
	}
	got := []uint16{fm[0].MapIndex, fm[1].MapIndex, fm[2].MapIndex, fm[3].MapIndex}
	want := []uint16{3, 2, 1, 0}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	// Regression: a lonely element used to be reported but the file was still written.
	if err := reorderMapIndex([]FeederConversionData{{MapIndex: 0, Name: "x"}}); err == nil {
		t.Error("expected error for element without counterpart")
	}
	if err := reorderMapIndex([]FeederConversionData{{MapIndex: 0, Name: "x"}, {MapIndex: 0, Name: "y"}, {MapIndex: 0, Name: "z"}}); err == nil {
		t.Error("expected error for a map index occurring three times")
	}
}

func TestValidateMapping(t *testing.T) {
	ok, err := validateMapping([]SignalMapElem{{"A", "a"}, {"B", "b"}, {"A", "a"}})
	if err != nil || len(ok) != 2 {
		t.Errorf("repeated identical pair must be dropped, got %v %v", ok, err)
	}
	for name, list := range map[string][]SignalMapElem{
		"north twice":         {{"A", "a"}, {"A", "b"}},
		"south twice":         {{"A", "a"}, {"B", "a"}},
		"name on both sides":  {{"A", "a"}, {"a", "b"}},
		"same name in a pair": {{"A", "A"}},
	} {
		if _, err := validateMapping(list); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

// ---- scaling ----

func TestLinearScalingNotInvertedTwice(t *testing.T) {
	// Regression: the inverted coefficients were stored back in the shared list,
	// so the second use of the same unit pair got the non-inverted coefficients.
	scales := []UnitScaleElem{{"Celsius", "Fahrenheit", 1.8, 32}}
	var st scalingTable
	i1, err := st.linearScaling(scales, "Fahrenheit", "Celsius")
	if err != nil {
		t.Fatal(err)
	}
	i2, err := st.linearScaling(scales, "Fahrenheit", "Celsius")
	if err != nil {
		t.Fatal(err)
	}
	if i1 != i2 || len(st.list) != 1 {
		t.Fatalf("both uses must give the same entry, got %d and %d, list=%v", i1, i2, st.list)
	}
	var coeff []float64
	json.Unmarshal([]byte(st.list[0]), &coeff)
	if len(coeff) != 2 || abs(coeff[0]-1/1.8) > 1e-12 || abs(coeff[1]+32/1.8) > 1e-12 {
		t.Errorf("wrong inverted coefficients %v", coeff)
	}
	if scales[0].A != 1.8 || scales[0].B != 32 {
		t.Error("the unit scale list must not be modified")
	}
	// the forward direction is a different entry
	i3, _ := st.linearScaling(scales, "Celsius", "Fahrenheit")
	if i3 == i1 {
		t.Error("forward and inverse conversion must not share an entry")
	}
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func TestLinearScalingFullPrecision(t *testing.T) {
	var st scalingTable
	if _, err := st.linearScaling([]UnitScaleElem{{"a", "b", 0.6213712, 0}}, "b", "a"); err != nil {
		t.Fatal(err)
	}
	var coeff []float64
	json.Unmarshal([]byte(st.list[0]), &coeff)
	if coeff[0]*0.6213712 < 1-1e-12 || coeff[0]*0.6213712 > 1+1e-12 {
		t.Errorf("inverse is not precise: %v", coeff)
	}
}

func TestLinearScalingUnknownUnits(t *testing.T) {
	var st scalingTable
	if _, err := st.linearScaling(nil, "m", "km"); err == nil {
		t.Error("expected error for unknown unit pair")
	}
}

func TestEnumScaling(t *testing.T) {
	var st scalingTable
	i, err := st.enumScaling(`["ON","OFF"]`, `["1","0"]`)
	if err != nil || i != 0 {
		t.Fatalf("got %d, %v", i, err)
	}
	if st.list[0] != `{"ON":"1", "OFF":"0"}` {
		t.Errorf("got %s", st.list[0])
	}
	if j, _ := st.enumScaling(`["ON","OFF"]`, `["1","0"]`); j != 0 || len(st.list) != 1 {
		t.Error("identical mappings must share the entry")
	}
	// values that need JSON escaping must produce valid JSON
	if _, err = st.enumScaling(`["a\\b","c\"d"]`, `["x","y"]`); err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err = json.Unmarshal([]byte(st.list[1]), &m); err != nil || m[`a\b`] != "x" || m[`c"d`] != "y" {
		t.Errorf("invalid JSON %s: %v", st.list[1], err)
	}
	for name, c := range map[string][2]string{
		"length differs":   {`["A"]`, `["a","b"]`},
		"north repeats":    {`["A","A"]`, `["a","b"]`},
		"south repeats":    {`["A","B"]`, `["a","a"]`},
		"bad north":        {`{`, `["a"]`},
		"south not a list": {`["a"]`, `"x"`},
	} {
		if _, err := st.enumScaling(c[0], c[1]); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestConversionIndex(t *testing.T) {
	var st scalingTable
	scales := []UnitScaleElem{{"Celsius", "Fahrenheit", 1.8, 32}}
	sig := func(dt, unit, enum string) ToolConversionData {
		return ToolConversionData{Datatype: dt, Unit: unit, EnumValues: enum}
	}
	cases := []struct {
		name     string
		n, s     ToolConversionData
		want     int
		wantFail bool
	}{
		{"boolean", sig("boolean", "", ""), sig("boolean", "", ""), convBoolean, false},
		{"boolean to 0/1 string", sig("boolean", "", ""), sig("string", "", ""), convBoolean, false},
		{"boolean to uint8", sig("boolean", "", ""), sig("uint8", "", ""), convBoolean, false},
		{"no conversion", sig("uint8", "m", ""), sig("uint8", "m", ""), convNone, false},
		{"no units", sig("string", "", ""), sig("string", "", ""), convNone, false},
		{"enum", sig("string", "", `["A","B"]`), sig("string", "", `["1","2"]`), 0 + convOffset, false},
		{"linear", sig("float", "Celsius", ""), sig("float", "Fahrenheit", ""), 1 + convOffset, false},
		{"unknown units", sig("float", "m", ""), sig("float", "km", ""), MAXUINT16, true},
		{"unit on one side", sig("float", "m", ""), sig("float", "", ""), MAXUINT16, true},
		{"enum one side", sig("string", "", `["A"]`), sig("string", "", ""), MAXUINT16, true},
		{"enum count differs", sig("string", "", `["A"]`), sig("string", "", `["1","2"]`), MAXUINT16, true},
		{"non-boolean to boolean", sig("uint8", "", ""), sig("boolean", "", ""), MAXUINT16, true},
	}
	for _, c := range cases {
		got, reason := st.conversionIndex(scales, c.n, c.s)
		if got != c.want || (reason != "") != c.wantFail {
			t.Errorf("%s: got %d (%q), want %d", c.name, got, reason, c.want)
		}
	}
}

func TestLoadUnitScalingRejectsZeroA(t *testing.T) {
	p := filepath.Join(t.TempDir(), "u.yaml")
	os.WriteFile(p, []byte("- unit1: a\n  unit2: b\n  coefficients:\n    A: 0\n    B: 1\n"), 0644)
	if _, err := loadUnitScaling(p); err == nil {
		t.Error("A=0 cannot be inverted and must be rejected")
	}
	if _, err := loadUnitScaling(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Error("a missing file must be reported")
	}
}

// ---- import ----

func TestImportParsesAllAttributes(t *testing.T) {
	w := newWorkspace(t)
	res := w.importYaml("n.yaml", `Domain: D

D.Sig:
  type: actuator
  datatype: string
  unit: kg
  min: 0
  max: 10.5
  default: ON
  uuid: abc
  allowed:
  - ON
  - 'OFF'
  - 1
  description: a description
  comment: a comment
  deprecation: v1
`)
	if res.Imported != 1 || res.Domain != "D" || res.Ignored["deprecation"] != 1 {
		t.Fatalf("unexpected result %+v", res)
	}
	nodes, _ := w.d.readDomain("D")
	n := nodes[0]
	if n.Path != "D.Sig" || n.Type != "actuator" || n.Datatype != "string" || n.Unit != "kg" || n.Min != "0" || n.Max != "10.5" ||
		n.Default != "ON" || n.Uid != "abc" || n.EnumValues != `["ON","OFF","1"]` || n.Description != "a description" || n.Comment != "a comment" {
		t.Errorf("wrong data %+v", n)
	}
}

// Regression: values containing "unit:", "max:" etc. were taken as the attribute.
func TestImportKeywordsInsideValues(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", "Domain: D\n\nD.A:\n  datatype: uint8\n  type: sensor\n  description: 'Use this unit: percent of the max: range, see Domain: X'\n")
	nodes, _ := w.d.readDomain("D")
	if nodes[0].Unit != "" || nodes[0].Max != "" || !strings.HasPrefix(nodes[0].Description, "Use this unit: percent") {
		t.Errorf("wrong data %+v", nodes[0])
	}
}

// Regression: the line after an array containing " - " was taken as an array element,
// and multi-line comments were mangled (here including a following enum block).
func TestImportAllowedFollowedByDashComment(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", `Domain: D

D.A:
  allowed:
  - A
  - B
  comment: 'CD (x) - Vehicle operates on battery. Next sentence: yes.'
  datatype: string
  type: sensor
`)
	nodes, _ := w.d.readDomain("D")
	if nodes[0].EnumValues != `["A","B"]` || !strings.Contains(nodes[0].Comment, "- Vehicle operates") {
		t.Errorf("wrong data %+v", nodes[0])
	}
}

func TestImportMultiLineCommentAndEnumBlock(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", `Domain: D

D.A:
  comment: 'First paragraph.

    Second: paragraph.

    '
  datatype: uint8
  description: The description.
  enum:
    HAIL: 5
    NONE: 1
  type: sensor

D.B:
  datatype: uint8
  type: sensor
`)
	nodes, _ := w.d.readDomain("D")
	if nodes[0].Comment != "First paragraph.\nSecond: paragraph." || nodes[0].Description != "The description." {
		t.Errorf("wrong data %+v", nodes[0])
	}
	if len(nodes) != 2 {
		t.Fatalf("expected 2 signals, got %d", len(nodes))
	}
}

func TestImportFlowSequenceAndBooleanDefault(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", "Domain: D\n\nD.A:\n  datatype: boolean\n  type: sensor\n  default: false\n\nD.B:\n  datatype: string\n  type: sensor\n  allowed: [x, y]\n  default:\n  - p\n  - q\n")
	nodes, _ := w.d.readDomain("D")
	if nodes[0].Default != "false" || nodes[1].EnumValues != `["x","y"]` || nodes[1].Default != `["p","q"]` {
		t.Errorf("wrong data %+v", nodes)
	}
}

// Regression: a trailing branch was stored as a signal, and duplicates were counted as imported.
func TestImportSkipsBranchesAndCountsDuplicates(t *testing.T) {
	w := newWorkspace(t)
	content := "Domain: D\n\nD.a:\n  datatype: uint8\n  type: sensor\n\nD:\n  type: branch\n  description: b\n"
	res := w.importYaml("n.yaml", content)
	if res.Imported != 1 {
		t.Errorf("branches must not be imported, got %+v", res)
	}
	nodes, _ := w.d.readDomain("D")
	if len(nodes) != 1 {
		t.Errorf("got %d rows", len(nodes))
	}
	res = w.importYaml("n.yaml", content+"\nD.b:\n  datatype: uint8\n  type: sensor\n")
	if res.Imported != 1 || res.Duplicates != 1 {
		t.Errorf("expected 1 new and 1 duplicate, got %+v", res)
	}
}

func TestImportErrors(t *testing.T) {
	w := newWorkspace(t)
	for name, c := range map[string]string{
		"empty file":       "",
		"only a header":    "Domain: D\n",
		"only branches":    "Domain: D\n\nD:\n  type: branch\n",
		"invalid yaml":     "Domain: D\n\nD.a:\n  type: sensor\n type: bad\n",
		"reserved domain":  "Domain: InternalTool\n\nD.a:\n  type: sensor\n  datatype: uint8\n",
		"not a mapping":    "- a\n- b\n",
		"unreadable input": "\x00\x01",
	} {
		if _, err := w.d.importFile(w.write("e.yaml", c), ""); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if _, err := w.d.importFile(filepath.Join(w.dir, "nothere.yaml"), ""); err == nil {
		t.Error("missing file: expected error")
	}
	if names, _ := w.d.getDomainTableNames(); len(names) != 0 {
		t.Errorf("failed imports must not leave tables behind, got %v", names)
	}
}

func TestImportDomainNameOverrideAndDefault(t *testing.T) {
	w := newWorkspace(t)
	res, err := w.d.importFile(w.write("a.yaml", "Domain: D\n\nD.a:\n  datatype: uint8\n  type: sensor\n"), "Other")
	if err != nil || res.Domain != "Other" {
		t.Fatalf("%v %+v", err, res)
	}
	res, err = w.d.importFile(w.write("b.yaml", "X.a:\n  datatype: uint8\n  type: sensor\n"), "")
	if err != nil || res.Domain != defaultDomainName {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestImportSpecialCharactersInDomainName(t *testing.T) {
	w := newWorkspace(t)
	res, err := w.d.importFile(w.write("a.yaml", `Domain: 'we"ird name'`+"\n\nD.a:\n  datatype: uint8\n  type: sensor\n"), "")
	if err != nil || res.Imported != 1 {
		t.Fatalf("%v %+v", err, res)
	}
	names, _ := w.d.getDomainTableNames()
	if len(names) != 1 || names[0] != `we"ird name` {
		t.Errorf("got %v", names)
	}
}

// ---- join, createfiles ----

func TestJoinAndCreateFiles(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", northSimple)
	w.importYaml("s.yaml", southSimple)
	res, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.T1\n  South: T1\n- North: A.T2\n  South: T2\n- North: A.Bool\n  South: Bool\n")
	if err != nil {
		t.Fatal(err)
	}
	if res.Pairs != 3 || len(res.Failed) != 0 || len(res.Skipped) != 0 {
		t.Fatalf("unexpected result %+v", res)
	}
	// Regression: the second pair using the same unit scaling used to get inverted coefficients.
	entries := scalingEntries(t, w.read("Scaling-N-S.json"))
	if len(entries) != 2 || entries[0] != `{"false":"0", "true":"1"}` {
		t.Fatalf("unexpected scaling entries %v", entries)
	}
	var c []float64
	json.Unmarshal([]byte(entries[1]), &c)
	if abs(c[0]-(1/1.8)) > 1e-9 || abs(c[1]-(-32/1.8)) > 1e-9 {
		t.Errorf("wrong coefficients %v", c)
	}
	if _, _, _, err = w.d.createFeederFile(w.dir); err != nil {
		t.Fatal(err)
	}
	recs := parseCvt(t, w.read("N-S.cvt"))
	if len(recs) != 6 {
		t.Fatalf("expected 6 records, got %d", len(recs))
	}
	for i, r := range recs {
		if i > 0 && recs[i-1].Name >= r.Name {
			t.Errorf("records must be sorted by name: %s >= %s", recs[i-1].Name, r.Name)
		}
		partner := recs[r.MapIndex]
		if partner.MapIndex != uint16(i) || partner.Name == r.Name || partner.Convert != r.Convert {
			t.Errorf("record %s is not paired with its partner", r.Name)
		}
	}
	byName := map[string]cvtRecord{}
	for _, r := range recs {
		byName[r.Name] = r
	}
	if byName["A.T1"].Convert != 2 || byName["T1"].Convert != 2 || byName["A.Bool"].Convert != convBoolean ||
		byName["A.Bool"].Type != 1 || byName["A.Bool"].Datatype != 10 || byName["A.T1"].Datatype != 8 {
		t.Errorf("wrong record contents: %+v", byName)
	}
}

// Regression: the scaling file was `["{...}",]`, which is not valid JSON, when there were no other entries.
func TestScalingFileValidWithoutEntries(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", northSimple)
	w.importYaml("s.yaml", southSimple)
	if _, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.Bool\n  South: Bool\n"); err != nil {
		t.Fatal(err)
	}
	if e := scalingEntries(t, w.read("Scaling-N-S.json")); len(e) != 1 {
		t.Errorf("got %v", e)
	}
}

// Regression: files were opened without O_TRUNC, so a smaller file kept the tail of a larger earlier one.
func TestRegeneratedFilesAreNotPadded(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", northSimple)
	w.importYaml("s.yaml", southSimple)
	if _, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.T1\n  South: T1\n- North: A.T2\n  South: T2\n- North: A.Bool\n  South: Bool\n"); err != nil {
		t.Fatal(err)
	}
	w.d.createFeederFile(w.dir)
	bigCvt, bigDm := len(w.read("N-S.cvt")), len(w.read("Datamodel-N-S.yaml"))
	if _, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.Bool\n  South: Bool\n"); err != nil {
		t.Fatal(err)
	}
	w.d.createFeederFile(w.dir)
	if len(w.read("N-S.cvt")) >= bigCvt || len(w.read("Datamodel-N-S.yaml")) >= bigDm {
		t.Error("the files must shrink when regenerated from a smaller mapping")
	}
	scalingEntries(t, w.read("Scaling-N-S.json"))
	if got := parseCvt(t, w.read("N-S.cvt")); len(got) != 2 {
		t.Errorf("expected 2 records, got %d", len(got))
	}
	if _, err := yamlDecode(w.read("Datamodel-N-S.yaml")); err != nil {
		t.Errorf("datamodel is not valid YAML: %v", err)
	}
	entries, _ := filepath.Glob(filepath.Join(w.dir, ".dct-*.tmp"))
	if len(entries) != 0 {
		t.Errorf("temporary files left behind: %v", entries)
	}
}

func yamlDecode(b []byte) (map[string]interface{}, error) {
	var m map[string]interface{}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	return m, dec.Decode(&m) // fails on duplicate keys too
}

// Regression: commented-out mapping entries, and inline comments, were not handled.
func TestMappingFileComments(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", northSimple)
	w.importYaml("s.yaml", southSimple)
	res, err := w.join("# comment\nNorthBoundDomain: N\nSouthBoundDomain: S # trailing\nMapping:\n- North: A.T1\n  South: T1 # inline\n# - North: A.T2\n#   South: T2\n- North: A.Bool\n  South: Bool\n")
	if err != nil {
		t.Fatal(err)
	}
	if res.Pairs != 2 {
		t.Errorf("commented-out entry must not be mapped, got %d pairs", res.Pairs)
	}
}

func TestJoinReportsFailuresAndMissing(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", northSimple+"\nA.E:\n  datatype: string\n  type: sensor\n  allowed:\n  - X\n  - Y\n")
	w.importYaml("s.yaml", southSimple+"\nE:\n  datatype: string\n  type: sensor\n  allowed:\n  - 1\n  - 2\n  - 3\n")
	res, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.E\n  South: E\n- North: A.T1\n  South: Missing\n- North: A.T2\n  South: T2\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Failed) != 1 || !strings.Contains(res.Failed[0], "number of enum values differ") {
		t.Errorf("failed: %v", res.Failed)
	}
	if len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0], "Missing") {
		t.Errorf("skipped: %v", res.Skipped)
	}
	if res.Pairs != 2 {
		t.Errorf("pairs=%d", res.Pairs)
	}
	// the indices of the pairs that were joined must still be consecutive, so that createfiles can pair them
	if _, _, warnings, err := w.d.createFeederFile(w.dir); err != nil || len(warnings) != 2 {
		t.Errorf("expected 2 warnings (the failed pair) and no error, got %v %v", warnings, err)
	}
}

func TestJoinValidation(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", northSimple)
	w.importYaml("s.yaml", southSimple)
	for name, m := range map[string]string{
		"missing domain":      "NorthBoundDomain: N\nSouthBoundDomain: Nope\nMapping:\n- North: A.T1\n  South: T1\n",
		"same domain":         "NorthBoundDomain: N\nSouthBoundDomain: N\nMapping:\n- North: A.T1\n  South: A.T2\n",
		"north mapped twice":  "NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.T1\n  South: T1\n- North: A.T1\n  South: T2\n",
		"no domains in file":  "Mapping:\n- North: A.T1\n  South: T1\n",
		"entry without south": "NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.T1\n",
		"invalid yaml":        "NorthBoundDomain: [\n",
	} {
		if _, err := w.join(m); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if _, err := w.d.join(filepath.Join(w.dir, "none.yaml"), w.dir); err == nil {
		t.Error("missing mapping file: expected error")
	}
}

func TestFailedJoinKeepsPreviousResult(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", northSimple)
	w.importYaml("s.yaml", southSimple)
	if _, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.Bool\n  South: Bool\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: Nope\nMapping:\n- North: A.T1\n  South: T1\n"); err == nil {
		t.Fatal("expected error")
	}
	if _, _, _, err := w.d.createFeederFile(w.dir); err != nil {
		t.Errorf("the earlier join must still be usable: %v", err)
	}
}

// Regression: createfiles before any join wrote an empty file named "-.cvt".
func TestCreateFilesWithoutJoin(t *testing.T) {
	w := newWorkspace(t)
	if _, _, _, err := w.d.createFeederFile(w.dir); err == nil {
		t.Error("expected error")
	}
	if fileExists(filepath.Join(w.dir, "-.cvt")) {
		t.Error("no file must be written")
	}
}

func TestCreateFilesWarnsAboutUnsupportedDatatype(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", "Domain: N\n\nA.X:\n  datatype: blob\n  type: sensor\n")
	w.importYaml("s.yaml", "Domain: S\n\nX:\n  datatype: blob\n  type: sensor\n")
	if _, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.X\n  South: X\n"); err != nil {
		t.Fatal(err)
	}
	_, _, warnings, err := w.d.createFeederFile(w.dir)
	if err != nil || len(warnings) != 2 || !strings.Contains(warnings[0], "datatype") {
		t.Errorf("got %v %v", warnings, err)
	}
}

func TestCreateFilesRejectsLongNames(t *testing.T) {
	w := newWorkspace(t)
	long := strings.Repeat("a", 256)
	w.importYaml("n.yaml", "Domain: N\n\nA."+long+":\n  datatype: uint8\n  type: sensor\n")
	w.importYaml("s.yaml", "Domain: S\n\nX:\n  datatype: uint8\n  type: sensor\n")
	if _, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A." + long + "\n  South: X\n"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := w.d.createFeederFile(w.dir); err == nil {
		t.Error("names over 255 bytes cannot be stored in the file format")
	}
}

// ---- datamodel (VSS YAML) output ----

func TestDatamodelOutputIsValidAndComplete(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", `Domain: N

Vehicle.A.Mode:
  allowed:
  - 'OFF'
  - ON
  - 1
  comment: 'Multi-line: yes

    second line'
  datatype: string
  default: 'OFF'
  description: 'Mode: of "the" thing # not a comment'
  type: actuator

Vehicle.A.Flag:
  datatype: boolean
  default: false
  type: sensor
  description: A flag

Vehicle.A.Counts:
  datatype: uint8[]
  default:
  - 2
  - 3
  type: attribute
  description: counts
  min: 0
  max: 9
  unit: percent
`)
	nodes, _ := w.d.readDomain("N")
	p := filepath.Join(w.dir, "dm.yaml")
	if err := writeYamlFile(p, nodes, true); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	var all map[string]map[string]interface{}
	if err := yaml.Unmarshal(b, &all); err != nil { // yaml.v3 rejects duplicate keys
		t.Fatalf("invalid YAML: %v\n%s", err, b)
	}
	for _, branch := range []string{"Vehicle", "Vehicle.A"} {
		if all[branch]["type"] != "branch" {
			t.Errorf("branch %s missing", branch)
		}
	}
	if all["Vehicle.A.Mode.x"] != nil || all["Vehicle.A.Mode"]["type"] != "actuator" {
		t.Error("a leaf must not be emitted as a branch too")
	}
	mode := all["Vehicle.A.Mode"]
	allowed := mode["allowed"].([]interface{})
	if len(allowed) != 3 || allowed[0] != "OFF" || allowed[2] != "1" {
		t.Errorf("allowed values must stay strings, got %#v", allowed)
	}
	if mode["default"] != "OFF" || mode["description"] != `Mode: of "the" thing # not a comment` || mode["comment"] != "Multi-line: yes\nsecond line" {
		t.Errorf("strings are not preserved: %#v", mode)
	}
	if all["Vehicle.A.Flag"]["default"] != false {
		t.Errorf("boolean default must be a YAML boolean, got %#v", all["Vehicle.A.Flag"]["default"])
	}
	counts := all["Vehicle.A.Counts"]
	if d := counts["default"].([]interface{}); d[0] != 2 || d[1] != 3 {
		t.Errorf("numeric list default must be numbers, got %#v", d)
	}
	if counts["min"] != 0 || counts["max"] != 9 || counts["unit"] != "percent" {
		t.Errorf("wrong min/max/unit %#v", counts)
	}
	// leaf only output has no branches
	if err := writeYamlFile(p, nodes, false); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(p)
	if bytes.Contains(b, []byte("type: branch")) {
		t.Error("leaf output must not contain branches")
	}
}

func TestDatamodelQuotesYaml11Booleans(t *testing.T) {
	// vss-tools uses a YAML 1.1 parser, where unquoted OFF/ON/NO/YES are booleans.
	var buf bytes.Buffer
	node := DomainData{Path: "A.B", Type: "sensor", Datatype: "string", EnumValues: `["OFF","ON","No","Yes","NONE"]`, Description: "d"}
	if err := encodeYamlNode(&buf, node.Path, nodeProperties(node)); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"'OFF'", "'ON'", "'No'", "'Yes'", "'NONE'"} {
		if !strings.Contains(buf.String(), v) {
			t.Errorf("%s must be quoted:\n%s", v, buf.String())
		}
	}
}

func TestDatamodelDescriptionMandatoryAndStateEncoded(t *testing.T) {
	props := nodeProperties(DomainData{Path: "A.B", Type: "sensor", Datatype: "state_encoded"})
	found := map[string]interface{}{}
	for _, p := range props {
		found[p[0].(string)] = p[1]
	}
	if found["description"] != "A.B" || found["datatype"] != "string" {
		t.Errorf("got %#v", found)
	}
}

// Regression: the Datamodel for the join must not reference signals that exist only in the mapping of other joins.
func TestJoinDatamodelContainsOnlyMappedSignals(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", northSimple)
	w.importYaml("s.yaml", southSimple)
	if _, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.T2\n  South: T2\n"); err != nil {
		t.Fatal(err)
	}
	b := w.read("Datamodel-N-S.yaml")
	if !bytes.Contains(b, []byte("A.T2:")) || bytes.Contains(b, []byte("A.T1:")) || bytes.Contains(b, []byte("A.Bool:")) {
		t.Errorf("unexpected content:\n%s", b)
	}
}

// ---- command line ----

func TestRunNonInteractive(t *testing.T) {
	w := newWorkspace(t)
	n := w.write("n.yaml", northSimple)
	s := w.write("s.yaml", southSimple)
	m := w.write("m.yaml", "NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.T1\n  South: T1\n")
	db := filepath.Join(w.dir, "cli.db")
	out := filepath.Join(w.dir, "out dir")
	unitFile, _ := filepath.Abs("UnitScaling.yaml")
	steps := [][]string{
		{"-t", "import", "-d", db, "-f", n},
		{"-t", "import", "-d", db, "-f", s},
		{"-t", "domains", "-d", db},
		{"-t", "join", "-d", db, "-f", m, "-o", out, "-u", unitFile},
		{"-t", "createfiles", "-d", db, "-o", out},
		{"-t", "datamodel", "-d", db, "-n", "N", "-c", "leaf", "-o", out},
	}
	for _, args := range steps {
		var stdout bytes.Buffer
		if err := run(append([]string{"dct"}, args...), strings.NewReader(""), &stdout); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, stdout.String())
		}
	}
	for _, f := range []string{"Scaling-N-S.json", "Datamodel-N-S.yaml", "N-S.cvt", "Datamodel-N.yaml"} {
		if !fileExists(filepath.Join(out, f)) { // also checks paths with spaces
			t.Errorf("%s not created", f)
		}
	}
}

// Regression: Scanf-based prompts broke on paths with spaces and on CRLF input.
func TestRunPromptsWithSpacesAndCRLF(t *testing.T) {
	w := newWorkspace(t)
	dir := filepath.Join(w.dir, "with space")
	os.MkdirAll(dir, 0755)
	n := filepath.Join(dir, "n.yaml")
	os.WriteFile(n, []byte(northSimple), 0644)
	db := filepath.Join(w.dir, "cli.db")
	var stdout bytes.Buffer
	if err := run([]string{"dct", "-t", "import", "-d", db}, strings.NewReader(n+"\r\n"), &stdout); err != nil {
		t.Fatalf("%v\n%s", err, stdout.String())
	}
	stdout.Reset()
	out := w.dir
	if err := run([]string{"dct", "-t", "datamodel", "-d", db, "-o", out}, strings.NewReader("N\r\ncomplete\r\n"), &stdout); err != nil {
		t.Fatalf("%v\n%s", err, stdout.String())
	}
	if !fileExists(filepath.Join(out, "Datamodel-N.yaml")) {
		t.Error("datamodel file not created")
	}
}

func TestRunErrorsGiveNonZeroResult(t *testing.T) {
	w := newWorkspace(t)
	db := filepath.Join(w.dir, "cli.db")
	var stdout bytes.Buffer
	for name, args := range map[string][]string{
		"import missing file":  {"-t", "import", "-f", filepath.Join(w.dir, "none.yaml")},
		"no input":             {"-t", "import"},
		"datamodel no domain":  {"-t", "datamodel", "-n", "Nope", "-c", "leaf"},
		"createfiles no join":  {"-t", "createfiles"},
		"bad content":          {"-t", "datamodel", "-n", "x", "-c", "everything"},
		"missing unit scaling": {"-t", "join", "-f", "x", "-u", filepath.Join(w.dir, "none.yaml")},
		"bad task":             {"-t", "bogus"},
	} {
		if err := run(append([]string{"dct", "-d", db}, args...), strings.NewReader(""), &stdout); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestRunJoinReturnsErrorWhenPairsFail(t *testing.T) {
	w := newWorkspace(t)
	db := filepath.Join(w.dir, "cli.db")
	n := w.write("n.yaml", "Domain: N\n\nA.X:\n  datatype: float\n  type: sensor\n  unit: m\n")
	s := w.write("s.yaml", "Domain: S\n\nX:\n  datatype: float\n  type: sensor\n  unit: parsec\n")
	m := w.write("m.yaml", "NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.X\n  South: X\n")
	var stdout bytes.Buffer
	unitFile, _ := filepath.Abs("UnitScaling.yaml")
	for _, args := range [][]string{{"-t", "import", "-f", n}, {"-t", "import", "-f", s}} {
		if err := run(append([]string{"dct", "-d", db}, args...), strings.NewReader(""), &stdout); err != nil {
			t.Fatal(err)
		}
	}
	err := run([]string{"dct", "-d", db, "-t", "join", "-f", m, "-o", w.dir, "-u", unitFile}, strings.NewReader(""), &stdout)
	if err == nil || !strings.Contains(stdout.String(), "conversionIndex=65535") {
		t.Errorf("a failed pair must be reported and give an error: %v\n%s", err, stdout.String())
	}
}

// ---- the shipped data ----

func TestShippedVSS61Data(t *testing.T) {
	if testing.Short() {
		t.Skip("skipped in short mode")
	}
	w := newWorkspace(t)
	n, err := w.d.importFile("Vehicle-VSSv6.1.yaml", "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := w.d.importFile("Vehicle-CANv6.1.yaml", "")
	if err != nil {
		t.Fatal(err)
	}
	if n.Imported != 1389 || s.Imported != 1389 || n.Duplicates != 0 || s.Duplicates != 0 {
		t.Fatalf("unexpected import results %+v %+v", n, s)
	}
	res, err := w.d.join("Map-VSSv6.1-CANv6.1.yaml", w.dir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Pairs != 1389 || len(res.Failed) != 0 || len(res.Skipped) != 0 {
		t.Fatalf("unexpected join result: pairs=%d failed=%v skipped=%v", res.Pairs, res.Failed, res.Skipped)
	}
	_, count, warnings, err := w.d.createFeederFile(w.dir)
	if err != nil || count != 2778 || len(warnings) != 0 {
		t.Fatalf("count=%d warnings=%v err=%v", count, warnings, err)
	}
	recs := parseCvt(t, w.read("VSSv6.1-CANv6.1.cvt"))
	scaling := scalingEntries(t, w.read("Scaling-VSSv6.1-CANv6.1.json"))
	for i, r := range recs {
		if r.Datatype == 255 || r.Type == 255 {
			t.Errorf("%s has an unknown type or datatype", r.Name)
		}
		if r.Convert != 0 && int(r.Convert)-1 >= len(scaling) {
			t.Errorf("%s: conversion index %d outside the scaling list", r.Name, r.Convert)
		}
		if recs[r.MapIndex].MapIndex != uint16(i) {
			t.Errorf("%s: pairing is not symmetric", r.Name)
		}
	}
	// Regression: the enum list of OperatingMode got a fourth value from the following comment.
	for _, e := range scaling {
		if strings.Contains(e, "Vehicle operates") {
			t.Errorf("comment text leaked into an enum list: %s", e)
		}
	}
	// the generated datamodel must be loadable and complete
	var tree map[string]map[string]interface{}
	if err = yaml.Unmarshal(w.read("Datamodel-VSSv6.1-CANv6.1.yaml"), &tree); err != nil {
		t.Fatalf("datamodel is not valid YAML: %v", err)
	}
	leaves := 0
	for _, v := range tree {
		if v["type"] != "branch" {
			leaves++
		}
	}
	if leaves != 1389 {
		t.Errorf("expected 1389 leaves in the datamodel, got %d", leaves)
	}
}
