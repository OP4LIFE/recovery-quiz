// What the result screen shows, without the DOM, so Node can test it.
// Everything comes from the server's result (GET /sessions/{id}/result):
// nothing here computes a score, ranks an area or picks a suggestion
// (US-06: the server calculates). This file only names the codes the API
// sends and keeps the server's order.

// LABELS names the total's label codes (US-06).
export const LABELS = {
  needs_attention: "Needs attention",
  fair: "Fair",
  good: "Good",
};

// AREA_NAMES names the four areas (US-07).
export const AREA_NAMES = {
  sleep: "Sleep",
  training: "Training",
  wellbeing: "Wellbeing",
  stress: "Stress",
};

// resultView turns a result into what the screen shows:
//   total        the overall score, 0–100, as text
//   label        the label's name
//   areas        [{ area, name, score }] in the server's order; score is
//                the bar's length out of 100
//   suggestions  [{ id, text, because: [text] }] in the server's order,
//                each with the answers that led to it (US-08)
// An unknown code is shown by its code rather than dropped, so a newer API
// never makes a part of the result disappear.
export function resultView(result) {
  return {
    total: String(result.total),
    label: LABELS[result.label] || result.label || "",
    areas: (result.areas || []).map(({ area, score }) => ({
      area,
      name: AREA_NAMES[area] || area,
      score: clamp(score),
    })),
    suggestions: (result.suggestions || []).map(({ id, text, because }) => ({
      id,
      text,
      because: (because || []).map((r) => r.text),
    })),
  };
}

// clamp keeps a bar inside its track: the API sends integers from 0 to 100.
function clamp(score) {
  const n = Number(score);
  return Number.isFinite(n) ? Math.min(100, Math.max(0, n)) : 0;
}
