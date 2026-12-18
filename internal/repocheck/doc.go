// Package repocheck checks the repository rather than the code (US-17): what
// .gitignore keeps out, and a secret scan over the files that would be
// committed and over every commit in the history. It holds only tests, which
// need git and skip without it (REQUIRE_GIT=1 makes that a failure).
package repocheck
