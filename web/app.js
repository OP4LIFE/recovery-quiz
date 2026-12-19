// The app's state and actions, without the DOM, so they can be tested in
// Node. main.js renders the state; this file decides what it is.
//
// state:
//   screen    "start" | "resume" | "question" | "result"
//             ("resume": a kept session is being loaded, or failed to load)
//   busy      a request is in flight (buttons are disabled meanwhile)
//   error     an ApiError code from the last failed action, or null
//   notice    NOTICE_SESSION_EXPIRED when a kept session is gone (start
//             screen), NOTICE_QUIZ_MOVED_ON when the quiz had moved on
//             without this page (question screen), or null
//   session   the last session state from the server, or null. On the
//             question screen it may be an answered question shown again
//             (US-18): then session.question.answer is the value given.
//             session.back is the question Back shows, if any
//   result    the finished quiz's result from the server, or null
//   answering the option value being sent, or null

import { NETWORK_ERROR, SESSION_NOT_FOUND } from "./api.js";
import { noSessionStore } from "./storage.js";

// NOTICE_SESSION_EXPIRED: the kept session is unknown or expired, so the
// quiz starts over (US-04).
export const NOTICE_SESSION_EXPIRED = "session_expired";

// NOTICE_QUIZ_MOVED_ON: an answer was refused because the session is no
// longer at the question this page showed (answered in another tab, or a
// lost reply followed by a different tap), so the page now shows where the
// session really is.
export const NOTICE_QUIZ_MOVED_ON = "quiz_moved_on";

// OUT_OF_STEP lists the API's codes for an answer to a question the session
// is no longer at, or for going back to or changing a question that no
// longer has an answer (US-18). Nothing is stored; reloading the state
// fixes it.
const OUT_OF_STEP = new Set(["not_current_question", "answer_conflict", "quiz_finished", "not_answered"]);

export function initialState() {
  return { screen: "start", busy: false, error: null, notice: null, session: null, result: null, answering: null };
}

// createApp wires the state to an API (createApi), a render function, called
// with the new state after every change, and a session store
// (createSessionStore) that keeps the session ID between page loads.
export function createApp({ api, render, sessions = noSessionStore }) {
  let state = initialState();

  function set(patch) {
    state = { ...state, ...patch };
    render(state);
  }

  // start creates an anonymous session and moves to its first question
  // (US-01). A second click while the first is in flight does nothing, so
  // one click is one session. The new session's ID is kept, so a refresh
  // comes back to it (US-04).
  async function start() {
    if (state.busy || state.screen !== "start") {
      return;
    }
    set({ busy: true, error: null });
    try {
      const session = await api.startSession();
      sessions.set(session.sessionId);
      set({ screen: "question", busy: false, notice: null, session });
    } catch (err) {
      set({ busy: false, error: errorCode(err) });
    }
  }

  // resume runs on page load (US-04). With a kept session ID it asks the
  // server where that session is and shows it: the current question, or the
  // result once the quiz is finished. Nothing but the ID is kept in the
  // browser, so what is shown is always the server's state.
  //
  // An unknown or expired session is dropped and the start screen says so.
  // Any other failure keeps the ID and offers a retry: the session may well
  // still exist, so the user is never sent back to the start for it.
  async function resume() {
    if (state.busy || (state.screen !== "start" && state.screen !== "resume")) {
      return;
    }
    const id = sessions.get();
    if (id === null) {
      set({ screen: "start", error: null });
      return;
    }
    set({ screen: "resume", busy: true, error: null });
    try {
      await reach(await api.getSession(id), {});
    } catch (err) {
      fail(err, { screen: "resume" });
    }
  }

  // answer sends the tapped option for the current question and shows what
  // comes next: the next question, or the result after the last one. One tap
  // is one request: taps while it is in flight do nothing.
  //
  // A failure keeps the question on screen with the error, and tapping an
  // option again retries; the server takes the same answer twice safely
  // (US-12). If the session has moved on without this page, the page shows
  // where it really is, with a notice. If the result cannot be loaded after
  // the last answer, the resume screen offers Try again, which loads it.
  //
  // On a question shown again by Back (US-18), the tap changes that answer
  // instead (the same value keeps it) and shows the step after it: the next
  // answered question with its answer marked, the next question to answer,
  // or the result.
  async function answer(value) {
    const { screen, busy, session } = state;
    if (busy || screen !== "question" || !session || !session.question) {
      return;
    }
    set({ busy: true, error: null, notice: null, answering: value });
    const { id, answer: given } = session.question;
    let next;
    try {
      next = given
        ? await api.change(session.sessionId, id, value)
        : await api.answer(session.sessionId, id, value);
    } catch (err) {
      if (OUT_OF_STEP.has(errorCode(err))) {
        await resync(session.sessionId);
      } else {
        fail(err, {});
      }
      return;
    }
    try {
      await reach(next, {});
    } catch (err) {
      fail(err, { screen: "resume" });
    }
  }

  // back shows the answered question before the one on screen, with the
  // given answer marked (US-18). On the result screen it is "Change
  // answers": the last question. Nothing changes until an option is tapped.
  // A failure keeps the screen with the error, and Back can be tapped again.
  async function back() {
    const { screen, busy, session } = state;
    if (busy || (screen !== "question" && screen !== "result") || !session || !session.back) {
      return;
    }
    set({ busy: true, error: null, notice: null });
    let previous;
    try {
      previous = await api.getAnswer(session.sessionId, session.back);
    } catch (err) {
      if (OUT_OF_STEP.has(errorCode(err))) {
        await resync(session.sessionId);
      } else {
        fail(err, {});
      }
      return;
    }
    set({ screen: "question", busy: false, session: previous });
  }

  // resync reloads the session after an answer that was out of step.
  async function resync(id) {
    try {
      await reach(await api.getSession(id), { notice: NOTICE_QUIZ_MOVED_ON });
    } catch (err) {
      fail(err, {});
    }
  }

  // reach shows a session state from the server: its question, or, once the
  // quiz is done, its result (which it loads). patch is set along with it.
  async function reach(session, patch) {
    if (session.done) {
      const result = await api.getResult(session.sessionId);
      set({ ...patch, screen: "result", busy: false, answering: null, session, result });
    } else {
      set({ ...patch, screen: "question", busy: false, answering: null, session });
    }
  }

  // fail records a failed request. An unknown or expired session is dropped
  // and the quiz starts over with a notice (US-04); anything else keeps the
  // session, shows the error and lets the user retry, with patch applied.
  function fail(err, patch) {
    const code = errorCode(err);
    if (code === SESSION_NOT_FOUND) {
      sessions.clear();
      set({ ...initialState(), notice: NOTICE_SESSION_EXPIRED });
    } else {
      set({ ...patch, busy: false, answering: null, error: code });
    }
  }

  return {
    start,
    resume,
    answer,
    back,
    get state() {
      return state;
    },
    // show renders the current state, for the first paint.
    show() {
      render(state);
    },
  };
}

function errorCode(err) {
  return err && typeof err.code === "string" ? err.code : NETWORK_ERROR;
}
