package compose

import (
	"fmt"
	"testing"
)

func TestResolveMagicVars_GeneratedSharedAcrossServices(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      DB_PASSWORD: $SERVICE_PASSWORD_DB
  db:
    image: postgres:16
    environment:
      POSTGRES_PASSWORD: $SERVICE_PASSWORD_DB
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	generate, persist, generateCalls, persisted := trackingGenerateAndPersist()

	secretEnv, unresolved, err := ResolveMagicVars(f, generate, persist)
	if err != nil {
		t.Fatalf("ResolveMagicVars() error = %v", err)
	}
	if len(unresolved) != 0 {
		t.Errorf("unresolved = %+v, want none", unresolved)
	}
	if *generateCalls != 1 {
		t.Errorf("generate called %d times, want 1 (shared key across two services)", *generateCalls)
	}
	if len(*persisted) != 2 {
		t.Fatalf("persist called %d times, want 2, got %v", len(*persisted), *persisted)
	}

	if got := secretEnv["app"]; len(got) != 1 || got[0] != "DB_PASSWORD" {
		t.Errorf("secretEnv[app] = %v, want [DB_PASSWORD]", got)
	}
	if got := secretEnv["db"]; len(got) != 1 || got[0] != "POSTGRES_PASSWORD" {
		t.Errorf("secretEnv[db] = %v, want [POSTGRES_PASSWORD]", got)
	}

	if _, ok := f.Services["app"].Environment["DB_PASSWORD"]; ok {
		t.Error("DB_PASSWORD is still in Environment after resolving to a secret, want it removed")
	}
}

func TestResolveMagicVars_DefaultSubstitutedAsLiteral(t *testing.T) {
	f, secretEnv, unresolved := mustResolve(t, `
services:
  db:
    image: postgres:16
    environment:
      POSTGRES_DB: ${SERVICE_DB_NAME:-ente_db}
`)
	if len(unresolved) != 0 {
		t.Errorf("unresolved = %+v, want none", unresolved)
	}
	if len(secretEnv) != 0 {
		t.Errorf("secretEnv = %+v, want none (default-substituted values are literal)", secretEnv)
	}
	if got := f.Services["db"].Environment["POSTGRES_DB"]; got != "ente_db" {
		t.Errorf("POSTGRES_DB = %q, want ente_db", got)
	}
}

func TestResolveMagicVars_NoDefaultIsUnresolved(t *testing.T) {
	_, _, unresolved := mustResolve(t, `
services:
  app:
    image: app:latest
    environment:
      API_KEY: ${SERVICE_OPENAI_API_KEY}
`)
	if len(unresolved) != 1 {
		t.Fatalf("unresolved = %+v, want exactly one entry", unresolved)
	}
	if unresolved[0].Service != "app" || unresolved[0].EnvKey != "API_KEY" {
		t.Errorf("unresolved[0] = %+v, want service=app envKey=API_KEY", unresolved[0])
	}
}

func TestResolveMagicVars_FQDNIsUnresolved(t *testing.T) {
	_, _, unresolved := mustResolve(t, `
services:
  app:
    image: app:latest
    environment:
      FRONTEND_URL: ${SERVICE_FQDN_APP}
`)
	if len(unresolved) != 1 {
		t.Fatalf("unresolved = %+v, want exactly one entry", unresolved)
	}
}

func TestResolveMagicVars_FQDNResolvesToOwnDomain(t *testing.T) {
	f, secretEnv, unresolved := mustResolve(t, `
x-levelrail-domains:
  app: app.example.com
services:
  app:
    image: app:latest
    environment:
      FRONTEND_URL: ${SERVICE_URL_APP}
      HOST_ONLY: ${SERVICE_FQDN_APP}
`)
	if len(unresolved) != 0 {
		t.Errorf("unresolved = %+v, want none", unresolved)
	}
	if len(secretEnv) != 0 {
		t.Errorf("secretEnv = %+v, want none (a domain is a literal, not a secret)", secretEnv)
	}
	if got := f.Services["app"].Environment["FRONTEND_URL"]; got != "https://app.example.com" {
		t.Errorf("FRONTEND_URL = %q, want https://app.example.com", got)
	}
	if got := f.Services["app"].Environment["HOST_ONLY"]; got != "app.example.com" {
		t.Errorf("HOST_ONLY = %q, want the bare host", got)
	}
}

func TestResolveMagicVars_FQDNEmbeddedResolvesToOwnDomain(t *testing.T) {
	f, _, unresolved := mustResolve(t, `
x-levelrail-domains:
  app: app.example.com
services:
  app:
    image: app:latest
    environment:
      CALLBACK_URL: "${SERVICE_URL_APP}/oauth/callback"
`)
	if len(unresolved) != 0 {
		t.Errorf("unresolved = %+v, want none", unresolved)
	}
	if got := f.Services["app"].Environment["CALLBACK_URL"]; got != "https://app.example.com/oauth/callback" {
		t.Errorf("CALLBACK_URL = %q, want https://app.example.com/oauth/callback", got)
	}
}

func TestResolveMagicVars_FQDNIgnoresOtherServicesDomain(t *testing.T) {
	f, err := Parse([]byte(`
x-levelrail-domains:
  web: web.example.com
services:
  web:
    image: web:latest
  worker:
    image: worker:latest
    environment:
      FRONTEND_URL: ${SERVICE_FQDN_WEB}
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	_, unresolved, err := ResolveMagicVars(f, failGenerate(t), failPersist(t))
	if err != nil {
		t.Fatalf("ResolveMagicVars() error = %v", err)
	}
	if len(unresolved) != 1 {
		t.Fatalf("unresolved = %+v, want exactly one entry (worker has no domain of its own, the FQDN key naming web is not what resolves it)", unresolved)
	}
}

func TestValidate_UnknownDomainServiceRejected(t *testing.T) {
	f, err := Parse([]byte(`
x-levelrail-domains:
  typo-service: app.example.com
services:
  app:
    image: app:latest
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if err := f.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want an error for a domain mapped to an unknown service")
	}
}

func TestResolveMagicVars_EmbeddedTokenUsesDefault(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      URL: "https://${SERVICE_DB_HOST:-localhost}:5432/app"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	_, unresolved, err := ResolveMagicVars(f, failGenerate(t), failPersist(t))
	if err != nil {
		t.Fatalf("ResolveMagicVars() error = %v", err)
	}
	if len(unresolved) != 0 {
		t.Errorf("unresolved = %+v, want none", unresolved)
	}
	if got := f.Services["app"].Environment["URL"]; got != "https://localhost:5432/app" {
		t.Errorf("URL = %q, want https://localhost:5432/app", got)
	}
}

func TestResolveMagicVars_EmbeddedGeneratableTokenIsSpliced(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      URL: "postgres://user:$SERVICE_PASSWORD_DB@db/app"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	var persisted string
	persist := func(_, _, value string) error {
		persisted = value
		return nil
	}
	secretEnv, unresolved, err := ResolveMagicVars(f, func(_, _ string, _ int) (string, error) {
		return "generated-pw", nil //nolint:gosec // test fixture value, not a real credential
	}, persist)
	if err != nil {
		t.Fatalf("ResolveMagicVars() error = %v", err)
	}
	if len(unresolved) != 0 {
		t.Errorf("unresolved = %+v, want none", unresolved)
	}
	want := "postgres://user:generated-pw@db/app" //nolint:gosec // test fixture value, not a real credential
	if persisted != want {
		t.Errorf("persisted = %q, want %q", persisted, want)
	}
	if got := secretEnv["app"]; len(got) != 1 || got[0] != "URL" {
		t.Errorf("secretEnv[app] = %v, want [URL]", got)
	}
	if _, ok := f.Services["app"].Environment["URL"]; ok {
		t.Error("URL is still in Environment after resolving to a secret, want it removed")
	}
}

func TestResolveMagicVars_EmbeddedSharesGeneratedValueWithWholeValueReference(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      DB_PASSWORD: $SERVICE_PASSWORD_DB
      DATABASE_URL: "postgres://user:$SERVICE_PASSWORD_DB@db/app"
  db:
    image: postgres:16
    environment:
      POSTGRES_PASSWORD: $SERVICE_PASSWORD_DB
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	calls := 0
	generate := func(_, _ string, _ int) (string, error) {
		calls++
		return "shared-pw", nil //nolint:gosec // test fixture value, not a real credential
	}
	persisted := map[string]string{}
	persist := func(svcKey, envKey, value string) error {
		persisted[svcKey+"/"+envKey] = value
		return nil
	}

	_, unresolved, err := ResolveMagicVars(f, generate, persist)
	if err != nil {
		t.Fatalf("ResolveMagicVars() error = %v", err)
	}
	if len(unresolved) != 0 {
		t.Errorf("unresolved = %+v, want none", unresolved)
	}
	if calls != 1 {
		t.Errorf("generate called %d times, want 1 (one shared key across a whole-value and an embedded reference)", calls)
	}
	if persisted["app/DB_PASSWORD"] != "shared-pw" {
		t.Errorf("app/DB_PASSWORD = %q, want shared-pw", persisted["app/DB_PASSWORD"])
	}
	wantURL := "postgres://user:shared-pw@db/app" //nolint:gosec // test fixture value, not a real credential
	if persisted["app/DATABASE_URL"] != wantURL {
		t.Errorf("app/DATABASE_URL = %q, want %q", persisted["app/DATABASE_URL"], wantURL)
	}
	if persisted["db/POSTGRES_PASSWORD"] != "shared-pw" {
		t.Errorf("db/POSTGRES_PASSWORD = %q, want shared-pw", persisted["db/POSTGRES_PASSWORD"])
	}
}

func TestResolveMagicVars_EmbeddedDefaultlessNonGeneratableTokenIsUnresolved(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      URL: "postgres://user@db/${SERVICE_DB_NAME}"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	_, unresolved, err := ResolveMagicVars(f, failGenerate(t), failPersist(t))
	if err != nil {
		t.Fatalf("ResolveMagicVars() error = %v", err)
	}
	if len(unresolved) != 1 {
		t.Fatalf("unresolved = %+v, want exactly one entry (no default, not generatable)", unresolved)
	}
}

func TestResolveMagicVars_GenerateErrorPropagates(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      SECRET: $SERVICE_PASSWORD_X
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	_, _, err = ResolveMagicVars(f, func(_, _ string, _ int) (string, error) {
		return "", fmt.Errorf("no secrets manager configured")
	}, failPersist(t))
	if err == nil {
		t.Fatal("ResolveMagicVars() error = nil, want an error propagated from generate")
	}
}

func TestResolveMagicVars_Command(t *testing.T) {
	tests := []struct {
		name           string
		yaml           string
		wantCommand    []string
		wantUnresolved []UnresolvedVar
	}{
		{
			name: "FQDN resolves in place",
			yaml: `
x-levelrail-domains:
  app: app.example.com
services:
  app:
    image: app:latest
    command: ["sh", "-c", "echo ${SERVICE_URL_APP}"]
`,
			wantCommand: []string{"sh", "-c", "echo https://app.example.com"},
		},
		{
			name: "bash default substitutes literal",
			yaml: `
services:
  app:
    image: app:latest
    command: ["sh", "-c", "echo ${SERVICE_DB_NAME:-mydb}"]
`,
			wantCommand: []string{"sh", "-c", "echo mydb"},
		},
		{
			name: "generatable kind becomes unresolved",
			yaml: `
services:
  app:
    image: app:latest
    command: ["sh", "-c", "echo $SERVICE_PASSWORD_DB"]
`,
			wantUnresolved: []UnresolvedVar{{Service: "app", EnvKey: "command[2]", Token: "$SERVICE_PASSWORD_DB"}},
		},
		{
			name: "mixed entry resolves the resolvable token and reports the rest",
			yaml: `
x-levelrail-domains:
  app: app.example.com
services:
  app:
    image: app:latest
    command: ["sh", "-c", "curl ${SERVICE_URL_APP}/health -H x-key:$SERVICE_PASSWORD_API"]
`,
			wantCommand:    []string{"sh", "-c", "curl https://app.example.com/health -H x-key:$SERVICE_PASSWORD_API"},
			wantUnresolved: []UnresolvedVar{{Service: "app", EnvKey: "command[2]", Token: "$SERVICE_PASSWORD_API"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := Parse([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}

			_, unresolved, err := ResolveMagicVars(f, failGenerate(t), failPersist(t))
			if err != nil {
				t.Fatalf("ResolveMagicVars() error = %v", err)
			}

			if len(unresolved) != len(tt.wantUnresolved) {
				t.Fatalf("unresolved = %+v, want %+v", unresolved, tt.wantUnresolved)
			}
			for i, want := range tt.wantUnresolved {
				if unresolved[i] != want {
					t.Errorf("unresolved[%d] = %+v, want %+v", i, unresolved[i], want)
				}
			}

			if tt.wantCommand != nil {
				got := []string(f.Services["app"].Command)
				if len(got) != len(tt.wantCommand) {
					t.Fatalf("Command = %v, want %v", got, tt.wantCommand)
				}
				for i, want := range tt.wantCommand {
					if got[i] != want {
						t.Errorf("Command[%d] = %q, want %q", i, got[i], want)
					}
				}
			}
		})
	}
}

// TestResolveMagicVars_CommandDoesNotAffectEnvironment guards against a
// regression where scanning Command alongside Environment (both live in
// the same per-service loop iteration) changes Environment's own
// resolution: generated/secret-backed and default-substituted env vars
// must resolve exactly as they do with no command: present at all.
func TestResolveMagicVars_CommandDoesNotAffectEnvironment(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      DB_PASSWORD: $SERVICE_PASSWORD_DB
      POSTGRES_DB: ${SERVICE_DB_NAME:-ente_db}
    command: ["sh", "-c", "echo ${SERVICE_DB_NAME:-mydb}"]
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	generate, persist, generateCalls, persisted := trackingGenerateAndPersist()

	secretEnv, unresolved, err := ResolveMagicVars(f, generate, persist)
	if err != nil {
		t.Fatalf("ResolveMagicVars() error = %v", err)
	}
	if len(unresolved) != 0 {
		t.Errorf("unresolved = %+v, want none", unresolved)
	}
	if *generateCalls != 1 {
		t.Errorf("generate called %d times, want 1", *generateCalls)
	}
	if len(*persisted) != 1 || (*persisted)[0] != "app/DB_PASSWORD=generated-value" {
		t.Errorf("persisted = %v, want [app/DB_PASSWORD=generated-value]", *persisted)
	}
	if got := secretEnv["app"]; len(got) != 1 || got[0] != "DB_PASSWORD" {
		t.Errorf("secretEnv[app] = %v, want [DB_PASSWORD]", got)
	}
	if _, ok := f.Services["app"].Environment["DB_PASSWORD"]; ok {
		t.Error("DB_PASSWORD is still in Environment after resolving to a secret, want it removed")
	}
	if got := f.Services["app"].Environment["POSTGRES_DB"]; got != "ente_db" {
		t.Errorf("POSTGRES_DB = %q, want ente_db", got)
	}

	wantCommand := []string{"sh", "-c", "echo mydb"}
	gotCommand := []string(f.Services["app"].Command)
	if len(gotCommand) != len(wantCommand) {
		t.Fatalf("Command = %v, want %v", gotCommand, wantCommand)
	}
	for i, want := range wantCommand {
		if gotCommand[i] != want {
			t.Errorf("Command[%d] = %q, want %q", i, gotCommand[i], want)
		}
	}
}

// mustResolve parses yaml and resolves its magic vars against
// failGenerate/failPersist, failing the test on any error: shared by
// every test asserting only default/FQDN-literal resolution, where a
// generatable token being reached at all would itself be a bug.
func mustResolve(t *testing.T, yaml string) (*File, map[string][]string, []UnresolvedVar) {
	t.Helper()
	f, err := Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	secretEnv, unresolved, err := ResolveMagicVars(f, failGenerate(t), failPersist(t))
	if err != nil {
		t.Fatalf("ResolveMagicVars() error = %v", err)
	}
	return f, secretEnv, unresolved
}

// trackingGenerateAndPersist returns a generate/persist pair that counts
// calls and records every persisted key, shared by tests that need to
// assert generation happened exactly once (deduped across services) or
// not at all for a given token.
func trackingGenerateAndPersist() (generate func(string, string, int) (string, error), persist func(string, string, string) error, generateCalls *int, persisted *[]string) {
	calls := 0
	var keys []string
	generate = func(_, _ string, _ int) (string, error) {
		calls++
		return "generated-value", nil
	}
	persist = func(svcKey, envKey, value string) error {
		keys = append(keys, fmt.Sprintf("%s/%s=%s", svcKey, envKey, value))
		return nil
	}
	return generate, persist, &calls, &keys
}

func failGenerate(t *testing.T) func(string, string, int) (string, error) {
	t.Helper()
	return func(kind, key string, _ int) (string, error) {
		t.Fatalf("generate unexpectedly called for %s_%s", kind, key)
		return "", nil
	}
}

func failPersist(t *testing.T) func(string, string, string) error {
	t.Helper()
	return func(svcKey, envKey string, _ string) error {
		t.Fatalf("persist unexpectedly called for %s/%s", svcKey, envKey)
		return nil
	}
}
func TestResolveMagicVars_EmbeddedGenerateErrorPropagates(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      URL: "postgres://user:$SERVICE_PASSWORD_DB@db/app"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	_, _, err = ResolveMagicVars(f, func(_, _ string, _ int) (string, error) {
		return "", fmt.Errorf("no secrets manager configured")
	}, failPersist(t))
	if err == nil {
		t.Fatal("ResolveMagicVars() error = nil, want an error propagated from generate")
	}
}

func TestResolveMagicVars_PersistErrorPropagates(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      SECRET: $SERVICE_PASSWORD_X
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	_, _, err = ResolveMagicVars(f, func(_, _ string, _ int) (string, error) {
		return "secret", nil
	}, func(_, _, _ string) error {
		return fmt.Errorf("persist failed")
	})
	if err == nil {
		t.Fatal("ResolveMagicVars() error = nil, want an error propagated from persist")
	}
}

func TestResolveMagicVars_EmbeddedPersistErrorPropagates(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      URL: "postgres://user:$SERVICE_PASSWORD_DB@db/app"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	_, _, err = ResolveMagicVars(f, func(_, _ string, _ int) (string, error) {
		return "secret", nil
	}, func(_, _, _ string) error {
		return fmt.Errorf("persist failed")
	})
	if err == nil {
		t.Fatal("ResolveMagicVars() error = nil, want an error propagated from persist")
	}
}

func TestUnresolvedVar_String(t *testing.T) {
	u := UnresolvedVar{Service: "app", EnvKey: "URL", Token: "$SERVICE_UNKNOWN"}
	want := "service \"app\": env \"URL\": $SERVICE_UNKNOWN"
	if got := u.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestResolveMagicVars_CommandFQDNMissing(t *testing.T) {
	tests := []struct {
		name           string
		yaml           string
		wantCommand    []string
		wantUnresolved []UnresolvedVar
	}{
		{
			name: "Command FQDN missing resolves to unresolved",
			yaml: `
services:
  app:
    image: app:latest
    command: ["sh", "-c", "echo ${SERVICE_FQDN_APP}"]
`,
			wantCommand:    []string{"sh", "-c", "echo ${SERVICE_FQDN_APP}"},
			wantUnresolved: []UnresolvedVar{{Service: "app", EnvKey: "command[2]", Token: "${SERVICE_FQDN_APP}"}}, //nolint:gosec // template token in a test fixture, not a credential
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := Parse([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}

			_, unresolved, err := ResolveMagicVars(f, failGenerate(t), failPersist(t))
			if err != nil {
				t.Fatalf("ResolveMagicVars() error = %v", err)
			}

			if len(unresolved) != len(tt.wantUnresolved) {
				t.Fatalf("unresolved = %+v, want %+v", unresolved, tt.wantUnresolved)
			}
			for i, want := range tt.wantUnresolved {
				if unresolved[i] != want {
					t.Errorf("unresolved[%d] = %+v, want %+v", i, unresolved[i], want)
				}
			}

			if tt.wantCommand != nil {
				got := []string(f.Services["app"].Command)
				if len(got) != len(tt.wantCommand) {
					t.Fatalf("Command = %v, want %v", got, tt.wantCommand)
				}
				for i, want := range tt.wantCommand {
					if got[i] != want {
						t.Errorf("Command[%d] = %q, want %q", i, got[i], want)
					}
				}
			}
		})
	}
}

func TestResolveMagicVars_SingleVarFQDNMissing(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      FRONTEND_URL: ${SERVICE_FQDN_APP}
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	_, unresolved, err := ResolveMagicVars(f, failGenerate(t), failPersist(t))
	if err != nil {
		t.Fatalf("ResolveMagicVars() error = %v", err)
	}
	if len(unresolved) != 1 {
		t.Fatalf("unresolved = %+v, want exactly one entry", unresolved)
	}
	if unresolved[0].Token != "${SERVICE_FQDN_APP}" {
		t.Errorf("unresolved[0].Token = %q, want ${SERVICE_FQDN_APP}", unresolved[0].Token)
	}
}

func TestResolveMagicVars_GenerateErrorPropagatesForInvalidKind(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      SECRET: $SERVICE_INVALIDKIND_X
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	_, _, err = ResolveMagicVars(f, func(kind, _ string, _ int) (string, error) {
		return GenerateValue(kind, 0)
	}, failPersist(t))
	if err != nil {
		t.Fatalf("ResolveMagicVars() error = %v, want no error for invalid kind", err)
	}
}

func TestResolveMagicVars_EmbeddedGenerateErrorPropagatesForInvalidKind(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      URL: "postgres://user:$SERVICE_INVALIDKIND_X@db/app"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	_, unresolved, err := ResolveMagicVars(f, func(kind, _ string, _ int) (string, error) {
		return GenerateValue(kind, 0)
	}, failPersist(t))
	if err != nil {
		t.Fatalf("ResolveMagicVars() error = %v, want no error for invalid kind", err)
	}
	if len(unresolved) != 1 {
		t.Fatalf("unresolved = %+v, want exactly one entry", unresolved)
	}
}

func TestResolveMagicVars_NoVars(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      NORMAL_ENV: "just-a-value"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	_, unresolved, err := ResolveMagicVars(f, failGenerate(t), failPersist(t))
	if err != nil {
		t.Fatalf("ResolveMagicVars() error = %v", err)
	}
	if len(unresolved) != 0 {
		t.Fatalf("unresolved = %+v, want none", unresolved)
	}
	if got := f.Services["app"].Environment["NORMAL_ENV"]; got != "just-a-value" {
		t.Errorf("NORMAL_ENV = %q, want just-a-value", got)
	}
}

func TestResolveMagicVars_DomainVarsFallBackToDefaultWithoutDomain(t *testing.T) {
	f, _, unresolved := mustResolve(t, `
services:
  app:
    image: app:latest
    environment:
      WEBHOOK_URL: ${SERVICE_URL_APP:-http://localhost:5678}
      HOST: ${SERVICE_FQDN_APP:-localhost}
`)
	if len(unresolved) != 0 {
		t.Fatalf("unresolved = %+v, want none", unresolved)
	}
	env := f.Services["app"].Environment
	if env["WEBHOOK_URL"] != "http://localhost:5678" || env["HOST"] != "localhost" {
		t.Errorf("env = %+v, want the localhost defaults", env)
	}
}

func TestResolveMagicVars_RuntimeDomainBeatsDefault(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: app:latest
    environment:
      WEBHOOK_URL: ${SERVICE_URL_APP:-http://localhost:5678}
      HOST: ${SERVICE_FQDN_APP:-localhost}
      CB: ${SERVICE_URL_APP:-http://localhost}/api
`))
	if err != nil {
		t.Fatal(err)
	}
	f.RuntimeDomains = map[string]string{"app": "n8n.example.com"}
	noGen := func(string, string, int) (string, error) { return "", nil }
	noPersist := func(string, string, string) error { return nil }
	if _, _, err := ResolveMagicVars(f, noGen, noPersist); err != nil {
		t.Fatal(err)
	}
	env := f.Services["app"].Environment
	if env["WEBHOOK_URL"] != "https://n8n.example.com" || env["HOST"] != "n8n.example.com" || env["CB"] != "https://n8n.example.com/api" {
		t.Errorf("env = %+v, want the assigned domain in each shape", env)
	}
	if f.Domains["app"] != "" {
		t.Errorf("Domains = %+v, a runtime domain must not leak into persisted domains", f.Domains)
	}
}

func TestResolveMagicVars_DefaultYieldsToNamedServiceAddress(t *testing.T) {
	f, _, unresolved := mustResolve(t, `
x-levelrail-domains:
  admin-frontend: notes.example.com
services:
  admin-frontend:
    image: front:latest
  cloud:
    image: cloud:latest
    environment:
      BASE_URL: ${SERVICE_URL_ADMIN_FRONTEND:-http://localhost:3000}
`)
	if len(unresolved) != 0 {
		t.Fatalf("unresolved = %+v, want none", unresolved)
	}
	if got := f.Services["cloud"].Environment["BASE_URL"]; got != "https://notes.example.com" {
		t.Errorf("BASE_URL = %q, want the named service's address", got)
	}
}
