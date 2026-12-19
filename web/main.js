// Renders the app state into index.html and wires up its buttons. All text
// is set with textContent, never as HTML, in the state's language (US-20).

import { createApi } from "./api.js";
import { NOTICE_QUIZ_MOVED_ON, NOTICE_SESSION_EXPIRED, createApp } from "./app.js";
import { pickLanguage, t } from "./i18n.js";
import { resultView } from "./result.js";
import { STATUS_KEYS, canCopy, canShare, copySummary, shareData, shareSummary } from "./share.js";
import { createSessionStore } from "./storage.js";

// The i18n keys of the API's error codes the page explains; any other code
// gets errorFallback.
const messages = {
  network_error: "errorNetwork",
  rate_limited: "errorRateLimited",
  internal_error: "errorInternal",
  invalid_option: "errorInvalidOption",
};

const notices = {
  [NOTICE_SESSION_EXPIRED]: "noticeSessionExpired",
  [NOTICE_QUIZ_MOVED_ON]: "noticeQuizMovedOn",
};

const el = (id) => document.getElementById(id);
const startScreen = el("start-screen");
const startNotice = el("start-notice");
const startButton = el("start-button");
const startError = el("start-error");
const resumeScreen = el("resume-screen");
const resumeText = el("resume-text");
const resumeError = el("resume-error");
const resumeRetry = el("resume-retry");
const questionScreen = el("question-screen");
const questionNotice = el("question-notice");
const progress = el("progress");
const progressBar = el("progress-bar");
const questionText = el("question-text");
const options = el("options");
const questionError = el("question-error");
const backButton = el("back-button");
const resultScreen = el("result-screen");
const resultTotal = el("result-total");
const resultLabel = el("result-label");
const resultAreas = el("result-areas");
const resultSuggestions = el("result-suggestions");
const changeButton = el("change-button");
const restartButton = el("restart-button");
const shareButton = el("share-button");
const copyButton = el("copy-button");
const printButton = el("print-button");
const shareStatus = el("share-status");
const resultError = el("result-error");
const languageButtons = [...el("language-switch").querySelectorAll("button[data-language]")];

function message(state) {
  return state.error ? t(state.language, messages[state.error] || "errorFallback") : "";
}

function notice(state) {
  return state.notice && notices[state.notice] ? t(state.language, notices[state.notice]) : "";
}

// shownLanguage is the language the page's static texts are in.
let shownLanguage = null;

// renderLanguage puts the page in language (US-20): <html lang>, which also
// picks which static twins (data-lang) styles.css shows, the title and
// every [data-i18n] text.
function renderLanguage(language) {
  if (language === shownLanguage) {
    return;
  }
  shownLanguage = language;
  document.documentElement.lang = language;
  document.title = t(language, "title");
  for (const e of document.querySelectorAll("[data-i18n]")) {
    e.textContent = t(language, e.dataset.i18n);
  }
}

function render(state) {
  renderLanguage(state.language);
  for (const b of languageButtons) {
    b.setAttribute("aria-pressed", String(b.dataset.language === state.language));
    b.disabled = state.busy;
  }

  startScreen.hidden = state.screen !== "start";
  resumeScreen.hidden = state.screen !== "resume";
  questionScreen.hidden = state.screen !== "question";
  resultScreen.hidden = state.screen !== "result";

  startNotice.hidden = !(state.screen === "start" && state.notice);
  startNotice.textContent = state.screen === "start" ? notice(state) : "";
  startButton.disabled = state.busy;
  startButton.textContent = t(state.language, state.busy && state.screen === "start" ? "starting" : "start");
  startError.hidden = !(state.screen === "start" && state.error);
  startError.textContent = state.screen === "start" ? message(state) : "";

  resumeText.hidden = !state.busy;
  resumeError.hidden = !(state.screen === "resume" && state.error);
  resumeError.textContent = state.screen === "resume" ? message(state) : "";
  resumeRetry.hidden = !(state.screen === "resume" && state.error);
  resumeRetry.disabled = state.busy;

  questionNotice.hidden = !(state.screen === "question" && state.notice);
  questionNotice.textContent = state.screen === "question" ? notice(state) : "";
  questionError.hidden = !(state.screen === "question" && state.error);
  questionError.textContent = state.screen === "question" ? message(state) : "";
  // US-18: Back (and Change answers on the result) shows the question
  // before; there is none before the first question.
  const canGoBack = Boolean(state.session && state.session.back);
  backButton.hidden = !(state.screen === "question" && canGoBack);
  backButton.disabled = state.busy;
  changeButton.hidden = !(state.screen === "result" && canGoBack);
  changeButton.disabled = state.busy;
  restartButton.disabled = state.busy;
  // US-19: Share only where the device has a share sheet, Copy only where
  // there is a clipboard; Print is the browser's, which saves as PDF.
  shareButton.hidden = !canShare(navigator);
  shareButton.disabled = state.busy;
  copyButton.disabled = state.busy || !canCopy(navigator);
  printButton.disabled = state.busy;
  resultError.hidden = !(state.screen === "result" && state.error);
  resultError.textContent = state.screen === "result" ? message(state) : "";
  if (state.screen === "question" && state.session && state.session.question) {
    renderQuestion(state.session, state.language);
    for (const b of options.children) {
      b.disabled = state.busy;
      b.classList.toggle("sending", state.answering === b.value);
    }
  }
  if (state.screen === "result" && state.result) {
    renderResult(state.result, state.language);
  }
}

// shownResult is the result on the page (and its language), so re-renders
// don't rebuild it.
let shownResult = null;
let shownResultLanguage = null;

function renderResult(result, language) {
  if (result === shownResult && language === shownResultLanguage) {
    return;
  }
  shownResult = result;
  shownResultLanguage = language;
  showShareStatus(null);
  const view = resultView(result, language);
  resultTotal.textContent = view.total;
  resultLabel.textContent = view.label;
  // US-07: one bar per area, its length the server's score out of 100.
  resultAreas.replaceChildren(
    ...view.areas.map(({ area, name, score }) => {
      const li = document.createElement("li");
      li.className = "area";
      const head = document.createElement("div");
      head.className = "area-head";
      const label = document.createElement("span");
      label.id = `area-${area}`;
      label.textContent = name;
      const value = document.createElement("span");
      value.className = "area-score";
      value.textContent = String(score);
      head.append(label, value);
      const bar = document.createElement("meter");
      bar.className = "area-bar";
      bar.min = 0;
      bar.max = 100;
      bar.value = score;
      bar.setAttribute("aria-labelledby", label.id);
      li.append(head, bar);
      return li;
    }),
  );
  // US-08: each suggestion with the answers that led to it.
  resultSuggestions.replaceChildren(
    ...view.suggestions.map(({ text, because }) => {
      const li = document.createElement("li");
      li.className = "suggestion";
      const p = document.createElement("p");
      p.className = "suggestion-text";
      p.textContent = text;
      li.append(p);
      if (because.length > 0) {
        const why = document.createElement("p");
        why.className = "because";
        why.textContent = `${t(language, "because")} ${because.map((r) => `“${r}”`).join(", ")}`;
        li.append(why);
      }
      return li;
    }),
  );
}

// showShareStatus says how sharing or copying went (US-19), or clears it.
function showShareStatus(outcome) {
  const key = STATUS_KEYS[outcome];
  shareStatus.hidden = !key;
  shareStatus.textContent = key ? t(shownLanguage, key) : "";
}

// sendSummary shares or copies (how: shareSummary or copySummary) the
// summary of the result on the page. It runs in the browser alone: no
// request is made, and only a title and text leave the page (US-19).
async function sendSummary(how) {
  const { screen, result, language } = app.state;
  if (screen !== "result" || !result) {
    return;
  }
  showShareStatus(null);
  showShareStatus(await how(navigator, shareData(result, language)));
}

// shownStep identifies the step whose question is on the page: its options
// are built once, so re-renders while it is answered keep focus in place.
let shownStep = null;

function renderQuestion({ sessionId, question, progress: p }, language) {
  const given = question.answer || "";
  const step = `${sessionId}/${p.answered}/${question.id}/${given}/${language}`;
  if (step === shownStep) {
    return;
  }
  shownStep = step;
  progress.textContent = t(language, "progress", { n: p.answered + 1, total: p.total });
  progressBar.max = p.total;
  progressBar.value = p.answered;
  questionText.textContent = question.text;
  options.replaceChildren(
    ...question.options.map((o) => {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "option";
      b.value = o.value;
      b.textContent = o.label;
      // US-18: a question shown again by Back marks the answer given.
      if (given) {
        b.setAttribute("aria-pressed", String(o.value === given));
      }
      return b;
    }),
  );
  // A new question starts at the top of the screen, and keyboard and
  // screen reader users land on it, not on a button that is gone.
  window.scrollTo(0, 0);
  questionText.focus({ preventScroll: true });
}

const app = createApp({
  api: createApi(),
  render,
  sessions: createSessionStore(() => window.localStorage),
  // US-20: the start screen opens in the browser's preferred language, if
  // the quiz is in it. It is read here only and never sent: the session
  // gets the language the user starts in.
  language: pickLanguage(navigator.languages || [navigator.language]),
});
for (const b of languageButtons) {
  b.addEventListener("click", () => app.setLanguage(b.dataset.language));
}
startButton.addEventListener("click", () => app.start());
resumeRetry.addEventListener("click", () => app.resume());
backButton.addEventListener("click", () => app.back());
changeButton.addEventListener("click", () => app.back());
restartButton.addEventListener("click", () => app.restart());
shareButton.addEventListener("click", () => sendSummary(shareSummary));
copyButton.addEventListener("click", () => sendSummary(copySummary));
printButton.addEventListener("click", () => window.print());
// One listener for every option of every question: a tap answers with its
// value. Retrying after an error is tapping an option again.
options.addEventListener("click", (event) => {
  const b = event.target instanceof Element ? event.target.closest("button.option") : null;
  if (b && !b.disabled) {
    app.answer(b.value);
  }
});
// On load: back to the kept session, if there is one (US-04).
app.resume();
