package quiz

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// Golden files freeze a scoring version (US-13). Results someone has seen
// must not change under the same version, so for each version two files are
// recorded in testdata:
//
//   - rules_<version>.golden: every input to scoring, readable, so a review
//     shows exactly what changed: each question's area, topic, branching and
//     options (value, label, points, tags), the area weights, the label of
//     every total 0-100 and the suggestion rules. Question texts are left out
//     (they must stay in Go, and the default bank never scores them).
//   - results_<version>.golden: the exact result, one JSON line per answer
//     set, for a sample of answer sets (goldenAnswerSets) that exercises the
//     scoring and ranking code. All 4 million answer sets would be too many.
//
// After an intended change to anything that can change a result:
//
//  1. bump ScoringVersion (v1 → v2),
//  2. run go test ./internal/quiz -run TestGolden -update, which records the
//     new version's files,
//  3. review the diff against the previous version's files and commit.
//
// -update never overwrites a golden file: a released version is fixed.
// Before the first release a version's files may be deleted and recorded
// again.

var update = flag.Bool("update", false, "record the golden files of the current ScoringVersion if they do not exist yet")

func goldenPath(kind, version string) string {
	return filepath.Join("testdata", kind+"_"+version+".golden")
}

// writeGolden creates path with data, refusing to overwrite it.
func writeGolden(t *testing.T, path string, data []byte) {
	t.Helper()
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("%s already exists: a released scoring version is fixed. Bump ScoringVersion to record new golden files (or, before the first release, delete the file)", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("recorded %s", path)
}

func readGolden(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v\nrecord it with: go test ./internal/quiz -run TestGolden -update", err)
	}
	return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
}

const bumpHint = "If the rules changed on purpose, bump ScoringVersion and record new golden files (see result_golden_test.go)."

// --- Rules ---

type goldenRules struct {
	ScoringVersion string             `json:"scoringVersion"`
	Questions      []goldenQuestion   `json:"questions"`
	AreaWeights    []goldenWeight     `json:"areaWeights"`
	Labels         []goldenLabelRange `json:"labels"`
	Suggestions    goldenSuggestions  `json:"suggestions"`
}

type goldenQuestion struct {
	ID      string         `json:"id"`
	Area    Area           `json:"area"`
	Topic   string         `json:"topic"`
	ShowIf  *Condition     `json:"showIf,omitempty"`
	Options []goldenOption `json:"options"`
}

type goldenOption struct {
	Value  string `json:"value"`
	Label  string `json:"label"`
	Points int    `json:"points"`
	Tags   []Tag  `json:"tags,omitempty"`
}

type goldenWeight struct {
	Area   Area `json:"area"`
	Weight int  `json:"weight"`
}

// goldenLabelRange is a run of totals with the same LabelFor, found by
// calling LabelFor on every total, so it pins the function, not the table.
type goldenLabelRange struct {
	From  int   `json:"from"`
	To    int   `json:"to"`
	Label Label `json:"label"`
}

type goldenSuggestions struct {
	Min   int          `json:"min"`
	Max   int          `json:"max"`
	Rules []goldenRule `json:"rules"`
}

type goldenRule struct {
	ID   string `json:"id"`
	Area Area   `json:"area"`
	Tags []Tag  `json:"tags,omitempty"`
	Text string `json:"text"`
}

func currentRules() goldenRules {
	g := goldenRules{
		ScoringVersion: ScoringVersion,
		Suggestions:    goldenSuggestions{Min: MinSuggestions, Max: MaxSuggestions},
	}
	for _, q := range DefaultBank().Questions() {
		gq := goldenQuestion{ID: q.ID, Area: q.Area, Topic: q.Topic, ShowIf: q.ShowIf}
		for _, o := range q.Options {
			gq.Options = append(gq.Options, goldenOption{Value: o.Value, Label: o.Label, Points: o.Points, Tags: o.Tags})
		}
		g.Questions = append(g.Questions, gq)
	}
	for _, a := range Areas {
		g.AreaWeights = append(g.AreaWeights, goldenWeight{Area: a, Weight: areaWeights[a]})
	}
	for total := 0; total <= 100; total++ {
		l := LabelFor(total)
		if n := len(g.Labels); n > 0 && g.Labels[n-1].Label == l {
			g.Labels[n-1].To = total
			continue
		}
		g.Labels = append(g.Labels, goldenLabelRange{From: total, To: total, Label: l})
	}
	for _, ru := range suggestionRules {
		g.Suggestions.Rules = append(g.Suggestions.Rules, goldenRule{ID: ru.ID, Area: ru.Area, Tags: ru.Tags, Text: ru.Text})
	}
	return g
}

func TestGoldenRules(t *testing.T) {
	got, err := json.MarshalIndent(currentRules(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := goldenPath("rules", ScoringVersion)
	if *update {
		writeGolden(t, path, got)
	}
	want := readGolden(t, path)
	if !bytes.Equal(got, want) {
		t.Errorf("the scoring rules differ from %s, so results under %s would change.\n%s\n%s",
			path, ScoringVersion, firstDiff(string(got), string(want)), bumpHint)
	}
}

// firstDiff describes the first line where got and want differ.
func firstDiff(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var gl, wl string
		if i < len(g) {
			gl = g[i]
		}
		if i < len(w) {
			wl = w[i]
		}
		if gl != wl {
			return "line " + strconv.Itoa(i+1) + ":\n got: " + gl + "\nwant: " + wl
		}
	}
	return "(no line differs)"
}

// --- Results ---

// goldenCase is one line of a results file: answers given and their result.
type goldenCase struct {
	Answers []goldenAnswer `json:"answers"`
	Result  Result         `json:"result"`
}

type goldenAnswer struct {
	QuestionID string `json:"questionId"`
	Value      string `json:"value"`
}

func answersKey(as []Answer) string {
	parts := make([]string, len(as))
	for i, a := range as {
		parts[i] = a.QuestionID + "=" + a.Value
	}
	return strings.Join(parts, ",")
}

// goldenAnswerSets is the sample of finished runs the results file pins,
// without duplicates, in a fixed order:
//
//   - scoredRuns: every path with best, worst and mixed answers;
//   - from the best and from the worst run on every path, each single answer
//     changed to each of its other options (this reaches every option, every
//     suggestion rule and the edges of the fallback logic);
//   - a fixed pseudo-random sample of whole runs, for mixed results.
func goldenAnswerSets(t *testing.T) []*Run {
	t.Helper()
	bank := DefaultBank()
	var out []*Run
	seen := make(map[string]bool)
	add := func(r *Run) {
		if k := answersKey(r.Answers()); !seen[k] {
			seen[k] = true
			out = append(out, r)
		}
	}

	for _, sr := range scoredRuns(t) {
		add(sr.run)
	}

	// play answers live, picking each option with pick(question, step).
	play := func(pick func(q Question, step int) Option) *Run {
		r := NewRun(bank)
		for i := 0; !r.Done(); i++ {
			q, _ := r.Current()
			mustSubmit(t, r, q.ID, pick(q, i).Value)
		}
		return r
	}
	for _, p := range allPaths(t, bank) {
		for _, best := range []bool{true, false} {
			base := func(q Question) Option {
				if v, ok := p.answerTo(q.ID); ok && isTrigger(bank, q.ID) {
					o, _ := q.Option(v)
					return o
				}
				return extreme(q, best)
			}
			for target := range p.answers {
				q, _ := bank.Question(p.answers[target].QuestionID)
				for _, alt := range q.Options {
					add(play(func(cur Question, _ int) Option {
						if cur.ID == q.ID {
							return alt
						}
						return base(cur)
					}))
				}
			}
		}
	}

	// A fixed linear congruential generator, so the sample never depends on
	// math/rand's algorithm.
	x := uint64(13)
	for i := 0; i < 300; i++ {
		add(play(func(q Question, _ int) Option {
			x = x*6364136223846793005 + 1442695040888963407
			return q.Options[(x>>33)%uint64(len(q.Options))]
		}))
	}
	return out
}

// isTrigger reports whether some condition of bank reads id's answer.
func isTrigger(bank *Bank, id string) bool {
	for _, q := range bank.Questions() {
		if q.ShowIf != nil && q.ShowIf.QuestionID == id {
			return true
		}
	}
	return false
}

func TestGoldenResults(t *testing.T) {
	path := goldenPath("results", ScoringVersion)
	if *update {
		var buf bytes.Buffer
		for _, r := range goldenAnswerSets(t) {
			res, err := r.Result(ScoringVersion)
			if err != nil {
				t.Fatal(err)
			}
			c := goldenCase{Result: res}
			for _, a := range r.Answers() {
				c.Answers = append(c.Answers, goldenAnswer(a))
			}
			line, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			buf.Write(line)
			buf.WriteByte('\n')
		}
		writeGolden(t, path, buf.Bytes())
	}

	var golden []goldenCase
	sc := bufio.NewScanner(bytes.NewReader(readGolden(t, path)))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for line := 1; sc.Scan(); line++ {
		var c goldenCase
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&c); err != nil {
			t.Fatalf("%s:%d: %v", path, line, err)
		}
		golden = append(golden, c)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(golden) == 0 {
		t.Fatalf("%s has no cases", path)
	}

	// Stored answers, replayed as M3 will replay a session, give exactly the
	// recorded result.
	bank := DefaultBank()
	pinned := make(map[string]bool, len(golden))
	for i, c := range golden {
		answers := make([]Answer, len(c.Answers))
		for j, a := range c.Answers {
			answers[j] = Answer(a)
		}
		key := answersKey(answers)
		pinned[key] = true
		r, err := ResumeRun(bank, answers)
		if err != nil {
			t.Errorf("%s:%d (%s): stored answers no longer replay: %v", path, i+1, key, err)
			continue
		}
		got, err := r.Result(c.Result.ScoringVersion)
		if err != nil {
			t.Errorf("%s:%d (%s): %v", path, i+1, key, err)
			continue
		}
		if !reflect.DeepEqual(got, c.Result) {
			gj, _ := json.Marshal(got)
			wj, _ := json.Marshal(c.Result)
			t.Errorf("%s:%d (%s): result changed under scoring version %s.\n got: %s\nwant: %s\n%s",
				path, i+1, key, c.Result.ScoringVersion, gj, wj, bumpHint)
		}
	}

	// The whole current sample is pinned, so new content (a question, an
	// option) cannot add results no golden file covers.
	for _, r := range goldenAnswerSets(t) {
		if k := answersKey(r.Answers()); !pinned[k] {
			t.Errorf("answers %s have no golden result in %s: the content changed. %s", k, path, bumpHint)
		}
	}
}
