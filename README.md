# Recovery Quiz

A short web quiz on training and recovery. In 2–3 minutes an anonymous user answers 8–11 questions about sleep, training, wellbeing and stress, and gets an overall score from 0 to 100, a score for each area and 2–3 suggestions, each showing which answers led to it.

The backend is Go, running serverless on AWS (Lambda behind an API Gateway HTTP API, sessions in DynamoDB), deployed with AWS SAM. The frontend is a static page on S3 behind CloudFront.

> The quiz gives general information about habits only. It does not replace a doctor's advice, and it stores no personal data.

**Contents:** [Demo](#demo) · [Run it locally](#run-it-locally) · [Deploy to AWS](#deploy-to-aws) · [Architecture](#architecture) · [API](#api) · [Key decisions](#key-decisions) · [Unfinished parts](#unfinished-parts) · [Deviations from the required tech](#deviations-from-the-required-tech)

Planning documents: [docs/README.md](docs/README.md) (scope and personas), [docs/user-stories.md](docs/user-stories.md) (US-01..US-21 with acceptance criteria, ticked when done), [docs/mvp-plan.md](docs/mvp-plan.md) (architecture, API, data model, scoring rules, build order) and [docs/post-mvp-plan.md](docs/post-mvp-plan.md) (the order of the Later stories).

## Demo

**Live:** [https://d2agid1w5wqfvd.cloudfront.net](https://d2agid1w5wqfvd.cloudfront.net)

The `recovery-quiz` stack in eu-north-1, deployed from this repository with `scripts/deploy.sh` (see [Deploy to AWS](#deploy-to-aws)). It is made for a phone: open it on one, or in a desktop browser's device toolbar at 360 px wide. A run takes 2–3 minutes and needs no account; the session behind it holds only the answers and is deleted after 24 hours. The result screen shows the total and its label, a bar per area and 2–3 suggestions, each with the answers that led to it.

After every redeploy, `scripts/smoke.sh <SiteUrl>` checks the stack, and the US-17 tests check that the demo still works and shows this commit:

```
LIVE_DEMO=1 REQUIRE_BROWSER=1 go test ./internal/frontend -run TestUS17 -count=1
```

They compare every file in `web/` with what the site serves, then take three whole quizzes on a 360 px screen in a headless browser against the live API. `DEMO_URL=<SiteUrl>` points them at another stack. Without `LIVE_DEMO` they only check this link, so `go test ./...` stays offline.

## Run it locally

You need **Go 1.26** or newer. Nothing else is needed to run the quiz: there is no npm, no build step and no database to install.

```
go run ./cmd/dev
```

Open http://127.0.0.1:8080. The dev server serves the frontend from `web/` and the API over an in-memory session store, on one origin, the way CloudFront routes them in AWS. A restart forgets every session. `-addr` changes the address and `-web` the frontend folder.

### Tests

```
go test ./... -count=1
go vet ./...
gofmt -l .
```

Some tests need tools that a plain Go setup may not have. They skip without them, and an environment variable turns the skip into a failure:

| Tests | Need | Make a missing tool fail |
|---|---|---|
| Frontend JavaScript tests (`internal/frontend/js/*.test.js`, Node's built-in runner) | Node.js 20.10 or newer | `REQUIRE_NODE=1` |
| Layout on a 360 px screen (US-05) | Chrome, Chromium or Edge (on `PATH`, in the usual install folders, or `CHROME=<path>`) | `REQUIRE_BROWSER=1` |
| Repository checks and secret scan (US-17) | git | `REQUIRE_GIT=1` |
| DynamoDB store against DynamoDB Local | Docker | runs only with `DYNAMODB_ENDPOINT` set |
| The live demo (US-17) | network access to the deployed stack, and a browser | runs only with `LIVE_DEMO=1` |

The full frontend run:

```
REQUIRE_NODE=1 REQUIRE_BROWSER=1 go test ./internal/frontend -count=1
```

The DynamoDB store against DynamoDB Local (each subtest creates and deletes its own table):

```
docker run --rm -d --name rq-dynamodb-local -p 8000:8000 amazon/dynamodb-local
DYNAMODB_ENDPOINT=http://localhost:8000 go test ./internal/session/dynamo -count=1
docker stop rq-dynamodb-local
```

The commands are for Bash (Git Bash on Windows). In PowerShell set a variable first, e.g. `$env:DYNAMODB_ENDPOINT = 'http://localhost:8000'`.

## Deploy to AWS

You need the [AWS SAM CLI](https://docs.aws.amazon.com/serverless-application-model/latest/developerguide/install-sam-cli.html), the AWS CLI with a signed-in profile, Go and Bash (Git Bash on Windows). The Region and credentials come from your AWS CLI profile (`AWS_PROFILE=…`, `AWS_REGION=…`); nothing account-specific is in the repository.

```
scripts/deploy.sh
```

It runs `sam build` and `sam deploy --resolve-s3` (SAM keeps the build artifacts in its own managed bucket), uploads `web/` to the site bucket, invalidates the CloudFront cache and prints the site URL and the API's own URL. On the first deploy it also generates the value CloudFront sends the API to prove a request came through it (see [Rate limiting](#rate-limiting)); later deploys keep it, and `ROTATE_ORIGIN_SECRET=1 scripts/deploy.sh` makes a new one. The default stack name is `recovery-quiz`; `scripts/deploy.sh <stack-name>` picks another. Then check the deployed stack end to end (page served, a session created and read back from DynamoDB, a 404 for an unknown session, and, given the `ApiUrl` output, that calling the API directly is refused with a 403):

```
scripts/smoke.sh https://<id>.cloudfront.net https://<api-id>.execute-api.<region>.amazonaws.com
```

The optional per-client rate limit is an AWS WAF web ACL in its own stack, `waf.yaml`, which AWS requires in us-east-1 for CloudFront. It bills monthly (about $5 for the web ACL, $1 for the rule, plus requests), so it is not deployed by default:

```
scripts/deploy-waf.sh
WEB_ACL_ARN=<the printed ARN> scripts/deploy.sh
```

`WEB_ACL_ARN= scripts/deploy.sh` detaches it again; then delete the `recovery-quiz-waf` stack in us-east-1.

Before pushing, run the secret scan (the US-17 repository checks, plus gitleaks if it is installed):

```
scripts/secret-scan.sh
```

The template takes only parameters with defaults, never account IDs or keys (`OriginSecret`'s value is generated at deploy time and never stored in the repository):

| Parameter | Default | What it sets |
|---|---|---|
| `PriceClass` | `PriceClass_100` | CloudFront edge locations (the cheapest set) |
| `ApiThrottleRate` | `20` | Steady requests per second the HTTP API accepts, a cost guard |
| `ApiThrottleBurst` | `40` | Burst the HTTP API accepts |
| `CreateSessionThrottleRate` | `2` | Steady requests per second on `POST /sessions`, which creates an item |
| `CreateSessionThrottleBurst` | `5` | Burst on `POST /sessions` |
| `AnswerThrottleRate` | `10` | Steady requests per second on `POST /sessions/{id}/answers`, and separately on `PUT /sessions/{id}/answers/{questionId}` (changing an answer) |
| `AnswerThrottleBurst` | `20` | Burst on answers, and on changes |
| `OriginSecret` | `""` | The value CloudFront sends the API in `X-Origin-Verify`, 64 hex characters (`NoEcho`); `scripts/deploy.sh` generates it. Empty falls back to the stack ID's random part |
| `WebAclArn` | `""` | An AWS WAF web ACL for the distribution (`waf.yaml`); empty for none |
| `LogRetentionDays` | `14` | How long the Lambda's logs are kept |

Pass them with `sam deploy --parameter-overrides`. Nothing in the stack bills by the hour (Lambda, HTTP API, on-demand DynamoDB, S3, CloudFront), so an idle stack costs close to nothing. To remove it, empty the web bucket (`WebBucketName` in the stack outputs), then:

```
sam delete --stack-name recovery-quiz
```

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
- **One Lambda, one router.** The HTTP API's `$default` route sends everything to the function; the two routes that write are declared as well, only so they can have their own throttles. The Go `net/http` router in the Lambda decides everything, so the same handler runs locally (`cmd/dev`) and in AWS (`cmd/api`, through a small API Gateway v2 adapter).
- **The question bank and the scoring rules are compiled into the binary.** DynamoDB holds only each session's answers.

### A request, step by step

1. **Start:** `POST /sessions` creates a session: a random UUID, an empty answer list, the scoring version (`v1`), the language chosen on the start screen (`en` or `sl`), a version number for locking and an expiry 24 hours ahead. The response is the first question, in that language. The browser keeps only the session ID, in `localStorage`.
2. **Answer:** `POST /sessions/{id}/answers` with `{questionId, value}`. The Lambda reads the session, replays its answers through the quiz rules to find the current question, checks the answer, and stores the new answer list with a conditional `UpdateItem` on the version it read. The response is the next question, which may be a follow-up that only some answers unlock.
3. **Refresh:** on load the page sends `GET /sessions/{id}` with the kept ID and continues at the server's current question, or shows the result.
4. **Back and change:** every step names the answered question before it (`back`). `GET /sessions/{id}/answers/{questionId}` shows it again with the answer given; `PUT` on the same path with `{value}` changes it. The branching is decided again: answers to follow-ups that no longer apply are dropped, a follow-up that now applies is asked next, and a finished quiz is unfinished until it is answered. The write is the same conditional `UpdateItem`, and changing an answer to the value it has stores nothing. A different value through `POST /answers` is still `409 answer_conflict`: changing is always its own request.
5. **Result:** `GET /sessions/{id}/result` recomputes the scores and suggestions from the stored answers, with the session's scoring version.

### Code layout

| Path | What it holds |
|---|---|
| `internal/quiz/` | The domain core, standard library only: questions, branching, validation, scoring, suggestions, scoring versions and golden files |
| `internal/session/` | Anonymous sessions: the `Store` interface, an in-memory store and the `Service` (start, load, answer with compare-and-set, result) |
| `internal/session/storetest/` | The contract every `Store` must pass |
| `internal/session/dynamo/` | The DynamoDB `Store` (AWS SDK v2) |
| `internal/api/` | HTTP transport: strict request decoding, error codes, the `net/http` handler |
| `internal/frontend/` | Serves `web/` and the API on one origin; the frontend's tests (Node and headless browser) |
| `internal/repocheck/` | Repository checks: `.gitignore`, secret scan over the files and the whole history (US-17) |
| `internal/readmecheck/` | Checks that this README stays in step with the code (US-16) |
| `cmd/api/` | The Lambda entry point and API Gateway adapter; tests that keep `template.yaml` in step with the code |
| `cmd/dev/` | The local dev server |
| `web/` | The static frontend: plain ES modules, no build step |
| `template.yaml` | The SAM stack |
| `scripts/` | `deploy.sh`, `smoke.sh`, `secret-scan.sh` |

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

### Two languages, one result

The quiz is in English and Slovenian (the brief is Slovenian). The language is chosen on the start screen and sent once, in `POST /sessions`; it is stored with the session, so a reload stays in it. It is never taken from `Accept-Language`: the API reads no client headers (US-09), and an explicit choice can be tested. The Slovenian texts sit next to the English ones in `internal/quiz/content.go`, and are still only in Go. Scores and suggestions are computed exactly as before, then only their texts are swapped, so the language can never change a result, and v1's golden files did not change. The page's own texts are in `web/i18n.js`; the medical disclaimer stays static in `index.html`, once per language, and CSS shows the one in the page's language.

### Sharing stays in the browser

A result is shared or saved without the server (US-19): the result screen copies a short text summary (total, areas, suggestions and the medical note, in the session's language) or hands it to the device's share sheet, and Print saves the page as a PDF with a print layout. No share link: a link would need a second, read-only ID (the session ID can still change answers, US-18), its own route, expiry and a decision on how long anonymous results are kept. Nothing new is stored or sent, and the session ID never leaves the page.

### Derived state is never stored

A session stores only its answers in order, the scoring version, its language, the lock version and the expiry. The current question, whether the quiz is finished and the result are recomputed from the answers on every request, so they can never disagree with them.

### Repeatable results

Scoring is deterministic: no randomness, no clock, no map iteration order (a test checks the domain package's imports and code). Each session keeps the scoring version it started with, and golden files freeze version `v1`'s rules and the exact results of 630 answer sets. Any change that could alter a result fails those tests and needs a new scoring version, so old sessions are never silently re-scored.

### Scoring in short

An area's score is the points earned over the most points possible on the questions the user was actually asked, as 0–100. The total is the equal-weight average of the four rounded area scores, rounded half up. Suggestions are tag rules on answers, ranked weakest area first, 2–3 per result, each quoting the answers that triggered it. The details are in [docs/mvp-plan.md](docs/mvp-plan.md#quiz-content-to-design-first).

### Rate limiting

Three layers, each where it can work without the API knowing who is calling (US-21):

- **Throttles on the HTTP API**, across all clients: 20 requests per second overall (burst 40), and tighter limits on the routes that write, 2 per second on `POST /sessions` (each creates a DynamoDB item) and 10 each on answers and on changed answers. A flood is refused by API Gateway with a 429 before it costs a Lambda run or a write. A test requires a throttle on every write route the router has.
- **No way around CloudFront.** The `execute-api` URL is public, so CloudFront adds a secret `X-Origin-Verify` header to API requests and the function answers 403 to anything without it, before it touches the store. The value is generated by `scripts/deploy.sh`, passed as a `NoEcho` parameter and never written into the repository; the secret scan has a rule for it.
- **Per-client limits at the edge, optional.** Only the edge sees the client's address, and the API must never read it (US-09). So a per-IP limit is an AWS WAF rate-based rule on the distribution (`waf.yaml`), not code. It is off by default because it is the only part of the stack that bills monthly.

Reserved concurrency would cap the Lambda's cost too, but the project's concurrency limit is 10, and AWS keeps 10 unreserved, so none can be reserved.

### Privacy

No account, no name, no e-mail, no age. The API never reads the client's address, user agent or cookies (a source scan fails if it starts to), the session ID stays out of logs, and the HTTP API has no access logs because paths carry session IDs. The optional WAF keeps no sampled requests, for the same reason.

### A small frontend

Plain HTML, CSS and ES modules with no build step or npm packages, so the deploy uploads the `web/` folder as it is. The state lives in a DOM-free module that Node's built-in test runner tests against the real Go API; the layout is checked in a headless browser at 360 px.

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

- **The per-client rate limit is built but not deployed:** `waf.yaml` is ready, but the live demo runs without it to keep its idle cost near zero.
- **Not planned for the MVP:** a CI/CD pipeline (tests and `scripts/deploy.sh` run by hand), a custom domain, alarms and dashboards.

## Deviations from the required tech

None. The brief asks for a Go backend on AWS Lambda with API Gateway or a Lambda Function URL, storage of my choice, and infrastructure as code. This project uses:

| Requirement | Used |
|---|---|
| Backend in Go | Go 1.26, `provided.al2023` runtime on arm64 |
| AWS Lambda + API Gateway | One Lambda behind an API Gateway HTTP API |
| Storage, with a reason | DynamoDB (see [Why DynamoDB](#why-dynamodb)) |
| Infrastructure as code | AWS SAM (`template.yaml`) |
| Logic on the server | Question choice, answer validation and repeatable scoring all in Go |
| Frontend, simple, works on a phone | Static HTML/CSS/JS on S3 + CloudFront, mobile first |

One change from the original plan, not from the brief: the plan had the frontend call the API on its own domain with CORS. CloudFront now routes `/sessions*` to the API instead, so the page and the API share one origin: no CORS, no API URL baked into the frontend, and no circular reference between the API's allowed origin and the CloudFront domain.

## Time spent

About 4 hours, on 18 December 2026. This is measured from the commit history: the first commit was at 15:45 and the last at 19:51 (27 commits, no gap longer than 45 minutes). It leaves out the time before the first commit, spent reading the brief and drafting the plan.
