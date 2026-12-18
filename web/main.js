// Renders the app state into index.html and wires up its buttons. All text
// is set with textContent, never as HTML.

import { createApi } from "./api.js";
import { NOTICE_SESSION_EXPIRED, createApp } from "./app.js";
import { createSessionStore } from "./storage.js";

const messages = {
  network_error: "We couldn't reach the server. Check your connection and try again.",
  internal_error: "Something went wrong on our side. Please try again.",
};
const fallbackMessage = "Something went wrong. Please try again.";

const notices = {
  [NOTICE_SESSION_EXPIRED]: "Your earlier quiz has expired, so you're starting a new one.",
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
const progress = el("progress");
const questionText = el("question-text");
const options = el("options");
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

  startNotice.hidden = !state.notice;
  startNotice.textContent = state.notice ? notices[state.notice] || "" : "";
  startButton.disabled = state.busy;
  startButton.textContent = state.busy && state.screen === "start" ? "Starting…" : "Start";
  startError.hidden = !(state.screen === "start" && state.error);
  startError.textContent = state.screen === "start" ? message(state.error) : "";

  resumeText.hidden = !state.busy;
  resumeError.hidden = !(state.screen === "resume" && state.error);
  resumeError.textContent = state.screen === "resume" ? message(state.error) : "";
  resumeRetry.hidden = !(state.screen === "resume" && state.error);
  resumeRetry.disabled = state.busy;

  if (state.screen === "question" && state.session && state.session.question) {
    renderQuestion(state.session);
  }
  if (state.screen === "result" && state.result) {
    resultTotal.textContent = String(state.result.total);
    resultLabel.textContent = labels[state.result.label] || "";
  }
}

function renderQuestion({ question, progress: p }) {
  progress.textContent = `${p.answered + 1} / ${p.total}`;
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
}

const app = createApp({
  api: createApi(),
  render,
  sessions: createSessionStore(() => window.localStorage),
});
startButton.addEventListener("click", () => app.start());
resumeRetry.addEventListener("click", () => app.resume());
// On load: back to the kept session, if there is one (US-04).
app.resume();
