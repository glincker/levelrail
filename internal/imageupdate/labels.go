package imageupdate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/docker"
)

const (
	labelSource   = "org.opencontainers.image.source"
	labelRevision = "org.opencontainers.image.revision"
	maxConfigBody = 1 << 20
)

// ImageSource is where an image says it was built from.
type ImageSource struct{ URL, Revision string }

type ociManifest struct {
	Config struct {
		Digest string `json:"digest"`
	} `json:"config"`
	Manifests []struct {
		Digest   string `json:"digest"`
		Platform struct {
			OS           string `json:"os"`
			Architecture string `json:"architecture"`
		} `json:"platform"`
	} `json:"manifests"`
}

// SourceInfo reads the source and revision labels of want, a tag or digest of ref. A login is
// sent under the same rules as Lookup.
func (l HTTPTagLister) SourceInfo(ctx context.Context, ref, want string, auth *docker.RegistryAuth) (ImageSource, error) {
	// ref: 33dc9c839774
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ImageSource{}, fmt.Errorf("imageupdate: parse %q: %w", ref, err)
	}
	host := reference.Domain(named)
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	base := "https://" + host + "/v2/" + reference.Path(named)
	client := guardedClient(l.Client)
	// A blob download is usually redirected to a CDN; Go drops Authorization on another host.
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > maxRegistryRedirects || req.URL.Scheme != "https" {
			return ErrRegistryRequest
		}
		return nil
	}
	token := ""
	get := func(path, accept string, out any) error {
		for {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
			if err != nil {
				return ErrRegistryRequest
			}
			req.Header.Set("Accept", accept)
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
				return ErrRegistryRequest
			}
			if resp.StatusCode == http.StatusUnauthorized && token == "" {
				challenge := resp.Header.Get("Www-Authenticate")
				_ = resp.Body.Close()
				send := auth
				if !realmMayReceiveLogin(host, challenge) {
					send = nil
				}
				if token, err = fetchToken(ctx, client, challenge, send); err != nil || token == "" {
					return ErrCredentialsRequired
				}
				continue
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusOK {
				return ErrRegistryRequest
			}
			return json.NewDecoder(io.LimitReader(resp.Body, maxConfigBody)).Decode(out)
		}
	}

	var m ociManifest
	if err := get("/manifests/"+url.PathEscape(want), manifestAccept, &m); err != nil {
		return ImageSource{}, err
	}
	if len(m.Manifests) > 0 {
		pick := m.Manifests[0].Digest
		for _, p := range m.Manifests {
			if p.Platform.OS == "linux" && p.Platform.Architecture == "amd64" {
				pick = p.Digest
				break
			}
		}
		m = ociManifest{}
		if err := get("/manifests/"+url.PathEscape(pick), manifestAccept, &m); err != nil {
			return ImageSource{}, err
		}
	}
	if !digestPattern.MatchString(m.Config.Digest) {
		return ImageSource{}, ErrRegistryRequest
	}
	var cfg struct {
		Config struct {
			Labels map[string]string `json:"Labels"`
		} `json:"config"`
	}
	if err := get("/blobs/"+m.Config.Digest, "*/*", &cfg); err != nil {
		return ImageSource{}, err
	}
	return ImageSource{URL: strings.TrimSpace(cfg.Config.Labels[labelSource]), Revision: cfg.Config.Labels[labelRevision]}, nil
}

// SourceChangelogURL is the compare or releases page of a source on github.com or gitlab.com,
// "" for anything else: a label is publisher input and never becomes an arbitrary link.
func SourceChangelogURL(from, to ImageSource) string {
	u, err := url.Parse(strings.TrimSuffix(strings.TrimSuffix(to.URL, "/"), ".git"))
	if err != nil || u.Scheme != "https" || u.User != nil || strings.Count(strings.Trim(u.Path, "/"), "/") < 1 {
		return ""
	}
	sep := "/"
	switch u.Host {
	case "github.com":
	case "gitlab.com":
		sep = "/-/"
	default:
		return ""
	}
	page := "https://" + u.Host + "/" + strings.Trim(u.EscapedPath(), "/") + sep
	if from.Revision != "" && to.Revision != "" && from.Revision != to.Revision && from.URL == to.URL {
		return page + "compare/" + url.PathEscape(from.Revision) + "..." + url.PathEscape(to.Revision)
	}
	return page + "releases"
}
