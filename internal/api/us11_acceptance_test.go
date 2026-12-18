package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"recoveryquiz/internal/quiz"
)

// Acceptance tests for US-11: "Validate answers" (docs/user-stories.md). One
// test per acceptance criterion, run against the real question bank on every
// path through it.
//
// Most tests pin the contract at the run level: SubmitAnswer takes the raw
// request body, and a refusal is an *Error whose Status is the HTTP status
// and whose ErrorBody is the JSON response. TestUS11_RejectionsOverHTTP
// checks the same refusals through POST /sessions/{id}/answers (US-12),
// against the stored session. Over HTTP, an already answered question is
// US-12's business: its stored value is an idempotent repeat (200), any other
// value 409 answer_conflict. M5 must check the frontend criterion.

// walk calls visit at every point of every distinct path through bank: before
// each answer (done=false) and at the end (done=true). Only the answers to
// trigger questions change which questions follow, so only those are
// branched on (as quiz's allPaths does).
func walk(t *testing.T, bank *quiz.Bank, visit func(t *testing.T, answers []quiz.Answer, done bool)) {
	t.Helper()
	triggers := make(map[string]bool)
	for _, q := range bank.Questions() {
		if q.ShowIf != nil {
			triggers[q.ShowIf.QuestionID] = true
		}
	}
	paths := 0
	var rec func(answers []quiz.Answer)
	rec = func(answers []quiz.Answer) {
		r := resume(t, bank, answers)
		cur, ok := r.Current()
		visit(t, answers, !ok)
		if !ok {
			paths++
			return
		}
		opts := cur.Options
		if !triggers[cur.ID] {
			opts = opts[:1]
		}
		for _, o := range opts {
			rec(append(answers[:len(answers):len(answers)], quiz.Answer{QuestionID: cur.ID, Value: o.Value}))
		}
	}
	rec(nil)
	if paths < 2 {
		t.Fatalf("walked %d paths, want the branching to give at least 2", paths)
	}
}

func resume(t *testing.T, bank *quiz.Bank, answers []quiz.Answer) *quiz.Run {
	t.Helper()
	r, err := quiz.ResumeRun(bank, answers)
	if err != nil {
		t.Fatalf("replaying %v: %v", answers, err)
	}
	return r
}

func answerBody(id, value string) string {
	raw, _ := json.Marshal(AnswerRequest{QuestionID: id, Value: value})
	return string(raw)
}

// refused submits body and checks it is refused with the given status and
// code and that the run is unchanged. It returns the refusal.
func refused(t *testing.T, r *quiz.Run, where, body string, status int, code string) *Error {
	t.Helper()
	stepBefore, answersBefore := r.Step(), r.Answers()
	step, e := SubmitAnswer(r, []byte(body))
	if e == nil {
		t.Fatalf("%s: %s was accepted (now at %+v)", where, body, step)
	}
	if e.Status != status || e.Code != code {
		t.Errorf("%s: %s → %d %s, want %d %s", where, body, e.Status, e.Code, status, code)
	}
	if !reflect.DeepEqual(r.Step(), stepBefore) || !reflect.DeepEqual(r.Answers(), answersBefore) {
		t.Fatalf("%s: %s changed the run: %v → %v", where, body, answersBefore, r.Answers())
	}
	return e
}

func where(answers []quiz.Answer) string {
	if len(answers) == 0 {
		return "at the start"
	}
	ids := make([]string, len(answers))
	for i, a := range answers {
		ids[i] = a.QuestionID + "=" + a.Value
	}
	return "after " + strings.Join(ids, ", ")
}

// AC: It rejects answers to a question that isn't the current one.
func TestUS11_RejectsAnswerToOtherQuestion(t *testing.T) {
	bank := quiz.DefaultBank()
	walk(t, bank, func(t *testing.T, answers []quiz.Answer, done bool) {
		if done {
			return // a finished run is the third criterion
		}
		r := resume(t, bank, answers)
		cur, _ := r.Current()
		// Every other question, earlier (already answered), later (skipping
		// ahead) or not on this path, with a value valid for it; plus IDs that
		// do not exist or are near misses of the current one.
		for _, q := range bank.Questions() {
			if q.ID == cur.ID {
				continue
			}
			refused(t, r, where(answers), answerBody(q.ID, q.Options[0].Value), http.StatusConflict, CodeNotCurrentQuestion)
		}
		for _, id := range []string{"unknown_question", strings.ToUpper(cur.ID), cur.ID + " ", " " + cur.ID} {
			refused(t, r, where(answers), answerBody(id, cur.Options[0].Value), http.StatusConflict, CodeNotCurrentQuestion)
		}
	})
}

// AC: It rejects option values that don't exist, and malformed JSON.
func TestUS11_RejectsUnknownOptionsAndMalformedJSON(t *testing.T) {
	bank := quiz.DefaultBank()
	walk(t, bank, func(t *testing.T, answers []quiz.Answer, done bool) {
		r := resume(t, bank, answers)
		cur, ok := r.Current()
		if !ok {
			return
		}
		w := where(answers)

		t.Run("unknown option", func(t *testing.T) {
			bad := []string{"nope", "0", "-1", "99", "1.0", " " + cur.Options[0].Value, cur.Options[0].Value + " ",
				strings.ToUpper(cur.Options[0].Value) + "X", fmt.Sprintf("%s,%s", cur.Options[0].Value, cur.Options[1].Value)}
			for _, o := range cur.Options {
				bad = append(bad, o.Label) // the label is shown, the value is sent
			}
			// Values of other questions that are not options of this one.
			for _, q := range bank.Questions() {
				for _, o := range q.Options {
					if _, valid := cur.Option(o.Value); !valid {
						bad = append(bad, o.Value)
					}
				}
			}
			for _, v := range bad {
				if _, valid := cur.Option(v); valid {
					continue
				}
				refused(t, r, w, answerBody(cur.ID, v), http.StatusBadRequest, CodeInvalidOption)
			}
		})

		t.Run("malformed JSON", func(t *testing.T) {
			v := cur.Options[0].Value
			for _, body := range []string{
				``,
				`not json`,
				`null`,
				`[]`,
				fmt.Sprintf(`{"questionId":%q,"value":%q`, cur.ID, v),
				fmt.Sprintf(`{"questionId":%q,"value":%q}}`, cur.ID, v),
				fmt.Sprintf(`{"questionId":%q,"value":%q}{}`, cur.ID, v),
				fmt.Sprintf(`{"questionId":%q}`, cur.ID),
				fmt.Sprintf(`{"value":%q}`, v),
				fmt.Sprintf(`{"questionId":%q,"value":%q,"points":100}`, cur.ID, v),
				fmt.Sprintf(`{"questionId":%q,"value":null}`, cur.ID),
				fmt.Sprintf(`{"questionId":%q,"value":[%q]}`, cur.ID, v),
				fmt.Sprintf(`{"questionId":%q,"value":""}`, cur.ID),
				fmt.Sprintf(`{"questionId":%q,"value":%q}`, cur.ID, strings.Repeat("x", MaxAnswerBytes)),
			} {
				refused(t, r, w, body, http.StatusBadRequest, CodeInvalidRequest)
			}
			if cur.Kind == quiz.KindScale {
				// A scale value is a string: "3", not 3.
				refused(t, r, w, fmt.Sprintf(`{"questionId":%q,"value":%s}`, cur.ID, v), http.StatusBadRequest, CodeInvalidRequest)
			}
		})
	})
}

// AC: It rejects answers to a finished session.
func TestUS11_RejectsAnswersToFinishedSession(t *testing.T) {
	bank := quiz.DefaultBank()
	walk(t, bank, func(t *testing.T, answers []quiz.Answer, done bool) {
		if !done {
			return
		}
		r := resume(t, bank, answers)
		// Every question with every option, including the last answer sent
		// again with the same or another value.
		for _, q := range bank.Questions() {
			for _, o := range q.Options {
				refused(t, r, where(answers), answerBody(q.ID, o.Value), http.StatusConflict, CodeQuizFinished)
			}
		}
		refused(t, r, where(answers), answerBody("unknown_question", "x"), http.StatusConflict, CodeQuizFinished)
	})
}

// AC: Each rejection returns a clear 4xx error with a short message; the
// session stays unchanged.
func TestUS11_RejectionsAreClear4xxAndChangeNothing(t *testing.T) {
	bank := quiz.DefaultBank()
	seen := make(map[string]*Error) // one refusal per code
	walk(t, bank, func(t *testing.T, answers []quiz.Answer, done bool) {
		r := resume(t, bank, answers)
		w := where(answers)
		if done {
			seen[CodeQuizFinished] = refused(t, r, w, answerBody(answers[0].QuestionID, answers[0].Value), http.StatusConflict, CodeQuizFinished)
			return
		}
		cur, _ := r.Current()
		// A burst of bad requests of every kind, then the right answer: the
		// run must accept it exactly as if nothing had been sent before.
		seen[CodeInvalidRequest] = refused(t, r, w, `{"questionId":`, http.StatusBadRequest, CodeInvalidRequest)
		seen[CodeInvalidOption] = refused(t, r, w, answerBody(cur.ID, "nope"), http.StatusBadRequest, CodeInvalidOption)
		seen[CodeNotCurrentQuestion] = refused(t, r, w, answerBody("unknown_question", "1"), http.StatusConflict, CodeNotCurrentQuestion)

		want := resume(t, bank, append(answers[:len(answers):len(answers)], quiz.Answer{QuestionID: cur.ID, Value: cur.Options[0].Value}))
		step, e := SubmitAnswer(r, []byte(answerBody(cur.ID, cur.Options[0].Value)))
		if e != nil {
			t.Fatalf("%s: valid answer after refusals: %v", w, e)
		}
		if !reflect.DeepEqual(step, want.Step()) || !reflect.DeepEqual(r.Answers(), want.Answers()) {
			t.Errorf("%s: refusals left a trace: got %+v %v, want %+v %v", w, step, r.Answers(), want.Step(), want.Answers())
		}
	})

	for _, code := range []string{CodeInvalidRequest, CodeInvalidOption, CodeNotCurrentQuestion, CodeQuizFinished} {
		e := seen[code]
		if e == nil {
			t.Errorf("no refusal with code %s was seen", code)
			continue
		}
		if e.Status < 400 || e.Status > 499 {
			t.Errorf("%s: status %d, want 4xx", code, e.Status)
		}
		raw, err := json.Marshal(ErrorBody{Error: e})
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			Error struct{ Code, Message string }
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		if body.Error.Code != code || body.Error.Message == "" || len(body.Error.Message) > 100 {
			t.Errorf("%s: body %s, want the code and a short message", code, raw)
		}
		// The message is for people: no Go error text or quoted input.
		if strings.ContainsAny(body.Error.Message, `"%`) || strings.Contains(body.Error.Message, "unknown_question") {
			t.Errorf("%s: message %q is not a clear, fixed sentence", code, body.Error.Message)
		}
	}
}

// AC: The frontend shows a friendly message and lets the user retry.
//
// The frontend is M5. The server's part is pinned here: every refusal
// carries a stable code the frontend can map to friendly text, and the
// session still accepts the right answer after any refusal (checked on every
// path in TestUS11_RejectionsAreClear4xxAndChangeNothing). M5 must show the
// message and keep the question on screen for a retry.
func TestUS11_StableCodesForFrontend(t *testing.T) {
	// The frontend matches on these strings; changing one breaks it.
	pinned := map[string]string{
		"CodeInvalidRequest":     "invalid_request",
		"CodeInvalidOption":      "invalid_option",
		"CodeNotCurrentQuestion": "not_current_question",
		"CodeQuizFinished":       "quiz_finished",
		"CodeInternal":           "internal_error",
	}
	got := map[string]string{
		"CodeInvalidRequest":     CodeInvalidRequest,
		"CodeInvalidOption":      CodeInvalidOption,
		"CodeNotCurrentQuestion": CodeNotCurrentQuestion,
		"CodeQuizFinished":       CodeQuizFinished,
		"CodeInternal":           CodeInternal,
	}
	if !reflect.DeepEqual(got, pinned) {
		t.Errorf("error codes = %v, want %v", got, pinned)
	}
}

// The rejections through POST /sessions/{id}/answers, at every point of every
// path: each is the documented 4xx, and the stored session is unchanged.
func TestUS11_RejectionsOverHTTP(t *testing.T) {
	bank := quiz.DefaultBank()
	s := newServer(t)
	walk(t, bank, func(t *testing.T, answers []quiz.Answer, done bool) {
		id := s.seed(t, answers)
		before := s.stored(t, id)
		check := func(body string, status int, code string) {
			t.Helper()
			w := s.do(t, http.MethodPost, "/sessions/"+id+"/answers", body)
			if w.Code != status || errorCode(t, w) != code {
				t.Fatalf("%s: %s → %d %s, want %d %s", where(answers), body, w.Code, w.Body, status, code)
			}
		}
		answered := make(map[string]bool)
		for _, a := range answers {
			answered[a.QuestionID] = true
		}
		cur, _ := resume(t, bank, answers).Current()
		for _, q := range bank.Questions() {
			switch {
			case answered[q.ID]:
				continue // US-12
			case done:
				check(answerBody(q.ID, q.Options[0].Value), http.StatusConflict, CodeQuizFinished)
			case q.ID != cur.ID:
				check(answerBody(q.ID, q.Options[0].Value), http.StatusConflict, CodeNotCurrentQuestion)
			default:
				check(answerBody(q.ID, "no_such_option"), http.StatusBadRequest, CodeInvalidOption)
			}
		}
		unknownCode := CodeNotCurrentQuestion
		if done {
			unknownCode = CodeQuizFinished
		}
		check(answerBody("unknown_question", "1"), http.StatusConflict, unknownCode)
		check(`{"questionId":"x"}`, http.StatusBadRequest, CodeInvalidRequest)
		if after := s.stored(t, id); !reflect.DeepEqual(after, before) {
			t.Fatalf("%s: a rejection changed the session: %+v → %+v", where(answers), before, after)
		}
	})
	if s.logs.Len() != 0 {
		t.Errorf("client errors were logged: %s", s.logs.String())
	}
}
