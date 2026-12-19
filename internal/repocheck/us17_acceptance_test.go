package repocheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// US-17 AC1: a public Git repository with no AWS keys (.gitignore set up; a
// secret scan done before pushing). These tests are that scan: they run with
// go test ./..., so every commit is checked before it can be pushed.
// AC2 (the live demo) is in internal/frontend/us17_acceptance_test.go.

// Paths that must never be committed: each is forbidden by forbiddenPath and
// ignored by .gitignore. The binaries are what `go build ./cmd/...` and
// `sam build` leave behind.
var mustIgnore = []string{
	".env", ".env.local", ".env.production", ".envrc",
	"samconfig.toml", "samconfig.yaml",
	"credentials", "credentials.json", ".aws/credentials", ".aws/config",
	"key.pem", "server.key", "cert.p12", "id_rsa", "id_ed25519.pub",
	"terraform.tfstate",
	"brief.pdf", "docs/Naloga.pdf",
	"CLAUDE.local.md", ".claude/settings.local.json", ".claude/launch.json",
	".aws-sam/build/template.yaml",
	"node_modules/x/index.js",
}

// Build outputs: ignored, though not secrets.
var mustIgnoreBuild = []string{"api", "api.exe", "dev", "dev.exe", "bootstrap", "bin/api", "coverage.out"}

// Files the repository needs: never ignored, never forbidden.
var mustKeep = []string{
	".env.example", ".gitignore", ".gitattributes", "CLAUDE.md", "go.mod", "go.sum",
	"README.md", "template.yaml", "scripts/deploy.sh", "scripts/secret-scan.sh", "docs/README.md",
	"web/index.html", "web/api.js", "cmd/api/main.go", "cmd/dev/main.go",
	"internal/quiz/testdata/rules_v1.golden",
}

func TestUS17_AC1_GitignoreKeepsSecretsOut(t *testing.T) {
	root := repo(t)
	ignored := func(p string) bool {
		cmd := exec.Command("git", "check-ignore", "--no-index", "-q", p)
		cmd.Dir = root
		err := cmd.Run()
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
			return false
		}
		if err != nil {
			t.Fatalf("git check-ignore %s: %v", p, err)
		}
		return true
	}
	for _, p := range mustIgnore {
		if !ignored(p) {
			t.Errorf("%s is not ignored: add it to .gitignore", p)
		}
		if forbiddenPath(p) == "" {
			t.Errorf("%s is not forbidden: add it to forbiddenNames or forbiddenDirs", p)
		}
	}
	for _, p := range mustIgnoreBuild {
		if !ignored(p) {
			t.Errorf("build output %s is not ignored: add it to .gitignore", p)
		}
	}
	for _, p := range mustKeep {
		if ignored(p) {
			t.Errorf("%s is ignored, but the repository needs it", p)
		}
		if why := forbiddenPath(p); why != "" {
			t.Errorf("%s is forbidden (%s), but the repository needs it", p, why)
		}
	}
}

// A file added with git add -f bypasses .gitignore; it must not stay tracked.
func TestUS17_AC1_NoIgnoredFileIsTracked(t *testing.T) {
	root := repo(t)
	for _, p := range nulList(git(t, root, "ls-files", "-z", "--cached", "--ignored", "--exclude-standard")) {
		t.Errorf("%s is tracked although .gitignore excludes it: git rm --cached it", p)
	}
}

// The files that are, or would be, committed: tracked ones and new ones that
// are not ignored.
func TestUS17_AC1_NoSecretsInFilesToCommit(t *testing.T) {
	root := repo(t)
	files := nulList(git(t, root, "ls-files", "-z", "--cached", "--others", "--exclude-standard"))
	if len(files) == 0 {
		t.Fatal("no files listed: the scan would pass vacuously")
	}
	scanned := 0
	for _, p := range files {
		if why := forbiddenPath(p); why != "" {
			t.Errorf("%s must not be committed (%s)", p, why)
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if os.IsNotExist(err) {
			continue // deleted in the work tree; the history test covers it
		}
		if err != nil {
			t.Fatal(err)
		}
		if len(data) > maxFileSize {
			t.Errorf("%s is %d bytes: keep build outputs and recordings out of the repository", p, len(data))
		}
		for _, f := range scan(p, data) {
			t.Errorf("possible secret: %s", f)
		}
		scanned++
	}
	// This package's own files must have been among them.
	if scanned < 3 || !contains(files, "internal/repocheck/us17_acceptance_test.go") {
		t.Errorf("scanned %d files, not including this test: the file list is wrong", scanned)
	}
}

// Deleting a secret in a later commit does not remove it from a pushed
// repository, so every version of every file, every path ever committed and
// every commit message is checked.
func TestUS17_AC1_NoSecretsInHistory(t *testing.T) {
	root := repo(t)
	if err := exec.Command("git", "-C", root, "rev-parse", "--verify", "-q", "HEAD").Run(); err != nil {
		t.Skip("no commits yet")
	}

	paths := nulList(git(t, root, "log", "--all", "--format=", "--name-only", "-z"))
	seen := map[string]bool{}
	for _, p := range paths {
		p = strings.TrimLeft(p, "\n")
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		if why := forbiddenPath(p); why != "" {
			t.Errorf("history: %s was committed (%s): rewrite the history before pushing", p, why)
		}
	}

	blobs := historyBlobs(t, root)
	if len(blobs) == 0 {
		t.Fatal("no file versions in the history: the scan would pass vacuously")
	}
	readBlobs(t, root, blobs, func(b historyBlob, data []byte) {
		if len(data) > maxFileSize {
			t.Errorf("history: %s (%s) is %d bytes", b.path, b.id[:8], len(data))
		}
		for _, f := range scan("history: "+b.path+" ("+b.id[:8]+")", data) {
			t.Errorf("possible secret: %s", f)
		}
	})

	messages := git(t, root, "log", "--all", "--format=%H%n%B")
	for _, f := range scan("commit messages", messages) {
		t.Errorf("possible secret: %s", f)
	}
}

// The scan must keep finding what it is for. Samples are assembled at run
// time, so this file never holds one and does not fail its own scan.
func TestUS17_AC1_ScanFindsSecrets(t *testing.T) {
	r := strings.Repeat
	account := "4821" + "9037" + "5516"
	found := []struct{ rule, line string }{
		{"AWS access key ID", "key = " + "AKIA" + r("Q", 16)},
		{"AWS access key ID", `"` + "ASIA" + r("7", 16) + `"`},
		{"AWS secret access key", "aws_secret_access_key = " + r("aB3/", 10)},
		{"AWS secret access key", `AWS_SECRET_ACCESS_KEY: "` + r("x+Y9", 10) + `"`},
		{"AWS session token", "aws_session_token=" + r("Zz09", 10)},
		{"AWS account ID in an ARN", "Resource: arn:aws:dynamodb:eu-north-1:" + account + ":table/x"},
		{"AWS account ID in an ARN", "arn:aws:iam::" + account + ":role/x"},
		{"AWS account ID", "AccountId: " + account},
		{"private key", "-----BEGIN " + "RSA PRIVATE KEY-----"},
		{"private key", "-----BEGIN " + "OPENSSH PRIVATE KEY-----"},
		{"GitHub token", "ghp" + "_" + r("a1", 18)},
		{"API key (sk-)", "sk" + "-ant-" + r("k9_", 12)},
		{"Slack token", "xox" + "b-" + r("12-ab", 4)},
		{"CloudFront origin secret", "OriginSecret=" + r("0a1b2c3d", 8)},
		{"CloudFront origin secret", `"X-Origin-Verify": "` + r("9f", 32) + `"`},
		{"CloudFront origin secret", "ORIGIN_SECRET: " + r("e5", 32)},
		{"hard-coded credential", `password = "` + r("hunter2", 3) + `"`},
		{"hard-coded credential", `"apiKey": "` + r("Q1w2", 5) + `"`},
	}
	for _, c := range found {
		matched := false
		for _, f := range scan("sample", []byte("x\n"+c.line+"\n")) {
			if f.rule == c.rule && f.line == 2 {
				matched = true
			}
		}
		if !matched {
			t.Errorf("rule %q missed a sample (%d chars)", c.rule, len(c.line))
		}
	}

	// Everyday text in this repository is not a secret.
	clean := []string{
		"id := \"3f2b8c1e-4a5d-4e6f-9a7b-1c2d3e4f5a6b\"",
		"commit b0bceca1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7",
		"arn:aws:dynamodb:${AWS::Region}:${AWS::AccountId}:table/${Table}",
		"!Sub arn:aws:execute-api:${AWS::Region}:${AWS::AccountId}:${Api}/*",
		"AKIA is the prefix of an access key ID",
		"password, email or any personal data",
		"const SESSION_KEY = \"recovery-quiz.session\";",
		"aws_secret_access_key = <from your AWS CLI profile>",
		"https://d1234abcd5678.cloudfront.net",
		"expiresAt: 1766102400",
		// AWS's documentation placeholder, used by the error-hiding tests.
		"secret := \"arn:aws:dynamodb:eu-central-1:123456789012:table/sessions\"",
		"AccountId: 111122223333",
		"--parameter-overrides \"OriginSecret=$secret\"",
		"ORIGIN_SECRET: !If",
		"HeaderName: X-Origin-Verify",
	}
	for _, line := range clean {
		for _, f := range scan("sample", []byte(line)) {
			t.Errorf("false positive: %s on %q", f.rule, line)
		}
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
