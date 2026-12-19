package api

import (
	"context"
	"net/http"
	"reflect"
	"sync"
	"testing"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// Acceptance tests for US-12: "Handle a double-submitted answer"
// (docs/user-stories.md). One test per acceptance criterion, over HTTP
// against Handler with the real question bank and the memory store.
//
// The conditional write itself is part of the session.Store contract
// (storetest: ConcurrentUpdates, ConcurrentSameAnswer,
// ConcurrentDifferentAnswers), which the memory store, the DynamoDB fake and
// DynamoDB Local all run. The last criterion, the button disabled while a
// request is in flight, is frontend work (M5); these tests pin the server
// side it relies on: even if a second request does get through, nothing
// breaks.

// stored returns session id as stored.
func (s *server) stored(t *testing.T, id string) session.Session {
	t.Helper()
	sess, err := s.store.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

// AC: Sending the same answer to the same question twice returns the same
// response and doesn't advance the quiz twice.
//
// At every point of every path: answering the current question twice gives
// byte-identical responses and stores the answer once. A late retry of any
// earlier answer (its response was lost, and the client sends it again)
// returns exactly the response that answer got the first time, and stores
// nothing.
func TestUS12_SameAnswerTwiceSameResponse(t *testing.T) {
	bank := quiz.DefaultBank()
	s := newServer(t)
	repeats := 0
	walk(t, bank, func(t *testing.T, answers []quiz.Answer, done bool) {
		id := s.seed(t, answers)

		// Late retries of every earlier answer.
		for i, a := range answers {
			before := s.stored(t, id)
			w := s.do(t, http.MethodPost, "/sessions/"+id+"/answers", answerBody(a.QuestionID, a.Value))
			if w.Code != http.StatusOK {
				t.Fatalf("%s: retry of %s: %d %s", where(answers), a.QuestionID, w.Code, w.Body)
			}
			want := session.State{SessionID: id, Language: quiz.English, Step: resume(t, bank, answers[:i+1]).Step()}
			if got := state(t, w); !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: retry of %s got %+v, want the original %+v", where(answers), a.QuestionID, got, want)
			}
			if after := s.stored(t, id); !reflect.DeepEqual(after, before) {
				t.Fatalf("%s: retry of %s changed the session: %+v → %+v", where(answers), a.QuestionID, before, after)
			}
			repeats++
		}
		if done {
			return
		}

		// A double-click on the current question.
		cur, _ := resume(t, bank, answers).Current()
		body := answerBody(cur.ID, cur.Options[0].Value)
		first := s.do(t, http.MethodPost, "/sessions/"+id+"/answers", body)
		second := s.do(t, http.MethodPost, "/sessions/"+id+"/answers", body)
		if first.Code != http.StatusOK || second.Code != http.StatusOK {
			t.Fatalf("%s: %d then %d: %s %s", where(answers), first.Code, second.Code, first.Body, second.Body)
		}
		if first.Body.String() != second.Body.String() {
			t.Fatalf("%s: responses differ:\n%s\n%s", where(answers), first.Body, second.Body)
		}
		sess := s.stored(t, id)
		want := append(answers[:len(answers):len(answers)], quiz.Answer{QuestionID: cur.ID, Value: cur.Options[0].Value})
		if !reflect.DeepEqual(sess.Answers, want) || sess.Version != 2 {
			t.Fatalf("%s: stored %+v, want the answer once at version 2", where(answers), sess)
		}
		if got := state(t, s.do(t, http.MethodGet, "/sessions/"+id, "")); got.Progress.Answered != len(answers)+1 {
			t.Fatalf("%s: quiz advanced to %+v", where(answers), got.Progress)
		}
	})
	if repeats == 0 {
		t.Fatal("no repeats checked")
	}
}

// AC: Sending a different answer to an already-answered question returns
// 409 Conflict.
//
// At every point of every path, finished sessions included, every other
// option of every answered question is 409 answer_conflict and changes
// nothing; the session still takes its next answer afterwards. A value that
// is no option at all stays 400 invalid_option.
func TestUS12_DifferentAnswerConflicts(t *testing.T) {
	bank := quiz.DefaultBank()
	s := newServer(t)
	conflicts := 0
	walk(t, bank, func(t *testing.T, answers []quiz.Answer, done bool) {
		id := s.seed(t, answers)
		before := s.stored(t, id)
		for _, a := range answers {
			q, _ := bank.Question(a.QuestionID)
			for _, o := range q.Options {
				if o.Value == a.Value {
					continue
				}
				w := s.do(t, http.MethodPost, "/sessions/"+id+"/answers", answerBody(a.QuestionID, o.Value))
				if w.Code != http.StatusConflict || errorCode(t, w) != CodeAnswerConflict {
					t.Fatalf("%s: %s=%s → %d %s, want 409 %s", where(answers), a.QuestionID, o.Value, w.Code, w.Body, CodeAnswerConflict)
				}
				conflicts++
			}
			w := s.do(t, http.MethodPost, "/sessions/"+id+"/answers", answerBody(a.QuestionID, "no_such_option"))
			if w.Code != http.StatusBadRequest || errorCode(t, w) != CodeInvalidOption {
				t.Fatalf("%s: invalid value for %s → %d %s", where(answers), a.QuestionID, w.Code, w.Body)
			}
		}
		if after := s.stored(t, id); !reflect.DeepEqual(after, before) {
			t.Fatalf("%s: a conflict changed the session: %+v → %+v", where(answers), before, after)
		}
		if !done {
			cur, _ := resume(t, bank, answers).Current()
			if code, body := s.answer(t, id, cur.ID, cur.Options[0].Value); code != http.StatusOK {
				t.Fatalf("%s: next answer after conflicts: %d %s", where(answers), code, body)
			}
		}
	})
	if conflicts == 0 {
		t.Fatal("no conflicts checked")
	}
	// The frontend matches on the code; it must never change.
	if CodeAnswerConflict != "answer_conflict" {
		t.Errorf("CodeAnswerConflict = %q", CodeAnswerConflict)
	}
	if e := ErrorFor(quiz.ErrAnswerConflict); e.Status != http.StatusConflict || len(e.Message) > 100 {
		t.Errorf("conflict maps to %d %q", e.Status, e.Message)
	}
}

// AC: It is implemented with a DynamoDB conditional write (or a version
// number), so it is safe under concurrent requests.
//
// Many identical requests at once (a double-click racing a retry) all get
// the same 200 and store the answer once. Different answers at once: exactly
// one wins, every other request is 409 answer_conflict, and the stored
// answer is the winner's. Repeated, so different interleavings are tried.
// The store contract checks the same against DynamoDB itself (see the file
// comment).
func TestUS12_SafeUnderConcurrentRequests(t *testing.T) {
	bank := quiz.DefaultBank()
	first, _ := quiz.NewRun(bank).Current()

	t.Run("same answer", func(t *testing.T) {
		const n = 16
		for range 20 {
			s := newServer(t)
			id := state(t, s.do(t, http.MethodPost, "/sessions", "")).SessionID
			codes, bodies := concurrently(t, s, id, n, func(int) string { return first.Options[0].Value })
			for i := range n {
				if codes[i] != http.StatusOK || bodies[i] != bodies[0] {
					t.Fatalf("request %d: %d %s, want 200 %s", i, codes[i], bodies[i], bodies[0])
				}
			}
			if sess := s.stored(t, id); len(sess.Answers) != 1 || sess.Version != 2 {
				t.Fatalf("stored %+v, want one answer at version 2", sess)
			}
		}
	})

	t.Run("different answers", func(t *testing.T) {
		n := len(first.Options)
		for range 20 {
			s := newServer(t)
			id := state(t, s.do(t, http.MethodPost, "/sessions", "")).SessionID
			codes, bodies := concurrently(t, s, id, n, func(i int) string { return first.Options[i].Value })
			winner := -1
			for i := range n {
				switch codes[i] {
				case http.StatusOK:
					if winner >= 0 {
						t.Fatalf("requests %d and %d both succeeded", winner, i)
					}
					winner = i
				case http.StatusConflict:
				default:
					t.Fatalf("request %d: %d %s", i, codes[i], bodies[i])
				}
			}
			if winner < 0 {
				t.Fatal("no request succeeded")
			}
			sess := s.stored(t, id)
			want := []quiz.Answer{{QuestionID: first.ID, Value: first.Options[winner].Value}}
			if !reflect.DeepEqual(sess.Answers, want) || sess.Version != 2 {
				t.Fatalf("stored %+v, want %v at version 2", sess, want)
			}
		}
	})
}

// concurrently posts n answers to the first question of session id at once;
// value(i) is request i's value.
func concurrently(t *testing.T, s *server, id string, n int, value func(i int) string) ([]int, []string) {
	t.Helper()
	q, _ := quiz.NewRun(quiz.DefaultBank()).Current()
	codes := make([]int, n)
	bodies := make([]string, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			w := s.do(t, http.MethodPost, "/sessions/"+id+"/answers", answerBody(q.ID, value(i)))
			codes[i], bodies[i] = w.Code, w.Body.String()
		}()
	}
	close(start)
	wg.Wait()
	return codes, bodies
}
