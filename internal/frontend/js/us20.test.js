// Acceptance tests for US-20's frontend: "Use the quiz in Slovenian or
// English". The real app.js and api.js against the real Go API (API_BASE),
// driven the way main.js drives them: the start screen's switch is
// app.setLanguage(code), Start is app.start(), a tap is app.answer(value).
// The page's own texts (web/i18n.js, index.html) are read here too. How
// main.js shows the language, and that Slovenian fits 360 px, is checked by
// us20_acceptance_test.go in a browser. Question texts come from the server,
// never from here: these tests only compare what it sends.

import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createApi } from "../../../web/api.js";
import { createApp, initialState } from "../../../web/app.js";
import { DEFAULT_LANGUAGE, LANGUAGES, STRINGS, pickLanguage, t } from "../../../web/i18n.js";
import { AREA_NAMES, LABELS, resultView } from "../../../web/result.js";

const base = process.env.API_BASE;
const skip = !base && "API_BASE not set";

function memorySessions() {
  let id = null;
  return { get: () => id, set: (v) => (id = v), clear: () => (id = null) };
}

function newApp(options = {}) {
  return createApp({ api: createApi(globalThis.fetch, base), render: () => {}, ...options });
}

// takeQuiz runs a whole quiz in language, tapping option pick(i) of the
// i-th question, and returns every state shown and the app.
async function takeQuiz(language, pick, sessions = memorySessions()) {
  const app = newApp({ sessions });
  app.setLanguage(language);
  assert.equal(app.state.language, language);
  await app.start();
  const states = [app.state];
  for (let i = 0; app.state.screen === "question"; i++) {
    assert.ok(i < 20, "more than 20 questions");
    const { options } = app.state.session.question;
    await app.answer(options[pick(i, options.length)].value);
    assert.equal(app.state.error, null);
    states.push(app.state);
  }
  assert.equal(app.state.screen, "result");
  return { app, states };
}

const picks = [(i) => 0, (i, n) => n - 1, (i, n) => (i * 7) % n];

test("US-20 AC1: the language chosen on the start screen is the session's, and every question, answer and suggestion is in it", { skip }, async () => {
  for (const pick of picks) {
    const runs = {};
    for (const language of LANGUAGES) {
      runs[language] = await takeQuiz(language, pick);
      for (const s of runs[language].states) {
        assert.equal(s.language, language, "the page stays in the chosen language");
        assert.equal(s.session.language, language, "the server keeps the session's language");
      }
    }
    // The same questions and options, each in its own language: no text is
    // shared between the languages but numbers.
    const [en, ...others] = LANGUAGES.map((l) => runs[l]);
    for (const other of others) {
      assert.equal(other.states.length, en.states.length);
      other.states.forEach((s, i) => {
        const e = en.states[i];
        if (!s.session.question) {
          return;
        }
        assert.equal(s.session.question.id, e.session.question.id);
        assert.notEqual(s.session.question.text, e.session.question.text, `${s.session.question.id} is translated`);
        assert.deepEqual(s.session.question.options.map((o) => o.value), e.session.question.options.map((o) => o.value));
      });
      other.app.state.result.suggestions.forEach((sg, i) => {
        assert.notEqual(sg.text, en.app.state.result.suggestions[i].text, `suggestion ${sg.id} is translated`);
        sg.because.forEach((r, j) => assert.notEqual(r.text, en.app.state.result.suggestions[i].because[j].text, `a reason for ${sg.id} is translated`));
      });
    }
  }
});

test("US-20 AC1: the language is kept for the session: a reload shows it in its own language, and the switch does nothing once it has started", { skip }, async () => {
  const sessions = memorySessions();
  const { app } = await takeQuiz("sl", (i) => 0, sessions);
  app.setLanguage("en");
  assert.equal(app.state.language, "sl", "no switching during a session");

  // A reload in a browser that prefers English: the session's language wins.
  const reloaded = newApp({ sessions, language: "en" });
  assert.equal(reloaded.state.language, "en");
  await reloaded.resume();
  assert.equal(reloaded.state.screen, "result");
  assert.equal(reloaded.state.language, "sl");
  assert.deepEqual(reloaded.state.result, app.state.result);

  // Back to a question (US-18): still Slovenian.
  await reloaded.back();
  assert.equal(reloaded.state.screen, "question");
  assert.equal(reloaded.state.session.language, "sl");
  assert.equal(reloaded.state.language, "sl");
});

test("US-20 AC1: the start screen opens in the browser's language if the quiz is in it, and the switch changes it", () => {
  assert.equal(pickLanguage(["sl-SI", "en"]), "sl");
  assert.equal(pickLanguage(["SL"]), "sl");
  assert.equal(pickLanguage(["de-DE", "sl"]), "sl");
  assert.equal(pickLanguage(["en-GB", "sl"]), "en");
  assert.equal(pickLanguage(["de", "fr"]), DEFAULT_LANGUAGE);
  assert.equal(pickLanguage([]), DEFAULT_LANGUAGE);
  assert.equal(pickLanguage(undefined), DEFAULT_LANGUAGE);

  const renders = [];
  const app = createApp({ api: {}, render: (s) => renders.push(s), language: "sl" });
  assert.deepEqual(app.state, initialState("sl"));
  app.setLanguage("en");
  assert.equal(app.state.language, "en");
  assert.equal(renders.at(-1).language, "en", "the switch is rendered");
  app.setLanguage("de");
  assert.equal(app.state.language, "en", "only the quiz's languages");
  assert.equal(createApp({ api: {}, render: () => {}, language: "xx" }).state.language, DEFAULT_LANGUAGE);
});

test("US-20 AC2: the same answers give the same scores and suggestion IDs in every language", { skip }, async () => {
  for (const pick of picks) {
    const results = [];
    for (const language of LANGUAGES) {
      const { app } = await takeQuiz(language, pick);
      results.push({ language, result: app.state.result, view: resultView(app.state.result, language) });
    }
    const [first, ...rest] = results;
    for (const { language, result, view } of rest) {
      assert.equal(result.total, first.result.total, language);
      assert.equal(result.label, first.result.label, language);
      assert.deepEqual(result.areas, first.result.areas, language);
      assert.equal(result.scoringVersion, first.result.scoringVersion, language);
      const keys = (r) => r.suggestions.map((s) => [s.id, s.because.map((b) => `${b.questionId}=${b.answer}`)]);
      assert.deepEqual(keys(result), keys(first.result), language);
      // What the screen shows differs only in words.
      assert.equal(view.total, first.view.total);
      assert.deepEqual(view.areas.map((a) => a.score), first.view.areas.map((a) => a.score));
      assert.equal(view.label, LABELS[language][result.label]);
      assert.deepEqual(view.areas.map((a) => a.name), result.areas.map((a) => AREA_NAMES[language][a.area]));
    }
  }
});

test("US-20 AC3: every text of the page exists in every language", () => {
  assert.deepEqual(Object.keys(STRINGS), LANGUAGES);
  const keys = Object.keys(STRINGS[DEFAULT_LANGUAGE]);
  for (const language of LANGUAGES) {
    assert.deepEqual(Object.keys(STRINGS[language]), keys, `${language} has every key, in the same order`);
    for (const key of keys) {
      assert.equal(typeof STRINGS[language][key], "string");
      assert.ok(STRINGS[language][key].trim() !== "", `${language}.${key} is empty`);
      // The same placeholders, so t() fills them in every language.
      const holes = (s) => (s.match(/\{\w+\}/g) || []).sort();
      assert.deepEqual(holes(STRINGS[language][key]), holes(STRINGS[DEFAULT_LANGUAGE][key]), `${language}.${key} placeholders`);
      if (language !== DEFAULT_LANGUAGE && !/^[\d\s–-]*$/.test(STRINGS[language][key])) {
        assert.notEqual(STRINGS[language][key], STRINGS[DEFAULT_LANGUAGE][key], `${language}.${key} is translated`);
      }
    }
    for (const names of [LABELS[language], AREA_NAMES[language]]) {
      assert.deepEqual(Object.keys(names), Object.keys(names === LABELS[language] ? LABELS.en : AREA_NAMES.en));
    }
  }
  assert.equal(t("sl", "progress", { n: 3, total: 10 }), "Vprašanje 3 od 10");
  assert.equal(t("en", "progress", { n: 3, total: 10 }), "Question 3 of 10");
  assert.equal(t("xx", "start"), STRINGS.en.start, "an unknown language is English");

  // Every static text of index.html has a key, and its text there is the
  // English one, shown until the script runs.
  const html = readFileSync(new URL("../../../web/index.html", import.meta.url), "utf8");
  const tagged = [...html.matchAll(/data-i18n="(\w+)"[^>]*>([^<]*)</g)];
  assert.ok(tagged.length >= 10, `${tagged.length} data-i18n elements`);
  for (const [, key, text] of tagged) {
    assert.ok(key in STRINGS.en, `index.html uses unknown key ${key}`);
    assert.equal(text.replace(/\s+/g, " ").trim(), STRINGS.en[key], `index.html's ${key}`);
  }
  assert.match(html, /<title>Recovery Quiz<\/title>/);
  assert.equal(STRINGS.en.title, "Recovery Quiz");
});

test("US-20 AC4: the language is sent only as the start's body; nothing else about the browser is", async () => {
  const calls = [];
  const fetch = async (url, init) => {
    calls.push({ url, init });
    return { ok: true, status: 201, json: async () => ({ sessionId: "x", language: "sl" }) };
  };
  await createApi(fetch).startSession("sl");
  const { url, init } = calls[0];
  assert.equal(url, "/sessions");
  assert.equal(new URL(url, "https://example.test").search, "", "not in the query");
  assert.equal(init.body, JSON.stringify({ language: "sl" }), "the body is the language and nothing else");
  assert.deepEqual(Object.keys(init.headers).sort(), ["Accept", "Content-Type"], "no language header");
  assert.equal(init.credentials, "omit", "no cookies");

  // Every other request carries no language: the session has it.
  const app = createApp({
    api: createApi(async (u, i) => {
      calls.push({ url: u, init: i });
      return { ok: true, status: 200, json: async () => ({ sessionId: "x", language: "sl", done: false, question: { id: "q", options: [{ value: "a", label: "A" }] }, progress: { answered: 0, total: 8 } }) };
    }),
    render: () => {},
    language: "sl",
  });
  await app.start();
  await app.answer("a");
  for (const { url: u, init: i } of calls.slice(2)) {
    assert.ok(!/language/.test(u), `${u} has no language`);
    assert.ok(i.body === undefined || !/language/.test(i.body), `${u}'s body has no language`);
  }
});
