# Post-MVP Plan

The MVP (US-01..US-17) is done and live ([mvp-plan.md](mvp-plan.md)). This plan covers the four Later stories in [user-stories.md](user-stories.md): the order to build them in, why, and the design decisions each one needs first. The same workflow holds: one `us-NN` branch per story, acceptance tests per criterion, README kept true by `internal/readmecheck`, and a redeploy (asked for first) whenever `web/` changes, or the live demo test fails.

## Order

| # | Story | Size | Touches | Why here |
|---|---|---|---|---|
| 1 | **US-21** Rate limiting | S–M | `template.yaml`, maybe a small second template, `cmd/api` | The demo is live and the repo is public: protect the cost and the API before adding features. Independent of everything else |
| 2 | **US-18** Go back and change an answer | M | `quiz`, `session`, `api`, `dynamo`, `web/` | Changes the quiz flow and the answers contract (US-12). Do it before US-20, so the new screen text (Back) is translated once |
| 3 | **US-20** Slovenian and English | L | `quiz` content, `api`, `web/` | Touches every text, server and client. Do it after the flow is final (US-18) and before anything new that shows text (US-19) |
| 4 | **US-19** Share or save the result | S–M | `web/` (and the API only if a share link is chosen) | Least core. What is shared is text, so it should exist in both languages from the start (US-20) |

Dependencies are soft: only US-20 → US-19 (shared text is localized) and US-18 → US-20 (translate the final UI once) save rework. US-21 can move anywhere, but every week the public demo runs without it is the risk it removes.

## US-21 — Rate limiting

**Constraint:** US-09 forbids the API reading the client's address, so per-client limits cannot live in Go. They belong at the edge, where AWS sees the address and the app never does.

**Plan:**
1. **Free, in `template.yaml`:** keep the HTTP API's stage throttle (20 req/s, burst 40) and add tighter route throttles for `POST /sessions` (creates items) and `POST /sessions/{id}/answers` (`RouteSettings`). Consider the Lambda's reserved concurrency as a hard cost cap, only if the project's concurrency limit leaves room for it (new accounts often have 10).
2. **Close the bypass:** the `execute-api` URL is public, so anything at the edge can be skipped by calling it directly. CloudFront adds a custom origin header; the Lambda answers `403` without it. The header value must not be in the repo (a `NoEcho` parameter or a generated value); `internal/repocheck` must not see it.
3. **Per-client limit (decide first, it bills monthly):** AWS WAF rate-based rule on the CloudFront distribution. HTTP APIs cannot take a web ACL, and a CloudFront web ACL must be created in us-east-1, so it is a small separate template (`waf.yaml`) deployed there, whose ARN the main stack takes as a parameter (empty = no WAF). Cost is roughly $5/month for the web ACL plus $1 per rule plus requests, unlike the rest of the stack, which costs near zero when idle.

**Acceptance tests:** template tests (route throttles exist and are below the stage limit; the origin header is set on the API behavior only; WAF parameter wired when set), a Go test that a request without the header is `403` before any store call, and a smoke step against the live stack: the `execute-api` URL refuses, CloudFront works.

## US-18 — Go back and change an answer

**Constraint:** US-12 says a different answer to an answered question is `409 answer_conflict`, and that must stay true for double submits. Changing an answer is a separate, explicit action, never a side effect of `POST /answers`.

**Plan:**
1. **Domain (`quiz/run.go`):** `Run.Change(questionID, value)` returns a new run: the answers before it kept, the changed one replaced, the later ones replayed through `plan()` and kept only if their question is still on the path (conditions refer only to earlier questions, so this is well defined). Invalid input leaves the run unchanged. New errors get an `api.rejections` mapping.
2. **API:** `PUT /sessions/{id}/answers/{questionId}` with `{value}` (starts with `/sessions`, so CloudFront already routes it). Idempotent: the same value again returns the same step. A stale tab is covered by the `version` conditional write, retried from a fresh read as in `Service.Answer`.
3. **Result:** nothing changes in scoring; the result is recomputed from the stored answers (US-13), so no new `ScoringVersion`. A finished quiz can go back too; it is then unfinished until the path is complete again.
4. **Frontend:** a Back button on the question screen (and "Change answers" on the result) shows the previous question with the stored answer marked. `ClientQuestion` needs the given answer for that; it is the user's own answer, not a point or a tag, so the client view rule holds.

**Built (done):** as planned, with these decisions made on the way:
- Answers stay stored in the order given, so a US-12 repeat gets the response it got, unless a change in between opened a follow-up, which the repeat is then sent to (`TestRepeatAfterChangeGoesToTheGap`). A change can leave a gap (a follow-up the new value shows, before kept later answers); `ResumeRun` accepts a gap only where it is an open follow-up, never a skipped plain question. Scores and suggestions read the answers in quiz order, so a result never depends on the order answers were given or changed in, and the golden files of the version then current (v1) were unchanged by US-18.
- Back reads an answered question with `GET /sessions/{id}/answers/{questionId}`; every step carries `back`, the question before it. A `PUT` returns the step after the changed question: the next answered question (marked, so the user can step forward), or the question to answer now, or done.
- The change route shares the answer route's throttle parameters (its own `RouteSettings` entry).

**Acceptance tests:** domain tests over `allPaths` (change every answer at every point: the result equals a fresh run with the new answers; dropped follow-ups are gone), `us15Paths` untouched, store contract and DynamoDB Local for the concurrent change, JS tests for Back, and the US-05 layout walk extended so the Back button is checked at 360 px.

## US-20 — Slovenian and English

**Constraint:** question texts live only in Go (US-10, `TestUS10`), and the current version's golden files freeze the English texts. A language is presentation, never scoring.

**Plan:**
1. **Content (`quiz/content.go`):** every question text, option label, `Topic` and suggestion text gets a Slovenian version next to the English one; a test checks no text is missing in either language and that the Slovenian ones pass the same forbidden-word check. IDs, points and tags do not change, so results do not; the golden files stay English (the default language).
2. **API:** the language is chosen at `POST /sessions` (`{"language":"sl"}`), stored in the session and used by every response. Not `Accept-Language`: US-09 keeps the API from reading client headers, and an explicit choice is testable. Unknown codes are `400`. Old sessions without one are English.
3. **Frontend:** a language switch on the start screen (default from `navigator.language`, read in the browser only); UI strings, `LABELS` and `AREA_NAMES` in both languages in `web/`; `<html lang>` follows. The disclaimer (US-09) gets a Slovenian twin, still static in `index.html`.
4. **README:** run and API sections updated; the original brief is Slovenian, so the reviewer can see both.

**Acceptance tests:** a full run in each language over the Go API (every question and the result in that language, the same scores as in English), the layout walk in Slovenian (longer words at 360 px), and US-10's text check extended to the Slovenian texts.

**Built (done):** as planned, with these decisions made on the way:
- Localizing is a step after scoring: `Run` still computes steps, scores and suggestions in English, and `Bank.LocalizeStep` / `Bank.LocalizeResult` swap only the texts (`internal/quiz/language.go`). The result in another language is the English one with other words, by construction, and `session.Service` applies the session's language to every state and result in one place.
- The Slovenian texts are `TextSL`, `TopicSL`, `LabelSL` and the rules' `TextSL`, each next to its English text. A third language would mean a new field per text; two did not justify a translation table.
- A start body is strict, like an answer's: `{}` or no body is English, `{"language":"sl"}` is Slovenian, an unknown code is `400 unknown_language`, and anything else (personal data included) is `400 invalid_request`, where the MVP ignored the body.
- The DynamoDB item gets an optional `language` attribute: items from before US-20 have none and read as English.
- The page's texts are `data-i18n` keys into `web/i18n.js`, with the English text left in `index.html` for the moment before the script runs. The disclaimer is the exception: twins in `index.html` with `lang`/`data-lang`, and one CSS rule shows the one in `<html lang>`, so no script ever touches it (US-09).
- The language switch is offered only on the start screen; a reload follows the session's language, not the browser's.

## US-19 — Share or save the result

**Decision first:** keep it client-only, or add a share link. *Decided: client-only (`web/share.js`).*
- **Client-only (recommended):** "Copy result" / Web Share API with a short text summary (total, areas, suggestions, disclaimer line), and a print stylesheet so "Save as PDF" works. No new data, no new route, no privacy question. Lost after the session expires unless saved, which is the point of saving.
- **Share link:** a read-only snapshot under a separate random ID (`GET /results/{shareId}`, its own CloudFront behavior and IAM), never the session ID, which can still change answers (US-18). It needs its own TTL, the scoring version, and a decision on how long anonymous results are kept. Only if a link is really needed.

**Acceptance tests:** JS tests for the summary text (in both languages, from `resultView`, computing nothing), the button disabled where the Share API is missing (falls back to copy), and the print stylesheet checked by the CSS reader in `us05_acceptance_test.go`.

## Done when

- Every box of US-18..US-21 is ticked and the summary table says Done
- `go test ./... -count=1`, `go vet ./...` pass and `gofmt -l .` prints nothing; DynamoDB Local run for US-18
- The live stack redeployed (asked for first), `scripts/smoke.sh` and `LIVE_DEMO=1 TestUS17` pass
- README: the stories gone from Unfinished parts, new routes, parameters and resources described
