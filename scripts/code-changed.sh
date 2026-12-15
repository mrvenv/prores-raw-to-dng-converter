#!/usr/bin/env bash
# Tells whether a release would differ from the last one: prints "true" when
# anything but docs and the website changed since then, otherwise "false".
# Needs the full git history with tags.
#
# usage: scripts/code-changed.sh <branch>
#
# main is compared with the last stable release, any other branch with the last
# release of any kind, so a release from main is built even when a beta of the
# same code exists.
set -euo pipefail

readonly STABLE_BRANCH="main"
readonly RELEASE_TAGS="v*"
readonly BETA_TAGS="v*-*"
# Nothing here reaches a release archive. LICENSE does, so it is not listed.
readonly IGNORED_PATHS=(
	":(exclude,glob)**/*.md"
	":(exclude)docs"
	":(exclude).github/ISSUE_TEMPLATE"
	":(exclude).gitignore"
)

main() {
	if [[ $# -ne 1 ]]; then
		echo "usage: $0 <branch>" >&2
		exit 2
	fi
	cd "$(dirname "$0")/.."

	local describe=(git describe --tags --abbrev=0 --match "$RELEASE_TAGS")
	if [[ "$1" == "$STABLE_BRANCH" ]]; then
		describe+=(--exclude "$BETA_TAGS")
	fi
	local last
	# describe fails when there is no such release yet: everything is new then.
	if ! last="$("${describe[@]}" 2>/dev/null)"; then
		echo "no earlier release" >&2
		echo true
		return
	fi

	local changed
	changed="$(git diff --name-only "$last" HEAD -- . "${IGNORED_PATHS[@]}")"
	if [[ -z "$changed" ]]; then
		echo "only docs changed since ${last}" >&2
		echo false
		return
	fi
	echo "changed since ${last}:" >&2
	echo "$changed" >&2
	echo true
}

main "$@"
