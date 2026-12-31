package apiclient

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

func TestHeldBySSH(t *testing.T) {
	const own = "p10\ncssh\nn127.0.0.1:41000\n"
	if !heldBySSH(own, "41000", 0) || !heldBySSH(own, "41000", 10) {
		t.Fatal("own ssh refused")
	}
	for name, out := range map[string]string{
		"other program": "p10\ncpython\nn127.0.0.1:41000\n",
		"wildcard only": "p10\ncssh\nn*:41000\n",
		"two holders":   own + "p11\ncnc\nn127.0.0.1:41000\n",
		"nothing":       "",
	} {
		if heldBySSH(out, "41000", 0) {
			t.Errorf("%s accepted", name)
		}
	}
	if heldBySSH(own, "41000", 11) {
		t.Error("another ssh accepted")
	}
}

func TestSSHTokenNotSentWithoutTunnel(t *testing.T) {
	refused := errors.New("not our ssh")
	t.Cleanup(SetSSHForwardCheck(func(context.Context, string, int) error { return refused }))
	registerSSHToken(Credentials{APIURL: "http://127.0.0.1:41999", Token: "ssh-test-token"}) //nolint:gosec // fake test value
	for target, want := range map[string]error{
		"http://127.0.0.1:41999/api/v1/apps": refused,
		"https://example.com/api/v1/apps":    errSSHTokenElsewhere,
	} {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(headerAuthorization, bearerPrefix+"ssh-test-token")
		res, err := LocalPinTransport().RoundTrip(req)
		if res != nil {
			_ = res.Body.Close()
		}
		if !errors.Is(err, want) {
			t.Errorf("%s: %v", target, err)
		}
	}
}
