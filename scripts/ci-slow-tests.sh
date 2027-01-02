#!/usr/bin/env bash
# Prints markdown tables of the slowest tests and packages in a gotestsum JUnit file.
# Usage: scripts/ci-slow-tests.sh <junit.xml>; SLOW_TESTS_COUNT sets the row count (default 20).
set -euo pipefail

junit="${1:?usage: ci-slow-tests.sh <junit.xml>}"
count="${SLOW_TESTS_COUNT:-20}"
[[ "$count" =~ ^[1-9][0-9]*$ ]] || count=20

if [ ! -s "$junit" ]; then
	echo "No JUnit report at \`$junit\`."
	exit 0
fi

# rows <tag>: "seconds<TAB>label" per element of that tag.
rows() {
	awk -v tag="$1" '
		function attr(s, key) {
			if (!match(s, "[ \t]" key "=\"[^\"]*\"")) return ""
			return substr(s, RSTART + length(key) + 3, RLENGTH - length(key) - 4)
		}
		{
			n = split($0, parts, "<")
			for (i = 2; i <= n; i++) {
				if (index(parts[i], tag " ") != 1) continue
				label = "`" attr(parts[i], "name") "`"
				if (tag == "testcase") label = "`" attr(parts[i], "classname") "` | " label
				printf "%.3f\t%s\n", attr(parts[i], "time"), label
			}
		}' "$junit"
}

table() {
	sort -t$'\t' -k1,1nr -k2,2 | awk -F'\t' -v max="$count" 'NR <= max { printf "| %s | %s |\n", $2, $1 }'
}

echo "#### Slowest $count tests"
echo
echo "| Package | Test | Seconds |"
echo "| --- | --- | --- |"
rows testcase | table
echo
echo "#### Slowest $count packages"
echo
echo "| Package | Seconds |"
echo "| --- | --- |"
rows testsuite | table
