// The quiz API client. The API is on the same origin as the page (CloudFront
// routes /sessions* to it), so paths are relative and no CORS is involved.
//
// Every failure is an ApiError with a stable code: the API's own error code
// (internal/api, e.g. "session_not_found"), or "network_error" when the
// server could not be reached or did not answer with JSON.

export class ApiError extends Error {
  constructor(status, code) {
    super(code);
    this.name = "ApiError";
    this.status = status; // 0 when there was no HTTP response
    this.code = code;
  }
}

export const NETWORK_ERROR = "network_error";

// SESSION_NOT_FOUND is the API's code for an unknown, malformed or expired
// session: the only error after which a stored session ID is dropped (US-04).
export const SESSION_NOT_FOUND = "session_not_found";

// sessionPath is a session's URL path. The ID is encoded, so whatever was
// stored can never reach another route.
function sessionPath(id) {
  return "/sessions/" + encodeURIComponent(id);
}

// createApi returns the API calls over fetchFn (window.fetch in the browser,
// a fake in tests). base is prepended to every path: "" in the browser.
export function createApi(fetchFn = globalThis.fetch.bind(globalThis), base = "") {
  // request sends body, if given, as JSON.
  async function request(method, path, body) {
    const headers = { Accept: "application/json" };
    if (body !== undefined) {
      headers["Content-Type"] = "application/json";
    }
    let res;
    try {
      res = await fetchFn(base + path, {
        method,
        headers,
        body: body === undefined ? undefined : JSON.stringify(body),
        // Responses are no-store already; never reuse a cached state.
        cache: "no-store",
        // There are no cookies or accounts: nothing identifies the user.
        credentials: "omit",
      });
    } catch {
      throw new ApiError(0, NETWORK_ERROR);
    }
    let reply;
    try {
      reply = await res.json();
    } catch {
      throw new ApiError(res.status, NETWORK_ERROR);
    }
    if (!res.ok) {
      const code = reply && reply.error && typeof reply.error.code === "string" ? reply.error.code : NETWORK_ERROR;
      throw new ApiError(res.status, code);
    }
    return reply;
  }

  return {
    // startSession creates an anonymous session (US-01). It sends no body:
    // the server needs nothing about the user to start. Resolves to the
    // session state: { sessionId, done, question, progress }.
    startSession: () => request("POST", "/sessions"),
    // getSession reads a session's current state (US-04): the same shape as
    // startSession, recomputed by the server from the stored answers.
    getSession: (id) => request("GET", sessionPath(id)),
    // getResult reads a finished session's result: { total, label, areas,
    // suggestions, scoringVersion }.
    getResult: (id) => request("GET", sessionPath(id) + "/result"),
    // answer answers a session's current question with one of its option
    // values and resolves to the next state (the same shape as getSession).
    // Sending the same answer again is safe (US-12): the server returns the
    // same next state, so a retry after a lost reply never skips a question.
    answer: (id, questionId, value) => request("POST", sessionPath(id) + "/answers", { questionId, value }),
  };
}
