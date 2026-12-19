package quiz

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// Acceptance tests for US-10: "The server chooses the questions"
// (docs/user-stories.md). One test per acceptance criterion, run against the
// real question bank.
//
// The HTTP API does not exist yet (M3). These tests pin the domain contract
// the API will expose: Run.Step is what the client gets, Run.Submit is the
// only way forward. The M3 handler tests must check the same criteria over
// HTTP.

// firstValue is a valid answer to q.
func firstValue(q Question) string { return q.Options[0].Value }

// AC: The API returns one question at a time.
func TestUS10_ReturnsOneQuestionAtATime(t *testing.T) {
	bank := DefaultBank()
	for _, p := range allPaths(t, bank) {
		asking, last := p.steps[:len(p.steps)-1], p.steps[len(p.steps)-1]
		seen := make(map[string]bool)
		for i, s := range asking {
			if s.Done || s.Question == nil {
				t.Fatalf("%s: step %d: done=%v question=%v, want exactly one question", p, i, s.Done, s.Question)
			}
			if seen[s.Question.ID] {
				t.Errorf("%s: step %d: question %q asked twice", p, i, s.Question.ID)
			}
			seen[s.Question.ID] = true

			// Progress counts this path. Total may shrink when a branch is
			// not taken (US-03), but never below the questions still asked.
			if s.Progress.Answered != i {
				t.Errorf("%s: step %d: answered = %d, want %d", p, i, s.Progress.Answered, i)
			}
			if s.Progress.Total < len(asking) {
				t.Errorf("%s: step %d: total = %d, but the path has %d questions", p, i, s.Progress.Total, len(asking))
			}

			// The serialised step names exactly one question: no other
			// question's text reaches the client before it is asked.
			raw, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range bank.Questions() {
				if q.ID != s.Question.ID && bytes.Contains(raw, []byte(q.Text)) {
					t.Errorf("%s: step %d (%q) also contains the text of %q", p, i, s.Question.ID, q.ID)
				}
			}
		}
		if !last.Done || last.Question != nil {
			t.Errorf("%s: final step = %+v, want done with no question", p, last)
		}
		if want := (Progress{Answered: len(asking), Total: len(asking)}); last.Progress != want {
			t.Errorf("%s: final progress = %+v, want %+v", p, last.Progress, want)
		}
	}
}

// AC: The client cannot ask for an arbitrary question or skip ahead.
func TestUS10_ClientCannotPickOrSkipQuestions(t *testing.T) {
	bank := DefaultBank()
	all := bank.Questions()
	r := NewRun(bank)

	for pos := 0; !r.Done(); pos++ {
		cur, _ := r.Current()
		before := r.Step()

		// Answering any other question, earlier or later, with a value that
		// would be valid for it, is refused and changes nothing.
		attempts := []Answer{{QuestionID: "unknown_question", Value: "1"}}
		for _, q := range all {
			if q.ID != cur.ID {
				attempts = append(attempts, Answer{QuestionID: q.ID, Value: firstValue(q)})
			}
		}
		for _, a := range attempts {
			if err := r.Submit(a.QuestionID, a.Value); !errors.Is(err, ErrNotCurrentQuestion) {
				t.Errorf("at %q, answering %q: error = %v, want %v", cur.ID, a.QuestionID, err, ErrNotCurrentQuestion)
			}
			if after := r.Step(); !reflect.DeepEqual(after, before) {
				t.Fatalf("at %q, answering %q moved the run to %+v", cur.ID, a.QuestionID, after)
			}
		}

		// The only way forward is to answer the current question.
		mustSubmit(t, r, cur.ID, firstValue(cur))
		if r.Progress().Answered != pos+1 {
			t.Fatalf("after answering %q, answered = %d, want %d", cur.ID, r.Progress().Answered, pos+1)
		}
	}

	// A stored session cannot be used to jump ahead either.
	if _, err := ResumeRun(bank, []Answer{{all[1].ID, firstValue(all[1])}}); !errors.Is(err, ErrNotCurrentQuestion) {
		t.Errorf("resuming with a skipped question: error = %v, want %v", err, ErrNotCurrentQuestion)
	}

	// Structural guard: Run offers the client no way to fetch a question by
	// ID or jump to a position. Adding an exported method to Run must be a
	// conscious choice that keeps this criterion, so update this list only
	// after checking that.
	// Score (US-07), Suggestions (US-08) and Result (US-13) only read a
	// finished run, so they cannot move a run. Repeat (US-12) only reads
	// answers already given: it returns the step the client was shown after
	// one of them, so it reveals nothing the client has not seen and cannot
	// move a run either. Review and After (US-18) show only questions the
	// user has answered, with their own answer, and fail with ErrNotAnswered
	// for any other. Change (US-18) only replaces an answer already given,
	// and the branching is decided again by the same plan: it can never
	// answer, reveal or skip a question still to be asked.
	wantMethods := []string{"After", "Answers", "Change", "Current", "Done", "Progress", "Repeat", "Result", "Review", "Score", "Step", "Submit", "Suggestions"}
	if got := exportedMethods(reflect.TypeOf(&Run{})); !reflect.DeepEqual(got, wantMethods) {
		t.Errorf("Run's exported methods = %v, want %v", got, wantMethods)
	}
}

// AC: The question bank and branching rules live only in the Go backend.
func TestUS10_BankAndRulesStayOnServer(t *testing.T) {
	t.Run("client view carries no scoring or rules", func(t *testing.T) {
		// Only these fields may ever be sent. Points, tags and branch
		// conditions must stay server-side.
		checkFields(t, reflect.TypeOf(Step{}), []string{"Back", "Done", "Progress", "Question"})
		checkFields(t, reflect.TypeOf(ClientQuestion{}), []string{"Answer", "ID", "Kind", "Options", "Text"})
		checkFields(t, reflect.TypeOf(ClientOption{}), []string{"Label", "Value"})
		checkFields(t, reflect.TypeOf(Progress{}), []string{"Answered", "Total"})

		for _, p := range allPaths(t, DefaultBank()) {
			for i, s := range p.steps {
				raw, err := json.Marshal(s)
				if err != nil {
					t.Fatal(err)
				}
				lower := strings.ToLower(string(raw))
				for _, key := range []string{`"points"`, `"tags"`, `"area"`, `"showif"`, `"show_if"`, `"condition"`} {
					if strings.Contains(lower, key) {
						t.Errorf("%s: step %d JSON contains %s: %s", p, i, key, raw)
					}
				}
				// Tag values are not searched for: some equal question IDs
				// (screens_before_bed), and the field allowlist above already
				// keeps tags out.
			}
		}
	})

	t.Run("no copy of the bank outside Go code", func(t *testing.T) {
		// The frontend and any config must get questions from the API, never
		// from their own copy. Docs are allowed to quote questions.
		root := moduleRoot(t)
		// In every language (US-20): a translation is a copy too.
		var texts []string
		for _, q := range DefaultBank().Questions() {
			for _, l := range Languages {
				texts = append(texts, q.TextIn(l))
			}
		}
		skipDirs := map[string]bool{".git": true, "docs": true, "node_modules": true, ".aws-sam": true}
		sourceExt := map[string]bool{
			".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".tsx": true, ".jsx": true,
			".vue": true, ".svelte": true, ".html": true, ".css": true,
			".json": true, ".yaml": true, ".yml": true, ".toml": true,
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if path != root && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
					return filepath.SkipDir
				}
				return nil
			}
			if !sourceExt[strings.ToLower(filepath.Ext(path))] {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, text := range texts {
				if bytes.Contains(data, []byte(text)) {
					rel, _ := filepath.Rel(root, path)
					t.Errorf("%s contains question text %q; questions must come from the Go backend", rel, text)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

func exportedMethods(typ reflect.Type) []string {
	var names []string
	for i := 0; i < typ.NumMethod(); i++ {
		names = append(names, typ.Method(i).Name)
	}
	sort.Strings(names)
	return names
}

func checkFields(t *testing.T, typ reflect.Type, want []string) {
	t.Helper()
	var got []string
	for i := 0; i < typ.NumField(); i++ {
		got = append(got, typ.Field(i).Name)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s fields = %v, want %v: only these may be sent to the client", typ.Name(), got, want)
	}
}

// moduleRoot finds the directory holding go.mod, walking up from the test's
// working directory (the package directory).
func moduleRoot(t *testing.T) string {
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
			t.Fatal("go.mod not found above the test directory")
		}
		dir = parent
	}
}
