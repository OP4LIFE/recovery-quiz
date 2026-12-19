// Unit tests for web/result.js: what the result screen shows. Made-up
// results only; the real API's results are in us06–us08.test.js.

import { test } from "node:test";
import assert from "node:assert/strict";
import { LANGUAGES } from "../../../web/i18n.js";
import { AREA_NAMES, LABELS, resultView } from "../../../web/result.js";

const sample = {
  total: 61,
  label: "fair",
  areas: [
    { area: "sleep", score: 40 },
    { area: "training", score: 75 },
    { area: "wellbeing", score: 100 },
    { area: "stress", score: 0 },
  ],
  suggestions: [
    { id: "s1", text: "Do the made-up thing.", because: [{ questionId: "q1", answer: "a", text: "Topic one: Answer A" }] },
    {
      id: "s2",
      text: "Try another made-up thing.",
      because: [
        { questionId: "q2", answer: "b", text: "Topic two: Answer B" },
        { questionId: "q3", answer: "c", text: "Topic three: Answer C" },
      ],
    },
  ],
  scoringVersion: "v1",
};

test("resultView names the label and the areas, keeping the server's order and scores", () => {
  const v = resultView(sample);
  assert.equal(v.total, "61");
  assert.equal(v.label, "Fair");
  assert.deepEqual(v.areas, [
    { area: "sleep", name: "Sleep", score: 40 },
    { area: "training", name: "Training", score: 75 },
    { area: "wellbeing", name: "Wellbeing", score: 100 },
    { area: "stress", name: "Stress", score: 0 },
  ]);
});

test("resultView keeps each suggestion with the answers behind it, in order", () => {
  const v = resultView(sample);
  assert.deepEqual(v.suggestions, [
    { id: "s1", text: "Do the made-up thing.", because: ["Topic one: Answer A"] },
    { id: "s2", text: "Try another made-up thing.", because: ["Topic two: Answer B", "Topic three: Answer C"] },
  ]);
});

test("resultView computes nothing: a total that does not follow from the areas is shown as sent", () => {
  const v = resultView({ ...sample, total: 3, label: "good" });
  assert.equal(v.total, "3");
  assert.equal(v.label, "Good");
});

test("resultView shows unknown codes as they are and keeps bars inside 0–100", () => {
  const v = resultView({ total: 50, label: "new_label", areas: [{ area: "hydration", score: 130 }, { area: "sleep", score: -5 }] });
  assert.equal(v.label, "new_label");
  assert.deepEqual(v.areas, [
    { area: "hydration", name: "hydration", score: 100 },
    { area: "sleep", name: "Sleep", score: 0 },
  ]);
  assert.deepEqual(v.suggestions, []);
});

test("every label and area has a name in every language", () => {
  assert.deepEqual(Object.keys(LABELS), LANGUAGES);
  assert.deepEqual(Object.keys(AREA_NAMES), LANGUAGES);
  for (const language of LANGUAGES) {
    assert.deepEqual(Object.keys(LABELS[language]), ["needs_attention", "fair", "good"], language);
    assert.deepEqual(Object.keys(AREA_NAMES[language]), ["sleep", "training", "wellbeing", "stress"], language);
    for (const name of [...Object.values(LABELS[language]), ...Object.values(AREA_NAMES[language])]) {
      assert.ok(name.trim() !== "", language);
    }
  }
});

test("resultView names labels and areas in the session's language, and changes nothing else", () => {
  const en = resultView(sample, "en");
  const sl = resultView(sample, "sl");
  assert.equal(sl.label, "Zadovoljivo");
  assert.deepEqual(sl.areas.map((a) => a.name), ["Spanje", "Trening", "Počutje", "Stres"]);
  assert.deepEqual({ ...sl, label: "", areas: sl.areas.map(({ area, score }) => ({ area, score })) }, { ...en, label: "", areas: en.areas.map(({ area, score }) => ({ area, score })) });
  // An unknown language is English.
  assert.deepEqual(resultView(sample, "xx"), en);
});
