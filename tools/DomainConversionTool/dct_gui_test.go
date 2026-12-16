/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
* Tests of the graphical user interface server: security, the API, and the helpers that it uses.
**/
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---- helpers ----

type guiTest struct {
	t   *testing.T
	s   *guiServer
	ts  *httptest.Server
	dir string
	c   *http.Client
}

func newGUITest(t *testing.T) *guiTest {
	t.Helper()
	dir := t.TempDir()
	unit, _ := filepath.Abs("UnitScaling.yaml")
	s, err := newGUIServer(guiOptions{DBFile: filepath.Join(dir, "gui.db"), OutDir: filepath.Join(dir, "out"), UnitScaling: unit})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	u, _ := url.Parse(ts.URL)
	s.port = mustPort(u.Host)
	t.Cleanup(func() { ts.Close(); s.close() })
	g := &guiTest{t: t, s: s, ts: ts, dir: dir}
	g.c = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// log in the way the browser does, with the address that the tool prints
	resp, err := g.c.Get(ts.URL + "/?key=" + s.token)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	jar := resp.Cookies()
	if resp.StatusCode != http.StatusSeeOther || len(jar) != 1 {
		t.Fatalf("login gave %d with %d cookies", resp.StatusCode, len(jar))
	}
	g.c.Jar = newJar(u, jar)
	return g
}

func mustPort(hostport string) int {
	var p int
	fmt.Sscanf(hostport[strings.LastIndex(hostport, ":")+1:], "%d", &p)
	return p
}

type simpleJar struct {
	u       *url.URL
	cookies []*http.Cookie
}

func newJar(u *url.URL, c []*http.Cookie) *simpleJar     { return &simpleJar{u, c} }
func (j *simpleJar) SetCookies(*url.URL, []*http.Cookie) {}
func (j *simpleJar) Cookies(*url.URL) []*http.Cookie     { return j.cookies }

func (g *guiTest) do(method, path string, body interface{}) (int, []byte) {
	g.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, g.ts.URL+path, rd)
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(guiHeader, "1")
	}
	resp, err := g.c.Do(req)
	if err != nil {
		g.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func (g *guiTest) get(path string, v interface{}) {
	g.t.Helper()
	code, b := g.do("GET", path, nil)
	if code != 200 {
		g.t.Fatalf("GET %s: %d %s", path, code, b)
	}
	if v != nil {
		if err := json.Unmarshal(b, v); err != nil {
			g.t.Fatalf("GET %s: %v\n%s", path, err, b)
		}
	}
}

func (g *guiTest) post(path string, body interface{}, v interface{}) int {
	g.t.Helper()
	code, b := g.do("POST", path, body)
	if v != nil {
		json.Unmarshal(b, v)
	}
	return code
}

func (g *guiTest) write(name, content string) string {
	p := filepath.Join(g.dir, name)
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		g.t.Fatal(err)
	}
	return p
}

func (g *guiTest) importBoth() {
	g.t.Helper()
	for _, f := range []string{g.write("n.yaml", captureNorth()), g.write("s.yaml", captureSouth)} {
		if code := g.post("/api/import", map[string]string{"file": f}, nil); code != 200 {
			g.t.Fatalf("import %s: %d", f, code)
		}
	}
}

// ---- security ----

func TestGUIRequiresTheKey(t *testing.T) {
	g := newGUITest(t)
	plain := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, p := range []string{"/", "/api/state", "/app.js", "/api/fs", "/api/docs"} {
		resp, err := plain.Get(g.ts.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without the key gave %d, want 401", p, resp.StatusCode)
		}
	}
	resp, _ := plain.Get(g.ts.URL + "/?key=wrong")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || len(resp.Cookies()) != 0 {
		t.Errorf("a wrong key gave %d and %d cookies", resp.StatusCode, len(resp.Cookies()))
	}
	// the key in the address of other pages gives nothing
	resp, _ = plain.Get(g.ts.URL + "/api/state?key=" + g.s.token)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("the key is only accepted for the start page, got %d", resp.StatusCode)
	}
	// the login cookie must not reach other sites or scripts
	resp, _ = plain.Get(g.ts.URL + "/?key=" + g.s.token)
	resp.Body.Close()
	c := resp.Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
		t.Errorf("cookie attributes: %+v", c)
	}
}

func TestGUIRejectsOtherHosts(t *testing.T) {
	g := newGUITest(t)
	for _, host := range []string{"evil.example", "evil.example:" + fmt.Sprint(g.s.port), "127.0.0.1.evil.example", "127.0.0.1:1", "[::2]"} {
		req, _ := http.NewRequest("GET", g.ts.URL+"/api/state", nil)
		req.Host = host
		resp, err := g.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("host %q gave %d, a name that is not the computer itself must be rejected (DNS rebinding)", host, resp.StatusCode)
		}
	}
	for _, host := range []string{"127.0.0.1:" + fmt.Sprint(g.s.port), "localhost:" + fmt.Sprint(g.s.port)} {
		req, _ := http.NewRequest("GET", g.ts.URL+"/api/state", nil)
		req.Host = host
		resp, _ := g.c.Do(req)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Errorf("host %q gave %d", host, resp.StatusCode)
		}
	}
}

func TestGUIChangesNeedTheHeaderAndJSON(t *testing.T) {
	g := newGUITest(t)
	send := func(mutate func(*http.Request)) int {
		req, _ := http.NewRequest("POST", g.ts.URL+"/api/settings", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(guiHeader, "1")
		mutate(req)
		resp, err := g.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := send(func(*http.Request) {}); c != 200 {
		t.Fatalf("a correct request gave %d", c)
	}
	cases := map[string]func(*http.Request){
		"no header":         func(r *http.Request) { r.Header.Del(guiHeader) },
		"form content type": func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") },
		"text/plain":        func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
		"foreign origin":    func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
	}
	for name, m := range cases {
		if c := send(m); c != http.StatusForbidden {
			t.Errorf("%s gave %d, want 403", name, c)
		}
	}
	if c := send(func(r *http.Request) { r.Header.Set("Origin", g.ts.URL) }); c != 200 {
		t.Errorf("the own origin gave %d", c)
	}
	// the endpoints that only read must not change anything when called with the other methods
	req, _ := http.NewRequest("DELETE", g.ts.URL+"/api/state", nil)
	resp, _ := g.c.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("DELETE gave %d", resp.StatusCode)
	}
}

func TestGUISecurityHeadersAndStaticFiles(t *testing.T) {
	g := newGUITest(t)
	resp, _ := g.c.Get(g.ts.URL + "/")
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(b), "Domain Conversion Tool") {
		t.Fatalf("start page: %d", resp.StatusCode)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe") {
		t.Errorf("content security policy: %s", csp)
	}
	if resp.Header.Get("X-Frame-Options") != "DENY" || resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("headers: %v", resp.Header)
	}
	if strings.Contains(string(b), "<script>") || strings.Contains(string(b), "onclick=") || strings.Contains(string(b), "style=") {
		t.Error("the page must not have inline scripts or styles, the policy does not allow them")
	}
	for _, p := range []string{"/app.js", "/style.css", "/util.js", "/help.js", "/widgets.js", "/steps1.js", "/steps2.js"} {
		code, body := g.do("GET", p, nil)
		if code != 200 || len(body) == 0 {
			t.Errorf("%s gave %d", p, code)
		}
	}
	for _, p := range []string{"/img", "/img/x.png", "/../dct_gui.go", "/.hidden", "/nothere.js", "/%2e%2e/README.md", "/doc-img/..%2f..%2fREADME.md", "/doc-img/x.png"} {
		if code, _ := g.do("GET", p, nil); code != 404 && code != 400 && code != 301 && code != 307 { // 301 and 307 are redirects to a cleaned path, which is then not found
			t.Errorf("%s gave %d", p, code)
		}
	}
	if code, body := g.do("GET", "/doc-img/Signal-mapping.png", nil); code != 200 || len(body) < 1000 {
		t.Errorf("picture: %d %d bytes", code, len(body))
	}
	if code, _ := g.do("GET", "/favicon.ico", nil); code != 204 {
		t.Errorf("favicon gave %d", code)
	}
}

// The files that are served by name must be files that the tool created, in the output directory only.
func TestGUIFileAccessIsLimited(t *testing.T) {
	g := newGUITest(t)
	os.MkdirAll(filepath.Join(g.dir, "out"), 0755)
	secret := g.write("secret.txt", "secret")
	os.WriteFile(filepath.Join(g.dir, "out", "Datamodel-A.yaml"), []byte("ok: 1\n"), 0644)
	os.WriteFile(filepath.Join(g.dir, "out", "notes.txt"), []byte("x"), 0644)
	for _, name := range []string{"../secret.txt", secret, "notes.txt", "..\\secret.txt", "Datamodel-A.yaml/../../secret.txt", "", ".cvt", "/etc/passwd", "../out/Datamodel-A.yaml"} {
		if code, _ := g.do("GET", "/api/file"+q(map[string]string{"name": name}), nil); code == 200 {
			t.Errorf("name %q was served", name)
		}
		if code, _ := g.do("GET", "/api/file"+q(map[string]string{"name": name, "download": "1"}), nil); code == 200 {
			t.Errorf("download of %q was served", name)
		}
		if code, _ := g.do("GET", "/api/cvt"+q(map[string]string{"name": name}), nil); code == 200 {
			t.Errorf("cvt %q was served", name)
		}
	}
	var r struct{ Text string }
	g.get("/api/file?name=Datamodel-A.yaml", &r)
	if r.Text != "ok: 1\n" {
		t.Errorf("got %q", r.Text)
	}
	code, b := g.do("GET", "/api/file?name=Datamodel-A.yaml&download=1", nil)
	if code != 200 || string(b) != "ok: 1\n" {
		t.Errorf("download: %d %q", code, b)
	}
}

func q(m map[string]string) string {
	v := url.Values{}
	for k, x := range m {
		v.Set(k, x)
	}
	return "?" + v.Encode()
}

func TestGUIRejectsBadJSON(t *testing.T) {
	g := newGUITest(t)
	for name, body := range map[string]string{"not json": "{", "unknown field": `{"nope": 1}`, "wrong type": `{"file": 5}`} {
		req, _ := http.NewRequest("POST", g.ts.URL+"/api/import", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(guiHeader, "1")
		resp, _ := g.c.Do(req)
		resp.Body.Close()
		if resp.StatusCode != 400 {
			t.Errorf("%s gave %d", name, resp.StatusCode)
		}
	}
	big := `{"file": "` + strings.Repeat("a", maxJSONBody+10) + `"}`
	req, _ := http.NewRequest("POST", g.ts.URL+"/api/import", strings.NewReader(big))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(guiHeader, "1")
	resp, _ := g.c.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Errorf("a large body gave %d", resp.StatusCode)
	}
}

// ---- the work flow through the API ----

func TestGUIWorkFlow(t *testing.T) {
	g := newGUITest(t)
	var st struct {
		Steps []stepStatus
		Join  guiJoin
	}
	g.get("/api/state", &st)
	status := func(id string) string {
		for _, s := range st.Steps {
			if s.ID == id {
				return s.Status
			}
		}
		return "?"
	}
	if status("import") != "ready" || status("join") != "blocked" || status("files") != "blocked" || status("tree") != "blocked" {
		t.Errorf("at the start: %+v", st.Steps)
	}
	// what a file is
	var info FileInfo
	nfile := g.write("n.yaml", captureNorth())
	sfile := g.write("s.yaml", captureSouth)
	mfile := g.write("m.yaml", captureMap)
	g.get("/api/inspect"+q(map[string]string{"path": nfile}), &info)
	if info.Kind != "domain" || info.Domain != "N" || info.Signals != 5 {
		t.Errorf("domain file: %+v", info)
	}
	g.get("/api/inspect"+q(map[string]string{"path": sfile}), &info)
	if info.Kind != "domain" || info.Capture != 4 {
		t.Errorf("southbound file: %+v", info)
	}
	g.get("/api/inspect"+q(map[string]string{"path": mfile}), &info)
	if info.Kind != "mapping" || info.North != "N" || info.South != "S" || info.Signals != 5 {
		t.Errorf("mapping file: %+v", info)
	}
	// import
	var imp struct {
		Domain   string
		Imported int
	}
	if code := g.post("/api/import", map[string]string{"file": nfile}, &imp); code != 200 || imp.Imported != 5 || imp.Domain != "N" {
		t.Fatalf("import: %d %+v", code, imp)
	}
	g.get("/api/state", &st)
	if status("import") != "ready" || status("join") != "blocked" {
		t.Errorf("one domain: %+v", st.Steps)
	}
	g.post("/api/import", map[string]string{"file": sfile}, &imp)
	g.get("/api/state", &st)
	if status("import") != "done" || status("join") != "ready" || status("tree") != "ready" {
		t.Errorf("two domains: %+v", st.Steps)
	}
	// browsing
	var page SignalPage
	g.get("/api/signals?domain=S&filter=T2", &page)
	if page.Total != 1 || page.Signals[0].Path != "T2" || *page.Signals[0].NormalCapture != 30000 {
		t.Errorf("signals: %+v", page)
	}
	if code, _ := g.do("GET", "/api/signals?domain=Nope", nil); code != 400 {
		t.Errorf("an unknown domain gave %d", code)
	}
	// preview does not change anything
	var pv MappingPreview
	g.post("/api/join", map[string]interface{}{"file": mfile, "preview": true}, &pv)
	if pv.Pairs != 5 || len(pv.Problems) != 0 || len(pv.Missing) != 0 {
		t.Errorf("preview: %+v", pv)
	}
	g.get("/api/state", &st)
	if st.Join.North != "" {
		t.Error("a preview must not join")
	}
	// join with its own defaults
	var jr struct {
		Pairs, NormalDefaulted, FastDefaulted int
		Failed                                []string
		ScalingFile                           string
	}
	if code := g.post("/api/join", map[string]interface{}{"file": mfile, "normalCapture": "1s", "fastCapture": "0"}, &jr); code != 200 {
		t.Fatalf("join: %d", code)
	}
	if jr.Pairs != 5 || len(jr.Failed) != 0 || jr.NormalDefaulted != 2 || jr.FastDefaulted != 2 || jr.ScalingFile != "Scaling-N-S.json" {
		t.Errorf("join result %+v", jr)
	}
	var pairs PairPage
	g.get("/api/pairs", &pairs)
	if pairs.Total != 5 || pairs.NorthDomain != "N" || len(pairs.Pairs) != 5 || pairs.Failed != 0 {
		t.Fatalf("pairs: %+v", pairs)
	}
	p := pairs.Pairs[0]
	if p.North != "A.T1" || p.South != "T1" || p.Conversion != "none" || *p.NormalMs != 200 || *p.FastMs != 20 || p.Note != "no conversion" {
		t.Errorf("first pair: %+v", p)
	}
	if p := pairs.Pairs[4]; *p.NormalMs != 1000 || *p.FastMs != 0 {
		t.Errorf("custom defaults not used: %+v", p)
	}
	g.get("/api/pairs?filter=T3", &pairs)
	if pairs.Total != 1 || pairs.Pairs[0].South != "T3" {
		t.Errorf("filtered: %+v", pairs)
	}
	// create files in both formats, and inspect
	var cr struct {
		File    string
		Records int
		Format  int
	}
	if code := g.post("/api/createfiles", map[string]int{}, &cr); code != 200 || cr.File != "N-S.cvt" || cr.Records != 10 || cr.Format != 2 {
		t.Fatalf("createfiles: %d %+v", code, cr)
	}
	var cvt struct {
		Format, Total, All int
		Records            []CvtRecord
	}
	g.get("/api/cvt?name=N-S.cvt&limit=3", &cvt)
	if cvt.Format != 2 || cvt.All != 10 || len(cvt.Records) != 3 || cvt.Records[0].CapturePeriod == nil {
		t.Errorf("cvt: %+v", cvt)
	}
	g.get("/api/cvt?name=N-S.cvt&filter=t5", &cvt)
	if cvt.Total != 2 {
		t.Errorf("a filter is not case sensitive and finds both signals of the pair: %+v", cvt)
	}
	if code := g.post("/api/createfiles", map[string]int{"format": 1}, &cr); code != 200 || cr.Format != 1 {
		t.Fatalf("format 1: %d %+v", code, cr)
	}
	g.get("/api/cvt?name=N-S.cvt", &cvt)
	if cvt.Format != 1 || cvt.Records[0].CapturePeriod != nil {
		t.Errorf("format 1: %+v", cvt)
	}
	if code := g.post("/api/createfiles", map[string]int{"format": 9}, nil); code != 400 {
		t.Errorf("an unknown format gave %d", code)
	}
	// the datamodel of one domain, and the state at the end
	var dm struct{ File string }
	if code := g.post("/api/datamodel", map[string]string{"domain": "N", "content": "leaf"}, &dm); code != 200 || dm.File != "Datamodel-N.yaml" {
		t.Errorf("datamodel: %d %+v", code, dm)
	}
	if code := g.post("/api/datamodel", map[string]string{"domain": "N", "content": "all"}, nil); code != 400 {
		t.Errorf("bad content gave %d", code)
	}
	var full struct {
		Steps []stepStatus
		Files []guiFile
	}
	g.get("/api/state", &full)
	st.Steps = full.Steps
	for _, id := range []string{"setup", "import", "join", "files", "tree"} {
		if status(id) != "done" {
			t.Errorf("step %s is %s at the end", id, status(id))
		}
	}
	names := []string{}
	for _, f := range full.Files {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "Datamodel-N-S.yaml,Datamodel-N.yaml,N-S.cvt,Scaling-N-S.json" {
		t.Errorf("files: %v", names)
	}
}

func TestGUIJoinReportsFailures(t *testing.T) {
	g := newGUITest(t)
	g.post("/api/import", map[string]string{"file": g.write("n.yaml", "Domain: N\n\nA.D:\n  datatype: float\n  type: sensor\n  unit: m\nA.B:\n  datatype: boolean\n  type: sensor\n")}, nil)
	g.post("/api/import", map[string]string{"file": g.write("s.yaml", "Domain: S\n\nD:\n  datatype: float\n  type: sensor\n  unit: parsec\nB:\n  datatype: boolean\n  type: sensor\n")}, nil)
	m := g.write("m.yaml", "NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.D\n  South: D\n- North: A.B\n  South: B\n- North: A.Z\n  South: Z\n")
	var pv MappingPreview
	g.post("/api/join", map[string]interface{}{"file": m, "preview": true}, &pv)
	if len(pv.Missing) != 2 {
		t.Errorf("preview missing: %+v", pv)
	}
	var jr struct {
		Failed, Skipped []string
		Pairs           int
	}
	g.post("/api/join", map[string]interface{}{"file": m}, &jr)
	if jr.Pairs != 2 || len(jr.Failed) != 1 || !strings.Contains(jr.Failed[0], "no unit scaling defined for m - parsec") || len(jr.Skipped) != 1 {
		t.Errorf("%+v", jr)
	}
	var pairs PairPage
	g.get("/api/pairs?failed=1", &pairs)
	if pairs.Total != 1 || pairs.Failed != 1 || pairs.Pairs[0].Conversion != "failed" || !strings.Contains(pairs.Pairs[0].Note, "parsec") {
		t.Errorf("failed pairs: %+v", pairs)
	}
	g.get("/api/pairs", &pairs)
	if pairs.Total != 2 || pairs.Failed != 1 {
		t.Errorf("all pairs: %+v", pairs)
	}
}

func TestGUIPreviewProblems(t *testing.T) {
	g := newGUITest(t)
	g.importBoth()
	check := func(name, mapping, want string) {
		var pv MappingPreview
		code := g.post("/api/join", map[string]interface{}{"file": g.write(name+".yaml", mapping), "preview": true}, &pv)
		if code != 200 || len(pv.Problems) == 0 || !strings.Contains(strings.Join(pv.Problems, " "), want) {
			t.Errorf("%s: %d %+v, want a problem with %q", name, code, pv, want)
		}
	}
	check("dup", "NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.T1\n  South: T1\n- North: A.T1\n  South: T2\n", "mapped to both")
	check("nodomain", "NorthBoundDomain: N\nSouthBoundDomain: Missing\nMapping:\n- North: A.T1\n  South: T1\n", "has not been imported")
	check("same", "NorthBoundDomain: N\nSouthBoundDomain: N\nMapping:\n- North: A.T1\n  South: T1\n", "must be different")
	if code := g.post("/api/join", map[string]interface{}{"file": g.write("bad.yaml", "NorthBoundDomain: [\n"), "preview": true}, nil); code != 400 {
		t.Errorf("an invalid mapping file gave %d", code)
	}
}

func TestGUIJoinValidatesInput(t *testing.T) {
	g := newGUITest(t)
	g.importBoth()
	m := g.write("m.yaml", captureMap)
	for name, body := range map[string]map[string]interface{}{
		"bad normal":  {"file": m, "normalCapture": "fast"},
		"bad fast":    {"file": m, "fastCapture": "15500"},
		"no file":     {"file": ""},
		"missing":     {"file": filepath.Join(g.dir, "none.yaml")},
		"bad unit":    {"file": m, "normalCapture": "-5"},
		"too long ms": {"file": m, "normalCapture": "99999s"},
	} {
		if code := g.post("/api/join", body, nil); code != 400 {
			t.Errorf("%s gave %d", name, code)
		}
	}
	var st struct{ Join guiJoin }
	g.get("/api/state", &st)
	if st.Join.North != "" {
		t.Error("a rejected join must not have changed the database")
	}
}

func TestGUISettings(t *testing.T) {
	g := newGUITest(t)
	g.importBoth()
	newDB := filepath.Join(g.dir, "second.db")
	if code := g.post("/api/settings", map[string]string{"dbFile": newDB}, nil); code != 200 {
		t.Fatalf("new database: %d", code)
	}
	var st struct {
		Settings guiSettings
		Domains  []DomainSummary
	}
	g.get("/api/state", &st)
	if st.Settings.DBFile != newDB || len(st.Domains) != 0 || !fileExists(newDB) {
		t.Errorf("a new database starts empty: %+v", st)
	}
	g.post("/api/settings", map[string]string{"dbFile": filepath.Join(g.dir, "gui.db")}, nil)
	g.get("/api/state", &st)
	if len(st.Domains) != 2 {
		t.Errorf("the first database must still have its domains: %+v", st.Domains)
	}
	for name, body := range map[string]map[string]string{
		"db in a missing directory": {"dbFile": filepath.Join(g.dir, "nope", "x.db")},
		"db is a directory":         {"dbFile": g.dir},
		"empty out dir":             {"outDir": " "},
		"out dir is a file":         {"outDir": g.write("afile", "x")},
		"out dir parent missing":    {"outDir": filepath.Join(g.dir, "a", "b")},
		"unit file missing":         {"unitScaling": filepath.Join(g.dir, "none.yaml")},
		"unit file invalid":         {"unitScaling": g.write("bad-unit.yaml", "- unit1: a\n  unit2: b\n  coefficients:\n    A: 0\n    B: 1\n")},
	} {
		if code := g.post("/api/settings", body, nil); code != 400 {
			t.Errorf("%s gave %d", name, code)
		}
	}
	g.get("/api/state", &st)
	if st.Settings.DBFile != filepath.Join(g.dir, "gui.db") {
		t.Errorf("a rejected change must keep the settings: %+v", st.Settings)
	}
	out := filepath.Join(g.dir, "elsewhere")
	if code := g.post("/api/settings", map[string]string{"outDir": out}, nil); code != 200 {
		t.Fatalf("out dir: %d", code)
	}
	var jr struct{ Pairs int }
	g.post("/api/join", map[string]interface{}{"file": g.write("m.yaml", captureMap)}, &jr)
	if !fileExists(filepath.Join(out, "Scaling-N-S.json")) {
		t.Error("files must be written to the selected output directory, which is created when needed")
	}
}

func TestGUIFileBrowser(t *testing.T) {
	g := newGUITest(t)
	os.MkdirAll(filepath.Join(g.dir, "sub"), 0755)
	g.write("b.yaml", "x")
	g.write("a.yaml", "x")
	var r struct {
		Path, Parent string
		Entries      []fsEntry
		Roots        []string
		Shortcuts    []map[string]string
	}
	g.get("/api/fs"+q(map[string]string{"path": g.dir}), &r)
	var names []string
	for _, e := range r.Entries {
		names = append(names, e.Name)
	}
	if r.Path != g.dir || r.Parent != filepath.Dir(g.dir) || len(names) < 4 || names[0] != "sub" || !r.Entries[0].IsDir {
		t.Errorf("listing: %+v", r)
	}
	if len(r.Roots) == 0 || len(r.Shortcuts) < 2 {
		t.Errorf("roots %v shortcuts %v", r.Roots, r.Shortcuts)
	}
	// a file name shows its directory, a missing path the nearest existing parent
	g.get("/api/fs"+q(map[string]string{"path": filepath.Join(g.dir, "a.yaml")}), &r)
	if r.Path != g.dir {
		t.Errorf("file: %s", r.Path)
	}
	g.get("/api/fs"+q(map[string]string{"path": filepath.Join(g.dir, "missing", "deeper")}), &r)
	if r.Path != g.dir {
		t.Errorf("missing: %s", r.Path)
	}
	g.get("/api/fs", &r)
	if r.Path != g.s.settings.OutDir && r.Path != g.dir {
		t.Errorf("default: %s", r.Path)
	}
}

func TestGUIInspectFile(t *testing.T) {
	dir := t.TempDir()
	w := func(name, content string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(content), 0644)
		return p
	}
	cases := []struct {
		name, content, kind string
	}{
		{"u.yaml", "- unit1: a\n  unit2: b\n  coefficients:\n    A: 2\n    B: 0\n", "unitscaling"},
		{"d.yaml", "Domain: D\n\nA:\n  datatype: uint8\n  type: sensor\n", "domain"},
		{"flat.yaml", "A:\n  datatype: uint8\n  type: sensor\n", "domain"},
		{"m.yaml", "NorthBoundDomain: A\nSouthBoundDomain: B\nMapping:\n- North: x\n  South: y\n", "mapping"},
		{"bad.yaml", "a: [\n", "yaml"},
		{"empty.yaml", "", "yaml"},
		{"list.yaml", "- a\n- b\n", "yaml"},
		{"notes.txt", "hello", "other"},
		{"Scaling-A-B.json", "[]", "scaling"},
		{"other.json", "[]", "other"},
	}
	for _, c := range cases {
		info := inspectFile(w(c.name, c.content))
		if info.Kind != c.kind {
			t.Errorf("%s: kind %q (%s), want %q", c.name, info.Kind, info.Error, c.kind)
		}
	}
	if info := inspectFile(w("bad2.yaml", "a: [\n")); info.Error == "" {
		t.Error("an invalid YAML file must give an error")
	}
	if info := inspectFile(dir); info.Kind != "directory" {
		t.Errorf("%+v", info)
	}
	if info := inspectFile(filepath.Join(dir, "none.yaml")); info.Error == "" {
		t.Error("a missing file must give an error")
	}
	// a conversion file is recognised by its content
	cvt := filepath.Join(dir, "x.cvt")
	os.WriteFile(cvt, encodeFeederMap([]FeederConversionData{{MapIndex: 1, Name: "a"}, {MapIndex: 0, Name: "b"}}, 2), 0644)
	if info := inspectFile(cvt); info.Kind != "cvt" || info.Format != 2 || info.Signals != 2 || info.Error != "" {
		t.Errorf("%+v", info)
	}
	os.WriteFile(cvt, []byte{1, 2, 3}, 0644)
	if info := inspectFile(cvt); info.Error == "" {
		t.Error("a broken conversion file must give an error")
	}
	// the shipped files
	for file, kind := range map[string]string{"Vehicle-VSSv6.1.yaml": "domain", "Vehicle-CANv6.1.yaml": "domain", "Map-VSSv6.1-CANv6.1.yaml": "mapping", "UnitScaling.yaml": "unitscaling"} {
		if info := inspectFile(file); info.Kind != kind {
			t.Errorf("%s: %+v", file, info)
		}
	}
}

// ---- documentation API ----

func TestGUIDocsAPI(t *testing.T) {
	g := newGUITest(t)
	var idx struct {
		Sections []struct{ ID, Title string }
		Phases   map[string]DocPhase
	}
	g.get("/api/docs", &idx)
	if len(idx.Sections) < 15 || len(idx.Phases) != 5 {
		t.Errorf("%d sections, %d phases", len(idx.Sections), len(idx.Phases))
	}
	for phase := range idx.Phases {
		var r struct {
			Sections []DocSection
			Related  []DocSection
		}
		g.get("/api/docs/phase?name="+phase, &r)
		if len(r.Sections) == 0 || r.Sections[0].HTML == "" {
			t.Errorf("phase %s: %+v", phase, r)
		}
	}
	if code, _ := g.do("GET", "/api/docs/phase?name=nope", nil); code != 404 {
		t.Errorf("unknown phase gave %d", code)
	}
	var sec DocSection
	g.get("/api/docs/section?id=capture-periods", &sec)
	if sec.Title != "Capture periods" || !strings.Contains(sec.HTML, "<table>") {
		t.Errorf("%+v", sec)
	}
	if code, _ := g.do("GET", "/api/docs/section?id=nope", nil); code != 404 {
		t.Errorf("unknown section gave %d", code)
	}
	var hits struct{ Hits []DocHit }
	g.get("/api/docs/search?q=cvtformat", &hits)
	if len(hits.Hits) == 0 {
		t.Error("no search hits")
	}
}

func TestGUIQuit(t *testing.T) {
	g := newGUITest(t)
	g.post("/api/quit", nil, nil)
	select {
	case <-g.s.quit:
	default:
		t.Error("quit was not signalled")
	}
	g.post("/api/quit", nil, nil) // must not panic when repeated
}

func TestRunGUIOptionErrors(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"dct", "-t", "gui", "--port", "70000"}, strings.NewReader(""), &out); err == nil {
		t.Error("a port that does not exist must be rejected")
	}
	if err := run([]string{"dct", "-t", "gui", "--nobrowser", "-d", filepath.Join(t.TempDir(), "no", "such", "x.db")}, strings.NewReader(""), &out); err == nil {
		t.Error("a database in a missing directory must be rejected")
	}
}

// ---- conversion file decoder and query helpers ----

func TestDecodeCvt(t *testing.T) {
	recs := []FeederConversionData{
		{MapIndex: 1, Name: "A.x", Type: 1, Datatype: 10, ConvertIndex: 1, CapturePeriod: 10},
		{MapIndex: 0, Name: "x", Type: 1, Datatype: 20, ConvertIndex: 65535, CapturePeriod: 15060},
	}
	f, err := decodeCvt(encodeFeederMap(recs, 2))
	if err != nil || f.Format != 2 || len(f.Records) != 2 {
		t.Fatalf("%+v %v", f, err)
	}
	r := f.Records[1]
	if r.Partner != "A.x" || r.Type != "actuator" || r.Datatype != "float[]" || *r.CapturePeriod != 60000 || *r.CaptureRaw != 15060 || r.ConvertIndex != 65535 {
		t.Errorf("%+v", r)
	}
	f, err = decodeCvt(encodeFeederMap(recs, 1))
	if err != nil || f.Format != 1 || f.Records[0].CapturePeriod != nil || f.Records[0].Partner != "x" {
		t.Errorf("%+v %v", f, err)
	}
	// a period that is not valid is shown, not hidden
	bad := encodeFeederMap([]FeederConversionData{{MapIndex: 0, Name: "a", CapturePeriod: 15000}}, 2)
	if f, err = decodeCvt(bad); err != nil || f.Records[0].CapturePeriod != nil || *f.Records[0].CaptureRaw != 15000 {
		t.Errorf("%+v %v", f, err)
	}
	good := encodeFeederMap(recs, 2)
	errCases := map[string][]byte{
		"empty":             {},
		"truncated":         good[:len(good)-1],
		"truncated name":    good[:cvtHeaderSize+4],
		"unknown version":   append(append([]byte{}, good[:6]...), append([]byte{9}, good[7:]...)...),
		"wrong count":       append(append([]byte{}, good[:7]...), append([]byte{5, 0}, good[9:]...)...),
		"partner outside":   encodeFeederMap([]FeederConversionData{{MapIndex: 7, Name: "a"}}, 1),
		"incomplete header": {0xFF, 0xFF, 0x00, 'C'},
		"wrong magic":       append([]byte{0xFF, 0xFF, 0x00, 'X', 'Y', 'Z'}, good[6:]...),
	}
	for name, b := range errCases {
		if _, err := decodeCvt(b); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	// it must agree with the reader of the tests, which was written separately
	for _, format := range []int{1, 2} {
		b := encodeFeederMap(recs, format)
		tf, tr := parseCvtFormat(t, b)
		df, _ := decodeCvt(b)
		if tf != df.Format || len(tr) != len(df.Records) || tr[0].Name != df.Records[0].Name || tr[1].Convert != df.Records[1].ConvertIndex {
			t.Errorf("format %d: the readers disagree", format)
		}
	}
	// the names of all datatypes can be shown, and are the ones that DCT reads
	for name, i := range datatypeIndex {
		if got := datatypeNames[uint8(i)]; got == "" || getDatatypeIndex(got) != i {
			t.Errorf("datatype %s (%d) is shown as %q", name, i, got)
		}
	}
}

func TestDescribeConversion(t *testing.T) {
	list := []string{`{"A":"1", "B":"2"}`, `[0.5, 3]`}
	cases := map[int]string{0: "no conversion", 1: "boolean", 2: "enum, 2 values", 3: "linear, vehicle value = 0.5 * VSS value + 3", 9: "unknown"}
	for idx, want := range cases {
		if got := describeConversion(idx, list); !strings.HasPrefix(got, want) {
			t.Errorf("index %d: %q, want %q", idx, got, want)
		}
	}
	for _, c := range []struct {
		idx  int
		note string
		want string
	}{{65535, "x", "failed"}, {0, "", "none"}, {1, "", "boolean"}, {2, "enum, 2", "enum"}, {3, "linear, x", "linear"}, {4, "", "scaled"}} {
		if got := conversionKind(c.idx, c.note); got != c.want {
			t.Errorf("%d %q: %s", c.idx, c.note, got)
		}
	}
}

func TestListSignalsEscapesFilter(t *testing.T) {
	w := newWorkspace(t)
	w.importYaml("n.yaml", "Domain: N\n\nA.x_y:\n  datatype: uint8\n  type: sensor\n  description: 100% sure\nA.xzy:\n  datatype: uint8\n  type: sensor\n")
	for filter, want := range map[string]int{"x_y": 1, "100%": 1, "%": 1, "_": 1, "a.x": 2, "": 2, "'; DROP TABLE N; --": 0} {
		p, err := w.d.listSignals("N", filter, 0, 10)
		if err != nil || p.Total != want {
			t.Errorf("filter %q: %v %+v, want %d", filter, err, p, want)
		}
	}
	p, _ := w.d.listSignals("N", "", 1, 1)
	if len(p.Signals) != 1 || p.Signals[0].Path != "A.xzy" || p.Total != 2 {
		t.Errorf("paging: %+v", p)
	}
	if _, err := w.d.listSignals(`N"; DROP TABLE N; --`, "", 0, 10); err == nil {
		t.Error("an unknown domain must be rejected")
	}
	if p, _ := w.d.listSignals("N", "", 99, 10); len(p.Signals) != 0 {
		t.Error("a page after the end is empty")
	}
}

func TestMigrationAddsNoteColumn(t *testing.T) {
	w := newWorkspace(t)
	rows, err := w.d.db.Query(`SELECT name FROM pragma_table_info('ConversionPreparation')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	have := map[string]bool{}
	for rows.Next() {
		var n string
		rows.Scan(&n)
		have[n] = true
	}
	for _, c := range []string{"captureMs", "note"} {
		if !have[c] {
			t.Errorf("column %s is missing", c)
		}
	}
}

func TestGUIPairsDescribeTheConversion(t *testing.T) {
	g := newGUITest(t)
	g.post("/api/import", map[string]string{"file": g.write("n.yaml", "Domain: N\n\nA.T:\n  datatype: float\n  type: sensor\n  unit: Fahrenheit\nA.E:\n  datatype: string\n  type: actuator\n  allowed: [ON, OFF]\nA.B:\n  datatype: boolean\n  type: sensor\n")}, nil)
	g.post("/api/import", map[string]string{"file": g.write("s.yaml", "Domain: S\n\nT:\n  datatype: float\n  type: sensor\n  unit: Celsius\nE:\n  datatype: string\n  type: actuator\n  allowed: ['1', '0']\nB:\n  datatype: boolean\n  type: sensor\n")}, nil)
	m := g.write("m.yaml", "NorthBoundDomain: N\nSouthBoundDomain: S\nMapping:\n- North: A.T\n  South: T\n- North: A.E\n  South: E\n- North: A.B\n  South: B\n")
	if code := g.post("/api/join", map[string]interface{}{"file": m}, nil); code != 200 {
		t.Fatalf("join: %d", code)
	}
	var pairs PairPage
	g.get("/api/pairs", &pairs)
	got := map[string]PairInfo{}
	for _, p := range pairs.Pairs {
		got[p.North] = p
	}
	if p := got["A.T"]; p.Conversion != "linear" || !strings.HasPrefix(p.Note, "linear, vehicle value = ") || !strings.Contains(p.Note, "0.5555") {
		t.Errorf("temperature: %+v", p)
	}
	if p := got["A.E"]; p.Conversion != "enum" || p.Note != "enum, 2 values are paired" {
		t.Errorf("enum: %+v", p)
	}
	if p := got["A.B"]; p.Conversion != "boolean" {
		t.Errorf("boolean: %+v", p)
	}
}
