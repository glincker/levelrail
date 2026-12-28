package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"

	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/types/registry"
	dockerclient "github.com/moby/moby/client"
)

// ImagePusher uploads a local image and returns the manifest digest the registry accepted.
type ImagePusher interface {
	PushImage(ctx context.Context, ref string, auth *RegistryAuth) (string, error)
}

type pushMessage struct {
	Error  string `json:"error"`
	Status string `json:"status"`
	Aux    *struct {
		Digest string `json:"Digest"`
	} `json:"aux"`
}

// pushedLine is the closing status of a push. An engine with the containerd image store
// reports the digest only there.
var pushedLine = regexp.MustCompile(`digest: (sha256:[a-f0-9]{64}) size: [0-9]+`)

// PushImage implements ImagePusher. Only the platform this engine holds is uploaded.
func (c *Client) PushImage(ctx context.Context, ref string, auth *RegistryAuth) (string, error) {
	// ref: 142e7a2d22bf
	cfg := registry.AuthConfig{}
	if auth != nil {
		cfg = auth.authConfig()
	}
	encoded, err := authconfig.Encode(cfg)
	if err != nil {
		return "", fmt.Errorf("docker: push image %q: encode auth: %w", ref, err)
	}
	rc, err := c.cli.ImagePush(ctx, ref, dockerclient.ImagePushOptions{RegistryAuth: encoded})
	if err != nil {
		return "", fmt.Errorf("docker: push image %q: %w", ref, err)
	}
	defer func() { _ = rc.Close() }()
	return readPushStream(ref, rc)
}

func readPushStream(ref string, r io.Reader) (string, error) {
	dec := json.NewDecoder(r)
	digest, fromStatus := "", ""
	for {
		var m pushMessage
		if err := dec.Decode(&m); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return "", fmt.Errorf("docker: push image %q: read progress: %w", ref, err)
		}
		if m.Error != "" {
			return "", fmt.Errorf("docker: push image %q: %s", ref, m.Error)
		}
		if m.Aux != nil && m.Aux.Digest != "" {
			digest = m.Aux.Digest
		}
		if line := pushedLine.FindStringSubmatch(m.Status); line != nil {
			fromStatus = line[1]
		}
	}
	if digest == "" {
		digest = fromStatus
	}
	if digest == "" {
		return "", fmt.Errorf("docker: push image %q: the registry reported no digest", ref)
	}
	return digest, nil
}
