# Recovery Quiz

A short web quiz on training and recovery. In 2–3 minutes an anonymous user answers 8–12 questions about sleep, training, wellbeing and stress, and gets an overall score from 0 to 100, a score for each area and 2–3 suggestions, each showing which answers led to it.

The backend is Go, running serverless on AWS (Lambda behind an API Gateway HTTP API, sessions in DynamoDB), deployed with AWS SAM. The frontend is a static page on S3 behind CloudFront.

> The quiz gives general information about habits only. It does not replace a doctor's advice, and it stores no personal data.

The README has two parts. The first is for reviewing the project; the second, [Maintenance](#maintenance), is for working on it and can be skipped.

**Reviewing:** [Demo](#demo) · [Scope](#scope-the-brief-and-beyond) · [Run it locally](#run-it-locally) · [Architecture](#architecture) · [API](#api) · [Key decisions](#key-decisions) · [Unfinished parts](#unfinished-parts) · [Deviations from the required tech](#deviations-from-the-required-tech) · [Time spent](#time-spent) · [How I used AI](#how-i-used-ai)

**Maintaining:** [Code layout](#code-layout) · [Tests in detail](#tests-in-detail) · [Deploy to AWS](#deploy-to-aws)

Planning documents: [docs/README.md](docs/README.md) (scope and personas), [docs/user-stories.md](docs/user-stories.md) (US-01..US-21 with acceptance criteria, ticked when done), [docs/mvp-plan.md](docs/mvp-plan.md) (architecture, API, data model, scoring rules, build order) and [docs/post-mvp-plan.md](docs/post-mvp-plan.md) (the order of the Later stories).

## Demo

**Live:** [https://d2agid1w5wqfvd.cloudfront.net](https://d2agid1w5wqfvd.cloudfront.net)

It is made for a phone: open it on one, or in a desktop browser's device toolbar at 360 px wide. No account is needed, and a session is deleted after 24 hours. The site is the `recovery-quiz` stack in eu-north-1, deployed with `scripts/deploy.sh` and checked with `scripts/smoke.sh`; a test (`LIVE_DEMO=1`, see [Tests in detail](#tests-in-detail)) checks that it serves this commit.

## Scope: the brief and beyond

Every requirement of the brief, and where to check it:

| The brief asks for | Where it is |
|---|---|
| 8–12 questions on sleep, training, wellbeing and stress, no registration | 12 questions in [`content.go`](internal/quiz/content.go); a path has 8, 11 or 12 of them (`TestUS03_EveryPathHas8To12Questions` walks every path) |
| At least one question that depends on an earlier answer | Four follow-ups of "training sessions per week": rest days (4+ sessions); intensity, recovery routine and soreness after training (any training) |
| Score 0–100, a score per area, 2–3 suggestions with the answers behind each | [`score.go`](internal/quiz/score.go), [`suggest.go`](internal/quiz/suggest.go); every suggestion lists "because you answered …" |
| General habits only, not medical advice, no personal data | Content rules checked by tests on every text; the disclaimer on the start and result screens (`TestUS09_*`); no client headers read |
| Go on Lambda + API Gateway, storage of my choice with reasons, IaC | [`cmd/api`](cmd/api), DynamoDB ([why](#why-dynamodb)), [`template.yaml`](template.yaml) (SAM) |
| Server-side question choice, answer checks, repeatable results | [`run.go`](internal/quiz/run.go) decides the next question from the stored answers; golden files freeze the results ([Repeatable results](#repeatable-results)) |
| Survives a refresh, a double-sent answer and invalid input | `TestUS04_*`, `TestUS12_*` (including concurrent requests), `TestUS11_*` |
| Tests for scoring and branching | `TestUS15_ScoringCases` (hand-worked scores), `TestUS15_Branching` (the exact question sequence of every path), plus unit tests per file |
| Simple frontend that works on a phone | [`web/`](web), checked in a headless browser at 360 px |
| HIPAA notes | [What would change for real health data](#what-would-change-for-real-health-data-hipaa) |

Everything above was done on the first day (US-01..US-17); on the second day a review changed some of it (scoring v2, below, and CI). The second day also added four stories the brief does not ask for, each small and on top of a finished MVP:

- **Back and change an answer (US-18).** A quiz without Back is frustrating on a phone, and it was the hardest test of the "the server decides" design: changing an answer re-decides the branching and drops answers that no longer apply.
- **Slovenian and English (US-20).** The audience is Slovenian. Results are computed in English and only the texts are swapped, so the language can never change a score.
- **Share, copy or print the result (US-19).** Done entirely in the browser, so nothing new is stored.
- **Rate limiting (US-21).** A public demo with a write per tap needs a cost guard: API Gateway throttles, and a secret header so the API cannot be called around CloudFront.

With only the brief's few hours, I would stop after US-17. The order the extras were built in, and why, is in [docs/post-mvp-plan.md](docs/post-mvp-plan.md).

## Run it locally

You need **Go 1.26** or newer. Nothing else is needed to run the quiz: there is no npm, no build step and no database to install.

```
go run ./cmd/dev
```

Open http://127.0.0.1:8080. The dev server serves the frontend from `web/` and the API over an in-memory session store, on one origin, the way CloudFront routes them in AWS. A restart forgets every session.

To run the tests:

```
go test ./... -count=1
go vet ./...
gofmt -l .
```

The frontend tests also use Node.js 20.10 or newer and Chrome or Edge, and skip without them ([Tests in detail](#tests-in-detail)).

## Architecture

```mermaid
flowchart LR
    browser["Browser (phone)"] -- HTTPS --> waf["AWS WAF, optional: rate per IP"]
    waf --> cf["CloudFront"]
    cf -- "/* static files" --> oac["Origin Access Control"]
    oac --> s3["S3 bucket, private: web/"]
    cf -- "/sessions* + X-Origin-Verify" --> apigw["API Gateway HTTP API (throttled per route)"]
    apigw -- "$default, POST /sessions, POST answers, PUT answer" --> lambda["Lambda: Go, arm64, provided.al2023 (403 without X-Origin-Verify)"]
    lambda -- "GetItem, PutItem, conditional UpdateItem" --> ddb[("DynamoDB sessions table, on-demand, TTL 24 h")]
    lambda -. "5xx causes, never session IDs" .-> logs["CloudWatch Logs, 14 days"]
```

- **One origin.** CloudFront serves the static files from a private S3 bucket (read through Origin Access Control) and sends every `/sessions*` request to the HTTP API. The page calls the API with relative URLs, so there is no CORS and no API URL to inject at build time.
- **One Lambda, one router.** The HTTP API's `$default` route sends everything to the function; the three routes that write (`POST /sessions`, `POST` answers, `PUT` answer) are declared as well, only so they can have their own throttles. The Go `net/http` router in the Lambda decides everything, so the same handler runs locally (`cmd/dev`) and in AWS (`cmd/api`, through a small API Gateway v2 adapter).
- **The question bank and the scoring rules are compiled into the binary.** DynamoDB holds only each session's answers.

### A request, step by step

1. **Start:** `POST /sessions` creates a session: a random UUID, an empty answer list, the scoring version (`v2`), the language chosen on the start screen (`en` or `sl`), a version number for locking and an expiry 24 hours ahead. The response is the first question, in that language. The browser keeps only the session ID, in `localStorage`.
2. **Answer:** `POST /sessions/{id}/answers` with `{questionId, value}`. The Lambda reads the session, replays its answers through the quiz rules to find the current question, checks the answer, and stores the new answer list with a conditional `UpdateItem` on the version it read. The response is the next question, which may be a follow-up that only some answers unlock.
3. **Refresh:** on load the page sends `GET /sessions/{id}` with the kept ID and continues at the server's current question, or shows the result.
4. **Back and change:** `GET /sessions/{id}/answers/{questionId}` shows an earlier question with the answer given, and `PUT` on the same path changes it. The branching is decided again, so answers to follow-ups that no longer apply are dropped.
5. **Result:** `GET /sessions/{id}/result` recomputes the scores and suggestions from the stored answers, with the session's scoring version.

## API

| Method | Path | Returns |
|---|---|---|
| `POST` | `/sessions` | `201` a new session and its first question; optional body `{"language":"sl"}` (`en` without one) |
| `GET` | `/sessions/{id}` | `200` the current question, or `done: true` |
| `POST` | `/sessions/{id}/answers` | `200` the next question, or `done: true` |
| `GET` | `/sessions/{id}/answers/{questionId}` | `200` an answered question again, with `answer` set to the value given (Back) |
| `PUT` | `/sessions/{id}/answers/{questionId}` | `200` with `{value}`: changes that answer; the step after it (the next answered question, the next question, or `done: true`) |
| `GET` | `/sessions/{id}/result` | `200` total, label, area scores, suggestions with their reasons, scoring version |

Every state carries the session's `language`, and every question, option label, suggestion and reason comes in it; scores, labels (`good`, …), area codes and suggestion IDs are the same in every language. Every response is JSON with `Cache-Control: no-store`. Errors are `{"error":{"code","message"}}` with a stable `code` (e.g. `invalid_option`, `answer_conflict`, `session_not_found`) and a fixed message that never echoes the input. The full table of codes and bodies is in [docs/mvp-plan.md](docs/mvp-plan.md#api-draft). In AWS, a request that did not come through CloudFront gets `403` `forbidden`, and one over a throttle gets API Gateway's `429`.

## Key decisions

### The server decides everything

The question bank, the branching, answer validation and scoring live only in Go. The client gets one question at a time (text, options and progress) and never the points, tags or other questions, so it cannot skip ahead, compute a score or tamper with one. Question texts are not copied into any non-Go file, and a test checks that.

### Why DynamoDB

- **Serverless, nothing to run.** No VPC, no connection pool, no instance to size or patch; a Lambda that scales out cannot exhaust connections the way it can with a relational database.
- **Pay per request.** On-demand capacity costs nothing while idle, which suits a demo and a quiz with bursty traffic.
- **The access pattern is a key lookup.** Every request reads or writes one session by its ID; there are no joins, reports or queries across sessions.
- **Conditional writes make double submits safe.** Every answer is an `UpdateItem` conditional on the version that was read. Two requests that race (a double tap, a network retry, two tabs) cannot both move the quiz: the loser re-reads, and its answer becomes a repeat (same response again) or a conflict (`409`).
- **TTL deletes anonymous data.** Each session expires after 24 hours; DynamoDB deletes it without a cleanup job. Because TTL deletion can lag, expiry is also checked on every read.

PostgreSQL (RDS or Aurora) would have needed a VPC, connection management (RDS Proxy) and a cleanup job, for one table with one key. S3 has no per-object expiry finer than a day and would rewrite a whole object for each answer.

### Repeatable results

A session stores only its answers, scoring version, language, lock version and expiry. The current question and the result are recomputed from the answers on every request, so they can never disagree with them. Scoring is deterministic (no randomness, clock or map order), and golden files freeze `v2`'s results, so a rule change needs a new version. The version is a guard against silent re-scoring, not an archive: a build computes one version, and a session started under another is refused (`410`) and starts over. With sessions that live 24 hours, keeping old rules alive is not worth the code; for stored health data it would be, and the stored version is what makes that possible.

### Scoring in short

An area's score is the points earned over the most points possible on the questions the user was actually asked, as 0–100. The total is the equal-weight average of the four rounded area scores, rounded half up. Suggestions are tag rules on answers, ranked weakest area first, 2–3 per result, each quoting the answers that triggered it. The details are in [docs/mvp-plan.md](docs/mvp-plan.md#quiz-content-to-design-first).

The scoring is a made-up model, as the brief allows, and has trade-offs I chose knowingly:

- **Equal area weights.** There is no evidence in the quiz that one area matters more, and equal weights are easy to explain.
- **A short path is scored on fewer answers.** Someone who does not train answers only one training question ("None", 1 of 3 points), so their training score is always 33. That is on purpose for a recovery quiz: no exercise at all is a habit worth a suggestion. Training 6+ times a week also scores 0 on that question, because it is the volume most likely to outrun recovery.
- **Changing any of this needs a new scoring version.** That happened once: v2 asks about soreness only of people who train (v1 asked everyone about soreness "after training") and adds a mood question. A session still open under v1 is told its result is no longer available and starts over; it is never re-scored with v2.

### Rate limiting

Three layers, none of which needs the API to know who is calling:

- **Throttles on the HTTP API**: 20 requests per second overall, and tighter limits on the routes that write. A flood gets a 429 from API Gateway before it costs a Lambda run or a write. These limits are shared by every client: they cap cost, not fairness, so without the WAF rule below one client flooding the API makes everyone wait (the page says "too many requests", not "no connection").
- **No way around CloudFront.** CloudFront adds a secret `X-Origin-Verify` header, and the function answers 403 to anything without it. The secret is generated at deploy time and never stored in the repository.
- **Per-client limits at the edge, optional.** Only the edge sees the client's address, so a per-IP limit is an AWS WAF rule (`waf.yaml`). It is off by default because it bills monthly.

### Privacy

No account, no name, no e-mail, no age. The API never reads the client's address, user agent or cookies (a source scan fails if it starts to), the session ID stays out of logs, and the HTTP API has no access logs because paths carry session IDs. The optional WAF keeps no sampled requests, for the same reason.

### Smaller decisions

- **Two languages, one result.** English and Slovenian, chosen on the start screen and stored with the session, never taken from `Accept-Language` (the API reads no client headers). Results are computed in English and only their texts are swapped, so the language can never change a score. To switch language mid-quiz, Start again.
- **Sharing stays in the browser.** Share, Copy and Print (to PDF) hand over a text summary. There is no share link: the session ID can still change answers, so a link would need a second, read-only ID.
- **A small frontend.** Plain HTML, CSS and ES modules with no build step or npm packages; the state lives in a DOM-free module tested with Node against the real Go API, and the layout in a headless browser at 360 px.
- **Ready for a mobile app.** The API is JSON with the session ID in the path, with no cookies or browser-only parts, so a React Native or Flutter app could use it as it is through the same CloudFront URL, keeping the ID in secure storage. The rules stay in Go, so web and app can never disagree on a score.

### What would change for real health data (HIPAA)

This quiz deliberately collects no personal data: anonymous answers, deleted after 24 hours. If it stored protected health information (PHI) tied to a person, the setup would change:

- **Business Associate Addendum (BAA)** with AWS, and only HIPAA-eligible services in the PHI path (Lambda, API Gateway, DynamoDB, S3, CloudFront, KMS and CloudWatch are eligible).
- **Encryption with customer-managed KMS keys** for the table, the bucket and the logs, with key rotation and key policies that limit who can decrypt; TLS 1.2 or newer on every hop, with a custom domain and a viewer security policy that refuses older versions (today CloudFront redirects to HTTPS and talks TLS 1.2 to the API, but the default `*.cloudfront.net` certificate still accepts older clients).
- **Audit trail:** CloudTrail (including DynamoDB data events) for who accessed what and when, CloudFront and API access logs with PHI-free fields, kept for the required retention period in a locked bucket.
- **Authentication and consent:** real user accounts (e.g. Amazon Cognito with MFA), explicit consent before collecting data, and per-user authorization on every request instead of a bearer session ID.
- **Least-privilege access:** IAM roles per function (as now), no human access to production data without break-glass procedures, VPC endpoints where the services run in a VPC.
- **Retention, deletion and backup:** a written retention policy instead of a fixed TTL, a way for users to export and delete their data, and point-in-time recovery for the table.
- **No PHI in logs or URLs:** IDs only, structured logs reviewed for leaks; WAF and rate limiting in front of the API.
- **Process:** a risk assessment, incident response and breach notification plans, and regular reviews, which HIPAA requires beyond the technical controls.

## Unfinished parts

**Required by the brief: nothing is unfinished.** Every requirement is done, tested and deployed; the table in [Scope](#scope-the-brief-and-beyond) says where to check each one. The HIPAA part is notes, as the brief asks, not an implementation: [What would change for real health data](#what-would-change-for-real-health-data-hipaa) describes it, and none of it is built, because the quiz stores no health data tied to a person.

**Not required, and only partly done:**

- **Per-client rate limit: built, not deployed.** `waf.yaml` and `scripts/deploy-waf.sh` are ready and tested against the template, but the live demo runs without the WAF to keep its idle cost near zero. Without it, the API's throttles cap cost for everyone together, not per client (see [Rate limiting](#rate-limiting)).
- **Continuous deployment: only the testing half.** [GitHub Actions](.github/workflows/test.yml) runs every check on each push, DynamoDB Local included, but deploying is still `scripts/deploy.sh` by hand, so no AWS credentials live in CI.

**Not required, and not started:** a custom domain (which would also allow a TLS policy that refuses old clients), alarms and dashboards.

## Deviations from the required tech

None: a Go backend on AWS Lambda behind API Gateway, DynamoDB for storage (see [Why DynamoDB](#why-dynamodb)), and infrastructure as code with AWS SAM (`template.yaml`).

One change from the original plan, not from the brief: the plan had the frontend call the API on its own domain with CORS. CloudFront now routes `/sessions*` to the API instead, so the page and the API share one origin, with no CORS and no API URL baked into the frontend.

## Time spent

About 8 hours over two afternoons, plus a short docs pass on a third morning, measured from the commit timestamps (`git log --date=iso`), which leave out the reading and planning before each day's first commit:

- **18 December 2026, about 4 hours** (first commit 15:45, last 19:56): everything the brief asks for, US-01..US-17, deployed and linked above.
- **19 December 2026, about 4 hours** (first commit 15:21, last 19:27): the stories beyond the brief, US-18..US-21 (see [Scope](#scope-the-brief-and-beyond)), and a review pass over the README and code.
- **20 December 2026, under an hour:** documentation only (a deploy troubleshooting note, and this README brought up to date).

## How I used AI

The brief allows AI tools; I built this with Claude Code, and that is why there are far more lines of tests (about 16,000) than of code (about 4,700 of Go and JavaScript). The workflow:

1. **Plan before code.** The brief became user stories with acceptance criteria ([docs/user-stories.md](docs/user-stories.md)) and a build order ([docs/mvp-plan.md](docs/mvp-plan.md)), before the first line of Go.
2. **One acceptance test per criterion.** Each story has a `usNN_acceptance_test.go` with one test per criterion, against the real question bank, so "done" means a test says so, not that the code looks right.
3. **Rules the AI cannot quietly break.** [`CLAUDE.md`](CLAUDE.md) holds the project's rules, and the important ones are tests too: the quiz core may import only an allowlist and never iterates a map (determinism); golden files fail on any change to a result; the README, the SAM template and the code are checked against each other; a secret scan runs over the whole history.
4. **Small steps.** A branch per story with small commits, squashed into one commit on `main` once `go vet`, `gofmt` and every test pass.

The design decisions in [Key decisions](#key-decisions) are mine to defend: the server replaying answers instead of storing the current question, the compare-and-set write for double submits, one origin through CloudFront, and DynamoDB over PostgreSQL.

## Maintenance

For working on the project and running the live stack. Nothing here is needed to review it.

### Code layout

| Path | What it holds |
|---|---|
| `internal/quiz/` | The domain core, standard library only: questions, branching, validation, scoring, suggestions, scoring versions and golden files |
| `internal/session/` | Anonymous sessions: the `Store` interface, an in-memory store and the `Service` (start, load, answer with compare-and-set, result) |
| `internal/session/storetest/` | The contract every `Store` must pass |
| `internal/session/dynamo/` | The DynamoDB `Store` (AWS SDK v2) |
| `internal/api/` | HTTP transport: strict request decoding, error codes, the `net/http` handler |
| `internal/frontend/` | Serves `web/` and the API on one origin; the frontend's tests (Node and headless browser) |
| `internal/repocheck/` | Repository checks: `.gitignore`, secret scan over the files and the whole history |
| `internal/readmecheck/` | Checks that this README stays in step with the code |
| `cmd/api/` | The Lambda entry point and API Gateway adapter; tests that keep `template.yaml` in step with the code |
| `cmd/dev/` | The local dev server |
| `web/` | The static frontend: plain ES modules, no build step |
| `template.yaml` | The SAM stack |
| `scripts/` | `deploy.sh`, `smoke.sh`, `secret-scan.sh` |

### Tests in detail

Some tests need tools that a plain Go setup may not have. They skip without them, and an environment variable turns the skip into a failure:

| Tests | Need | Make a missing tool fail |
|---|---|---|
| Frontend JavaScript tests (`internal/frontend/js/*.test.js`, Node's built-in runner) | Node.js 20.10 or newer | `REQUIRE_NODE=1` |
| Layout on a 360 px screen | Chrome, Chromium or Edge (on `PATH`, in the usual install folders, or `CHROME=<path>`) | `REQUIRE_BROWSER=1` |
| Repository checks and secret scan | git | `REQUIRE_GIT=1` |
| DynamoDB store against DynamoDB Local | Docker | runs only with `DYNAMODB_ENDPOINT` set |
| The live demo | network access to the deployed stack, and a browser | runs only with `LIVE_DEMO=1` |

The full frontend run, before finishing frontend work:

```
REQUIRE_NODE=1 REQUIRE_BROWSER=1 go test ./internal/frontend -count=1
```

The DynamoDB store against DynamoDB Local (each subtest creates and deletes its own table):

```
docker run --rm -d --name rq-dynamodb-local -p 8000:8000 amazon/dynamodb-local
DYNAMODB_ENDPOINT=http://localhost:8000 go test ./internal/session/dynamo -count=1
docker stop rq-dynamodb-local
```

The live demo, after every redeploy (compares every file in `web/` with what the site serves, then takes whole quizzes at 360 px against the live API):

```
LIVE_DEMO=1 REQUIRE_BROWSER=1 go test ./internal/frontend -run TestUS17 -count=1
```

The commands are for Bash (Git Bash on Windows). In PowerShell set a variable first, e.g. `$env:DYNAMODB_ENDPOINT = 'http://localhost:8000'`.

### Deploy to AWS

You need the [AWS SAM CLI](https://docs.aws.amazon.com/serverless-application-model/latest/developerguide/install-sam-cli.html), the AWS CLI with a signed-in profile, Go and Bash (Git Bash on Windows). The Region and credentials come from your AWS CLI profile (`AWS_PROFILE=…`, `AWS_REGION=…`); nothing account-specific is in the repository.

```
scripts/deploy.sh
```

It runs `sam build` and `sam deploy --resolve-s3`, uploads `web/` to the site bucket, invalidates the CloudFront cache and prints the site URL and the API's own URL. On the first deploy it also generates the secret CloudFront sends the API (see [Rate limiting](#rate-limiting)). The default stack name is `recovery-quiz`; `scripts/deploy.sh <stack-name>` picks another. Then check the deployed stack end to end, including that calling the API directly is refused:

```
scripts/smoke.sh https://<id>.cloudfront.net https://<api-id>.execute-api.<region>.amazonaws.com
```

The optional per-client rate limit is an AWS WAF web ACL in its own stack, `waf.yaml`, which AWS requires in us-east-1 for CloudFront. It bills monthly (about $5 for the web ACL, $1 for the rule, plus requests), so it is not deployed by default:

```
scripts/deploy-waf.sh
WEB_ACL_ARN=<the printed ARN> scripts/deploy.sh
```

Before pushing, run the secret scan (the repository checks, plus gitleaks if it is installed):

```
scripts/secret-scan.sh
```

#### Template parameters

The template takes only parameters with defaults, never account IDs or keys:

| Parameter | Default | What it sets |
|---|---|---|
| `PriceClass` | `PriceClass_100` | CloudFront edge locations (the cheapest set) |
| `ApiThrottleRate` | `20` | Steady requests per second the HTTP API accepts, a cost guard |
| `ApiThrottleBurst` | `40` | Burst the HTTP API accepts |
| `CreateSessionThrottleRate` | `2` | Steady requests per second on `POST /sessions`, which creates an item |
| `CreateSessionThrottleBurst` | `5` | Burst on `POST /sessions` |
| `AnswerThrottleRate` | `10` | Steady requests per second on posting an answer, and separately on changing one |
| `AnswerThrottleBurst` | `20` | Burst on answers, and on changes |
| `OriginSecret` | required | The value CloudFront sends the API in `X-Origin-Verify` (`NoEcho`, 64 hex characters); `scripts/deploy.sh` generates it on the first deploy and SAM keeps it after. No default, so a deploy without one fails rather than fall back to a guessable value |
| `WebAclArn` | `""` | An AWS WAF web ACL for the distribution (`waf.yaml`); empty for none |
| `LogRetentionDays` | `14` | How long the Lambda's logs are kept |

Pass them with `sam deploy --parameter-overrides`. Nothing in the stack bills by the hour (Lambda, HTTP API, on-demand DynamoDB, S3, CloudFront), so an idle stack costs close to nothing. To remove it, empty the web bucket (`WebBucketName` in the stack outputs), then:

```
sam delete --stack-name recovery-quiz
```
