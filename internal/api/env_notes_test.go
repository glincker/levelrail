package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestAuthzDeny_EnvNotes(t *testing.T) {
	runAuthzDeny(t, authzDenyFeature{
		name:  "env-notes",
		match: func(_, p string) bool { return strings.Contains(p, "/env/notes") },
		routes: []authzDenyRoute{
			{http.MethodGet, "/api/v1/apps/{name}/env/notes", "", AbilityRead, false},
			{http.MethodPut, "/api/v1/apps/{name}/env/notes/{key}", `{"note":"x"}`, AbilityWrite, false},
		},
	})
}

func TestEnvNotes_SetListClearAndRefuseHiddenValue(t *testing.T) {
	f := newEnvFixture(t)
	const notes = "/api/v1/apps/web/env/notes"
	f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web", `{"name":"web","image":"img:v1","port":3000,"env":{"PORT":"3000","API_SECRET":"`+plainSecretValue+`"}}`, http.StatusOK)

	f.do(t, f.cookie, http.MethodPut, notes+"/API_SECRET", `{"note":"Billing key,\n from the provider dashboard"}`, http.StatusOK)
	if got := f.do(t, f.cookie, http.MethodGet, notes, "", http.StatusOK).Body.String(); !strings.Contains(got, `"API_SECRET":"Billing key, from the provider dashboard"`) {
		t.Fatalf("notes = %s", got)
	}

	rec := f.do(t, f.cookie, http.MethodPut, notes+"/API_SECRET", `{"note":"it is `+plainSecretValue+`"}`, http.StatusBadRequest)
	assertNoSecretValues(t, "refusal", rec.Body.String())
	f.do(t, f.cookie, http.MethodPut, notes+"/PORT", `{"note":"usually 3000"}`, http.StatusOK)
	f.do(t, f.cookie, http.MethodPut, notes+"/PORT", `{"note":"`+strings.Repeat("a", 281)+`"}`, http.StatusBadRequest)
	f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/ghost/env/notes/PORT", `{"note":"x"}`, http.StatusNotFound)

	f.do(t, f.cookie, http.MethodPut, notes+"/API_SECRET", `{"note":""}`, http.StatusOK)
	if got := f.do(t, f.cookie, http.MethodGet, notes, "", http.StatusOK).Body.String(); strings.Contains(got, "API_SECRET") || !strings.Contains(got, "usually 3000") {
		t.Fatalf("notes after clear = %s", got)
	}
}
