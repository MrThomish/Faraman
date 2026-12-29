#!/bin/sh
# Used by main.yml after a merge: prints checked=yes when the last commit holds
# exactly the files of a pull request whose checks passed, and checked=no in any
# other case, a doubt or an error included.
# Needs the whole history, GH_TOKEN and GITHUB_REPOSITORY.
set -eu
no() { echo "checked=no"; echo "$1: the checks run again" >&2; exit 0; }

branch=$(git rev-parse --verify --quiet 'HEAD^2') || no "not the merge of a pull request"
git merge-base --is-ancestor 'HEAD^1' "$branch" || no "main had changed since the pull request"
git diff --quiet "$branch" HEAD || no "the merge changed files"
# These two files name the cache of the job "code", see ci.yml.
git diff --quiet 'HEAD^1' HEAD -- go.sum .github/workflows/ci.yml || no "the caches must be filled"
run=$(gh api "repos/$GITHUB_REPOSITORY/actions/workflows/ci.yml/runs?head_sha=$branch&event=pull_request&status=success" --jq '.workflow_runs[0].id // empty') || no "GitHub does not answer"
[ -n "$run" ] || no "the checks of the pull request did not pass"
# The checks of a draft are skipped, which is not a success.
jobs=$(gh api "repos/$GITHUB_REPOSITORY/actions/runs/$run/jobs" --jq '[.jobs[].conclusion] | unique | join(" ")') || no "GitHub does not answer"
[ "$jobs" = success ] || no "a check of the pull request did not pass"
echo "checked=yes"
echo "the checks passed on the same files, at $branch" >&2
