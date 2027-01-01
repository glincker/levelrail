package compose

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestResolveRecordsEveryFilledVariable(t *testing.T) {
	t.Parallel()
	body := `services:
  web:
    image: nginx:${V}
    command: ["echo", "${V}", "$V"]
    restart: ${NOPE:-${V}}
    scale: ${N}
    labels:
      command: ${V:+flag}
    environment:
      A: $V
      B: ${NOPE:+${V}}
      C: ${E}${V?}
`
	f, err := Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	got := f.FilledWith(map[string]string{"V": "v", "N": "2", "E": ""})
	// The bare name in the command stays literal, and an untaken branch or a test of a value writes nothing.
	want := map[FieldRef]Filled{
		{"web", FieldCommand, ""}:       {Text: []string{"echo", "v", "$V"}, Reads: map[string]bool{"V": true}},
		{"web", FieldImage, ""}:         {Text: []string{"nginx:v"}, Reads: map[string]bool{"V": true}},
		{"web", FieldRestart, ""}:       {Text: []string{"v"}, Reads: map[string]bool{"NOPE": false, "V": true}},
		{"web", FieldScale, ""}:         {Text: []string{"2"}, Reads: map[string]bool{"N": true}},
		{"web", FieldLabels, "command"}: {Text: []string{"flag"}, Reads: map[string]bool{"V": false}},
		{"web", FieldEnv, "A"}:          {Text: []string{"v"}, Reads: map[string]bool{"V": true}},
		{"web", FieldEnv, "B"}:          {Text: []string{""}, Reads: map[string]bool{"NOPE": false}},
		{"web", FieldEnv, "C"}:          {Text: []string{"v"}, Reads: map[string]bool{"E": false, "V": true}},
	}
	equal := func(a, b Filled) bool {
		return slices.Equal(a.Text, b.Text) && maps.Equal(a.Reads, b.Reads) && a.Failed == b.Failed
	}
	if !maps.EqualFunc(got, want, equal) {
		t.Errorf("filled = %v, want %v", got, want)
	}
}

func TestFilledOnAFailedRun(t *testing.T) {
	t.Parallel()
	const body = "services:\n  web:\n    image: nginx\n    command: [\"${V}\", \"${NOPE:?needed}\"]\n"
	parse := func() *File {
		f, err := Parse([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	if got := parse().FilledWith(map[string]string{"V": "v"}); got != nil {
		t.Errorf("failed baseline = %v, want nil", got)
	}
	f := parse()
	f.InterpVars = map[string]string{"V": "v"}
	_, _, err := ResolveMagicVars(f, func(string, string, int) (string, error) { return "g", nil },
		func(string, string, string) error { return nil })
	got := f.Filled()[FieldRef{"web", FieldCommand, ""}]
	if err == nil || !got.Failed || !got.Reads["V"] {
		t.Errorf("err = %v filled = %v, want a failed field that still lists its reads", err, got)
	}
}

func TestInterpolationRefusesNULAndDeepNesting(t *testing.T) {
	t.Parallel()
	nested := func(n int) string { return strings.Repeat("${A:-", n) + "x" + strings.Repeat("}", n) }
	for n, ok := range map[int]bool{16: true, 17: false} {
		// Set, so the branches are never taken and only the upfront count can refuse.
		_, err := interpolateValue(nested(n), map[string]string{"A": "a"}, func(string) {})
		if (err == nil) != ok {
			t.Errorf("depth %s: err = %v", strconv.Itoa(n), err)
		}
	}
	if _, err := interpolateValue("$\x00{A}", nil, func(string) {}); err == nil || !strings.Contains(err.Error(), "NUL") {
		t.Errorf("NUL: err = %v", err)
	}
}

func TestScaleAndRestartMessagesNeverQuoteTheValue(t *testing.T) {
	t.Parallel()
	for name, extra := range map[string]string{"scale": "    scale: ${V}\n", "restart": "    restart: ${V}\n"} {
		f, err := Parse([]byte("services:\n  web:\n    image: nginx\n" + extra))
		if err != nil {
			t.Fatal(err)
		}
		// A value that is itself a reference must not be expanded a second time.
		f.InterpVars = map[string]string{"V": "${S}", "S": "secret-value"}
		if _, _, err := ResolveMagicVars(f, func(string, string, int) (string, error) { return "g", nil },
			func(string, string, string) error { return nil }); err != nil {
			t.Fatal(err)
		}
		var said []string
		for _, n := range f.Notices() {
			said = append(said, n.Message)
		}
		_, _, err = ToDesiredServices("shop", f)
		if err != nil {
			said = append(said, err.Error())
		}
		if all := strings.Join(said, "\n"); strings.Contains(all, "secret-value") {
			t.Errorf("%s: a message quotes the value", name)
		}
	}
}
