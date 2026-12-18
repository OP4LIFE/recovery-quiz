// Tests for web/app.js: the start flow (US-01) without a DOM. Run by
// TestJavaScript (node_test.go) with node --test.

import { test } from "node:test";
import assert from "node:assert/strict";
import { ApiError, NETWORK_ERROR } from "../../../web/api.js";
import { createApp, initialState } from "../../../web/app.js";

const started = {
  sessionId: "4f8b2c1e-1d2a-4c3b-9e8f-0a1b2c3d4e5f",
  done: false,
  question: { id: "q", kind: "single", text: "Made-up question?", options: [{ value: "a", label: "A" }] },
  progress: { answered: 0, total: 9 },
};

// deferred is a promise the test settles by hand.
function deferred() {
  let resolve, reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function setup(startSession) {
  const renders = [];
  const app = createApp({ api: { startSession }, render: (s) => renders.push(s) });
  return { app, renders };
}

test("the app opens on the start screen, with nothing in flight", () => {
  const { app, renders } = setup(async () => started);
  app.show();
  assert.deepEqual(renders, [initialState()]);
  assert.deepEqual(app.state, { screen: "start", busy: false, error: null, session: null });
});

test("Start shows busy, creates a session and moves to its first question", async () => {
  const reply = deferred();
  let calls = 0;
  const { app, renders } = setup(() => {
    calls++;
    return reply.promise;
  });

  const done = app.start();
  assert.equal(app.state.busy, true, "busy while the request is in flight");
  assert.equal(app.state.screen, "start");

  reply.resolve(started);
  await done;
  assert.equal(calls, 1);
  assert.deepEqual(app.state, { screen: "question", busy: false, error: null, session: started });
  assert.deepEqual(renders.at(-1), app.state, "every change is rendered");
});

test("clicking Start again while it is in flight creates no second session", async () => {
  const reply = deferred();
  let calls = 0;
  const { app } = setup(() => {
    calls++;
    return reply.promise;
  });

  const first = app.start();
  await app.start();
  await app.start();
  reply.resolve(started);
  await first;
  await app.start(); // already past the start screen
  assert.equal(calls, 1);
});

test("a failed Start stays on the start screen with the error code, and can be retried", async () => {
  const replies = [Promise.reject(new ApiError(0, NETWORK_ERROR)), Promise.resolve(started)];
  const { app } = setup(() => replies.shift());

  await app.start();
  assert.deepEqual(app.state, { screen: "start", busy: false, error: NETWORK_ERROR, session: null });

  await app.start();
  assert.equal(app.state.screen, "question");
  assert.equal(app.state.error, null, "a retry clears the error");
});

test("an unexpected failure is shown as a network error", async () => {
  const { app } = setup(async () => {
    throw new Error("boom");
  });
  await app.start();
  assert.equal(app.state.error, NETWORK_ERROR);
});
