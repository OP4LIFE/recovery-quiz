// Tests for web/storage.js: keeping the session ID between page loads
// (US-04). Run by TestJavaScript (node_test.go) with node --test.

import { test } from "node:test";
import assert from "node:assert/strict";
import { SESSION_KEY, createSessionStore, noSessionStore } from "../../../web/storage.js";

const id = "0d6a4f43-3c1b-4a8e-9d2f-7b5e6c4a3f21";

// fakeStorage is a Web Storage object over a Map.
function fakeStorage(entries = {}) {
  const m = new Map(Object.entries(entries));
  return {
    map: m,
    getItem: (k) => (m.has(k) ? m.get(k) : null),
    setItem: (k, v) => m.set(k, String(v)),
    removeItem: (k) => m.delete(k),
  };
}

test("set keeps the ID under one key, get returns it and clear removes it", () => {
  const ls = fakeStorage();
  const s = createSessionStore(() => ls);
  assert.equal(s.get(), null);

  s.set(id);
  assert.deepEqual([...ls.map], [[SESSION_KEY, id]], "only the session ID is kept, nothing else");
  assert.equal(s.get(), id);

  s.clear();
  assert.equal(ls.map.size, 0);
  assert.equal(s.get(), null);
});

test("the key is stable: a rename would lose every kept session", () => {
  assert.equal(SESSION_KEY, "recoveryQuiz.sessionId");
});

test("a value that is not a session ID is dropped, never returned", () => {
  for (const bad of ["", "not-an-id", "../result", id.toUpperCase(), id + "x", "00000000-0000-0000-0000-000000000000"]) {
    const ls = fakeStorage({ [SESSION_KEY]: bad });
    const s = createSessionStore(() => ls);
    assert.equal(s.get(), null, JSON.stringify(bad));
    assert.equal(ls.map.has(SESSION_KEY), false, `${JSON.stringify(bad)} is removed`);
  }
});

test("other keys are left alone", () => {
  const ls = fakeStorage({ other: "x" });
  const s = createSessionStore(() => ls);
  s.set(id);
  s.clear();
  assert.deepEqual([...ls.map], [["other", "x"]]);
});

test("missing or refused storage keeps nothing and never throws", () => {
  const refuse = () => {
    throw new DOMException("denied", "SecurityError");
  };
  const throwing = { getItem: refuse, setItem: refuse, removeItem: refuse };
  for (const get of [() => null, () => undefined, refuse, () => throwing]) {
    const s = createSessionStore(get);
    s.set(id);
    assert.equal(s.get(), null);
    s.clear();
  }
});

test("noSessionStore keeps nothing", () => {
  noSessionStore.set(id);
  assert.equal(noSessionStore.get(), null);
  noSessionStore.clear();
});
