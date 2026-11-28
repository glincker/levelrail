package kodriver

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/build"
)

// pushUser matches the fixed basic-auth user the registry transfer path expects.
const pushUser = "levelrail-job"

var digestRe = regexp.MustCompile(`sha256:[a-f0-9]{64}`)

// plan is how one build delivers its image: the ko flags, extra environment and what to read afterwards.
type plan struct {
	version    string
	flags      []string
	env        []string
	digestFile string
	tarFile    string
}

// plan picks delivery: registry push with a grant, a tarball for a build node, else the local Docker daemon.
func (d *Driver) plan(req build.Request, tmp string, tarOut bool) (plan, error) {
	repo, version := splitTag(req.Tag)
	p := plan{version: version}
	switch {
	case req.Push != nil:
		pushRepo, pushVersion, err := build.SplitRef(req.Push.Ref)
		if err != nil {
			return plan{}, err
		}
		p.version = pushVersion
		cfgDir, err := writeDockerConfig(tmp, pushRepo, req.Push.Token)
		if err != nil {
			return plan{}, err
		}
		p.digestFile = filepath.Join(tmp, "digest")
		p.flags = []string{"--image-refs", p.digestFile}
		if req.Push.Insecure {
			p.flags = append(p.flags, "--insecure-registry")
		}
		p.env = []string{"KO_DOCKER_REPO=" + pushRepo, "DOCKER_CONFIG=" + cfgDir}
	case tarOut:
		p.tarFile = filepath.Join(tmp, "image.tar")
		p.flags = []string{"--push=false", "--tarball", p.tarFile}
		p.env = []string{"KO_DOCKER_REPO=" + repo}
	default:
		p.flags = []string{"--local"}
		p.env = []string{"KO_DOCKER_REPO=" + repo}
	}
	return p, nil
}

// finish reads the digest ko wrote or streams the tarball to out, so a tar never has to fit in memory.
func (p plan) finish(res *build.Result, out io.Writer) error {
	if p.digestFile != "" {
		raw, err := os.ReadFile(p.digestFile) //nolint:gosec // file inside this build's private temp dir
		if err != nil {
			return fmt.Errorf("ko: push wrote no image ref: %w", err)
		}
		digest := digestRe.FindString(strings.TrimSpace(string(raw)))
		if digest == "" {
			return fmt.Errorf("ko: push wrote no digest in %q", strings.TrimSpace(string(raw)))
		}
		res.Digest = digest
	}
	if p.tarFile == "" {
		return nil
	}
	f, err := os.Open(p.tarFile) //nolint:gosec // file inside this build's private temp dir
	if err != nil {
		return fmt.Errorf("ko: image tarball missing: %w", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := io.Copy(out, f); err != nil {
		return fmt.Errorf("ko: stream image tarball: %w", err)
	}
	return nil
}

// writeDockerConfig writes a registry auth config readable only by this process, so the token never reaches argv.
func writeDockerConfig(dir, repo, token string) (string, error) {
	host, _, _ := strings.Cut(repo, "/")
	cred := base64.StdEncoding.EncodeToString([]byte(pushUser + ":" + token))
	body, err := json.Marshal(map[string]map[string]map[string]string{"auths": {host: {"auth": cred}}})
	if err != nil {
		return "", err
	}
	cfgDir := filepath.Join(dir, "docker")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		return "", fmt.Errorf("ko: auth dir: %w", err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), body, 0o600); err != nil {
		return "", fmt.Errorf("ko: write auth file: %w", err)
	}
	return cfgDir, nil
}
