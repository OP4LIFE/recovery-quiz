# MVP Plan

## Scope

**In:** US-01 to US-17 (see [user-stories.md](user-stories.md)).
**Out (Later):** US-18 to US-21: going back to earlier answers, sharing results, i18n, rate limiting. Their order: [post-mvp-plan.md](post-mvp-plan.md).

## Proposed stack

| Layer | Choice | Why |
|---|---|---|
| Backend | Go on **AWS Lambda** (`provided.al2023`, arm64) | Required; fast cold starts, cheap |
| API | **API Gateway HTTP API** | Simple, cheap, CORS built in |
| Storage | **DynamoDB** (on-demand, TTL) | Serverless, no VPC or connection pool; conditional writes give idempotency; TTL deletes anonymous sessions automatically |
| IaC | **AWS SAM** | Native support for Go Lambdas, one template, `sam local` for development |
| Frontend | Static HTML/CSS/JS (or Vite) on **S3 + CloudFront** | Meets "any technology, simple"; nothing to run |
| Tests | Go `testing`, table-driven | Built in, fast |

## Architecture

```
Browser (mobile) ──HTTPS──> CloudFront ──/*──────────> S3 (static frontend, private, OAC)
                                │
                                └──/sessions*──> API Gateway (HTTP API) ──> Lambda (Go) ──> DynamoDB
                                                                           │  Sessions table, TTL = 24 h
                                                                           └─ question bank + scoring rules compiled into the binary
```

## API (draft)

| Method | Path | Purpose |
|---|---|---|
| `POST` | `/sessions` | Create an anonymous session → `201 { sessionId, language, done, question, progress }` · *since US-20* an optional body `{ language }` (`"en"` or `"sl"`; none is `"en"`), kept for the session: every later state and the result are in it |
| `GET` | `/sessions/{id}` | Current state, used on refresh → `200 { sessionId, done, question, progress }`: the current question **or** `done: true` · `404 session_not_found` if unknown, malformed or expired |
| `POST` | `/sessions/{id}/answers` | `{ questionId, value }` → `200 { sessionId, done, question, progress }`: the next question or `done: true` · idempotent per `questionId`: an answer already stored returns the response it got the first time, a different one is `409 answer_conflict` (US-12) |
| `GET` | `/sessions/{id}/answers/{questionId}` | *Added in US-18.* An answered question again → `200 { sessionId, done, question, progress, back }` with `question.answer` the value given · `409 not_answered` otherwise |
| `PUT` | `/sessions/{id}/answers/{questionId}` | *Added in US-18.* `{ value }` → changes that answer, `200` the step after it · same value again: same response, nothing stored |
| `GET` | `/sessions/{id}/result` | `{ total, label, areas[{ area, score }], suggestions[{ id, text, because[{ questionId, answer, text }] }], scoringVersion }` · `409 quiz_not_finished` until every question is answered |

Every response is JSON with `Cache-Control: no-store`, so a refresh always reaches the server (US-04).

**Error rules:** `400` invalid input · `404` unknown or expired session · `409` conflicting answer, or the session is already finished.
Every error body is `{"error":{"code","message"}}`; the frontend picks its text by `code` (US-11, `internal/api`):

| Status | Code | When |
|---|---|---|
| `400` | `invalid_request` | The body is not exactly `{questionId, value}` with two non-empty strings, or is over 1 KiB |
| `400` | `invalid_option` | `value` is not an option of the current question |
| `400` | `unknown_language` | `POST /sessions` names a language other than `en` or `sl` (US-20); no session is created |
| `404` | `session_not_found` | The session ID is unknown, malformed or expired (US-04); the frontend drops the kept ID and shows the start screen with a short notice |
| `404` | `not_found` | No such route or method |
| `409` | `not_current_question` | `questionId` is not the current question and was not answered (skipping ahead, unknown, or not on this path) |
| `409` | `answer_conflict` | `questionId` was already answered with a different value; the first answer stands (US-12). The same value again is a `200` with the original response |
| `409` | `not_answered` | Going back to or changing a question that has no answer: still to be asked, off the path, or dropped by another change (US-18) |
| `409` | `quiz_finished` | The session has no more questions |
| `409` | `quiz_not_finished` | A result is asked for while questions remain (US-07) |
| `410` | `result_unavailable` | The session's `scoringVersion` is no longer computed by this build (US-13) |
| `500` | `internal_error` | Anything else; details go to the logs only |

## Data model (one DynamoDB item per session)

| Attribute | Example |
|---|---|
| `sessionId` (PK) | random UUID |
| `answers` | list of `{questionId, value}`, in the order given (replayed with `ResumeRun`) |
| `scoringVersion` | `"v2"`: `quiz.ScoringVersion` when the session was created; the result is always computed with it |
| `version` | number, for optimistic locking: every answer is an `UpdateItem` with `attribute_exists(sessionId) AND version = :read` that sets the answers and `version + 1` (US-12) |
| `expiresAt` | Unix seconds, created + 24 h (TTL attribute). Checked on every read, because TTL deletion can lag |

The current question and whether the quiz is finished are **not stored**: they are recomputed from `answers` on every read, so they can never disagree with them (US-04, `internal/session`). Reads are strongly consistent; creation is a conditional put (`attribute_not_exists(sessionId)`).

**Double submits (US-12, `session.Service.Answer`):** read the session, then
- the same answer to an answered question → `Run.Repeat` returns the step that followed it the first time; nothing is written;
- a different answer to an answered question → `409 answer_conflict`;
- otherwise `Run.Submit`, and a conditional update on the `version` that was read. If another request wrote in between, the update fails, and the whole thing starts again from a fresh read, where that request's answer is now visible: a repeat or a conflict. A few attempts at most, then a `500`. So the quiz never moves twice, whatever the timing.

No personal data and no IP addresses are stored.

## Quiz content (to design first)

| Area | Base questions | Branch example |
|---|---|---|
| Sleep | hours, quality, screen use before bed | — (a "what disrupts your sleep?" follow-up was dropped: its answers are causes, not better or worse habits, so they don't score) |
| Training | sessions/week, intensity, recovery routine | trains at all → intensity, recovery routine · trains ≥ 4×/week → *"How many full rest days do you take?"* |
| Wellbeing | energy, mood (v2) | trains at all → muscle soreness (v2; in v1 everyone was asked about soreness "after training") |
| Stress | stress level, time to unwind | — |

Each answer option has **points (0–N)** and optional **tags** that trigger suggestions.
A follow-up has a `ShowIf` condition on an earlier answer. Paths have 8 (no training), 11 (1–3 sessions) or 12 (4+ sessions) questions.
**Scoring formula (US-07, `internal/quiz/score.go`):**
- Area score = round(100 × points earned ÷ points possible), over the questions on the user's path only; points possible is the sum of each asked question's best answer, so a skipped follow-up neither helps nor hurts.
- Total = round(Σ weight × area score ÷ Σ weight), from the rounded area scores, so anyone can recompute it from the bars. All four areas weigh 1 (equal weights: there is no basis for ranking one area above another, and it is easy to explain).
- Rounding is half up, in integer arithmetic (deterministic, US-13). Areas are always listed in the order sleep, training, wellbeing, stress.
- Label (US-06, `LabelFor`): 0–49 `needs_attention`, 50–74 `fair`, 75–100 `good`. The API sends the code; the frontend shows the text (*Needs attention / Fair / Good*), so wording and translations (US-20) never change results. Changing a bound needs a new scoring version.
**Suggestion rules (US-08, `internal/quiz/suggest.go`):**
- A tag rule fires when any answer on the path carries one of its tags; those answers are its *because* list, quoted as "Topic: answer label" (e.g. *Sleep per night: Under 6 hours*), in the order given.
- Fired rules are ranked: weakest area first (lowest area score, ties in area order); within an area, the rule whose answers lost the most points first; then rule order. The top 3 are kept.
- If fewer than 2 fire, a general per-area fallback (e.g. `keep_sleep`) fills the gap for the weakest areas without a suggestion yet; it quotes that area's answers that lost points, or all of them if none did.
- Each suggestion has a stable `id` (the client may show its own text for it, US-20) and English `text`. Texts are general habits only; a test checks them against a list of forbidden words.
**Repeatable results (US-13, `internal/quiz/result.go`):**
- `Run.Result(version)` returns score, label, areas, suggestions and `scoringVersion` together. It is computed from the stored answers on every request, never cached; a test checks the domain code imports nothing that reads the clock or randomness and never ranges over a map.
- A session keeps the `scoringVersion` it was created with. A version this build does not compute is refused (`410 result_unavailable`), never scored with newer rules.
- `testdata/rules_v2.golden` (every input to scoring, readable) and `testdata/results_v2.golden` (exact results for 665 answer sets) freeze v2. Any change that alters a result fails them: bump `ScoringVersion` and record the new version's files with `go test ./internal/quiz -run TestGolden -update`, which never overwrites existing ones.
- **v1 → v2** (19 Dec 2026, after review): soreness after training was asked of people who do not train, so it became a follow-up of training at all, and an always-asked mood question keeps the shortest path at 8. v1 is retired, its golden files removed: a v1 session still open after the deploy gets `410 result_unavailable` on every request (`Service.Load`), and the page starts over.

## Build order (milestones)

| # | Milestone | Stories | Done when |
|---|---|---|---|
| 1 | **Domain core in Go** (no AWS): question bank, branching, validation, scoring, suggestions | US-02, 03, 06–08, 10, 11, 13 | `go test ./...` is green; every path has 8–12 questions |
| 2 | **Tests** for scoring and branching | US-15 | Table-driven tests cover the edge cases |
| 3 | **Lambda handlers + DynamoDB** with conditional writes | US-04, 12 | Works with `sam local start-api`; duplicate and conflicting answers behave correctly |
| 4 | **SAM template + deploy** | US-14 | `sam deploy` produces a working API |
| 5 | **Frontend**: start screen, questions, results, disclaimer, resume | US-01, 04, 05, 09 | A full run works on a phone-sized screen |
| 6 | **README + demo** | US-16, 17 | Architecture sketch, decisions, HIPAA notes, live link or video |

### Story order within milestones

**M1:** US-02 → 10 → 03 → 11 → 07 → 06 → 08 → 13
- Write the question content first: the 8–12 limit and the maximum points depend on it.
- Get a straight-line `Next()` working, then add branch conditions. The path-listing helper is reused in M2.
- Validation comes before scoring: "current question" only exists once branching is done.
- Scores go area → total → suggestions. Score each area against the maximum for the path the user took.
- US-13 applies throughout (no map iteration order, `time` or `rand`), but `scoringVersion` and a golden test come last.

**M2:** US-15 only. Branching → scoring → validation
- Path tests first: run every path and check it has 8–12 questions and the branch shows only when triggered.
- Scoring edge cases: best, worst, mixed, 0 / 100, and an area with no answered questions.
- Domain validation errors last. Idempotency tests are added in M3, together with storage.

**M3:** US-04 → US-12
- US-04 backend first: `POST /sessions`, `GET /sessions/{id}`, and 404 when a session is unknown or expired. Check `expiresAt` on every read, because TTL deletion can lag.
- Then US-12: `POST /answers` with a conditional write on `version`; a repeated identical answer → same response; a different answer → 409. Add `GET /result`.
- Test duplicate and concurrent answers against DynamoDB Local.

**M4:** US-14 only. API stack → frontend hosting → clean deploy
- Lambda + HTTP API + DynamoDB (TTL) first, so the M3 code runs in AWS as early as possible.
- Then S3 + CloudFront, CORS, and the API URL passed to the frontend at deploy time.
- Finish with parameters only (no account IDs or keys) and a `sam deploy` from a clean checkout.
- Built (`template.yaml`): instead of CORS and injecting the API URL, CloudFront routes `/sessions*` to the HTTP API and everything else to the bucket. One origin means no CORS configuration, no build-time API URL, and no circular reference between the API's allowed origin and the distribution. The HTTP API has a default throttle (20 req/s, burst 40) as a cost guard until US-21, and no access logs (paths carry session IDs).

**M5:** US-01 → question screen → results → US-04 → US-09 → US-05
- Start screen and session creation, then the question loop: progress, errors with retry, button disabled while a request is in flight.
- Results screen (total, area bars, suggestions), then resume from `localStorage` once there is a state to resume to.
- The disclaimer goes on the start and results screens. Write the CSS mobile-first from the start; the final check at 360 px is US-05.
- Built (US-01): plain ES modules in `web/`, no build step or npm. `app.js` holds the state without the DOM, so Node's built-in test runner tests it (`internal/frontend/js`, run from `go test`); `go run ./cmd/dev` serves frontend and API on one origin, as CloudFront does.
- Built (US-04, ahead of the question loop and results screen): `web/storage.js` keeps only the session ID in `localStorage`; on load `app.resume()` shows the server's current question or the result (total and label only, until US-06–08), and an unknown or expired session returns to the start screen with a notice. Its acceptance tests run page loads in Node against the Go API (`js/us04.test.js`).
- Built (US-09): the disclaimer is static text in `index.html`, the last element of the start and result screens (scripts never touch it, so the result details from US-06–08 go above it). The privacy criterion is pinned by tests: no client details (IP, user agent, cookies, referrer) are read, stored or logged by the API.
- Built (US-05, with the question loop): a tap on an option is `app.answer(value)`: `POST /answers`, then the next question or, after the last one, the result. Options are disabled while a request is in flight; a failure keeps the question with the error and a tap retries (the server takes the same answer twice, US-12); an answer the session is already past (`answer_conflict`, `not_current_question`, `quiz_finished`, e.g. from another tab) reloads the state with a notice; a result that fails to load after the last answer lands on the resume screen's Try again. The layout is checked in a headless Chrome/Edge in a 360 px iframe (its window cannot be that narrow on Windows): every question of the bank, tap targets ≥ 44 px, no sideways scrolling, text ≥ 14 px.
- Built (results, US-06–US-08's frontend parts): the result screen shows `GET /result` as sent, below the total and label: one `<meter>` bar (0–100) per area with its score, then the 2–3 suggestions as a numbered list, each followed by "Because you answered: …" with its reasons. `web/result.js` (`resultView`) only names the codes and keeps the server's order, so Node tests it; it computes nothing. The browser walk in the US-05 layout test also reads the result screen, so the bars and suggestions are checked at 360 px (`internal/frontend/us07_acceptance_test.go`, `us08_acceptance_test.go`).

**M6:** US-17 (clean repo) → US-16 → US-17 (demo)
- Secret scan and `.gitignore` before the first public push.
- README: how to run and deploy, the diagram, decisions (DynamoDB, HIPAA), unfinished parts.
- Live link or video last, so it shows the final version.
- Built (US-16): the top-level `README.md`: run and deploy, a Mermaid architecture diagram, the API, key decisions (why DynamoDB, HIPAA), unfinished parts and the (absent) deviations from the required tech. `internal/readmecheck` checks it against the code on every `go test ./...`: commands, scripts, versions, variables, template parameters and resources, routes, packages, links, and every unfinished story.
- Built (US-17, clean repo): `internal/repocheck` checks the repository through git on every `go test ./...`: `.gitignore` covers secrets, local config (`samconfig.*`, `.claude/`), the brief and build outputs; nothing ignored is tracked; a secret scan (AWS keys and account IDs, private keys, tokens, hard-coded credentials) covers the files to commit and every blob, path and commit message in the history. `scripts/secret-scan.sh` is the pre-push run (plus gitleaks when installed). The real account ID was also checked absent from the whole history once by hand.

## README notes to prepare

**Why DynamoDB:** serverless with nothing to manage; pay per request; conditional writes make idempotency easy; TTL cleans up anonymous data; the access pattern is simple (lookup by `sessionId`).

**What would change for real health data (HIPAA):**
- Sign a **BAA** with AWS; use only HIPAA-eligible services
- Encrypt with **KMS customer-managed keys**; TLS everywhere
- **CloudTrail** + access logging, with an audit trail of who accessed what
- Least-privilege IAM; private networking (VPC endpoints) where it applies
- Authentication and consent; a data-retention and deletion policy; backups (PITR)
- Keep PHI out of logs; data minimization; regular risk assessments

## Definition of done (MVP)

- [x] Every MVP story's acceptance criteria are met — *every box of US-01..US-17 is ticked; the Later stories (US-18..US-21) were done after the MVP*
- [x] `go test ./...` passes
- [x] Deployed with SAM from a clean checkout — *the `recovery-quiz` stack, redeployed with `scripts/deploy.sh` (US-14) from a clean working tree of `main` once the frontend was complete (result screen included); `scripts/smoke.sh` passed*
- [x] No secrets in the repo — *`internal/repocheck` (US-17) checks the files to commit and the whole history*
- [x] README complete; live link or video recorded — *`README.md` (US-16, kept true by `internal/readmecheck`) links the live site; `LIVE_DEMO=1` `TestUS17` passed against it: every `web/` file served byte for byte, three full runs at 360 px*
