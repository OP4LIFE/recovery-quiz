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

// RATE_LIMITED is a 429 from API Gateway's throttles (US-21). Its body is
// API Gateway's own, without the API's error code, so the status decides:
// the user is asked to wait, not to check a connection that works.
export const RATE_LIMITED = "rate_limited";

// SESSION_NOT_FOUND is the API's code for an unknown, malformed or expired
// session (US-04). It and RESULT_UNAVAILABLE are the only errors after which
// a stored session ID is dropped.
export const SESSION_NOT_FOUND = "session_not_found";

// RESULT_UNAVAILABLE is the API's code for a session of a scoring version the
// server no longer computes (US-13): it can never be finished or scored, so
// the page starts over, as for an expired one.
export const RESULT_UNAVAILABLE = "result_unavailable";

// sessionPath is a session's URL path. The ID is encoded, so whatever was
// stored can never reach another route.
function sessionPath(id) {
  return "/sessions/" + encodeURIComponent(id);
}

// answerPath is the URL path of one answer of a session. Both IDs are
// encoded, so neither can reach another route.
function answerPath(id, questionId) {
  return sessionPath(id) + "/answers/" + encodeURIComponent(questionId);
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
    const fallback = res.status === 429 ? RATE_LIMITED : NETWORK_ERROR;
    let reply;
    try {
      reply = await res.json();
    } catch {
      throw new ApiError(res.status, fallback);
    }
    if (!res.ok) {
      const code = reply && reply.error && typeof reply.error.code === "string" ? reply.error.code : fallback;
      throw new ApiError(res.status, code);
    }
    return reply;
  }

  return {
    // startSession creates an anonymous session (US-01) in language, the
    // code chosen on the start screen (US-20): the body is { language } and
    // nothing else, since the server needs nothing about the user to start.
    // Without a language it sends no body, and the server picks English.
    // Resolves to the session state: { sessionId, language, done, question,
    // progress }, its texts in the session's language.
    startSession: (language) => request("POST", "/sessions", language === undefined ? undefined : { language }),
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
    // getAnswer shows an answered question again (US-18): the same shape,
    // with question.answer set to the value given. It is what Back shows.
    getAnswer: (id, questionId) => request("GET", answerPath(id, questionId)),
    // change replaces the answer to an answered question (US-18) and
    // resolves to the step after it: the next answered question shown again,
    // the next question to answer, or done. Answers that no longer apply are
    // dropped by the server. Sending the same change twice is safe.
    change: (id, questionId, value) => request("PUT", answerPath(id, questionId), { value }),
  };
}
