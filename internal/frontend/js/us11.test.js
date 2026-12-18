// Acceptance test for US-11's frontend criterion: "The frontend shows a
// friendly message and lets the user retry". The real app.js and api.js
// against the real Go API (API_BASE), driven the way main.js drives them: a
// tap on an option is app.answer(value). A fetch wrapper stands in for a bad
// network. main.js turns the error code into its message; that it does is
// checked by us11_acceptance_test.go.
//
// The server side (every refusal is a 4xx with a stable code, the session
// stays unchanged) is pinned in internal/api/us11_acceptance_test.go.
// Question texts are never copied here: the questions come from the server.

import { test } from "node:test";
import assert from "node:assert/strict";
import { NETWORK_ERROR, createApi } from "../../../web/api.js";
import { createApp } from "../../../web/app.js";

const base = process.env.API_BASE;
const skip = !base && "API_BASE not set";

// network wraps fetch: fail(mode) makes the next answer POST fail, either
// before it reaches the server ("down") or after the server stored it
// ("lost reply").
function network() {
  let next = null;
  const posts = [];
  async function wrapped(url, init) {
    const isAnswer = init && init.method === "POST" && String(url).endsWith("/answers");
    if (isAnswer) {
      posts.push(JSON.parse(init.body));
    }
    if (isAnswer && next) {
      const mode = next;
      next = null;
      if (mode === "down") {
        throw new TypeError("fetch failed");
      }
      await fetch(url, init); // the server stores it, the reply is lost
      throw new TypeError("network connection lost");
    }
    return fetch(url, init);
  }
  return { fetch: wrapped, posts, fail: (mode) => (next = mode) };
}

function newApp(fetchFn) {
  return createApp({ api: createApi(fetchFn, base), render: () => {} });
}

const server = () => createApi(globalThis.fetch, base);

// AC: The frontend shows a friendly message and lets the user retry.
test("US-11 AC5: a refused or failed answer shows an error on the same question, and a tap retries", { skip }, async () => {
  for (const [name, refuse] of [
    ["no connection", (net, app) => (net.fail("down"), app.answer(app.state.session.question.options[0].value))],
    ["a lost reply", (net, app) => (net.fail("lost reply"), app.answer(app.state.session.question.options[0].value))],
    ["an invalid option", (_, app) => app.answer("no-such-option")],
  ]) {
    const net = network();
    const app = newApp(net.fetch);
    await app.start();
    await app.answer(app.state.session.question.options.at(-1).value); // into the quiz
    const before = app.state.session;

    await refuse(net, app);

    // The question stays, with an error code main.js turns into a message,
    // and nothing is in flight: the options can be tapped again.
    assert.equal(app.state.screen, "question", name);
    assert.deepEqual(app.state.session, before, `${name}: the same question, with the same progress`);
    assert.equal(app.state.error, name === "an invalid option" ? "invalid_option" : NETWORK_ERROR, name);
    assert.equal(app.state.busy, false, `${name}: the options are enabled again`);

    // A tap on an option retries, and the quiz moves on by exactly one
    // question, even when the lost answer had been stored.
    await app.answer(before.question.options[0].value);
    assert.equal(app.state.error, null, `${name}: the retry clears the error`);
    assert.equal(app.state.session.progress.answered, before.progress.answered + 1, `${name}: moved on by one`);
    assert.deepEqual(await server().getSession(before.sessionId), app.state.session, `${name}: the server agrees`);

    // And the rest of the quiz goes on as usual, to the result.
    let taps = 0;
    while (app.state.screen === "question" && taps++ < 12) {
      await app.answer(app.state.session.question.options[0].value);
      assert.equal(app.state.error, null, name);
    }
    assert.equal(app.state.screen, "result", name);
  }
});
