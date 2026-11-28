package buildahdriver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploytrace"
)

// pushUser matches the fixed basic-auth user the registry transfer path expects.
const pushUser = "levelrail-job"

// deliver moves the built image where the deploy step reads it: the registry when a grant exists, else the local Docker daemon.
func (d *Driver) deliver(ctx context.Context, req build.Request, tmp string, rep *reporter, res *build.Result) error {
	return rep.phase(deploytrace.StagePush, func(log func(string, string)) error {
		if req.Push == nil {
			argv := []string{"push", req.Tag, "docker-daemon:" + req.Tag}
			return d.runDelivery(ctx, argv, log)
		}
		repo, _, err := build.SplitRef(req.Push.Ref)
		if err != nil {
			return err
		}
		auth, err := writeAuthFile(tmp, repo, req.Push.Token)
		if err != nil {
			return err
		}
		digestFile := filepath.Join(tmp, "digest")
		argv := []string{"push", "--authfile", auth, "--digestfile", digestFile}
		if req.Push.Insecure {
			argv = append(argv, "--tls-verify=false")
		}
		argv = append(argv, req.Tag, "docker://"+req.Push.Ref)
		if err := d.runDelivery(ctx, argv, log); err != nil {
			return err
		}
		raw, err := os.ReadFile(digestFile) //nolint:gosec // file inside this build's private temp dir
		if err != nil {
			return fmt.Errorf("buildah: push wrote no digest: %w", err)
		}
		res.Digest = strings.TrimSpace(string(raw))
		return nil
	})
}

func (d *Driver) runDelivery(ctx context.Context, argv []string, log func(string, string)) error {
	w := &lineWriter{emit: log, stream: "stdout"}
	e := &lineWriter{emit: log, stream: "stderr"}
	if err := runProcess(ctx, d.cfg.Binary, argv, w, e, d.cfg.CancelGrace); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("buildah: deliver image: %w", err)
	}
	return nil
}

// writeAuthFile writes a registry auth file readable only by this process, so the token never reaches argv or env.
func writeAuthFile(dir, repo, token string) (string, error) {
	host, _, _ := strings.Cut(repo, "/")
	cred := base64.StdEncoding.EncodeToString([]byte(pushUser + ":" + token))
	body, err := json.Marshal(map[string]map[string]map[string]string{"auths": {host: {"auth": cred}}})
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(p, body, 0o600); err != nil {
		return "", fmt.Errorf("buildah: write auth file: %w", err)
	}
	return p, nil
}
