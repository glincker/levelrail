package imageupdate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/docker"
)

// ErrRateLimited means the registry asked callers to slow down.
var ErrRateLimited = errors.New("imageupdate: registry rate limit reached")

// ErrCredentialsRequired means the repository is not readable with the given credentials.
var ErrCredentialsRequired = errors.New("imageupdate: registry refused access to this image")

// ErrImageNotFound means the registry answered that the repository has no such tag.
// It wraps ErrRegistryRequest so callers that only know the broader error keep working.
var ErrImageNotFound = fmt.Errorf("%w: image or tag not found", ErrRegistryRequest)

var manifestAccept = strings.Join([]string{
	"application/vnd.oci.image.index.v1+json",
	"application/vnd.docker.distribution.manifest.list.v2+json",
	"application/vnd.oci.image.manifest.v1+json",
	"application/vnd.docker.distribution.manifest.v2+json",
}, ", ")

// ManifestDigest asks the registry what ref's tag points at with a HEAD, which
// does not count as a pull. auth must belong to ref's own registry.
func (l HTTPTagLister) ManifestDigest(ctx context.Context, ref string, auth *docker.RegistryAuth) (string, error) {
	// ref: 39882260facb
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return "", fmt.Errorf("imageupdate: parse %q: %w", ref, err)
	}
	tagged, ok := reference.TagNameOnly(named).(reference.Tagged)
	if !ok {
		return "", fmt.Errorf("imageupdate: %q has no tag to check", ref)
	}
	host := reference.Domain(named)
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	client := guardedClient(l.Client)
	u := "https://" + host + "/v2/" + reference.Path(named) + "/manifests/" + tagged.Tag()
	token := ""
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
		if err != nil {
			return "", ErrRegistryRequest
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
			return "", ErrRegistryRequest
		}
		_ = resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusOK:
			d := resp.Header.Get("Docker-Content-Digest")
			if !digestPattern.MatchString(d) {
				return "", ErrRegistryRequest
			}
			return d, nil
		case resp.StatusCode == http.StatusTooManyRequests:
			return "", ErrRateLimited
		case resp.StatusCode == http.StatusUnauthorized && token == "":
			token, err = fetchToken(ctx, client, resp.Header.Get("Www-Authenticate"), auth)
			if err != nil || token == "" {
				return "", ErrCredentialsRequired
			}
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			return "", ErrCredentialsRequired
		case resp.StatusCode == http.StatusNotFound:
			return "", ErrImageNotFound
		default:
			return "", ErrRegistryRequest
		}
	}
}
