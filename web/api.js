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

// createApi returns the API calls over fetchFn (window.fetch in the browser,
// a fake in tests). base is prepended to every path: "" in the browser.
export function createApi(fetchFn = globalThis.fetch.bind(globalThis), base = "") {
  async function request(method, path) {
    let res;
    try {
      res = await fetchFn(base + path, {
        method,
        headers: { Accept: "application/json" },
        // Responses are no-store already; never reuse a cached state.
        cache: "no-store",
        // There are no cookies or accounts: nothing identifies the user.
        credentials: "omit",
      });
    } catch {
      throw new ApiError(0, NETWORK_ERROR);
    }
    let body;
    try {
      body = await res.json();
    } catch {
      throw new ApiError(res.status, NETWORK_ERROR);
    }
    if (!res.ok) {
      const code = body && body.error && typeof body.error.code === "string" ? body.error.code : NETWORK_ERROR;
      throw new ApiError(res.status, code);
    }
    return body;
  }

  return {
    // startSession creates an anonymous session (US-01). It sends no body:
    // the server needs nothing about the user to start. Resolves to the
    // session state: { sessionId, done, question, progress }.
    startSession: () => request("POST", "/sessions"),
  };
}
