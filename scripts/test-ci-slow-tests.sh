#!/usr/bin/env bash
# Table test for scripts/ci-slow-tests.sh. Usage: scripts/test-ci-slow-tests.sh
set -euo pipefail
cd "$(dirname "$0")/.."

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

cat >"$tmp/junit.xml" <<'XML'
<?xml version="1.0" encoding="UTF-8"?>
<testsuites tests="3" time="99.000000">
	<testsuite tests="2" time="3.500000" name="example.com/a">
		<testcase classname="example.com/a" name="TestFast" time="0.100000"></testcase>
		<testcase classname="example.com/a" name="TestSlow" time="3.000000"></testcase>
	</testsuite>
	<testsuite tests="1" time="12.000000" name="example.com/b">
		<testcase classname="example.com/b" name="TestSlowest" time="11.000000"></testcase>
	</testsuite>
</testsuites>
XML

got="$(SLOW_TESTS_COUNT=2 scripts/ci-slow-tests.sh "$tmp/junit.xml")"
want='#### Slowest 2 tests

| Package | Test | Seconds |
| --- | --- | --- |
| `example.com/b` | `TestSlowest` | 11.000 |
| `example.com/a` | `TestSlow` | 3.000 |

#### Slowest 2 packages

| Package | Seconds |
| --- | --- |
| `example.com/b` | 12.000 |
| `example.com/a` | 3.500 |'

if [ "$got" != "$want" ]; then
	diff <(echo "$want") <(echo "$got") >&2 || true
	echo "test-ci-slow-tests: FAIL" >&2
	exit 1
fi

# A lane that died before writing a report must not fail the summary step.
scripts/ci-slow-tests.sh "$tmp/missing.xml" >/dev/null
echo "test-ci-slow-tests: ok"
