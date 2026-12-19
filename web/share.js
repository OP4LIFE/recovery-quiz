// US-19: share or save the result, entirely in the browser. The summary is
// plain text made from the result the page already holds (resultView), in
// the session's language; sharing hands it to the device's share sheet
// (Web Share API) or the clipboard, and saving is the browser's Print, which
// offers "Save as PDF" (styles.css has the print layout).
//
// Nothing here talks to the server: this file imports no API code, and what
// is shared is a title and text only, never a URL, so the session ID (the
// key to the session, which can still change answers, US-18) never leaves
// the page.

import { t } from "./i18n.js";
import { resultView } from "./result.js";

// The outcomes of shareSummary and copySummary.
export const SHARED = "shared";
export const COPIED = "copied";
export const CANCELLED = "cancelled";
export const FAILED = "failed";

// summaryText is the short text summary of result in language: the total
// and its label, each area's score, the suggestions and the line that this
// is not medical advice (US-09). Everything is resultView's, in the
// server's order: nothing is computed here.
export function summaryText(result, language) {
  const view = resultView(result, language);
  return [
    t(language, "shareHeadline", { total: view.total, label: view.label }),
    "",
    t(language, "areasTitle"),
    ...view.areas.map(({ name, score }) => `${name}: ${score}/100`),
    "",
    t(language, "suggestionsTitle"),
    ...view.suggestions.map(({ text }, i) => `${i + 1}. ${text}`),
    "",
    t(language, "shareNote"),
  ].join("\n");
}

// shareData is what is handed to the share sheet: a title and the summary,
// and nothing else (no url).
export function shareData(result, language) {
  return { title: t(language, "title"), text: summaryText(result, language) };
}

// canShare reports whether nav (the browser's navigator) has the Web Share
// API; where it does not, the page offers only Copy.
export function canShare(nav) {
  return typeof (nav && nav.share) === "function";
}

// canCopy reports whether nav can write text to the clipboard.
export function canCopy(nav) {
  return typeof (nav && nav.clipboard && nav.clipboard.writeText) === "function";
}

// shareSummary opens the share sheet with data. A user who closes it gets
// CANCELLED; where sharing is missing or fails, the text is copied instead.
export async function shareSummary(nav, data) {
  if (!canShare(nav)) {
    return copySummary(nav, data);
  }
  try {
    await nav.share({ title: data.title, text: data.text });
    return SHARED;
  } catch (err) {
    if (err && err.name === "AbortError") {
      return CANCELLED;
    }
    return copySummary(nav, data);
  }
}

// copySummary writes data's text to the clipboard: COPIED or FAILED.
export async function copySummary(nav, data) {
  if (!canCopy(nav)) {
    return FAILED;
  }
  try {
    await nav.clipboard.writeText(data.text);
    return COPIED;
  } catch {
    return FAILED;
  }
}

// STATUS_KEYS are the i18n keys of the message each outcome shows, if any.
export const STATUS_KEYS = {
  [COPIED]: "shareCopied",
  [FAILED]: "shareFailed",
};
