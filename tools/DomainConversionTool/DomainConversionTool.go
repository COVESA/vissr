/**
* (C) 2023 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
**/

package main

import (
	"bufio"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/akamensky/argparse"
)

// DCT holds the state of one tool invocation.
type DCT struct {
	db         *sql.DB
	out        io.Writer     // messages to the user
	in         *bufio.Reader // answers to prompts, when the corresponding flag is not given
	unitScales []UnitScaleElem
	capture    *CaptureDefaults // capture periods for signals that do not define them, nil means the built in defaults
	cvtFormat  int              // format of the conversion file, 0 means the current format
}

// cvtFormatOrCurrent returns the selected conversion file format.
func (d *DCT) cvtFormatOrCurrent() int {
	if d.cvtFormat == 0 {
		return cvtFormatCurrent
	}
	return d.cvtFormat
}

// captureDefaults returns the capture periods to use for signals that do not define their own.
func (d *DCT) captureDefaults() CaptureDefaults {
	if d.capture == nil {
		return builtInCaptureDefaults
	}
	return *d.capture
}

// prompt asks the user for one line of input. Spaces in the answer are preserved.
func (d *DCT) prompt(question string) (string, error) {
	fmt.Fprint(d.out, question)
	line, err := d.in.ReadString('\n')
	if err != nil && (err != io.EOF || line == "") {
		return "", errors.New("no input given")
	}
	return strings.TrimSpace(line), nil
}

// valueOrPrompt returns the flag value if given, else asks the user.
func (d *DCT) valueOrPrompt(flagValue string, question string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	return d.prompt(question)
}

func (d *DCT) showDomains() error {
	names, err := d.getDomainTableNames()
	if err != nil {
		return err
	}
	fmt.Fprintf(d.out, "List names of existing domains in the DB.\n")
	fmt.Fprintf(d.out, "Existing domain tables=%s\n", getTableNameList(names))
	return nil
}

func (d *DCT) runImport(file string, domain string) error {
	fmt.Fprintf(d.out, "Populate a DB table using data from a YAML file.\n")
	file, err := d.valueOrPrompt(file, "Please enter path and file name: ")
	if err != nil {
		return err
	}
	res, err := d.importFile(file, domain)
	if err != nil {
		return err
	}
	fmt.Fprintf(d.out, "%d signals imported into domain %s.", res.Imported, res.Domain)
	if res.Duplicates > 0 {
		fmt.Fprintf(d.out, " %d duplicates were ignored.", res.Duplicates)
	}
	fmt.Fprintf(d.out, "\n")
	if s := ignoredSummary(res.Ignored); s != "" {
		fmt.Fprintf(d.out, "Attributes that DCT does not store were ignored: %s\n", s)
	}
	return nil
}

func (d *DCT) runJoin(file string, outDir string) error {
	fmt.Fprintf(d.out, "Create conversion table.\n")
	file, err := d.valueOrPrompt(file, "Name of the signal mapping file: ")
	if err != nil {
		return err
	}
	res, err := d.join(file, outDir)
	if err != nil {
		return err
	}
	fmt.Fprintf(d.out, "Northbound domain=%s, southbound domain=%s\n", res.NorthDomain, res.SouthDomain)
	fmt.Fprintf(d.out, "Number of created conversion entries=%d\n", res.Pairs)
	for _, s := range res.Skipped {
		fmt.Fprintf(d.out, "Mapping entry skipped, %s\n", s)
	}
	for _, f := range res.Failed {
		fmt.Fprintf(d.out, "Conversion failed (conversionIndex=65535), %s\n", f)
	}
	def := d.captureDefaults()
	if res.NormalDefaulted > 0 || res.FastDefaulted > 0 {
		fmt.Fprintf(d.out, "Capture periods: the default normal period %s was used for %d and the default fast period %s for %d of the %d vehicle signals.\n",
			formatCapture(def.NormalMs), res.NormalDefaulted, formatCapture(def.FastMs), res.FastDefaulted, res.Pairs)
	}
	if res.NorthCapture > 0 {
		fmt.Fprintf(d.out, "Warning: %d northbound signals define normal-capture or fast-capture, which are only used in the vehicle domain and are ignored.\n", res.NorthCapture)
	}
	const maxCaptureWarnings = 10
	for i, w := range res.CaptureWarnings {
		if i == maxCaptureWarnings {
			fmt.Fprintf(d.out, "Warning: and %d more signals with a fast capture period that is longer than the normal period\n", len(res.CaptureWarnings)-maxCaptureWarnings)
			break
		}
		fmt.Fprintf(d.out, "Warning: %s\n", w)
	}
	fmt.Fprintf(d.out, "Scaling data list file %s created.\n", res.ScalingFile)
	fmt.Fprintf(d.out, "VSS file %s created.\n", res.DatamodelFile)
	if len(res.Failed) > 0 || len(res.Skipped) > 0 {
		return fmt.Errorf("%d mapping entries failed and %d were skipped, see messages above", len(res.Failed), len(res.Skipped))
	}
	return nil
}

func (d *DCT) runCreateFiles(outDir string) error {
	fmt.Fprintf(d.out, "Create the files for feeder conversion.\n")
	fileName, count, warnings, err := d.createFeederFile(outDir)
	if err != nil {
		return err
	}
	for _, w := range warnings {
		fmt.Fprintf(d.out, "Warning: %s\n", w)
	}
	fmt.Fprintf(d.out, "Conversion data file=%s (%d records, format %d)\n", fileName, count, d.cvtFormatOrCurrent())
	if len(warnings) > 0 {
		return fmt.Errorf("the file was created, but %d warnings were found", len(warnings))
	}
	return nil
}

// createDatamodel writes the VSS-tools YAML file of one imported domain, and returns the name of the file.
// content is complete (with branches) or leaf.
func (d *DCT) createDatamodel(domain string, content string, outDir string) (string, error) {
	names, err := d.getDomainTableNames()
	if err != nil {
		return "", err
	}
	if !domainTable(names, domain) {
		return "", fmt.Errorf("%s is not an existing domain. Existing domains: %s", domain, getTableNameList(names))
	}
	if content != "complete" && content != "leaf" {
		return "", fmt.Errorf("invalid content %q, must be complete or leaf", content)
	}
	nodes, err := d.readDomain(domain)
	if err != nil {
		return "", err
	}
	fileName := outPath(outDir, "Datamodel-"+domain+".yaml")
	if err = writeYamlFile(fileName, nodes, content == "complete"); err != nil {
		return "", err
	}
	return fileName, nil
}

func (d *DCT) runDatamodel(domain string, content string, outDir string) error {
	fmt.Fprintf(d.out, "Create a VSS tree file in YAML format.\n")
	names, err := d.getDomainTableNames()
	if err != nil {
		return err
	}
	if domain == "" {
		if domain, err = d.prompt(fmt.Sprintf("Existing domains=%s. Select domain: ", getTableNameList(names))); err != nil {
			return err
		}
	}
	if !domainTable(names, domain) {
		return fmt.Errorf("%s is not an existing domain. Existing domains: %s", domain, getTableNameList(names))
	}
	if content == "" {
		if content, err = d.prompt("Complete tree (complete), or leafs only (leaf): "); err != nil {
			return err
		}
	}
	fileName, err := d.createDatamodel(domain, content, outDir)
	if err != nil {
		return err
	}
	fmt.Fprintf(d.out, "VSS file %s created.\n", fileName)
	return nil
}
func run(args []string, stdin io.Reader, stdout io.Writer) error {
	parser := argparse.NewParser("DomainConversionTool", "Domain Conversion Tool")
	taskSelector := parser.Selector("t", "taskSelector", []string{"domains", "datamodel", "import", "join", "createfiles", "gui"}, &argparse.Options{Required: false,
		Help: "Tasks to select between are domains, datamodel, import, join, createfiles, or gui (a graphical user interface in the browser)", Default: "import"})
	dctDb := parser.String("d", "dbfile", &argparse.Options{Required: false, Help: "DCT database filename", Default: "DCT.db"})
	file := parser.String("f", "file", &argparse.Options{Required: false,
		Help: "Input file: domain description file for import, mapping file for join. If not given it is asked for."})
	domain := parser.String("n", "domain", &argparse.Options{Required: false,
		Help: "import: domain name overriding the Domain header of the file. datamodel: the domain to create the file for."})
	content := parser.String("c", "content", &argparse.Options{Required: false, Help: "datamodel: complete (with branches) or leaf"})
	outDir := parser.String("o", "outdir", &argparse.Options{Required: false, Help: "Directory for generated files, default is the current directory"})
	normalCapture := parser.String("", "normalcapture", &argparse.Options{Required: false,
		Help: fmt.Sprintf("join: default normal capture period of vehicle signals that do not define normal-capture, in ms (or with unit ms or s). 0 means no read requests. Built in default is %d ms", defaultNormalCaptureMs)})
	fastCapture := parser.String("", "fastcapture", &argparse.Options{Required: false,
		Help: fmt.Sprintf("join: default fast capture period of vehicle signals that do not define fast-capture, in ms (or with unit ms or s). 0 means no read requests. Built in default is %d ms", defaultFastCaptureMs)})
	cvtFormat := parser.Int("", "cvtformat", &argparse.Options{Required: false, Default: cvtFormatCurrent,
		Help: fmt.Sprintf("createfiles: format of the conversion file, %d is the old format without header and capture periods, which is read by the feeders that have not been updated", cvtFormatLegacy)})
	port := parser.Int("", "port", &argparse.Options{Required: false, Default: 0, Help: "gui: the port of the user interface, a free port is selected by default"})
	noBrowser := parser.Flag("", "nobrowser", &argparse.Options{Required: false, Help: "gui: do not start the browser, only print the address"})
	unitFile := parser.String("u", "unitscaling", &argparse.Options{Required: false, Help: "Unit scaling file", Default: "UnitScaling.yaml"})
	if err := parser.Parse(args); err != nil {
		return errors.New(parser.Usage(err))
	}
	if *taskSelector == "gui" {
		if *port < 0 || *port > 65535 {
			return fmt.Errorf("option port: %d is not a port number", *port)
		}
		return runGUI(guiOptions{DBFile: *dctDb, OutDir: *outDir, UnitScaling: *unitFile, Port: *port, NoBrowser: *noBrowser}, stdout)
	}
	if *outDir != "" {
		if err := os.MkdirAll(*outDir, 0755); err != nil {
			return err
		}
	}
	captureDef, err := captureDefaultsFromOptions(*normalCapture, *fastCapture)
	if err != nil {
		return err
	}
	if *cvtFormat != cvtFormatLegacy && *cvtFormat != cvtFormatCurrent {
		return fmt.Errorf("option cvtformat: unsupported format %d, supported are %d and %d", *cvtFormat, cvtFormatLegacy, cvtFormatCurrent)
	}
	d := &DCT{out: stdout, in: bufio.NewReader(stdin), capture: &captureDef, cvtFormat: *cvtFormat}
	if *taskSelector == "join" {
		scales, err := loadUnitScaling(*unitFile)
		if err != nil {
			return err
		}
		d.unitScales = scales
	}
	db, err := openDB(*dctDb)
	if err != nil {
		return err
	}
	defer db.Close()
	d.db = db
	fmt.Fprintf(stdout, "Opened database %s for the task %s\n", *dctDb, *taskSelector)
	switch *taskSelector {
	case "domains":
		return d.showDomains()
	case "datamodel":
		return d.runDatamodel(*domain, *content, *outDir)
	case "import":
		return d.runImport(*file, *domain)
	case "join":
		return d.runJoin(*file, *outDir)
	case "createfiles":
		return d.runCreateFiles(*outDir)
	}
	return errors.New("unsupported task")
}

func main() {
	if err := run(os.Args, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "\nError: %s\n", strings.TrimRight(err.Error(), "\n"))
		os.Exit(1)
	}
}
