package main

// US-14: the whole stack is defined as code and deploys with one command.
// These tests pin the template and the deploy scripts; the live check is
// scripts/smoke.sh against a deployed stack's SiteUrl.

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// An AWS SAM template defines the Lambda, the HTTP API, the DynamoDB table
// (with TTL) and the frontend hosting.
func TestUS14_TemplateDefinesTheStack(t *testing.T) {
	c := loadTemplate(t)
	if c["Transform"] != "AWS::Serverless-2016-10-31" {
		t.Fatalf("Transform = %v, want the SAM transform", c["Transform"])
	}

	// The Lambda and the HTTP API, wired together (details in template_test.go).
	fn := apiFunction(t, c)
	apis := c.resourcesOfType(t, "AWS::Serverless::HttpApi")
	if len(apis) != 1 {
		t.Fatalf("HTTP APIs %v, want one", apis)
	}
	events, _ := fn["Events"].(map[string]any)
	wired := false
	for _, e := range events {
		wired = wired || reflect.DeepEqual(dig(e, "Properties", "ApiId"), ref(apis[0]))
	}
	if !wired {
		t.Errorf("the function has no event on HTTP API %s", apis[0])
	}

	// The table, with TTL on.
	_, table := sessionsTable(t, c)
	if dig(table, "TimeToLiveSpecification", "Enabled") != "true" {
		t.Errorf("table TTL = %v, want enabled", table["TimeToLiveSpecification"])
	}

	// Frontend hosting: a private bucket behind a distribution that reads it
	// through origin access control, and a bucket policy that lets only that
	// distribution in.
	buckets := c.resourcesOfType(t, "AWS::S3::Bucket")
	dists := c.resourcesOfType(t, "AWS::CloudFront::Distribution")
	oacs := c.resourcesOfType(t, "AWS::CloudFront::OriginAccessControl")
	if len(buckets) != 1 || len(dists) != 1 || len(oacs) != 1 {
		t.Fatalf("bucket %v, distribution %v, OAC %v; want one of each", buckets, dists, oacs)
	}
	cfg := dig(c.resource(t, dists[0], "AWS::CloudFront::Distribution"), "DistributionConfig")
	if dig(cfg, "DefaultRootObject") != "index.html" {
		t.Errorf("DefaultRootObject = %v, want index.html", dig(cfg, "DefaultRootObject"))
	}
	if dig(cfg, "DefaultCacheBehavior", "ViewerProtocolPolicy") != "redirect-to-https" {
		t.Error("the site is not HTTPS-only")
	}
	webOrigin := ""
	for _, o := range dig(cfg, "Origins").([]any) {
		if reflect.DeepEqual(dig(o, "DomainName"), map[string]any{"Fn::GetAtt": buckets[0] + ".RegionalDomainName"}) {
			webOrigin, _ = dig(o, "Id").(string)
			if !reflect.DeepEqual(dig(o, "OriginAccessControlId"), map[string]any{"Fn::GetAtt": oacs[0] + ".Id"}) {
				t.Errorf("bucket origin reads without OAC: %v", o)
			}
		}
	}
	if webOrigin == "" || dig(cfg, "DefaultCacheBehavior", "TargetOriginId") != webOrigin {
		t.Errorf("the default behavior does not serve the bucket (origin %q)", webOrigin)
	}
	policies := c.resourcesOfType(t, "AWS::S3::BucketPolicy")
	if len(policies) != 1 {
		t.Fatalf("bucket policies %v, want one", policies)
	}
	pol := c.resource(t, policies[0], "AWS::S3::BucketPolicy")
	var readers []any
	for _, st := range dig(pol, "PolicyDocument", "Statement").([]any) {
		if dig(st, "Effect") == "Allow" {
			readers = append(readers, st)
		}
	}
	if len(readers) != 1 ||
		dig(readers[0], "Principal", "Service") != "cloudfront.amazonaws.com" ||
		dig(readers[0], "Action") != "s3:GetObject" ||
		!strings.Contains(dig(readers[0], "Condition", "StringEquals", "AWS:SourceArn", "Fn::Sub").(string), "${"+dists[0]+"}") {
		t.Errorf("bucket policy grants %v; want only s3:GetObject to distribution %s", readers, dists[0])
	}

	// The site has a page to serve.
	if _, err := os.Stat("../../web/index.html"); err != nil {
		t.Errorf("web/index.html: %v", err)
	}
}

// `sam build && sam deploy` deploys a working environment.
//
// Pinned here: the function builds for its runtime the way sam build does it,
// and scripts/deploy.sh is sam build + sam deploy with nothing account-specific,
// followed by the frontend upload. Not covered by go test: the deploy itself
// (run scripts/deploy.sh, then scripts/smoke.sh <SiteUrl>).
func TestUS14_DeploysWithSam(t *testing.T) {
	c := loadTemplate(t)
	fn := apiFunction(t, c)

	// sam build uses the Go builder on cmd/api and produces "bootstrap".
	var meta any
	for _, name := range c.resourcesOfType(t, "AWS::Serverless::Function") {
		meta = c.path(t, "Resources", name, "Metadata", "BuildMethod")
	}
	if meta != "go1.x" {
		t.Errorf("Metadata.BuildMethod = %v, want go1.x", meta)
	}
	if fn["CodeUri"] != "cmd/api/" || fn["Handler"] != "bootstrap" {
		t.Errorf("CodeUri %v, Handler %v; want cmd/api/ and bootstrap", fn["CodeUri"], fn["Handler"])
	}

	script := readFile(t, "../../scripts/deploy.sh")
	for _, want := range []string{
		"set -euo pipefail",
		"sam build",
		"sam deploy",
		"--resolve-s3",                  // SAM creates its own artifact bucket: no bucket name in the repo
		"--capabilities CAPABILITY_IAM", // the function's role
		"--no-confirm-changeset",        // one command, no prompts
		"aws s3 sync web/",              // the frontend
		"create-invalidation",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("scripts/deploy.sh lacks %q", want)
		}
	}
	// Every output the scripts read exists.
	outputs, _ := c["Outputs"].(map[string]any)
	for _, m := range regexp.MustCompile(`\$\(output (\w+)\)`).FindAllStringSubmatch(script, -1) {
		if _, ok := outputs[m[1]]; !ok {
			t.Errorf("scripts/deploy.sh reads output %s, which the template does not define", m[1])
		}
	}
	if _, ok := outputs["SiteUrl"]; !ok {
		t.Error("no SiteUrl output for scripts/smoke.sh")
	}
	for _, f := range []string{"deploy.sh", "smoke.sh"} {
		if s := readFile(t, "../../scripts/"+f); !strings.HasPrefix(s, "#!/usr/bin/env bash\n") || strings.Contains(s, "\r") {
			t.Errorf("scripts/%s: want a bash shebang and LF line endings", f)
		}
	}

	// The function compiles for the Lambda target. This is what sam build runs;
	// skipped with -short because it is a full cross-compile.
	if testing.Short() {
		t.Skip("cross-compile skipped in -short mode")
	}
	out := filepath.Join(t.TempDir(), "bootstrap")
	cmd := exec.Command("go", "build", "-o", out, ".")
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("GOOS=linux GOARCH=arm64 go build ./cmd/api: %v\n%s", err, b)
	}
}

// No hard-coded account IDs or keys.
func TestUS14_NoHardCodedAccountIDsOrKeys(t *testing.T) {
	files := []string{"../../template.yaml", "../../scripts/deploy.sh", "../../scripts/smoke.sh"}
	web, err := filepath.Glob("../../web/*")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, web...)

	forbidden := []struct {
		what string
		re   *regexp.Regexp
	}{
		{"an account ID", regexp.MustCompile(`(^|[^0-9A-Za-z-])[0-9]{12}([^0-9A-Za-z-]|$)`)},
		{"an ARN with an account", regexp.MustCompile(`arn:aws[a-z-]*:[a-z0-9-]*:[a-z0-9-]*:[0-9]{12}:`)},
		{"an access key ID", regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`)},
		{"a secret key setting", regexp.MustCompile(`(?i)aws_secret_access_key|aws_session_token|secretaccesskey`)},
		{"a Region", regexp.MustCompile(`\b(us|eu|ap|sa|ca|me|af|il|mx)-(north|south|east|west|central|northeast|southeast|southwest|northwest)-[0-9]\b`)},
		{"a hard-coded partition", regexp.MustCompile(`arn:aws:`)},
	}
	for _, f := range files {
		s := readFile(t, f)
		for _, fb := range forbidden {
			if loc := fb.re.FindStringIndex(s); loc != nil {
				line := strings.Count(s[:loc[0]], "\n") + 1
				t.Errorf("%s:%d has %s: %q", f, line, fb.what, s[loc[0]:loc[1]])
			}
		}
	}

	// Account-specific values in the template come only from pseudo
	// parameters; template parameters have defaults, so a deploy needs no
	// input, except OriginSecret (US-21), which must never have a guessable
	// one and which scripts/deploy.sh generates (us21_acceptance_test.go).
	c := loadTemplate(t)
	params, _ := c["Parameters"].(map[string]any)
	for name, p := range params {
		if dig(p, "Default") == nil && name != "OriginSecret" {
			t.Errorf("parameter %s has no default", name)
		}
	}

	// Local SAM config and build output never get committed.
	ignore := strings.Fields(readFile(t, "../../.gitignore"))
	for _, want := range []string{"samconfig.toml", ".aws-sam/", ".env"} {
		if !slices.Contains(ignore, want) {
			t.Errorf(".gitignore lacks %s", want)
		}
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
