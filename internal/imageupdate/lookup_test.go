package imageupdate

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

// challengeRegistry asks for a token from realm, which answers status and never a token.
type challengeRegistry struct {
	realm  string
	status int
}

func (c challengeRegistry) RoundTrip(r *http.Request) (*http.Response, error) {
	resp := &http.Response{StatusCode: http.StatusUnauthorized, Header: http.Header{}, Body: http.NoBody, Request: r}
	if strings.HasPrefix(r.URL.String(), c.realm) {
		resp.StatusCode = c.status
		return resp, nil
	}
	resp.Header.Set("Www-Authenticate", `Bearer realm="`+c.realm+`",service="r"`)
	return resp, nil
}

func TestLookup_TokenService(t *testing.T) {
	t.Parallel()
	const own, other = "https://reg.example.com/token", "https://login.example.net/token"
	cases := []struct {
		name      string
		registry  challengeRegistry
		want      error
		loginSent bool
	}{
		{"rate limited", challengeRegistry{own, http.StatusTooManyRequests}, ErrRateLimited, true},
		{"outage", challengeRegistry{own, http.StatusBadGateway}, ErrRegistryRequest, true},
		{"login refused", challengeRegistry{own, http.StatusUnauthorized}, ErrCredentialsRequired, true},
		{"repeated realm", challengeRegistry{own + `",realm="` + other, http.StatusOK}, ErrRegistryRequest, false},
		{"another host", challengeRegistry{other, http.StatusForbidden}, ErrCredentialsRequired, false},
	}
	for _, c := range cases {
		lister := HTTPTagLister{Client: &http.Client{Transport: c.registry}}
		got, err := lister.Lookup(context.Background(), "reg.example.com/team/app", "1", &docker.RegistryAuth{Username: "u", Password: "p"})
		if !errors.Is(err, c.want) || got.LoginSent != c.loginSent {
			t.Errorf("%s = %+v, %v, want %v, login sent %v", c.name, got, err, c.want, c.loginSent)
		}
	}
}
