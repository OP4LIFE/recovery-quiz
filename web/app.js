// The app's state and actions, without the DOM, so they can be tested in
// Node. main.js renders the state; this file decides what it is.
//
// state:
//   screen   "start" | "resume" | "question" | "result"
//            ("resume": a kept session is being loaded, or failed to load)
//   busy     a request is in flight (buttons are disabled meanwhile)
//   error    an ApiError code from the last failed action, or null
//   notice   NOTICE_SESSION_EXPIRED when a kept session is gone, or null
//   session  the last session state from the server, or null
//   result   the finished quiz's result from the server, or null

import { NETWORK_ERROR, SESSION_NOT_FOUND } from "./api.js";
import { noSessionStore } from "./storage.js";

// NOTICE_SESSION_EXPIRED: the kept session is unknown or expired, so the
// quiz starts over (US-04).
export const NOTICE_SESSION_EXPIRED = "session_expired";

export function initialState() {
  return { screen: "start", busy: false, error: null, notice: null, session: null, result: null };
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
      const session = await api.getSession(id);
      if (session.done) {
        const result = await api.getResult(id);
        set({ screen: "result", busy: false, session, result });
      } else {
        set({ screen: "question", busy: false, session });
      }
    } catch (err) {
      const code = errorCode(err);
      if (code === SESSION_NOT_FOUND) {
        sessions.clear();
        set({ ...initialState(), notice: NOTICE_SESSION_EXPIRED });
      } else {
        set({ busy: false, error: code });
      }
    }
  }

  return {
    start,
    resume,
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
