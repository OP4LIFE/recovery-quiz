// Tests for web/app.js: the start flow (US-01), resuming a kept session
// (US-04) and the question loop, without a DOM. Run by
// TestJavaScript (node_test.go) with node --test.

import { test } from "node:test";
import assert from "node:assert/strict";
import { ApiError, NETWORK_ERROR } from "../../../web/api.js";
import { NOTICE_QUIZ_MOVED_ON, NOTICE_SESSION_EXPIRED, createApp, initialState } from "../../../web/app.js";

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
  assert.deepEqual(app.state, { language: "en", screen: "start", busy: false, error: null, notice: null, session: null, result: null, answering: null });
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
  assert.deepEqual(app.state, { language: "en", screen: "question", busy: false, error: null, notice: null, session: started, result: null, answering: null });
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
  assert.deepEqual(app.state, { language: "en", screen: "start", busy: false, error: NETWORK_ERROR, notice: null, session: null, result: null, answering: null });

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
  for (const name of ["startSession", "getSession", "getResult", "answer", "getAnswer", "change"]) {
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

// --- The question loop: answer, next question, result --------------------

const q1 = { id: "q1", kind: "single_choice", text: "Made-up first?", options: [{ value: "a", label: "A" }, { value: "b", label: "B" }] };
const q2 = { id: "q2", kind: "scale", text: "Made-up second?", options: [{ value: "1", label: "1" }, { value: "2", label: "2" }] };
const atQ1 = { sessionId: keptId, done: false, question: q1, progress: { answered: 0, total: 2 } };
const atQ2 = { sessionId: keptId, done: false, question: q2, progress: { answered: 1, total: 2 } };
const atEnd = { sessionId: keptId, done: true, progress: { answered: 2, total: 2 } };

// loopSetup is an app on the question screen at state (resumed from it).
async function loopSetup(api, at = atQ1) {
  const s = resumeSetup({ getSession: async () => at, ...api });
  await s.app.resume();
  s.calls.length = 0;
  return s;
}

test("answering sends the current question's ID and the value, then shows the next question", async () => {
  const reply = deferred();
  const { app, calls, renders } = await loopSetup({ answer: () => reply.promise });

  const done = app.answer("b");
  assert.equal(app.state.busy, true, "busy while the answer is in flight");
  assert.equal(app.state.answering, "b", "the tapped option is known while it is sent");
  assert.equal(app.state.session, atQ1, "the question stays until the server answers");

  reply.resolve(atQ2);
  await done;
  assert.deepEqual(calls, [["answer", keptId, "q1", "b"]]);
  assert.deepEqual(app.state, { ...initialState(), screen: "question", session: atQ2 });
  assert.deepEqual(renders.at(-1), app.state);
});

test("the last answer loads the result and shows it", async () => {
  const { app, calls } = await loopSetup({ answer: async () => atEnd, getResult: async () => result }, atQ2);
  await app.answer("2");
  assert.deepEqual(calls, [
    ["answer", keptId, "q2", "2"],
    ["getResult", keptId],
  ]);
  assert.deepEqual(app.state, { ...initialState(), screen: "result", session: atEnd, result });
});

test("taps while an answer is in flight send nothing", async () => {
  const reply = deferred();
  const { app, calls } = await loopSetup({ answer: () => reply.promise });
  const first = app.answer("a");
  await app.answer("a");
  await app.answer("b");
  reply.resolve(atQ2);
  await first;
  assert.equal(calls.length, 1, "one tap, one request");
  assert.equal(app.state.session, atQ2, "and the quiz moved on once");
});

test("answer does nothing off the question screen", async () => {
  const { app, calls } = resumeSetup({ startSession: async () => started }, memorySessions());
  await app.answer("a"); // start screen
  const done = resumeSetup({ getSession: async () => finished, getResult: async () => result });
  await done.app.resume();
  done.calls.length = 0;
  await done.app.answer("a"); // result screen
  assert.deepEqual(calls, []);
  assert.deepEqual(done.calls, []);
});

test("a failed answer keeps the question with the error, and tapping again retries", async () => {
  for (const err of [new ApiError(0, NETWORK_ERROR), new ApiError(500, "internal_error"), new ApiError(400, "invalid_option"), new Error("boom")]) {
    const replies = [Promise.reject(err), Promise.resolve(atQ2)];
    const { app, calls, sessions } = await loopSetup({ answer: () => replies.shift() });

    await app.answer("a");
    assert.deepEqual(app.state, { ...initialState(), screen: "question", session: atQ1, error: err.code || NETWORK_ERROR }, err.message);
    assert.equal(sessions.id, keptId, `${err.message}: the session is kept`);

    await app.answer("a");
    assert.equal(app.state.session, atQ2, `${err.message}: the retry went through`);
    assert.equal(app.state.error, null, `${err.message}: and cleared the error`);
    assert.equal(calls.length, 2);
  }
});

test("an expired session while answering starts over with the notice", async () => {
  const gone = () => Promise.reject(new ApiError(404, "session_not_found"));
  for (const api of [{ answer: gone }, { answer: async () => atEnd, getResult: gone }]) {
    const { app, sessions } = await loopSetup(api);
    await app.answer("a");
    assert.equal(sessions.id, null);
    assert.deepEqual(app.state, { ...initialState(), notice: NOTICE_SESSION_EXPIRED });
  }
});

test("an answer the session is past reloads where the session is, with a notice", async () => {
  for (const code of ["answer_conflict", "not_current_question", "quiz_finished"]) {
    const { app, calls } = await loopSetup({
      answer: () => Promise.reject(new ApiError(409, code)),
      getSession: async () => atQ2,
    });
    await app.answer("b");
    assert.deepEqual(
      calls.map((c) => c[0]),
      ["answer", "getSession"],
      code,
    );
    assert.deepEqual(app.state, { ...initialState(), screen: "question", session: atQ2, notice: NOTICE_QUIZ_MOVED_ON }, code);

    // The notice goes as soon as the next answer is sent.
    const pending = app.answer("1");
    assert.equal(app.state.notice, null, code);
    await pending;
  }

  // Finished in another tab: the reload lands on the result.
  let at = atQ2;
  const { app } = await loopSetup({
    answer: async () => {
      throw new ApiError(409, "quiz_finished");
    },
    getSession: async () => at,
    getResult: async () => result,
  });
  at = atEnd;
  await app.answer("1");
  assert.deepEqual(app.state, { ...initialState(), screen: "result", session: atEnd, result, notice: NOTICE_QUIZ_MOVED_ON });
});

test("a result that fails to load after the last answer offers Try again on the resume screen", async () => {
  const results = [Promise.reject(new ApiError(0, NETWORK_ERROR)), Promise.resolve(result)];
  let at = atQ2;
  const { app, sessions } = await loopSetup({
    answer: async () => {
      at = atEnd;
      return atEnd;
    },
    getSession: async () => at,
    getResult: () => results.shift(),
  });
  // loopSetup resumed at atQ2 (at was atQ2 then).
  await app.answer("1");
  assert.equal(app.state.screen, "resume");
  assert.equal(app.state.error, NETWORK_ERROR);
  assert.equal(sessions.id, keptId, "the finished session is kept");

  await app.resume(); // Try again
  assert.deepEqual(app.state, { ...initialState(), screen: "result", session: atEnd, result });
});

// --- Back and changing an answer (US-18) ------------------------------------

const atQ2Back = { ...atQ2, back: "q1" };
const atEndBack = { ...atEnd, back: "q2" };
const reviewQ1 = { sessionId: keptId, done: false, question: { ...q1, answer: "a" }, progress: { answered: 0, total: 2 } };
const reviewQ2 = { sessionId: keptId, done: false, question: { ...q2, answer: "1" }, progress: { answered: 1, total: 2 }, back: "q1" };

test("Back shows the previous question with the given answer, and nothing is sent until a tap", async () => {
  const reply = deferred();
  const { app, calls, renders } = await loopSetup({ getAnswer: () => reply.promise }, atQ2Back);

  const done = app.back();
  assert.equal(app.state.busy, true, "busy while it loads");
  reply.resolve(reviewQ1);
  await done;
  assert.deepEqual(calls, [["getAnswer", keptId, "q1"]]);
  assert.deepEqual(app.state, { ...initialState(), screen: "question", session: reviewQ1 });
  assert.deepEqual(renders.at(-1), app.state);
});

test("Back does nothing on the first question, while busy, or off the question and result screens", async () => {
  const first = await loopSetup({}, atQ1);
  await first.app.back();
  assert.deepEqual(first.calls, [], "the first question has no Back");

  const reply = deferred();
  const busy = await loopSetup({ getAnswer: () => reply.promise }, atQ2Back);
  const pending = busy.app.back();
  await busy.app.back();
  await busy.app.answer("1");
  reply.resolve(reviewQ1);
  await pending;
  assert.equal(busy.calls.length, 1, "one tap, one request");

  const start = resumeSetup({}, memorySessions());
  await start.app.back();
  assert.deepEqual(start.calls, []);
});

test("a tap on a question shown again changes that answer and shows the step after it", async () => {
  // The same value keeps the answer; another one changes it. Either way the
  // change request is sent, never a new answer.
  for (const value of ["a", "b"]) {
    const { app, calls } = await loopSetup({ change: async () => reviewQ2 }, reviewQ1);
    await app.answer(value);
    assert.deepEqual(calls, [["change", keptId, "q1", value]], value);
    assert.deepEqual(app.state, { ...initialState(), screen: "question", session: reviewQ2 }, value);
  }
  // The step after may be a new question (a follow-up the change asks for)
  // or the result, which is reloaded.
  const { app, calls } = await loopSetup({ change: async () => atEndBack, getResult: async () => result }, reviewQ2);
  await app.answer("2");
  assert.deepEqual(calls, [
    ["change", keptId, "q2", "2"],
    ["getResult", keptId],
  ]);
  assert.deepEqual(app.state, { ...initialState(), screen: "result", session: atEndBack, result });
});

test("Change answers on the result goes back to the last question", async () => {
  const { app, calls } = await loopSetup({ getResult: async () => result, getAnswer: async () => reviewQ2 }, atEndBack);
  assert.equal(app.state.screen, "result");
  calls.length = 0;
  await app.back();
  assert.deepEqual(calls, [["getAnswer", keptId, "q2"]]);
  assert.deepEqual(app.state, { ...initialState(), screen: "question", session: reviewQ2, result });
});

test("a failed Back keeps the screen with the error, and Back can be tapped again", async () => {
  const replies = [Promise.reject(new ApiError(0, NETWORK_ERROR)), Promise.resolve(reviewQ1)];
  const { app } = await loopSetup({ getAnswer: () => replies.shift() }, atQ2Back);
  await app.back();
  assert.deepEqual(app.state, { ...initialState(), screen: "question", session: atQ2Back, error: NETWORK_ERROR });
  await app.back();
  assert.equal(app.state.session, reviewQ1);
  assert.equal(app.state.error, null);

  const failed = await loopSetup({ getResult: async () => result, getAnswer: () => Promise.reject(new ApiError(500, "internal_error")) }, atEndBack);
  await failed.app.back();
  assert.equal(failed.app.state.screen, "result", "the result stays");
  assert.equal(failed.app.state.error, "internal_error");
});

test("a question that no longer has an answer reloads where the session is, with a notice", async () => {
  const back = await loopSetup({ getAnswer: () => Promise.reject(new ApiError(409, "not_answered")), getSession: async () => atQ2Back }, atQ2Back);
  await back.app.back();
  assert.deepEqual(back.app.state, { ...initialState(), screen: "question", session: atQ2Back, notice: NOTICE_QUIZ_MOVED_ON });

  // Resumed at reviewQ1 (as if Back was tapped); the session has moved on.
  let at = reviewQ1;
  const { app, calls } = await loopSetup({ change: () => Promise.reject(new ApiError(409, "not_answered")), getSession: async () => at }, reviewQ1);
  at = atQ2;
  await app.answer("b");
  assert.deepEqual(
    calls.map((c) => c[0]),
    ["change", "getSession"],
  );
  assert.deepEqual(app.state, { ...initialState(), screen: "question", session: atQ2, notice: NOTICE_QUIZ_MOVED_ON });
});

test("an expired session on Back or a change starts over with the notice", async () => {
  const gone = () => Promise.reject(new ApiError(404, "session_not_found"));
  const back = await loopSetup({ getAnswer: gone }, atQ2Back);
  await back.app.back();
  assert.equal(back.sessions.id, null);
  assert.deepEqual(back.app.state, { ...initialState(), notice: NOTICE_SESSION_EXPIRED });

  const change = await loopSetup({ change: gone }, reviewQ1);
  await change.app.answer("a");
  assert.equal(change.sessions.id, null);
  assert.deepEqual(change.app.state, { ...initialState(), notice: NOTICE_SESSION_EXPIRED });
});

test("Start again on the result drops the kept session and shows the start screen in the same language", async () => {
  const sl = { ...atEnd, language: "sl" };
  const { app, calls, sessions } = await loopSetup({ getResult: async () => result }, sl);
  assert.equal(app.state.screen, "result");
  assert.equal(app.state.language, "sl");
  calls.length = 0;
  app.restart();
  assert.deepEqual(calls, [], "nothing is sent");
  assert.equal(sessions.id, null, "a reload no longer brings the old result back");
  assert.deepEqual(app.state, initialState("sl"));
  app.setLanguage("en");
  assert.equal(app.state.language, "en", "the language can be switched again");
});

test("Start again does nothing while busy or off the result screen", async () => {
  const { app, sessions } = await loopSetup({});
  assert.equal(app.state.screen, "question");
  app.restart();
  assert.equal(app.state.screen, "question");
  assert.equal(sessions.id, keptId);

  const reply = deferred();
  const atResult = await loopSetup({ getResult: async () => result, getAnswer: () => reply.promise }, atEndBack);
  const pending = atResult.app.back();
  atResult.app.restart();
  assert.equal(atResult.sessions.id, keptId, "a tap while Back is in flight does nothing");
  reply.resolve(reviewQ2);
  await pending;
});

test("a session of a retired scoring version is dropped and the quiz starts over with the notice", async () => {
  const retired = () => Promise.reject(new ApiError(410, "result_unavailable"));
  for (const api of [{ getSession: retired }, { getSession: async () => finished, getResult: retired }]) {
    const { app, sessions } = resumeSetup(api);
    await app.resume();
    assert.equal(sessions.id, null, "the kept ID is dropped");
    assert.deepEqual(app.state, { ...initialState(), notice: NOTICE_SESSION_EXPIRED });
  }
  const { app, sessions } = await loopSetup({ answer: () => Promise.reject(new ApiError(410, "result_unavailable")) });
  await app.answer("a");
  assert.equal(sessions.id, null);
  assert.deepEqual(app.state, { ...initialState(), notice: NOTICE_SESSION_EXPIRED });
});
