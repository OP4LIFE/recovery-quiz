# User Stories

**Priority:** `MVP` = must have for submission · `Later` = after MVP
**Ref** = the requirement in the PDF this story comes from.
**Status:** `Done` = every acceptance criterion is ticked · `Partly done` = some are · `Not started` = none are, or the story has none yet

## Summary

| ID | Epic | Story | Status | Priority |
|---|---|---|---|---|
| US-01 | Quiz | Start the quiz without registering | Done | MVP |
| US-02 | Quiz | Answer 8–12 questions on sleep, training, wellbeing and stress | Done | MVP |
| US-03 | Quiz | Get a follow-up question that depends on my earlier answer | Done | MVP |
| US-04 | Quiz | Continue where I left off after refreshing the page | Done | MVP |
| US-05 | Quiz | Use the quiz comfortably on my phone | Done | MVP |
| US-06 | Results | See an overall score from 0 to 100 | Done | MVP |
| US-07 | Results | See a score for each area | Done | MVP |
| US-08 | Results | Get 2–3 suggestions and see which answers led to each | Done | MVP |
| US-09 | Safety | See that the quiz does not replace medical advice | Done | MVP |
| US-10 | System | The server chooses the next question | Done | MVP |
| US-11 | System | The server rejects invalid answers | Done | MVP |
| US-12 | System | A double-submitted answer is handled safely | Done | MVP |
| US-13 | System | The same answers always give the same result | Done | MVP |
| US-14 | Dev | Deploy everything with infrastructure as code | Done | MVP |
| US-15 | Dev | Automated tests for scoring and branching | Done | MVP |
| US-16 | Reviewer | A README that explains how to run it and why it was built this way | Done | MVP |
| US-17 | Reviewer | A working demo, with no secrets in the repo | Done | MVP |
| US-18 | Quiz | Go back and change an earlier answer | Done | Later |
| US-19 | Results | Share or save my result | Done | Later |
| US-20 | Quiz | Use the quiz in Slovenian or English | Done | Later |
| US-21 | System | Protect the API against abuse (rate limiting) | Done | Later |

**Progress:** MVP 17 of 17 done · Later 4 of 4 done

---

## Epic: Quiz

### US-01 — Start without registration
> As a **quiz taker**, I want to start the quiz right away, without an account, so that I can get feedback in a few minutes.

- [x] The landing page shows a short intro, the time estimate (2–3 min) and a **Start** button
- [x] No login, email, name, age or any other personal data is asked for
- [x] Clicking Start creates an anonymous session on the server: `POST /sessions` with no body, cookies or identifying headers; the session stores only answers, `scoringVersion`, a version and an expiry — *since US-20 the body may carry the quiz's language, `{"language":"sl"}`, and the session stores it: a setting chosen on the start screen, nothing about the user (no body is English)*

*Ref: "Uporabnik brez registracije…", "naj ne zbira osebnih podatkov"*

### US-02 — Answer the questions
> As a **quiz taker**, I want to answer short questions about my sleep, training, wellbeing and stress, so that the analysis reflects my habits.

- [x] A full run has **8–12 questions** in total (branching included)
- [x] All 4 areas are covered: **sleep, training, wellbeing, stress**
- [x] One question per screen, with a progress indicator (e.g. "4 / 10") — *progress is in `Run.Step` (US-10); the question screen shows the current question only, "Question n of total" and a progress bar, and a tap answers it (`internal/frontend/us02_acceptance_test.go`)*
- [x] Answers are single choice or a scale (no free text), so they're quick and easy to validate
- [x] A typical run takes 2–3 minutes

*Ref: "8–12 vprašanj o spanju, treningu, počutju in stresu"*

### US-03 — Branching question
> As a **quiz taker**, I want follow-up questions that fit my earlier answers, so that the quiz feels personal and stays relevant.

- [x] At least one question is shown **only** when a certain earlier answer was given
  (e.g. *"How many hard sessions per week?"* only if the user trains at all; *"What wakes you up at night?"* only if their sleep quality is poor) — *built: intensity and recovery questions only if the user trains; rest days only at 4+ sessions a week*
- [x] Users who don't trigger the branch never see that question — *domain contract (`Run.Step`/`Submit`); `POST /sessions/{id}/answers` and `GET /sessions/{id}` only expose it*
- [x] The total stays within 8–12 on every path — *8 to 11 today; the progress total never grows during a run*

*Ref: "Vsaj eno vprašanje je odvisno od prejšnjega odgovora"*

### US-04 — Survive a page refresh
> As a **quiz taker**, I want to continue where I left off after refreshing or briefly closing the page, so that I don't lose my progress.

- [x] The session ID is kept in `localStorage` — *`POST /sessions` returns a random UUID `sessionId`, and that ID alone gets the session back from any instance; the frontend keeps only that ID (`web/storage.js`, key `recoveryQuiz.sessionId`), never a copy of the quiz*
- [x] On load, the frontend asks the server for the session state and shows the current question (or the result if the quiz is finished) — *`GET /sessions/{id}` (`Cache-Control: no-store`) recomputes the step from the stored answers; a finished session loads `GET /sessions/{id}/result`. A failed load that is not a 404 keeps the ID and offers Try again. The result screen shows the total and label for now; US-06–US-08 complete it*
- [x] An expired or unknown session starts a new quiz cleanly, with a short notice — *a 404 `session_not_found` (unknown, malformed or expired, checked on every read before DynamoDB's TTL deletes it) drops the kept ID and shows the start screen with the notice; Start then begins a new quiz at its first question*

*Ref: "kviz prenese osvežitev strani"*

### US-05 — Mobile friendly
> As a **quiz taker** on a phone, I want the quiz to fit my screen and be easy to tap.

- [x] Responsive layout, usable at a width of 360 px — *mobile-first CSS (only `min-width` media queries, nothing fixed wider than a phone, zoom never disabled); a whole quiz is done with taps alone, and a headless browser walks whole quizzes in a 360 px viewport, every question of the bank included, with nothing outside the screen (`internal/frontend/us05_acceptance_test.go`)*
- [x] Tap targets at least 44 px; no horizontal scrolling — *buttons are at least 3rem (48 px) tall and full width; every target measured at 360 px is at least 44 × 44 and no screen scrolls sideways; a double tap answers once*
- [x] Simple, readable design — *one column, system fonts, body text 17 px with line height 1.5, no text under 14 px, text colours at WCAG AA contrast (4.5:1)*

*Ref: "preprost dizajn, deluje na telefonu"*

### US-18 — Go back and change an answer · *Later*
> As a **quiz taker**, I want to go back and change an answer, so that I can fix mistakes.

- [x] Changing an answer re-evaluates the branching and drops answers to questions that no longer apply — *`Run.Change`: the changed answer keeps its place, later answers stay if their question is still on the path, answers to follow-ups the new value no longer shows (and their own follow-ups) are dropped; a follow-up it now shows is asked next. Checked for every option of every answer at every point of every path (`internal/quiz/us18_acceptance_test.go`, and over HTTP in `internal/api`)*
- [x] Changing an answer is its own request; a different answer through `POST /answers` is still `409 answer_conflict` (US-12) — *`PUT /sessions/{id}/answers/{questionId}` with `{"value"}`; `GET` on the same path shows an answered question again. A question without an answer is `409 not_answered`*
- [x] The result is recomputed from the new answers; a change on a finished quiz makes it unfinished until the path is complete again — *results read the answers in quiz order, so they equal a fresh run with the new answers; no new scoring version (the golden files are unchanged). `GET /result` is `409 quiz_not_finished` while a new follow-up is unanswered*
- [x] Concurrent changes are safe (conditional write on `version`), and the same change sent twice gives the same response — *`Service.Change` writes with the same compare-and-set as answers and retries from a fresh read; keeping a value stores nothing. Store contract `ConcurrentChanges` and `UpdateDropsAnswers` (memory store and DynamoDB Local)*
- [x] The frontend has a Back button that shows the previous question with the given answer marked — *Back on every question but the first and Change answers on the result; the answer given is marked (`aria-pressed`), a tap keeps or changes it and steps forward. JS tests against the API (`js/us18.test.js`) and the 360 px layout walk going back from the result (`internal/frontend/us18_acceptance_test.go`)*

### US-20 — Use the quiz in Slovenian or English · *Later*
> As a **quiz taker**, I want the quiz in my language.

- [x] The language is chosen on the start screen and kept for the session; every question, answer, result and suggestion is shown in it — *English / Slovenščina buttons on the start screen, opening in the browser's preferred language when the quiz is in it; `POST /sessions {"language":"sl"}` stores it in the session (`400 unknown_language` for any other code) and every state and the result come back in it; a reload follows the session's language, and nothing after the start can change it. Taken over every path in both languages through the API (`internal/api/us20_acceptance_test.go`), in Node and in a headless browser at 360 px (`internal/frontend/us20_acceptance_test.go`)*
- [x] The same answers give the same scores and suggestion IDs in both languages (the language never changes a result) — *scores and suggestions are computed in English as before, then `Bank.LocalizeResult` swaps only the texts; checked over every golden answer set (`internal/quiz/us20_acceptance_test.go`) and every path over HTTP. The golden files of the version then current (v1) were unchanged by US-20*
- [x] Every text exists in both languages, question texts still only in Go; the disclaimer is shown in both — *every question, topic, option and suggestion has `…SL` next to its English text in `internal/quiz` (a test checks, with a Slovenian forbidden-word list); `TestUS10` scans every non-Go file for the question texts in both languages; the page's own texts are in `web/i18n.js` with every key in both; the disclaimer is static in `index.html` in both languages, and CSS shows the one in the page's language*
- [x] The API never reads `Accept-Language` or other client headers for it (US-09) — *the language comes only from the start's body; a start with language headers, cookies or a query string is English, and no API, session or quiz code reads a header, cookie or the query*

---

## Epic: Results

### US-06 — Overall score
> As a **quiz taker**, I want one overall recovery score from 0 to 100, so that I can see at a glance where I stand.

- [x] The score is an integer from 0 to 100 — *`Score.Total`, the weighted average of the area scores (US-07), half-up integer rounding*
- [x] It comes with a short label (e.g. *Needs attention / Fair / Good*) — *`Score.Label`: a stable code from `LabelFor(total)`: 0–49 `needs_attention`, 50–74 `fair`, 75–100 `good`; the result screen shows its own text for each code (`web/result.js`)*
- [x] It is calculated on the server, not in the browser — *only `Run.Score` in Go computes it, from the stored answers, once the run is finished; `Step` carries nothing to compute it from. `GET /sessions/{id}/result` returns it as is (US-12); the result screen shows it as sent, computing nothing (`internal/frontend/us06_acceptance_test.go`)*

*Ref: "oceno od 0 do 100"*

### US-07 — Scores per area
> As a **quiz taker**, I want a score for each area, so that I know what to work on.

- [x] A separate 0–100 score for **sleep, training, wellbeing and stress** — *`Run.Score`: one integer per area, in a fixed order, against the maximum of the path the user took; domain contract, `GET /sessions/{id}/result` only exposes it*
- [x] Shown visually (bars or similar) — *the result screen draws one `<meter>` bar (0–100) per area, named and in the server's order, with the score beside it; `areas[{area, score}]` from `GET /result` is shown as is (`web/result.js`). Checked in Node against the API and in a headless browser at 360 px (`internal/frontend/us07_acceptance_test.go`)*
- [x] The overall score follows from the area scores by a documented formula (e.g. a weighted average) — *equal-weight average of the rounded area scores, rounded half up; documented on `quiz.Score` and in [mvp-plan.md](mvp-plan.md#quiz-content-to-design-first)*

*Ref: "ocene po področjih"*

### US-08 — Explained suggestions
> As a **quiz taker**, I want 2–3 practical suggestions, each showing which of my answers led to it, so that I understand and trust them.

- [x] Each result has **2–3** suggestions (never fewer than 2, never more than 3)
- [x] Each suggestion lists the answers that triggered it, e.g. *"Because you answered: 'Sleep: under 6 hours', 'Screen use before bed: daily'"*
- [x] Suggestions are chosen by clear rules (the weakest areas and specific answers first)
- [x] Suggestions cover **general habits only**: no diagnoses, medication, supplements or doses

*Ref: "2–3 predloge… kateri odgovori so privedli do njega", "brez diagnoz, zdravil, dodatkov in odmerkov"*

### US-19 — Share or save the result · *Later*
> As a **quiz taker**, I want to save or share my result.

- [x] The result screen lets me copy or share a short text summary (total, areas, suggestions, disclaimer line) in my language — *client-only (`web/share.js`): `summaryText` is made from `resultView` of the result the page holds, in the session's language, computing nothing: the total and label, each area's score, the suggestions and a "Not medical advice" line (`web/i18n.js`). Share opens the device's share sheet (Web Share API) and is shown only where there is one; Copy result writes the same text to the clipboard. Checked in Node against the API in both languages (`js/us19.test.js`) and in a headless browser at 360 px, where every layout walk shares and copies its result (`internal/frontend/us19_acceptance_test.go`)*
- [x] The result screen prints cleanly, so it can be saved as a PDF — *Print or save as PDF opens the browser's Print; `@media print` in `styles.css` prints the result alone, black on white, without buttons, switches, errors or notices, with no area, suggestion or medical note split across pages. The CSS reader checks that nothing else is hidden*
- [x] Sharing sends nothing to the server and never exposes the session ID — *`share.js` imports only the texts and the result view, and hands over a title and text, never a URL; in Node, sharing and copying a real result make no request, and in the browser no request leaves the page and nothing handed over holds the kept session ID*

---

## Epic: Safety & privacy

### US-09 — Medical disclaimer
> As a **quiz taker**, I want to be told clearly that this is not medical advice, so that I use the results appropriately.

- [x] The disclaimer is visible on the start page **and** on the results page — *static text, the last element of both screens; `internal/frontend/us09_acceptance_test.go`*
- [x] The text says the app does not replace a doctor's advice
- [x] The app stores only anonymous answers, with a session ID and an expiry (TTL); no IP addresses or user identifiers in stored data — *the API reads no client details (a source scan fails if it starts to), stored sessions and logs are checked against identifying headers*

*Ref: "ne nadomešča zdravniškega nasveta", "naj ne zbira osebnih podatkov"*

---

## Epic: System (backend behaviour)

### US-10 — The server chooses the questions
> As the **developer**, I want the server to decide the next question, so that the branching logic can't be bypassed or tampered with.

- [x] The API returns one question at a time — *domain contract (`Run.Step`); the M3 handler only exposes it*
- [x] The client cannot ask for an arbitrary question or skip ahead
- [x] The question bank and branching rules live only in the Go backend

*Ref: "Logika na strežniku: izbira vprašanj"*

### US-11 — Validate answers
> As the **developer**, I want every answer checked on the server, so that invalid input never corrupts a session.

- [x] It rejects answers to a question that isn't the current one — *`409 not_current_question`; domain contract (`api.SubmitAnswer`), also over HTTP (`TestUS11_RejectionsOverHTTP`). An already answered question is US-12's: the same answer is a repeat, another one `409 answer_conflict`*
- [x] It rejects option values that don't exist, and malformed JSON — *`400 invalid_option` / `400 invalid_request` (`api.DecodeAnswer` is strict: exactly `questionId` and `value`, both non-empty strings, at most 1 KiB)*
- [x] It rejects answers to a finished session — *`409 quiz_finished`*
- [x] Each rejection returns a clear `4xx` error with a short message; the session stays unchanged — *body `{"error":{"code","message"}}` with a fixed message that never echoes input; over HTTP the stored session is checked unchanged after every rejection*
- [x] The frontend shows a friendly message and lets the user retry — *a refused or failed answer keeps the question on screen with a sentence for its code (`role="alert"`, never the code itself), the options stay enabled and a tap retries; checked end to end against the Go API for no connection, a lost reply (stored, then retried as a repeat) and an invalid option (`internal/frontend/us11_acceptance_test.go`, `js/us11.test.js`)*

*Ref: "preverjanje odgovorov", "neveljaven vnos"*

### US-12 — Handle a double-submitted answer
> As a **quiz taker**, I want a double-click or a network retry not to break my quiz.

- [x] Sending the **same answer to the same question twice** returns the same response and doesn't advance the quiz twice — *`POST /sessions/{id}/answers` with an answer already stored returns, byte for byte, the response it got the first time (`Run.Repeat` replays the answers up to it) and writes nothing; checked at every point of every path, including late retries of earlier answers*
- [x] Sending a **different** answer to an already-answered question returns `409 Conflict` — *`409 answer_conflict`, the first answer stands and the session is unchanged; a value that is no option at all stays `400 invalid_option`*
- [x] It is implemented with a DynamoDB conditional write (or a version number), so it is safe under concurrent requests — *every answer is an `UpdateItem` conditional on `attribute_exists(sessionId) AND version = :read`; a lost race re-reads and becomes a repeat or a conflict. The `session.Store` contract checks concurrent identical and different answers on the memory store, the fake and DynamoDB Local*
- [x] The frontend disables the button while a request is in flight — *`main.js` disables Start, Try again and every option while `state.busy`, and ignores clicks on a disabled option; with every request held in flight against the Go API, the app is busy through Start, each answer and the result, and further taps send nothing (`internal/frontend/us12_acceptance_test.go`, `js/us12.test.js`). The server is safe anyway if a second request gets through*

*Ref: "dvojno poslan odgovor"*

### US-13 — Repeatable calculation
> As the **developer**, I want scoring to be deterministic, so that results are reproducible and testable.

- [x] The same answers always give the same scores and suggestions (no randomness, no dependence on time) — *a test also checks the domain code's imports, and that it never ranges over a map or starts a goroutine*
- [x] The result is computed from the stored answers and can be recomputed at any time — *`Run.Result` from answers replayed with `ResumeRun`; `POST /answers` stores the answers in order and `GET /result` recomputes on every request (US-12)*
- [x] The session stores a `scoringVersion`, so later rule changes don't silently change old results — *`POST /sessions` stores `quiz.ScoringVersion` (`v1` then, `v2` since the review) in the session (US-04); `Run.Result(version)` refuses other versions (`410 result_unavailable`), and golden files freeze the current version's rules and results. `GET /sessions/{id}/result` passes the stored version, never the current constant (`TestResultUsesStoredScoringVersion`)*

*Ref: "ponovljiv izračun"*

### US-21 — Rate limiting · *Later*
> As the **developer**, I want the API protected against abuse.

- [x] Routes that write (`POST /sessions`, answers) have their own throttles, below the API's overall limit — *`template.yaml`: HTTP API `RouteSettings` for `POST /sessions` (2/s, burst 5) and `POST /sessions/{id}/answers` (10/s, burst 20) under the stage's 20/s, burst 40; both routes are declared as function events so the settings apply, and the `$default` route still takes the rest. `TestUS21_AC1_WriteRoutesHaveTighterThrottles` requires a setting for every write route of the Go router (a new `PUT` fails until it has one), each below the stage limit. Reserved concurrency as a cost cap was left out: the project's Lambda concurrency limit is 10, and AWS keeps 10 unreserved*
- [x] The API refuses requests that did not come through CloudFront, so edge limits cannot be bypassed; the shared value is not in the repo — *CloudFront adds `X-Origin-Verify` on the API origin only; the function (`cmd/api/origin.go`) answers `403 forbidden` to any request without exactly that value, before the store is touched, and fails closed with no value set. The value is the `NoEcho` `OriginSecret` parameter, generated by `scripts/deploy.sh` from `/dev/urandom` and kept by later deploys, never printed or stored; it has no default, so a bare `sam deploy` without one fails (until the review it fell back to the stack ID's random part, which anyone who can read the stack can see). `internal/repocheck` has a rule for it. `TestUS21_AC2_*`; on the live stack, `scripts/smoke.sh <SiteUrl> <ApiUrl>` checks the execute-api URL refuses and CloudFront works*
- [x] Per-client limits, if any, are at the edge (AWS WAF on CloudFront); the API still never reads the client's address (US-09) — *optional `waf.yaml`: a CloudFront-scoped web ACL with a per-IP rate rule (100 requests per 5 minutes on `/sessions*`, block, no sampled requests), deployed in us-east-1 by `scripts/deploy-waf.sh` and attached with `WEB_ACL_ARN=<arn> scripts/deploy.sh` (`WebAclArn`, empty = none). Not deployed by default: it bills monthly. `TestUS21_AC3_PerClientLimitsAtTheEdge`; the US-09 source scan still covers `cmd/api`*

---

## Epic: Delivery

### US-14 — Infrastructure as code
> As the **developer**, I want the whole stack defined as code, so that anyone can deploy it with one command.

- [x] An AWS SAM template defines the Lambda, the HTTP API, the DynamoDB table (with TTL) and the frontend hosting — *`template.yaml`: Go Lambda (arm64) on the HTTP API, on-demand table with TTL on `expiresAt`, private S3 bucket behind CloudFront (OAC). CloudFront also routes `/sessions*` to the API, so the frontend and API share one origin and need no CORS. `TestUS14_TemplateDefinesTheStack`; `template_test.go` keeps the template in step with the code (key/TTL names, exact IAM actions, routes, no access logs)*
- [x] `sam build && sam deploy` deploys a working environment — *`scripts/deploy.sh` = `sam build` + `sam deploy --resolve-s3` + frontend upload; deployed to eu-north-1 from this branch and `scripts/smoke.sh` passed (page served, session created and read back from DynamoDB, 404/409 errors). `TestUS14_DeploysWithSam` pins the build settings and the script and cross-compiles the function*
- [x] No hard-coded account IDs or keys — *only pseudo parameters (`AWS::AccountId`, `AWS::Region`, `AWS::Partition`) and parameters with defaults; `TestUS14_NoHardCodedAccountIDsOrKeys` scans the template, scripts and `web/` for account IDs, ARNs, access keys and Regions*

*Ref: "infrastruktura kot koda"*

### US-15 — Tests
> As the **developer**, I want automated tests for scoring and branching, so that I can change rules safely.

- [x] Table-driven Go tests for scoring: best case, worst case, mixed case and boundary values (0 / 100) — *`TestUS15_ScoringCases`: hand-worked cases on the real bank; 0 and 100 only for all-worst / all-best answers*
- [x] Tests for branching: the follow-up question appears or doesn't, and the question count stays within 8–12 on **every** path — *`TestUS15_Branching` pins the question sequence of every path (`us15Paths`)*
- [x] Tests for validation and idempotency (an invalid answer, a duplicate answer, a conflicting answer) — *domain contract at every step of every path: refused, run unchanged, stored answer kept. US-12 adds the storage tests: identical repeat → same response, conflict → 409, concurrent answers in the store contract, which also runs against DynamoDB Local*
- [x] `go test ./...` passes

*Ref: "Testi: vsaj za točkovanje in razvejanje vprašanj"*

### US-16 — README
> As a **reviewer**, I want a clear README, so that I can run the project and understand the decisions.

- [x] Instructions for running it locally and deploying it — *[README.md](../README.md): `go run ./cmd/dev`, the tests and the tools they need, `scripts/deploy.sh`, `scripts/smoke.sh`, the template's parameters and how to remove the stack. `internal/readmecheck/us16_acceptance_test.go` keeps them true: the dev server's address, the Go and Node.js versions, every script, package and environment variable named, and every template parameter with its default*
- [x] An architecture sketch (a diagram) — *a Mermaid flowchart (rendered by GitHub), a request walk-through and the code layout; the test fails when `template.yaml` gets a kind of resource the diagram does not draw, when CloudFront's API path or the function's DynamoDB calls are missing from it, or when a Go package is missing from the layout table*
- [x] Key decisions, including **why DynamoDB** and **what would change for real health data (HIPAA)** — *also: the server decides, derived state never stored, repeatable results, privacy, a small frontend. The API table must list exactly the router's routes, and every link and anchor must resolve*
- [x] Unfinished parts, and for any deviation from the required tech, why it happened and how it would be done in that tech — *no deviation from the required tech (a table maps each requirement to what is used); one from the plan (one origin instead of CORS), explained. The test fails when a story with an unticked criterion, or a Later story, is not named under Unfinished parts*

*Ref: "README: navodila za zagon, skica arhitekture, glavne odločitve, nedokončani deli"*

### US-17 — Demo & clean repo
> As a **reviewer**, I want a live link or a short video and a repo without secrets.

- [x] A public Git repository with no AWS keys (`.gitignore` set up; a secret scan done before pushing) — *`internal/repocheck/us17_acceptance_test.go`, part of `go test ./...`: `.gitignore` keeps keys, `.env*`, `samconfig.*`, `.aws-sam/`, `.claude/`, the brief and build outputs out; no tracked file is ignored; a secret scan over the files to commit and every commit in the history (contents, paths, messages); `scripts/secret-scan.sh` runs it before a push. The repo is ready to publish; it goes public with the first push (no remote yet)*
- [x] A live URL, or a short screen recording of a full run on a phone-sized screen — *a live URL: https://d2agid1w5wqfvd.cloudfront.net, the `recovery-quiz` stack, linked first in `README.md` (Demo). `internal/frontend/us17_acceptance_test.go`: the README links one CloudFront site (always); with `LIVE_DEMO=1`, the site serves this commit's `web/` byte for byte, and three whole quizzes run on a 360 px screen in a headless browser against the live API and DynamoDB*

*Ref: "Kaj oddaš"*
