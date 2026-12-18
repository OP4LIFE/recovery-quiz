// Acceptance tests for US-04: "Survive a page refresh". The real app.js,
// api.js and storage.js against the real Go API (API_BASE), with a Web
// Storage object in memory standing in for the browser's localStorage.
// A "page load" is what main.js does: a new app over the same storage,
// then resume().
//
// us04_acceptance_test.go runs each criterion's test by its "US-04 ACn"
// name; TestJavaScript runs them all. Question texts are never copied here:
// the questions come from the server.

import { test } from "node:test";
import assert from "node:assert/strict";
import { createApi } from "../../../web/api.js";
import { NOTICE_SESSION_EXPIRED, createApp } from "../../../web/app.js";
import { SESSION_KEY, createSessionStore } from "../../../web/storage.js";

const base = process.env.API_BASE;
const skip = !base && "API_BASE not set";

// browser is one browser profile: its localStorage outlives every page load.
function browser() {
  const items = new Map();
  const localStorage = {
    getItem: (k) => (items.has(k) ? items.get(k) : null),
    setItem: (k, v) => items.set(k, String(v)),
    removeItem: (k) => items.delete(k),
  };
  return {
    items,
    // load opens the page: a fresh app, as main.js creates it, that resumes.
    async load() {
      const app = createApp({
        api: createApi(globalThis.fetch, base),
        render: () => {},
        sessions: createSessionStore(() => localStorage),
      });
      await app.resume();
      return app;
    },
  };
}

// answer posts the first option of the current question straight to the API,
// from another "tab": the page under test only ever loads.
async function answer(state) {
  const q = state.question;
  const res = await fetch(`${base}/sessions/${state.sessionId}/answers`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Accept: "application/json" },
    body: JSON.stringify({ questionId: q.id, value: q.options[0].value }),
  });
  assert.equal(res.status, 200);
  return res.json();
}

// AC: The session ID is kept in localStorage.
test("US-04 AC1: the session ID is kept in localStorage, and only that", { skip }, async () => {
  const b = browser();
  const page = await b.load();
  assert.equal(page.state.screen, "start");
  assert.equal(b.items.size, 0, "nothing is kept before Start");

  await page.start();
  assert.equal(page.state.screen, "question");
  assert.deepEqual([...b.items], [[SESSION_KEY, page.state.session.sessionId]]);

  // The ID alone is enough to come back: a refresh lands on the same session.
  const again = await b.load();
  assert.equal(again.state.session.sessionId, page.state.session.sessionId);
});

// AC: On load, the frontend asks the server for the session state and shows
// the current question (or the result if the quiz is finished).
test("US-04 AC2: a refresh shows the current question at every step, then the result", { skip }, async () => {
  const b = browser();
  const first = await b.load();
  await first.start();

  let state = first.state.session;
  let steps = 0;
  while (!state.done) {
    const page = await b.load();
    assert.equal(page.state.screen, "question", `step ${steps}`);
    assert.deepEqual(page.state.session, state, `step ${steps}: the server's current question and progress`);
    state = await answer(state);
    steps++;
    assert.ok(steps <= 12, "the quiz ends within 12 questions");
  }
  assert.ok(steps >= 8, `${steps} questions; every path has at least 8`);

  const done = await b.load();
  assert.equal(done.state.screen, "result");
  assert.equal(done.state.session.done, true);
  assert.equal(typeof done.state.result.total, "number");
  assert.ok(done.state.result.total >= 0 && done.state.result.total <= 100);

  // Refreshing a finished quiz shows the same result again.
  const later = await b.load();
  assert.deepEqual(later.state.result, done.state.result);
});

// AC: An expired or unknown session starts a new quiz cleanly, with a short
// notice. US04_EXPIRED_ID is a session the Go test stored already expired.
test("US-04 AC3: an expired or unknown session starts a new quiz cleanly, with a notice", { skip }, async () => {
  const gone = ["0d6a4f43-3c1b-4a8e-9d2f-7b5e6c4a3f21"];
  if (process.env.US04_EXPIRED_ID) {
    gone.push(process.env.US04_EXPIRED_ID);
  }
  for (const id of gone) {
    const b = browser();
    b.items.set(SESSION_KEY, id);

    const page = await b.load();
    assert.equal(page.state.screen, "start", id);
    assert.equal(page.state.notice, NOTICE_SESSION_EXPIRED, id);
    assert.equal(page.state.error, null, `${id}: a notice, not an error`);
    assert.equal(page.state.session, null);
    assert.equal(b.items.size, 0, `${id}: the dead ID is dropped`);

    // Start begins a new quiz at its first question, and the notice goes.
    await page.start();
    assert.equal(page.state.screen, "question");
    assert.equal(page.state.notice, null);
    assert.equal(page.state.session.progress.answered, 0);
    assert.notEqual(page.state.session.sessionId, id);
    assert.deepEqual([...b.items], [[SESSION_KEY, page.state.session.sessionId]]);

    // A refresh now resumes the new quiz, with no notice.
    const again = await b.load();
    assert.equal(again.state.screen, "question");
    assert.equal(again.state.notice, null);
  }
});
