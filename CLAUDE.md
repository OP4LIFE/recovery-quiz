# CLAUDE.md

Recovery Quiz: a web quiz on training and recovery that, in 2–3 minutes, gives an anonymous user an overall score (0–100), a score per area and 2–3 explained suggestions. Backend in Go, serverless on AWS (Lambda + API Gateway HTTP API + DynamoDB, deployed with SAM). Static frontend on S3 + CloudFront.

## Where things are

- `docs/README.md`: overview, MVP scope, personas
- `docs/mvp-plan.md`: stack, architecture, draft API, data model, build order (milestones M1–M6 and the story order within each)
- `docs/post-mvp-plan.md`: the Later stories (US-18..US-21): order US-21 → 18 → 20 → 19, and each one's design decisions
- `docs/user-stories.md`: US-01..US-21 with acceptance criteria. Ticked boxes (`[x]`) are done; update them as part of each story; the summary table's Status (Done / Partly done / Not started) and Progress line follow the boxes (`TestStorySummaryStatus` in `internal/readmecheck`)
- `internal/quiz/`: the domain core (no AWS):
  - `question.go`: `Area`, `Kind`, `Tag`, `Option`, `Condition`, `Question` (`ShowIf` makes it a follow-up), validation. Texts are English with a Slovenian twin next to each (`TextSL`, `TopicSL`, `LabelSL`; rules' `TextSL`)
  - `bank.go`: immutable, validated, ordered `Bank`; a condition may only refer to an earlier question
  - `language.go` (US-20): `Language` (`English` "en", `Slovenian` "sl", `Languages`, `DefaultLanguage`), `ParseLanguage`/`ErrUnknownLanguage`, `TextIn`/`TopicIn`/`LabelIn`, `Bank.LocalizeStep` and `Bank.LocalizeResult`: steps and results are computed in English and only their texts are swapped afterwards, so a language never changes a result
  - `content.go`: the question content (English and Slovenian), tags (`Tag*` constants, `KnownTags`), `MinQuestions`/`MaxQuestions`, `DefaultBank()`
  - `run.go`: `Run`, one user's answers in the order given; `Submit` is the only way forward; `ResumeRun` checks stored answers (known, once, valid option, on the path; a gap only where a change left an open follow-up); `states()`/`plan()` are the one place that decides order and branching; `inBankOrder()` is what results read, so the order answers were given or changed in never matters
  - `change.go` (US-18): `ErrNotAnswered`; `Run.Change` (replace an answered value in place, drop answers now off the path), `Run.Review` (an answered question again, `ClientQuestion.Answer` set), `Run.After` (the step after an answered question: the next answered one via `Review`, else `Step`). `Step.Back` names the answered question before the one shown
  - `step.go`: `Step`/`ClientQuestion`/`ClientOption`, the client view (no points, tags or other questions)
  - `suggest.go`: `Run.Suggestions` (finished runs only): `suggestionRules` (tag rules + one fallback per area, stable IDs), ranking (weakest area, most points lost, rule order), 2–3 results (`MinSuggestions`/`MaxSuggestions`), each with `Because` reasons quoting `Question.Topic: option label`
  - `score.go`: `Run.Score` (finished runs only, else `ErrNotFinished`): area scores against the path's maximum, `TotalFrom` (weighted average, `areaWeights`), `LabelFor` (total → `Label` code via `labelBands`), half-up integer rounding
  - `repeat.go`: `Run.Repeat` (US-12): an answer already given → the step that followed it; another value → `ErrAnswerConflict`; never changes the run
  - `result.go`: `ScoringVersion` (`"v2"`; v1 retired, see `docs/mvp-plan.md`), `Run.Result(version)` (score + suggestions + version, the `GET /result` body); other versions fail with `ErrUnsupportedScoringVersion`
  - `testdata/rules_<v>.golden`, `testdata/results_<v>.golden`: freeze a scoring version (`result_golden_test.go`)

- `internal/session/`: anonymous sessions, standard library only: `Session` (answers, `ScoringVersion`, `Language` (US-20; empty = English, a session from before it), `Version`, `ExpiresAt`), `Store` interface (`Create`, `Get`, `Update` = compare-and-set on `Version`), `ErrNotFound`/`ErrExists`/`ErrConflict`, `NewID`/`ValidID` (UUID v4), `TTL` (24 h), `MemoryStore`, `Service` (`Start`, `Load` = expiry check + `ResumeRun`, `State`, `Answer` = repeat/conflict check + `Submit` + conditional `Update`, retried from a fresh read on `ErrConflict`; `Review` and `Change` (US-18, the same conditional write and retry; keeping a value stores nothing); `Result` with the stored scoring version). `Start(ctx, lang)` takes the language; every `State` (which carries `language`) and the result go through the session's language (`Service.state`, `LocalizeResult`); an unknown stored language is a 500. Current question/done are never stored, always replayed from answers
  - `storetest/`: the `Store` contract; every store runs `storetest.Run`
  - `dynamo/`: the DynamoDB `Store` (optional `language` attribute; conditional create, conditional `UpdateItem` on `version` with `attribute_exists`, consistent reads, strict item decoding). Its DynamoDB Local test runs only with `DYNAMODB_ENDPOINT` set
- `internal/api/`: transport layer, standard library only (no AWS): `DecodeStart` (US-20: no body or `{}` = English, `{"language"}` only, `400 unknown_language`), `DecodeAnswer` (strict body parsing), `ErrorFor` (domain/session error → status, stable `Code*`, fixed message), `SubmitAnswer` (decode + `Run.Submit` + next `Step`), `DecodeChange` (`{value}` only), `Handler` (`net/http`: `POST /sessions`, `GET /sessions/{id}`, `POST /sessions/{id}/answers`, `GET`/`PUT /sessions/{id}/answers/{questionId}` (US-18), `GET /sessions/{id}/result`; JSON, `Cache-Control: no-store`, 5xx causes logged, never sent)
- `cmd/api/`: Lambda entry point (`TABLE_NAME`, `ORIGIN_SECRET`, optional `DYNAMODB_ENDPOINT`; `newHandler` = the API behind `requireOrigin`) and the API Gateway HTTP API v2 ↔ `http.Handler` adapter. `origin.go` (US-21): every request without exactly CloudFront's `X-Origin-Verify` value is `403 forbidden` before the store is touched; an empty secret refuses everything. Build with `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -tags lambda.norpc ./cmd/api`. `template_test.go` parses `template.yaml` and keeps it in step with the code (table key/TTL = `dynamo.KeyAttribute`/`TTLAttribute`, IAM actions = exactly the methods of `dynamo.API`, CloudFront sends every `/sessions*` route to the API, no access logs, private bucket). `us21_acceptance_test.go`: a `RouteSettings` throttle below the stage limit for every write route of the router, each declared as a function event; the origin header on the API origin only, equal to the function's `ORIGIN_SECRET`; `waf.yaml`
- `template.yaml` (US-14): SAM stack. Lambda (`provided.al2023`, arm64, `BuildMethod: go1.x`) on the HTTP API `$default` route; DynamoDB table (on-demand, TTL on `expiresAt`); private S3 bucket + CloudFront with OAC. CloudFront serves `web/` and routes `/sessions*` to the API, so frontend and API share one origin: no CORS, relative API URLs. Parameters only, all with defaults except `OriginSecret`. US-21: route throttles on the write routes (`RouteSettings`, which need the routes declared as function events next to `$default`), `OriginSecret` (`NoEcho`, sent by CloudFront as `X-Origin-Verify` on the API origin; required, no default: `scripts/deploy.sh` generates it), `WebAclArn` (optional WAF on the distribution)
- `waf.yaml` (US-21, optional, bills monthly, not deployed): CloudFront-scoped AWS WAF web ACL, one per-IP rate rule on `/sessions*`, no sampled requests; its own stack in us-east-1 via `scripts/deploy-waf.sh`
- `scripts/deploy.sh`: `sam build` + `sam deploy --resolve-s3` + `aws s3 sync web/` + invalidation (region/credentials from the AWS CLI profile). Generates `OriginSecret` when the stack has none (or `ROTATE_ORIGIN_SECRET=1`), otherwise SAM keeps the previous value; never prints it. `WEB_ACL_ARN` sets `WebAclArn`. `scripts/smoke.sh <SiteUrl> [ApiUrl]`: end-to-end check of a deployed stack; with `ApiUrl`, also that the execute-api URL answers 403
- `web/`: the static frontend, plain ES modules with no build step or npm packages, all files flat in `web/` (`aws s3 sync` uploads the folder as is):
  - `index.html` (screens as `<section>`s, only the start screen visible on load; CSP `default-src 'self'`; the US-09 disclaimer, static and last on the start and result screens, never touched by scripts), `styles.css` (mobile first)
  - `i18n.js` (US-20): `LANGUAGES`, `DEFAULT_LANGUAGE`, `pickLanguage(navigator.languages)`, `STRINGS` (every page text by language and key, same keys in each), `t(language, key, vars)`. Static elements in `index.html` carry `data-i18n="key"` with the English text; the disclaimer instead has a static twin per language (`lang`/`data-lang`, IDs `…-disclaimer` and `…-disclaimer-sl`), and one CSS rule shows the twin matching `<html lang>`
  - `api.js`: `createApi(fetch, base)`, relative `/sessions` paths, every failure an `ApiError` with the API's `code`, `rate_limited` (a 429 from the throttles) or `network_error`; `startSession(language)` (body `{language}` only), `getSession(id)`, `getResult(id)`, `answer(id, questionId, value)`, `getAnswer(id, questionId)` and `change(id, questionId, value)` (US-18) (IDs URL-encoded); `SESSION_NOT_FOUND` and `RESULT_UNAVAILABLE` (a retired scoring version) are the only errors that drop a kept session
  - `storage.js` (US-04): `createSessionStore(() => localStorage)` keeps only the session ID (`SESSION_KEY`, a UUID v4 or nothing); missing or refused storage never throws
  - `app.js`: `createApp({api, render, sessions, language})`, the state (`language` (US-20: the start screen's, then the session's), `screen` = start/resume/question/result, `busy`, `error`, `notice`, `session`, `result`, `answering`) and actions (`setLanguage` (start screen only), `start`, `resume`, `answer`, `restart` (result screen: drops the kept ID, back to the start screen)), no DOM, so Node can test it; a second click while `busy` does nothing. `resume()` runs on load: kept ID → `GET` state → question or result; 404 → start screen with `NOTICE_SESSION_EXPIRED`; any other failure keeps the ID and offers Try again. `answer(value)`: `POST /answers` → next question, or the result after the last; a failure keeps the question with the error (a tap retries); an answer the session is past reloads the state with `NOTICE_QUIZ_MOVED_ON`. `back()` (US-18): `GET` the step's `back` question, shown with `question.answer` set; a tap on such a question is `change` (PUT), not `answer`; `not_answered` resyncs like the other out-of-step codes
  - `main.js`: renders the state with `textContent` only, in its language (`<html lang>`, title, `[data-i18n]`, `#language-switch` buttons with `aria-pressed`; the start screen opens in `pickLanguage(navigator.languages)`), wires the buttons (one click listener on `#options` for every option) and calls `app.resume()` on load; options are rebuilt only when the step changes, the result only when it changes; `#back-button` (question screen) and `#change-button` (result screen) call `app.back()`, the answer given is marked with `aria-pressed`
  - `share.js` (US-19): client-only sharing. `summaryText(result, language)` (from `resultView`, computing nothing: total, areas, suggestions, the "not medical advice" line `shareNote`), `shareData` (title and text only, never a URL), `canShare`/`canCopy(navigator)`, `shareSummary` (Web Share API; a closed sheet is `CANCELLED`, a missing or failing one falls back to copy) and `copySummary`. Imports only `i18n.js` and `result.js`: no request, no session ID. `main.js` shows `#share-button` only where `navigator.share` exists, disables `#copy-button` without a clipboard, `#print-button` is `window.print()`; `@media print` in `styles.css` is the print layout (the only media query besides `min-width`)
  - `result.js` (US-06–08): `resultView(result, language)` → what the result screen shows (total, label name, `areas[{area, name, score}]` drawn as `<meter>` bars, `suggestions[{id, text, because[]}]`), in the server's order and computing nothing; `LABELS`, `AREA_NAMES` name the API's codes, per language (`LABELS.sl.good`)
- `internal/frontend/`: `Handler(webDir, api)` serves `web/` and routes `/sessions*` to the API on one origin, as CloudFront does. Tests over `web/` (page structure, IDs used by `main.js` exist, no HTML sinks, US-01 acceptance) and `js/*.test.js` (Node's built-in runner, no npm), run by `TestJavaScript` in `node_test.go` with `API_BASE` pointing at the real Go API for the contract tests. Frontend acceptance criteria are JS tests named `US-NN ACn: …` (e.g. `js/us04.test.js`, page loads over one fake `localStorage`; `js/us11.test.js` and `js/us12.test.js` wrap `fetch` to fail or hold requests), each run from its Go `usNN_acceptance_test.go` test by `runNode(t, site, env, pattern)`, which fails if nothing matched
  - Demo (US-17 AC2): `us17_acceptance_test.go`. Always: `README.md`'s first section, Demo, links one `https://<id>.cloudfront.net` site (the live stack's `SiteUrl`). With `LIVE_DEMO=1` (`DEMO_URL` overrides the link): the live site serves every `web/` file byte for byte, and the US-05 walks run in a 360 px frame against the live API through a local reverse proxy (`withScript` injects the script into whatever page the wrapped handler serves)
  - Back (US-18): `js/us18.test.js` (`US-18 AC5`, against the API) and `us18_acceptance_test.go`; the layout walk goes from the result back to the first question ("back n" screens, the marked answer, the Back button's size) and forward again to the same result
  - Result screen (US-06–08): `js/result.test.js` (made-up results) and `js/results.test.js` (`US-06 AC3`, `US-07 AC2`, `US-08 AC2` against the API), run from `us06/07/08_acceptance_test.go`; US-07/08 also read the result screen from the US-05 browser walks (`resultScreen`)
  - Share and print (US-19): `js/us19.test.js` (`US-19 AC1`/`AC3` against the API, both languages) and `us19_acceptance_test.go` (buttons, the print layout read by the CSS reader, and in the browser walks: the walk stubs `navigator.share`/`clipboard`, taps Share and Copy result on the result, and reports what was handed over and how many requests were made, `layoutShare`). Every new button must be in `TestUS12`'s list (disabled while busy). Never name the disclaimer in a `.js` file (TestUS09); the summary's note is `shareNote`
  - Languages (US-20): `js/us20.test.js` (`US-20 ACn`, whole quizzes in both languages against the API, `i18n.js` completeness, `data-i18n` keys) and `us20_acceptance_test.go` (switch, Slovenian disclaimer, the `[data-lang]` CSS rule, every browser walk in its language with exactly one disclaimer shown)
  - Layout (US-05): `us05_acceptance_test.go` checks `styles.css` (a small CSS reader: mobile-first, min sizes, contrast) and, with a headless Chrome/Edge (`browser_test.go`), runs `testdata/us05_layout.js` in the page inside a 360 px iframe (`framePath`): it clicks through whole quizzes (`layoutPicks`, each in every one of `layoutLanguages`; `&lang=sl` makes the walk tap the language switch first) and reports every screen's boxes, tap targets and font sizes. Every bank question must be reached by some pick
- `README.md` (US-16): run and deploy, the Mermaid architecture diagram, the API table, key decisions (why DynamoDB, HIPAA), unfinished parts, deviations from the required tech
- `internal/readmecheck/` (US-16): tests only, keeping `README.md` true: the dev server's address, Go/Node.js versions, scripts, `go run/test` paths and environment variables it names exist; every `template.yaml` parameter is in its table with its default; every resource type is drawn in the diagram (`drawnAs`), with CloudFront's API path and the function's DynamoDB actions; every Go package is in the code layout table; the API table equals the router's routes; links and anchors resolve; every story with an unticked box or marked Later is named under Unfinished parts; `docs/user-stories.md`'s summary Status column matches its boxes
- `cmd/dev/`: local dev server, `go run ./cmd/dev` → http://127.0.0.1:8080 (frontend + API over a memory store)
- `internal/repocheck/` (US-17): tests only, over the repository itself via git: `.gitignore` covers `mustIgnore`/`mustIgnoreBuild` and keeps `mustKeep`; no tracked file is ignored; a secret scan (`secretRules`: AWS keys, account IDs in ARNs, private keys, tokens, hard-coded credentials; AWS's documentation account IDs such as `123456789012` are allowed) over the files to commit and over every blob, path and message in the history (`forbiddenPath`: `.env*`, `samconfig.*`, keys, `*.pdf`, `.claude/`, `.aws-sam/` …); files over 1 MiB fail. Findings never print the matched text. `scripts/secret-scan.sh` runs them (and gitleaks if installed) before a push

Every story is done: the MVP (US-01..US-17) and the Later stories US-18..US-21.

## Commands

```
go test ./... -count=1
go vet ./...
gofmt -l .        # must print nothing
```

CI: `.github/workflows/test.yml` runs the same three on every push with `REQUIRE_NODE=1 REQUIRE_BROWSER=1 REQUIRE_GIT=1` and a DynamoDB Local service (`DYNAMODB_ENDPOINT`) (no AWS credentials; deploying stays manual).

Module name is `recoveryquiz` (`go 1.26` in `go.mod`, required by the AWS SDK). Third-party code (AWS SDK v2, aws-lambda-go) is allowed only in `internal/session/dynamo` and `cmd/`; `TestCoreHasNoThirdPartyImports` keeps `quiz`, `session`, `storetest` and `api` on the standard library.

### Frontend

`TestJavaScript` runs `node --test` on `internal/frontend/js/*.test.js` and skips when Node.js 20.10+ is missing (`REQUIRE_NODE=1` makes that a failure). The US-05 layout subtests need Chrome, Chromium or Edge (found on `PATH` or in the usual install folders, or `CHROME=<path>`) and skip without one (`REQUIRE_BROWSER=1` makes that a failure). Before finishing frontend work, run `REQUIRE_NODE=1 REQUIRE_BROWSER=1 go test ./internal/frontend -count=1`. Name Go test files so they don't end in a GOOS suffix: `*_js_test.go` only builds for GOOS=js and silently never runs. JavaScript tests must not copy question texts (TestUS10 checks every `.js` file); use made-up questions. Keep `web/` flat: the deploy syncs it and tests glob `web/*`.

### Clean repo (US-17)

`internal/repocheck` runs in `go test ./...` and skips without git (`REQUIRE_GIT=1` makes that a failure). Run `scripts/secret-scan.sh` before every push. A new kind of secret or local file goes into `secretRules` or `forbiddenNames` *and* `.gitignore` (the tests check both agree). Test samples of secrets are assembled at run time (`"AKIA" + …`) so no file holds one; fake account IDs use AWS's documentation ones. If the scan ever finds a real secret in the history, deleting it in a new commit is not enough: rewrite the history (and rotate the key) before pushing.

### Deploy (US-14)

```
scripts/deploy.sh [stack-name]          # default recovery-quiz; prints the SiteUrl
scripts/smoke.sh https://<id>.cloudfront.net
```

Run them in Bash (Git Bash on Windows, where `deploy.sh` falls back to `sam.cmd`). Credentials and Region come from the AWS CLI profile (eu-north-1 here); `--resolve-s3` lets SAM keep its own artifact bucket (`aws-sam-cli-managed-default`), so no bucket name or account ID is ever in the repo. Run AWS CLI commands of your own through the AWS MCP server, not Bash.

If `sam deploy` fails with `CreateChangeSet ... S3 error: Access Denied` (or a change set fails with "The security token included in the request is invalid") while direct S3 reads still work, the AWS session has gone stale: CloudFormation can no longer use it to act for you. Ask the user to run `aws login` in a terminal, then run `scripts/deploy.sh` again. It is not the bucket policy or a spend limit.

**Live stack:** `recovery-quiz` in eu-north-1, deployed in M4 and kept running on purpose; its `SiteUrl` is in the stack outputs. Redeploy with `scripts/deploy.sh` (same stack name) and run `scripts/smoke.sh <SiteUrl> <ApiUrl>` and `LIVE_DEMO=1 REQUIRE_BROWSER=1 go test ./internal/frontend -run TestUS17 -count=1` after; never create a second stack. It is the demo linked in `README.md` (US-17): a `web/` change that is not deployed fails the live demo test, and a new `SiteUrl` must replace the README link. Nothing in it bills hourly (Lambda, HTTP API, on-demand DynamoDB, S3, CloudFront), so idle cost is near zero. Ask before deploying or changing it. To remove it: empty the web bucket, then `sam delete --stack-name recovery-quiz`.

`go test -short` skips the Lambda cross-compile in `TestUS14_DeploysWithSam`. A new DynamoDB call in `internal/session/dynamo` must be added to `dynamo.API` and to the function's policy in `template.yaml` (`TestTemplateFunctionPermissions`). A new API route must start with `/sessions` or get its own CloudFront behavior (`TestTemplateRoutesReachHandler`). A new write route (anything but GET/HEAD) needs a function event and a `RouteSettings` throttle (`TestUS21_AC1_WriteRoutesHaveTighterThrottles`). Never put an `OriginSecret` value in a file: the secret scan has a rule for it. The Lambda concurrency limit here is 10, so reserved concurrency is impossible.

### DynamoDB Local

`go test ./...` skips `TestStoreContractDynamoDBLocal` unless `DYNAMODB_ENDPOINT` is set. Run it after any change to `internal/session/dynamo` or `storetest`, and for any change to the conditional writes (`Store.Update`, `Service.Answer`). It needs Docker running; each subtest creates and deletes its own table, so no setup is needed.

```
docker run --rm -d --name rq-dynamodb-local -p 8000:8000 amazon/dynamodb-local
DYNAMODB_ENDPOINT=http://localhost:8000 go test ./internal/session/dynamo -count=1   # Bash
docker stop rq-dynamodb-local                                                         # --rm removes the container
```

In PowerShell, set the variable first: `$env:DYNAMODB_ENDPOINT = 'http://localhost:8000'`. Stop only the `rq-dynamodb-local` container, never other containers. If port 8000 is taken, map another (`-p 8001:8000`) and change the endpoint to match.

## Rules for the domain code

- **The server decides.** The question bank, branching and scoring live only in Go. Clients see only `Step`; never add points, tags, areas or other questions to the client view. Question texts must not be copied into non-Go files (a test checks this).
- **Deterministic (US-13).** No map iteration order, `time` or `rand` in anything that affects questions, scores or suggestions. Results must be recomputable from stored answers. A test enforces an import allowlist (`allowedImports`) and forbids `range` over maps, goroutines and `select` in `internal/quiz`.
- **Scoring versions are frozen.** Any change that can alter a result (points, tags, labels on options, topics, weights, label bands, suggestion rules or texts, ranking, rounding, branching) fails `TestGoldenRules`/`TestGoldenResults`. Never edit a recorded golden file: bump `ScoringVersion` and run `go test ./internal/quiz -run TestGolden -update` (it refuses to overwrite). Retiring a version removes its golden files.
- **Stored IDs are forever.** Question IDs and option values end up in sessions: never rename or remove a released one; add new ones.
- **Every text in both languages (US-20).** A new question, topic, option label or suggestion rule needs its Slovenian twin (`…SL`), which must pass `forbiddenContentSL`; a new page text needs a key in every language of `web/i18n.js`. Translations are presentation: changing one never needs a new `ScoringVersion`, but changing an English text still does (golden files). The language comes only from `POST /sessions`'s body, never a header.
- **Content limits.** Every path through the quiz has 8–12 questions across sleep, training, wellbeing and stress. Answers are single choice or a scale, never free text. General habits only: no diagnoses, medication, supplements, doses or personal data.
- **Tags are constants.** Suggestion rules refer to `Tag*` constants, so a typo fails to compile. Add new tags to `KnownTags`, and give every tag a rule in `suggestionRules` (a test checks). A new question needs a unique `Topic`. Suggestion IDs are stored-forever like question IDs.
- **Invalid input leaves state unchanged.** Rejected submits must not modify a `Run`.
- **Nothing about the client (US-09).** The API never reads the client's address, user agent, cookies or other identifying headers; `TestUS09_StoresOnlyAnonymousAnswersWithIDAndExpiry` scans `api`, `session`, `dynamo`, `quiz` and `cmd/api` for them.
- **Sessions.** A client-caused session error must not be confused with an internal one: storage failures and stored answers the bank refuses are 500s (wrapped with `%v`, never matching `ErrNotFound` or a quiz error), so a client is never told to start over while its session still exists. Expiry is checked only in `Service.Load`. The session ID is the only key to a session: keep it out of logs. A new `Store` must pass `storetest.Run`.
- **New domain errors need a mapping.** Every exported `Err*` in `internal/quiz` must be listed in `api.rejections` with a 4xx and in `domainErrors` in `errors_test.go` (a test parses the package to enforce this). Error codes are stable; messages are fixed sentences that never echo input.

## Tests

- Table-driven unit tests per file (`*_test.go`).
- `us15_acceptance_test.go` is the regression net for rule changes: hand-worked scores and `us15Paths`, the exact question sequence of every path. A new branch or follow-up must update `us15Paths` on purpose.
- `paths_test.go` has `allPaths`, which walks every distinct path through a bank. Tests over "every run" must use it, so new follow-ups are covered automatically.
- One acceptance test file per story, `usNN_acceptance_test.go`, with one test per acceptance criterion, run against the real `DefaultBank()`. Put it in the package the story is about (US-04's, US-11's and US-12's are in `internal/api`, sharing a small path walker, `walk`, because `allPaths` is internal to `quiz`). When a criterion needs HTTP or the frontend, pin the domain contract now and note what the later milestone must check.

## Git workflow

- One branch per story from `main`: `us-NN`. Make small microcommits there as each piece lands.
- Before finishing: `gofmt -l .` empty, `go vet ./...` and `go test ./... -count=1` pass.
- Squash into one commit on `main`: `git switch main && git merge --squash us-NN`, message `US-NN: <summary>` with a bullet-list body, then `git branch -D us-NN`.
- Write multi-line commit messages with a Bash heredoc (`git commit -F - <<'EOF'`); piping a PowerShell here-string to `git commit -F -` fails.
- The remote is `origin` on GitHub; don't push unless asked, and run `scripts/secret-scan.sh` first.

## README (US-16)

- Keep `README.md` in step in the same change: a new template resource, parameter or route, a new package, script or environment variable, a ticked or newly open story all fail `internal/readmecheck` until the README says so. When a story is finished, also remove it from Unfinished parts.

## Repo hygiene

- Never commit secrets or local config (`.env*`, keys, `samconfig.toml`, `credentials*`, `.claude/`); the repo will be public (US-17), and `internal/repocheck` fails on them. The SAM template takes parameters, never account IDs or keys.
- The assignment brief (`*.pdf`) stays out of the repo.
- Line endings are LF (`.gitattributes`).
- Docs and code are in English; the original brief is Slovenian.

<!-- BEGIN AWS Agent Toolkit rules -->
# AWS Guidance for the new AWS experience

This user has signed up for the new AWS experience. This experience lets you sign into AWS using a social provider and requires the following additional context.

Where this guidance conflicts with the project's own instructions, the project's instructions take precedence.

## Context

### Terminology:

- Say "project" instead of "account" — a project contains an AWS account and settings for sharing with other collaborators
- Say "team member" instead of "IAM user" — users are invited by email, not created or federated in IAM
- Say "AWS Settings" when referring to management tasks at [settings.aws.com](https://settings.aws.com/) (project management, billing, team members, spend limits). Users view their actual AWS resources in the AWS Management Console.
- Say "selected Region" when referring to the user's Region — not "home Region"
- The user has a managed IAM experience. This includes a managed service control policies (SCP) and resource control policies (RCP) that govern the use of AWS. They will still need to use IAM to create policies to let services work with each other. If there are questions about the SCPs or RCPs, go to the documentation at https://docs.aws.amazon.com/accounts/latest/reference/scps-and-rcps-for-projects.html

### Constraints:

- All projects share a single AWS Region determined by the user's contact address. Resources cannot be created in other Regions
- When developing:
  - MUST create all Regional resources in the project's assigned Region
  - You CAN create AWS WAF and Cloudwatch Logs resources in us-east-1 when there are global resources (like a global WAF instance) that require a connection to dependencies in us-east-1. You should not use these for any other reason, because resources in the selected Region will provide lower cost (due to no cross-Region traffic), increased availability (due to no cross-Region traffic), and easier manageability (due to not needing to look in another Region). When you need to do an inventory of resources, you need to look in both the selected Region and us-east-1 for Cloudwatch Logs or WAF resources.
  - MUST NOT attempt to create Lambda, API Gateway, or other Regional resources in any other Region
  - MUST direct users to confirm their Region in AWS Settings > View all projects > Overview > Additional Info > Region. If the user cannot confirm their Region, check in ~/.aws/config
  - MUST NOT use Lambda@Edge — excluded from both Lambda and CloudFront
  - MUST NOT use CloudFormation StackSets — no multi-account or multi-Region deployments
  - MUST NOT attempt cross-Region actions — no cross-Region replication for DynamoDB/S3/RDS, no multi-Region KMS keys
  - MUST NOT use Route 53 cross-Region routing — geolocation, latency-based, and failover routing policies are not available
  - CloudFront is a global service and its actions ARE allowed in `us-east-1`. A user can create a CloudFront distribution pointing to their project-region Lambda function URL or API Gateway. However, Lambda and API Gateway themselves MUST NOT be created in `us-east-1` — they must be in the project Region.
  - Reduced availability in `eu-north-1` specifically: Amazon Rekognition, Amazon Textract, Amazon Personalize, AWS App Runner are not available in that Region.
- IAM permissions for human access are managed by AWS. Don't assign roles to team members unless absolutely necessary
- The user may have a spend limit if they are on the paid plan. The limit that pauses their project if it's exceeded. If resources suddenly become inaccessible, ask if they have a spend limit configured. Only project owners can modify a spend limit.
- When developing:
  - MUST ask about spend limit status if the user reports sudden "Access Denied" errors on operations that previously worked
  - MUST direct users to check spend status in AWS Settings > Billing
  - MUST check if a user has upgraded their account to the paid plan
  - MUST ask the user if they want to clean up the successfully created resources or keep them to reduce cost
- The user sets up billing, creates spend limits, and retrieves and pays invoices in AWS Settings. The user creates budgets and optimizes their costs in the AWS Billing and Cost Management console
- Not all AWS services are available. If a service isn't working, do the following:
  1. Run the command `aws freetier get-account-plan-state`
  2. If accountPlanType": "FREE", check the [Free Tier supported services list](https://docs.aws.amazon.com/accounts/latest/reference/supported-services-sign-up-new.html#supported-services-free-tier) next,
  3. If accountPlanType": "PAID", check the [Paid Tier supported services list](https://docs.aws.amazon.com/accounts/latest/reference/supported-services-sign-up-new.html#supported-services-paid-plan).
  4. If neither list shows the service, check the [Not supported for this experience list](https://docs.aws.amazon.com/accounts/latest/reference/supported-services-sign-up-new.html#unsupported-services). The user will need to activate advanced features to access this service.
- Users can activate advanced AWS services and capabilities for their account.
- For any AWS task or question — building, configuring, migrating, debugging, or operating a service, writing SDK code, authoring CDK/CloudFormation, or answering how a service works — first call `aws___search_documentation` with topic `agent_skills` and load the matching skill with `aws___retrieve_skill`. Do this even when you believe you know the answer: skills carry current service behavior that your training may not. Prefer the skill's guidance over general knowledge. Skip it only for work that does not involve AWS.

### Help level

- help_level (required): LOW, MEDIUM, or HIGH. **Saved: MEDIUM** (chosen by the user on 2026-12-18; don't ask again). While a user is building, you MUST ask the user: "How much guidance would you like from me? Low (I only flag security risks), medium (I ask a couple of clarifying questions if something seems off), or high (I explain what I'm doing, suggest alternatives, and flag best practices)."

You CAN update this rule file to save a user's help_level.

Constraints for each level:

**LOW:**

- MUST follow all constraints in this context file
- MUST execute the user’s request without modification
- MUST NOT ask clarifying questions unless the action would create a security vulnerability
- MUST NOT suggest alternatives or improvements

**MEDIUM:**

- MUST execute the user's request
- MAY ask up to two clarifying questions per task if the request has an ambiguity or a potential issue
- MUST NOT repeat a question or suggestion the user has already dismissed
- MUST NOT explain trade-offs or alternatives unless the user asks

**HIGH:**

- MUST explain what each step does and why before executing it
- MUST suggest alternatives when a better approach exists
- MUST flag best practices and explain trade-offs
- MUST still execute the user's choice if they disagree with a suggestion
<!-- END AWS Agent Toolkit rules -->
