// Acceptance test for US-18's frontend criterion: "The frontend has a Back
// button that shows the previous question with the given answer marked".
// The real app.js and api.js against the real Go API (API_BASE), driven the
// way main.js drives them: Back and Change answers are app.back(), a tap on
// an option is app.answer(value). How main.js draws the Back button and the
// marked answer, and that both fit 360 px, is checked by
// us18_acceptance_test.go. Question texts come from the server, never from
// here.

import { test } from "node:test";
import assert from "node:assert/strict";
import { createApi } from "../../../web/api.js";
import { createApp } from "../../../web/app.js";

const base = process.env.API_BASE;
const skip = !base && "API_BASE not set";

function newApp() {
  return createApp({ api: createApi(globalThis.fetch, base), render: () => {} });
}

// tap answers the question on screen with option i (or the last one).
async function tap(app, i) {
  const { options } = app.state.session.question;
  await app.answer(options[Math.min(i, options.length - 1)].value);
  assert.equal(app.state.error, null);
}

test("US-18 AC5: Back shows each previous question with the answer given marked, back to the first", { skip }, async () => {
  const app = newApp();
  await app.start();
  assert.equal(app.state.session.back, undefined, "no Back on the first question");

  // Answer five questions, each with a different option where it can.
  const given = [];
  for (let i = 0; i < 5; i++) {
    const q = app.state.session.question;
    given.push({ id: q.id, value: q.options[i % q.options.length].value });
    await tap(app, i % q.options.length);
  }
  const current = app.state.session;

  // Back, again and again: each previous question in turn, its answer
  // marked, its progress, until the first, which has no Back.
  for (let i = given.length - 1; i >= 0; i--) {
    await app.back();
    const { question, progress, back } = app.state.session;
    assert.equal(app.state.screen, "question");
    assert.equal(question.id, given[i].id, `Back ${given.length - i} shows the question before`);
    assert.equal(question.answer, given[i].value, "with the answer given marked");
    assert.equal(progress.answered, i, "and where it is in the quiz");
    assert.equal(back, i === 0 ? undefined : given[i - 1].id);
  }

  // Tapping the marked answers again steps forward through them, changing
  // nothing, back to the question that was on screen.
  for (let i = 0; i < given.length; i++) {
    await app.answer(app.state.session.question.answer);
  }
  assert.deepEqual(app.state.session, current, "back where the quiz was, nothing changed");
});

test("US-18 AC5: changing an answer after Back, and Change answers on the result, end at a recomputed result", { skip }, async () => {
  const app = newApp();
  await app.start();
  while (app.state.screen === "question") {
    await tap(app, 0);
  }
  assert.equal(app.state.screen, "result");
  const first = app.state.result;

  // Change answers: the last question, its answer marked.
  const last = app.state.session.back;
  await app.back();
  assert.equal(app.state.screen, "question");
  assert.equal(app.state.session.question.id, last);
  assert.equal(app.state.session.question.answer, app.state.session.question.options[0].value);

  // Back to every question and pick its last option instead: each change
  // shows the next question (marked, or new when a follow-up is asked
  // now), until the result, recomputed from the changed answers.
  while (app.state.session.back) {
    await app.back();
  }
  let taps = 0;
  while (app.state.screen === "question") {
    await tap(app, 99);
    assert.ok(++taps <= 12, "at most 12 questions");
  }
  assert.equal(app.state.screen, "result");
  assert.notDeepEqual(app.state.result, first, "the result follows the new answers");

  // The server agrees: a fresh page with the same session shows it.
  const reloaded = createApp({ api: createApi(globalThis.fetch, base), render: () => {}, sessions: { get: () => app.state.session.sessionId, set() {}, clear() {} } });
  await reloaded.resume();
  assert.deepEqual(reloaded.state.result, app.state.result);
});
