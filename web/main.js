// Renders the app state into index.html and wires up its buttons. All text
// is set with textContent, never as HTML.

import { createApi } from "./api.js";
import { NOTICE_QUIZ_MOVED_ON, NOTICE_SESSION_EXPIRED, createApp } from "./app.js";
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

const labels = {
  needs_attention: "Needs attention",
  fair: "Fair",
  good: "Good",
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
const resultScreen = el("result-screen");
const resultTotal = el("result-total");
const resultLabel = el("result-label");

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
  if (state.screen === "question" && state.session && state.session.question) {
    renderQuestion(state.session);
    for (const b of options.children) {
      b.disabled = state.busy;
      b.classList.toggle("sending", state.answering === b.value);
    }
  }
  if (state.screen === "result" && state.result) {
    resultTotal.textContent = String(state.result.total);
    resultLabel.textContent = labels[state.result.label] || "";
  }
}

// shownStep identifies the step whose question is on the page: its options
// are built once, so re-renders while it is answered keep focus in place.
let shownStep = null;

function renderQuestion({ sessionId, question, progress: p }) {
  const step = `${sessionId}/${p.answered}/${question.id}`;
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
