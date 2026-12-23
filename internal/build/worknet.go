package build

import (
	"bufio"
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/moby/buildkit/client/llb"
	"github.com/moby/buildkit/solver/pb"
)

// Files that give local builds a company proxy and CA. Unset or missing means off.
const (
	EnvBuildProxyFile = "APP_BUILD_PROXY_FILE"
	EnvBuildCAFile    = "APP_BUILD_CA_FILE"
)

const (
	// CASecretID is the secret a Dockerfile mounts to trust the company CA.
	CASecretID   = "levelrail-ca"
	caSecretPath = "/run/secrets/levelrail-ca.pem" //nolint:gosec // a mount path, not a credential
	// BuildKit refuses a larger secret.
	caSecretMax = 500 << 10
)

// The tools that do not read the system store of a build image by themselves.
var caEnvNames = []string{"SSL_CERT_FILE", "NODE_EXTRA_CA_CERTS", "PIP_CERT", "REQUESTS_CA_BUNDLE", "CURL_CA_BUNDLE", "GIT_SSL_CAINFO"}

type workNetwork struct {
	httpProxy, httpsProxy, noProxy string
	ca                             []byte
	notes                          []string
}

func loadWorkNetwork() workNetwork {
	// ref: b047c2a410df
	var w workNetwork
	if raw := readWorkFile(os.Getenv(EnvBuildProxyFile)); raw != nil {
		sc := bufio.NewScanner(bytes.NewReader(raw))
		for sc.Scan() {
			k, v, _ := strings.Cut(sc.Text(), "=")
			switch k {
			case "HTTP_PROXY":
				w.httpProxy = v
			case "HTTPS_PROXY":
				w.httpsProxy = v
			case "NO_PROXY":
				w.noProxy = v
			}
		}
	}
	// A RUN step can print or save its proxy variables, so a password can never be handed to one.
	if strings.Contains(w.httpProxy, "@") || strings.Contains(w.httpsProxy, "@") {
		w.httpProxy, w.httpsProxy, w.noProxy = "", "", ""
		w.notes = append(w.notes, "proxy not given to build steps: it needs a password, which a build step could save in the image or print. RUN steps that download will fail behind it. Use a proxy without a password (for example a local authenticating relay) for builds.")
	} else if w.httpProxy != "" || w.httpsProxy != "" {
		w.notes = append(w.notes, "proxy given to build steps")
	}
	if ca := readWorkFile(os.Getenv(EnvBuildCAFile)); len(ca) > caSecretMax {
		w.notes = append(w.notes, "company CA not given to build steps: the trust bundle is too large for a build secret")
	} else if len(ca) > 0 {
		w.ca = ca
	}
	return w
}

func readWorkFile(path string) []byte {
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path) //nolint:gosec // operator-set path
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("build: work network file unreadable, not used", "path", path, "error", err)
	}
	return raw
}

func (w workNetwork) proxyArgs() map[string]string {
	out := map[string]string{}
	for name, v := range map[string]string{"HTTP_PROXY": w.httpProxy, "HTTPS_PROXY": w.httpsProxy, "NO_PROXY": w.noProxy} {
		if v != "" && (w.httpProxy != "" || w.httpsProxy != "") {
			out[name], out[strings.ToLower(name)] = v, v
		}
	}
	return out
}

// applyDockerfile passes the proxy as predefined build args, which stay out of history and the cache
// key, and offers the CA as an opt-in secret mount. Values the app set itself win.
func (w workNetwork) applyDockerfile(req Request) Request {
	if args := w.proxyArgs(); len(args) > 0 {
		// The app wins in any letter case: a tool may prefer the spelling it did not set.
		for name := range req.BuildArgs {
			maps.DeleteFunc(args, func(k, _ string) bool { return strings.EqualFold(k, name) })
		}
		maps.Copy(args, req.BuildArgs)
		req.BuildArgs = args
	}
	if _, taken := req.Secrets[CASecretID]; !taken && len(w.ca) > 0 {
		s := map[string][]byte{CASecretID: w.ca}
		maps.Copy(s, req.Secrets)
		req.Secrets = s
	}
	return req
}

func (w workNetwork) dockerfileNotes() []string {
	out := slices.Clone(w.notes)
	if len(w.ca) > 0 {
		out = append(out, "company CA is not trusted by RUN steps on its own. Add to each step that downloads: RUN --mount=type=secret,id="+CASecretID+",target="+caSecretPath+" SSL_CERT_FILE="+caSecretPath+" NODE_EXTRA_CA_CERTS="+caSecretPath+" <command>")
	}
	return out
}

func (w workNetwork) railpackNotes() []string {
	out := slices.Clone(w.notes)
	if len(w.ca) > 0 {
		out = append(out, "company CA mounted into build steps, not saved in the image")
	}
	return out
}

// applyRailpack sets the proxy and mounts the CA on every step. BuildKit keeps both out of layers,
// and the proxy out of the cache key too.
func (w workNetwork) applyRailpack(def *llb.Definition) (*llb.Definition, error) {
	proxy := w.httpProxy != "" || w.httpsProxy != ""
	if !proxy && len(w.ca) == 0 {
		return def, nil
	}
	return rewriteExecs(def, func(ex *pb.ExecOp) {
		if ex.Meta == nil {
			return
		}
		if proxy {
			ex.Meta.ProxyEnv = &pb.ProxyEnv{HttpProxy: w.httpProxy, HttpsProxy: w.httpsProxy, NoProxy: w.noProxy}
		}
		if len(w.ca) == 0 {
			return
		}
		ex.Mounts = append(ex.Mounts, &pb.Mount{
			Input: -1, Output: -1, Dest: caSecretPath, MountType: pb.MountType_SECRET,
			SecretOpt: &pb.SecretOpt{ID: CASecretID, Mode: 0o444},
		})
		for _, name := range caEnvNames {
			if !slices.ContainsFunc(ex.Meta.Env, func(e string) bool { return strings.HasPrefix(e, name+"=") }) {
				ex.Meta.Env = append(ex.Meta.Env, name+"="+caSecretPath)
			}
		}
	})
}
