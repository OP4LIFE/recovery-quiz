// Acceptance tests for the result screen's frontend criteria: US-06 (the
// total is the server's), US-07 (a bar per area) and US-08 (suggestions
// with the answers behind them). The real app.js and api.js take whole
// quizzes against the real Go API (API_BASE); what the screen shows is
// resultView of the result the app holds, compared with the API's own
// GET /result. The browser draws it in us07_acceptance_test.go.

import { test } from "node:test";
import assert from "node:assert/strict";
import { createApi } from "../../../web/api.js";
import { createApp } from "../../../web/app.js";
import { AREA_NAMES, LABELS, resultView } from "../../../web/result.js";

const base = process.env.API_BASE;
const skip = !base && "API_BASE not set";

const picks = [(o) => o[0], (o) => o.at(-1), (o) => o[Math.floor(o.length / 2)]];

// finished takes one whole quiz per pick and returns, for each, what the
// app holds and what the API returns for the same session.
async function finished() {
  const runs = [];
  for (const pick of picks) {
    const api = createApi(globalThis.fetch, base);
    const app = createApp({ api, render: () => {} });
    await app.start();
    const id = app.state.session.sessionId;
    while (app.state.screen === "question") {
      await app.answer(pick(app.state.session.question.options).value);
    }
    assert.equal(app.state.screen, "result");
    runs.push({ shown: resultView(app.state.result), server: await api.getResult(id) });
  }
  return runs;
}

test("US-06 AC3: the screen shows the server's total and label, computing nothing", { skip }, async () => {
  for (const { shown, server } of await finished()) {
    assert.equal(shown.total, String(server.total));
    assert.equal(shown.label, LABELS.en[server.label]);
  }
});

test("US-07 AC2: each of the four areas is shown as a bar of its score", { skip }, async () => {
  for (const { shown, server } of await finished()) {
    assert.deepEqual(
      shown.areas.map((a) => a.area),
      Object.keys(AREA_NAMES.en),
      "sleep, training, wellbeing and stress, in that order",
    );
    shown.areas.forEach((a, i) => {
      assert.equal(a.name, AREA_NAMES.en[a.area]);
      assert.equal(a.score, server.areas[i].score, `${a.area}: the bar is the server's score`);
    });
  }
});

test("US-08 AC2: each suggestion is shown with the answers that led to it", { skip }, async () => {
  for (const { shown, server } of await finished()) {
    assert.ok(shown.suggestions.length >= 2 && shown.suggestions.length <= 3, `${shown.suggestions.length} suggestions`);
    shown.suggestions.forEach((s, i) => {
      assert.equal(s.text, server.suggestions[i].text);
      assert.ok(s.because.length > 0, `${s.id}: no reasons`);
      assert.deepEqual(s.because, server.suggestions[i].because.map((r) => r.text));
    });
  }
});
