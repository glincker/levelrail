package build

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	mediaDockerManifest = "application/vnd.docker.distribution.manifest.v2+json"
	mediaOCIManifest    = "application/vnd.oci.image.manifest.v1+json"
	mediaDockerList     = "application/vnd.docker.distribution.manifest.list.v2+json"
	mediaOCIIndex       = "application/vnd.oci.image.index.v1+json"

	// maxRegistryJSON is the manifest size registries accept, used for config blobs too.
	maxRegistryJSON = 4 << 20
)

// indexEntry is one platform of an image index.
type indexEntry struct {
	MediaType string        `json:"mediaType"`
	Digest    string        `json:"digest"`
	Size      int64         `json:"size"`
	Platform  indexPlatform `json:"platform"`
}

type indexPlatform struct {
	Architecture string `json:"architecture"`
	OS           string `json:"os"`
	Variant      string `json:"variant,omitempty"`
}

type imageIndex struct {
	SchemaVersion int          `json:"schemaVersion"`
	MediaType     string       `json:"mediaType"`
	Manifests     []indexEntry `json:"manifests"`
}

// publishIndex writes one index over parts to ref and returns its digest, confirmed by the registry.
func publishIndex(ctx context.Context, cfg TransferConfig, ref string, platforms []string, parts map[string]string) (string, error) {
	// ref: c817b8dd8a7a
	repo, tag, err := SplitRef(ref)
	if err != nil {
		return "", err
	}
	token, err := cfg.Issuer.Issue(repo, tag, cfg.TokenTTL)
	if err != nil {
		return "", err
	}
	defer cfg.Issuer.Revoke(token)
	client := &RegistryClient{Insecure: cfg.Insecure, Bearer: func(path string) (string, error) { return cfg.Exchange(token, path) }}

	idx := imageIndex{SchemaVersion: 2, MediaType: mediaDockerList}
	for _, p := range platforms {
		e, err := client.partEntry(ctx, repo, parts[p], p)
		if err != nil {
			return "", fmt.Errorf("build: %s part: %w", p, err)
		}
		if e.MediaType != mediaDockerManifest {
			idx.MediaType = mediaOCIIndex
		}
		idx.Manifests = append(idx.Manifests, e)
	}
	body, err := json.Marshal(idx)
	if err != nil {
		return "", fmt.Errorf("build: encode image index: %w", err)
	}
	if err := client.putManifest(ctx, repo, tag, idx.MediaType, body); err != nil {
		return "", err
	}
	digest := sha256Digest(body)
	if err := VerifyPushedDigest(ctx, cfg.Verifier, ref, digest); err != nil {
		return "", err
	}
	return digest, nil
}

func sha256Digest(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// partEntry reads a pushed part back and refuses one that is not an image for platform, whatever its builder said.
func (c *RegistryClient) partEntry(ctx context.Context, repo, digest, platform string) (indexEntry, error) {
	raw, err := c.fetch(ctx, repo, "manifests/"+digest, digest)
	if err != nil {
		return indexEntry{}, err
	}
	var m struct {
		MediaType string `json:"mediaType"`
		Config    struct {
			Digest string `json:"digest"`
		} `json:"config"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return indexEntry{}, fmt.Errorf("read image manifest: %w", err)
	}
	if m.MediaType == "" {
		// OCI manifests may leave the field out.
		m.MediaType = mediaOCIManifest
	}
	if (m.MediaType != mediaDockerManifest && m.MediaType != mediaOCIManifest) || !digestPattern.MatchString(m.Config.Digest) {
		return indexEntry{}, fmt.Errorf("the builder pushed %q instead of a single image", m.MediaType)
	}
	cfgRaw, err := c.fetch(ctx, repo, "blobs/"+m.Config.Digest, m.Config.Digest)
	if err != nil {
		return indexEntry{}, err
	}
	var got indexPlatform
	if err := json.Unmarshal(cfgRaw, &got); err != nil {
		return indexEntry{}, fmt.Errorf("read image config: %w", err)
	}
	if got.OS == "" || got.Architecture == "" || !SamePlatform(got.OS+"/"+got.Architecture, platform) {
		return indexEntry{}, fmt.Errorf("the builder made an image for %s/%s", got.OS, got.Architecture)
	}
	return indexEntry{MediaType: m.MediaType, Digest: digest, Size: int64(len(raw)), Platform: got}, nil
}

// fetch reads a manifest or a small blob and checks it against digest.
func (c *RegistryClient) fetch(ctx context.Context, repo, path, digest string) ([]byte, error) {
	resp, err := c.send(ctx, http.MethodGet, repo, path, manifestAccept, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("build: registry answered %d for %s", resp.StatusCode, path)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxRegistryJSON+1))
	if err != nil {
		return nil, fmt.Errorf("build: read %s from the registry: %w", path, err)
	}
	if len(raw) > maxRegistryJSON {
		return nil, fmt.Errorf("build: %s is larger than %d bytes", path, maxRegistryJSON)
	}
	if sha256Digest(raw) != digest {
		return nil, fmt.Errorf("build: registry content does not match %s", digest)
	}
	return raw, nil
}

func (c *RegistryClient) putManifest(ctx context.Context, repo, tag, mediaType string, body []byte) error {
	resp, err := c.send(ctx, http.MethodPut, repo, "manifests/"+tag, mediaType, body)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("build: registry answered %d when publishing the image index", resp.StatusCode)
	}
	return nil
}

// send makes one bearer request; mediaType is the Accept header of a read and the Content-Type of a write.
func (c *RegistryClient) send(ctx context.Context, method, repo, path, mediaType string, body []byte) (*http.Response, error) {
	host, name, ok := strings.Cut(repo, "/")
	if !ok || host == "" || name == "" || c.Bearer == nil {
		return nil, errors.New("build: registry client needs a host/repo and a token")
	}
	tok, err := c.Bearer(name)
	if err != nil || tok == "" {
		return nil, errors.New("build: registry token is not available")
	}
	scheme := "https"
	if c.Insecure {
		scheme = "http"
	}
	req, err := http.NewRequestWithContext(ctx, method, scheme+"://"+host+"/v2/"+name+"/"+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build: registry request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if body == nil {
		req.Header.Set("Accept", mediaType)
	} else {
		req.Header.Set("Content-Type", mediaType)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("build: registry request: %w", err)
	}
	return resp, nil
}
