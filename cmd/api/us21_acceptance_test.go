package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-lambda-go/events"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// Acceptance tests for US-21: "Rate limiting" (docs/user-stories.md). One
// test per acceptance criterion (or a few), over template.yaml, waf.yaml, the
// scripts and the function as Lambda runs it. Not covered by go test: the
// live stack (scripts/smoke.sh <SiteUrl> <ApiUrl> checks that the execute-api
// URL refuses requests and CloudFront still works).

// AC1: Routes that write (POST /sessions, answers) have their own throttles,
// below the API's overall limit.
func TestUS21_AC1_WriteRoutesHaveTighterThrottles(t *testing.T) {
	c := loadTemplate(t)
	apis := c.resourcesOfType(t, "AWS::Serverless::HttpApi")
	if len(apis) != 1 {
		t.Fatalf("HTTP APIs %v, want one", apis)
	}
	api := c.resource(t, apis[0], "AWS::Serverless::HttpApi")

	stageRate := paramDefault(t, c, dig(api, "DefaultRouteSettings", "ThrottlingRateLimit"))
	stageBurst := paramDefault(t, c, dig(api, "DefaultRouteSettings", "ThrottlingBurstLimit"))

	// Every route of the Go router that writes has its own setting: a new
	// write route (a PUT, say) fails here until it is throttled too.
	var writes []string
	for _, r := range routerRoutes(t) {
		if !strings.HasPrefix(r, "GET ") && !strings.HasPrefix(r, "HEAD ") {
			writes = append(writes, r)
		}
	}
	if !slices.Contains(writes, "POST /sessions") || !slices.Contains(writes, "POST /sessions/{id}/answers") {
		t.Fatalf("write routes %v, want POST /sessions and POST /sessions/{id}/answers among them", writes)
	}

	settings, _ := api["RouteSettings"].(map[string]any)
	var keys []string
	for k := range settings {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	slices.Sort(writes)
	if !slices.Equal(keys, writes) {
		t.Errorf("RouteSettings for %v, want exactly the write routes %v", keys, writes)
	}

	// A route setting only applies to a route that exists in the HTTP API,
	// so each one is declared as an event of the function.
	declared := map[string]bool{}
	for _, e := range apiFunction(t, c)["Events"].(map[string]any) {
		if m, p := dig(e, "Properties", "Method"), dig(e, "Properties", "Path"); m != nil {
			declared[fmt.Sprintf("%v %v", m, p)] = true
		}
	}

	for _, key := range keys {
		if !declared[key] {
			t.Errorf("RouteSettings has %q, but no function event declares that route", key)
		}
		rate := paramDefault(t, c, dig(settings[key], "ThrottlingRateLimit"))
		burst := paramDefault(t, c, dig(settings[key], "ThrottlingBurstLimit"))
		if rate < 1 || rate >= stageRate {
			t.Errorf("%s: rate %v, want at least 1 and below the API's %v", key, rate, stageRate)
		}
		if burst < rate || burst >= stageBurst {
			t.Errorf("%s: burst %v, want at least its rate %v and below the API's %v", key, burst, rate, stageBurst)
		}
	}

	// Creating a session writes a new item; it is the tightest.
	create := paramDefault(t, c, dig(settings["POST /sessions"], "ThrottlingRateLimit"))
	answer := paramDefault(t, c, dig(settings["POST /sessions/{id}/answers"], "ThrottlingRateLimit"))
	if create > answer {
		t.Errorf("POST /sessions allows %v/s, more than answers (%v/s); a quiz is one create and ~10 answers", create, answer)
	}
}

// paramDefault resolves v, a number or a Ref to a Number parameter, to its
// default value.
func paramDefault(t *testing.T, c cfnTemplate, v any) float64 {
	t.Helper()
	if m, ok := v.(map[string]any); ok {
		name, _ := m["Ref"].(string)
		p := c.path(t, "Parameters", name)
		if p == nil || dig(p, "Type") != "Number" {
			t.Fatalf("%v is not a Number parameter", v)
		}
		v = dig(p, "Default")
	}
	s, _ := v.(string)
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatalf("throttle value %v is not a number", v)
	}
	return f
}

// AC2: The API refuses requests that did not come through CloudFront, so
// edge limits cannot be bypassed; the shared value is not in the repo.
//
// Through the function exactly as Lambda runs it (adapt + newHandler): every
// route without the right X-Origin-Verify is a 403, before the store is ever
// touched.
func TestUS21_AC2_RefusesRequestsWithoutOriginHeader(t *testing.T) {
	secret := testSecret()
	id := "3f2b8c1e-4a5d-4e6f-9a7b-1c2d3e4f5a6b"
	routes := []struct{ method, path, body string }{
		{"POST", "/sessions", ""},
		{"GET", "/sessions/" + id, ""},
		{"POST", "/sessions/" + id + "/answers", `{"questionId":"q","value":"v"}`},
		{"GET", "/sessions/" + id + "/result", ""},
		{"GET", "/nope", ""},
	}
	headers := []struct {
		name string
		h    map[string]string
	}{
		{"no header", nil},
		{"empty", map[string]string{"x-origin-verify": ""}},
		{"wrong", map[string]string{"x-origin-verify": "guess"}},
		{"prefix", map[string]string{"x-origin-verify": secret[:len(secret)-1]}},
		{"longer", map[string]string{"x-origin-verify": secret + "x"}},
		{"other case", map[string]string{"x-origin-verify": strings.ToUpper(secret)}},
		{"other header", map[string]string{"x-origin-verified": secret}},
	}
	for _, r := range routes {
		for _, h := range headers {
			t.Run(r.method+" "+r.path+"/"+h.name, func(t *testing.T) {
				store := &countingStore{Store: session.NewMemoryStore()}
				res := invoke(t, newHandler(store, secret, quietLog()), r.method, r.path, r.body, h.h)
				assertForbidden(t, res)
				if n := store.calls(); n != 0 {
					t.Errorf("the store was called %d times for a refused request", n)
				}
			})
		}
	}

	// A function deployed without a secret fails closed.
	t.Run("no secret configured", func(t *testing.T) {
		store := &countingStore{Store: session.NewMemoryStore()}
		for _, h := range []map[string]string{nil, {"x-origin-verify": ""}} {
			assertForbidden(t, invoke(t, newHandler(store, "", quietLog()), "POST", "/sessions", "", h))
		}
		if n := store.calls(); n != 0 {
			t.Errorf("the store was called %d times", n)
		}
	})
}

// With the header CloudFront sends, the API works as before, and the handler
// never sees the value.
func TestUS21_AC2_AcceptsRequestsFromCloudFront(t *testing.T) {
	secret := testSecret()
	store := &countingStore{Store: session.NewMemoryStore()}
	h := newHandler(store, secret, quietLog())
	via := map[string]string{"x-origin-verify": secret}

	res := invoke(t, h, "POST", "/sessions", "", via)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("POST /sessions with the header = %d %s, want 201", res.StatusCode, res.Body)
	}
	var body struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil || body.SessionID == "" {
		t.Fatalf("POST /sessions body %s: %v", res.Body, err)
	}
	if res := invoke(t, h, "GET", "/sessions/"+body.SessionID, "", via); res.StatusCode != http.StatusOK {
		t.Errorf("GET /sessions/{id} with the header = %d, want 200", res.StatusCode)
	}
	if store.calls() == 0 {
		t.Error("the store was never called")
	}

	// The check removes the header before the handler runs.
	var seen []string
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Values(originHeader)
	})
	rec := &responseWriter{header: http.Header{}}
	req, _ := http.NewRequest("GET", "/sessions", nil)
	req.Header.Set(originHeader, secret)
	requireOrigin(secret, inner).ServeHTTP(rec, req)
	if len(seen) != 0 {
		t.Errorf("the handler saw %s = %v", originHeader, seen)
	}

	// Two values (a forged one next to the real one) are refused.
	req, _ = http.NewRequest("GET", "/sessions", nil)
	req.Header.Add(originHeader, secret)
	req.Header.Add(originHeader, "guess")
	rec = &responseWriter{header: http.Header{}}
	requireOrigin(secret, inner).ServeHTTP(rec, req)
	if rec.status != http.StatusForbidden {
		t.Errorf("two %s values: %d, want 403", originHeader, rec.status)
	}
}

// CloudFront sends the header to the API origin only, with the same value the
// function checks, and that value is never in the repository.
func TestUS21_AC2_CloudFrontSendsTheSharedValue(t *testing.T) {
	c := loadTemplate(t)
	fn := apiFunction(t, c)
	secretEnv := dig(fn, "Environment", "Variables", "ORIGIN_SECRET")
	if secretEnv == nil {
		t.Fatal("the function has no ORIGIN_SECRET")
	}
	if !strings.Contains(readFile(t, "main.go"), `Getenv("ORIGIN_SECRET")`) {
		t.Error("main.go does not read ORIGIN_SECRET")
	}

	dists := c.resourcesOfType(t, "AWS::CloudFront::Distribution")
	cfg := dig(c.resource(t, dists[0], "AWS::CloudFront::Distribution"), "DistributionConfig")
	apis := c.resourcesOfType(t, "AWS::Serverless::HttpApi")
	for _, o := range dig(cfg, "Origins").([]any) {
		sub, _ := dig(o, "DomainName", "Fn::Sub").(string)
		isAPI := strings.HasPrefix(sub, "${"+apis[0]+"}.execute-api.")
		headers, _ := dig(o, "OriginCustomHeaders").([]any)
		if !isAPI {
			if len(headers) != 0 {
				t.Errorf("origin %v sends custom headers %v; only the API origin may", dig(o, "Id"), headers)
			}
			continue
		}
		if len(headers) != 1 || dig(headers[0], "HeaderName") != originHeader {
			t.Fatalf("API origin headers %v, want exactly %s", headers, originHeader)
		}
		if got := dig(headers[0], "HeaderValue"); !reflect.DeepEqual(got, secretEnv) {
			t.Errorf("CloudFront sends %v, the function checks %v; want the same value", got, secretEnv)
		}
	}

	// The value is a NoEcho parameter with no value in the repository, of a
	// strength the template enforces; the empty fallback is the stack's own
	// random ID, never a constant.
	p := c.path(t, "Parameters", "OriginSecret")
	if dig(p, "NoEcho") != "true" || dig(p, "Default") != "" {
		t.Errorf("OriginSecret = %v, want NoEcho with an empty default", p)
	}
	pattern, _ := dig(p, "AllowedPattern").(string)
	re, err := regexp.Compile(pattern)
	if err != nil {
		t.Fatalf("OriginSecret AllowedPattern: %v", err)
	}
	for v, want := range map[string]bool{
		"":                             true,
		strings.Repeat("0a", 32):       true,
		"guess":                        false,
		strings.Repeat("0a", 16):       false,
		strings.Repeat("0a", 32) + "f": false,
	} {
		if re.MatchString(v) != want {
			t.Errorf("OriginSecret pattern accepts %d chars = %v, want %v", len(v), !want, want)
		}
	}
	fallback := []any{"HasOriginSecret", ref("OriginSecret"),
		map[string]any{"Fn::Select": []any{"2", map[string]any{"Fn::Split": []any{"/", ref("AWS::StackId")}}}}}
	if got := dig(secretEnv, "Fn::If"); !reflect.DeepEqual(got, fallback) {
		t.Errorf("ORIGIN_SECRET = %v, want the parameter or the stack ID's random part", secretEnv)
	}

	// scripts/deploy.sh generates it at deploy time and never prints it.
	script := readFile(t, "../../scripts/deploy.sh")
	for _, want := range []string{"/dev/urandom", `"OriginSecret=$secret"`, "ROTATE_ORIGIN_SECRET"} {
		if !strings.Contains(script, want) {
			t.Errorf("scripts/deploy.sh lacks %q", want)
		}
	}
	for _, l := range strings.Split(script, "\n") {
		if strings.Contains(l, "echo") && strings.Contains(l, "$secret") {
			t.Errorf("scripts/deploy.sh prints the secret: %q", l)
		}
	}
	// The smoke test checks the bypass on the live stack.
	smoke := readFile(t, "../../scripts/smoke.sh")
	for _, want := range []string{"403", "$direct/sessions", "X-Origin-Verify"} {
		if !strings.Contains(smoke, want) {
			t.Errorf("scripts/smoke.sh lacks %q", want)
		}
	}
	// internal/repocheck's secret scan has a rule for the value
	// (TestUS17_AC2_SecretRulesFind covers its samples).
}

// AC3: Per-client limits, if any, are at the edge (AWS WAF on CloudFront);
// the API still never reads the client's address (US-09, checked by
// TestUS09_StoresOnlyAnonymousAnswersWithIDAndExpiry over this package).
func TestUS21_AC3_PerClientLimitsAtTheEdge(t *testing.T) {
	c := loadTemplate(t)

	// The main stack takes an optional web ACL; empty means none.
	if p := c.path(t, "Parameters", "WebAclArn"); dig(p, "Default") != "" {
		t.Errorf("WebAclArn = %v, want an empty default (no WAF unless asked: it bills monthly)", p)
	}
	if got, want := c.path(t, "Conditions", "HasWebAcl"), map[string]any{"Fn::Not": []any{map[string]any{"Fn::Equals": []any{ref("WebAclArn"), ""}}}}; !reflect.DeepEqual(got, want) {
		t.Errorf("Conditions.HasWebAcl = %v, want %v", got, want)
	}
	dists := c.resourcesOfType(t, "AWS::CloudFront::Distribution")
	got := dig(c.resource(t, dists[0], "AWS::CloudFront::Distribution"), "DistributionConfig", "WebACLId")
	want := map[string]any{"Fn::If": []any{"HasWebAcl", ref("WebAclArn"), ref("AWS::NoValue")}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("WebACLId = %v, want %v", got, want)
	}
	// Nothing else in the main stack knows about clients: the HTTP API has no
	// web ACL of its own (it cannot take one) and no per-client settings.
	if n := c.resourcesOfType(t, "AWS::WAFv2::WebACLAssociation"); len(n) != 0 {
		t.Errorf("web ACL associations %v; the web ACL goes on the distribution", n)
	}

	// waf.yaml: a CloudFront-scoped web ACL with a per-IP rate rule that
	// blocks, on the API paths only, keeping no samples (they hold addresses
	// and session IDs).
	w := loadTemplateFile(t, "../../waf.yaml")
	acls := w.resourcesOfType(t, "AWS::WAFv2::WebACL")
	if len(acls) != 1 {
		t.Fatalf("waf.yaml web ACLs %v, want one", acls)
	}
	acl := w.resource(t, acls[0], "AWS::WAFv2::WebACL")
	if acl["Scope"] != "CLOUDFRONT" {
		t.Errorf("Scope = %v, want CLOUDFRONT", acl["Scope"])
	}
	if dig(acl, "DefaultAction", "Allow") == nil {
		t.Error("DefaultAction is not Allow")
	}
	if dig(acl, "VisibilityConfig", "SampledRequestsEnabled") != "false" {
		t.Error("the web ACL keeps sampled requests")
	}
	rules, _ := acl["Rules"].([]any)
	rated := 0
	for _, r := range rules {
		if dig(r, "VisibilityConfig", "SampledRequestsEnabled") != "false" {
			t.Errorf("rule %v keeps sampled requests", dig(r, "Name"))
		}
		rb := dig(r, "Statement", "RateBasedStatement")
		if rb == nil {
			continue
		}
		rated++
		if dig(rb, "AggregateKeyType") != "IP" || dig(r, "Action", "Block") == nil {
			t.Errorf("rule %v: %v, want a per-IP rate rule that blocks", dig(r, "Name"), r)
		}
		if limit := paramDefault(t, w, dig(rb, "Limit")); limit < 10 {
			t.Errorf("rate limit %v, below AWS WAF's minimum of 10", limit)
		}
		bm := dig(rb, "ScopeDownStatement", "ByteMatchStatement")
		if dig(bm, "SearchString") != "/sessions" || dig(bm, "PositionalConstraint") != "STARTS_WITH" || dig(bm, "FieldToMatch", "UriPath") == nil {
			t.Errorf("rule %v scope-down %v, want URI paths starting with /sessions (the API behavior)", dig(r, "Name"), bm)
		}
	}
	if rated != 1 {
		t.Errorf("%d rate-based rules, want one", rated)
	}
	if out := w.path(t, "Outputs", "WebAclArn", "Value"); !reflect.DeepEqual(out, map[string]any{"Fn::GetAtt": acls[0] + ".Arn"}) {
		t.Errorf("Outputs.WebAclArn = %v, want the web ACL's ARN", out)
	}

	// Its script deploys it where CloudFront needs it, and the main deploy
	// passes the ARN on.
	waf := readFile(t, "../../scripts/deploy-waf.sh")
	for _, want := range []string{"#!/usr/bin/env bash\n", "set -euo pipefail", "region=us-east-1", "--template-file waf.yaml", "WEB_ACL_ARN="} {
		if !strings.Contains(waf, want) {
			t.Errorf("scripts/deploy-waf.sh lacks %q", want)
		}
	}
	if !strings.Contains(readFile(t, "../../scripts/deploy.sh"), `"WebAclArn=$WEB_ACL_ARN"`) {
		t.Error("scripts/deploy.sh does not pass WEB_ACL_ARN as WebAclArn")
	}
}

// --- helpers ------------------------------------------------------------------

// testSecret is a made-up origin value, built at run time so that no file
// holds anything the secret scan (internal/repocheck) would flag.
func testSecret() string { return "made-up-" + strings.Repeat("x7", 12) }

func loadTemplateFile(t *testing.T, path string) cfnTemplate {
	t.Helper()
	return parseTemplate(t, path, readFile(t, path))
}

// invoke runs h as Lambda would, for one HTTP API event.
func invoke(t *testing.T, h http.Handler, method, path, body string, headers map[string]string) events.APIGatewayV2HTTPResponse {
	t.Helper()
	e := events.APIGatewayV2HTTPRequest{RawPath: path, Body: body, Headers: headers}
	e.RequestContext.HTTP.Method = method
	e.RequestContext.Stage = "$default"
	if body != "" {
		if e.Headers == nil {
			e.Headers = map[string]string{}
		}
		e.Headers["content-type"] = "application/json"
	}
	res, err := adapt(h)(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func assertForbidden(t *testing.T, res events.APIGatewayV2HTTPResponse) {
	t.Helper()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d %s, want 403", res.StatusCode, res.Body)
	}
	var body struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil || body.Error.Code != "forbidden" || body.Error.Message == "" {
		t.Errorf("body %s, want a forbidden error", res.Body)
	}
	if res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("Cache-Control %q, want no-store", res.Headers["Cache-Control"])
	}
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// countingStore counts every call to the store it wraps.
type countingStore struct {
	session.Store
	mu sync.Mutex
	n  int
}

func (s *countingStore) count() {
	s.mu.Lock()
	s.n++
	s.mu.Unlock()
}

func (s *countingStore) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n
}

func (s *countingStore) Create(ctx context.Context, x session.Session) error {
	s.count()
	return s.Store.Create(ctx, x)
}

func (s *countingStore) Get(ctx context.Context, id string) (session.Session, error) {
	s.count()
	return s.Store.Get(ctx, id)
}

func (s *countingStore) Update(ctx context.Context, id string, version int64, answers []quiz.Answer) error {
	s.count()
	return s.Store.Update(ctx, id, version, answers)
}
