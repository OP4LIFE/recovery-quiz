// Renders the app state into index.html and wires up its buttons. All text
// is set with textContent, never as HTML.

import { createApi } from "./api.js";
import { createApp } from "./app.js";

const messages = {
  network_error: "We couldn't reach the server. Check your connection and try again.",
  internal_error: "Something went wrong on our side. Please try again.",
};
const fallbackMessage = "Something went wrong. Please try again.";

const el = (id) => document.getElementById(id);
const startScreen = el("start-screen");
const startButton = el("start-button");
const startError = el("start-error");
const questionScreen = el("question-screen");
const progress = el("progress");
const questionText = el("question-text");
const options = el("options");

function render(state) {
  startScreen.hidden = state.screen !== "start";
  questionScreen.hidden = state.screen !== "question";

  startButton.disabled = state.busy;
  startButton.textContent = state.busy ? "Starting…" : "Start";
  startError.hidden = !state.error;
  startError.textContent = state.error ? messages[state.error] || fallbackMessage : "";

  if (state.screen === "question" && state.session && state.session.question) {
    renderQuestion(state.session);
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

const app = createApp({ api: createApi(), render });
startButton.addEventListener("click", () => app.start());
app.show();
