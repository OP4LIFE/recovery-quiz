package repocheck

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// A secretRule finds one kind of credential or account detail in text.
// Findings name the rule, the file and the line, never the matched text, so a
// failing test does not copy a secret into logs.
type secretRule struct {
	name string
	re   *regexp.Regexp
	// allow, if set, accepts a match that is a known placeholder.
	allow *regexp.Regexp
}

// exampleAccount matches the account IDs AWS uses in its documentation, which
// tests may use as obviously fake values.
var exampleAccount = regexp.MustCompile(`\b(?:123456789012|111122223333|444455556666|000000000000)\b`)

var secretRules = []secretRule{
	{name: "AWS access key ID", re: regexp.MustCompile(`\b(?:AKIA|ASIA|ABIA|ACCA|A3T[A-Z0-9])[A-Z0-9]{16}\b`)},
	{name: "AWS secret access key", re: regexp.MustCompile(`(?i)aws_?secret_?(?:access_?)?key["']?\s*[:=]\s*["']?[A-Za-z0-9/+=]{40}`)},
	{name: "AWS session token", re: regexp.MustCompile(`(?i)aws_?session_?token["']?\s*[:=]\s*["']?[A-Za-z0-9/+=]{20,}`)},
	{name: "AWS account ID in an ARN", re: regexp.MustCompile(`arn:aws[a-z-]*:[a-z0-9-]*:[a-z0-9-]*:\d{12}:`), allow: exampleAccount},
	{name: "AWS account ID", re: regexp.MustCompile(`(?i)account[_-]?id["']?\s*[:=]\s*["']?\d{12}\b`), allow: exampleAccount},
	{name: "private key", re: regexp.MustCompile(`-----BEGIN (?:[A-Z]+ )*PRIVATE KEY`)},
	{name: "GitHub token", re: regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{40,})`)},
	{name: "API key (sk-)", re: regexp.MustCompile(`\bsk-(?:ant-|proj-)?[A-Za-z0-9_-]{32,}`)},
	{name: "Slack token", re: regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`)},
	// US-21: the value CloudFront sends the API. scripts/deploy.sh generates
	// it at deploy time; it must never be written into a file.
	{name: "CloudFront origin secret", re: regexp.MustCompile(`(?i)(?:origin_?secret|x-origin-verify)["']?\s*[:=]\s*["']?[0-9a-f]{64}\b`)},
	{name: "hard-coded credential", re: regexp.MustCompile(`(?i)(?:password|passwd|secret|api[_-]?key|access[_-]?token|auth[_-]?token)["']?\s*[:=]\s*["'][A-Za-z0-9/+=_.-]{16,}["']`)},
}

type finding struct {
	rule  string
	where string
	line  int
}

func (f finding) String() string {
	if f.line == 0 {
		return f.where + ": " + f.rule
	}
	return f.where + ":" + strconv.Itoa(f.line) + ": " + f.rule
}

// scan reports every line of data that a secret rule matches.
func scan(where string, data []byte) []finding {
	var out []finding
	for i, line := range bytes.Split(data, []byte("\n")) {
		for _, r := range secretRules {
			for _, m := range r.re.FindAll(line, -1) {
				if r.allow == nil || !r.allow.Match(m) {
					out = append(out, finding{r.name, where, i + 1})
					break
				}
			}
		}
	}
	return out
}

// forbiddenNames are base-name patterns for files that hold secrets, local
// configuration or the assignment brief. None may be committed, ever; each
// must also be ignored by .gitignore (TestUS17_AC1_GitignoreKeepsSecretsOut).
var forbiddenNames = []string{
	".env", ".env.*", ".envrc",
	"samconfig.toml", "samconfig.yaml", "samconfig.yml",
	"credentials", "credentials.*",
	"*.pem", "*.key", "*.p12", "*.pfx", "*.jks",
	"id_rsa*", "id_dsa*", "id_ecdsa*", "id_ed25519*",
	"*.tfstate", "*.tfvars",
	"*.pdf",
	"CLAUDE.local.md", "settings.local.json",
}

// forbiddenDirs may not appear anywhere in a committed path.
var forbiddenDirs = []string{".aws", ".aws-sam", ".claude", "node_modules"}

// allowedNames are exceptions to forbiddenNames: templates without values.
var allowedNames = []string{".env.example"}

// forbiddenPath reports why a repository path (slash-separated) must not be
// committed, or "" when it may be.
func forbiddenPath(p string) string {
	parts := strings.Split(p, "/")
	for _, dir := range parts[:len(parts)-1] {
		for _, d := range forbiddenDirs {
			if dir == d {
				return "inside " + d + "/"
			}
		}
	}
	base := path.Base(p)
	for _, a := range allowedNames {
		if base == a {
			return ""
		}
	}
	for _, pattern := range forbiddenNames {
		if ok, _ := path.Match(pattern, base); ok {
			return "matches " + pattern
		}
	}
	return ""
}

// maxFileSize keeps build outputs, recordings and other large binaries out of
// the repository; link a demo video instead of committing it.
const maxFileSize = 1 << 20

// repo returns the root of the git work tree holding this package, skipping
// the test when git or the work tree is missing (e.g. a source download).
func repo(t *testing.T) string {
	t.Helper()
	skip := func(why string) {
		t.Helper()
		if os.Getenv("REQUIRE_GIT") != "" {
			t.Fatal(why)
		}
		t.Skip(why + "; the repository checks need git and a git work tree")
	}
	if _, err := exec.LookPath("git"); err != nil {
		skip("git not found")
	}
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		skip("not in a git work tree")
	}
	return strings.TrimSpace(string(out))
}

// git runs git in dir and returns its standard output.
func git(t *testing.T, dir string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return out
}

// nulList splits the output of a git -z command.
func nulList(out []byte) []string {
	var list []string
	for _, s := range strings.Split(string(out), "\x00") {
		if s != "" {
			list = append(list, s)
		}
	}
	return list
}

// historyBlob is one file version reachable from any ref.
type historyBlob struct {
	id, path string
}

// historyBlobs lists every file version in every commit reachable from any ref
// (branches, tags, stashes), with a path it was committed under.
func historyBlobs(t *testing.T, dir string) []historyBlob {
	t.Helper()
	var blobs []historyBlob
	out := git(t, dir, "rev-list", "--objects", "--all", "--filter=object:type=blob")
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		id, p, ok := strings.Cut(line, " ")
		if ok {
			blobs = append(blobs, historyBlob{id, p})
		}
	}
	return blobs
}

// readBlobs streams the contents of the given blobs through one
// git cat-file --batch process, calling fn for each.
func readBlobs(t *testing.T, dir string, blobs []historyBlob, fn func(historyBlob, []byte)) {
	t.Helper()
	cmd := exec.Command("git", "cat-file", "--batch")
	cmd.Dir = dir
	var ids strings.Builder
	for _, b := range blobs {
		ids.WriteString(b.id + "\n")
	}
	cmd.Stdin = strings.NewReader(ids.String())
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(stdout)
	for _, b := range blobs {
		header, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("git cat-file: %v", err)
		}
		fields := strings.Fields(header)
		if len(fields) != 3 {
			t.Fatalf("git cat-file: unexpected header %q", header)
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil {
			t.Fatalf("git cat-file: unexpected header %q", header)
		}
		data := make([]byte, size+1) // contents and a trailing newline
		if _, err := io.ReadFull(r, data); err != nil {
			t.Fatalf("git cat-file: %v", err)
		}
		fn(b, data[:size])
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("git cat-file: %v", err)
	}
}
