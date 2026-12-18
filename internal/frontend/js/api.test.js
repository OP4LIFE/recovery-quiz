// Tests for web/api.js. Run by TestJavaScript (node_test.go) with
// node --test; API_BASE, when set, is a live server for the contract tests.
//
// Question texts must never be copied here (a Go test checks): fake
// responses use made-up questions.

import { test } from "node:test";
import assert from "node:assert/strict";
import { ApiError, NETWORK_ERROR, createApi } from "../../../web/api.js";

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
