package compose

import (
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/compose/promptarg"
)

// The leaf parser copies compose's grammar so the reconciler need not import compose.
func TestPromptargMatchesComposeGrammar(t *testing.T) {
	if promptarg.TokenPattern != magicVarPattern.String() || promptarg.KeyPattern != savedSecretKeyRe.String() || promptarg.Kind != secretPlaceholderKind {
		t.Fatal("promptarg grammar drifted from compose")
	}
	for _, e := range []string{"a ${SERVICE_SECRET_WEB_COMMAND_SECRET_1} b $SERVICE_SECRET_X_ENTRYPOINT_SECRET_2", "${SERVICE_SECRET_NOPE}", "${SERVICE_PASSWORD_8}", "plain"} {
		if got, want := promptarg.Has(e), HasPromptedArg(e); got != want {
			t.Fatalf("%q: Has %v, compose %v", e, got, want)
		}
	}
	if promptarg.SecretKey("AB_C") != PromptedArgSecretKey("AB_C") {
		t.Fatal("secret key differs")
	}
}

func TestPromptargSubstituteMatchesCompose(t *testing.T) {
	vals := map[string]string{"WEB_COMMAND_SECRET_1": "one", "WEB_COMMAND_SECRET_2": "two", "API_ENTRYPOINT_SECRET_1": "ep"}
	lookup := func(key string) (string, bool, error) {
		if key == "DB_COMMAND_SECRET_1" {
			return "", false, errors.New("store down")
		}
		v, ok := vals[key]
		return v, ok, nil
	}
	cases := []struct {
		name  string
		entry string
		want  string
		fail  bool
	}{
		{"two tokens", "--a=${SERVICE_SECRET_WEB_COMMAND_SECRET_1} --b=$SERVICE_SECRET_API_ENTRYPOINT_SECRET_1", "--a=one --b=ep", false},
		{"default form", "--a=${SERVICE_SECRET_WEB_COMMAND_SECRET_2:-fallback}", "--a=two", false},
		{"repeated token", "${SERVICE_SECRET_WEB_COMMAND_SECRET_1}:${SERVICE_SECRET_WEB_COMMAND_SECRET_1}", "one:one", false},
		{"unsaved token untouched", "${SERVICE_SECRET_X} ${SERVICE_SECRET_WEB_COMMAND_SECRET_1}", "${SERVICE_SECRET_X} one", false},
		{"missing key", "${SERVICE_SECRET_WEB_COMMAND_SECRET_9}", "", true},
		{"lookup error", "${SERVICE_SECRET_DB_COMMAND_SECRET_1}", "", true},
		{"no tokens", "--flag=plain", "--flag=plain", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, aerr := promptarg.Substitute(c.entry, lookup)
			b, berr := SubstitutePrompted(c.entry, lookup)
			if (aerr != nil) != c.fail || (berr != nil) != c.fail {
				t.Fatalf("errors: promptarg %v, compose %v, want fail=%v", aerr, berr, c.fail)
			}
			if c.fail {
				if aerr.Error() != berr.Error() {
					t.Fatalf("error text differs: %q vs %q", aerr, berr)
				}
				return
			}
			if a != c.want || b != c.want {
				t.Fatalf("promptarg %q, compose %q, want %q", a, b, c.want)
			}
		})
	}
}

func TestPromptargKeyHelpersMatchCompose(t *testing.T) {
	for _, k := range []string{"AB_C", "web_Command_Secret_1", "MiXeD", ""} {
		if a, b := promptarg.SecretKey(k), PromptedArgSecretKey(k); a != b {
			t.Fatalf("%q: SecretKey %q, compose %q", k, a, b)
		}
	}
	for _, e := range []string{"${SERVICE_SECRET_web_COMMAND_SECRET_1}", "${SERVICE_SECRET_WEB_command_SECRET_1}", "$SERVICE_SECRET_WEB_COMMAND_SECRET_1", "${SERVICE_SECRET_WEB_COMMAND_SECRET_1:-d}", "${SERVICE_SECRET_X}"} {
		if a, b := promptarg.Has(e), HasPromptedArg(e); a != b {
			t.Fatalf("%q: Has %v, compose %v", e, a, b)
		}
	}
}
