package buildahdriver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
)

var (
	// ramDirs are memory backed directories, so the mirror login never reaches a disk.
	// Never under /dev: chroot isolation shows the host's /dev to RUN steps.
	ramDirs = func() []string { return []string{os.Getenv("XDG_RUNTIME_DIR"), "/run"} }
	// confDirs are the drop-in directories a custom --registries-conf-dir replaces.
	confDirs = func() []string {
		home, _ := os.UserHomeDir()
		return []string{"/etc/containers/registries.conf.d", filepath.Join(home, ".config/containers/registries.conf.d")}
	}
)

const loginDirPrefix = "levelrail-mirror-"

// sweepLoginDirs removes login files a killed process left behind. Ours are stale too: it
// runs before the first build.
func sweepLoginDirs() {
	for _, base := range ramDirs() {
		if base == "" {
			continue
		}
		dirs, _ := filepath.Glob(filepath.Join(base, loginDirPrefix+"*"))
		for _, dir := range dirs {
			id, _, _ := strings.Cut(strings.TrimPrefix(filepath.Base(dir), loginDirPrefix), "-")
			pid, err := strconv.Atoi(id)
			if err != nil || (pid != os.Getpid() && processAlive(pid)) {
				continue
			}
			_ = os.RemoveAll(dir)
		}
	}
}

func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = p.Signal(syscall.Signal(0))
	return !errors.Is(err, os.ErrProcessDone) && !errors.Is(err, syscall.ESRCH)
}

// mirrorArgs points one build at the image mirror: global flags that go before the
// subcommand, flags that go after it, and a cleanup for the login file.
func mirrorArgs(ctx context.Context, isolation, tmp string, progress func(build.ProgressEvent)) (global, sub []string, cleanup func(), err error) {
	// ref: ebbea7f1966e
	cleanup = func() {}
	m := registrymirror.Current(ctx)
	targets := m.Targets()
	if len(targets) == 0 {
		return nil, nil, cleanup, nil
	}
	dir := filepath.Join(tmp, "registries.conf.d")
	if err := writeMirrorConf(dir, targets); err != nil {
		return nil, nil, cleanup, fmt.Errorf("buildah: write mirror config: %w", err)
	}
	global = []string{"--registries-conf-dir", dir}

	// Keyed by target path, so the login is not offered to other repositories on the host.
	auths := map[string]map[string]string{}
	for _, target := range targets {
		host, _, _ := strings.Cut(target, "/")
		if user, password, ok := registrymirror.Credential(ctx, host); ok {
			auths[target] = map[string]string{"auth": base64.StdEncoding.EncodeToString([]byte(user + ":" + password))}
		}
	}
	if len(auths) == 0 {
		return global, nil, cleanup, nil
	}
	if isolation == "" {
		isolation = os.Getenv("BUILDAH_ISOLATION")
	}
	if isolation == "chroot" {
		progress(build.ProgressEvent{Log: "image mirror login not used: chroot isolation could expose it to build steps", Stream: "stderr"})
		return global, nil, cleanup, nil
	}
	path, remove, err := writeRAMFile(auths)
	if err != nil {
		progress(build.ProgressEvent{Log: "image mirror login not used: no memory backed directory for it", Stream: "stderr"})
		return global, nil, cleanup, nil
	}
	return global, []string{"--authfile", path}, remove, nil
}

func writeMirrorConf(dir string, targets map[string]string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for i, src := range confDirs() {
		files, _ := filepath.Glob(filepath.Join(src, "*.conf"))
		for _, f := range files {
			data, err := os.ReadFile(f) //nolint:gosec // the host's own registry drop-ins
			if err != nil {
				continue
			}
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d-%s", i, filepath.Base(f))), data, 0o600); err != nil { //nolint:gosec // base name of a host drop-in, inside this build's private temp dir
				return err
			}
		}
	}
	var b strings.Builder
	for _, host := range slices.Sorted(maps.Keys(targets)) {
		fmt.Fprintf(&b, "[[registry]]\nprefix = %q\nlocation = %q\n\n", host, targets[host])
	}
	return os.WriteFile(filepath.Join(dir, "zz-levelrail-mirror.conf"), []byte(b.String()), 0o600)
}

// writeRAMFile merges auths into the host's own logins, which --authfile would otherwise hide.
func writeRAMFile(auths map[string]map[string]string) (string, func(), error) {
	all := map[string]json.RawMessage{}
	home, _ := os.UserHomeDir()
	for _, f := range []string{filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "containers/auth.json"), filepath.Join(home, ".docker/config.json")} {
		var have struct {
			Auths map[string]json.RawMessage `json:"auths"`
		}
		if data, err := os.ReadFile(f); err == nil && json.Unmarshal(data, &have) == nil && len(have.Auths) > 0 { //nolint:gosec // the host's own auth file
			maps.Copy(all, have.Auths)
			break
		}
	}
	for k, v := range auths {
		raw, err := json.Marshal(v)
		if err != nil {
			return "", nil, err
		}
		all[k] = raw
	}
	body, err := json.Marshal(map[string]any{"auths": all})
	if err != nil {
		return "", nil, err
	}
	for _, base := range ramDirs() {
		if base == "" {
			continue
		}
		dir, err := os.MkdirTemp(base, loginDirPrefix+strconv.Itoa(os.Getpid())+"-")
		if err != nil {
			continue
		}
		remove := func() { _ = os.RemoveAll(dir) }
		path := filepath.Join(dir, "auth.json")
		if err := os.WriteFile(path, body, 0o600); err != nil {
			remove()
			continue
		}
		return path, remove, nil
	}
	return "", nil, fmt.Errorf("buildah: no memory backed directory for the mirror login")
}
