package imageupdate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/docker"
)

// tokenRealmHosts are the registries whose token service is known to live on another host.
var tokenRealmHosts = map[string]string{
	"registry-1.docker.io": "auth.docker.io",
	"registry.gitlab.com":  "gitlab.com",
}

// Answer is what a registry said about one manifest.
type Answer struct {
	Digest string
	// LoginSent means the answer was given to the login, not to an anonymous request.
	LoginSent bool
}

// Lookup asks ref's registry for the manifest want names, a tag or a sha256 digest. Unlike
// ManifestDigest, a login is only sent to the registry's own host and port or its known token service.
func (l HTTPTagLister) Lookup(ctx context.Context, ref, want string, auth *docker.RegistryAuth) (Answer, error) {
	// ref: fa62871c725c
	out := Answer{LoginSent: auth != nil && (auth.Bearer != "" || auth.Username != "")}
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return out, fmt.Errorf("imageupdate: parse %q: %w", ref, err)
	}
	host := reference.Domain(named)
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	client := guardedClient(l.Client)
	u := "https://" + host + "/v2/" + reference.Path(named) + "/manifests/" + url.PathEscape(want)
	token := ""
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
		if err != nil {
			return out, ErrRegistryRequest
		}
		req.Header.Set("Accept", manifestAccept)
		switch {
		case token != "":
			req.Header.Set("Authorization", "Bearer "+token)
		case auth != nil && auth.Bearer != "":
			req.Header.Set("Authorization", "Bearer "+auth.Bearer)
		case auth != nil && auth.Username != "":
			req.SetBasicAuth(auth.Username, auth.Password)
		}
		resp, err := client.Do(req)
		if err != nil {
			return out, ErrRegistryRequest
		}
		_ = resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusOK:
			d := resp.Header.Get("Docker-Content-Digest")
			if !digestPattern.MatchString(d) {
				return out, ErrRegistryRequest
			}
			out.Digest = d
			return out, nil
		case resp.StatusCode == http.StatusTooManyRequests:
			return out, ErrRateLimited
		case resp.StatusCode == http.StatusUnauthorized && token == "":
			challenge := resp.Header.Get("Www-Authenticate")
			send := auth
			if strings.HasPrefix(strings.ToLower(challenge), "bearer ") {
				if !realmMayReceiveLogin(host, challenge) {
					send = nil
				}
				out.LoginSent = send != nil && send.Username != ""
			}
			token, err = fetchToken(ctx, client, challenge, send)
			// A busy or broken token service says nothing about the login.
			if errors.Is(err, ErrRateLimited) || errors.Is(err, ErrRegistryRequest) {
				return out, err
			}
			if err != nil || token == "" {
				return out, ErrCredentialsRequired
			}
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			return out, ErrCredentialsRequired
		case resp.StatusCode == http.StatusNotFound:
			return out, ErrImageNotFound
		default:
			return out, ErrRegistryRequest
		}
	}
}

func realmMayReceiveLogin(registryHost, challenge string) bool {
	params, err := challengeParams(challenge)
	if err != nil {
		return false
	}
	realm, err := url.Parse(params["realm"])
	if err != nil || realm.Scheme != "https" {
		return false
	}
	return strings.EqualFold(realm.Host, registryHost) || strings.EqualFold(realm.Host, tokenRealmHosts[registryHost])
}
