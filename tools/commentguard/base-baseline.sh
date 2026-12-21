#!/bin/sh
set -eu
rev=$1
out=$2
listed=$(git ls-tree --full-tree --name-only "$rev" -- .comment-baseline.tsv)
if [ -z "$listed" ]; then
	echo "The base branch has no .comment-baseline.tsv; the allowance check against it is skipped."
	exit 0
fi
git show "$rev:.comment-baseline.tsv" >"$out"
