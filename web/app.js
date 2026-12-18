// The app's state and actions, without the DOM, so they can be tested in
// Node. main.js renders the state; this file decides what it is.
//
// state:
//   screen   "start" | "question"
//   busy     a request is in flight (buttons are disabled meanwhile)
//   error    an ApiError code from the last failed action, or null
//   session  the last session state from the server, or null

import { NETWORK_ERROR } from "./api.js";

export function initialState() {
  return { screen: "start", busy: false, error: null, session: null };
}

// createApp wires the state to an API (createApi) and a render function,
// called with the new state after every change.
export function createApp({ api, render }) {
  let state = initialState();

  function set(patch) {
    state = { ...state, ...patch };
    render(state);
  }

  // start creates an anonymous session and moves to its first question
  // (US-01). A second click while the first is in flight does nothing, so
  // one click is one session.
  async function start() {
    if (state.busy || state.screen !== "start") {
      return;
    }
    set({ busy: true, error: null });
    try {
      const session = await api.startSession();
      set({ screen: "question", busy: false, session });
    } catch (err) {
      set({ busy: false, error: errorCode(err) });
    }
  }

  return {
    start,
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
