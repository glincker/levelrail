package docker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	dockerclient "github.com/moby/moby/client"
)

// Labels that mark a never started container whose only job is to reference a kept image.
const (
	HolderLabel       = hostReservedLabelPrefix + "image-holder"
	holderAppLabel    = hostReservedLabelPrefix + "image-holder-app"
	holderDeployLabel = hostReservedLabelPrefix + "image-holder-deploy"
	holderNetworkMode = "none"
	// holderEntrypoint satisfies images that declare no command; a holder is never started.
	holderEntrypoint = "/image-holder-never-starts"
	holderValue      = "true"
	notHolderValue   = "false"
	holderNameInfix  = "_imghold_"
)

// ErrHoldersDisabled means the client has no instance id, so it cannot tell its holders from another instance's.
var ErrHoldersDisabled = errors.New("docker: image holders are disabled without an instance id")

// HolderSpec describes one holder to create.
type HolderSpec struct {
	Name     string
	Image    string
	App      string
	DeployID string
}

// ImageHolder is one existing holder container of this instance.
type ImageHolder struct {
	ID       string
	Name     string
	App      string
	DeployID string
	ImageID  string
}

// HolderName names the holder of one app's rollback pin. The underscore keeps it from
// ever matching an app's "name-" container prefix; the hash keeps ids containing "_" apart.
func HolderName(namespace, app, deployID string) string {
	// ref: b65a1365ad6f
	clean := func(v string) string {
		return strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '.', r == '_':
				return r
			}
			return '-'
		}, v)
	}
	ns := strings.Trim(clean(namespace), "-._")
	if ns == "" {
		ns = "app"
	}
	sum := sha256.Sum256([]byte(namespace + "\x00" + app + "\x00" + deployID))
	return ns + holderNameInfix + clean(app) + "_" + clean(deployID) + "_" + hex.EncodeToString(sum[:6])
}

// ImageHolders manages holder containers: Docker refuses to prune an image any container references.
type ImageHolders interface {
	CreateImageHolder(ctx context.Context, spec HolderSpec) error
	ListImageHolders(ctx context.Context) ([]ImageHolder, error)
	RemoveImageHolder(ctx context.Context, id string) error
}

var _ ImageHolders = (*Client)(nil)

// Image labels are copied onto containers, so a holder also needs facts no image can supply.
func isHolderSummary(s container.Summary) bool {
	return s.Labels[HolderLabel] == holderValue && s.HostConfig.NetworkMode == holderNetworkMode && s.Command == holderEntrypoint
}

func isHolderInspect(r container.InspectResponse) bool {
	return r.HostConfig != nil && r.Config != nil &&
		r.Config.Labels[HolderLabel] == holderValue && string(r.HostConfig.NetworkMode) == holderNetworkMode &&
		len(r.Config.Entrypoint) == 1 && r.Config.Entrypoint[0] == holderEntrypoint
}

// isHolderEvent relies on the name because events carry no host config, and an image cannot set a name.
func isHolderEvent(attrs map[string]string) bool {
	return attrs[HolderLabel] == holderValue && strings.Contains(attrs["name"], holderNameInfix)
}

// workloadLabels overrides an image supplied holder label on every container that runs something.
func (c *Client) workloadLabels(labels map[string]string) map[string]string {
	out := make(map[string]string, len(labels)+2)
	for k, v := range labels {
		out[k] = v
	}
	out[HolderLabel] = notHolderValue
	return c.withInstanceLabel(out)
}

// withoutHolders drops holder containers, which no listing, sweep or count may treat as a workload.
func withoutHolders(in []container.Summary) []container.Summary {
	out := in[:0:0]
	for _, s := range in {
		if !isHolderSummary(s) {
			out = append(out, s)
		}
	}
	return out
}

// CreateImageHolder creates, and never starts, a container referencing spec.Image. An
// existing holder of the same name is replaced only when it holds other content.
func (c *Client) CreateImageHolder(ctx context.Context, spec HolderSpec) error {
	if !c.hasInstanceLabel() {
		return ErrHoldersDisabled
	}
	img, err := c.inspectImage(ctx, spec.Image)
	if err != nil {
		return fmt.Errorf("docker: holder %q: inspect image %q: %w", spec.Name, spec.Image, err)
	}
	// A tmpfs over each declared VOLUME stops Docker creating an anonymous volume for the holder.
	tmpfs := map[string]string{}
	if img.Config != nil {
		for path := range img.Config.Volumes {
			tmpfs[path] = ""
		}
	}
	cfg := &container.Config{
		Image:      c.runRef(ctx, spec.Image),
		Entrypoint: []string{holderEntrypoint},
		Labels:     c.withInstanceLabel(map[string]string{HolderLabel: holderValue, holderAppLabel: spec.App, holderDeployLabel: spec.DeployID}),
	}
	hc := &container.HostConfig{
		NetworkMode:   holderNetworkMode,
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyDisabled},
		CapDrop:       []string{"ALL"},
		SecurityOpt:   []string{"no-new-privileges"},
		Tmpfs:         tmpfs,
	}
	_, err = c.cli.ContainerCreate(ctx, dockerclient.ContainerCreateOptions{Config: cfg, HostConfig: hc, Name: spec.Name})
	if err == nil {
		return nil
	}
	if !cerrdefs.IsConflict(err) {
		return fmt.Errorf("docker: create image holder %q: %w", spec.Name, err)
	}
	old, ierr := c.containerInspect(ctx, spec.Name)
	if ierr != nil {
		return fmt.Errorf("docker: inspect image holder %q: %w", spec.Name, ierr)
	}
	if isHolderInspect(old) && old.Image == img.ID {
		return nil
	}
	if err := c.RemoveImageHolder(ctx, spec.Name); err != nil {
		return err
	}
	if _, err := c.cli.ContainerCreate(ctx, dockerclient.ContainerCreateOptions{Config: cfg, HostConfig: hc, Name: spec.Name}); err != nil {
		return fmt.Errorf("docker: recreate image holder %q: %w", spec.Name, err)
	}
	return nil
}

// ListImageHolders lists this instance's holders.
func (c *Client) ListImageHolders(ctx context.Context) ([]ImageHolder, error) {
	if !c.hasInstanceLabel() {
		return nil, nil
	}
	f := make(dockerclient.Filters)
	f.Add("label", HolderLabel+"="+holderValue)
	c.instanceLabelFilter(f)
	list, err := c.containerList(ctx, dockerclient.ContainerListOptions{All: true, Filters: f})
	if err != nil {
		return nil, fmt.Errorf("docker: list image holders: %w", err)
	}
	out := make([]ImageHolder, 0, len(list))
	for _, s := range list {
		if !isHolderSummary(s) {
			continue
		}
		out = append(out, ImageHolder{
			ID: s.ID, Name: strings.TrimPrefix(containerSummaryName(s), "/"), ImageID: s.ImageID,
			App: s.Labels[holderAppLabel], DeployID: s.Labels[holderDeployLabel],
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// RemoveImageHolder removes one holder by ID or name. It refuses any container
// that is not a holder of this instance; a missing one is not an error.
func (c *Client) RemoveImageHolder(ctx context.Context, id string) error {
	if !c.hasInstanceLabel() {
		return ErrHoldersDisabled
	}
	resp, err := c.containerInspect(ctx, id)
	if cerrdefs.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("docker: inspect image holder %q: %w", id, err)
	}
	if !isHolderInspect(resp) || resp.Config.Labels[c.instanceLabelKey] != c.instanceLabelValue {
		return fmt.Errorf("docker: container %q is not an image holder of this instance, not removed", id)
	}
	if _, err := c.cli.ContainerRemove(ctx, resp.ID, dockerclient.ContainerRemoveOptions{Force: true, RemoveVolumes: true}); err != nil && !cerrdefs.IsNotFound(err) {
		return fmt.Errorf("docker: remove image holder %q: %w", id, err)
	}
	return nil
}
