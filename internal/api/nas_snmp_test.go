package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/nas/synology"
)

type memNASSecrets map[string]string

func (m memNASSecrets) SetValue(_ context.Context, s, k, v string) error {
	m[s+"#"+k] = v
	return nil
}
func (m memNASSecrets) Resolve(_ context.Context, s, k string) (string, error) {
	return m[s+"#"+k], nil
}
func (m memNASSecrets) DeleteAll(_ context.Context, s string) error {
	for k := range m {
		if strings.HasPrefix(k, s+"#") {
			delete(m, k)
		}
	}
	return nil
}

type failingDeleteNASSecrets struct{ memNASSecrets }

func (failingDeleteNASSecrets) DeleteAll(context.Context, string) error {
	return errors.New("delete failed")
}

type emptyNASSession struct{}

func (emptyNASSession) Get([]string) (map[string]any, error) {
	return map[string]any{"1.3.6.1.4.1.6574.1.5.1.0": "DS920+"}, nil
}
func (emptyNASSession) Walk(string) (map[string]any, error) { return nil, nil }
func (emptyNASSession) Close() error                        { return nil }

func TestNASSNMPKeepsPasswordsWriteOnly(t *testing.T) {
	rt, database := newTestRouter(t)
	secretStore := memNASSecrets{}
	rt.networkShareSecrets = secretStore
	var got synology.Config
	rt.nasDial = func(_ context.Context, c synology.Config) (synology.Session, error) {
		got = c
		return emptyNASSession{}, nil
	}
	handler := rt.Handler()
	cookie := loginTestSession(t, rt, database)
	send := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		if strings.Contains(rec.Body.String(), "authpass-1") || strings.Contains(rec.Body.String(), "privpass-1") {
			t.Errorf("%s %s returned a password", method, path)
		}
		return rec
	}

	body := `{"host":"NAS.lan","username":"ro","auth_protocol":"sha","priv_protocol":"aes","auth_password":"authpass-1","priv_password":"privpass-1"}`
	if rec := send(http.MethodPut, "/api/v1/nas/snmp", body); rec.Code != http.StatusOK {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	update := `{"host":"nas.lan","username":"ro2","auth_protocol":"sha","priv_protocol":"aes","retries":2}`
	if rec := send(http.MethodPut, "/api/v1/nas/snmp", update); rec.Code != http.StatusOK {
		t.Fatalf("update = %d %s", rec.Code, rec.Body)
	}
	send(http.MethodGet, "/api/v1/nas/snmp", "")
	rec := send(http.MethodGet, "/api/v1/nas/snmp/health?host=nas.lan", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "DS920+") {
		t.Fatalf("health = %d %s", rec.Code, rec.Body)
	}
	if got.AuthPassword != "authpass-1" || got.PrivPassword != "privpass-1" || got.Username != "ro2" || got.Retries != 2 {
		t.Errorf("dial config lost stored settings: user %q retries %d", got.Username, got.Retries)
	}
	rt.networkShareSecrets = failingDeleteNASSecrets{secretStore}
	if rec := send(http.MethodDelete, "/api/v1/nas/snmp?host=nas.lan", ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("failed delete = %d", rec.Code)
	}
	rt.networkShareSecrets = secretStore
	if rec := send(http.MethodDelete, "/api/v1/nas/snmp?host=nas.lan", ""); rec.Code != http.StatusNoContent || len(secretStore) != 0 {
		t.Fatalf("delete = %d, %d secrets left", rec.Code, len(secretStore))
	}
}
