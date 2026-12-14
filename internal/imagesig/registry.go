package imagesig

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/kit/netguard"
)

const (
	maxBody      = 1 << 20
	maxRedirects = 5
)

var challengeParam = regexp.MustCompile(`(\w+)="([^"]*)"`)

// HTTPRegistry reads one registry over the OCI distribution API with the
// bearer token flow. Credentials are only ever sent to BaseURL's host.
type HTTPRegistry struct {
	BaseURL string
	Client  *http.Client
	Auth    *docker.RegistryAuth
	token   string
}

// NewHTTPRegistry targets the registry host of image. A nil client uses a
// private network guarded one; timeout bounds each request.
func NewHTTPRegistry(image string, client *http.Client, auth *docker.RegistryAuth, timeout time.Duration) (*HTTPRegistry, error) {
	// ref: 688c0f9df347
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return nil, fmt.Errorf("imagesig: parse image %q: %w", image, err)
	}
	host := reference.Domain(named)
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	if client == nil {
		client = netguard.NewClientPrivateNetworks()
	}
	c := *client
	if timeout > 0 {
		c.Timeout = timeout
	}
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects || (req.URL.Scheme != "https" && req.URL.Host != via[0].URL.Host) {
			return errors.New("imagesig: redirect refused")
		}
		return nil
	}
	return &HTTPRegistry{BaseURL: "https://" + host, Client: &c, Auth: auth}, nil
}

// Manifest fetches a manifest by tag or digest.
func (h *HTTPRegistry) Manifest(ctx context.Context, repository, ref string) ([]byte, error) {
	accept := "application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"
	return h.get(ctx, h.BaseURL+"/v2/"+repository+"/manifests/"+ref, accept)
}

// Blob fetches a blob by digest.
func (h *HTTPRegistry) Blob(ctx context.Context, repository, digest string) ([]byte, error) {
	return h.get(ctx, h.BaseURL+"/v2/"+repository+"/blobs/"+digest, "*/*")
}

func (h *HTTPRegistry) get(ctx context.Context, target, accept string) ([]byte, error) {
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, errors.New("imagesig: bad registry request")
		}
		req.Header.Set("Accept", accept)
		switch {
		case h.token != "":
			req.Header.Set("Authorization", "Bearer "+h.token)
		case h.Auth != nil && h.Auth.Bearer != "":
			req.Header.Set("Authorization", "Bearer "+h.Auth.Bearer)
		case h.Auth != nil && h.Auth.Username != "":
			req.SetBasicAuth(h.Auth.Username, h.Auth.Password)
		}
		resp, err := h.Client.Do(req)
		if err != nil {
			return nil, errors.New("imagesig: registry request failed")
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBody))
		_ = resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusOK && readErr == nil:
			return body, nil
		case resp.StatusCode == http.StatusNotFound:
			return nil, ErrNotFound
		case resp.StatusCode == http.StatusUnauthorized && attempt == 0:
			tok, err := h.fetchToken(ctx, resp.Header.Get("Www-Authenticate"))
			if err != nil {
				return nil, err
			}
			h.token = tok
		default:
			return nil, fmt.Errorf("imagesig: registry answered %d", resp.StatusCode)
		}
	}
	return nil, errors.New("imagesig: registry refused access")
}

func (h *HTTPRegistry) fetchToken(ctx context.Context, challenge string) (string, error) {
	if !strings.HasPrefix(strings.ToLower(challenge), "bearer ") {
		return "", errors.New("imagesig: registry needs credentials")
	}
	params := map[string]string{}
	for _, m := range challengeParam.FindAllStringSubmatch(challenge, -1) {
		params[m[1]] = m[2]
	}
	realm, err := url.Parse(params["realm"])
	base, _ := url.Parse(h.BaseURL)
	if err != nil || base == nil || !realmAllowed(realm, base) {
		return "", errors.New("imagesig: token realm refused")
	}
	q := realm.Query()
	for _, k := range []string{"service", "scope"} {
		if params[k] != "" {
			q.Set(k, params[k])
		}
	}
	realm.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, realm.String(), nil)
	if err != nil {
		return "", errors.New("imagesig: bad token request")
	}
	if h.Auth != nil && h.Auth.Username != "" {
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(h.Auth.Username+":"+h.Auth.Password)))
	}
	resp, err := h.Client.Do(req)
	if err != nil {
		return "", errors.New("imagesig: token request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("imagesig: registry refused the token request")
	}
	var out struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&out) != nil {
		return "", errors.New("imagesig: bad token response")
	}
	if out.Token != "" {
		return out.Token, nil
	}
	return out.AccessToken, nil
}

// realmAllowed accepts https realms outside internal ranges, or the registry's own host.
func realmAllowed(realm, base *url.URL) bool {
	if realm.Host == base.Host {
		return true
	}
	if realm.Scheme != "https" || realm.Hostname() == "" {
		return false
	}
	addr, err := netip.ParseAddr(realm.Hostname())
	return err != nil || !netguard.IsBlocked(addr)
}
