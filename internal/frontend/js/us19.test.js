// US-19: share or save the result. Unit tests of web/share.js over made-up
// results, and acceptance tests ("US-19 ACn") over whole quizzes taken by
// the real app.js and api.js against the real Go API (API_BASE), in every
// language. How main.js draws the buttons, and the print layout, are
// checked by us19_acceptance_test.go (in a browser too).

import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createApi } from "../../../web/api.js";
import { createApp } from "../../../web/app.js";
import { LANGUAGES, t } from "../../../web/i18n.js";
import { resultView } from "../../../web/result.js";
import {
  CANCELLED,
  COPIED,
  FAILED,
  SHARED,
  STATUS_KEYS,
  canCopy,
  canShare,
  copySummary,
  shareData,
  shareSummary,
  summaryText,
} from "../../../web/share.js";

const base = process.env.API_BASE;
const skip = !base && "API_BASE not set";

// A made-up result, in the API's shape.
const made = {
  scoringVersion: "v1",
  total: 64,
  label: "fair",
  areas: [
    { area: "sleep", score: 50 },
    { area: "training", score: 75 },
    { area: "wellbeing", score: 80 },
    { area: "stress", score: 51 },
  ],
  suggestions: [
    { id: "s-one", text: "Made-up tip one.", because: [{ questionId: "q1", value: "a", text: "Q one: A" }] },
    { id: "s-two", text: "Made-up tip two.", because: [{ questionId: "q2", value: "b", text: "Q two: B" }] },
  ],
};

// fakeNavigator stands in for the browser's navigator: share and clipboard
// as given, and every call recorded.
function fakeNavigator({ share, writeText } = {}) {
  const calls = { share: [], copy: [] };
  const nav = {};
  if (share) {
    nav.share = async (data) => {
      calls.share.push(data);
      return share(data);
    };
  }
  if (writeText) {
    nav.clipboard = {
      writeText: async (text) => {
        calls.copy.push(text);
        return writeText(text);
      },
    };
  }
  return { nav, calls };
}

const abort = () => {
  const err = new Error("closed");
  err.name = "AbortError";
  throw err;
};

test("summaryText lists the total, each area, the suggestions and the medical note, in the result's order", () => {
  for (const language of LANGUAGES) {
    const view = resultView(made, language);
    const lines = summaryText(made, language).split("\n");
    assert.deepEqual(lines, [
      t(language, "shareHeadline", { total: "64", label: view.label }),
      "",
      t(language, "areasTitle"),
      ...view.areas.map((a) => `${a.name}: ${a.score}/100`),
      "",
      t(language, "suggestionsTitle"),
      "1. Made-up tip one.",
      "2. Made-up tip two.",
      "",
      t(language, "shareNote"),
    ]);
    assert.ok(lines[0].includes("64/100") && lines[0].includes(view.label), lines[0]);
  }
});

test("summaryText is short: the reasons stay on the screen", () => {
  const text = summaryText(made, "en");
  assert.ok(!text.includes("Q one: A"), "no reasons");
  assert.ok(text.split("\n").length <= 16, "a dozen lines or so");
});

test("summaryText of an unknown language is English", () => {
  assert.equal(summaryText(made, "xx"), summaryText(made, "en"));
});

test("shareData is a title and the summary, nothing else", () => {
  for (const language of LANGUAGES) {
    const data = shareData(made, language);
    assert.deepEqual(Object.keys(data).sort(), ["text", "title"]);
    assert.equal(data.title, t(language, "title"));
    assert.equal(data.text, summaryText(made, language));
  }
});

test("canShare and canCopy follow what the browser has", () => {
  assert.equal(canShare(undefined), false);
  assert.equal(canShare({}), false);
  assert.equal(canShare({ share: "no" }), false);
  assert.equal(canShare({ share: () => {} }), true);
  assert.equal(canCopy({}), false);
  assert.equal(canCopy({ clipboard: {} }), false);
  assert.equal(canCopy({ clipboard: { writeText: () => {} } }), true);
});

test("shareSummary opens the share sheet with the title and text only", async () => {
  const { nav, calls } = fakeNavigator({ share: () => {}, writeText: () => {} });
  const data = { ...shareData(made, "en"), url: "https://example.com/x" };
  assert.equal(await shareSummary(nav, data), SHARED);
  assert.deepEqual(calls.share, [{ title: data.title, text: data.text }], "no url, even if one is passed");
  assert.equal(calls.copy.length, 0);
});

test("shareSummary: closing the share sheet copies nothing", async () => {
  const { nav, calls } = fakeNavigator({ share: abort, writeText: () => {} });
  assert.equal(await shareSummary(nav, shareData(made, "en")), CANCELLED);
  assert.equal(calls.copy.length, 0);
});

test("shareSummary falls back to the clipboard when sharing is missing or fails", async () => {
  const data = shareData(made, "sl");
  for (const share of [undefined, () => Promise.reject(new TypeError("not allowed"))]) {
    const { nav, calls } = fakeNavigator({ share, writeText: () => {} });
    assert.equal(await shareSummary(nav, data), COPIED);
    assert.deepEqual(calls.copy, [data.text]);
  }
});

test("copySummary copies the text, or reports that it could not", async () => {
  const data = shareData(made, "en");
  let r = fakeNavigator({ writeText: () => {} });
  assert.equal(await copySummary(r.nav, data), COPIED);
  assert.deepEqual(r.calls.copy, [data.text]);
  r = fakeNavigator({ writeText: () => Promise.reject(new Error("denied")) });
  assert.equal(await copySummary(r.nav, data), FAILED);
  assert.equal(await copySummary({}, data), FAILED);
  assert.equal(await shareSummary({}, data), FAILED);
});

test("every outcome that shows a message has it in every language", () => {
  assert.deepEqual(Object.keys(STATUS_KEYS).sort(), [COPIED, FAILED].sort());
  for (const language of LANGUAGES) {
    for (const key of [...Object.values(STATUS_KEYS), "share", "copy", "print", "shareHeadline", "shareNote"]) {
      assert.notEqual(t(language, key), key, `${language} has ${key}`);
    }
  }
});

// --- Against the API -------------------------------------------------------

const picks = [(o) => o[0], (o) => o.at(-1), (o) => o[Math.floor(o.length / 2)]];

// finished takes one whole quiz per pick in language, with fetch counted,
// and returns the app, the API, the session ID and the request count.
async function finished(language, pick) {
  const counter = { n: 0 };
  const fetchFn = (...args) => {
    counter.n++;
    return globalThis.fetch(...args);
  };
  const api = createApi(fetchFn, base);
  const app = createApp({ api, render: () => {} });
  app.setLanguage(language);
  await app.start();
  const id = app.state.session.sessionId;
  for (let i = 0; app.state.screen === "question"; i++) {
    assert.ok(i < 20, "more than 20 questions");
    await app.answer(pick(app.state.session.question.options).value);
  }
  assert.equal(app.state.screen, "result");
  return { app, api, id, counter };
}

// The static medical note of the page in language, as text.
function pageNote(language) {
  const html = readFileSync(new URL("../../../web/index.html", import.meta.url), "utf8");
  const m = html.match(new RegExp(`<p id="result-[a-z-]+" class="[^"]*" role="note" lang="${language}"[^>]*>([\\s\\S]*?)</p>`));
  assert.ok(m, `the page has a ${language} note on the result screen`);
  return m[1].replace(/<[^>]+>/g, "").replace(/\s+/g, " ").trim();
}

test("US-19 AC1: the summary has the total, every area, every suggestion and the medical note, in the session's language", { skip }, async () => {
  for (const pick of picks) {
    const texts = {};
    for (const language of LANGUAGES) {
      const { app, api, id } = await finished(language, pick);
      const server = await api.getResult(id);
      const text = summaryText(app.state.result, language);
      texts[language] = text;
      const view = resultView(server, language);
      assert.ok(text.startsWith(t(language, "shareHeadline", { total: String(server.total), label: view.label })), text);
      for (const a of view.areas) {
        assert.ok(text.includes(`\n${a.name}: ${server.areas.find((x) => x.area === a.area).score}/100\n`), `${language}: ${a.area}`);
      }
      server.suggestions.forEach((s, i) => assert.ok(text.includes(`\n${i + 1}. ${s.text}\n`), `${language}: suggestion ${s.id}`));
      assert.ok(text.endsWith(`\n${t(language, "shareNote")}`), "the medical note is the last line");
      // The note says what the page's own note says (US-09), in the same
      // language: its lead and that a doctor is not replaced.
      const note = pageNote(language).toLowerCase();
      const [lead, rest] = t(language, "shareNote").toLowerCase().split(": ");
      assert.ok(note.startsWith(`${lead}.`), `${language}: the page's note starts with "${lead}"`);
      const replaced = rest.replace(/^(this quiz|kviz) /, "").replace(/\.$/, "");
      assert.ok(note.includes(replaced), `${language}: the page's note says "${replaced}"`);
    }
    // Each language's summary is its own.
    assert.notEqual(texts.en, texts.sl);
  }
});

test("US-19 AC3: sharing and copying make no request, and nothing shared holds the session ID", { skip }, async () => {
  for (const language of LANGUAGES) {
    const { app, id, counter } = await finished(language, picks[0]);
    const before = counter.n;
    const realFetch = globalThis.fetch;
    globalThis.fetch = () => assert.fail("a request while sharing");
    try {
      const { nav, calls } = fakeNavigator({ share: () => {}, writeText: () => {} });
      const data = shareData(app.state.result, language);
      assert.equal(await shareSummary(nav, data), SHARED);
      assert.equal(await copySummary(nav, data), COPIED);
      const handed = JSON.stringify([calls.share, calls.copy]);
      assert.ok(!handed.includes(id), "the session ID is not shared");
      assert.ok(!/https?:|\/sessions/.test(handed), "no link is shared");
      assert.deepEqual(Object.keys(calls.share[0]).sort(), ["text", "title"]);
    } finally {
      globalThis.fetch = realFetch;
    }
    assert.equal(counter.n, before, "no request was made");
  }
});
