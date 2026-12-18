# Recovery Quiz

A short web quiz on training and recovery. In 2–3 minutes an anonymous user answers 8–11 questions about sleep, training, wellbeing and stress, and gets an overall score from 0 to 100, a score for each area and 2–3 suggestions, each showing which answers led to it.

The backend is Go, running serverless on AWS (Lambda behind an API Gateway HTTP API, sessions in DynamoDB), deployed with AWS SAM. The frontend is a static page on S3 behind CloudFront.

> The quiz gives general information about habits only. It does not replace a doctor's advice, and it stores no personal data.

**Contents:** [Demo](#demo) · [Run it locally](#run-it-locally) · [Deploy to AWS](#deploy-to-aws) · [Architecture](#architecture) · [API](#api) · [Key decisions](#key-decisions) · [Unfinished parts](#unfinished-parts) · [Deviations from the required tech](#deviations-from-the-required-tech)

Planning documents: [docs/README.md](docs/README.md) (scope and personas), [docs/user-stories.md](docs/user-stories.md) (US-01..US-21 with acceptance criteria, ticked when done) and [docs/mvp-plan.md](docs/mvp-plan.md) (architecture, API, data model, scoring rules, build order).

## Demo

**Live:** [https://d2agid1w5wqfvd.cloudfront.net](https://d2agid1w5wqfvd.cloudfront.net)

The `recovery-quiz` stack in eu-north-1, deployed from this repository with `scripts/deploy.sh` (see [Deploy to AWS](#deploy-to-aws)). It is made for a phone: open it on one, or in a desktop browser's device toolbar at 360 px wide. A run takes 2–3 minutes and needs no account; the session behind it holds only the answers and is deleted after 24 hours. Until US-07 and US-08 are built, the result screen shows the total score and its label (the API already returns the area scores and suggestions, see [Unfinished parts](#unfinished-parts)).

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

It runs `sam build` and `sam deploy --resolve-s3` (SAM keeps the build artifacts in its own managed bucket), uploads `web/` to the site bucket, invalidates the CloudFront cache and prints the site URL. The default stack name is `recovery-quiz`; `scripts/deploy.sh <stack-name>` picks another. Then check the deployed stack end to end (page served, a session created and read back from DynamoDB, a 404 for an unknown session):

```
scripts/smoke.sh https://<id>.cloudfront.net
```

Before pushing, run the secret scan (the US-17 repository checks, plus gitleaks if it is installed):

```
scripts/secret-scan.sh
```

The template takes only parameters with defaults, never account IDs or keys:

| Parameter | Default | What it sets |
|---|---|---|
| `PriceClass` | `PriceClass_100` | CloudFront edge locations (the cheapest set) |
| `ApiThrottleRate` | `20` | Steady requests per second the HTTP API accepts, a cost guard |
| `ApiThrottleBurst` | `40` | Burst the HTTP API accepts |
| `LogRetentionDays` | `14` | How long the Lambda's logs are kept |

Pass them with `sam deploy --parameter-overrides`. Nothing in the stack bills by the hour (Lambda, HTTP API, on-demand DynamoDB, S3, CloudFront), so an idle stack costs close to nothing. To remove it, empty the web bucket (`WebBucketName` in the stack outputs), then:

```
sam delete --stack-name recovery-quiz
```

## Architecture

```mermaid
flowchart LR
    browser["Browser (phone)"] -- HTTPS --> cf["CloudFront"]
    cf -- "/* static files" --> oac["Origin Access Control"]
    oac --> s3["S3 bucket, private: web/"]
    cf -- "/sessions*" --> apigw["API Gateway HTTP API (throttled)"]
    apigw -- "$default route" --> lambda["Lambda: Go, arm64, provided.al2023"]
    lambda -- "GetItem, PutItem, conditional UpdateItem" --> ddb[("DynamoDB sessions table, on-demand, TTL 24 h")]
    lambda -. "5xx causes, never session IDs" .-> logs["CloudWatch Logs, 14 days"]
```

- **One origin.** CloudFront serves the static files from a private S3 bucket (read through Origin Access Control) and sends every `/sessions*` request to the HTTP API. The page calls the API with relative URLs, so there is no CORS and no API URL to inject at build time.
- **One Lambda, one router.** The HTTP API has only the `$default` route; the Go `net/http` router in the Lambda decides everything, so the same handler runs locally (`cmd/dev`) and in AWS (`cmd/api`, through a small API Gateway v2 adapter).
- **The question bank and the scoring rules are compiled into the binary.** DynamoDB holds only each session's answers.

### A request, step by step

1. **Start:** `POST /sessions` creates a session: a random UUID, an empty answer list, the scoring version (`v1`), a version number for locking and an expiry 24 hours ahead. The response is the first question. The browser keeps only the session ID, in `localStorage`.
2. **Answer:** `POST /sessions/{id}/answers` with `{questionId, value}`. The Lambda reads the session, replays its answers through the quiz rules to find the current question, checks the answer, and stores the new answer list with a conditional `UpdateItem` on the version it read. The response is the next question, which may be a follow-up that only some answers unlock.
3. **Refresh:** on load the page sends `GET /sessions/{id}` with the kept ID and continues at the server's current question, or shows the result.
4. **Result:** `GET /sessions/{id}/result` recomputes the scores and suggestions from the stored answers, with the session's scoring version.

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
| `POST` | `/sessions` | `201` a new session and its first question |
| `GET` | `/sessions/{id}` | `200` the current question, or `done: true` |
| `POST` | `/sessions/{id}/answers` | `200` the next question, or `done: true` |
| `GET` | `/sessions/{id}/result` | `200` total, label, area scores, suggestions with their reasons, scoring version |

Every response is JSON with `Cache-Control: no-store`. Errors are `{"error":{"code","message"}}` with a stable `code` (e.g. `invalid_option`, `answer_conflict`, `session_not_found`) and a fixed message that never echoes the input. The full table of codes and bodies is in [docs/mvp-plan.md](docs/mvp-plan.md#api-draft).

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

### Derived state is never stored

A session stores only its answers in order, the scoring version, the lock version and the expiry. The current question, whether the quiz is finished and the result are recomputed from the answers on every request, so they can never disagree with them.

### Repeatable results

Scoring is deterministic: no randomness, no clock, no map iteration order (a test checks the domain package's imports and code). Each session keeps the scoring version it started with, and golden files freeze version `v1`'s rules and the exact results of 630 answer sets. Any change that could alter a result fails those tests and needs a new scoring version, so old sessions are never silently re-scored.

### Scoring in short

An area's score is the points earned over the most points possible on the questions the user was actually asked, as 0–100. The total is the equal-weight average of the four rounded area scores, rounded half up. Suggestions are tag rules on answers, ranked weakest area first, 2–3 per result, each quoting the answers that triggered it. The details are in [docs/mvp-plan.md](docs/mvp-plan.md#quiz-content-to-design-first).

### Privacy

No account, no name, no e-mail, no age. The API never reads the client's address, user agent or cookies (a source scan fails if it starts to), the session ID stays out of logs, and the HTTP API has no access logs because paths carry session IDs.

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

- **The full results screen (US-07, US-08).** The API returns everything (`GET /sessions/{id}/result`: area scores and 2–3 suggestions with their reasons), but the result screen shows only the total and its label. The area bars (US-07) and the suggestion list with "because you answered…" (US-08) are still to build in `web/`.
- **Later stories, out of the MVP:** going back to change an answer (US-18), sharing or saving a result (US-19), Slovenian and English (US-20; the API already sends codes, not texts, for labels and suggestion IDs) and rate limiting beyond the HTTP API's default throttle (US-21, e.g. AWS WAF rate-based rules).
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
