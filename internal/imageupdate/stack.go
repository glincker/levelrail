package imageupdate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/distribution/reference"
	"gopkg.in/yaml.v3"
)

// SplitImage separates "repo:tag@digest" keeping the repository as written.
func SplitImage(image string) (repo, tag, digest string) {
	// ref: c370a460037d
	repo, digest, _ = strings.Cut(image, "@")
	if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
		repo, tag = repo[:i], repo[i+1:]
	}
	return repo, tag, digest
}

// JoinImage is the inverse of SplitImage.
func JoinImage(repo, tag, digest string) string {
	out := repo
	if tag != "" {
		out += ":" + tag
	}
	if digest != "" {
		out += "@" + digest
	}
	return out
}

// tagPrecision counts the dotted numbers of a release tag, so "16" never becomes "16.4".
func tagPrecision(tag string) int {
	m := tagPattern.FindStringSubmatch(tag)
	if m == nil {
		return 0
	}
	n := 0
	for i := 2; i <= 4; i++ {
		if m[i] != "" {
			n++
		}
	}
	return n
}

// StackCandidates picks the newest tag of the same major, and the newest one overall
// when that is a later major. Only tags shaped like current (suffix, precision) count.
func StackCandidates(tags []string, current string) (sameMajor, nextMajor string) {
	cur, _, ok := ParseTag(current)
	if !ok {
		return "", ""
	}
	want := tagPrecision(current)
	shaped := make([]string, 0, len(tags))
	for _, t := range tags {
		if tagPrecision(t) == want {
			shaped = append(shaped, t)
		}
	}
	rng, err := ParseRange(fmt.Sprintf("%d.x", cur[0]))
	if err != nil {
		return "", ""
	}
	if best, ok := NewestInRange(shaped, rng, current); ok && IsNewer(best, current) {
		sameMajor = best
	}
	if best, ok := NewestInRange(shaped, Range{}, current); ok && IsNewer(best, current) {
		if v, _, _ := ParseTag(best); v[0] != cur[0] {
			nextMajor = best
		}
	}
	return sameMajor, nextMajor
}

// ChangelogURL is where an operator reads what changed, "" for registries with no such page.
func ChangelogURL(image string) string {
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return ""
	}
	path := reference.Path(named)
	switch reference.Domain(named) {
	case "docker.io":
		if name, official := strings.CutPrefix(path, "library/"); official {
			return "https://hub.docker.com/_/" + name + "/tags"
		}
		return "https://hub.docker.com/r/" + path + "/tags"
	case "ghcr.io":
		parts := strings.SplitN(path, "/", 3)
		if len(parts) < 2 {
			return ""
		}
		return "https://github.com/" + parts[0] + "/" + parts[1] + "/releases"
	case "quay.io":
		return "https://quay.io/repository/" + path + "?tab=tags"
	}
	return ""
}

// serviceImageNodes maps each service key to its literal image: scalar.
func serviceImageNodes(body []byte) (map[string]*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("imageupdate: parse compose file: %w", err)
	}
	out := map[string]*yaml.Node{}
	if len(doc.Content) == 0 {
		return out, nil
	}
	services := mappingValue(doc.Content[0], "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return out, nil
	}
	for i := 0; i+1 < len(services.Content); i += 2 {
		if img := mappingValue(services.Content[i+1], "image"); img != nil && img.Kind == yaml.ScalarNode {
			out[services.Content[i].Value] = img
		}
	}
	return out, nil
}

func mappingValue(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// ComposeImages returns the image string of each service that states one.
func ComposeImages(body []byte) (map[string]string, error) {
	nodes, err := serviceImageNodes(body)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(nodes))
	for k, n := range nodes {
		out[k] = n.Value
	}
	return out, nil
}

// ErrImageNotRewritable means a service's image: line cannot be edited in place.
var ErrImageNotRewritable = errors.New("imageupdate: image cannot be rewritten in place")

// RewriteImages replaces the image of each named service, leaving the rest of the file byte for byte.
func RewriteImages(body []byte, images map[string]string) ([]byte, error) {
	nodes, err := serviceImageNodes(body)
	if err != nil {
		return nil, err
	}
	lines := bytes.SplitAfter(body, []byte("\n"))
	for key, next := range images {
		n := nodes[key]
		if n == nil || n.Line < 1 || n.Line > len(lines) || n.Value == "" {
			return nil, fmt.Errorf("%w: service %s", ErrImageNotRewritable, key)
		}
		line := string(lines[n.Line-1])
		start := 0
		for col := 1; col < n.Column && start < len(line); col++ {
			_, size := utf8.DecodeRuneInString(line[start:])
			start += size
		}
		at := strings.Index(line[start:], n.Value)
		if at < 0 {
			return nil, fmt.Errorf("%w: service %s", ErrImageNotRewritable, key)
		}
		at += start
		lines[n.Line-1] = []byte(line[:at] + next + line[at+len(n.Value):])
	}
	return bytes.Join(lines, nil), nil
}

// StackStore lists the stacks that asked for unattended updates.
type StackStore interface {
	ListAutoComposeUpdatePolicies(ctx context.Context) ([]string, error)
}

// StackApplier applies one stack's updates when its window is open; *api.Router satisfies it.
type StackApplier interface {
	AutoApplyComposeUpdates(ctx context.Context, appID string) (string, error)
}

// StackScheduler runs the opted-in stacks once per Tick.
type StackScheduler struct {
	Store   StackStore
	Applier StackApplier
	Logger  *slog.Logger
}

// Tick runs each opted-in stack; one stack's failure never stops the rest.
func (s *StackScheduler) Tick(ctx context.Context) error {
	apps, err := s.Store.ListAutoComposeUpdatePolicies(ctx)
	if err != nil {
		return fmt.Errorf("imageupdate: list opted-in stacks: %w", err)
	}
	var errs []error
	for _, app := range apps {
		result, err := s.Applier.AutoApplyComposeUpdates(ctx, app)
		if err != nil {
			errs = append(errs, fmt.Errorf("stack %q: %w", app, err))
			continue
		}
		s.Logger.Info("imageupdate: stack checked", slog.String("app", app), slog.String("result", result))
	}
	return errors.Join(errs...)
}
