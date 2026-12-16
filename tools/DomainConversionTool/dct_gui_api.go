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
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const maxMessages = 30

// messages returns the lines that an operation printed, but no more than maxMessages.
func messages(buf *bytes.Buffer) []string {
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > maxMessages {
		more := len(lines) - maxMessages
		lines = append(lines[:maxMessages], fmt.Sprintf("... and %d more messages", more))
	}
	if lines == nil {
		lines = []string{}
	}
	return lines
}

// view returns a copy of the DCT that prints its messages to buf. The caller must hold the lock.
func (s *guiServer) view(buf *bytes.Buffer) *DCT {
	v := *s.dct
	v.out = buf
	return &v
}

// ---- state ----

type guiFile struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"` // cvt, scaling or datamodel
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

type stepStatus struct {
	ID     string `json:"id"`
	Status string `json:"status"` // done, ready or blocked
	Reason string `json:"reason,omitempty"`
}

type guiJoin struct {
	North  string `json:"north"`
	South  string `json:"south"`
	Pairs  int    `json:"pairs"`
	Failed int    `json:"failed"`
}

// guiFileKind tells which of the files of the tool a name is. The tool only gives out files that it has the names of.
func guiFileKind(name string) string {
	if name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return ""
	}
	switch {
	case strings.HasSuffix(name, ".cvt"):
		return "cvt"
	case strings.HasPrefix(name, "Scaling-") && strings.HasSuffix(name, ".json"):
		return "scaling"
	case strings.HasPrefix(name, "Datamodel-") && strings.HasSuffix(name, ".yaml"):
		return "datamodel"
	}
	return ""
}

func (s *guiServer) outputFiles() []guiFile {
	files := []guiFile{}
	entries, err := os.ReadDir(s.settings.OutDir)
	if err != nil {
		return files
	}
	for _, e := range entries {
		kind := guiFileKind(e.Name())
		if kind == "" || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, guiFile{Name: e.Name(), Kind: kind, Size: info.Size(), Modified: info.ModTime().Format(time.RFC3339)})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files
}

func (s *guiServer) unitScalingState() map[string]interface{} {
	list, err := loadUnitScaling(s.settings.UnitScaling)
	if err != nil {
		return map[string]interface{}{"ok": false, "error": err.Error()}
	}
	return map[string]interface{}{"ok": true, "entries": len(list)}
}

func (s *guiServer) steps(domains []DomainSummary, join guiJoin, files []guiFile) []stepStatus {
	has := func(name string) bool {
		for _, f := range files {
			if f.Name == name {
				return true
			}
		}
		return false
	}
	st := []stepStatus{{ID: "setup", Status: "done"}}
	switch {
	case len(domains) >= 2:
		st = append(st, stepStatus{ID: "import", Status: "done"})
	default:
		st = append(st, stepStatus{ID: "import", Status: "ready"})
	}
	switch {
	case join.North != "":
		st = append(st, stepStatus{ID: "join", Status: "done"})
	case len(domains) < 2:
		st = append(st, stepStatus{ID: "join", Status: "blocked", Reason: "Two domains must be imported first, one for the VSS (northbound) side and one for the vehicle (southbound) side."})
	default:
		st = append(st, stepStatus{ID: "join", Status: "ready"})
	}
	switch {
	case join.North == "":
		st = append(st, stepStatus{ID: "files", Status: "blocked", Reason: "The domains must be joined first."})
	case has(join.North + "-" + join.South + ".cvt"):
		st = append(st, stepStatus{ID: "files", Status: "done"})
	default:
		st = append(st, stepStatus{ID: "files", Status: "ready"})
	}
	switch {
	case join.North != "" && has("Datamodel-"+join.North+"-"+join.South+".yaml"):
		st = append(st, stepStatus{ID: "tree", Status: "done"})
	case len(domains) == 0:
		st = append(st, stepStatus{ID: "tree", Status: "blocked", Reason: "A domain must be imported first."})
	default:
		st = append(st, stepStatus{ID: "tree", Status: "ready"})
	}
	return st
}

func (s *guiServer) handleState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	domains, err := s.dct.domainSummaries()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	var join guiJoin
	if page, err := s.dct.listPairs("", false, 0, 1); err == nil && page.NorthDomain != "" {
		join = guiJoin{North: page.NorthDomain, South: page.SouthDomain, Pairs: page.Total, Failed: page.Failed}
	}
	files := s.outputFiles()
	_, outErr := os.Stat(s.settings.OutDir)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"settings":    s.settings,
		"outDirExist": outErr == nil,
		"unitScaling": s.unitScalingState(),
		"domains":     domains,
		"join":        join,
		"files":       files,
		"steps":       s.steps(domains, join, files),
		"defaults": map[string]int{"normalMs": builtInCaptureDefaults.NormalMs, "fastMs": builtInCaptureDefaults.FastMs,
			"formatCurrent": cvtFormatCurrent, "formatLegacy": cvtFormatLegacy},
		"os": runtime.GOOS,
	})
}

// ---- settings ----

func (s *guiServer) handleSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DBFile      *string `json:"dbFile"`
		OutDir      *string `json:"outDir"`
		UnitScaling *string `json:"unitScaling"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	abs := func(p string) (string, error) {
		if strings.TrimSpace(p) == "" {
			return "", errors.New("the name is empty")
		}
		return filepath.Abs(p)
	}
	if req.UnitScaling != nil {
		p, err := abs(*req.UnitScaling)
		if err != nil {
			fail(w, http.StatusBadRequest, fmt.Errorf("unit scaling file: %w", err))
			return
		}
		if _, err = loadUnitScaling(p); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		s.settings.UnitScaling = p
	}
	if req.OutDir != nil {
		p, err := abs(*req.OutDir)
		if err != nil {
			fail(w, http.StatusBadRequest, fmt.Errorf("output directory: %w", err))
			return
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			fail(w, http.StatusBadRequest, fmt.Errorf("%s is a file, not a directory", p))
			return
		} else if err != nil {
			if st, err := os.Stat(filepath.Dir(p)); err != nil || !st.IsDir() {
				fail(w, http.StatusBadRequest, fmt.Errorf("the directory %s does not exist", filepath.Dir(p)))
				return
			}
		}
		s.settings.OutDir = p
	}
	if req.DBFile != nil {
		p, err := abs(*req.DBFile)
		if err != nil {
			fail(w, http.StatusBadRequest, fmt.Errorf("database file: %w", err))
			return
		}
		if p != s.settings.DBFile {
			if err = s.openDatabase(p); err != nil {
				fail(w, http.StatusBadRequest, err)
				return
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- file browser ----

type fsEntry struct {
	Name  string `json:"name"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size"`
}

func (s *guiServer) handleFS(w http.ResponseWriter, r *http.Request) {
	dir := r.URL.Query().Get("path")
	s.mu.Lock()
	shortcuts := []map[string]string{{"name": "Output directory", "path": s.settings.OutDir}}
	shortcuts = append(shortcuts, map[string]string{"name": "Database directory", "path": filepath.Dir(s.settings.DBFile)})
	s.mu.Unlock()
	if cwd, err := os.Getwd(); err == nil {
		shortcuts = append(shortcuts, map[string]string{"name": "Working directory", "path": cwd})
	}
	if home, err := os.UserHomeDir(); err == nil {
		shortcuts = append(shortcuts, map[string]string{"name": "Home", "path": home})
	}
	resp := map[string]interface{}{"shortcuts": shortcuts, "sep": string(filepath.Separator)}
	if runtime.GOOS == "windows" {
		var drives []string
		for c := 'A'; c <= 'Z'; c++ {
			if _, err := os.Stat(string(c) + `:\`); err == nil {
				drives = append(drives, string(c)+`:\`)
			}
		}
		resp["roots"] = drives
	} else {
		resp["roots"] = []string{"/"}
	}
	if strings.TrimSpace(dir) == "" {
		dir = s.settings.OutDir
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	// an input that is not a directory, e.g. a file name, shows the directory that it is in
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		abs = filepath.Dir(abs)
	}
	for {
		if st, err := os.Stat(abs); err == nil && st.IsDir() {
			break
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			break
		}
		abs = parent
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	list := make([]fsEntry, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		isDir := e.IsDir()
		if !isDir && e.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(abs, e.Name())); err == nil && st.IsDir() {
				isDir = true
			}
		}
		list = append(list, fsEntry{Name: e.Name(), IsDir: isDir, Size: info.Size()})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].IsDir != list[j].IsDir {
			return list[i].IsDir
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	truncated := false
	if len(list) > 3000 {
		list, truncated = list[:3000], true
	}
	resp["path"], resp["parent"], resp["entries"], resp["truncated"] = abs, filepath.Dir(abs), list, truncated
	if filepath.Dir(abs) == abs {
		resp["parent"] = ""
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *guiServer) handleInspect(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if strings.TrimSpace(p) == "" {
		fail(w, http.StatusBadRequest, errors.New("no file given"))
		return
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, inspectFile(abs))
}

// ---- import ----

func (s *guiServer) handleImport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		File   string `json:"file"`
		Domain string `json:"domain"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.File) == "" {
		fail(w, http.StatusBadRequest, errors.New("select a file to import"))
		return
	}
	abs, err := filepath.Abs(req.File)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var buf bytes.Buffer
	res, err := s.view(&buf).importFile(abs, strings.TrimSpace(req.Domain))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"domain": res.Domain, "imported": res.Imported, "duplicates": res.Duplicates, "captureUpdated": res.CaptureUpdated,
		"ignored": res.Ignored, "messages": messages(&buf),
	})
}

func (s *guiServer) handleSignals(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s.mu.Lock()
	defer s.mu.Unlock()
	page, err := s.dct.listSignals(q.Get("domain"), q.Get("filter"), queryInt(r, "offset", 0), queryInt(r, "limit", 100))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// ---- join ----

func (s *guiServer) handleJoin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		File          string `json:"file"`
		NormalCapture string `json:"normalCapture"`
		FastCapture   string `json:"fastCapture"`
		Preview       bool   `json:"preview"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.File) == "" {
		fail(w, http.StatusBadRequest, errors.New("select a mapping file"))
		return
	}
	abs, err := filepath.Abs(req.File)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	def, err := captureDefaultsFromOptions(strings.TrimSpace(req.NormalCapture), strings.TrimSpace(req.FastCapture))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if req.Preview {
		p, err := s.dct.previewMapping(abs)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, p)
		return
	}
	scales, err := loadUnitScaling(s.settings.UnitScaling)
	if err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("%w (select the unit scaling file in the setup)", err))
		return
	}
	if err = os.MkdirAll(s.settings.OutDir, 0755); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var buf bytes.Buffer
	v := s.view(&buf)
	v.unitScales, v.capture = scales, &def
	res, err := v.join(abs, s.settings.OutDir)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"north": res.NorthDomain, "south": res.SouthDomain, "pairs": res.Pairs,
		"failed": nonNil(res.Failed), "skipped": nonNil(res.Skipped),
		"normalDefaulted": res.NormalDefaulted, "fastDefaulted": res.FastDefaulted, "northCapture": res.NorthCapture,
		"captureWarnings": nonNil(res.CaptureWarnings), "messages": messages(&buf),
		"scalingFile": filepath.Base(res.ScalingFile), "datamodelFile": filepath.Base(res.DatamodelFile),
		"defaults": def,
	})
}

func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func (s *guiServer) handlePairs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s.mu.Lock()
	defer s.mu.Unlock()
	page, err := s.dct.listPairs(q.Get("filter"), q.Get("failed") == "1", queryInt(r, "offset", 0), queryInt(r, "limit", 100))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// ---- create files ----

func (s *guiServer) handleCreateFiles(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Format int `json:"format"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Format == 0 {
		req.Format = cvtFormatCurrent
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.settings.OutDir, 0755); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var buf bytes.Buffer
	v := s.view(&buf)
	v.cvtFormat = req.Format
	file, count, warnings, err := v.createFeederFile(s.settings.OutDir)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"file": filepath.Base(file), "records": count, "format": req.Format, "warnings": nonNil(warnings)})
}

func (s *guiServer) handleCvt(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	name := q.Get("name")
	if guiFileKind(name) != "cvt" {
		fail(w, http.StatusBadRequest, errors.New("not a conversion file"))
		return
	}
	s.mu.Lock()
	dir := s.settings.OutDir
	s.mu.Unlock()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	f, err := decodeCvt(b)
	if err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("%s: %w", name, err))
		return
	}
	filter := strings.ToLower(q.Get("filter"))
	offset, limit := queryInt(r, "offset", 0), queryInt(r, "limit", 100)
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	var matching []CvtRecord
	for _, rec := range f.Records {
		if filter == "" || strings.Contains(strings.ToLower(rec.Name), filter) {
			matching = append(matching, rec)
		}
	}
	if offset < 0 || offset > len(matching) {
		offset = 0
	}
	end := offset + limit
	if end > len(matching) {
		end = len(matching)
	}
	page := matching[offset:end]
	if page == nil {
		page = []CvtRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"format": f.Format, "total": len(matching), "all": len(f.Records), "offset": offset, "records": page})
}

// ---- datamodel and files ----

func (s *guiServer) handleDatamodel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain  string `json:"domain"`
		Content string `json:"content"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.settings.OutDir, 0755); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	file, err := s.dct.createDatamodel(req.Domain, req.Content, s.settings.OutDir)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"file": filepath.Base(file)})
}

const maxPreviewBytes = 300 << 10

func (s *guiServer) handleFile(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if guiFileKind(name) == "" {
		fail(w, http.StatusBadRequest, errors.New("not a file that the tool has created"))
		return
	}
	s.mu.Lock()
	dir := s.settings.OutDir
	s.mu.Unlock()
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	defer f.Close()
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
		buf := new(bytes.Buffer)
		buf.ReadFrom(f)
		w.Write(buf.Bytes())
		return
	}
	if guiFileKind(name) == "cvt" {
		fail(w, http.StatusBadRequest, errors.New("a conversion file is binary, use the inspector"))
		return
	}
	buf := make([]byte, maxPreviewBytes+1)
	n, _ := f.Read(buf)
	truncated := n > maxPreviewBytes
	if truncated {
		n = maxPreviewBytes
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"name": name, "text": strings.ToValidUTF8(string(buf[:n]), "\uFFFD"), "truncated": truncated})
}

// ---- documentation ----

func (s *guiServer) handleDocs(w http.ResponseWriter, r *http.Request) {
	type entry struct {
		ID     string `json:"id"`
		Title  string `json:"title"`
		Level  int    `json:"level"`
		Parent string `json:"parent,omitempty"`
	}
	list := make([]entry, 0, len(s.docs.Sections))
	for _, sec := range s.docs.Sections {
		list = append(list, entry{sec.ID, sec.Title, sec.Level, sec.Parent})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"sections": list, "phases": s.docs.Phases})
}

func (s *guiServer) handleDocSection(w http.ResponseWriter, r *http.Request) {
	sec := s.docs.section(r.URL.Query().Get("id"))
	if sec == nil {
		fail(w, http.StatusNotFound, errors.New("no such section"))
		return
	}
	writeJSON(w, http.StatusOK, sec)
}

func (s *guiServer) handleDocPhase(w http.ResponseWriter, r *http.Request) {
	phase, ok := s.docs.Phases[r.URL.Query().Get("name")]
	if !ok {
		fail(w, http.StatusNotFound, errors.New("no such step"))
		return
	}
	var primary, related []*DocSection
	for _, id := range phase.Primary {
		if sec := s.docs.section(id); sec != nil {
			primary = append(primary, sec)
		}
	}
	for _, id := range phase.Related {
		if sec := s.docs.section(id); sec != nil {
			related = append(related, &DocSection{ID: sec.ID, Title: sec.Title, Level: sec.Level})
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"sections": primary, "related": related})
}

func (s *guiServer) handleDocSearch(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{"hits": s.docs.search(r.URL.Query().Get("q"))})
}

func (s *guiServer) handleQuit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	s.quitOnce.Do(func() { close(s.quit) })
}
