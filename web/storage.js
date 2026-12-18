// Keeps the session ID in the browser between page loads (US-04). The ID is
// all the client keeps: the question, progress and result are always asked
// of the server, so nothing about the quiz can go stale here.
//
// Storage can be missing or refuse access (disabled cookies, some private
// modes): then nothing is kept and the quiz still works, it just does not
// survive a refresh.

export const SESSION_KEY = "recoveryQuiz.sessionId";

// Session IDs are UUID v4 (internal/session NewID). Anything else in storage
// was not written by this app and is never sent to the server.
const uuidV4 = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;

// createSessionStore wraps a Web Storage object. getStorage returns it
// (() => window.localStorage in the browser, a fake in tests); it is called
// on every use, because even reading window.localStorage can throw.
export function createSessionStore(getStorage) {
  function storage() {
    try {
      return getStorage() || null;
    } catch {
      return null;
    }
  }

  function clear() {
    try {
      storage()?.removeItem(SESSION_KEY);
    } catch {
      // Nothing was kept, or it cannot be removed: nothing more to do.
    }
  }

  return {
    // get returns the kept session ID, or null. A value that is not a
    // session ID is dropped.
    get() {
      let id = null;
      try {
        id = storage()?.getItem(SESSION_KEY) ?? null;
      } catch {
        return null;
      }
      if (id !== null && !uuidV4.test(id)) {
        clear();
        return null;
      }
      return id;
    },
    // set keeps id; a failure to keep it only loses the resume.
    set(id) {
      try {
        storage()?.setItem(SESSION_KEY, id);
      } catch {
        // Quota or access refused: the quiz goes on without resume.
      }
    },
    clear,
  };
}

// noSessionStore keeps nothing, for an app created without storage.
export const noSessionStore = { get: () => null, set() {}, clear() {} };
