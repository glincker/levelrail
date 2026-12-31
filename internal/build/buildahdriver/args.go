package buildahdriver

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/lazyre"
)

var secretIDRe = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

func checkIsolation(v string) error {
	switch v {
	case "", "chroot", "oci", "rootless":
		return nil
	}
	return fmt.Errorf("buildah: unknown isolation %q (want chroot, oci or rootless)", v)
}

// writeSecrets stores each secret in a 0600 file under dir and returns the --secret values pointing at them.
func writeSecrets(dir string, secrets map[string][]byte) ([]string, error) {
	ids := make([]string, 0, len(secrets))
	for id := range secrets {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if !secretIDRe.MatchString(id) {
			return nil, fmt.Errorf("buildah: secret id %q is not a plain identifier", id)
		}
		p := filepath.Join(dir, "secret-"+id)
		if err := os.WriteFile(p, secrets[id], 0o600); err != nil {
			return nil, fmt.Errorf("buildah: write secret file: %w", err)
		}
		out = append(out, "id="+id+",src="+p)
	}
	return out, nil
}

// refuseLocalBases stops a pulling build that names a localhost/ image: Buildah reads those from
// its own storage whatever the pull policy says.
func refuseLocalBases(dockerfile string, args map[string]string) error {
	images, err := build.ExternalImages(dockerfile, args)
	if err != nil {
		// Untrusted source already passed this same scan before dispatch; a trusted file may use more syntax.
		return nil //nolint:nilerr // see above
	}
	for _, image := range images {
		if strings.HasPrefix(strings.ToLower(image), "localhost/") {
			return fmt.Errorf("buildah: base image %q exists only on the build node, so it cannot be pulled", image)
		}
	}
	return nil
}

// buildArgv is the explicit argument list for `buildah build`; secrets appear only as file references.
func buildArgv(req build.Request, dockerfile, isolation, platform string, secretArgs []string) ([]string, error) {
	argv := []string{"build", "--layers", "--format", "docker", "--label", ownerLabel + "=true", "--label", docker.ImageBuiltLabel + "=true", "-t", req.Tag, "-f", dockerfile}
	if req.PullBase {
		if err := refuseLocalBases(dockerfile, req.BuildArgs); err != nil {
			return nil, err
		}
		argv = append(argv, "--pull=always")
	}
	if req.NoCache {
		argv = append(argv, "--no-cache")
	}
	if req.Target != "" {
		argv = append(argv, "--target", req.Target)
	}
	if isolation != "" {
		argv = append(argv, "--isolation", isolation)
	}
	if platform != "" {
		argv = append(argv, "--platform", platform)
	}
	switch req.Network {
	case build.NetworkNone:
		argv = append(argv, "--network=none")
	case build.NetworkBlockPrivate:
		return nil, build.ErrNetworkUnenforceable
	}
	keys := make([]string, 0, len(req.BuildArgs))
	for k := range req.BuildArgs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		argv = append(argv, "--build-arg", k+"="+req.BuildArgs[k])
	}
	for _, s := range secretArgs {
		argv = append(argv, "--secret", s)
	}
	return append(argv, "--", req.ContextDir), nil
}
