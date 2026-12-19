package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"sync"
	"testing"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// Acceptance tests for US-18: "Go back and change an answer"
// (docs/user-stories.md), over HTTP against Handler with the real question
// bank and the memory store. The domain rules (which answers are dropped,
// the result of every change) are tested exhaustively in internal/quiz; the
// conditional write under concurrent changes is also in the store contract
// (storetest: ConcurrentChanges), which DynamoDB Local runs. The Back button
// is checked in internal/frontend.

func answerPath(id, questionID string) string {
	return "/sessions/" + id + "/answers/" + url.PathEscape(questionID)
}

func changeBody(value string) string {
	raw, _ := json.Marshal(ChangeRequest{Value: value})
	return string(raw)
}

// firstOptions is a finished path: the first option everywhere, except
// training_sessions = training.
func firstOptions(t *testing.T, bank *quiz.Bank, training string) []quiz.Answer {
	t.Helper()
	r := quiz.NewRun(bank)
	for !r.Done() {
		q, _ := r.Current()
		v := q.Options[0].Value
		if q.ID == "training_sessions" {
			v = training
		}
		if err := r.Submit(q.ID, v); err != nil {
			t.Fatal(err)
		}
	}
	return r.Answers()
}

// otherOption is an option of question id that is not value.
func otherOption(t *testing.T, bank *quiz.Bank, id, value string) string {
	t.Helper()
	q, _ := bank.Question(id)
	for _, o := range q.Options {
		if o.Value != value {
			return o.Value
		}
	}
	t.Fatalf("%s has a single option", id)
	return ""
}

// AC: Changing an answer re-evaluates the branching and drops answers to
// questions that no longer apply.
//
// At every point of every path, every answer given is changed over HTTP to
// another option: the response is the step after that question, and the
// stored answers are what quiz.Run.Change makes of them.
func TestUS18_ChangeReevaluatesBranching(t *testing.T) {
	bank := quiz.DefaultBank()
	s := newServer(t)
	dropped := 0
	walk(t, bank, func(t *testing.T, answers []quiz.Answer, done bool) {
		for _, a := range answers {
			value := otherOption(t, bank, a.QuestionID, a.Value)
			id := s.seed(t, answers)
			w := s.do(t, http.MethodPut, answerPath(id, a.QuestionID), changeBody(value))
			if w.Code != http.StatusOK {
				t.Fatalf("%s: change %s: %d %s", where(answers), a.QuestionID, w.Code, w.Body)
			}
			want := resume(t, bank, answers)
			if err := want.Change(a.QuestionID, value); err != nil {
				t.Fatal(err)
			}
			wantStep, _ := want.After(a.QuestionID)
			if got := state(t, w); !reflect.DeepEqual(got, session.State{SessionID: id, Language: quiz.English, Step: wantStep}) {
				t.Fatalf("%s: change %s got %+v, want %+v", where(answers), a.QuestionID, got, wantStep)
			}
			stored := s.stored(t, id)
			if !reflect.DeepEqual(stored.Answers, want.Answers()) || stored.Version != 2 {
				t.Fatalf("%s: stored %+v, want %v at version 2", where(answers), stored, want.Answers())
			}
			// The state of the session follows the new branching.
			if got := state(t, s.do(t, http.MethodGet, "/sessions/"+id, "")); !reflect.DeepEqual(got.Step, want.Step()) {
				t.Fatalf("%s: state after the change %+v, want %+v", where(answers), got.Step, want.Step())
			}
			dropped += len(answers) - len(stored.Answers)
		}
	})
	if dropped == 0 {
		t.Error("no change dropped an answer; changing training_sessions should drop its follow-ups")
	}

	t.Run("no longer training drops the training follow-ups", func(t *testing.T) {
		answers := firstOptions(t, bank, "6_plus")
		id := s.seed(t, answers)
		if w := s.do(t, http.MethodPut, answerPath(id, "training_sessions"), changeBody("0")); w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		for _, a := range s.stored(t, id).Answers {
			switch a.QuestionID {
			case "rest_days", "training_intensity", "recovery_routine", "muscle_soreness":
				t.Errorf("%s kept after changing to no training", a.QuestionID)
			}
		}
		if got := len(s.stored(t, id).Answers); got != len(answers)-4 {
			t.Errorf("%d answers kept, want %d", got, len(answers)-4)
		}
	})
}

// AC: Changing an answer is its own request; a different answer through
// POST /answers is still 409 answer_conflict (US-12).
func TestUS18_ChangeIsItsOwnRequest(t *testing.T) {
	bank := quiz.DefaultBank()
	s := newServer(t)
	answers := firstOptions(t, bank, "3")
	id := s.seed(t, answers)
	for _, a := range answers {
		other := otherOption(t, bank, a.QuestionID, a.Value)
		w := s.do(t, http.MethodPost, "/sessions/"+id+"/answers", answerBody(a.QuestionID, other))
		if w.Code != http.StatusConflict || errorCode(t, w) != CodeAnswerConflict {
			t.Fatalf("POST a different %s: %d %s, want 409 %s", a.QuestionID, w.Code, w.Body, CodeAnswerConflict)
		}
	}
	if got := s.stored(t, id); !reflect.DeepEqual(got.Answers, answers) || got.Version != 1 {
		t.Fatalf("POST /answers changed the session: %+v", got)
	}

	// PUT refuses what is not a change of a given answer, and changes
	// nothing when it does.
	started := state(t, s.do(t, http.MethodPost, "/sessions", ""))
	first := started.Question
	mid := s.seed(t, answers[:3])
	cur, _ := resume(t, bank, answers[:3]).Current()
	tests := []struct {
		name, id, question, body string
		status                   int
		code                     string
	}{
		{"current question", mid, cur.ID, changeBody(cur.Options[0].Value), http.StatusConflict, CodeNotAnswered},
		{"later question", mid, "unwind_time", changeBody("1"), http.StatusConflict, CodeNotAnswered},
		{"unknown question", mid, "nope", changeBody("a"), http.StatusConflict, CodeNotAnswered},
		{"nothing answered", started.SessionID, first.ID, changeBody(first.Options[0].Value), http.StatusConflict, CodeNotAnswered},
		{"invalid option", mid, answers[0].QuestionID, changeBody("nope"), http.StatusBadRequest, CodeInvalidOption},
		{"malformed body", mid, answers[0].QuestionID, `{"value":3}`, http.StatusBadRequest, CodeInvalidRequest},
		{"answer body", mid, answers[0].QuestionID, answerBody(answers[0].QuestionID, answers[0].Value), http.StatusBadRequest, CodeInvalidRequest},
		{"unknown session", "00000000-0000-4000-8000-000000000000", answers[0].QuestionID, changeBody(answers[0].Value), http.StatusNotFound, CodeSessionNotFound},
		{"malformed session", "nope", answers[0].QuestionID, changeBody(answers[0].Value), http.StatusNotFound, CodeSessionNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before, _ := s.store.Get(context.Background(), tt.id)
			w := s.do(t, http.MethodPut, answerPath(tt.id, tt.question), tt.body)
			if w.Code != tt.status || errorCode(t, w) != tt.code {
				t.Fatalf("%d %s, want %d %s", w.Code, w.Body, tt.status, tt.code)
			}
			if after, _ := s.store.Get(context.Background(), tt.id); !reflect.DeepEqual(after, before) {
				t.Errorf("refused change modified the session: %+v → %+v", before, after)
			}
		})
	}

	t.Run("going back shows an answered question with its answer", func(t *testing.T) {
		for i, a := range answers {
			w := s.do(t, http.MethodGet, answerPath(id, a.QuestionID), "")
			if w.Code != http.StatusOK {
				t.Fatalf("GET %s: %d %s", a.QuestionID, w.Code, w.Body)
			}
			got := state(t, w)
			if got.Question == nil || got.Question.ID != a.QuestionID || got.Question.Answer != a.Value || got.Done {
				t.Fatalf("GET %s = %+v, want it with answer %q", a.QuestionID, got, a.Value)
			}
			if got.Progress.Answered != i {
				t.Errorf("GET %s progress %+v, want %d answered", a.QuestionID, got.Progress, i)
			}
		}
		w := s.do(t, http.MethodGet, answerPath(mid, cur.ID), "")
		if w.Code != http.StatusConflict || errorCode(t, w) != CodeNotAnswered {
			t.Errorf("GET the current question: %d %s, want 409 %s", w.Code, w.Body, CodeNotAnswered)
		}
	})
}

// AC: The result is recomputed from the new answers; a change on a finished
// quiz makes it unfinished until the path is complete again.
func TestUS18_ResultRecomputed(t *testing.T) {
	bank := quiz.DefaultBank()
	s := newServer(t)
	answers := firstOptions(t, bank, "0")
	id := s.seed(t, answers)
	result := func() quiz.Result {
		t.Helper()
		w := s.do(t, http.MethodGet, "/sessions/"+id+"/result", "")
		if w.Code != http.StatusOK {
			t.Fatalf("GET result: %d %s", w.Code, w.Body)
		}
		var res quiz.Result
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		return res
	}
	before := result()

	// No longer "no training": its follow-ups are asked now, and the
	// finished quiz is unfinished until they are answered.
	st := state(t, s.do(t, http.MethodPut, answerPath(id, "training_sessions"), changeBody("3")))
	if st.Done || st.Question == nil || st.Question.ID != "training_intensity" || st.Question.Answer != "" {
		t.Fatalf("after the change: %+v, want training_intensity to answer", st)
	}
	if w := s.do(t, http.MethodGet, "/sessions/"+id+"/result", ""); w.Code != http.StatusConflict || errorCode(t, w) != CodeQuizNotFinished {
		t.Fatalf("result of the reopened quiz: %d %s, want 409 %s", w.Code, w.Body, CodeQuizNotFinished)
	}
	for !st.Done {
		q := st.Question
		w := s.do(t, http.MethodPost, "/sessions/"+id+"/answers", answerBody(q.ID, q.Options[len(q.Options)-1].Value))
		if w.Code != http.StatusOK {
			t.Fatalf("answering %s: %d %s", q.ID, w.Code, w.Body)
		}
		st = state(t, w)
	}

	got := result()
	fresh := resume(t, bank, nil)
	values := map[string]string{}
	for _, a := range s.stored(t, id).Answers {
		values[a.QuestionID] = a.Value
	}
	for !fresh.Done() {
		q, _ := fresh.Current()
		if err := fresh.Submit(q.ID, values[q.ID]); err != nil {
			t.Fatal(err)
		}
	}
	want, err := fresh.Result(quiz.ScoringVersion)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("result after the change %+v, want the fresh run's %+v", got, want)
	}
	if reflect.DeepEqual(got, before) {
		t.Error("the result did not change with the answers")
	}
	if got.ScoringVersion != quiz.ScoringVersion {
		t.Errorf("scoring version %q, want %q: a change is not a new scoring version", got.ScoringVersion, quiz.ScoringVersion)
	}
}

// AC: Concurrent changes are safe (conditional write on version), and the
// same change sent twice gives the same response.
func TestUS18_SafeAndIdempotent(t *testing.T) {
	bank := quiz.DefaultBank()
	s := newServer(t)

	t.Run("the same change twice", func(t *testing.T) {
		answers := firstOptions(t, bank, "4_5")
		for _, a := range answers {
			id := s.seed(t, answers)
			body := changeBody(otherOption(t, bank, a.QuestionID, a.Value))
			first := s.do(t, http.MethodPut, answerPath(id, a.QuestionID), body)
			stored := s.stored(t, id)
			second := s.do(t, http.MethodPut, answerPath(id, a.QuestionID), body)
			if first.Code != http.StatusOK || first.Body.String() != second.Body.String() {
				t.Fatalf("%s: %d %s then %d %s", a.QuestionID, first.Code, first.Body, second.Code, second.Body)
			}
			if after := s.stored(t, id); !reflect.DeepEqual(after, stored) {
				t.Fatalf("%s: the repeat changed the session: %+v → %+v", a.QuestionID, stored, after)
			}
			// Keeping an answer as it is stores nothing at all.
			kept := stored.Answers[0]
			same := s.do(t, http.MethodPut, answerPath(id, kept.QuestionID), changeBody(kept.Value))
			if same.Code != http.StatusOK || s.stored(t, id).Version != stored.Version {
				t.Fatalf("keeping an answer: %d, version %d → %d", same.Code, stored.Version, s.stored(t, id).Version)
			}
		}
	})

	t.Run("concurrent changes", func(t *testing.T) {
		answers := firstOptions(t, bank, "6_plus")
		id := s.seed(t, answers)
		q, _ := bank.Question("training_sessions")
		// One request per option: a winner stops writing, so each request
		// loses at most n-1 races, within the service's write attempts.
		n := len(q.Options)
		var wg sync.WaitGroup
		codes := make([]int, n)
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				w := s.do(t, http.MethodPut, answerPath(id, q.ID), changeBody(q.Options[i%len(q.Options)].Value))
				codes[i] = w.Code
			}()
		}
		wg.Wait()
		for i, c := range codes {
			if c != http.StatusOK {
				t.Errorf("change %d: %d", i, c)
			}
		}
		// Every change was applied to what the one before it stored: the
		// stored answers are a valid record, and the last write is one of
		// the changes applied to the session as it was then.
		stored := s.stored(t, id)
		run, err := quiz.ResumeRun(bank, stored.Answers)
		if err != nil {
			t.Fatalf("stored answers are not a valid run: %v (%v)", err, stored.Answers)
		}
		if stored.Version < 2 || stored.Version > int64(n)+1 {
			t.Errorf("version %d after %d changes", stored.Version, n)
		}
		if _, err := run.Review(q.ID); err != nil {
			t.Errorf("training_sessions lost: %v", err)
		}
	})
}
