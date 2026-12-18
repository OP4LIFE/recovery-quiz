#!/usr/bin/env bash
# Checks a deployed environment end to end through CloudFront (US-14):
#
#   scripts/smoke.sh https://dxxxxxxxxxxxx.cloudfront.net
#
# The frontend is served, a session can be created and read back, and an
# unknown session is a 404. Exits non-zero on the first failure.
set -euo pipefail
url="${1:?usage: scripts/smoke.sh <SiteUrl>}"
url="${url%/}"

fail() { echo "FAIL: $*" >&2; exit 1; }
status() { curl -sS -o /dev/null -w '%{http_code}' "$@"; }

[ "$(status "$url/")" = 200 ] || fail "GET / is not 200"
echo "ok   GET /                 200 (frontend)"

body="$(curl -sS -X POST -w '\n%{http_code}' "$url/sessions")"
code="${body##*$'\n'}"; body="${body%$'\n'*}"
[ "$code" = 201 ] || fail "POST /sessions is $code, want 201: $body"
id="$(printf '%s' "$body" | sed -n 's/.*"sessionId":"\([^"]*\)".*/\1/p')"
[ -n "$id" ] || fail "POST /sessions returned no sessionId: $body"
echo "ok   POST /sessions        201"

[ "$(status "$url/sessions/$id")" = 200 ] || fail "GET /sessions/{id} is not 200"
echo "ok   GET /sessions/{id}    200 (stored in DynamoDB)"

[ "$(status "$url/sessions/00000000-0000-4000-8000-000000000000")" = 404 ] || fail "unknown session is not 404"
echo "ok   GET unknown session   404"

[ "$(status "$url/sessions/$id/result")" = 409 ] || fail "result of an unfinished quiz is not 409"
echo "ok   GET result too early  409"
echo "smoke test passed"
