/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
* Tests of the capture period field and the versioned conversion file format.
**/
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"github.com/covesa/vissr/utils/sqlitedb"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// ---- codec ----

func TestEncodeCapturePeriod(t *testing.T) {
	cases := []struct {
		ms   int
		want uint16
	}{
		{0, 0}, {1, 1}, {10, 10}, {50, 50}, {14999, 14999},
		{15000, 15015},                 // 15 s, the first period that is stored in seconds
		{16000, 15016}, {60000, 15060}, // seconds
		{50535 * 1000, 65535}, // longest
	}
	for _, c := range cases {
		got, err := encodeCapturePeriod(c.ms)
		if err != nil || got != c.want {
			t.Errorf("encode(%d ms)=%d, %v; want %d", c.ms, got, err, c.want)
		}
		back, err := decodeCapturePeriod(got)
		if err != nil || back != c.ms {
			t.Errorf("decode(%d)=%d, %v; want %d ms", got, back, err, c.ms)
		}
	}
	for name, ms := range map[string]int{"negative": -1, "not whole seconds": 15500, "too long": 50536 * 1000, "just over 15 s": 15001} {
		if _, err := encodeCapturePeriod(ms); err == nil {
			t.Errorf("%s (%d ms): expected error", name, ms)
		}
	}
	if _, err := decodeCapturePeriod(15000); err == nil {
		t.Error("15000 is reserved and must not decode")
	}
}

// Every uint16 value but the reserved one must decode. The values 15001-15014 are 1-14 s, which DCT never writes
// as it stores such periods in milliseconds, so what must hold is that the period is the same after encoding.
func TestCapturePeriodRoundTripAllValues(t *testing.T) {
	for v := 0; v <= 65535; v++ {
		if v == captureMsLimit {
			continue
		}
		ms, err := decodeCapturePeriod(uint16(v))
		if err != nil {
			t.Fatalf("decode(%d): %v", v, err)
		}
		back, err := encodeCapturePeriod(ms)
		if err != nil {
			t.Fatalf("value %d -> %d ms: %v", v, ms, err)
		}
		if again, _ := decodeCapturePeriod(back); again != ms {
			t.Fatalf("value %d -> %d ms -> %d -> %d ms", v, ms, back, again)
		}
		if v > captureMsLimit+14 && int(back) != v {
			t.Fatalf("value %d -> %d ms -> %d, values of 15 s and above must be kept", v, ms, back)
		}
	}
}

func TestParseCaptureValue(t *testing.T) {
	ok := map[string]int{"50": 50, " 50 ": 50, "50ms": 50, "50 ms": 50, "2s": 2000, "2S": 2000, "0": 0, "0s": 0, "20000": 20000}
	for in, want := range ok {
		if got, err := parseCaptureValue(in); err != nil || got != want {
			t.Errorf("parse(%q)=%d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "x", "-5", "1.5", "5m", "ms", "s", "99999999999", "1e3", "0x10"} {
		if _, err := parseCaptureValue(bad); err == nil {
			t.Errorf("parse(%q): expected error", bad)
		}
	}
}

func TestCaptureDefaultsFromOptions(t *testing.T) {
	def, err := captureDefaultsFromOptions("", "")
	if err != nil || def.NormalMs != 50 || def.FastMs != 10 {
		t.Fatalf("built in defaults must be 50 and 10 ms, got %+v, %v", def, err)
	}
	def, err = captureDefaultsFromOptions("100", "2ms")
	if err != nil || def.NormalMs != 100 || def.FastMs != 2 {
		t.Errorf("got %+v, %v", def, err)
	}
	def, _ = captureDefaultsFromOptions("", "0")
	if def.NormalMs != 50 || def.FastMs != 0 {
		t.Errorf("only the given option may change, got %+v", def)
	}
	for _, c := range [][2]string{{"x", ""}, {"", "-1"}, {"15500", ""}, {"", "99999s"}} {
		if _, err := captureDefaultsFromOptions(c[0], c[1]); err == nil {
			t.Errorf("%v: expected error", c)
		}
	}
	if builtInCaptureDefaults.NormalMs != 50 {
		t.Error("the built in defaults must not be modified by options")
	}
}

// ---- import ----

func TestImportCapturePeriods(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("s.yaml", `Domain: S

A:
  datatype: uint8
  type: sensor
  normal-capture: 100
  fast-capture: 5ms

B:
  datatype: uint8
  type: sensor
  normal-capture: 2s
  fast-capture: 0

C:
  datatype: uint8
  type: sensor
`)
	nodes, err := w.d.readDomain("S")
	if err != nil {
		t.Fatal(err)
	}
	val := func(p *int) string {
		if p == nil {
			return "nil"
		}
		return strconv.Itoa(*p)
	}
	got := fmt.Sprint(val(nodes[0].NormalCapture), " ", val(nodes[0].FastCapture), " ", val(nodes[1].NormalCapture), " ", val(nodes[1].FastCapture), " ",
		val(nodes[2].NormalCapture), " ", val(nodes[2].FastCapture))
	if want := "100 5 2000 0 nil nil"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A typo in a capture period must be an error, it must not silently give the default.
func TestImportRejectsInvalidCapture(t *testing.T) {
	w := newWorkspace(t)
	for name, v := range map[string]string{"text": "fast", "negative": "-5", "decimal": "1.5", "list": "[1, 2]", "empty": "", "too long": "99999s", "not whole s": "15500"} {
		content := "Domain: S\n\nA:\n  datatype: uint8\n  type: sensor\n  fast-capture: " + v + "\n"
		if _, err := w.d.importFile(w.write("s.yaml", content), ""); err == nil {
			t.Errorf("%s (%q): expected error", name, v)
		} else if !strings.Contains(err.Error(), "fast-capture") || !strings.Contains(err.Error(), "A") {
			t.Errorf("%s: the error must name the property and the signal: %v", name, err)
		}
	}
	if names, _ := w.d.getDomainTableNames(); len(names) != 0 {
		t.Errorf("nothing may be imported from a file with an error, got %v", names)
	}
}

func TestCapturePropertiesAreNotListedAsIgnored(t *testing.T) {
	w := newWorkspace(t)
	res := w.importYaml("s.yaml", "Domain: S\n\nA:\n  datatype: uint8\n  type: sensor\n  normal-capture: 1\n  fast-capture: 1\n")
	if len(res.Ignored) != 0 {
		t.Errorf("got %v", res.Ignored)
	}
}

// Capture periods are often added to an existing file, so a re-import must be able to set them.
func TestReimportUpdatesCapturePeriodsOnly(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("s.yaml", "Domain: S\n\nA:\n  datatype: uint8\n  type: sensor\n  unit: m\n  normal-capture: 100\n  fast-capture: 20\n\nB:\n  datatype: uint8\n  type: sensor\n  unit: m\n")
	res := w.importYaml("s2.yaml", "Domain: S\n\nA:\n  datatype: uint16\n  type: actuator\n  unit: km\n  normal-capture: 200\n\nB:\n  datatype: uint8\n  type: sensor\n  unit: m\n")
	if res.Imported != 0 || res.Duplicates != 2 || res.CaptureUpdated != 1 {
		t.Fatalf("got %+v", res)
	}
	nodes, _ := w.d.readDomain("S")
	a := nodes[0]
	if *a.NormalCapture != 200 || *a.FastCapture != 20 {
		t.Errorf("only the given period must change: normal=%d fast=%d", *a.NormalCapture, *a.FastCapture)
	}
	if a.Datatype != "uint8" || a.Type != "sensor" || a.Unit != "m" {
		t.Errorf("other properties must not change: %+v", a)
	}
	if nodes[1].NormalCapture != nil {
		t.Error("B has no capture periods")
	}
}

func TestCaptureNotInDatamodel(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", "Domain: N\n\nA.X:\n  datatype: uint8\n  type: sensor\n  normal-capture: 5\n  fast-capture: 5\n")
	nodes, _ := w.d.readDomain("N")
	var buf bytes.Buffer
	encodeYamlNode(&buf, nodes[0].Path, nodeProperties(nodes[0]))
	if strings.Contains(buf.String(), "capture") {
		t.Errorf("vss-tools does not know the property:\n%s", buf.String())
	}
}

// ---- migration of databases created by the earlier version ----

func TestDatabaseMigration(t *testing.T) {
	dbFile := filepath.Join(t.TempDir(), "old.db")
	old, err := sqlitedb.Open(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`CREATE TABLE "ConversionPreparation" ("id" INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT, "name" TEXT NOT NULL, "mapIndex" INTEGER, "type" TEXT, "datatype" TEXT, "conversionIndex" INTEGER)`,
		`CREATE TABLE "InternalTool" ("nbdTableName" TEXT, "sbdTableName" TEXT, "structDef_Go" TEXT, "structDef_C" TEXT)`,
		`INSERT INTO "InternalTool" VALUES ('N', 'S', 'old', 'old')`,
		`CREATE TABLE "S" ("name" TEXT NOT NULL UNIQUE,  "type" TEXT, "datatype" TEXT, "unit" TEXT NOT NULL, "enumValues" TEXT, "min" TEXT, "max" TEXT, "deflt" TEXT, "uid" TEXT, "description" TEXT, "comment" TEXT)`,
		`INSERT INTO "S" (name, type, datatype, unit) VALUES ('A', 'sensor', 'uint8', 'm')`,
		`INSERT INTO "ConversionPreparation" (name, type, datatype, mapIndex, conversionIndex) VALUES ('A', 'sensor', 'uint8', 0, 0), ('X.A', 'sensor', 'uint8', 0, 0)`,
	} {
		if _, err = old.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	db, err := openDB(dbFile)
	if err != nil {
		t.Fatalf("an old database must be upgraded: %v", err)
	}
	defer db.Close()
	d := &DCT{db: db, out: &bytes.Buffer{}}
	nodes, err := d.readDomain("S")
	if err != nil || len(nodes) != 1 || nodes[0].Path != "A" || nodes[0].NormalCapture != nil {
		t.Fatalf("old data must be kept: %+v %v", nodes, err)
	}
	if nbd, sbd, _ := d.getInternalToolNames(); nbd != "N" || sbd != "S" {
		t.Errorf("join names must be kept, got %s %s", nbd, sbd)
	}
	var def string
	db.QueryRow(`SELECT structDef_Go FROM InternalTool`).Scan(&def)
	if !strings.Contains(def, "CapturePeriod") {
		t.Error("the stored struct definition must describe the new format")
	}
	// opening it again must work, and a createfiles on the old join must say what to do
	db.Close()
	db, err = openDB(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	d.db = db
	if _, _, _, err = d.createFeederFile(t.TempDir()); err == nil || !strings.Contains(err.Error(), "run join again") {
		t.Errorf("format 2 cannot be made from a join without capture periods: %v", err)
	}
	d.cvtFormat = cvtFormatLegacy
	t.Cleanup(func() { db.Close() })
	if _, _, _, err = d.createFeederFile(t.TempDir()); err != nil {
		t.Errorf("format 1 does not need capture periods: %v", err)
	}
}

// ---- join ----

const captureSouth = `Domain: S

T1:
  datatype: float
  type: sensor
  unit: Celsius
  normal-capture: 200
  fast-capture: 20

T2:
  datatype: float
  type: sensor
  unit: Celsius
  normal-capture: 30s

T3:
  datatype: float
  type: sensor
  unit: Celsius
  fast-capture: 0

T4:
  datatype: float
  type: sensor
  unit: Celsius
  normal-capture: 0
  fast-capture: 0

T5:
  datatype: float
  type: sensor
  unit: Celsius
`

func captureNorth() string {
	s := "Domain: N\n\n"
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		s += "A.T" + n + ":\n  datatype: float\n  type: sensor\n  unit: Celsius\n\n"
	}
	return s
}

const captureMap = "NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.T1\n  South: T1\n- North: A.T2\n  South: T2\n- North: A.T3\n  South: T3\n- North: A.T4\n  South: T4\n- North: A.T5\n  South: T5\n"

func capturesByName(t *testing.T, w *workspace) map[string]uint16 {
	t.Helper()
	if _, _, _, err := w.d.createFeederFile(w.dir); err != nil {
		t.Fatal(err)
	}
	format, recs := parseCvtFormat(t, w.read("N-S.cvt"))
	if format != 2 {
		t.Fatalf("format %d", format)
	}
	m := map[string]uint16{}
	for _, r := range recs {
		m[r.Name] = r.Capture
	}
	return m
}

func TestJoinAssignsCapturePeriods(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", captureNorth())
	w.importYaml("s.yaml", captureSouth)
	res, err := w.join(captureMap)
	if err != nil {
		t.Fatal(err)
	}
	// T1 defines both, T2 only normal, T3 only fast, T4 both as 0, T5 none
	if res.NormalDefaulted != 2 || res.FastDefaulted != 2 { // normal: T3, T5. fast: T2, T5
		t.Errorf("defaulted normal=%d fast=%d, want 2 and 2", res.NormalDefaulted, res.FastDefaulted)
	}
	got := capturesByName(t, w)
	want := map[string]uint16{
		"T1": 200, "A.T1": 20,
		"T2": 15030, "A.T2": 10, // 30 s, default fast
		"T3": 50, "A.T3": 0, // default normal, fast 0
		"T4": 0, "A.T4": 0,
		"T5": 50, "A.T5": 10, // both default
	}
	for n, v := range want {
		if got[n] != v {
			t.Errorf("%s: got %d, want %d", n, got[n], v)
		}
	}
	if len(res.CaptureWarnings) != 0 {
		t.Errorf("unexpected warnings %v", res.CaptureWarnings)
	}
}

func TestJoinCustomDefaults(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", captureNorth())
	w.importYaml("s.yaml", captureSouth)
	w.d.capture = &CaptureDefaults{NormalMs: 1000, FastMs: 0}
	if _, err := w.join(captureMap); err != nil {
		t.Fatal(err)
	}
	got := capturesByName(t, w)
	// explicit values are never replaced by the defaults
	if got["T1"] != 200 || got["A.T1"] != 20 || got["T2"] != 15030 {
		t.Errorf("explicit values changed: %v", got)
	}
	if got["T5"] != 1000 || got["A.T5"] != 0 || got["T3"] != 1000 || got["A.T2"] != 0 {
		t.Errorf("defaults not applied: %v", got)
	}
	// a normal default of 15 s or more is stored in seconds
	w.d.capture = &CaptureDefaults{NormalMs: 20000, FastMs: 10}
	w.join(captureMap)
	if got = capturesByName(t, w); got["T5"] != 15020 {
		t.Errorf("20 s must be stored as 15020, got %d", got["T5"])
	}
}

func TestJoinIgnoresCaptureOnNorthSignals(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", "Domain: N\n\nA.T1:\n  datatype: float\n  type: sensor\n  unit: Celsius\n  normal-capture: 7\n  fast-capture: 7\n")
	w.importYaml("s.yaml", "Domain: S\n\nT1:\n  datatype: float\n  type: sensor\n  unit: Celsius\n")
	res, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.T1\n  South: T1\n")
	if err != nil {
		t.Fatal(err)
	}
	if res.NorthCapture != 1 {
		t.Errorf("the ignored properties must be reported, got %d", res.NorthCapture)
	}
	got := capturesByName(t, w)
	if got["T1"] != 50 || got["A.T1"] != 10 {
		t.Errorf("the northbound domain must not set capture periods: %v", got)
	}
}

func TestJoinWarnsIfFastIsSlowerThanNormal(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", "Domain: N\n\nA.T1:\n  datatype: float\n  type: sensor\n  unit: Celsius\n\nA.T2:\n  datatype: float\n  type: sensor\n  unit: Celsius\n")
	w.importYaml("s.yaml", "Domain: S\n\nT1:\n  datatype: float\n  type: sensor\n  unit: Celsius\n  normal-capture: 10\n  fast-capture: 100\n\nT2:\n  datatype: float\n  type: sensor\n  unit: Celsius\n  normal-capture: 0\n  fast-capture: 100\n")
	res, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.T1\n  South: T1\n- North: A.T2\n  South: T2\n")
	if err != nil {
		t.Fatal(err)
	}
	// normal 0 means that the signal is not read in normal mode, which is not a conflict
	if len(res.CaptureWarnings) != 1 || !strings.Contains(res.CaptureWarnings[0], "T1") {
		t.Errorf("got %v", res.CaptureWarnings)
	}
}

// ---- file formats ----

func TestCvtFormat2Header(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", captureNorth())
	w.importYaml("s.yaml", captureSouth)
	if _, err := w.join(captureMap); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := w.d.createFeederFile(w.dir); err != nil {
		t.Fatal(err)
	}
	b := w.read("N-S.cvt")
	if !bytes.HasPrefix(b, []byte{0xFF, 0xFF, 0x00, 'C', 'V', 'T', 2}) || binary.LittleEndian.Uint16(b[7:]) != 10 {
		t.Errorf("bad header % x", b[:cvtHeaderSize])
	}
}

func TestCvtFormat1HasNoHeaderAndNoCapture(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", captureNorth())
	w.importYaml("s.yaml", captureSouth)
	if _, err := w.join(captureMap); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := w.d.createFeederFile(w.dir); err != nil {
		t.Fatal(err)
	}
	v2 := w.read("N-S.cvt")
	w.d.cvtFormat = cvtFormatLegacy
	if _, _, _, err := w.d.createFeederFile(w.dir); err != nil {
		t.Fatal(err)
	}
	v1 := w.read("N-S.cvt")
	format, recs := parseCvtFormat(t, v1)
	if format != 1 || len(recs) != 10 {
		t.Fatalf("format=%d records=%d", format, len(recs))
	}
	if len(v2)-len(v1) != cvtHeaderSize+2*10 {
		t.Errorf("format 2 must be the header and 2 bytes per record larger, sizes %d and %d", len(v2), len(v1))
	}
	// the records have the same content in both formats, apart from the capture period
	_, r2 := parseCvtFormat(t, v2)
	for i := range recs {
		a, b := recs[i], r2[i]
		b.Capture = 0
		if a != b {
			t.Errorf("record %d differs: %+v and %+v", i, a, b)
		}
	}
}

func TestUnsupportedCvtFormat(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", northSimple)
	w.importYaml("s.yaml", southSimple)
	if _, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.Bool\n  South: Bool\n"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []int{-1, 3, 99} {
		w.d.cvtFormat = f
		if _, _, _, err := w.d.createFeederFile(w.dir); err == nil {
			t.Errorf("format %d must be rejected", f)
		}
	}
	if fileExists(filepath.Join(w.dir, "N-S.cvt")) {
		t.Error("no file must be written for an unsupported format")
	}
}

// The header cannot be a valid start of a format 1 record, which is what lets a reader tell the formats apart.
func TestHeaderCannotBeFormat1Record(t *testing.T) {
	if binary.LittleEndian.Uint16(cvtMagic) != 0xFFFF || cvtMagic[2] != 0 {
		t.Fatal("the header starts with mapIndex 65535 and a name length of 0")
	}
	// DCT never writes mapIndex 65535 (the join is limited to fewer pairs) nor an empty name
	w := newWorkspace(t)
	w.importYaml("n.yaml", northSimple)
	w.importYaml("s.yaml", southSimple)
	if _, err := w.join("NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.Bool\n  South: Bool\n"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []int{cvtFormatLegacy, cvtFormatCurrent} {
		w.d.cvtFormat = f
		w.d.createFeederFile(w.dir)
		_, recs := parseCvtFormat(t, w.read("N-S.cvt"))
		for _, r := range recs {
			if r.Name == "" || r.MapIndex == 0xFFFF {
				t.Errorf("format %d: record that could be mistaken for the header: %+v", f, r)
			}
		}
	}
}

// What the existing feeders do with a format 2 file: the reader in feederv2-v4 and feeder-evic, which is copied below,
// stops at the first record it cannot read. The file must therefore give an empty map and not a wrong one.
func legacyFeederRead(b []byte) []string {
	var names []string
	p := 0
	for {
		if p+2 > len(b) {
			break
		}
		p += 2 // mapIndex
		if p+1 > len(b) {
			break
		}
		n := int(b[p])
		p++
		if p+n > len(b) {
			break
		}
		name := string(b[p : p+n])
		p += n
		if p+4 > len(b) {
			break
		}
		p += 4
		if name == "" {
			break
		}
		names = append(names, name)
	}
	return names
}

func TestFormat2IsRejectedByFeedersThatReadFormat1(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", captureNorth())
	w.importYaml("s.yaml", captureSouth)
	if _, err := w.join(captureMap); err != nil {
		t.Fatal(err)
	}
	w.d.createFeederFile(w.dir)
	if got := legacyFeederRead(w.read("N-S.cvt")); len(got) != 0 {
		t.Errorf("a feeder that does not know format 2 must read no signals rather than wrong ones, got %v", got)
	}
	w.d.cvtFormat = cvtFormatLegacy
	w.d.createFeederFile(w.dir)
	if got := legacyFeederRead(w.read("N-S.cvt")); len(got) != 10 {
		t.Errorf("format 1 must stay readable by the existing feeders, got %d signals", len(got))
	}
}

// ---- command line ----

func TestRunCaptureOptions(t *testing.T) {
	w := newWorkspace(t)
	n := w.write("n.yaml", captureNorth())
	s := w.write("s.yaml", captureSouth)
	m := w.write("m.yaml", captureMap)
	db := filepath.Join(w.dir, "cli.db")
	unit, _ := filepath.Abs("UnitScaling.yaml")
	run1 := func(args ...string) error {
		var out bytes.Buffer
		err := run(append([]string{"dct", "-d", db}, args...), strings.NewReader(""), &out)
		if err != nil {
			t.Logf("%s", out.String())
		}
		return err
	}
	for _, f := range []string{n, s} {
		if err := run1("-t", "import", "-f", f); err != nil {
			t.Fatal(err)
		}
	}
	if err := run1("-t", "join", "-f", m, "-o", w.dir, "-u", unit, "--normalcapture", "250", "--fastcapture", "2s"); err != nil {
		t.Fatal(err)
	}
	if err := run1("-t", "createfiles", "-o", w.dir); err != nil {
		t.Fatal(err)
	}
	_, recs := parseCvtFormat(t, w.read("N-S.cvt"))
	byName := map[string]uint16{}
	for _, r := range recs {
		byName[r.Name] = r.Capture
	}
	if byName["T5"] != 250 || byName["A.T5"] != 2000 || byName["T1"] != 200 {
		t.Errorf("got %v", byName)
	}
	if err := run1("-t", "createfiles", "-o", w.dir, "--cvtformat", "1"); err != nil {
		t.Fatal(err)
	}
	if f, _ := parseCvtFormat(t, w.read("N-S.cvt")); f != 1 {
		t.Errorf("format %d", f)
	}
	for name, args := range map[string][]string{
		"bad normal":      {"-t", "join", "-f", m, "-u", unit, "--normalcapture", "fast"},
		"bad fast":        {"-t", "join", "-f", m, "-u", unit, "--fastcapture", "15500"},
		"negative":        {"-t", "join", "-f", m, "-u", unit, "--normalcapture", "-1"},
		"unknown format":  {"-t", "createfiles", "--cvtformat", "7"},
		"format 0":        {"-t", "createfiles", "--cvtformat", "0"},
		"non-numeric fmt": {"-t", "createfiles", "--cvtformat", "x"},
	} {
		if err := run1(args...); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

// ---- the shipped data ----

func TestShippedDataCapturePeriods(t *testing.T) {
	if testing.Short() {
		t.Skip("skipped in short mode")
	}
	w := newWorkspace(t)
	if _, err := w.d.importFile("Vehicle-VSSv6.1.yaml", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.importFile("Vehicle-CANv6.1.yaml", ""); err != nil {
		t.Fatal(err)
	}
	res, err := w.d.join("Map-VSSv6.1-CANv6.1.yaml", w.dir)
	if err != nil {
		t.Fatal(err)
	}
	// the shipped files define no capture periods, so everything is defaulted
	if res.NormalDefaulted != 1389 || res.FastDefaulted != 1389 {
		t.Errorf("normal=%d fast=%d", res.NormalDefaulted, res.FastDefaulted)
	}
	if _, _, _, err = w.d.createFeederFile(w.dir); err != nil {
		t.Fatal(err)
	}
	format, recs := parseCvtFormat(t, w.read("VSSv6.1-CANv6.1.cvt"))
	if format != 2 || len(recs) != 2778 {
		t.Fatalf("format=%d records=%d", format, len(recs))
	}
	for _, r := range recs {
		want := uint16(50)
		if strings.HasPrefix(r.Name, "Vehicle.") {
			want = 10
		}
		if r.Capture != want {
			t.Fatalf("%s: capture %d, want %d", r.Name, r.Capture, want)
		}
	}
}
