package session_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The domain, the session logic, the HTTP layer and the frontend server stay standard library
// only, so they test without AWS and AWS stays replaceable. Only
// internal/session/dynamo and cmd/ may import the AWS SDK.
func TestCoreHasNoThirdPartyImports(t *testing.T) {
	dirs := []string{"../quiz", "../api", ".", "storetest", "../frontend"}
	for _, dir := range dirs {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 0 {
			t.Fatalf("no Go files in %s", dir)
		}
		for _, path := range files {
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				first := strings.SplitN(p, "/", 2)[0]
				if strings.Contains(first, ".") || strings.HasPrefix(p, "recoveryquiz/internal/session/dynamo") || strings.HasPrefix(p, "recoveryquiz/cmd") {
					t.Errorf("%s imports %q: keep AWS and third-party code in internal/session/dynamo and cmd/", path, p)
				}
			}
		}
	}
}
