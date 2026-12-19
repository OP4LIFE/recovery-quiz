// Renders the app state into index.html and wires up its buttons. All text
// is set with textContent, never as HTML.

import { createApi } from "./api.js";
import { NOTICE_QUIZ_MOVED_ON, NOTICE_SESSION_EXPIRED, createApp } from "./app.js";
import { resultView } from "./result.js";
import { createSessionStore } from "./storage.js";

const messages = {
  network_error: "We couldn't reach the server. Check your connection and try again.",
  internal_error: "Something went wrong on our side. Please try again.",
  invalid_option: "That answer wasn't accepted. Please pick one of the options.",
};
const fallbackMessage = "Something went wrong. Please try again.";

const notices = {
  [NOTICE_SESSION_EXPIRED]: "Your earlier quiz has expired, so you're starting a new one.",
  [NOTICE_QUIZ_MOVED_ON]: "Your quiz had moved on, maybe in another tab. Here is where it is now.",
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
const resultError = el("result-error");

function message(code) {
  return code ? messages[code] || fallbackMessage : "";
}

function render(state) {
  startScreen.hidden = state.screen !== "start";
  resumeScreen.hidden = state.screen !== "resume";
  questionScreen.hidden = state.screen !== "question";
  resultScreen.hidden = state.screen !== "result";

  startNotice.hidden = !(state.screen === "start" && state.notice);
  startNotice.textContent = state.screen === "start" && state.notice ? notices[state.notice] || "" : "";
  startButton.disabled = state.busy;
  startButton.textContent = state.busy && state.screen === "start" ? "Starting…" : "Start";
  startError.hidden = !(state.screen === "start" && state.error);
  startError.textContent = state.screen === "start" ? message(state.error) : "";

  resumeText.hidden = !state.busy;
  resumeError.hidden = !(state.screen === "resume" && state.error);
  resumeError.textContent = state.screen === "resume" ? message(state.error) : "";
  resumeRetry.hidden = !(state.screen === "resume" && state.error);
  resumeRetry.disabled = state.busy;

  questionNotice.hidden = !(state.screen === "question" && state.notice);
  questionNotice.textContent = state.screen === "question" && state.notice ? notices[state.notice] || "" : "";
  questionError.hidden = !(state.screen === "question" && state.error);
  questionError.textContent = state.screen === "question" ? message(state.error) : "";
  // US-18: Back (and Change answers on the result) shows the question
  // before; there is none before the first question.
  const canGoBack = Boolean(state.session && state.session.back);
  backButton.hidden = !(state.screen === "question" && canGoBack);
  backButton.disabled = state.busy;
  changeButton.hidden = !(state.screen === "result" && canGoBack);
  changeButton.disabled = state.busy;
  resultError.hidden = !(state.screen === "result" && state.error);
  resultError.textContent = state.screen === "result" ? message(state.error) : "";
  if (state.screen === "question" && state.session && state.session.question) {
    renderQuestion(state.session);
    for (const b of options.children) {
      b.disabled = state.busy;
      b.classList.toggle("sending", state.answering === b.value);
    }
  }
  if (state.screen === "result" && state.result) {
    renderResult(state.result);
  }
}

// shownResult is the result on the page, so re-renders don't rebuild it.
let shownResult = null;

function renderResult(result) {
  if (result === shownResult) {
    return;
  }
  shownResult = result;
  const view = resultView(result);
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
        why.textContent = `Because you answered: ${because.map((t) => `“${t}”`).join(", ")}`;
        li.append(why);
      }
      return li;
    }),
  );
}

// shownStep identifies the step whose question is on the page: its options
// are built once, so re-renders while it is answered keep focus in place.
let shownStep = null;

function renderQuestion({ sessionId, question, progress: p }) {
  const given = question.answer || "";
  const step = `${sessionId}/${p.answered}/${question.id}/${given}`;
  if (step === shownStep) {
    return;
  }
  shownStep = step;
  progress.textContent = `Question ${p.answered + 1} of ${p.total}`;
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
});
startButton.addEventListener("click", () => app.start());
resumeRetry.addEventListener("click", () => app.resume());
backButton.addEventListener("click", () => app.back());
changeButton.addEventListener("click", () => app.back());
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
