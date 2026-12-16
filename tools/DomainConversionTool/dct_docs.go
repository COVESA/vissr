/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
**/

package main

import (
	_ "embed"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// The documentation of the tool is the README, which is embedded in the program so that the user interface
// can show the part that is relevant to what the user is doing.
//
//go:embed README.md
var readmeText string

// DocSection is a part of the documentation that starts with a heading.
type DocSection struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Level  int    `json:"level"`
	Parent string `json:"parent,omitempty"`
	HTML   string `json:"html,omitempty"`
	text   string // the plain text, for searching
}

// DocPhase tells what documentation is relevant to a step of the work flow.
type DocPhase struct {
	Primary []string `json:"primary"` // sections that are shown
	Related []string `json:"related"` // sections that are offered
}

// docPhases maps the steps of the user interface to sections of the README (by heading id).
var docPhases = map[string]DocPhase{
	"setup": {Primary: []string{"graphical-user-interface", "running-dct"}, Related: []string{"work-flow", "dct-limitations"}},
	"import": {Primary: []string{"steps-3-and-4-import-the-domains", "input-files", "input-format"},
		Related: []string{"steps-1-and-2-prepare-the-input-files", "capture-periods"}},
	"join": {Primary: []string{"step-5-join-the-domains", "conversion"},
		Related: []string{"input-files", "capture-periods", "dct-limitations"}},
	"files": {Primary: []string{"step-6-create-the-feeder-files", "conversion-file-format"},
		Related: []string{"compatibility-with-the-feeders", "capture-periods"}},
	"tree": {Primary: []string{"step-7-create-the-vss-binary-tree"}, Related: []string{"work-flow"}},
}

// Docs is the parsed documentation.
type Docs struct {
	Sections []*DocSection
	byID     map[string]*DocSection
	Phases   map[string]DocPhase
}

var headingRe = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)

// headingID gives the anchor of a heading in the way GitHub does.
func headingID(title string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case r == ' ' || r == '-':
			sb.WriteByte('-')
		case r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || r > 127:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// parseDocs splits a markdown document in sections at its headings, and renders them.
func parseDocs(markdown string) *Docs {
	d := &Docs{byID: map[string]*DocSection{}, Phases: docPhases}
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")
	var cur *DocSection
	var body []string
	var parents [7]string // the latest section at every level
	inFence := false
	flush := func() {
		if cur == nil {
			return
		}
		cur.HTML = renderMarkdown(body)
		cur.text = strings.Join(body, "\n")
		body = nil
	}
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
		}
		if m := headingRe.FindStringSubmatch(line); m != nil && !inFence {
			flush()
			title := strings.TrimSpace(strings.NewReplacer("`", "", "*", "").Replace(m[2]))
			s := &DocSection{ID: headingID(title), Title: title, Level: len(m[1])}
			for l := s.Level - 1; l >= 1; l-- {
				if parents[l] != "" {
					s.Parent = parents[l]
					break
				}
			}
			parents[s.Level] = s.ID
			for l := s.Level + 1; l < len(parents); l++ {
				parents[l] = ""
			}
			if _, dup := d.byID[s.ID]; !dup {
				d.byID[s.ID] = s
			}
			d.Sections = append(d.Sections, s)
			cur = s
			continue
		}
		body = append(body, line)
	}
	flush()
	return d
}

func (d *Docs) section(id string) *DocSection { return d.byID[id] }

// DocHit is a search result.
type DocHit struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}

// search finds the sections that contain all the words of the query, the ones with the words in the title first.
func (d *Docs) search(q string) []DocHit {
	words := strings.Fields(strings.ToLower(q))
	if len(words) == 0 {
		return []DocHit{}
	}
	type scored struct {
		hit   DocHit
		score int
	}
	var found []scored
	for _, s := range d.Sections {
		title, text := strings.ToLower(s.Title), strings.ToLower(s.text)
		score, ok := 0, true
		for _, w := range words {
			switch {
			case strings.Contains(title, w):
				score += 10
			case strings.Contains(text, w):
				score += 1 + strings.Count(text, w)/5
			default:
				ok = false
			}
		}
		if !ok {
			continue
		}
		found = append(found, scored{DocHit{ID: s.ID, Title: s.Title, Snippet: snippet(s.text, words[0])}, score})
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].score > found[j].score })
	hits := make([]DocHit, 0, len(found))
	for _, f := range found {
		hits = append(hits, f.hit)
	}
	return hits
}

func snippet(text string, word string) string {
	flat := strings.Join(strings.Fields(strings.NewReplacer("`", "", "*", "", "|", " ").Replace(text)), " ")
	i := strings.Index(strings.ToLower(flat), word)
	if i < 0 {
		i = 0
	}
	start, end := i-60, i+120
	if start < 0 {
		start = 0
	}
	if end > len(flat) {
		end = len(flat)
	}
	for start > 0 && start < len(flat) && flat[start]&0xC0 == 0x80 { // do not cut a character in two
		start--
	}
	for end < len(flat) && flat[end]&0xC0 == 0x80 {
		end++
	}
	s := flat[start:end]
	if start > 0 {
		s = "..." + s
	}
	if end < len(flat) {
		s += "..."
	}
	return s
}

// ---- markdown rendering ----
//
// Renders the parts of markdown that the README uses: paragraphs, lists, tables, code blocks, bold, italic, code,
// links and images. All text is escaped, and only links to http(s), to anchors of the document, and to the
// pictures of the document are kept, so that the result can be inserted in a web page.

var (
	listItemRe = regexp.MustCompile(`^ {0,3}([*-]|\d+\.)\s+(.*)$`)
	brRe       = regexp.MustCompile(`(?i)<br\s*/?>`)
	imageRe    = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)\)`)
	linkRe     = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	boldRe     = regexp.MustCompile(`\*\*([^*]+?)\*\*`)
	italicRe   = regexp.MustCompile(`(^|[^\w*])\*([^*\s][^*]*?)\*([^\w*]|$)`)
	tableSepRe = regexp.MustCompile(`^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?\s*$`)
)

func renderMarkdown(lines []string) string {
	var out strings.Builder
	var para []string
	flushPara := func() {
		if len(para) == 0 {
			return
		}
		out.WriteString("<p>" + renderParagraph(para) + "</p>\n")
		para = nil
	}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
			flushPara()
		case strings.HasPrefix(trimmed, "```"):
			flushPara()
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			out.WriteString("<pre><code>" + html.EscapeString(strings.Join(code, "\n")) + "</code></pre>\n")
		case listItemRe.MatchString(line):
			flushPara()
			i = renderList(&out, lines, i)
		case strings.HasPrefix(trimmed, "|") && i+1 < len(lines) && tableSepRe.MatchString(lines[i+1]):
			flushPara()
			i = renderTable(&out, lines, i)
		default:
			para = append(para, trimmed)
		}
	}
	flushPara()
	return out.String()
}

// renderParagraph joins the lines of a paragraph. A line that ends with <br> is followed by a line break.
func renderParagraph(lines []string) string {
	var sb strings.Builder
	for i, l := range lines {
		sb.WriteString(renderInline(l))
		if i < len(lines)-1 && !strings.HasSuffix(sb.String(), "<br>") {
			sb.WriteByte(' ')
		}
	}
	return strings.TrimSuffix(sb.String(), "<br>")
}

// renderList renders the list that starts at line start, and returns the index of its last line.
func renderList(out *strings.Builder, lines []string, start int) int {
	first := listItemRe.FindStringSubmatch(lines[start])
	tag := "ul"
	if first[1][0] >= '0' && first[1][0] <= '9' {
		tag = "ol"
	}
	var items [][]string
	i := start
	for ; i < len(lines); i++ {
		line := lines[i]
		if m := listItemRe.FindStringSubmatch(line); m != nil {
			if (m[1][0] >= '0' && m[1][0] <= '9') != (tag == "ol") {
				break
			}
			items = append(items, []string{m[2]})
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			// a blank line ends the list, unless the next line is another item of it
			j := i + 1
			for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
				j++
			}
			if j < len(lines) && listItemRe.MatchString(lines[j]) &&
				(listItemRe.FindStringSubmatch(lines[j])[1][0] >= '0' && listItemRe.FindStringSubmatch(lines[j])[1][0] <= '9') == (tag == "ol") {
				i = j - 1
				continue
			}
			break
		}
		if strings.HasPrefix(trimmed, "```") || headingRe.MatchString(trimmed) || strings.HasPrefix(trimmed, "|") {
			break
		}
		items[len(items)-1] = append(items[len(items)-1], trimmed)
	}
	out.WriteString("<" + tag + ">\n")
	for _, it := range items {
		out.WriteString("<li>" + renderParagraph(it) + "</li>\n")
	}
	out.WriteString("</" + tag + ">\n")
	return i - 1
}

func splitTableRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	var cells []string
	var cur strings.Builder
	inCode := false
	for _, r := range line {
		switch {
		case r == '`':
			inCode = !inCode
			cur.WriteRune(r)
		case r == '|' && !inCode:
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	return append(cells, strings.TrimSpace(cur.String()))
}

func renderTable(out *strings.Builder, lines []string, start int) int {
	head := splitTableRow(lines[start])
	out.WriteString("<table>\n<thead><tr>")
	for _, c := range head {
		out.WriteString("<th>" + renderInline(c) + "</th>")
	}
	out.WriteString("</tr></thead>\n<tbody>\n")
	i := start + 2
	for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
		out.WriteString("<tr>")
		cells := splitTableRow(lines[i])
		for c := 0; c < len(head); c++ {
			text := ""
			if c < len(cells) {
				text = cells[c]
			}
			out.WriteString("<td>" + renderInline(text) + "</td>")
		}
		out.WriteString("</tr>\n")
	}
	out.WriteString("</tbody></table>\n")
	return i - 1
}

// renderInline renders the markup inside a line of text.
func renderInline(text string) string {
	parts := brRe.Split(text, -1)
	for i, p := range parts {
		parts[i] = renderInlineNoBreaks(p)
	}
	return strings.Join(parts, "<br>")
}

func renderInlineNoBreaks(text string) string {
	// code spans are taken out first, nothing in them is interpreted
	var codes []string
	var sb strings.Builder
	for {
		a := strings.IndexByte(text, '`')
		if a < 0 {
			break
		}
		b := strings.IndexByte(text[a+1:], '`')
		if b < 0 {
			break
		}
		sb.WriteString(text[:a])
		sb.WriteString(fmt.Sprintf("\x00%d\x00", len(codes)))
		codes = append(codes, "<code>"+html.EscapeString(text[a+1:a+1+b])+"</code>")
		text = text[a+1+b+1:]
	}
	sb.WriteString(text)
	s := html.EscapeString(sb.String())
	s = imageRe.ReplaceAllStringFunc(s, func(m string) string {
		g := imageRe.FindStringSubmatch(m)
		return renderImage(g[1], g[2])
	})
	s = linkRe.ReplaceAllStringFunc(s, func(m string) string {
		g := linkRe.FindStringSubmatch(m)
		return renderLink(g[1], g[2])
	})
	s = boldRe.ReplaceAllString(s, "<strong>$1</strong>")
	s = italicRe.ReplaceAllString(s, "$1<em>$2</em>$3")
	for i, c := range codes {
		s = strings.Replace(s, fmt.Sprintf("\x00%d\x00", i), c, 1)
	}
	return s
}

// renderLink makes a link from escaped text and an escaped target. Targets that are not safe give plain text.
func renderLink(text string, target string) string {
	switch {
	case strings.HasPrefix(target, "#") && len(target) > 1:
		id := strings.TrimPrefix(target, "#")
		return `<a href="#` + id + `" data-doc="` + id + `">` + text + `</a>`
	case strings.HasPrefix(target, "https://"), strings.HasPrefix(target, "http://"):
		return `<a href="` + target + `" target="_blank" rel="noopener noreferrer">` + text + `</a>`
	}
	return text
}

// renderImage makes an image of the pictures of the documentation, which are served by the program.
func renderImage(alt string, target string) string {
	target = html.UnescapeString(target)
	u, err := url.Parse(target)
	if err != nil || !strings.HasPrefix(u.Path, "/pics/") {
		return html.EscapeString(alt)
	}
	name := strings.TrimPrefix(u.Path, "/pics/")
	if name == "" || strings.ContainsAny(name, "/\\") || strings.Contains(name, "..") {
		return html.EscapeString(alt)
	}
	// The size is set by the style sheet, as the content security policy of the page does not allow style attributes.
	return `<img src="/doc-img/` + html.EscapeString(url.PathEscape(name)) + `" alt="` + alt + `">`
}
