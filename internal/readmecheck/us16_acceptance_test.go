package readmecheck

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Acceptance tests for US-16: "README" (docs/user-stories.md). One test (or
// a few) per acceptance criterion, over README.md and the files it describes,
// so that a change to the code that makes the README wrong fails here: a new
// template resource, parameter or route, a renamed script, a new package, a
// new environment variable, or a story left open.

const readmePath = "README.md"

// AC1: Instructions for running it locally and deploying it.
func TestUS16_AC1_RunLocally(t *testing.T) {
	readme := read(t, readmePath)
	run := section(t, readme, "Run it locally")

	mustContain(t, "Run it locally", run, "go run ./cmd/dev", "go test ./...", "go vet ./...", "gofmt -l .")

	addr := regexp.MustCompile(`flag\.String\("addr", "([^"]+)"`).FindStringSubmatch(read(t, "cmd/dev/main.go"))
	if addr == nil {
		t.Fatal("cmd/dev/main.go has no -addr flag: update this test and the README")
	}
	mustContain(t, "Run it locally", run, "http://"+addr[1])

	goVersion := regexp.MustCompile(`(?m)^go (\d+\.\d+)`).FindStringSubmatch(read(t, "go.mod"))
	if goVersion == nil {
		t.Fatal("go.mod has no go directive")
	}
	mustContain(t, "Run it locally", run, "Go "+goVersion[1])

	// The Node.js version the README asks for is the one the test runner
	// checks for.
	nodeTest := read(t, "internal/frontend/node_test.go")
	versions := regexp.MustCompile(`Node\.js (\d+\.\d+)`).FindAllStringSubmatch(run, -1)
	if len(versions) == 0 {
		t.Error("Run it locally does not say which Node.js the frontend tests need")
	}
	for _, v := range versions {
		if !strings.Contains(nodeTest, "Node.js "+v[1]) {
			t.Errorf("README asks for Node.js %s, internal/frontend/node_test.go does not", v[1])
		}
	}
}

func TestUS16_AC1_Deploy(t *testing.T) {
	readme := read(t, readmePath)
	deploy := section(t, readme, "Deploy to AWS")

	mustContain(t, "Deploy to AWS", deploy, "scripts/deploy.sh", "scripts/smoke.sh", "scripts/secret-scan.sh", "sam delete")

	stack := regexp.MustCompile(`STACK_NAME:-([A-Za-z0-9-]+)`).FindStringSubmatch(read(t, "scripts/deploy.sh"))
	if stack == nil {
		t.Fatal("scripts/deploy.sh has no default stack name: update this test and the README")
	}
	mustContain(t, "Deploy to AWS", deploy, "`"+stack[1]+"`", "sam delete --stack-name "+stack[1])

	// Every template parameter is in the README's table, with its default,
	// or "required" for one without (OriginSecret, which deploy.sh supplies).
	params := templateParameters(t)
	if len(params) == 0 {
		t.Fatal("no parameters found in template.yaml")
	}
	for _, p := range params {
		row := "| `" + p.name + "` | `" + p.def + "` |"
		if !p.hasDefault {
			row = "| `" + p.name + "` | required |"
		}
		if !strings.Contains(deploy, row) {
			t.Errorf("Deploy to AWS has no row %q for the template parameter %s", row, p.name)
		}
	}
	for _, m := range regexp.MustCompile("(?m)^\\| `(\\w+)` \\| `").FindAllStringSubmatch(deploy, -1) {
		if !slices.ContainsFunc(params, func(p parameter) bool { return p.name == m[1] }) {
			t.Errorf("Deploy to AWS documents a parameter %s that template.yaml does not have", m[1])
		}
	}
}

// Every script, command folder and package the README tells you to run
// exists, and every environment variable it tells you to set is read by the
// code or a script.
func TestUS16_AC1_CommandsAndVariablesExist(t *testing.T) {
	readme := read(t, readmePath)

	for _, m := range regexp.MustCompile(`scripts/[\w-]+\.sh`).FindAllString(readme, -1) {
		if !exists(t, m) {
			t.Errorf("README mentions %s, which does not exist", m)
		}
	}
	for _, m := range regexp.MustCompile(`go (?:run|test|build)[^\n`+"`"+`]*?\./((?:cmd|internal)/[\w/]+)`).FindAllStringSubmatch(readme, -1) {
		if !exists(t, m[1]) {
			t.Errorf("README runs ./%s, which does not exist", m[1])
		}
	}

	// The AWS CLI reads these, not this repository.
	external := map[string]bool{"AWS_PROFILE": true, "AWS_REGION": true}
	code := sourceText(t)
	for _, m := range regexp.MustCompile(`\b([A-Z][A-Z0-9_]{2,})=`).FindAllStringSubmatch(readme, -1) {
		name := m[1]
		if external[name] {
			continue
		}
		if !strings.Contains(code, `Getenv("`+name+`")`) && !strings.Contains(code, "$"+name) && !strings.Contains(code, "${"+name) {
			t.Errorf("README sets %s, which no Go file or script reads", name)
		}
	}
}

// AC2: An architecture sketch (a diagram).
func TestUS16_AC2_DiagramDrawsTheStack(t *testing.T) {
	arch := section(t, read(t, readmePath), "Architecture")
	m := regexp.MustCompile("(?s)```mermaid\n(.*?)```").FindStringSubmatch(arch)
	if m == nil {
		t.Fatal("Architecture has no ```mermaid diagram")
	}
	diagram := m[1]
	if !strings.HasPrefix(diagram, "flowchart") {
		t.Errorf("the diagram is not a Mermaid flowchart")
	}
	mustContain(t, "the diagram", diagram, "Browser")

	// What each kind of resource in template.yaml is called in the diagram;
	// "" for a resource that is part of another one's box. A new kind of
	// resource fails until it is drawn and listed here.
	drawnAs := map[string]string{
		"AWS::DynamoDB::Table":                 "DynamoDB",
		"AWS::Logs::LogGroup":                  "CloudWatch Logs",
		"AWS::Serverless::Function":            "Lambda",
		"AWS::Serverless::HttpApi":             "API Gateway HTTP API",
		"AWS::S3::Bucket":                      "S3 bucket",
		"AWS::S3::BucketPolicy":                "", // lets the OAC read the bucket
		"AWS::CloudFront::OriginAccessControl": "Origin Access Control",
		"AWS::CloudFront::Distribution":        "CloudFront",
		"AWS::WAFv2::WebACL":                   "AWS WAF", // waf.yaml, optional (US-21)
	}
	template := read(t, "template.yaml")
	types := regexp.MustCompile(`(?m)^    Type: (AWS::\S+)`).FindAllStringSubmatch(template+"\n"+read(t, "waf.yaml"), -1)
	if len(types) == 0 {
		t.Fatal("no resources found in template.yaml")
	}
	for _, ty := range types {
		name, ok := drawnAs[ty[1]]
		if !ok {
			t.Errorf("template.yaml has a %s: draw it in the README's diagram and add it to drawnAs", ty[1])
			continue
		}
		if name != "" && !strings.Contains(diagram, name) {
			t.Errorf("the diagram does not draw %s (%s)", name, ty[1])
		}
	}

	// The routes CloudFront sends to the API, and the DynamoDB calls the
	// function may make, are on the arrows.
	for _, p := range regexp.MustCompile(`PathPattern: (\S+)`).FindAllStringSubmatch(template, -1) {
		mustContain(t, "the diagram", diagram, p[1])
	}
	for _, a := range regexp.MustCompile(`dynamodb:(\w+)`).FindAllStringSubmatch(template, -1) {
		mustContain(t, "the diagram", diagram, a[1])
	}
}

// The code layout table names every Go package, so a new one is explained.
func TestUS16_AC2_CodeLayoutNamesEveryPackage(t *testing.T) {
	layout := section(t, read(t, readmePath), "Code layout")
	base := root(t)
	for _, top := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(base, top), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if d.IsDir() || filepath.Ext(p) != ".go" {
				return nil
			}
			rel, _ := filepath.Rel(base, filepath.Dir(p))
			name := "`" + filepath.ToSlash(rel) + "/`"
			if !strings.Contains(layout, name) {
				t.Errorf("Code layout does not name the package %s", name)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	mustContain(t, "Code layout", layout, "`web/`", "`template.yaml`", "`scripts/`")
}

// AC3: Key decisions, including why DynamoDB and what would change for real
// health data (HIPAA).
func TestUS16_AC3_WhyDynamoDB(t *testing.T) {
	why := section(t, read(t, readmePath), "Why DynamoDB")
	// The reasons this design leans on, and the alternative weighed.
	mustContainFold(t, "Why DynamoDB", why, "conditional", "TTL", "on-demand", "key lookup", "PostgreSQL")
}

func TestUS16_AC3_HIPAA(t *testing.T) {
	hipaa := section(t, read(t, readmePath), "HIPAA")
	mustContainFold(t, "the HIPAA section", hipaa,
		"Business Associate", "BAA", "HIPAA-eligible",
		"KMS", "TLS",
		"CloudTrail", "audit",
		"authentication", "consent",
		"least-privilege",
		"retention", "point-in-time recovery",
		"logs",
		"risk assessment",
	)
}

func TestUS16_AC3_KeyDecisions(t *testing.T) {
	decisions := section(t, read(t, readmePath), "Key decisions")
	// The decisions the brief's technical requirements turn on.
	for _, title := range []string{"server decides", "Why DynamoDB", "Repeatable results", "Privacy", "HIPAA"} {
		section(t, decisions, title)
	}
}

// The API table lists exactly the routes the Go router serves.
func TestUS16_AC3_APITableMatchesRouter(t *testing.T) {
	api := section(t, read(t, readmePath), "API")
	routes := regexp.MustCompile(`HandleFunc\("([A-Z]+) (/[^"]*)"`).FindAllStringSubmatch(read(t, "internal/api/handler.go"), -1)
	if len(routes) == 0 {
		t.Fatal("no routes found in internal/api/handler.go")
	}
	var want []string
	for _, r := range routes {
		want = append(want, r[1]+" "+r[2])
	}
	var got []string
	for _, r := range regexp.MustCompile("(?m)^\\| `([A-Z]+)` \\| `([^`]+)` \\|").FindAllStringSubmatch(api, -1) {
		got = append(got, r[1]+" "+r[2])
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("README's API table lists %q, the router serves %q", got, want)
	}
}

// Every relative link points at a file, and every anchor at a heading.
func TestUS16_AC3_LinksResolve(t *testing.T) {
	readme := read(t, readmePath)
	own := anchors(readme)
	for _, m := range regexp.MustCompile(`\]\(([^)\s]+)\)`).FindAllStringSubmatch(readme, -1) {
		link := m[1]
		if strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") {
			continue
		}
		target, frag, _ := strings.Cut(link, "#")
		if target == "" {
			if !own[frag] {
				t.Errorf("README links to #%s, which is no heading in it", frag)
			}
			continue
		}
		if !exists(t, target) {
			t.Errorf("README links to %s, which does not exist", target)
			continue
		}
		if frag != "" && strings.HasSuffix(target, ".md") && !anchors(read(t, target))[frag] {
			t.Errorf("README links to %s#%s, which is no heading there", target, frag)
		}
	}
}

// AC4: Unfinished parts, and for any deviation from the required tech, why it
// happened and how it would be done in that tech.
func TestUS16_AC4_UnfinishedPartsNameEveryOpenStory(t *testing.T) {
	unfinished := section(t, read(t, readmePath), "Unfinished parts")
	open, later := storyStatus(t)
	unfinishedIDs := append(open, later...)
	for _, id := range unfinishedIDs {
		if !regexp.MustCompile(`\b` + id + `\b`).MatchString(unfinished) {
			t.Errorf("%s is not finished (docs/user-stories.md), but Unfinished parts does not name it", id)
		}
	}
	// And a finished story is gone from it.
	for _, m := range regexp.MustCompile(`\bUS-\d+\b`).FindAllString(unfinished, -1) {
		if !slices.Contains(unfinishedIDs, m) {
			t.Errorf("Unfinished parts names %s, which docs/user-stories.md says is done", m)
		}
	}
}

func TestUS16_AC4_DeviationsFromRequiredTech(t *testing.T) {
	deviations := section(t, read(t, readmePath), "Deviations from the required tech")
	// Each technical requirement of the brief is answered: met, or why not
	// and how it would be done.
	mustContain(t, "Deviations from the required tech", deviations, "Go", "Lambda", "API Gateway", "DynamoDB", "SAM", "`template.yaml`")
	// The template really uses what the README says.
	template := read(t, "template.yaml")
	mustContain(t, "template.yaml", template, "AWS::Serverless::Function", "AWS::Serverless::HttpApi", "AWS::DynamoDB::Table", "Runtime: provided.al2023")
}

// The README is linked from the planning docs' index.
func TestUS16_DocsIndexLinksToReadme(t *testing.T) {
	mustContain(t, "docs/README.md", read(t, "docs/README.md"), "](../README.md)")
}

type parameter struct {
	name, def  string
	hasDefault bool
}

// templateParameters reads the Parameters block of template.yaml.
func templateParameters(t *testing.T) []parameter {
	t.Helper()
	var params []parameter
	in := false
	for _, l := range strings.Split(read(t, "template.yaml"), "\n") {
		switch {
		case l == "Parameters:":
			in = true
		case in && l != "" && !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "#"):
			return params
		case in && regexp.MustCompile(`^  \w+:$`).MatchString(l):
			params = append(params, parameter{name: strings.TrimSuffix(strings.TrimSpace(l), ":")})
		case in && strings.HasPrefix(strings.TrimSpace(l), "Default:") && len(params) > 0:
			params[len(params)-1].def = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "Default:"))
			params[len(params)-1].hasDefault = true
		}
	}
	return params
}

// storyStatus reads docs/user-stories.md: the stories with an unticked
// criterion, and the stories marked Later in the summary table that are not
// Done yet.
func storyStatus(t *testing.T) (open, later []string) {
	t.Helper()
	doc := read(t, "docs/user-stories.md")
	for _, m := range regexp.MustCompile(`(?m)^\| (US-\d+) \|.*\| ([^|]+) \| Later \|$`).FindAllStringSubmatch(doc, -1) {
		if strings.TrimSpace(m[2]) != "Done" {
			later = append(later, m[1])
		}
	}
	story := regexp.MustCompile(`^### (US-\d+) `)
	current := ""
	for _, l := range strings.Split(doc, "\n") {
		if m := story.FindStringSubmatch(l); m != nil {
			current = m[1]
			continue
		}
		if strings.HasPrefix(l, "## ") {
			current = ""
		}
		if current != "" && strings.HasPrefix(l, "- [ ]") && !slices.Contains(open, current) && !slices.Contains(later, current) {
			open = append(open, current)
		}
	}
	return open, later
}

// sourceText is every Go file and script in the repository, for checking
// that a documented variable is read somewhere.
func sourceText(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	base := root(t)
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (strings.HasPrefix(d.Name(), ".") && p != base || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if ext := filepath.Ext(p); !d.IsDir() && (ext == ".go" || ext == ".sh") {
			rel, _ := filepath.Rel(base, p)
			b.WriteString(read(t, filepath.ToSlash(rel)))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}
