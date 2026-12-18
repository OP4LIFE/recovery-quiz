// Tests for web/app.js: the start flow (US-01) and resuming a kept session
// (US-04), without a DOM. Run by
// TestJavaScript (node_test.go) with node --test.

import { test } from "node:test";
import assert from "node:assert/strict";
import { ApiError, NETWORK_ERROR } from "../../../web/api.js";
import { NOTICE_SESSION_EXPIRED, createApp, initialState } from "../../../web/app.js";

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
  assert.deepEqual(app.state, { screen: "start", busy: false, error: null, notice: null, session: null, result: null });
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
  assert.deepEqual(app.state, { screen: "question", busy: false, error: null, notice: null, session: started, result: null });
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
  assert.deepEqual(app.state, { screen: "start", busy: false, error: NETWORK_ERROR, notice: null, session: null, result: null });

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

// --- US-04: resume a kept session on load -------------------------------

const keptId = "0d6a4f43-3c1b-4a8e-9d2f-7b5e6c4a3f21";

// memorySessions is a session store (storage.js) in memory.
function memorySessions(id = null) {
  return {
    id,
    get() {
      return this.id;
    },
    set(v) {
      this.id = v;
    },
    clear() {
      this.id = null;
    },
  };
}

const midway = { ...started, sessionId: keptId, progress: { answered: 3, total: 10 } };
const finished = { sessionId: keptId, done: true, progress: { answered: 9, total: 9 } };
const result = { total: 72, label: "fair", areas: [], suggestions: [], scoringVersion: "v1" };

// resumeSetup records every API call; api maps a call name to its reply.
function resumeSetup(api, sessions = memorySessions(keptId)) {
  const calls = [];
  const wrapped = {};
  for (const name of ["startSession", "getSession", "getResult"]) {
    wrapped[name] = (...args) => {
      calls.push([name, ...args]);
      if (!api[name]) {
        throw new Error(`unexpected call ${name}`);
      }
      return api[name](...args);
    };
  }
  const renders = [];
  const app = createApp({ api: wrapped, render: (s) => renders.push(s), sessions });
  return { app, calls, renders, sessions };
}

test("Start keeps the new session's ID", async () => {
  const sessions = memorySessions();
  const { app } = resumeSetup({ startSession: async () => started }, sessions);
  await app.start();
  assert.equal(sessions.id, started.sessionId);
});

test("a failed Start keeps nothing", async () => {
  const sessions = memorySessions();
  const { app } = resumeSetup({ startSession: async () => Promise.reject(new ApiError(0, NETWORK_ERROR)) }, sessions);
  await app.start();
  assert.equal(sessions.id, null);
});

test("resume with nothing kept shows the start screen and calls nothing", async () => {
  const { app, calls, renders } = resumeSetup({}, memorySessions());
  await app.resume();
  assert.deepEqual(calls, []);
  assert.deepEqual(app.state, initialState());
  assert.equal(renders.length, 1, "the start screen is painted");
});

test("resume shows the kept session's current question, as the server has it", async () => {
  const reply = deferred();
  const { app, calls, renders } = resumeSetup({ getSession: () => reply.promise });

  const done = app.resume();
  assert.equal(app.state.screen, "resume", "the loading screen, not the start screen, while it loads");
  assert.equal(app.state.busy, true);

  reply.resolve(midway);
  await done;
  assert.deepEqual(calls, [["getSession", keptId]]);
  assert.deepEqual(app.state, { ...initialState(), screen: "question", session: midway });
  assert.deepEqual(renders.at(-1), app.state);
});

test("resume shows the result when the kept session is finished", async () => {
  const { app, calls } = resumeSetup({ getSession: async () => finished, getResult: async () => result });
  await app.resume();
  assert.deepEqual(calls, [
    ["getSession", keptId],
    ["getResult", keptId],
  ]);
  assert.deepEqual(app.state, { ...initialState(), screen: "result", session: finished, result });
});

test("an expired or unknown session is dropped and the start screen says so", async () => {
  const gone = () => Promise.reject(new ApiError(404, "session_not_found"));
  for (const api of [{ getSession: gone }, { getSession: async () => finished, getResult: gone }]) {
    const { app, sessions } = resumeSetup(api);
    await app.resume();
    assert.equal(sessions.id, null, "the kept ID is dropped");
    assert.deepEqual(app.state, { ...initialState(), notice: NOTICE_SESSION_EXPIRED });
  }
});

test("after an expired session, Start begins a new quiz, keeps it and clears the notice", async () => {
  const { app, sessions, calls } = resumeSetup({
    getSession: () => Promise.reject(new ApiError(404, "session_not_found")),
    startSession: async () => started,
  });
  await app.resume();
  await app.start();
  assert.deepEqual(
    calls.map((c) => c[0]),
    ["getSession", "startSession"],
  );
  assert.equal(sessions.id, started.sessionId);
  assert.equal(app.state.screen, "question");
  assert.equal(app.state.notice, null);
});

test("any other failure keeps the session and offers a retry", async () => {
  for (const err of [new ApiError(0, NETWORK_ERROR), new ApiError(500, "internal_error"), new Error("boom")]) {
    const replies = [Promise.reject(err), Promise.resolve(midway)];
    const { app, sessions, calls } = resumeSetup({ getSession: () => replies.shift() });

    await app.resume();
    assert.equal(sessions.id, keptId, `${err.message}: the session may still exist, so its ID is kept`);
    assert.equal(app.state.screen, "resume", `${err.message}: not sent back to the start`);
    assert.equal(app.state.busy, false);
    assert.equal(app.state.notice, null);
    assert.equal(app.state.error, err.code || NETWORK_ERROR);

    await app.resume(); // Try again
    assert.equal(app.state.screen, "question");
    assert.equal(app.state.error, null, "a retry clears the error");
    assert.equal(calls.length, 2);
  }
});

test("resume does nothing while a request is in flight or once past the start", async () => {
  const reply = deferred();
  const { app, calls } = resumeSetup({ getSession: () => reply.promise });
  const first = app.resume();
  await app.resume();
  reply.resolve(midway);
  await first;
  await app.resume(); // on the question screen now
  assert.equal(calls.length, 1);

  const s = resumeSetup({ startSession: async () => started }, memorySessions());
  await s.app.start();
  await s.app.resume();
  assert.deepEqual(
    s.calls.map((c) => c[0]),
    ["startSession"],
  );
  assert.equal(s.app.state.screen, "question");
});

test("Start does nothing while a kept session is loading", async () => {
  const reply = deferred();
  const { app, calls } = resumeSetup({ getSession: () => reply.promise, startSession: async () => started });
  const loading = app.resume();
  await app.start();
  reply.resolve(midway);
  await loading;
  assert.deepEqual(
    calls.map((c) => c[0]),
    ["getSession"],
  );
});
