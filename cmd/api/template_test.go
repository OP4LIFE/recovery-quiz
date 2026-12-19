package main

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"recoveryquiz/internal/session/dynamo"
)

// templatePath is the SAM template, at the repository root.
const templatePath = "../../template.yaml"

// cfnTemplate is template.yaml as plain Go values. CloudFormation short forms
// are expanded to their long forms (!Ref x → {"Ref": "x"}, !GetAtt a.b →
// {"Fn::GetAtt": "a.b"}, !Sub s → {"Fn::Sub": "s"}), so checks never depend
// on which form the template uses.
type cfnTemplate map[string]any

func loadTemplate(t *testing.T) cfnTemplate {
	t.Helper()
	raw, err := os.ReadFile(templatePath)
	if err != nil {
		t.Fatal(err)
	}
	return parseTemplate(t, templatePath, string(raw))
}

// parseTemplate parses a CloudFormation template read from path.
func parseTemplate(t *testing.T, path, raw string) cfnTemplate {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("parsing %s: %v", path, err)
	}
	m, ok := fromNode(t, doc.Content[0]).(map[string]any)
	if !ok {
		t.Fatalf("%s is not a mapping", path)
	}
	return m
}

func fromNode(t *testing.T, n *yaml.Node) any {
	t.Helper()
	var v any
	switch n.Kind {
	case yaml.MappingNode:
		m := make(map[string]any, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			m[n.Content[i].Value] = fromNode(t, n.Content[i+1])
		}
		v = m
	case yaml.SequenceNode:
		s := make([]any, len(n.Content))
		for i, c := range n.Content {
			s[i] = fromNode(t, c)
		}
		v = s
	case yaml.ScalarNode:
		v = n.Value
	case yaml.AliasNode:
		return fromNode(t, n.Alias)
	default:
		t.Fatalf("line %d: unexpected YAML node kind %v", n.Line, n.Kind)
	}
	if fn, ok := strings.CutPrefix(n.Tag, "!"); ok && !strings.HasPrefix(n.Tag, "!!") {
		if fn != "Ref" && fn != "Condition" {
			fn = "Fn::" + fn
		}
		return map[string]any{fn: v}
	}
	return v
}

// resource returns the properties of the resource named name, after checking
// its type.
func (c cfnTemplate) resource(t *testing.T, name, typ string) map[string]any {
	t.Helper()
	r, ok := c.path(t, "Resources", name).(map[string]any)
	if !ok {
		t.Fatalf("no resource %s", name)
	}
	if r["Type"] != typ {
		t.Fatalf("resource %s is %v, want %s", name, r["Type"], typ)
	}
	props, _ := r["Properties"].(map[string]any)
	return props
}

// resourcesOfType returns the names of the resources of type typ, sorted.
func (c cfnTemplate) resourcesOfType(t *testing.T, typ string) []string {
	t.Helper()
	var names []string
	for name, r := range c.path(t, "Resources").(map[string]any) {
		if r.(map[string]any)["Type"] == typ {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// path walks keys (map keys) from c; a missing key gives nil.
func (c cfnTemplate) path(t *testing.T, keys ...string) any {
	t.Helper()
	return dig(map[string]any(c), keys...)
}

func dig(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func strs(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

func ref(name string) map[string]any { return map[string]any{"Ref": name} }

// apiFunction is the one Lambda function, the Go API.
func apiFunction(t *testing.T, c cfnTemplate) map[string]any {
	t.Helper()
	fns := c.resourcesOfType(t, "AWS::Serverless::Function")
	if len(fns) != 1 {
		t.Fatalf("functions %v, want exactly one", fns)
	}
	return c.resource(t, fns[0], "AWS::Serverless::Function")
}

// sessionsTable returns the name and properties of the one DynamoDB table.
func sessionsTable(t *testing.T, c cfnTemplate) (string, map[string]any) {
	t.Helper()
	tables := c.resourcesOfType(t, "AWS::DynamoDB::Table")
	if len(tables) != 1 {
		t.Fatalf("tables %v, want exactly one", tables)
	}
	return tables[0], c.resource(t, tables[0], "AWS::DynamoDB::Table")
}

// TestTemplateTableMatchesStore keeps the table and internal/session/dynamo in
// step: the key and the TTL attribute the store writes are the ones the table
// declares. A rename in either place breaks every session or stops expiry.
func TestTemplateTableMatchesStore(t *testing.T) {
	_, table := sessionsTable(t, loadTemplate(t))

	wantKey := []any{map[string]any{"AttributeName": dynamo.KeyAttribute, "KeyType": "HASH"}}
	if got := table["KeySchema"]; !reflect.DeepEqual(got, wantKey) {
		t.Errorf("KeySchema = %v, want %v (a hash key only: the store reads and writes by session ID alone)", got, wantKey)
	}
	wantAttrs := []any{map[string]any{"AttributeName": dynamo.KeyAttribute, "AttributeType": "S"}}
	if got := table["AttributeDefinitions"]; !reflect.DeepEqual(got, wantAttrs) {
		t.Errorf("AttributeDefinitions = %v, want %v", got, wantAttrs)
	}
	wantTTL := map[string]any{"AttributeName": dynamo.TTLAttribute, "Enabled": "true"}
	if got := table["TimeToLiveSpecification"]; !reflect.DeepEqual(got, wantTTL) {
		t.Errorf("TimeToLiveSpecification = %v, want %v", got, wantTTL)
	}
	if got := table["BillingMode"]; got != "PAY_PER_REQUEST" {
		t.Errorf("BillingMode = %v, want PAY_PER_REQUEST (no cost while idle)", got)
	}
}

// TestTemplateFunctionMatchesMain keeps the function definition in step with
// main.go: what it builds, where it runs and the environment it reads.
func TestTemplateFunctionMatchesMain(t *testing.T) {
	c := loadTemplate(t)
	fn := apiFunction(t, c)
	tableName, _ := sessionsTable(t, c)

	for key, want := range map[string]string{
		"CodeUri": "cmd/api/", // this package
		"Handler": "bootstrap",
		"Runtime": "provided.al2023",
	} {
		if got := fn[key]; got != want {
			t.Errorf("%s = %v, want %q", key, got, want)
		}
	}
	if got := strs(fn["Architectures"]); !slices.Equal(got, []string{"arm64"}) {
		t.Errorf("Architectures = %v, want [arm64]", got)
	}
	if got := dig(fn, "Environment", "Variables", "TABLE_NAME"); !reflect.DeepEqual(got, ref(tableName)) {
		t.Errorf("TABLE_NAME = %v, want a Ref to %s", got, tableName)
	}
	// DYNAMODB_ENDPOINT is for local runs only: in AWS the SDK must use the
	// real endpoint.
	if got := dig(fn, "Environment", "Variables", "DYNAMODB_ENDPOINT"); got != nil {
		t.Errorf("DYNAMODB_ENDPOINT = %v, want it unset in the deployed function", got)
	}
}

// TestTemplateFunctionPermissions grants exactly the DynamoDB calls the store
// can make (the methods of dynamo.API), on the sessions table only. A new call
// in the store fails here until the template allows it, instead of failing in
// AWS with AccessDenied; a broader grant fails too.
func TestTemplateFunctionPermissions(t *testing.T) {
	c := loadTemplate(t)
	fn := apiFunction(t, c)
	tableName, _ := sessionsTable(t, c)

	api := reflect.TypeFor[dynamo.API]()
	var want []string
	for i := range api.NumMethod() {
		want = append(want, "dynamodb:"+api.Method(i).Name)
	}
	slices.Sort(want)

	policies, _ := fn["Policies"].([]any)
	if len(policies) != 1 {
		t.Fatalf("Policies = %v, want one inline policy (no managed policies such as DynamoDBCrudPolicy: too broad)", fn["Policies"])
	}
	statements, _ := dig(policies[0], "Statement").([]any)
	if len(statements) != 1 {
		t.Fatalf("statements = %v, want one", statements)
	}
	st := statements[0].(map[string]any)
	got := strs(st["Action"])
	slices.Sort(got)
	if st["Effect"] != "Allow" || !slices.Equal(got, want) {
		t.Errorf("policy allows %v (%v), want exactly %v", got, st["Effect"], want)
	}
	wantResource := map[string]any{"Fn::GetAtt": tableName + ".Arn"}
	if !reflect.DeepEqual(st["Resource"], wantResource) {
		t.Errorf("Resource = %v, want %v (this table only)", st["Resource"], wantResource)
	}
}

// TestTemplateRoutesReachHandler checks every API request reaches the Go
// router: the HTTP API sends all routes to the function, and CloudFront sends
// every path the router serves to the HTTP API.
func TestTemplateRoutesReachHandler(t *testing.T) {
	c := loadTemplate(t)
	fn := apiFunction(t, c)
	apis := c.resourcesOfType(t, "AWS::Serverless::HttpApi")
	if len(apis) != 1 {
		t.Fatalf("HTTP APIs %v, want one", apis)
	}

	// One $default event (no Path or Method), so unknown routes still get the
	// handler's JSON 404 instead of API Gateway's own body. Any other event is
	// one of the router's own routes, declared only to give it its own
	// throttle (US-21), and on the same API.
	routes := routerRoutes(t)
	events, _ := fn["Events"].(map[string]any)
	defaults := 0
	for name, e := range events {
		props, _ := dig(e, "Properties").(map[string]any)
		if dig(e, "Type") != "HttpApi" || !reflect.DeepEqual(props["ApiId"], ref(apis[0])) {
			t.Errorf("event %s = %v, want an HttpApi event on %s", name, e, apis[0])
		}
		if props["Path"] == nil && props["Method"] == nil {
			defaults++
			continue
		}
		key := fmt.Sprintf("%v %v", props["Method"], props["Path"])
		if !slices.Contains(routes, key) {
			t.Errorf("event %s declares route %q, which the Go router (internal/api/handler.go) does not serve %v", name, key, routes)
		}
	}
	if defaults != 1 {
		t.Errorf("%d $default events (no Path or Method), want exactly one", defaults)
	}

	dists := c.resourcesOfType(t, "AWS::CloudFront::Distribution")
	if len(dists) != 1 {
		t.Fatalf("distributions %v, want one", dists)
	}
	cfg := dig(c.resource(t, dists[0], "AWS::CloudFront::Distribution"), "DistributionConfig")
	apiOrigin := ""
	for _, o := range dig(cfg, "Origins").([]any) {
		if sub, ok := dig(o, "DomainName", "Fn::Sub").(string); ok && strings.HasPrefix(sub, "${"+apis[0]+"}.execute-api.") {
			apiOrigin = dig(o, "Id").(string)
		}
	}
	if apiOrigin == "" {
		t.Fatalf("no CloudFront origin for the HTTP API %s", apis[0])
	}
	var apiPatterns []string
	for _, b := range dig(cfg, "CacheBehaviors").([]any) {
		if dig(b, "TargetOriginId") != apiOrigin {
			continue
		}
		apiPatterns = append(apiPatterns, dig(b, "PathPattern").(string))
		if dig(b, "CachePolicyId") != cachingDisabled {
			t.Errorf("behavior %v caches API responses; want Managed-CachingDisabled", dig(b, "PathPattern"))
		}
		if methods := strs(dig(b, "AllowedMethods")); !slices.Contains(methods, "POST") {
			t.Errorf("behavior %v allows %v, want POST too", dig(b, "PathPattern"), methods)
		}
	}
	for _, path := range []string{"/sessions", "/sessions/x", "/sessions/x/answers", "/sessions/x/result"} {
		if !slices.ContainsFunc(apiPatterns, func(p string) bool { return cloudFrontMatch(p, path) }) {
			t.Errorf("CloudFront sends %s to the bucket, not the API (API patterns %v)", path, apiPatterns)
		}
	}
	if cloudFrontMatchAny(apiPatterns, "/index.html") {
		t.Errorf("API patterns %v also take /index.html", apiPatterns)
	}
}

// cachingDisabled is the ID of CloudFront's Managed-CachingDisabled policy.
const cachingDisabled = "4135ea2d-6df8-44a3-9df3-4b5a84be39ad"

// cloudFrontMatch reports whether a CloudFront path pattern (where * matches
// any run of characters) matches path.
func cloudFrontMatch(pattern, path string) bool {
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	path = path[len(parts[0]):]
	for i, p := range parts[1:] {
		if i == len(parts)-2 {
			return strings.HasSuffix(path, p)
		}
		j := strings.Index(path, p)
		if j < 0 {
			return false
		}
		path = path[j+len(p):]
	}
	return path == ""
}

func cloudFrontMatchAny(patterns []string, path string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return cloudFrontMatch(p, path) })
}

func TestCloudFrontMatch(t *testing.T) {
	tests := []struct {
		pattern, path string
		want          bool
	}{
		{"/sessions*", "/sessions", true},
		{"/sessions*", "/sessions/a/answers", true},
		{"/sessions*", "/index.html", false},
		{"/sessions", "/sessions/a", false},
		{"*.js", "/app.js", true},
		{"/a*b*c", "/aXbYc", true},
		{"/a*b*c", "/aXbY", false},
	}
	for _, tt := range tests {
		if got := cloudFrontMatch(tt.pattern, tt.path); got != tt.want {
			t.Errorf("cloudFrontMatch(%q, %q) = %v, want %v", tt.pattern, tt.path, got, tt.want)
		}
	}
}

// TestTemplateKeepsSessionIDsOutOfLogs: request paths carry the session ID,
// the only key to a session, so neither API Gateway nor CloudFront may write
// access logs.
func TestTemplateKeepsSessionIDsOutOfLogs(t *testing.T) {
	c := loadTemplate(t)
	for _, name := range c.resourcesOfType(t, "AWS::Serverless::HttpApi") {
		if got := c.resource(t, name, "AWS::Serverless::HttpApi")["AccessLogSettings"]; got != nil {
			t.Errorf("HTTP API %s has access logs %v", name, got)
		}
	}
	for _, name := range c.resourcesOfType(t, "AWS::CloudFront::Distribution") {
		if got := dig(c.resource(t, name, "AWS::CloudFront::Distribution"), "DistributionConfig", "Logging"); got != nil {
			t.Errorf("distribution %s has access logs %v", name, got)
		}
	}
}

// TestTemplateBucketIsPrivate: the frontend bucket is never public; only the
// distribution reads it, through origin access control.
func TestTemplateBucketIsPrivate(t *testing.T) {
	c := loadTemplate(t)
	buckets := c.resourcesOfType(t, "AWS::S3::Bucket")
	if len(buckets) != 1 {
		t.Fatalf("buckets %v, want one", buckets)
	}
	block, _ := c.resource(t, buckets[0], "AWS::S3::Bucket")["PublicAccessBlockConfiguration"].(map[string]any)
	for _, k := range []string{"BlockPublicAcls", "BlockPublicPolicy", "IgnorePublicAcls", "RestrictPublicBuckets"} {
		if block[k] != "true" {
			t.Errorf("PublicAccessBlockConfiguration.%s = %v, want true", k, block[k])
		}
	}
	if c.resource(t, buckets[0], "AWS::S3::Bucket")["WebsiteConfiguration"] != nil {
		t.Error("the bucket has website hosting on; CloudFront reads it through OAC instead")
	}
}

// routerRoutes are the routes internal/api.Handler registers, as API Gateway
// route keys ("POST /sessions/{id}/answers").
func routerRoutes(t *testing.T) []string {
	t.Helper()
	src := readFile(t, "../../internal/api/handler.go")
	var routes []string
	for _, m := range regexp.MustCompile(`HandleFunc\("([A-Z]+ /[^"]*)"`).FindAllStringSubmatch(src, -1) {
		routes = append(routes, m[1])
	}
	if len(routes) == 0 {
		t.Fatal("no routes found in internal/api/handler.go")
	}
	return routes
}
