// Acceptance test for US-12's frontend criterion: "The frontend disables the
// button while a request is in flight". The real app.js and api.js against
// the real Go API (API_BASE), driven the way main.js drives them. A fetch
// wrapper holds each request until the test lets it go, so the test can look
// at the state while it is in flight. main.js disables every button while
// state.busy is set; us12_acceptance_test.go checks that it does.
//
// The server side (a repeat is safe, a conflict is a 409, concurrent answers
// move the quiz once) is pinned in internal/api/us12_acceptance_test.go.
// Question texts are never copied here: the questions come from the server.

import { test } from "node:test";
import assert from "node:assert/strict";
import { createApi } from "../../../web/api.js";
import { createApp } from "../../../web/app.js";

const base = process.env.API_BASE;
const skip = !base && "API_BASE not set";

// gate wraps fetch: every request waits until release() is called, and
// requests counts what was sent.
function gate() {
  const requests = [];
  let open;
  let opened = new Promise((r) => (open = r));
  return {
    requests,
    async fetch(url, init) {
      requests.push(`${(init && init.method) || "GET"} ${new URL(url).pathname.replace(/[0-9a-f-]{36}/, "{id}")}`);
      await opened;
      return fetch(url, init);
    },
    release() {
      open();
      opened = new Promise((r) => (open = r));
    },
  };
}

// AC: The frontend disables the button while a request is in flight.
test("US-12 AC4: while a request is in flight the app is busy, and more taps send nothing", { skip }, async () => {
  const g = gate();
  const app = createApp({ api: createApi(g.fetch, base), render: () => {} });

  // Start: busy until the session is created; more clicks create nothing.
  const starting = app.start();
  assert.equal(app.state.busy, true, "busy while Start is in flight");
  await app.start();
  await app.start();
  g.release();
  await starting;
  assert.deepEqual(g.requests, ["POST /sessions"], "one session, however many clicks");
  assert.equal(app.state.busy, false);

  // Each answer: busy, the tapped option marked as sending, and any tap
  // meanwhile (on the same option or another) sends nothing.
  let answered = 0;
  while (app.state.screen === "question") {
    const { question, progress } = app.state.session;
    const value = question.options[0].value;
    g.requests.length = 0;

    const sending = app.answer(value);
    assert.equal(app.state.busy, true, `question ${answered + 1}: busy while the answer is in flight`);
    assert.equal(app.state.answering, value);
    for (const o of question.options) {
      await app.answer(o.value);
    }
    g.release();
    if (progress.answered + 1 === progress.total) {
      // The last answer also loads the result: still busy until it is in.
      await new Promise((r) => setTimeout(r, 50));
      assert.equal(app.state.busy, true, "busy while the result loads");
      g.release();
    }
    await sending;
    answered++;

    assert.equal(app.state.busy, false, `question ${answered}: enabled again once the reply is in`);
    assert.equal(g.requests.filter((r) => r.startsWith("POST")).length, 1, `question ${answered}: one answer sent`);
    assert.ok(answered <= 12);
  }
  assert.equal(app.state.screen, "result");
  assert.ok(answered >= 8, `${answered} questions`);
});
