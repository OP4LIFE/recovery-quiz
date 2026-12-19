package frontend

import (
	"encoding/json"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"recoveryquiz/internal/quiz"
)

// Acceptance tests for US-05: "Mobile friendly" (docs/user-stories.md). One
// test per acceptance criterion.
//
// Each criterion is checked three ways:
//   - in styles.css and index.html, always: the rules that make the page fit
//     a phone (viewport, mobile-first media queries, minimum sizes, colours);
//   - in Node ("US-05 ACn" in js/us05.test.js): the quiz is usable with taps
//     alone, against the real API;
//   - in a headless browser 360 px wide, when one is installed
//     (browser_test.go): a script clicks through whole quizzes and measures
//     every screen it passes, every question of the bank included.

// phoneWidth is the narrowest screen the quiz must fit (CSS pixels).
const phoneWidth = 360

// minTapTarget is the smallest tap target, in CSS pixels, both ways.
const minTapTarget = 44

// rootPx is the browser's default root font size: 1rem.
const rootPx = 16

// AC: Responsive layout, usable at a width of 360 px.
func TestUS05_ResponsiveLayoutUsableAt360px(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-05 AC1:`)

	// The page is laid out for the device's width, and the user can still
	// zoom.
	var viewport string
	for _, m := range parsePage(t, "index.html").byTag("meta") {
		if name, _ := m.attr("name"); name == "viewport" {
			viewport, _ = m.attr("content")
		}
	}
	vp := strings.ReplaceAll(viewport, " ", "")
	for _, want := range []string{"width=device-width", "initial-scale=1"} {
		if !strings.Contains(vp, want) {
			t.Errorf("viewport meta %q does not have %s", viewport, want)
		}
	}
	for _, bad := range []string{"user-scalable=no", "user-scalable=0", "maximum-scale"} {
		if strings.Contains(vp, bad) {
			t.Errorf("viewport meta %q has %s: never stop users zooming", viewport, bad)
		}
	}

	// Mobile first: the base rules are the phone layout, and media queries
	// only add room above the phone width. The print layout (US-19) is the
	// one other query: it never applies to a screen.
	for _, r := range parseCSS(t, "styles.css") {
		if r.media == "print" {
			continue
		}
		if r.media != "" {
			m := regexp.MustCompile(`^\(min-width:\s*([\d.]+)(px|rem|em)\)$`).FindStringSubmatch(r.media)
			if m == nil {
				t.Errorf("@media %s: use only (min-width: …) queries, mobile first", r.media)
			} else if px := length(t, m[1]+m[2]); px <= phoneWidth {
				t.Errorf("@media %s applies at %d px", r.media, phoneWidth)
			}
			continue
		}
		for prop, v := range r.decls {
			switch prop {
			case "width", "min-width", "flex-basis":
				for _, l := range regexp.MustCompile(`[\d.]+(px|rem|em)\b`).FindAllString(v, -1) {
					if length(t, l) > phoneWidth-2*rootPx {
						t.Errorf("%s { %s: %s }: wider than a %d px screen allows", r.selector, prop, v, phoneWidth)
					}
				}
			case "white-space":
				if strings.Contains(v, "nowrap") || v == "pre" {
					t.Errorf("%s { white-space: %s }: text that cannot wrap can widen the page", r.selector, v)
				}
			}
		}
	}

	t.Run("in a browser 360 px wide", func(t *testing.T) {
		walks := layoutWalks(t)
		seen := map[string]bool{} // language + question text
		for _, w := range walks {
			for _, s := range w.Screens {
				if s.Viewport != phoneWidth {
					t.Fatalf("%s/%s: the viewport is %v px wide, want %d", w.Pick, s.Name, s.Viewport, phoneWidth)
				}
				for _, b := range s.Boxes {
					if b.Left < -0.5 || b.Right > phoneWidth+0.5 {
						t.Errorf("%s/%s: %s spans %.1f to %.1f px, outside the screen", w.Pick, s.Name, b.What, b.Left, b.Right)
					}
				}
				if s.Question != "" {
					seen[w.Lang+":"+s.Question] = true
				}
			}
		}
		// Every question of the bank was on screen in at least one walk, so
		// a new question or follow-up is measured too. If one is missing,
		// add a pick to testdata/us05_layout.js and layoutWalks that
		// reaches it.
		for _, l := range layoutLanguages {
			for _, q := range quiz.DefaultBank().Questions() {
				if !seen[string(l)+":"+q.TextIn(l)] {
					t.Errorf("question %s was never shown in the %s layout walks", q.ID, l)
				}
			}
		}
	})
}

// AC: Tap targets at least 44 px; no horizontal scrolling.
func TestUS05_TapTargetsAtLeast44pxNoHorizontalScrolling(t *testing.T) {
	runNode(t, newSite(t), nil, `^US-05 AC2:`)

	// Every button class is at least 44 px tall (3rem = 48 px).
	rules := parseCSS(t, "styles.css")
	for _, class := range []string{".primary", ".secondary", ".option"} {
		var minHeight string
		for _, r := range rules {
			if r.media == "" && strings.Contains(","+strings.ReplaceAll(r.selector, " ", "")+",", ","+class+",") {
				if v, ok := r.decls["min-height"]; ok {
					minHeight = v
				}
			}
		}
		if minHeight == "" {
			t.Errorf("%s has no min-height", class)
		} else if px := length(t, minHeight); px < minTapTarget {
			t.Errorf("%s { min-height: %s } is %.0f px, want at least %d", class, minHeight, px, minTapTarget)
		}
	}
	// main.js gives every option button that class.
	if !strings.Contains(readWeb(t, "main.js"), `b.className = "option";`) {
		t.Error(`main.js does not create the option buttons with class "option"`)
	}
	// The page never hides overflow to fake it: content must really fit.
	for _, r := range rules {
		if (r.selector == "html" || r.selector == "body") && strings.Contains(r.decls["overflow-x"]+r.decls["overflow"], "hidden") {
			t.Errorf("%s hides overflow; make the content fit instead", r.selector)
		}
	}

	t.Run("in a browser 360 px wide", func(t *testing.T) {
		for _, w := range layoutWalks(t) {
			for _, s := range w.Screens {
				if s.ScrollWidth > s.ClientWidth {
					t.Errorf("%s/%s: the page is %v px wide in a %v px screen: it scrolls sideways", w.Pick, s.Name, s.ScrollWidth, s.ClientWidth)
				}
				targets := 0
				for _, b := range s.Targets {
					targets++
					if b.Width < minTapTarget || b.Height < minTapTarget {
						t.Errorf("%s/%s: %s is %.0f × %.0f px, want at least %d × %d", w.Pick, s.Name, b.What, b.Width, b.Height, minTapTarget, minTapTarget)
					}
				}
				if targets == 0 && s.Name != "result" {
					t.Errorf("%s/%s: nothing to tap was measured", w.Pick, s.Name)
				}
			}
		}
	})
}

// AC: Simple, readable design.
func TestUS05_SimpleReadableDesign(t *testing.T) {
	rules := parseCSS(t, "styles.css")
	css := readWeb(t, "styles.css")

	// Readable: body text of at least 16 px with room between lines, and no
	// text below 14 px anywhere.
	body := cssDecls(rules, "body")
	if px := length(t, body["font-size"]); px < 16 {
		t.Errorf("body font-size %s is %.1f px, want at least 16", body["font-size"], px)
	}
	if lh, err := strconv.ParseFloat(body["line-height"], 64); err != nil || lh < 1.4 {
		t.Errorf("body line-height %q, want a number of at least 1.4", body["line-height"])
	}
	for _, r := range rules {
		if v, ok := r.decls["font-size"]; ok {
			if px := length(t, v); px < 14 {
				t.Errorf("%s { font-size: %s } is %.1f px, want at least 14", r.selector, v, px)
			}
		}
	}

	// Simple: one column on a phone, the system's own fonts, nothing
	// loaded from elsewhere.
	for _, r := range rules {
		if r.media != "" {
			continue
		}
		if v := r.decls["grid-template-columns"]; v != "" {
			t.Errorf("%s { grid-template-columns: %s }: keep one column on a phone", r.selector, v)
		}
		for _, prop := range []string{"float", "columns", "column-count"} {
			if v, ok := r.decls[prop]; ok && v != "none" {
				t.Errorf("%s { %s: %s }: keep one column on a phone", r.selector, prop, v)
			}
		}
	}
	for _, bad := range []string{"@font-face", "@import", "url("} {
		if strings.Contains(css, bad) {
			t.Errorf("styles.css uses %s; use the system's fonts and nothing loaded from elsewhere", bad)
		}
	}
	if !strings.Contains(body["font-family"], "system-ui") {
		t.Errorf("body font-family %q: use the system's font (system-ui)", body["font-family"])
	}

	// Readable: text colours meet WCAG AA contrast (4.5:1) on the
	// backgrounds they are used on.
	root := cssDecls(rules, ":root")
	color := func(v string) string {
		if m := regexp.MustCompile(`^var\((--[\w-]+)\)$`).FindStringSubmatch(v); m != nil {
			return root[m[1]]
		}
		return v
	}
	pairs := []struct{ fg, bg, use string }{
		{"var(--text)", "var(--card)", "text"},
		{"var(--text)", "var(--bg)", "text on the page"},
		{"var(--muted)", "var(--card)", "progress, facts"},
		{"var(--muted)", "var(--bg)", "the disclaimer"},
		{"var(--error)", "var(--card)", "errors"},
		{"#fff", "var(--accent)", "the Start button"},
		{"#fff", "var(--accent-dark)", "the Start button, hovered"},
		{"var(--accent)", "var(--card)", "Back and Change answers (US-18)"},
		{"var(--accent-dark)", "#f5f8ff", "Back and Change answers, hovered"},
		{"var(--text)", "#eef4ff", "the answer given, marked (US-18)"},
	}
	for _, p := range pairs {
		fg, bg := color(p.fg), color(p.bg)
		if c := contrast(t, fg, bg); c < 4.5 {
			t.Errorf("%s: %s on %s (%s on %s) has contrast %.2f, want at least 4.5", p.use, p.fg, p.bg, fg, bg, c)
		}
	}

	t.Run("in a browser 360 px wide", func(t *testing.T) {
		for _, w := range layoutWalks(t) {
			for _, s := range w.Screens {
				for _, x := range s.Texts {
					if x.Px < 14 {
						t.Errorf("%s/%s: %s is %.1f px, want at least 14", w.Pick, s.Name, x.What, x.Px)
					}
				}
			}
		}
	})
}

// --- Layout walks in a headless browser ------------------------------------

// layoutWalk is what testdata/us05_layout.js measured in one run.
type layoutWalk struct {
	// Pick names the walk: which option it taps, and the language if it is
	// not English ("first", "last/sl").
	Pick string `json:"pick"`
	// Lang is the language the walk took the quiz in (US-20).
	Lang    string         `json:"lang"`
	Error   string         `json:"error"`
	Screens []layoutScreen `json:"screens"`
	// Share is what sharing the result handed over (US-19).
	Share *layoutShare `json:"share"`
}

type layoutScreen struct {
	Name        string       `json:"name"`
	Viewport    float64      `json:"viewport"`
	ClientWidth float64      `json:"clientWidth"`
	ScrollWidth float64      `json:"scrollWidth"`
	Targets     []layoutBox  `json:"targets"`
	Boxes       []layoutBox  `json:"boxes"`
	Texts       []layoutText `json:"texts"`
	Question    string       `json:"question"`
	// Tapped is the label of the option the walk tapped on this screen.
	Tapped string `json:"tapped"`
	// Marked is the label of the option marked as the answer given
	// (US-18), on a question shown again by Back.
	Marked string `json:"marked"`
	// BackButton is the Back button's box, when it is shown (US-18).
	BackButton *layoutBox `json:"backButton"`
	// Result is the result screen's details, on the result screen only.
	Result *layoutResult `json:"result"`
	// Language is the page's <html lang>, Title its document title, and
	// Notes the languages of the medical notes shown (US-09, US-20).
	Language string   `json:"language"`
	Title    string   `json:"title"`
	Notes    []string `json:"notes"`
}

// layoutShare is what the walk saw when it tapped Share and then Copy
// result on the result screen (US-19), through stand-ins for the share
// sheet and the clipboard.
type layoutShare struct {
	// ShareShown: the Share button was on screen (the stand-in share sheet
	// was there).
	ShareShown bool `json:"shareShown"`
	// Keys, Title and Text are what the share sheet was handed.
	Keys  []string `json:"keys"`
	Title string   `json:"title"`
	Text  string   `json:"text"`
	// Copied is what the clipboard was handed, Status the message shown.
	Copied string `json:"copied"`
	Status string `json:"status"`
	// Requests is how many requests the page made meanwhile.
	Requests int `json:"requests"`
	// KeptSession: the page keeps a session ID; ExposesSession: it was in
	// something handed over.
	KeptSession    bool `json:"keptSession"`
	ExposesSession bool `json:"exposesSession"`
}

// layoutResult is what the result screen shows below the total.
type layoutResult struct {
	Areas []struct {
		Name  string `json:"name"`
		Score string `json:"score"`
		Bar   *struct {
			Value  float64 `json:"value"`
			Max    float64 `json:"max"`
			Width  float64 `json:"width"`
			Height float64 `json:"height"`
		} `json:"bar"`
	} `json:"areas"`
	Suggestions []struct {
		Text    string `json:"text"`
		Because string `json:"because"`
	} `json:"suggestions"`
}

type layoutBox struct {
	What   string  `json:"what"`
	Left   float64 `json:"left"`
	Right  float64 `json:"right"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type layoutText struct {
	What string  `json:"what"`
	Px   float64 `json:"px"`
}

// layoutPicks are the walks: which option each one taps. Together they show
// every question of the bank (TestUS05_ResponsiveLayoutUsableAt360px).
var layoutPicks = []string{"first", "last", "middle"}

// layoutLanguages are the languages every pick is walked in (US-20): all
// of quiz.Languages, so the longer Slovenian words are measured at 360 px
// too.
var layoutLanguages = []quiz.Language{quiz.English, quiz.Slovenian}

var (
	layoutMu    sync.Mutex
	layoutCache []layoutWalk
)

// layoutWalks takes the whole quiz once per pick in a headless browser 360 px
// wide, and returns what was measured. The walks are shared by the US-05
// tests; it skips t when no browser is installed.
func layoutWalks(t *testing.T) []layoutWalk {
	t.Helper()
	browser := browserOrSkip(t)
	layoutMu.Lock()
	defer layoutMu.Unlock()
	if layoutCache != nil {
		return layoutCache
	}
	const script = "/__test/us05_layout.js"
	s := newSiteWith(t, withScript(script, filepath.Join("testdata", "us05_layout.js")))
	var walks []layoutWalk
	for _, lang := range layoutLanguages {
		for _, pick := range layoutPicks {
			url := s.URL + framePath + "?width=" + strconv.Itoa(phoneWidth) + "&height=740&pick=" + pick
			name := pick
			if lang != quiz.English {
				url += "&lang=" + string(lang)
				name += "/" + string(lang)
			}
			raw := browse(t, browser, url, "frame-report")
			var w layoutWalk
			if err := json.Unmarshal([]byte(raw), &w); err != nil {
				t.Fatalf("pick %s: bad report: %v\n%s", name, err, raw)
			}
			if w.Error != "" {
				t.Fatalf("pick %s: the walk failed in the browser: %s", name, w.Error)
			}
			if n := len(w.Screens); n < 2+quiz.MinQuestions {
				t.Fatalf("pick %s: %d screens measured, want start, at least %d questions and the result", name, n, quiz.MinQuestions)
			}
			w.Pick, w.Lang = name, string(lang)
			walks = append(walks, w)
		}
	}
	layoutCache = walks
	return walks
}

// --- A small reader for styles.css -----------------------------------------

// cssRule is one rule of a stylesheet: its selector, its declarations and
// the @media condition around it ("" for none).
type cssRule struct {
	media    string
	selector string
	decls    map[string]string
}

// parseCSS reads web/<name>: plain rules and @media blocks of plain rules,
// which is all the frontend's stylesheet uses.
func parseCSS(t *testing.T, name string) []cssRule {
	t.Helper()
	src := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(readWeb(t, name), "")
	var rules []cssRule
	var parse func(src, media string)
	parse = func(src, media string) {
		for {
			open := strings.Index(src, "{")
			if open < 0 {
				if strings.TrimSpace(src) != "" {
					t.Fatalf("%s: unexpected %q", name, strings.TrimSpace(src))
				}
				return
			}
			prelude := strings.TrimSpace(src[:open])
			// Find the matching brace.
			depth, end := 0, -1
			for i := open; i < len(src); i++ {
				switch src[i] {
				case '{':
					depth++
				case '}':
					depth--
				}
				if depth == 0 {
					end = i
					break
				}
			}
			if end < 0 {
				t.Fatalf("%s: unbalanced braces after %q", name, prelude)
			}
			inner := src[open+1 : end]
			src = src[end+1:]
			if cond, ok := strings.CutPrefix(prelude, "@media"); ok {
				if media != "" {
					t.Fatalf("%s: nested @media", name)
				}
				parse(inner, strings.TrimSpace(cond))
				continue
			}
			if strings.HasPrefix(prelude, "@") {
				t.Fatalf("%s: unexpected at-rule %q", name, prelude)
			}
			decls := map[string]string{}
			for _, d := range strings.Split(inner, ";") {
				prop, val, ok := strings.Cut(d, ":")
				if !ok {
					if strings.TrimSpace(d) != "" {
						t.Fatalf("%s: bad declaration %q in %s", name, d, prelude)
					}
					continue
				}
				decls[strings.TrimSpace(prop)] = strings.Join(strings.Fields(val), " ")
			}
			rules = append(rules, cssRule{media: media, selector: strings.Join(strings.Fields(prelude), " "), decls: decls})
		}
	}
	parse(src, "")
	if len(rules) == 0 {
		t.Fatalf("%s has no rules", name)
	}
	return rules
}

// cssDecls merges the declarations of the rules outside @media whose
// selector is exactly sel, later ones winning.
func cssDecls(rules []cssRule, sel string) map[string]string {
	out := map[string]string{}
	for _, r := range rules {
		if r.media == "" && r.selector == sel {
			for k, v := range r.decls {
				out[k] = v
			}
		}
	}
	return out
}

// length converts a CSS length in px, rem or em (or 0) to pixels, taking 1rem and
// 1em as 16 px (the root size; the stylesheet's em sizes are relative to
// text of about that size).
func length(t *testing.T, v string) float64 {
	t.Helper()
	if strings.TrimSpace(v) == "0" {
		return 0
	}
	m := regexp.MustCompile(`^([\d.]+)(px|rem|em)$`).FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		t.Fatalf("not a px, rem or em length: %q", v)
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		t.Fatal(err)
	}
	if m[2] == "px" {
		return n
	}
	return n * rootPx
}

// contrast is the WCAG contrast ratio of two #rgb or #rrggbb colours.
func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	la, lb := luminance(t, a), luminance(t, b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func luminance(t *testing.T, hex string) float64 {
	t.Helper()
	h := strings.TrimPrefix(hex, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 || !strings.HasPrefix(hex, "#") {
		t.Fatalf("not a #rgb or #rrggbb colour: %q", hex)
	}
	var lum float64
	for i, w := range []float64{0.2126, 0.7152, 0.0722} {
		n, err := strconv.ParseUint(h[2*i:2*i+2], 16, 8)
		if err != nil {
			t.Fatalf("bad colour %q: %v", hex, err)
		}
		c := float64(n) / 255
		if c <= 0.04045 {
			c /= 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		lum += w * c
	}
	return lum
}
