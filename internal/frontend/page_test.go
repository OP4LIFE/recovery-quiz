package frontend

import (
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// webDir is the frontend, relative to this package.
const webDir = "../../web"

// node is an element of a parsed page.
type node struct {
	tag      string
	attrs    map[string]string
	children []*node
	text     string // the text directly inside, trimmed
}

// attr returns the attribute's value and whether it is set.
func (n *node) attr(name string) (string, bool) {
	v, ok := n.attrs[name]
	return v, ok
}

// allText is the element's text with its descendants', whitespace collapsed.
func (n *node) allText() string {
	var b strings.Builder
	var walk func(*node)
	walk = func(m *node) {
		b.WriteString(" " + m.text + " ")
		for _, c := range m.children {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// find returns every element under n (n included) for which match is true,
// in document order.
func (n *node) find(match func(*node) bool) []*node {
	var out []*node
	var walk func(*node)
	walk = func(m *node) {
		if match(m) {
			out = append(out, m)
		}
		for _, c := range m.children {
			walk(c)
		}
	}
	walk(n)
	return out
}

func (n *node) byID(t *testing.T, id string) *node {
	t.Helper()
	got := n.find(func(m *node) bool { v, _ := m.attr("id"); return v == id })
	if len(got) != 1 {
		t.Fatalf("%d elements with id %q, want 1", len(got), id)
	}
	return got[0]
}

func (n *node) byTag(tag string) []*node {
	return n.find(func(m *node) bool { return m.tag == tag })
}

// parsePage parses web/<name> leniently as HTML. The page is ours and
// simple, so the standard library's XML parser in HTML mode is enough.
func parsePage(t *testing.T, name string) *node {
	t.Helper()
	f, err := os.Open(filepath.Join(webDir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d := xml.NewDecoder(f)
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity

	root := &node{tag: "#document", attrs: map[string]string{}}
	stack := []*node{root}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("parsing %s: %v", name, err)
		}
		top := stack[len(stack)-1]
		switch tok := tok.(type) {
		case xml.StartElement:
			n := &node{tag: strings.ToLower(tok.Name.Local), attrs: map[string]string{}}
			for _, a := range tok.Attr {
				n.attrs[strings.ToLower(a.Name.Local)] = a.Value
			}
			top.children = append(top.children, n)
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if s := strings.TrimSpace(string(tok)); s != "" {
				top.text = strings.TrimSpace(top.text + " " + s)
			}
		}
	}
	return root
}

// readWeb returns the contents of web/<name>.
func readWeb(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(webDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// webFiles returns the names of the frontend's files with the extension ext.
func webFiles(t *testing.T, ext string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(webDir, "*"+ext))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatalf("no %s files in web/", ext)
	}
	names := make([]string, len(paths))
	for i, p := range paths {
		names[i] = filepath.Base(p)
	}
	return names
}

// Every element main.js looks up by ID is on the page, once, so renaming an
// ID in one place and not the other fails here and not in the browser.
func TestScriptIDsExistOnPage(t *testing.T) {
	page := parsePage(t, "index.html")
	re := regexp.MustCompile(`\bel\("([^"]+)"\)|getElementById\("([^"]+)"\)`)
	matches := re.FindAllStringSubmatch(readWeb(t, "main.js"), -1)
	if len(matches) == 0 {
		t.Fatal("main.js looks up no elements by ID; has the pattern changed?")
	}
	for _, m := range matches {
		id := m[1] + m[2]
		page.byID(t, id)
	}
}

// The page's scripts are this origin's modules, and every module main.js
// imports is a file in web/.
func TestScriptsAreLocalModules(t *testing.T) {
	page := parsePage(t, "index.html")
	scripts := page.byTag("script")
	if len(scripts) != 1 {
		t.Fatalf("%d <script> elements, want 1 (main.js)", len(scripts))
	}
	if typ, _ := scripts[0].attr("type"); typ != "module" {
		t.Errorf("script type = %q, want module", typ)
	}
	if src, _ := scripts[0].attr("src"); src != "main.js" {
		t.Errorf("script src = %q, want main.js", src)
	}

	imp := regexp.MustCompile(`(?m)^\s*import\s[^;]*?from\s+"([^"]+)"`)
	for _, name := range webFiles(t, ".js") {
		for _, m := range imp.FindAllStringSubmatch(readWeb(t, name), -1) {
			spec := m[1]
			if !strings.HasPrefix(spec, "./") || strings.Contains(spec[2:], "/") {
				t.Errorf("%s imports %q: import only sibling files as ./name.js", name, spec)
				continue
			}
			if _, err := os.Stat(filepath.Join(webDir, spec[2:])); err != nil {
				t.Errorf("%s imports %q: %v", name, spec, err)
			}
		}
	}
}

// Text from the server (questions, options) and every message are set as
// text, never parsed as HTML, so nothing the API returns can run as script.
func TestScriptsNeverWriteHTML(t *testing.T) {
	sinks := regexp.MustCompile(`\.innerHTML\b|\.outerHTML\b|insertAdjacentHTML|document\.write|\beval\(|new Function\(`)
	for _, name := range webFiles(t, ".js") {
		s := readWeb(t, name)
		if loc := sinks.FindStringIndex(s); loc != nil {
			line := strings.Count(s[:loc[0]], "\n") + 1
			t.Errorf("%s:%d uses %q; set text with textContent instead", name, line, s[loc[0]:loc[1]])
		}
	}
}
