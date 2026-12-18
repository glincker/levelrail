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
	f.InterpVars = map[string]string{"WEB_ENTRYPOINT_SECRET_1": "ep$val", "WEB_COMMAND_SECRET_1": "cmd val"}
	if _, unresolved, err := ResolveMagicVars(f, nil, nil); err != nil || len(unresolved) != 0 {
		t.Fatalf("filled prompts must resolve: %v %v", unresolved, err)
	}
	svc := f.Services["web"]
	if svc.Command[2] != "cmd val" || svc.Entrypoint[1] != "--token=ep$val" {
		t.Fatalf("command %v entrypoint %v", svc.Command, svc.Entrypoint)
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
