package quiz

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Acceptance tests for US-13: "Repeatable calculation" (docs/user-stories.md).
// One test per acceptance criterion, run against the real question bank over
// scoredRuns (every path, with best, worst and mixed answers; see
// us07_acceptance_test.go). The golden file test (result_golden_test.go)
// pins the exact v1 results on top of this.
//
// Sessions are not stored yet. These tests pin the domain contract M3 must
// use: POST /sessions stores ScoringVersion with the session, the answers are
// stored in the order given (Run.Answers), and GET /sessions/{id}/result
// replays them with ResumeRun and returns Run.Result(stored version) as is,
// never a result saved earlier or computed with another version.

// AC: The same answers always give the same scores and suggestions (no
// randomness, no dependence on time).
func TestUS13_SameAnswersSameResult(t *testing.T) {
	t.Run("repeated and replayed runs agree", func(t *testing.T) {
		for _, sr := range scoredRuns(t) {
			want, err := sr.run.Result(ScoringVersion)
			if err != nil {
				t.Fatalf("%s: %v", sr.name, err)
			}
			// Go randomises map iteration on every range, so repeating the
			// computation many times would expose any dependence on it.
			for i := 0; i < 20; i++ {
				got, err := sr.run.Result(ScoringVersion)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("%s: call %d gave %+v, %v; want %+v", sr.name, i+2, got, err, want)
				}
				// The same answers given in a separate run, on a separately
				// built bank, give the same result.
				r, err := ResumeRun(DefaultBank(), sr.run.Answers())
				if err != nil {
					t.Fatalf("%s: %v", sr.name, err)
				}
				got, err = r.Result(ScoringVersion)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("%s: replay %d gave %+v, %v; want %+v", sr.name, i+1, got, err, want)
				}
			}
		}
	})

	t.Run("the domain code cannot depend on time, randomness or map order", func(t *testing.T) {
		checkDeterministicSource(t)
	})
}

// allowedImports are the only packages the domain code may import. None of
// them reads the clock, the environment or a random source. A new import
// must be checked for that before it is added here.
var allowedImports = map[string]bool{
	"errors":       true,
	"fmt":          true,
	"sort":         true,
	"strconv":      true,
	"strings":      true,
	"unicode":      true,
	"unicode/utf8": true,
}

// checkDeterministicSource type-checks the non-test files of this package and
// fails on anything that can make a result vary between calls: an import
// outside allowedImports (time, math/rand, crypto/rand, os, maps, ...), a
// range over a map (its order is random), a goroutine or a select.
func checkDeterministicSource(t *testing.T) {
	t.Helper()
	fset := token.NewFileSet()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		t.Fatal("no source files found")
	}

	for _, f := range files {
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if !allowedImports[path] {
				t.Errorf("%s imports %q, which is not in allowedImports: the domain code must not read time, randomness or the environment (US-13)", fset.Position(imp.Pos()), path)
			}
		}
	}

	info := &types.Info{Types: make(map[ast.Expr]types.TypeAndValue)}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	if _, err := conf.Check("recoveryquiz/internal/quiz", fset, files, info); err != nil {
		t.Fatalf("type-checking the package: %v", err)
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.RangeStmt:
				if _, isMap := info.TypeOf(n.X).Underlying().(*types.Map); isMap {
					t.Errorf("%s ranges over a map, whose order is random: range over a slice in a fixed order instead (US-13)", fset.Position(n.Pos()))
				}
			case *ast.GoStmt:
				t.Errorf("%s starts a goroutine: the domain code must run in a fixed order (US-13)", fset.Position(n.Pos()))
			case *ast.SelectStmt:
				t.Errorf("%s uses select, whose choice is random (US-13)", fset.Position(n.Pos()))
			}
			return true
		})
	}
}

// AC: The result is computed from the stored answers and can be recomputed
// at any time.
func TestUS13_ResultIsRecomputedFromStoredAnswers(t *testing.T) {
	// A run holds nothing but its bank and its answers: no timestamp, cached
	// result or random seed that could make a stored session score
	// differently later.
	var fields []string
	typ := reflect.TypeOf(Run{})
	for i := 0; i < typ.NumField(); i++ {
		fields = append(fields, typ.Field(i).Name)
	}
	if want := []string{"bank", "answers"}; !reflect.DeepEqual(fields, want) {
		t.Fatalf("Run's fields = %v, want %v: anything else would be state that the stored answers do not capture", fields, want)
	}

	for _, sr := range scoredRuns(t) {
		want, err := sr.run.Result(ScoringVersion)
		if err != nil {
			t.Fatalf("%s: %v", sr.name, err)
		}

		// Store the answers as M3 will (JSON, in order), load them back
		// and rebuild the run from them alone.
		stored, err := json.Marshal(sr.run.Answers())
		if err != nil {
			t.Fatal(err)
		}
		var loaded []Answer
		if err := json.Unmarshal(stored, &loaded); err != nil {
			t.Fatal(err)
		}
		r, err := ResumeRun(DefaultBank(), loaded)
		if err != nil {
			t.Fatalf("%s: stored answers do not replay: %v", sr.name, err)
		}
		got, err := r.Result(ScoringVersion)
		if err != nil {
			t.Fatalf("%s: %v", sr.name, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: recomputed result %+v, want %+v", sr.name, got, want)
		}

		// Computing a result only reads the run: afterwards it has the same
		// answers and the same (finished) step, so it can be recomputed any
		// number of times.
		before, step := r.Answers(), r.Step()
		for i := 0; i < 3; i++ {
			if _, err := r.Result(ScoringVersion); err != nil {
				t.Fatal(err)
			}
		}
		if !reflect.DeepEqual(r.Answers(), before) || !reflect.DeepEqual(r.Step(), step) {
			t.Errorf("%s: computing the result changed the run", sr.name)
		}
	}

	// Until the last answer there is nothing to recompute.
	r := NewRun(DefaultBank())
	if _, err := r.Result(ScoringVersion); !errors.Is(err, ErrNotFinished) {
		t.Errorf("unfinished run: error = %v, want ErrNotFinished", err)
	}
}

// AC: The session stores a scoringVersion, so later rule changes don't
// silently change old results.
//
// Storing it is M3's job (POST /sessions saves ScoringVersion, GET /result
// passes the stored value to Run.Result). This pins the domain side: there is
// a version to store, a result says which version made it, it is computed
// only with the version asked for, and a version's results are frozen by its
// golden file.
func TestUS13_ScoringVersionIsStoredAndHonoured(t *testing.T) {
	if !regexp.MustCompile(`^v[1-9][0-9]*$`).MatchString(ScoringVersion) {
		t.Fatalf("ScoringVersion = %q, want v1, v2, ...", ScoringVersion)
	}

	r := finishedRun(t)
	res, err := r.Result(ScoringVersion)
	if err != nil {
		t.Fatal(err)
	}
	if res.ScoringVersion != ScoringVersion {
		t.Errorf("result says version %q, want %q", res.ScoringVersion, ScoringVersion)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		ScoringVersion string `json:"scoringVersion"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.ScoringVersion != ScoringVersion {
		t.Errorf("JSON scoringVersion = %q (%v), want %q", body.ScoringVersion, err, ScoringVersion)
	}

	// A session stored under rules this build does not compute is refused,
	// never silently scored with today's rules.
	for _, v := range []string{"", "v0", "v999"} {
		if _, err := r.Result(v); !errors.Is(err, ErrUnsupportedScoringVersion) {
			t.Errorf("Result(%q): error = %v, want ErrUnsupportedScoringVersion", v, err)
		}
	}

	// The version's rules and results are frozen by its golden files
	// (TestGoldenRules, TestGoldenResults), and there are golden files only
	// for versions this build computes: retiring a version removes its files
	// along with the code that computed it.
	for _, kind := range []string{"rules", "results"} {
		if _, err := os.Stat(goldenPath(kind, ScoringVersion)); err != nil {
			t.Errorf("no golden %s for %s: %v", kind, ScoringVersion, err)
		}
	}
	goldens, err := filepath.Glob(filepath.Join("testdata", "*.golden"))
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range goldens {
		name := strings.TrimSuffix(filepath.Base(g), ".golden")
		if v := name[strings.LastIndex(name, "_")+1:]; v != ScoringVersion {
			t.Errorf("%s is for scoring version %s, which this build does not compute: remove it with the version", g, v)
		}
	}
}
