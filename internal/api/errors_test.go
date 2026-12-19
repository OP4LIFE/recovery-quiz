package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"recoveryquiz/internal/quiz"
)

// domainErrors is every exported error of package quiz, by name.
// TestEveryDomainErrorIsMapped fails when quiz gains one that is not listed
// here, so a new domain error cannot silently become a 500.
var domainErrors = map[string]error{
	"ErrInvalidOption":             quiz.ErrInvalidOption,
	"ErrNotCurrentQuestion":        quiz.ErrNotCurrentQuestion,
	"ErrAnswerConflict":            quiz.ErrAnswerConflict,
	"ErrNotAnswered":               quiz.ErrNotAnswered,
	"ErrFinished":                  quiz.ErrFinished,
	"ErrNotFinished":               quiz.ErrNotFinished,
	"ErrUnsupportedScoringVersion": quiz.ErrUnsupportedScoringVersion,
	"ErrUnknownLanguage":           quiz.ErrUnknownLanguage,
}

func TestErrorFor(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"invalid option", quiz.ErrInvalidOption, http.StatusBadRequest, CodeInvalidOption},
		{"unknown language", quiz.ErrUnknownLanguage, http.StatusBadRequest, CodeUnknownLanguage},
		{"not current", quiz.ErrNotCurrentQuestion, http.StatusConflict, CodeNotCurrentQuestion},
		{"answer conflict", quiz.ErrAnswerConflict, http.StatusConflict, CodeAnswerConflict},
		{"not answered", quiz.ErrNotAnswered, http.StatusConflict, CodeNotAnswered},
		{"finished", quiz.ErrFinished, http.StatusConflict, CodeQuizFinished},
		{"not finished", quiz.ErrNotFinished, http.StatusConflict, CodeQuizNotFinished},
		{"unsupported scoring version", quiz.ErrUnsupportedScoringVersion, http.StatusGone, CodeResultUnavailable},
		{"wrapped", fmt.Errorf("stored answer 3: %w", quiz.ErrInvalidOption), http.StatusBadRequest, CodeInvalidOption},
		{"doubly wrapped", fmt.Errorf("a: %w", fmt.Errorf("b: %w", quiz.ErrFinished)), http.StatusConflict, CodeQuizFinished},
		{"invalid request", invalidRequest(errors.New("bad")), http.StatusBadRequest, CodeInvalidRequest},
		{"wrapped *Error", fmt.Errorf("ctx: %w", invalidRequest(nil)), http.StatusBadRequest, CodeInvalidRequest},
		{"unknown", errors.New("dynamodb: throttled"), http.StatusInternalServerError, CodeInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ErrorFor(tt.err)
			if got == nil {
				t.Fatal("ErrorFor returned nil")
			}
			if got.Status != tt.wantStatus || got.Code != tt.wantCode {
				t.Errorf("ErrorFor(%v) = %d %s, want %d %s", tt.err, got.Status, got.Code, tt.wantStatus, tt.wantCode)
			}
			if got.Message == "" {
				t.Error("empty message")
			}
			// The domain error stays reachable for logging and for callers.
			var inner *Error
			if !errors.As(tt.err, &inner) && !errors.Is(got, tt.err) {
				t.Errorf("errors.Is(result, %v) = false", tt.err)
			}
		})
	}

	if got := ErrorFor(nil); got != nil {
		t.Errorf("ErrorFor(nil) = %v, want nil", got)
	}
}

func TestInternalErrorHidesDetails(t *testing.T) {
	secret := "arn:aws:dynamodb:eu-central-1:123456789012:table/sessions"
	got := ErrorFor(errors.New(secret))
	raw, err := json.Marshal(ErrorBody{Error: got})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), secret) || strings.Contains(string(raw), "arn:") {
		t.Errorf("client body leaks the cause: %s", raw)
	}
	// The cause is kept for server logs.
	if !strings.Contains(got.Error(), secret) {
		t.Errorf("Error() = %q, want the cause for logs", got.Error())
	}
}

func TestErrorBodyShape(t *testing.T) {
	raw, err := json.Marshal(ErrorBody{Error: ErrorFor(fmt.Errorf("x %q: %w", "bad<script>", quiz.ErrInvalidOption))})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("body %s: %v", raw, err)
	}
	if len(got) != 1 || len(got["error"]) != 2 {
		t.Fatalf("body = %s, want exactly {\"error\":{\"code\",\"message\"}}", raw)
	}
	if got["error"]["code"] != CodeInvalidOption {
		t.Errorf("code = %q, want %q", got["error"]["code"], CodeInvalidOption)
	}
	if strings.Contains(string(raw), "script") {
		t.Errorf("body echoes the client's input: %s", raw)
	}
}

// Every rejection a client can cause is a 4xx with a short, distinct,
// human-readable message.
func TestRejectionsAreClear4xx(t *testing.T) {
	all := append([]rejection{}, rejections...)
	ir := invalidRequest(nil)
	all = append(all, rejection{nil, ir.Status, ir.Code, ir.Message})

	codes := make(map[string]bool)
	for _, r := range all {
		if r.status < 400 || r.status > 499 {
			t.Errorf("%s: status %d, want 4xx", r.code, r.status)
		}
		if codes[r.code] {
			t.Errorf("code %q used twice", r.code)
		}
		codes[r.code] = true
		if n := len(r.message); n == 0 || n > 100 {
			t.Errorf("%s: message is %d chars, want 1-100: %q", r.code, n, r.message)
		}
		if !strings.HasSuffix(r.message, ".") || strings.ToUpper(r.message[:1]) != r.message[:1] {
			t.Errorf("%s: message %q should be a sentence", r.code, r.message)
		}
	}
}

// A new exported error in package quiz must get a 4xx mapping (or a
// deliberate decision that it is internal), never fall through to a 500 by
// accident.
func TestEveryDomainErrorIsMapped(t *testing.T) {
	var found []string
	fset := token.NewFileSet()
	files, err := filepath.Glob(filepath.Join("..", "quiz", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				for _, name := range spec.(*ast.ValueSpec).Names {
					if strings.HasPrefix(name.Name, "Err") {
						found = append(found, name.Name)
					}
				}
			}
		}
	}
	sort.Strings(found)
	var listed []string
	for name := range domainErrors {
		listed = append(listed, name)
	}
	sort.Strings(listed)
	if strings.Join(found, ",") != strings.Join(listed, ",") {
		t.Fatalf("package quiz declares errors %v, domainErrors lists %v: map the new error in rejections and list it here", found, listed)
	}
	for name, e := range domainErrors {
		if got := ErrorFor(e); got.Status < 400 || got.Status > 499 {
			t.Errorf("%s maps to %d, want 4xx", name, got.Status)
		}
	}
}
