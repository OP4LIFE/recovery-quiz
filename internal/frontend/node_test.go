package frontend

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestJavaScript runs the frontend's JavaScript tests (js/*.test.js) with
// Node's built-in test runner, against web/*.js and, for the contract tests,
// against the Go API on one origin (API_BASE). No npm packages are used.
//
// Skipped when Node.js 20.10+ is not installed; set REQUIRE_NODE=1 to fail
// instead.
func TestJavaScript(t *testing.T) {
	out := runNode(t, newSite(t), nil, "")
	// Each file's contract tests must actually have run.
	if strings.Contains(out, "API_BASE not set") {
		t.Errorf("contract tests were skipped:\n%s", out)
	}
}

// runNode runs js/*.test.js with Node's test runner against s (API_BASE),
// with env added to the environment. A non-empty pattern runs only the tests
// whose names match it (--test-name-pattern). It fails t unless at least one
// test ran and none failed or was skipped, and returns the TAP output.
func runNode(t *testing.T, s *site, env []string, pattern string) string {
	t.Helper()
	node := nodeOrSkip(t)
	files, err := filepath.Glob(filepath.Join("js", "*.test.js"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no js/*.test.js files")
	}

	// web/*.js are plain ES modules without a package.json, so Node is told
	// to read .js files as modules.
	args := []string{"--experimental-default-type=module", "--no-warnings", "--test", "--test-reporter=tap"}
	if pattern != "" {
		args = append(args, "--test-name-pattern="+pattern)
	}
	cmd := exec.Command(node, append(args, files...)...)
	cmd.Env = append(append(os.Environ(), "API_BASE="+s.URL), env...)
	raw, err := cmd.CombinedOutput()
	out := string(raw)
	if err != nil {
		t.Fatalf("node --test failed: %v\n%s", err, out)
	}
	if testing.Verbose() {
		t.Logf("%s", out)
	}
	count := func(what string) int {
		m := regexp.MustCompile(`(?m)^# ` + what + ` (\d+)$`).FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("no %q count in the node output:\n%s", what, out)
		}
		n, _ := strconv.Atoi(m[1])
		return n
	}
	if count("pass") == 0 {
		t.Fatalf("no test matched %q:\n%s", pattern, out)
	}
	if n := count("fail"); n != 0 {
		t.Fatalf("%d tests failed:\n%s", n, out)
	}
	// Node 20 reports tests that do not match the pattern as skipped; any
	// other skip, with a pattern, is a matching test that did not run.
	if pattern != "" {
		for _, line := range regexp.MustCompile(`(?m)^.*# SKIP.*$`).FindAllString(out, -1) {
			if !strings.HasSuffix(line, "# SKIP test name does not match pattern") {
				t.Fatalf("a test matching %q was skipped: %s\n%s", pattern, strings.TrimSpace(line), out)
			}
		}
	}
	return out
}

func nodeOrSkip(t *testing.T) string {
	t.Helper()
	skip := func(why string) {
		if os.Getenv("REQUIRE_NODE") != "" {
			t.Fatal(why)
		}
		t.Skip(why + "; the frontend's JavaScript tests need Node.js 20.10 or newer")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		skip("node not found")
	}
	out, err := exec.Command(node, "--version").Output()
	if err != nil {
		skip("node --version: " + err.Error())
	}
	m := regexp.MustCompile(`^v(\d+)\.(\d+)`).FindStringSubmatch(strings.TrimSpace(string(out)))
	if m == nil {
		skip("unrecognised node version " + string(out))
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	if major < 20 || (major == 20 && minor < 10) {
		skip("node " + strings.TrimSpace(string(out)) + " is too old")
	}
	return node
}
