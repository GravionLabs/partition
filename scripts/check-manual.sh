#!/usr/bin/env bash
# Checks the words in bold of the manual of the web app, one of the checks of
# .agents/config.json: it runs site/tests/manual-words.spec.ts when the change
# since the merge base with origin/release/next, uncommitted and new files
# included, touches web/src, a page of the manual or the test.
#
#   scripts/check-manual.sh
set -euo pipefail
cd "$(dirname "$0")/.."

# Without a base nothing says what changed, so the test runs.
if base=$(git merge-base origin/release/next HEAD); then
	# Without renames, a file that leaves web/src is named as removed.
	changed=$(
		git -c core.quotePath=false diff --name-only --no-renames "$base" &&
			git -c core.quotePath=false ls-files --others --exclude-standard
	)
	if ! grep -qE '^(web/src/|docs/web-app(-[a-z-]+)?\.md$|site/tests/manual-(words\.spec|pages)\.ts$)' <<<"$changed"; then
		exit 0
	fi
else
	echo "check-manual: no merge base with origin/release/next, so the test runs" >&2
fi

if [[ ! -d site/node_modules ]]; then
	echo "check-manual: site/node_modules is missing: run 'npm ci' in site/, then run this check again" >&2
	exit 1
fi

cd site
status=0
npx --no-install vitest run tests/manual-words.spec.ts || status=$?
if ((status != 0)); then
	echo "check-manual: a word in bold of a page docs/web-app*.md has to be a text of web/src/app:" \
		"write the word as the app does, or list it with its reason in noText of site/tests/manual-words.spec.ts" >&2
fi
exit "$status"
