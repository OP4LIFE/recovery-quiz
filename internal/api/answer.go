package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"recoveryquiz/internal/quiz"
)

// MaxAnswerBytes is the largest answer body accepted. A real answer is well
// under 200 bytes; anything bigger is refused before it is parsed.
const MaxAnswerBytes = 1024

// AnswerRequest is the body of POST /sessions/{id}/answers.
type AnswerRequest struct {
	QuestionID string `json:"questionId"`
	Value      string `json:"value"`
}

// answerFields are the only keys an answer body may have.
var answerFields = []string{"questionId", "value"}

// DecodeAnswer reads an answer body strictly. It refuses, with a 400
// invalid_request *Error, a body that is empty, too large, not a single JSON
// object, has a key other than questionId and value (keys are case
// sensitive), lacks one of them, or has one that is not a non-empty string.
//
// It does not check that the question or the value exist: that depends on
// the session, and Run.Submit decides it.
func DecodeAnswer(body []byte) (AnswerRequest, error) {
	if len(body) > MaxAnswerBytes {
		return AnswerRequest{}, invalidRequest(fmt.Errorf("body is %d bytes, limit %d", len(body), MaxAnswerBytes))
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	var fields map[string]json.RawMessage
	if err := dec.Decode(&fields); err != nil {
		return AnswerRequest{}, invalidRequest(fmt.Errorf("decoding body: %w", err))
	}
	if fields == nil {
		return AnswerRequest{}, invalidRequest(errors.New("body is not a JSON object"))
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return AnswerRequest{}, invalidRequest(errors.New("data after the JSON object"))
	}
	if len(fields) != len(answerFields) {
		return AnswerRequest{}, invalidRequest(fmt.Errorf("body has %d keys, want exactly %v", len(fields), answerFields))
	}

	var out [2]string
	for i, key := range answerFields {
		raw, ok := fields[key]
		if !ok {
			return AnswerRequest{}, invalidRequest(fmt.Errorf("missing key %q", key))
		}
		// A JSON null unmarshals into a string without error, so look for a
		// string token explicitly.
		if len(raw) == 0 || raw[0] != '"' {
			return AnswerRequest{}, invalidRequest(fmt.Errorf("%q is not a string", key))
		}
		if err := json.Unmarshal(raw, &out[i]); err != nil {
			return AnswerRequest{}, invalidRequest(fmt.Errorf("%q: %w", key, err))
		}
		if out[i] == "" {
			return AnswerRequest{}, invalidRequest(fmt.Errorf("%q is empty", key))
		}
	}
	return AnswerRequest{QuestionID: out[0], Value: out[1]}, nil
}

// SubmitAnswer decodes body and submits it to r. On success it returns the
// step the client should see next. On failure it returns an *Error with a 4xx
// status and leaves r unchanged: a body that cannot be decoded never reaches
// the run, and Run.Submit changes nothing when it refuses an answer.
func SubmitAnswer(r *quiz.Run, body []byte) (quiz.Step, *Error) {
	req, err := DecodeAnswer(body)
	if err != nil {
		return quiz.Step{}, ErrorFor(err)
	}
	if err := r.Submit(req.QuestionID, req.Value); err != nil {
		return quiz.Step{}, ErrorFor(err)
	}
	return r.Step(), nil
}
