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

if printf '%s\n' "$candidate_files" | grep -E '(^|/)(data|\.runtime|mysql-data|minio-data|kafka-data|redis-data)(/|$)' >/dev/null; then
  echo "runtime data directory detected in commit candidates" >&2
  exit 1
fi

if grep -R -n -E 'BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY|AKIA[0-9A-Z]{16}|EmailPassword[[:space:]]*=' \
  --exclude-dir=.git --exclude=KNOWN_ISSUES.md . >/dev/null; then
  echo "credential-like material detected" >&2
  exit 1
fi

for required in .git .env .reference '*.zip' '*.docx' docs tests; do
  if ! grep -Fx "$required" .dockerignore >/dev/null; then
    echo "Docker build context does not exclude $required" >&2
    exit 1
  fi
done

if grep -R -n -i 'infinitechat' --exclude-dir=.git --exclude-dir=docs --exclude=check-no-secrets.sh . >/dev/null; then
  echo "legacy brand detected outside migration documentation" >&2
  exit 1
fi

if grep -R -n -E 'image:[[:space:]]*[^#[:space:]]*:latest([[:space:]]|$)' deploy Dockerfile >/dev/null; then
  echo "unversioned latest image detected" >&2
  exit 1
fi

echo "tracked-file and credential-pattern checks passed"
