#!/usr/bin/env bash
# Secret scan before pushing (US-17). Runs the repository checks in
# internal/repocheck: .gitignore, the files to commit and every commit in the
# history (paths, contents, messages). They also run in go test ./..., and
# need git. If gitleaks is installed, it scans the history as a second opinion.
#
#   scripts/secret-scan.sh
set -euo pipefail
cd "$(dirname "$0")/.."

REQUIRE_GIT=1 go test ./internal/repocheck -count=1 -run 'TestUS17' -v

if command -v gitleaks >/dev/null; then
  gitleaks git --redact --no-banner .
else
  echo "gitleaks not installed: skipped the second scan"
fi
echo "Secret scan passed."
