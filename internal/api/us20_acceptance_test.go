package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// Acceptance tests for US-20: "Use the quiz in Slovenian or English"
// (docs/user-stories.md), over the HTTP API with the real question bank.
// Every path through the quiz is taken in every language, so a new
// question, option, rule or language is covered without touching these
// tests.
//
// That every text exists in both languages (AC3) is checked in
// internal/quiz, where the texts are; the start screen's switch, the UI
// strings and the disclaimer in both languages in internal/frontend.

// startIn starts a session in language l with POST /sessions {"language"}.
func (s *server) startIn(t *testing.T, l quiz.Language) session.State {
	t.Helper()
	w := s.do(t, http.MethodPost, "/sessions", `{"language":"`+string(l)+`"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("POST /sessions in %s = %d: %s", l, w.Code, w.Body)
	}
	return state(t, w)
}

// result reads GET /result strictly into a quiz.Result.
func (s *server) result(t *testing.T, id string) quiz.Result {
	t.Helper()
	w := s.do(t, http.MethodGet, "/sessions/"+id+"/result", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /result = %d: %s", w.Code, w.Body)
	}
	dec := json.NewDecoder(w.Body)
	dec.DisallowUnknownFields()
	var res quiz.Result
	if err := dec.Decode(&res); err != nil {
		t.Fatal(err)
	}
	return res
}

// completePaths is every complete answer set walk reaches.
func completePaths(t *testing.T, bank *quiz.Bank) [][]quiz.Answer {
	t.Helper()
	var out [][]quiz.Answer
	walk(t, bank, func(t *testing.T, answers []quiz.Answer, done bool) {
		if done {
			out = append(out, answers)
		}
	})
	return out
}

// checkStateIn checks that st is the step English run r shows, in l.
func checkStateIn(t *testing.T, bank *quiz.Bank, st session.State, want quiz.Step, l quiz.Language, where string) {
	t.Helper()
	if st.Language != l {
		t.Errorf("%s: language %q, want %q", where, st.Language, l)
	}
	if loc := bank.LocalizeStep(want, l); !reflect.DeepEqual(st.Step, loc) {
		t.Errorf("%s: step %+v, want %+v", where, st.Step, loc)
	}
	if st.Question == nil {
		return
	}
	q, _ := bank.Question(st.Question.ID)
	if st.Question.Text != q.TextIn(l) {
		t.Errorf("%s: question %q is %q, want it in %s: %q", where, q.ID, st.Question.Text, l, q.TextIn(l))
	}
	for _, o := range st.Question.Options {
		opt, _ := q.Option(o.Value)
		if o.Label != opt.LabelIn(l) {
			t.Errorf("%s: option %q is %q, want it in %s: %q", where, o.Value, o.Label, l, opt.LabelIn(l))
		}
	}
}

// AC1: the language is chosen at the start and kept for the session; every
// question, answer, result and suggestion is shown in it. Every path is
// taken in every language: each state after an answer, the state on a
// reload, an answered question shown again (US-18), a repeated answer
// (US-12) and the result are all in the session's language.
func TestUS20_AC1_ChosenAtStartAndKeptForTheSession(t *testing.T) {
	bank := quiz.DefaultBank()
	paths := completePaths(t, bank)
	for _, l := range quiz.Languages {
		for _, answers := range paths {
			s := newServer(t)
			st := s.startIn(t, l)
			id := st.SessionID
			run := quiz.NewRun(bank)
			checkStateIn(t, bank, st, run.Step(), l, where(nil))
			if got := s.stored(t, id).Language; got != l {
				t.Fatalf("stored language %q, want %q", got, l)
			}
			for i, a := range answers {
				code, body := s.answer(t, id, a.QuestionID, a.Value)
				if code != http.StatusOK {
					t.Fatalf("%s: answer = %d %s", where(answers[:i]), code, body)
				}
				var got session.State
				if err := json.Unmarshal([]byte(body), &got); err != nil {
					t.Fatal(err)
				}
				if err := run.Submit(a.QuestionID, a.Value); err != nil {
					t.Fatal(err)
				}
				checkStateIn(t, bank, got, run.Step(), l, where(answers[:i+1]))
			}
			// A reload, Back to the first question and a repeated answer.
			checkStateIn(t, bank, state(t, s.do(t, http.MethodGet, "/sessions/"+id, "")), run.Step(), l, "reload")
			review, _ := run.Review(answers[0].QuestionID)
			checkStateIn(t, bank, state(t, s.do(t, http.MethodGet, "/sessions/"+id+"/answers/"+answers[0].QuestionID, "")), review, l, "back")
			_, body := s.answer(t, id, answers[0].QuestionID, answers[0].Value)
			var repeat session.State
			if err := json.Unmarshal([]byte(body), &repeat); err != nil {
				t.Fatal(err)
			}
			if repeat.Language != l {
				t.Errorf("repeated answer: language %q, want %q", repeat.Language, l)
			}

			res := s.result(t, id)
			en, err := run.Result(quiz.ScoringVersion)
			if err != nil {
				t.Fatal(err)
			}
			if want := bank.LocalizeResult(en, l); !reflect.DeepEqual(res, want) {
				t.Errorf("%s in %s: result %+v, want %+v", where(answers), l, res, want)
			}
			if l != quiz.English {
				for i, sg := range res.Suggestions {
					if sg.Text == en.Suggestions[i].Text {
						t.Errorf("%s in %s: suggestion %q is still in English", where(answers), l, sg.ID)
					}
				}
			}
			// Nothing stored after the start changes the language.
			if got := s.stored(t, id).Language; got != l {
				t.Errorf("after the quiz the stored language is %q, want %q", got, l)
			}
		}
	}

	// The language is chosen only at the start: no other request can carry
	// one, so it cannot change during the session.
	s := newServer(t)
	st := s.startIn(t, quiz.Slovenian)
	q := st.Question
	for _, req := range []struct{ method, path, body string }{
		{http.MethodPost, "/sessions/" + st.SessionID + "/answers", `{"questionId":"` + q.ID + `","value":"` + q.Options[0].Value + `","language":"en"}`},
		{http.MethodPut, "/sessions/" + st.SessionID + "/answers/" + q.ID, `{"value":"` + q.Options[0].Value + `","language":"en"}`},
	} {
		if w := s.do(t, req.method, req.path, req.body); w.Code != http.StatusBadRequest || errorCode(t, w) != CodeInvalidRequest {
			t.Errorf("%s %s with a language: %d %s, want 400 invalid_request", req.method, req.path, w.Code, w.Body)
		}
	}
	if got := state(t, s.do(t, http.MethodGet, "/sessions/"+st.SessionID, "")); got.Language != quiz.Slovenian {
		t.Errorf("language after refused changes = %q, want sl", got.Language)
	}

	// Only the quiz's languages can be chosen; anything else is refused
	// before a session exists.
	for _, body := range []string{`{"language":"de"}`, `{"language":"SL"}`, `{"language":"sl-SI"}`} {
		s := newServer(t)
		w := s.do(t, http.MethodPost, "/sessions", body)
		if w.Code != http.StatusBadRequest || errorCode(t, w) != CodeUnknownLanguage {
			t.Errorf("POST /sessions %s = %d %s, want 400 unknown_language", body, w.Code, w.Body)
		}
		if s.store.Len() != 0 {
			t.Errorf("POST /sessions %s stored a session", body)
		}
	}
	for _, body := range []string{`{"language":""}`, `{"language":null}`, `{"language":1}`, `{"language":"sl","name":"Ana"}`, `["sl"]`, `sl`} {
		s := newServer(t)
		w := s.do(t, http.MethodPost, "/sessions", body)
		if w.Code != http.StatusBadRequest || errorCode(t, w) != CodeInvalidRequest {
			t.Errorf("POST /sessions %s = %d %s, want 400 invalid_request", body, w.Code, w.Body)
		}
		if s.store.Len() != 0 {
			t.Errorf("POST /sessions %s stored a session", body)
		}
	}
	// No body, or an empty object, is the default language (US-01).
	for _, body := range []string{"", "{}"} {
		w := newServer(t).do(t, http.MethodPost, "/sessions", body)
		if w.Code != http.StatusCreated {
			t.Fatalf("POST /sessions %q = %d: %s", body, w.Code, w.Body)
		}
		if st := state(t, w); st.Language != quiz.DefaultLanguage {
			t.Errorf("POST /sessions %q: language %q, want %q", body, st.Language, quiz.DefaultLanguage)
		}
	}
}

// AC2: the same answers give the same scores and suggestion IDs in both
// languages. Every path is answered the same way in every language: the
// total, label, area scores, suggestion IDs and the answers behind each
// suggestion are equal; only texts differ.
func TestUS20_AC2_SameAnswersSameResultInEveryLanguage(t *testing.T) {
	bank := quiz.DefaultBank()
	for _, answers := range completePaths(t, bank) {
		var first quiz.Result
		for i, l := range quiz.Languages {
			s := newServer(t)
			id := s.startIn(t, l).SessionID
			for _, a := range answers {
				if code, body := s.answer(t, id, a.QuestionID, a.Value); code != http.StatusOK {
					t.Fatalf("%s: %d %s", where(answers), code, body)
				}
			}
			res := s.result(t, id)
			if i == 0 {
				first = res
				continue
			}
			if !reflect.DeepEqual(res.Score, first.Score) || res.ScoringVersion != first.ScoringVersion {
				t.Errorf("%s: score in %s %+v, in %s %+v", where(answers), l, res.Score, quiz.Languages[0], first.Score)
			}
			if got, want := suggestionKeys(res), suggestionKeys(first); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: suggestions in %s %v, in %s %v", where(answers), l, got, quiz.Languages[0], want)
			}
		}
	}
}

// suggestionKeys is what a language must not change in a result's
// suggestions: their IDs, order and the answers behind them.
func suggestionKeys(res quiz.Result) []string {
	var out []string
	for _, s := range res.Suggestions {
		k := s.ID + ":"
		for _, r := range s.Because {
			k += " " + r.QuestionID + "=" + r.Answer
		}
		out = append(out, k)
	}
	return out
}

// AC4: the API never reads the browser's language header or any other
// client header for the language (US-09). A start that only says
// "Slovenian" in its headers, cookies or query is English; one whose body
// says English is English whatever the headers say. And no code that
// serves the API reads a request header, a cookie or the query string at
// all (cmd/api reads only CloudFront's own origin header, US-21).
func TestUS20_AC4_LanguageNeverFromClientHeaders(t *testing.T) {
	hints := map[string]string{
		"Accept-Language":  "sl-SI,sl;q=0.9",
		"Content-Language": "sl",
		"Cookie":           "language=sl; lang=sl",
		"X-Language":       "sl",
	}
	for _, tt := range []struct {
		path, body string
		want       quiz.Language
	}{
		{"/sessions", "", quiz.English},
		{"/sessions?language=sl&lang=sl", "", quiz.English},
		{"/sessions", `{"language":"en"}`, quiz.English},
		{"/sessions?language=en", `{"language":"sl"}`, quiz.Slovenian},
	} {
		s := newServer(t)
		req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body))
		for k, v := range hints {
			req.Header.Set(k, v)
		}
		if tt.want == quiz.Slovenian {
			req.Header.Set("Accept-Language", "en-GB,en;q=0.9")
		}
		w := httptest.NewRecorder()
		s.h.ServeHTTP(w, req)
		if w.Code != http.StatusCreated {
			t.Fatalf("POST %s %q = %d: %s", tt.path, tt.body, w.Code, w.Body)
		}
		st := state(t, w)
		if st.Language != tt.want {
			t.Errorf("POST %s %q with language headers: language %q, want %q", tt.path, tt.body, st.Language, tt.want)
		}
		if got := s.stored(t, st.SessionID).Language; got != tt.want {
			t.Errorf("POST %s %q: stored language %q, want %q", tt.path, tt.body, got, tt.want)
		}
	}

	reads := regexp.MustCompile(`(?i)\.Header\.(Get|Values)\(|\.Header\[|\.Cookies?\(|URL\.Query\(|FormValue\(|ParseForm\(|Accept-Language|Content-Language`)
	for _, dir := range []string{".", "../session", "../quiz"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no Go files in %s: %v", dir, err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if m := reads.Find(src); m != nil {
				t.Errorf("%s reads %q: the language comes only from the start's body", filepath.ToSlash(f), m)
			}
		}
	}
}
