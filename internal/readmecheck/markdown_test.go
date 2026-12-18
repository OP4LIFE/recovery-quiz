package readmecheck

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// root returns the repository root: the nearest folder above this package
// that holds go.mod.
func root(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test's folder")
		}
		dir = parent
	}
}

// read returns a repository file, by its slash-separated path from the root.
func read(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("reading %s: %v", rel, err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

func exists(t *testing.T, rel string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(root(t), filepath.FromSlash(rel)))
	return err == nil
}

// heading is a Markdown ATX heading outside fenced code blocks.
type heading struct {
	level int
	text  string
	line  int // index into the document's lines
}

var headingRe = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)

func headings(lines []string) []heading {
	var hs []heading
	fenced := false
	for i, l := range lines {
		if strings.HasPrefix(l, "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if m := headingRe.FindStringSubmatch(l); m != nil {
			hs = append(hs, heading{level: len(m[1]), text: m[2], line: i})
		}
	}
	return hs
}

// section returns the body under the heading whose text is title, or else
// the first one that contains it (case ignored), up to the next heading of the same or a higher level. It
// fails the test when there is no such heading or the body is empty.
func section(t *testing.T, doc, title string) string {
	t.Helper()
	lines := strings.Split(doc, "\n")
	hs := headings(lines)
	match := slices.IndexFunc(hs, func(h heading) bool { return strings.EqualFold(h.text, title) })
	if match < 0 {
		match = slices.IndexFunc(hs, func(h heading) bool {
			return strings.Contains(strings.ToLower(h.text), strings.ToLower(title))
		})
	}
	if match >= 0 {
		i, h := match, hs[match]
		end := len(lines)
		for _, next := range hs[i+1:] {
			if next.level <= h.level {
				end = next.line
				break
			}
		}
		body := strings.TrimSpace(strings.Join(lines[h.line+1:end], "\n"))
		if body == "" {
			t.Fatalf("README section %q is empty", h.text)
		}
		return body
	}
	t.Fatalf("README has no section titled %q", title)
	return ""
}

// slug is the anchor GitHub gives a heading.
func slug(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

func anchors(doc string) map[string]bool {
	set := map[string]bool{}
	for _, h := range headings(strings.Split(doc, "\n")) {
		set[slug(h.text)] = true
	}
	return set
}

// mustContain fails for every want missing from text.
func mustContain(t *testing.T, where, text string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(text, w) {
			t.Errorf("%s does not mention %q", where, w)
		}
	}
}

// mustContainFold is mustContain with case ignored.
func mustContainFold(t *testing.T, where, text string, wants ...string) {
	t.Helper()
	lower := strings.ToLower(text)
	for _, w := range wants {
		if !strings.Contains(lower, strings.ToLower(w)) {
			t.Errorf("%s does not mention %q", where, w)
		}
	}
}

func TestSection(t *testing.T) {
	doc := "# T\n## A\nbody a\n### A1\nsub\n```\n## not a heading\n```\n## B\nbody b\n"
	if got := section(t, doc, "a"); !strings.Contains(got, "sub") || !strings.Contains(got, "not a heading") || strings.Contains(got, "body b") {
		t.Errorf("section A = %q", got)
	}
	if got := section(t, doc, "A1"); strings.Contains(got, "body b") || !strings.Contains(got, "sub") {
		t.Errorf("section A1 = %q", got)
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Deviations from the required tech":              "deviations-from-the-required-tech",
		"API (draft)":                                    "api-draft",
		"What would change for real health data (HIPAA)": "what-would-change-for-real-health-data-hipaa",
		"US-16 — README":                                 "us-16--readme",
	} {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}
