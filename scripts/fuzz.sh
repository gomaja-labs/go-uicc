#!/usr/bin/env bash
# Run every discovered target separately. An empty suite is an error.
set -euo pipefail

duration=${1:-5s}
packages=$(go list ./...)
count=0
while IFS= read -r pkg; do
    tests=$(go test -list '^Fuzz' "$pkg")
    while IFS= read -r target; do
        [[ $target == Fuzz* ]] || continue
        echo "Fuzzing $pkg $target"
        go test -run '^$' -fuzz "^${target}$" -fuzztime="$duration" -count=1 "$pkg"
        count=$((count + 1))
    done <<< "$tests"
done <<< "$packages"

if ((count == 0)); then
    echo "No fuzz targets found" >&2
    exit 1
fi
echo "Passed $count fuzz targets"
