package api

import (
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"recoveryquiz/internal/quiz"
)

func TestDecodeAnswer(t *testing.T) {
	tests := []struct {
		name string
		body string
		want AnswerRequest // zero means the body must be refused
	}{
		{"valid", `{"questionId":"sleep_hours","value":"7_8"}`, AnswerRequest{"sleep_hours", "7_8"}},
		{"keys in other order", `{"value":"3","questionId":"energy"}`, AnswerRequest{"energy", "3"}},
		{"surrounding whitespace", " \n{\"questionId\":\"a\",\"value\":\"b\"}\n ", AnswerRequest{"a", "b"}},
		{"escaped string", `{"questionId":"a\u0062","value":"c"}`, AnswerRequest{"ab", "c"}},

		{"empty body", ``, AnswerRequest{}},
		{"whitespace only", "  \n", AnswerRequest{}},
		{"not JSON", `questionId=a&value=b`, AnswerRequest{}},
		{"truncated", `{"questionId":"a","value":"b"`, AnswerRequest{}},
		{"trailing comma", `{"questionId":"a","value":"b",}`, AnswerRequest{}},
		{"single quotes", `{'questionId':'a','value':'b'}`, AnswerRequest{}},
		{"null", `null`, AnswerRequest{}},
		{"array", `[{"questionId":"a","value":"b"}]`, AnswerRequest{}},
		{"string", `"a"`, AnswerRequest{}},
		{"number", `42`, AnswerRequest{}},
		{"empty object", `{}`, AnswerRequest{}},
		{"two objects", `{"questionId":"a","value":"b"}{"questionId":"a","value":"b"}`, AnswerRequest{}},
		{"trailing garbage", `{"questionId":"a","value":"b"} x`, AnswerRequest{}},
		{"trailing brace", `{"questionId":"a","value":"b"}}`, AnswerRequest{}},
		{"missing value", `{"questionId":"a"}`, AnswerRequest{}},
		{"missing questionId", `{"value":"b"}`, AnswerRequest{}},
		{"unknown key", `{"questionId":"a","value":"b","points":5}`, AnswerRequest{}},
		{"unknown key instead of value", `{"questionId":"a","answer":"b"}`, AnswerRequest{}},
		{"wrong case key", `{"QuestionID":"a","value":"b"}`, AnswerRequest{}},
		{"snake case key", `{"question_id":"a","value":"b"}`, AnswerRequest{}},
		{"null value", `{"questionId":"a","value":null}`, AnswerRequest{}},
		{"null questionId", `{"questionId":null,"value":"b"}`, AnswerRequest{}},
		{"number value", `{"questionId":"energy","value":3}`, AnswerRequest{}},
		{"bool value", `{"questionId":"a","value":true}`, AnswerRequest{}},
		{"array value", `{"questionId":"a","value":["b","c"]}`, AnswerRequest{}},
		{"object value", `{"questionId":"a","value":{"v":"b"}}`, AnswerRequest{}},
		{"empty value", `{"questionId":"a","value":""}`, AnswerRequest{}},
		{"empty questionId", `{"questionId":"","value":"b"}`, AnswerRequest{}},
		{"too large", `{"questionId":"a","value":"` + strings.Repeat("x", MaxAnswerBytes) + `"}`, AnswerRequest{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecodeAnswer([]byte(tt.body))
			if tt.want == (AnswerRequest{}) {
				var e *Error
				if !errors.As(err, &e) || e.Status != http.StatusBadRequest || e.Code != CodeInvalidRequest {
					t.Fatalf("DecodeAnswer(%q) = %+v, %v; want a 400 %s", tt.body, got, err, CodeInvalidRequest)
				}
				if got != (AnswerRequest{}) {
					t.Errorf("refused body still returned %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("DecodeAnswer(%q) error = %v", tt.body, err)
			}
			if got != tt.want {
				t.Errorf("DecodeAnswer(%q) = %+v, want %+v", tt.body, got, tt.want)
			}
		})
	}
}

func TestDecodeAnswerSizeLimit(t *testing.T) {
	// A body of exactly the limit is read; one byte more is refused unread.
	pad := MaxAnswerBytes - len(`{"questionId":"a","value":""}`)
	atLimit := `{"questionId":"a","value":"` + strings.Repeat("x", pad) + `"}`
	if len(atLimit) != MaxAnswerBytes {
		t.Fatalf("test body is %d bytes, want %d", len(atLimit), MaxAnswerBytes)
	}
	if _, err := DecodeAnswer([]byte(atLimit)); err != nil {
		t.Errorf("body at the limit refused: %v", err)
	}
	if _, err := DecodeAnswer([]byte(atLimit + " ")); err == nil {
		t.Error("body over the limit accepted")
	}
}

// testBank is two questions, small enough to reason about by hand.
func testBank(t *testing.T) *quiz.Bank {
	t.Helper()
	opts := []quiz.Option{{Value: "a", Label: "A", Points: 1}, {Value: "b", Label: "B", Points: 0}}
	b, err := quiz.NewBank([]quiz.Question{
		{ID: "q1", Area: quiz.AreaSleep, Kind: quiz.KindSingleChoice, Text: "Q1?", Options: opts},
		{ID: "q2", Area: quiz.AreaStress, Kind: quiz.KindSingleChoice, Text: "Q2?", Options: opts},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSubmitAnswer(t *testing.T) {
	tests := []struct {
		name       string
		before     []quiz.Answer
		body       string
		wantStatus int // 0 means accepted
		wantCode   string
	}{
		{name: "first answer", body: `{"questionId":"q1","value":"a"}`},
		{name: "last answer", before: []quiz.Answer{{QuestionID: "q1", Value: "b"}}, body: `{"questionId":"q2","value":"b"}`},
		{name: "malformed", body: `{"questionId":"q1"`, wantStatus: 400, wantCode: CodeInvalidRequest},
		{name: "unknown option", body: `{"questionId":"q1","value":"c"}`, wantStatus: 400, wantCode: CodeInvalidOption},
		{name: "label as value", body: `{"questionId":"q1","value":"A"}`, wantStatus: 400, wantCode: CodeInvalidOption},
		{name: "skip ahead", body: `{"questionId":"q2","value":"a"}`, wantStatus: 409, wantCode: CodeNotCurrentQuestion},
		{name: "unknown question", body: `{"questionId":"q9","value":"a"}`, wantStatus: 409, wantCode: CodeNotCurrentQuestion},
		{
			name: "answered question", before: []quiz.Answer{{QuestionID: "q1", Value: "a"}},
			body: `{"questionId":"q1","value":"b"}`, wantStatus: 409, wantCode: CodeNotCurrentQuestion,
		},
		{
			name: "finished", before: []quiz.Answer{{QuestionID: "q1", Value: "a"}, {QuestionID: "q2", Value: "a"}},
			body: `{"questionId":"q2","value":"a"}`, wantStatus: 409, wantCode: CodeQuizFinished,
		},
		{
			// A malformed body is refused as malformed even when the run is
			// finished: decoding comes first.
			name: "malformed on finished", before: []quiz.Answer{{QuestionID: "q1", Value: "a"}, {QuestionID: "q2", Value: "a"}},
			body: `nope`, wantStatus: 400, wantCode: CodeInvalidRequest,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := quiz.ResumeRun(testBank(t), tt.before)
			if err != nil {
				t.Fatal(err)
			}
			stepBefore, answersBefore := r.Step(), r.Answers()

			step, apiErr := SubmitAnswer(r, []byte(tt.body))

			if tt.wantStatus == 0 {
				if apiErr != nil {
					t.Fatalf("refused: %v", apiErr)
				}
				if !reflect.DeepEqual(step, r.Step()) {
					t.Errorf("returned step %+v, run is at %+v", step, r.Step())
				}
				if got := len(r.Answers()); got != len(answersBefore)+1 {
					t.Errorf("answers = %d, want %d", got, len(answersBefore)+1)
				}
				return
			}
			if apiErr == nil {
				t.Fatalf("accepted, want %d %s", tt.wantStatus, tt.wantCode)
			}
			if apiErr.Status != tt.wantStatus || apiErr.Code != tt.wantCode {
				t.Errorf("got %d %s, want %d %s", apiErr.Status, apiErr.Code, tt.wantStatus, tt.wantCode)
			}
			if !reflect.DeepEqual(step, quiz.Step{}) {
				t.Errorf("refusal returned a step: %+v", step)
			}
			if !reflect.DeepEqual(r.Step(), stepBefore) || !reflect.DeepEqual(r.Answers(), answersBefore) {
				t.Errorf("run changed after a refusal: %+v %v → %+v %v", stepBefore, answersBefore, r.Step(), r.Answers())
			}
		})
	}
}

func TestDecodeChange(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string // "" means the body must be refused
	}{
		{"valid", `{"value":"7_8"}`, "7_8"},
		{"surrounding whitespace", " {\"value\":\"b\"}\n", "b"},
		{"escaped string", `{"value":"a\u0062"}`, "ab"},

		{"empty body", ``, ""},
		{"not JSON", `value=b`, ""},
		{"null", `null`, ""},
		{"array", `[{"value":"b"}]`, ""},
		{"empty object", `{}`, ""},
		{"two objects", `{"value":"b"}{"value":"b"}`, ""},
		{"trailing garbage", `{"value":"b"} x`, ""},
		{"with questionId", `{"questionId":"a","value":"b"}`, ""},
		{"unknown key", `{"value":"b","points":5}`, ""},
		{"wrong case key", `{"Value":"b"}`, ""},
		{"null value", `{"value":null}`, ""},
		{"number value", `{"value":3}`, ""},
		{"array value", `{"value":["b"]}`, ""},
		{"empty value", `{"value":""}`, ""},
		{"too large", `{"value":"` + strings.Repeat("x", MaxAnswerBytes) + `"}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecodeChange([]byte(tt.body))
			if tt.want == "" {
				var e *Error
				if !errors.As(err, &e) || e.Status != http.StatusBadRequest || e.Code != CodeInvalidRequest {
					t.Fatalf("DecodeChange(%q) = %+v, %v; want a 400 %s", tt.body, got, err, CodeInvalidRequest)
				}
				return
			}
			if err != nil || got.Value != tt.want {
				t.Fatalf("DecodeChange(%q) = %+v, %v; want %q", tt.body, got, err, tt.want)
			}
		})
	}
}

func TestDecodeStart(t *testing.T) {
	tests := []struct {
		body string
		want quiz.Language
		code string // "" means accepted
	}{
		{"", quiz.English, ""},
		{"{}", quiz.English, ""},
		{" {} ", quiz.English, ""},
		{`{"language":"en"}`, quiz.English, ""},
		{`{"language":"sl"}`, quiz.Slovenian, ""},
		{`{"language":"de"}`, "", CodeUnknownLanguage},
		{`{"language":"Sl"}`, "", CodeUnknownLanguage},
		{`{"language":""}`, "", CodeInvalidRequest},
		{`{"language":null}`, "", CodeInvalidRequest},
		{`{"language":["sl"]}`, "", CodeInvalidRequest},
		{`{"Language":"sl"}`, "", CodeInvalidRequest},
		{`{"language":"sl","email":"a@example.com"}`, "", CodeInvalidRequest},
		{`{"language":"sl"}{}`, "", CodeInvalidRequest},
		{`null`, "", CodeInvalidRequest},
		{`"sl"`, "", CodeInvalidRequest},
		{`{"language":"sl"` + strings.Repeat(" ", MaxAnswerBytes) + `}`, "", CodeInvalidRequest},
	}
	for _, tt := range tests {
		got, err := DecodeStart([]byte(tt.body))
		if tt.code == "" {
			if err != nil || got.Language != tt.want {
				t.Errorf("DecodeStart(%.40q) = %+v, %v; want %q", tt.body, got, err, tt.want)
			}
			continue
		}
		if e := ErrorFor(err); e == nil || e.Code != tt.code || e.Status != http.StatusBadRequest {
			t.Errorf("DecodeStart(%.40q) = %+v, %v; want 400 %s", tt.body, got, err, tt.code)
		}
	}
}
