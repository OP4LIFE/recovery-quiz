// Tests for web/api.js. Run by TestJavaScript (node_test.go) with
// node --test; API_BASE, when set, is a live server for the contract tests.
//
// Question texts must never be copied here (a Go test checks): fake
// responses use made-up questions.

import { test } from "node:test";
import assert from "node:assert/strict";
import { ApiError, NETWORK_ERROR, RATE_LIMITED, SESSION_NOT_FOUND, createApi } from "../../../web/api.js";

// fakeFetch records every request and answers with the given responses.
function fakeFetch(...responses) {
  const calls = [];
  const fn = async (url, init) => {
    calls.push({ url, init });
    const r = responses.shift();
    if (r instanceof Error) {
      throw r;
    }
    return {
      ok: r.status >= 200 && r.status < 300,
      status: r.status,
      json: async () => {
        if (r.body === undefined) {
          throw new SyntaxError("not JSON");
        }
        return r.body;
      },
    };
  };
  fn.calls = calls;
  return fn;
}

const started = {
  sessionId: "4f8b2c1e-1d2a-4c3b-9e8f-0a1b2c3d4e5f",
  done: false,
  question: { id: "q", kind: "single", text: "Made-up question?", options: [{ value: "a", label: "A" }] },
  progress: { answered: 0, total: 9 },
};

// US-01: Start creates an anonymous session, and sends nothing about the user.
test("startSession posts to /sessions with no body, cookies or identifying headers", async () => {
  const fetch = fakeFetch({ status: 201, body: started });
  const got = await createApi(fetch).startSession();

  assert.deepEqual(got, started);
  assert.equal(fetch.calls.length, 1);
  const { url, init } = fetch.calls[0];
  assert.equal(url, "/sessions");
  assert.equal(init.method, "POST");
  assert.equal(init.body, undefined, "no request body: nothing about the user is sent");
  assert.equal(init.credentials, "omit", "no cookies");
  assert.deepEqual(Object.keys(init.headers), ["Accept"], "no headers beyond Accept");
  assert.equal(new URL(url, "https://example.test").search, "", "no query string");
});

test("startSession prefixes the base URL", async () => {
  const fetch = fakeFetch({ status: 201, body: started });
  await createApi(fetch, "http://127.0.0.1:1").startSession();
  assert.equal(fetch.calls[0].url, "http://127.0.0.1:1/sessions");
});

test("an API error becomes an ApiError with the API's code", async () => {
  const fetch = fakeFetch({ status: 500, body: { error: { code: "internal_error", message: "x" } } });
  await assert.rejects(createApi(fetch).startSession(), (err) => {
    assert.ok(err instanceof ApiError);
    assert.equal(err.status, 500);
    assert.equal(err.code, "internal_error");
    return true;
  });
});

test("no connection, or a reply that is not JSON, is a network_error", async () => {
  for (const reply of [new TypeError("fetch failed"), { status: 502 }, { status: 503, body: {} }]) {
    const fetch = fakeFetch(reply);
    await assert.rejects(createApi(fetch).startSession(), (err) => {
      assert.ok(err instanceof ApiError);
      assert.equal(err.code, NETWORK_ERROR);
      return true;
    });
  }
});

// US-21: API Gateway's throttle answers 429 with its own body; the user is
// told to wait, not that the connection failed.
test("a 429 without the API's code is rate_limited", async () => {
  for (const reply of [{ status: 429, body: { message: "Too Many Requests" } }, { status: 429 }]) {
    const fetch = fakeFetch(reply);
    await assert.rejects(createApi(fetch).startSession(), (err) => {
      assert.equal(err.status, 429);
      assert.equal(err.code, RATE_LIMITED);
      return true;
    });
  }
});

// US-04: a kept session is read back with plain GETs that carry only its ID.
test("getSession and getResult GET the session's paths with nothing but the ID", async () => {
  const id = started.sessionId;
  const result = { total: 72, label: "fair", areas: [], suggestions: [], scoringVersion: "v1" };
  const fetch = fakeFetch({ status: 200, body: started }, { status: 200, body: result });
  const api = createApi(fetch, "http://127.0.0.1:1");

  assert.deepEqual(await api.getSession(id), started);
  assert.deepEqual(await api.getResult(id), result);
  assert.deepEqual(
    fetch.calls.map((c) => c.url),
    [`http://127.0.0.1:1/sessions/${id}`, `http://127.0.0.1:1/sessions/${id}/result`],
  );
  for (const { init } of fetch.calls) {
    assert.equal(init.method, "GET");
    assert.equal(init.body, undefined);
    assert.equal(init.credentials, "omit");
    assert.equal(init.cache, "no-store", "a refresh never gets a cached state");
    assert.deepEqual(Object.keys(init.headers), ["Accept"]);
  }
});

test("the session ID is encoded, so it cannot reach another route", async () => {
  const fetch = fakeFetch({ status: 404, body: { error: { code: SESSION_NOT_FOUND } } });
  await assert.rejects(createApi(fetch).getSession("../x?y#z"), { code: SESSION_NOT_FOUND });
  assert.equal(fetch.calls[0].url, "/sessions/..%2Fx%3Fy%23z");
});

test("an unknown or expired session is an ApiError session_not_found", async () => {
  const fetch = fakeFetch({ status: 404, body: { error: { code: "session_not_found", message: "x" } } });
  await assert.rejects(createApi(fetch).getSession(started.sessionId), (err) => {
    assert.ok(err instanceof ApiError);
    assert.equal(err.status, 404);
    assert.equal(err.code, SESSION_NOT_FOUND);
    return true;
  });
});

// The same calls against the real Go API, served as CloudFront serves it.
const base = process.env.API_BASE;

test("contract: startSession against the Go API returns a new session at its first question", { skip: !base && "API_BASE not set" }, async () => {
  const api = createApi(globalThis.fetch, base);
  const a = await api.startSession();
  const b = await api.startSession();

  assert.match(a.sessionId, /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
  assert.notEqual(a.sessionId, b.sessionId, "every Start is a new session");
  assert.equal(a.done, false);
  assert.equal(a.progress.answered, 0);
  assert.ok(a.progress.total >= 8 && a.progress.total <= 12);
  assert.equal(typeof a.question.text, "string");
  assert.ok(a.question.options.length > 0);
  for (const o of a.question.options) {
    assert.deepEqual(Object.keys(o).sort(), ["label", "value"]);
  }
});

test("contract: getSession reads back the state startSession returned", { skip: !base && "API_BASE not set" }, async () => {
  const api = createApi(globalThis.fetch, base);
  const a = await api.startSession();
  assert.deepEqual(await api.getSession(a.sessionId), a);
});

test("contract: an unknown session is session_not_found on both reads", { skip: !base && "API_BASE not set" }, async () => {
  const api = createApi(globalThis.fetch, base);
  const unknown = "0d6a4f43-3c1b-4a8e-9d2f-7b5e6c4a3f21";
  for (const call of [api.getSession, api.getResult]) {
    await assert.rejects(call(unknown), { status: 404, code: SESSION_NOT_FOUND });
  }
});

test("contract: getResult before the quiz is finished is quiz_not_finished", { skip: !base && "API_BASE not set" }, async () => {
  const api = createApi(globalThis.fetch, base);
  const a = await api.startSession();
  await assert.rejects(api.getResult(a.sessionId), { status: 409, code: "quiz_not_finished" });
});

// The question loop: an answer is the question's ID and the chosen option's
// value, as JSON, and nothing else.
test("answer posts the question ID and value as JSON, and resolves to the next state", async () => {
  const id = started.sessionId;
  const next = { ...started, question: { ...started.question, id: "q2" }, progress: { answered: 1, total: 9 } };
  const fetch = fakeFetch({ status: 200, body: next });
  const got = await createApi(fetch, "http://127.0.0.1:1").answer(id, "q", "a");

  assert.deepEqual(got, next);
  const { url, init } = fetch.calls[0];
  assert.equal(url, `http://127.0.0.1:1/sessions/${id}/answers`);
  assert.equal(init.method, "POST");
  assert.deepEqual(JSON.parse(init.body), { questionId: "q", value: "a" });
  assert.deepEqual(Object.keys(init.headers).sort(), ["Accept", "Content-Type"]);
  assert.equal(init.headers["Content-Type"], "application/json");
  assert.equal(init.credentials, "omit");
  assert.equal(init.cache, "no-store");
});

test("answer encodes the session ID and reports a rejected answer by its code", async () => {
  const fetch = fakeFetch({ status: 409, body: { error: { code: "answer_conflict", message: "x" } } });
  await assert.rejects(createApi(fetch).answer("../x", "q", "a"), { status: 409, code: "answer_conflict" });
  assert.equal(fetch.calls[0].url, "/sessions/..%2Fx/answers");
});

test("contract: answer moves the session on, a repeat is safe and a different value conflicts", { skip: !base && "API_BASE not set" }, async () => {
  const api = createApi(globalThis.fetch, base);
  const a = await api.startSession();
  const q = a.question;

  const next = await api.answer(a.sessionId, q.id, q.options[0].value);
  assert.equal(next.sessionId, a.sessionId);
  assert.equal(next.progress.answered, 1);
  assert.notEqual(next.question.id, q.id);
  assert.deepEqual(await api.getSession(a.sessionId), next);

  // US-12: the same answer again (a retry after a lost reply) gets the same
  // reply; another value for it is a conflict.
  assert.deepEqual(await api.answer(a.sessionId, q.id, q.options[0].value), next);
  await assert.rejects(api.answer(a.sessionId, q.id, q.options[1].value), { status: 409, code: "answer_conflict" });
  await assert.rejects(api.answer(a.sessionId, next.question.id, "no-such-value"), { status: 400, code: "invalid_option" });
});

// US-18: going back reads one answered question; changing it sends only
// the new value, to that question's path.
test("getAnswer and change use the answer's path, both IDs encoded", async () => {
  const id = started.sessionId;
  const shown = { ...started, question: { ...started.question, answer: "a" } };
  const fetch = fakeFetch({ status: 200, body: shown }, { status: 200, body: started });
  const api = createApi(fetch, "http://127.0.0.1:1");

  assert.deepEqual(await api.getAnswer(id, "q/1?x"), shown);
  assert.equal(fetch.calls[0].url, `http://127.0.0.1:1/sessions/${id}/answers/q%2F1%3Fx`);
  assert.equal(fetch.calls[0].init.method, "GET");
  assert.equal(fetch.calls[0].init.body, undefined);

  assert.deepEqual(await api.change(id, "q", "b"), started);
  const { url, init } = fetch.calls[1];
  assert.equal(url, `http://127.0.0.1:1/sessions/${id}/answers/q`);
  assert.equal(init.method, "PUT");
  assert.deepEqual(JSON.parse(init.body), { value: "b" });
  assert.equal(init.headers["Content-Type"], "application/json");
  assert.equal(init.credentials, "omit");
  assert.equal(init.cache, "no-store");
});

test("change reports a question without an answer by its code", async () => {
  const fetch = fakeFetch({ status: 409, body: { error: { code: "not_answered", message: "x" } } });
  await assert.rejects(createApi(fetch).change("../x", "q", "a"), { status: 409, code: "not_answered" });
  assert.equal(fetch.calls[0].url, "/sessions/..%2Fx/answers/q");
});

test("contract: going back shows the answer, a change moves on and keeps or drops later answers", { skip: !base && "API_BASE not set" }, async () => {
  const api = createApi(globalThis.fetch, base);
  const a = await api.startSession();
  const q = a.question;
  const next = await api.answer(a.sessionId, q.id, q.options[0].value);
  assert.equal(next.back, q.id, "Back from the second question is the first");

  const shown = await api.getAnswer(a.sessionId, next.back);
  assert.equal(shown.question.id, q.id);
  assert.equal(shown.question.answer, q.options[0].value);
  assert.equal(shown.back, undefined, "nothing before the first question");

  const other = q.options[1].value;
  const after = await api.change(a.sessionId, q.id, other);
  assert.equal((await api.getAnswer(a.sessionId, q.id)).question.answer, other);
  assert.deepEqual(await api.change(a.sessionId, q.id, other), after, "the same change twice, the same reply");
  await assert.rejects(api.answer(a.sessionId, q.id, q.options[0].value), { status: 409, code: "answer_conflict" });
  await assert.rejects(api.getAnswer(a.sessionId, after.question.id), { status: 409, code: "not_answered" });
});
