// Acceptance tests for US-05: "Mobile friendly", and US-02's "one question
// per screen, with a progress indicator", for the question loop. The real
// app.js and api.js against the real Go API (API_BASE), driven the way
// main.js drives them: a tap on an option is app.answer(value).
//
// The layout itself (360 px, tap targets, no horizontal scrolling, text
// size) is measured in a real browser by us05_acceptance_test.go; here, the
// app must be usable with taps alone. Question texts are never copied here:
// the questions come from the server.

import { test } from "node:test";
import assert from "node:assert/strict";
import { createApi } from "../../../web/api.js";
import { createApp } from "../../../web/app.js";

const base = process.env.API_BASE;
const skip = !base && "API_BASE not set";

// picks choose an option from a question's options: together they take
// different paths through the quiz, follow-ups included.
const picks = {
  first: (options) => options[0],
  last: (options) => options.at(-1),
  middle: (options) => options[Math.floor(options.length / 2)],
};

// newApp is a page: the real app over the real API, recording every render.
function newApp() {
  const renders = [];
  const app = createApp({ api: createApi(globalThis.fetch, base), render: (s) => renders.push(s) });
  return { app, renders };
}

// AC: Responsive layout, usable at a width of 360 px. Usable: a whole run,
// from Start to the result, needs nothing but taps on buttons.
test("US-05 AC1: a whole quiz is done with taps alone, from Start to the result", { skip }, async () => {
  for (const [name, pick] of Object.entries(picks)) {
    const { app } = newApp();
    await app.start();

    let taps = 0;
    while (app.state.screen === "question") {
      assert.equal(app.state.error, null, `${name}: no error at tap ${taps}`);
      await app.answer(pick(app.state.session.question.options).value);
      taps++;
      assert.ok(taps <= 12, `${name}: the quiz ends within 12 questions`);
    }
    assert.ok(taps >= 8, `${name}: ${taps} questions; every path has at least 8`);
    assert.equal(app.state.screen, "result", name);
    assert.equal(app.state.busy, false, name);
    assert.equal(app.state.error, null, name);
    assert.ok(app.state.result.total >= 0 && app.state.result.total <= 100, name);
  }
});

// AC: Tap targets at least 44 px. Big targets get tapped twice: a double
// tap answers once, and the quiz moves on by exactly one question.
test("US-05 AC2: a double tap on an option answers once", { skip }, async () => {
  const { app } = newApp();
  await app.start();
  const first = app.state.session;
  const value = first.question.options[0].value;

  await Promise.all([app.answer(value), app.answer(value)]);
  assert.equal(app.state.session.progress.answered, 1);
  assert.notEqual(app.state.session.question.id, first.question.id);

  // The server agrees: one answer is stored.
  const stored = await createApi(globalThis.fetch, base).getSession(first.sessionId);
  assert.deepEqual(stored, app.state.session);
});

// US-02 AC: One question per screen, with a progress indicator (e.g. "4 / 10").
test("US-02 AC3: each screen is one question, with its progress, until the result", { skip }, async () => {
  for (const [name, pick] of Object.entries(picks)) {
    const { app, renders } = newApp();
    await app.start();

    const seen = [];
    let total = app.state.session.progress.total;
    while (app.state.screen === "question") {
      const { question, progress } = app.state.session;
      // One question at a time: the state holds the current one only.
      assert.equal(typeof question.text, "string");
      assert.equal(progress.answered, seen.length, `${name}: progress counts the answers so far`);
      assert.ok(progress.total >= 8 && progress.total <= 12, `${name}: total ${progress.total}`);
      assert.ok(progress.total <= total, `${name}: the total never grows during a run`);
      total = progress.total;
      assert.ok(!seen.includes(question.id), `${name}: ${question.id} is not asked twice`);
      seen.push(question.id);

      const before = renders.length;
      await app.answer(pick(question.options).value);
      // While the answer is in flight the question stays (busy); the next
      // render after it shows the next question or the result.
      assert.ok(renders.slice(before).some((s) => s.busy && s.session.question.id === question.id), name);
    }
    assert.equal(app.state.screen, "result", name);
    assert.equal(app.state.session.progress.answered, seen.length, `${name}: every question counted`);
    assert.equal(app.state.session.progress.total, seen.length, `${name}: the total was right by the end`);
  }
});
