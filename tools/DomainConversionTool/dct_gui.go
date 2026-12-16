/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
**/

package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// The graphical user interface is a web page that is served by the tool to the browser of the same computer.
// The files of the page are embedded in the program.
//
//go:embed gui
var guiFiles embed.FS

const (
	guiCookie   = "dct_session"
	guiHeader   = "X-DCT-Request"
	maxJSONBody = 1 << 20
)

type guiOptions struct {
	DBFile      string
	OutDir      string
	UnitScaling string
	Port        int
	NoBrowser   bool
}

type guiSettings struct {
	DBFile      string `json:"dbFile"`
	OutDir      string `json:"outDir"`
	UnitScaling string `json:"unitScaling"`
}

// guiServer holds the state of a session of the user interface. The operations are done one at a time.
type guiServer struct {
	mu       sync.Mutex
	settings guiSettings
	dct      *DCT
	token    string
	port     int
	docs     *Docs
	static   fs.FS
	quit     chan struct{}
	quitOnce sync.Once
}

func newGUIServer(o guiOptions) (*guiServer, error) {
	s := &guiServer{quit: make(chan struct{}), docs: parseDocs(readmeText)}
	var err error
	if s.static, err = fs.Sub(guiFiles, "gui"); err != nil {
		return nil, err
	}
	raw := make([]byte, 16)
	if _, err = rand.Read(raw); err != nil {
		return nil, err
	}
	s.token = hex.EncodeToString(raw)
	if s.settings.DBFile, err = filepath.Abs(orDefault(o.DBFile, "DCT.db")); err != nil {
		return nil, err
	}
	if s.settings.OutDir, err = filepath.Abs(orDefault(o.OutDir, ".")); err != nil {
		return nil, err
	}
	s.settings.UnitScaling = resolveUnitScaling(orDefault(o.UnitScaling, "UnitScaling.yaml"))
	if err = s.openDatabase(s.settings.DBFile); err != nil {
		return nil, err
	}
	return s, nil
}

func orDefault(v string, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

// resolveUnitScaling makes the name absolute. The default file is also looked for next to the program,
// so that the interface can be started from any directory.
func resolveUnitScaling(name string) string {
	abs, err := filepath.Abs(name)
	if err != nil {
		return name
	}
	if !fileExists(abs) && name == "UnitScaling.yaml" {
		if exe, err := os.Executable(); err == nil {
			if alt := filepath.Join(filepath.Dir(exe), name); fileExists(alt) {
				return alt
			}
		}
	}
	return abs
}

// openDatabase opens the database file and makes it the current one. The earlier one is kept if it fails.
func (s *guiServer) openDatabase(file string) error {
	if st, err := os.Stat(filepath.Dir(file)); err != nil || !st.IsDir() {
		return fmt.Errorf("the directory %s does not exist", filepath.Dir(file))
	}
	if st, err := os.Stat(file); err == nil && st.IsDir() {
		return fmt.Errorf("%s is a directory", file)
	}
	db, err := openDB(file)
	if err != nil {
		return err
	}
	if s.dct != nil && s.dct.db != nil {
		s.dct.db.Close()
	}
	s.dct = &DCT{db: db, out: io.Discard}
	s.settings.DBFile = file
	return nil
}

func (s *guiServer) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dct != nil && s.dct.db != nil {
		s.dct.db.Close()
		s.dct.db = nil
	}
}

// ---- security ----
//
// The server only listens on the loopback interface, but any web page that the user visits can send requests to it.
// A request must therefore have the secret key, which is only known to the browser that the tool started (it is in a cookie that
// the browser does not send to other sites), come from the right host, and for changes have a header that a web page of
// another site cannot add without the server's permission.

func (s *guiServer) hostAllowed(hostport string) bool {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = hostport, ""
	}
	switch host {
	case "127.0.0.1", "localhost", "::1", "[::1]":
	default:
		return false
	}
	return s.port == 0 || port == fmt.Sprint(s.port)
}

func (s *guiServer) tokenMatches(v string) bool {
	return subtle.ConstantTimeCompare([]byte(v), []byte(s.token)) == 1
}

func (s *guiServer) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		if !s.hostAllowed(r.Host) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.Header.Get(guiHeader) != "1" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			if o := r.Header.Get("Origin"); o != "" {
				u, err := url.Parse(o)
				if err != nil || !s.hostAllowed(u.Host) {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
			}
		}
		if key := r.URL.Query().Get("key"); key != "" && r.URL.Path == "/" {
			if !s.tokenMatches(key) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: guiCookie, Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		c, err := r.Cookie(guiCookie)
		if err != nil || !s.tokenMatches(c.Value) {
			http.Error(w, "This page needs the address that the Domain Conversion Tool printed when it started, including the key.", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---- routing ----

func (s *guiServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("POST /api/settings", s.handleSettings)
	mux.HandleFunc("GET /api/fs", s.handleFS)
	mux.HandleFunc("GET /api/inspect", s.handleInspect)
	mux.HandleFunc("POST /api/import", s.handleImport)
	mux.HandleFunc("GET /api/signals", s.handleSignals)
	mux.HandleFunc("POST /api/join", s.handleJoin)
	mux.HandleFunc("GET /api/pairs", s.handlePairs)
	mux.HandleFunc("POST /api/createfiles", s.handleCreateFiles)
	mux.HandleFunc("GET /api/cvt", s.handleCvt)
	mux.HandleFunc("POST /api/datamodel", s.handleDatamodel)
	mux.HandleFunc("GET /api/file", s.handleFile)
	mux.HandleFunc("GET /api/docs", s.handleDocs)
	mux.HandleFunc("GET /api/docs/section", s.handleDocSection)
	mux.HandleFunc("GET /api/docs/phase", s.handleDocPhase)
	mux.HandleFunc("GET /api/docs/search", s.handleDocSearch)
	mux.HandleFunc("POST /api/quit", s.handleQuit)
	mux.HandleFunc("GET /doc-img/{name}", s.handleDocImage)
	mux.HandleFunc("GET /{file...}", s.handleStatic)
	return s.guard(mux)
}

var contentTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".png":  "image/png",
	".svg":  "image/svg+xml",
}

func (s *guiServer) handleStatic(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if name == "favicon.ico" {
		w.WriteHeader(http.StatusNoContent) // the page has no icon, this keeps the browser from reporting an error
		return
	}
	if name == "" {
		name = "index.html"
	}
	if strings.Contains(name, "/") || strings.HasPrefix(name, ".") || name == "img" {
		http.NotFound(w, r)
		return
	}
	b, err := fs.ReadFile(s.static, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if ct, ok := contentTypes[path.Ext(name)]; ok {
		w.Header().Set("Content-Type", ct)
	}
	w.Write(b)
}

func (s *guiServer) handleDocImage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" || strings.ContainsAny(name, "/\\") || strings.HasPrefix(name, ".") {
		http.NotFound(w, r)
		return
	}
	b, err := fs.ReadFile(s.static, "img/"+name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if ct, ok := contentTypes[path.Ext(name)]; ok {
		w.Header().Set("Content-Type", ct)
	}
	w.Write(b)
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	w.Write(b)
}

func fail(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func readJSON(w http.ResponseWriter, r *http.Request, v interface{}) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		fail(w, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return false
	}
	return true
}

func queryInt(r *http.Request, name string, def int) int {
	var n int
	if _, err := fmt.Sscanf(r.URL.Query().Get(name), "%d", &n); err != nil {
		return def
	}
	return n
}

// ---- running ----

func openBrowser(u string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	case "darwin":
		return exec.Command("open", u).Start()
	}
	return exec.Command("xdg-open", u).Start()
}

// runGUI serves the user interface until the user stops it, or the program is interrupted.
func runGUI(o guiOptions, stdout io.Writer) error {
	s, err := newGUIServer(o)
	if err != nil {
		return err
	}
	defer s.close()
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", o.Port))
	if err != nil {
		return fmt.Errorf("could not start the user interface: %w", err)
	}
	s.port = ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute, WriteTimeout: 10 * time.Minute, IdleTimeout: time.Minute}
	address := fmt.Sprintf("http://127.0.0.1:%d/?key=%s", s.port, s.token)
	fmt.Fprintf(stdout, "Domain Conversion Tool user interface: %s\n", address)
	fmt.Fprintf(stdout, "Use Ctrl-C, or the Stop button of the page, to stop it.\n")
	if !o.NoBrowser {
		if err = openBrowser(address); err != nil {
			fmt.Fprintf(stdout, "The browser could not be started (%v), open the address above in a browser.\n", err)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err = <-errc:
		return err
	case <-ctx.Done():
	case <-s.quit:
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(shutdown)
	fmt.Fprintf(stdout, "Stopped.\n")
	return nil
}
