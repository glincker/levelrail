package compose

import "testing"

func TestResolvePromptedSecretInCommandAndEntrypoint(t *testing.T) {
	body := []byte("services:\n  web:\n    image: acme/web:1\n    entrypoint: [\"run\", \"--token=${SERVICE_SECRET_WEB_ENTRYPOINT_SECRET_1}\"]\n    command: [\"serve\", \"--password\", \"${SERVICE_SECRET_WEB_COMMAND_SECRET_1}\"]\n")
	f, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if _, unresolved, err := ResolveMagicVars(f, nil, nil); err != nil || len(unresolved) != 2 || unresolved[0].EnvKey == "" {
		t.Fatalf("unfilled prompts must be reported: %v %v", unresolved, err)
	}
	f, _ = Parse(body)
	// A value in InterpVars must not reach argv; only PromptedValues count.
	f.InterpVars = map[string]string{"WEB_COMMAND_SECRET_1": "from-interp"}
	f.PromptedValues = map[string]string{"WEB_ENTRYPOINT_SECRET_1": "ep$val", "WEB_COMMAND_SECRET_1": "cmd val"}
	sealed := map[string]string{}
	persist := func(svc, key, val string) error { sealed[svc+"|"+key] = val; return nil }
	if _, unresolved, err := ResolveMagicVars(f, nil, persist); err != nil || len(unresolved) != 0 {
		t.Fatalf("filled prompts must resolve: %v %v", unresolved, err)
	}
	svc := f.Services["web"]
	if svc.Command[2] != "${SERVICE_SECRET_WEB_COMMAND_SECRET_1}" || svc.Entrypoint[1] != "--token=${SERVICE_SECRET_WEB_ENTRYPOINT_SECRET_1}" {
		t.Fatalf("desired state must keep placeholders: %v %v", svc.Command, svc.Entrypoint)
	}
	if sealed["web|"+PromptedArgSecretKey("WEB_COMMAND_SECRET_1")] != "cmd val" || sealed["web|"+PromptedArgSecretKey("WEB_ENTRYPOINT_SECRET_1")] != "ep$val" {
		t.Fatalf("values not sealed: %v", sealed)
	}

	// A value already sealed needs no input on a redeploy.
	f, _ = Parse(body)
	f.PromptedSealed = func(string, string) bool { return true }
	if _, unresolved, err := ResolveMagicVars(f, nil, persist); err != nil || len(unresolved) != 0 {
		t.Fatalf("sealed prompts must resolve: %v %v", unresolved, err)
	}
}

func TestResolveEntrypointLiteralSecretUntouched(t *testing.T) {
	body := []byte("services:\n  web:\n    image: acme/web:1\n    entrypoint: [\"run\", \"${SERVICE_SECRET_X:-d}\", \"$${HOME}\"]\n")
	f, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	f.InterpVars = map[string]string{"X": "filled"}
	if _, unresolved, err := ResolveMagicVars(f, nil, nil); err != nil || len(unresolved) != 0 {
		t.Fatalf("%v %v", unresolved, err)
	}
	if got := f.Services["web"].Entrypoint; got[1] != "${SERVICE_SECRET_X:-d}" || got[2] != "${HOME}" {
		t.Fatalf("entrypoint changed: %v", got)
	}
}
