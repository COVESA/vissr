/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
* Tests of the documentation that the user interface shows, and of the rendering of it.
**/
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func render(md string) string { return renderMarkdown(strings.Split(md, "\n")) }

func TestHeadingID(t *testing.T) {
	cases := map[string]string{
		"Capture periods":                    "capture-periods",
		"Steps 3 and 4: Import the domains":  "steps-3-and-4-import-the-domains",
		"Step 7: Create the VSS binary tree": "step-7-create-the-vss-binary-tree",
		"Compatibility with the feeders":     "compatibility-with-the-feeders",
		"DCT limitations":                    "dct-limitations",
		"A  B-C_D":                           "a--b-c_d",
	}
	for in, want := range cases {
		if got := headingID(in); got != want {
			t.Errorf("headingID(%q)=%q, want %q", in, got, want)
		}
	}
}

func TestRenderEscapesHTML(t *testing.T) {
	got := render("A <script>alert(1)</script> & <img src=x onerror=alert(1)> text")
	if strings.Contains(got, "<script") || strings.Contains(got, "<img") || strings.Contains(got, "onerror=alert") && !strings.Contains(got, "&lt;img") {
		t.Errorf("html was not escaped: %s", got)
	}
	if !strings.Contains(got, "&lt;script&gt;") || !strings.Contains(got, "&amp;") {
		t.Errorf("got %s", got)
	}
	got = render("```\n<b>not bold</b> & <script>\n```")
	if strings.Contains(got, "<b>") || strings.Contains(got, "<script>") {
		t.Errorf("code block not escaped: %s", got)
	}
}

func TestRenderLinks(t *testing.T) {
	cases := []struct{ in, want, not string }{
		{"[x](https://example.com/a)", `<a href="https://example.com/a" target="_blank" rel="noopener noreferrer">x</a>`, ""},
		{"[x](#capture-periods)", `data-doc="capture-periods"`, ""},
		{"[x](javascript:alert(1))", "x", "href"},
		{"[x](JaVaScRiPt:alert(1))", "x", "href"},
		{"[x](data:text/html;base64,AAAA)", "x", "href"},
		{"[x](ftp://example.com)", "x", "href"},
		{"[x](/etc/passwd)", "x", "href"},
		{`[x](https://e.com/"onmouseover="alert(1))`, "", `onmouseover="`},
	}
	for _, c := range cases {
		got := render(c.in)
		if c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: got %s, want it to contain %s", c.in, got, c.want)
		}
		if c.not != "" && strings.Contains(got, c.not) {
			t.Errorf("%s: got %s, must not contain %s", c.in, got, c.not)
		}
	}
}

func TestRenderImages(t *testing.T) {
	got := render("![Signal mapping example](/pics/Signal-mapping.png?pct=75)")
	if !strings.Contains(got, `<img src="/doc-img/Signal-mapping.png" alt="Signal mapping example">`) {
		t.Errorf("got %s", got)
	}
	for _, in := range []string{"![x](http://evil.example/a.png)", "![x](/pics/../secret.png)", "![x](/pics/a/b.png)", "![x](javascript:alert(1))", "![x](/other/a.png)", "![x](/pics/)"} {
		if got := render(in); strings.Contains(got, "<img") {
			t.Errorf("%s must not give an image: %s", in, got)
		}
	}
	if got := render(`![a" onerror="x](/pics/a.png)`); strings.Contains(got, `onerror="x"`) {
		t.Errorf("alt text not escaped: %s", got)
	}
}

func TestRenderInlineFormatting(t *testing.T) {
	got := render("Some **bold** and *italic* and `code with **stars** and <tags>` and 2 * 3 * 4.")
	for _, want := range []string{"<strong>bold</strong>", "<em>italic</em>", "<code>code with **stars** and &lt;tags&gt;</code>", "2 * 3 * 4."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if got := render("line one<br>\nline two"); !strings.Contains(got, "line one<br>line two") {
		t.Errorf("got %s", got)
	}
}

func TestRenderListsAndTables(t *testing.T) {
	got := render("* one\n* two\n  continued\n\n1. first\n2. second")
	if strings.Count(got, "<li>") != 4 || !strings.Contains(got, "<ul>") || !strings.Contains(got, "<ol>") || !strings.Contains(got, "two continued") {
		t.Errorf("got %s", got)
	}
	got = render("| A | B |\n|---|---|\n| `x|y` | 2 |\n| 3 |")
	if !strings.Contains(got, "<th>A</th>") || !strings.Contains(got, "<td><code>x|y</code></td>") || strings.Count(got, "<tr>") != 3 {
		t.Errorf("got %s", got)
	}
	if got := render("a | b\nnot a table"); strings.Contains(got, "<table>") {
		t.Errorf("got %s", got)
	}
}

func TestParseDocsStructure(t *testing.T) {
	d := parseDocs("intro\n# Title\ntext\n## First\nbody1\n```\n# not a heading\n```\n### Child\nbody2\n## Second\nbody3\n")
	var ids []string
	for _, s := range d.Sections {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "title,first,child,second" {
		t.Fatalf("got %v", ids)
	}
	if d.section("child").Parent != "first" || d.section("second").Parent != "title" || d.section("title").Parent != "" {
		t.Error("wrong parents")
	}
	if !strings.Contains(d.section("first").HTML, "not a heading") {
		t.Errorf("a # in a code block is not a heading: %s", d.section("first").HTML)
	}
	if d.section("nope") != nil {
		t.Error("unknown section")
	}
}

// The help of the user interface is only as good as the README it is made from, so this checks the README.
func TestReadmeSupportsTheUserInterface(t *testing.T) {
	d := parseDocs(readmeText)
	seen := map[string]bool{}
	for _, s := range d.Sections {
		if seen[s.ID] {
			t.Errorf("two sections have the id %s", s.ID)
		}
		seen[s.ID] = true
	}
	for phase, p := range docPhases {
		if len(p.Primary) == 0 {
			t.Errorf("step %s has no documentation", phase)
		}
		for _, id := range append(append([]string{}, p.Primary...), p.Related...) {
			s := d.section(id)
			if s == nil {
				t.Errorf("step %s refers to the section %q, which is not in the README", phase, id)
			} else if strings.TrimSpace(s.HTML) == "" {
				t.Errorf("section %q is empty", id)
			}
		}
	}
	for _, s := range []string{"setup", "import", "join", "files", "tree"} {
		if _, ok := docPhases[s]; !ok {
			t.Errorf("no documentation for the step %s", s)
		}
	}
	// every link inside the document must lead somewhere
	for _, m := range regexp.MustCompile(`\]\(#([^)]+)\)`).FindAllStringSubmatch(readmeText, -1) {
		if d.section(m[1]) == nil {
			t.Errorf("the README links to #%s, which is not a heading", m[1])
		}
	}
	// a link that is rendered keeps its target
	if html := d.section("step-5-join-the-domains").HTML; !strings.Contains(html, `data-doc="capture-periods"`) {
		t.Errorf("the link to the capture periods is missing: %s", html)
	}
}

// The pictures of the README are served by the program from copies in the gui directory.
func TestDocImagesAreCopiesOfThePictures(t *testing.T) {
	names := regexp.MustCompile(`!\[[^\]]*\]\(/pics/([^)?]+)`).FindAllStringSubmatch(readmeText, -1)
	if len(names) == 0 {
		t.Fatal("the README has no pictures")
	}
	for _, m := range names {
		orig, err := os.ReadFile(filepath.Join("..", "..", "pics", m[1]))
		if err != nil {
			t.Fatal(err)
		}
		copy, err := os.ReadFile(filepath.Join("gui", "img", m[1]))
		if err != nil {
			t.Errorf("gui/img/%s is missing, copy it from the pics directory", m[1])
			continue
		}
		if !bytes.Equal(orig, copy) {
			t.Errorf("gui/img/%s is not the same as pics/%s, copy it again", m[1], m[1])
		}
	}
}

func TestDocSearch(t *testing.T) {
	d := parseDocs(readmeText)
	hits := d.search("capture period")
	if len(hits) == 0 || hits[0].ID != "capture-periods" {
		t.Errorf("the section about capture periods must be first, got %+v", hits)
	}
	if hits := d.search("  "); len(hits) != 0 {
		t.Errorf("an empty search has no result, got %v", hits)
	}
	if hits := d.search("zzzz-not-in-the-readme"); len(hits) != 0 {
		t.Errorf("got %v", hits)
	}
	if hits := d.search("cvtformat"); len(hits) < 2 || !strings.Contains(hits[0].Snippet, "cvtformat") {
		t.Errorf("got %+v", hits)
	}
	// all words must be found
	if hits := d.search("feederv4 unitscaling zzzz"); len(hits) != 0 {
		t.Errorf("got %v", hits)
	}
	// a snippet never cuts a character in two
	for _, h := range d.search("a") {
		if strings.ToValidUTF8(h.Snippet, "") != h.Snippet {
			t.Errorf("invalid UTF-8 in %q", h.Snippet)
		}
	}
}
