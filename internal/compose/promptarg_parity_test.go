package compose

import (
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
