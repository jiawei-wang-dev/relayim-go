#!/bin/sh
set -eu

candidate_files=$(git ls-files --cached --others --exclude-standard)

if printf '%s\n' "$candidate_files" | grep -E '(^|/)(\.reference|reference|references)(/|$)|\.(zip|docx)$|课程|讲解' >/dev/null; then
  echo "reference or course material detected in commit candidates" >&2
  exit 1
fi

if printf '%s\n' "$candidate_files" | grep -E '(^|/)\.env($|\.)' | grep -v '^\.env\.example$' >/dev/null; then
  echo "local environment file detected in commit candidates" >&2
  exit 1
fi

if grep -R -n -E 'BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY|AKIA[0-9A-Z]{16}|EmailPassword[[:space:]]*=' \
  --exclude-dir=.git --exclude=KNOWN_ISSUES.md . >/dev/null; then
  echo "credential-like material detected" >&2
  exit 1
fi

echo "tracked-file and credential-pattern checks passed"
