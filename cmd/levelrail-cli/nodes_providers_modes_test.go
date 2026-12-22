package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func modesServer(t *testing.T, got *setNodeProviderCredentialRequest, failConnect bool) *httptest.Server {
	t.Helper()
	list := []nodeProviderResource{{Provider: "alibaba", Source: "plugin", CredentialModes: []apiclient.NodeProviderCredentialMode{
		{ID: "ram-user", Label: "RAM user", Recommended: true, DocsURL: "https://docs.example.test/ram", Fields: []apiclient.NodeProviderCredentialField{
			{Name: "access_key", Label: "Access key", Required: true}, {Name: "secret_key", Label: "Secret key", Secret: true, Required: true}}},
		{ID: "sts-role", Label: "STS role", Fields: []apiclient.NodeProviderCredentialField{{Name: "role_arn", Label: "Role", Required: true}}},
	}}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(list)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(got)
		if failConnect {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "credential field access_key is required", "code": "validation_failed"})
			return
		}
		_ = json.NewEncoder(w).Encode(nodeProviderResource{Provider: got.Provider, HasToken: true})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRun_NodesProvidersModesListsFieldsAndDocs(t *testing.T) {
	var got setNodeProviderCredentialRequest
	srv := modesServer(t, &got, false)
	out, _ := runCLIExpectOK(t, []string{"nodes", "providers", "modes", "alibaba", "--output", "json", "--api-url", srv.URL})
	var modes []apiclient.NodeProviderCredentialMode
	if err := json.Unmarshal([]byte(out), &modes); err != nil || len(modes) != 2 || modes[0].DocsURL == "" || len(modes[0].Fields) != 2 {
		t.Fatalf("modes json: %q %v", out, err)
	}
	text, _ := runCLIExpectOK(t, []string{"nodes", "providers", "modes", "alibaba", "--api-url", srv.URL})
	if !strings.Contains(text, "ram-user (recommended)") || !strings.Contains(text, "docs: https://docs.example.test/ram") || !strings.Contains(text, "secret_key") {
		t.Fatalf("modes text: %q", text)
	}
}

func TestRun_NodesProvidersConnectModeReadsSecretsOutsideArgv(t *testing.T) {
	var got setNodeProviderCredentialRequest
	srv := modesServer(t, &got, false)
	file := filepath.Join(t.TempDir(), "fields.json")
	if err := os.WriteFile(file, []byte(`{"access_key":"AK1","secret_key":"SK1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	runCLIExpectOK(t, []string{"nodes", "providers", "connect", "--provider", "alibaba", "--mode", "ram-user", "--field-file", file, "--api-url", srv.URL})
	if got.Mode != "ram-user" || got.Credentials["secret_key"] != "SK1" || got.Method != "plugin" || !got.Verify {
		t.Fatalf("connect body: %+v", got)
	}

	prev := readPluginSecretField
	readPluginSecretField = func(io.Writer, string) (string, error) { return "PROMPTED", nil }
	t.Cleanup(func() { readPluginSecretField = prev })
	prevPlain := readPluginPlainField
	readPluginPlainField = func(io.Writer, string) (string, error) { return "AK2", nil }
	t.Cleanup(func() { readPluginPlainField = prevPlain })
	got = setNodeProviderCredentialRequest{}
	runCLIExpectOK(t, []string{"nodes", "providers", "connect", "--provider", "alibaba", "--api-url", srv.URL})
	if got.Mode != "ram-user" || got.Credentials["secret_key"] != "PROMPTED" || got.Credentials["access_key"] != "AK2" {
		t.Fatalf("recommended mode with prompts: %+v", got)
	}
}

func TestRun_NodesProvidersConnectModeFailurePrintsDocs(t *testing.T) {
	var got setNodeProviderCredentialRequest
	srv := modesServer(t, &got, true)
	file := filepath.Join(t.TempDir(), "f.json")
	_ = os.WriteFile(file, []byte(`{"access_key":"a","secret_key":"b"}`), 0o600)
	errOut := runCLIExpectAPIError(t, []string{"nodes", "providers", "connect", "--provider", "alibaba", "--mode", "ram-user", "--field-file", file, "--api-url", srv.URL})
	if !strings.Contains(errOut, "https://docs.example.test/ram") {
		t.Fatalf("stderr %q", errOut)
	}
}

func TestConnectHasNoFlagForPluginSecrets(t *testing.T) {
	for _, name := range []string{"secret_key", "secret-key", "access-key", "password", "token-value"} {
		if strings.Contains(nodesProvidersSetCredentialUsage("levelrail-cli"), "--"+name) {
			t.Fatalf("a secret must never be a flag: --%s", name)
		}
	}
	if _, err := readFieldFile(filepath.Join(t.TempDir(), "missing"), strings.NewReader("")); err == nil {
		t.Fatal("a missing field file must be refused")
	}
	m, err := readFieldFile("-", strings.NewReader(`{"a":"b"}`))
	if err != nil || m["a"] != "b" {
		t.Fatalf("stdin field file: %v %v", m, err)
	}
}
