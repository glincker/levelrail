package imagekeep

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/registrypin"
)

const (
	keptPrefix     = "lr-kept"
	maxNameLength  = 100
	shortDigestLen = 12
)

// ErrPublicDestination refuses a registry that can make a new repository public by itself.
var ErrPublicDestination = errors.New("a push to Docker Hub can create a public repository, so it cannot hold a copy")

var nameSeparators = regexp.MustCompile(`[^a-z0-9]+`)

// Repo is image's repository with its registry, without tag or digest; "" when unreadable.
func Repo(image string) string {
	// ref: 13753d65fe2d
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return ""
	}
	return named.Name()
}

// LocalRepos are the names the engine may know repo by: its own, and the mirror's when pulls
// go through one, since a digest pull through a mirror keeps the mirror's name.
func LocalRepos(ctx context.Context, repo string) []string {
	names := []string{repo}
	if mirrored, ok := registrypin.Current(ctx).Rewrite(repo); ok {
		names = append(names, Repo(mirrored))
	}
	return names
}

// Tag is image's tag, "" for a reference pinned by digest only.
func Tag(image string) string {
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return ""
	}
	if tagged, ok := named.(reference.Tagged); ok {
		return tagged.Tag()
	}
	if _, pinned := named.(reference.Digested); pinned {
		return ""
	}
	return "latest"
}

// CopyTag is the tag a kept copy is pushed under, so cleanup sees it as a named tag.
func CopyTag(digest string) string {
	hexPart := strings.TrimPrefix(digest, "sha256:")
	if len(hexPart) > shortDigestLen {
		hexPart = hexPart[:shortDigestLen]
	}
	return "keep-" + hexPart
}

// Destination is the repository a copy of sourceRepo goes to on host. ghcr.io only accepts
// paths under an owner, so the login's name is used there unless namespace is set.
func Destination(host, username, namespace, sourceRepo string) (string, error) {
	host = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://"), "/")
	switch strings.ToLower(host) {
	case "":
		return "", errors.New("the destination registry has no host")
	case "docker.io", "index.docker.io", "registry-1.docker.io", "index.docker.io/v1":
		return "", ErrPublicDestination
	}
	name := strings.Trim(nameSeparators.ReplaceAllString(strings.ToLower(sourceRepo), "-"), "-")
	if len(name) > maxNameLength {
		sum := sha256.Sum256([]byte(sourceRepo))
		name = strings.Trim(name[:maxNameLength], "-") + "-" + hex.EncodeToString(sum[:4])
	}
	namespace = strings.Trim(namespace, "/")
	if namespace == "" && strings.EqualFold(host, "ghcr.io") {
		namespace = strings.ToLower(username)
	}
	repo := host + "/" + keptPrefix + "/" + name
	if namespace != "" {
		repo = host + "/" + namespace + "/" + keptPrefix + "-" + name
	}
	named, err := reference.ParseNormalizedNamed(repo)
	if err != nil || named.Name() != repo {
		return "", fmt.Errorf("%q is not a usable repository name", repo)
	}
	return repo, nil
}
