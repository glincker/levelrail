package build

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/docker/cli/cli/config/types"
	bkclient "github.com/moby/buildkit/client"
	"github.com/moby/buildkit/client/llb"
	"github.com/moby/buildkit/frontend/dockerfile/parser"
	"github.com/moby/buildkit/frontend/dockerfile/shell"
	"github.com/moby/buildkit/session"
	"github.com/moby/buildkit/session/auth/authprovider"
	"github.com/moby/buildkit/solver/pb"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
)

// mirrorContexts overrides each external image a Dockerfile names with its
// mirrored copy, which works on the engine's embedded BuildKit too.
func mirrorContexts(m registrymirror.Mirror, dockerfile []byte, args map[string]string) (map[string]string, error) {
	// ref: b1f19199196a
	parsed, err := parser.Parse(strings.NewReader(string(dockerfile)))
	if err != nil {
		return nil, err
	}
	lex := shell.NewLex(parsed.EscapeToken)
	var env []string
	names := map[string]bool{}
	out := map[string]string{}
	add := func(image string) {
		if _, err := strconv.Atoi(image); err == nil || image == "" || image == "scratch" || names[strings.ToLower(image)] {
			return
		}
		to, ok := m.Rewrite(image)
		if !ok {
			return
		}
		if named, err := reference.ParseNormalizedNamed(image); err == nil {
			out["context:"+strings.TrimSuffix(reference.FamiliarString(named), ":latest")] = "docker-image://" + to
		}
	}
	// The AST is walked directly: the instructions package needs a module this repo does not carry.
	sawFrom := false
	for _, n := range parsed.AST.Children {
		switch strings.ToLower(n.Value) {
		case "arg":
			// Only ARGs above the first FROM can appear in a FROM line.
			for a := n.Next; !sawFrom && a != nil; a = a.Next {
				key, value, hasDefault := strings.Cut(a.Value, "=")
				if v, ok := args[key]; ok {
					env = append(env, key+"="+v)
				} else if hasDefault {
					env = append(env, key+"="+strings.Trim(value, `"'`))
				}
			}
		case "from":
			sawFrom = true
			if n.Next == nil {
				continue
			}
			base, _, err := lex.ProcessWord(n.Next.Value, shell.EnvsFromSlice(env))
			if err != nil {
				return nil, err
			}
			add(base)
			if as := n.Next.Next; as != nil && as.Next != nil && strings.EqualFold(as.Value, "as") {
				names[strings.ToLower(as.Next.Value)] = true
			}
		case "copy":
			for _, f := range n.Flags {
				if from, ok := strings.CutPrefix(f, "--from="); ok {
					add(from)
				}
			}
		}
	}
	return out, nil
}

// mirrorBuildAuth is the mirror login for a build's own pulls. It is granted only for pull
// scopes under a mirror target, so a FROM line cannot borrow it for other repositories.
// Calls without scopes (basic auth) are refused, they cannot be limited to a repository.
func mirrorBuildAuth(ctx context.Context, host string, scopes []string) types.AuthConfig {
	if len(scopes) == 0 {
		return types.AuthConfig{}
	}
	m := registrymirror.Current(ctx)
	for _, scope := range scopes {
		for _, one := range strings.Fields(scope) {
			parts := strings.Split(one, ":")
			if len(parts) != 3 || parts[0] != "repository" || parts[2] != "pull" || !m.Covers(host, parts[1]) {
				return types.AuthConfig{}
			}
		}
	}
	user, password, ok := registrymirror.Credential(ctx, host)
	if !ok {
		return types.AuthConfig{}
	}
	return types.AuthConfig{Username: user, Password: password}
}

// applyImageMirror points a Dockerfile solve at the mirror. A Dockerfile that
// cannot be parsed is left to the frontend to report.
func applyImageMirror(ctx context.Context, opt *bkclient.SolveOpt, dockerfile string, args map[string]string) {
	m := registrymirror.Current(ctx)
	if len(m.Targets()) == 0 {
		return
	}
	if len(opt.Session) == 0 {
		opt.Session = append(opt.Session, mirrorAuthProvider(ctx))
	}
	dt, err := os.ReadFile(dockerfile) //nolint:gosec // path already confined to the build root by the caller
	if err != nil {
		return
	}
	contexts, err := mirrorContexts(m, dt, args)
	if err != nil {
		return
	}
	for k, v := range contexts {
		opt.FrontendAttrs[k] = v
	}
}

// mirrorAuthProvider keeps the build's ctx: BuildKit calls back on its own, without our values.
func mirrorAuthProvider(build context.Context) session.Attachable {
	build = context.WithoutCancel(build)
	return authprovider.NewDockerAuthProvider(authprovider.DockerAuthProviderConfig{
		AuthConfigProvider: func(_ context.Context, h string, scopes []string, _ authprovider.ExpireCachedAuthCheck) (types.AuthConfig, error) {
			return mirrorBuildAuth(build, h, scopes), nil
		},
	})
}

// mirrorSources rewrites the image sources of a prebuilt LLB definition (Railpack).
func mirrorSources(ctx context.Context, def *llb.Definition) (*llb.Definition, error) {
	m := registrymirror.Current(ctx)
	if len(m.Targets()) == 0 {
		return def, nil
	}
	const scheme = "docker-image://"
	return rewriteOps(def, func(op *pb.Op) {
		src := op.GetSource()
		if src == nil || !strings.HasPrefix(src.Identifier, scheme) {
			return
		}
		if to, ok := m.Rewrite(strings.TrimPrefix(src.Identifier, scheme)); ok {
			src.Identifier = scheme + to
		}
	})
}
