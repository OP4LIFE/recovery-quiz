# CLAUDE.md

Recovery Quiz: a web quiz on training and recovery that, in 2–3 minutes, gives an anonymous user an overall score (0–100), a score per area and 2–3 explained suggestions. Backend in Go, serverless on AWS (Lambda + API Gateway HTTP API + DynamoDB, deployed with SAM). Static frontend on S3 + CloudFront.

## Where things are

- `docs/README.md`: overview, MVP scope, personas
- `docs/mvp-plan.md`: stack, architecture, draft API, data model, build order (milestones M1–M6 and the story order within each)
- `docs/user-stories.md`: US-01..US-21 with acceptance criteria. Ticked boxes (`[x]`) are done; update them as part of each story
- `internal/quiz/`: the domain core (no AWS):
  - `question.go`: `Area`, `Kind`, `Tag`, `Option`, `Condition`, `Question` (`ShowIf` makes it a follow-up), validation
  - `bank.go`: immutable, validated, ordered `Bank`; a condition may only refer to an earlier question
  - `content.go`: the question content, tags (`Tag*` constants, `KnownTags`), `MinQuestions`/`MaxQuestions`, `DefaultBank()`
  - `run.go`: `Run`, one user's answers in order; `Submit` is the only way forward; `ResumeRun` replays stored answers through the same checks; `plan()` is the one place that decides order and branching
  - `step.go`: `Step`/`ClientQuestion`/`ClientOption`, the client view (no points, tags or other questions)
  - `suggest.go`: `Run.Suggestions` (finished runs only): `suggestionRules` (tag rules + one fallback per area, stable IDs), ranking (weakest area, most points lost, rule order), 2–3 results (`MinSuggestions`/`MaxSuggestions`), each with `Because` reasons quoting `Question.Topic: option label`
  - `score.go`: `Run.Score` (finished runs only, else `ErrNotFinished`): area scores against the path's maximum, `TotalFrom` (weighted average, `areaWeights`), `LabelFor` (total → `Label` code via `labelBands`), half-up integer rounding
  - `result.go`: `ScoringVersion` (`"v1"`), `Run.Result(version)` (score + suggestions + version, the `GET /result` body); other versions fail with `ErrUnsupportedScoringVersion`
  - `testdata/rules_<v>.golden`, `testdata/results_<v>.golden`: freeze a scoring version (`result_golden_test.go`)

- `internal/api/`: transport layer, standard library only (no AWS): `DecodeAnswer` (strict body parsing), `ErrorFor` (domain error → status, stable `Code*`, fixed message), `SubmitAnswer` (decode + `Run.Submit` + next `Step`). M3 handlers call it and add storage

Not built yet: Lambda handlers + DynamoDB (M3), SAM template (M4), frontend (M5), the top-level README (M6). Check `docs/mvp-plan.md` for the planned order before starting a story.

## Commands

```
go test ./... -count=1
go vet ./...
gofmt -l .        # must print nothing
```

Module name is `recoveryquiz` (`go 1.23` in `go.mod`). Standard library only so far.

## Rules for the domain code

- **The server decides.** The question bank, branching and scoring live only in Go. Clients see only `Step`; never add points, tags, areas or other questions to the client view. Question texts must not be copied into non-Go files (a test checks this).
- **Deterministic (US-13).** No map iteration order, `time` or `rand` in anything that affects questions, scores or suggestions. Results must be recomputable from stored answers. A test enforces an import allowlist (`allowedImports`) and forbids `range` over maps, goroutines and `select` in `internal/quiz`.
- **Scoring versions are frozen.** Any change that can alter a result (points, tags, labels on options, topics, weights, label bands, suggestion rules or texts, ranking, rounding, branching) fails `TestGoldenRules`/`TestGoldenResults`. Never edit a recorded golden file: bump `ScoringVersion` and run `go test ./internal/quiz -run TestGolden -update` (it refuses to overwrite). Retiring a version removes its golden files.
- **Stored IDs are forever.** Question IDs and option values end up in sessions: never rename or remove a released one; add new ones.
- **Content limits.** Every path through the quiz has 8–12 questions across sleep, training, wellbeing and stress. Answers are single choice or a scale, never free text. General habits only: no diagnoses, medication, supplements, doses or personal data.
- **Tags are constants.** Suggestion rules refer to `Tag*` constants, so a typo fails to compile. Add new tags to `KnownTags`, and give every tag a rule in `suggestionRules` (a test checks). A new question needs a unique `Topic`. Suggestion IDs are stored-forever like question IDs.
- **Invalid input leaves state unchanged.** Rejected submits must not modify a `Run`.
- **New domain errors need a mapping.** Every exported `Err*` in `internal/quiz` must be listed in `api.rejections` with a 4xx and in `domainErrors` in `errors_test.go` (a test parses the package to enforce this). Error codes are stable; messages are fixed sentences that never echo input.

## Tests

- Table-driven unit tests per file (`*_test.go`).
- `us15_acceptance_test.go` is the regression net for rule changes: hand-worked scores and `us15Paths`, the exact question sequence of every path. A new branch or follow-up must update `us15Paths` on purpose.
- `paths_test.go` has `allPaths`, which walks every distinct path through a bank. Tests over "every run" must use it, so new follow-ups are covered automatically.
- One acceptance test file per story, `usNN_acceptance_test.go`, with one test per acceptance criterion, run against the real `DefaultBank()`. Put it in the package the story is about (US-11's is in `internal/api`, with its own small path walker because `allPaths` is internal to `quiz`). When a criterion needs HTTP or the frontend, pin the domain contract now and note what the later milestone must check.

## Git workflow

- One branch per story from `main`: `us-NN`. Make small microcommits there as each piece lands.
- Before finishing: `gofmt -l .` empty, `go vet ./...` and `go test ./... -count=1` pass.
- Squash into one commit on `main`: `git switch main && git merge --squash us-NN`, message `US-NN: <summary>` with a bullet-list body, then `git branch -D us-NN`.
- Write multi-line commit messages with a Bash heredoc (`git commit -F - <<'EOF'`); piping a PowerShell here-string to `git commit -F -` fails.
- No remote yet; don't push unless asked.

## Repo hygiene

- Never commit secrets or local config (`.env*`, keys, `samconfig.toml`, `credentials*`); the repo will be public (US-17). The SAM template takes parameters, never account IDs or keys.
- The assignment brief (`*.pdf`) stays out of the repo.
- Line endings are LF (`.gitattributes`).
- Docs and code are in English; the original brief is Slovenian.
