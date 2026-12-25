package build

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// partRegistry is an in-memory registry that holds manifests by tag and digest, and config blobs.
type partRegistry struct {
	*httptest.Server
	mu    sync.Mutex
	files map[string][]byte
	types map[string]string
}

func newPartRegistry(t *testing.T) *partRegistry {
	t.Helper()
	g := &partRegistry{files: map[string][]byte{}, types: map[string]string{}}
	g.Server = httptest.NewServer(g)
	t.Cleanup(g.Close)
	return g
}

func (g *partRegistry) host() string { return strings.TrimPrefix(g.URL, "http://") }

func (g *partRegistry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodPut {
		body, _ := io.ReadAll(r.Body)
		g.put(r.URL.Path, r.Header.Get("Content-Type"), body)
		w.WriteHeader(http.StatusCreated)
		return
	}
	g.mu.Lock()
	body, ok := g.files[r.URL.Path]
	g.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Docker-Content-Digest", sha256Digest(body))
	_, _ = w.Write(body)
}

func (g *partRegistry) put(path, mediaType string, body []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.files[path], g.types[path] = body, mediaType
	g.files[path[:strings.LastIndex(path, "/")+1]+sha256Digest(body)] = body
}

// push stores a single image for platform under ref, as a builder would, and returns its digest.
func (g *partRegistry) push(ref, platform string) string {
	_, rest, _ := strings.Cut(ref, "/")
	name, tag, _ := strings.Cut(rest, ":")
	os, arch, _ := strings.Cut(platform, "/")
	config := fmt.Appendf(nil, `{"os":%q,"architecture":%q}`, os, arch)
	g.put("/v2/"+name+"/blobs/config", "", config)
	manifest := fmt.Appendf(nil, `{"schemaVersion":2,"mediaType":%q,"config":{"digest":%q}}`, mediaDockerManifest, sha256Digest(config))
	g.put("/v2/"+name+"/manifests/"+tag, mediaDockerManifest, manifest)
	return sha256Digest(manifest)
}

func (g *partRegistry) index(name, tag string) (imageIndex, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var idx imageIndex
	raw, ok := g.files["/v2/"+name+"/manifests/"+tag]
	return idx, ok && json.Unmarshal(raw, &idx) == nil
}

// partNodesFake builds on nodes; makes overrides the platform a node really produces.
type partNodesFake struct {
	reg   *partRegistry
	makes map[string]string
	fail  map[string]error
	mu    sync.Mutex
	built map[string]string
}

func (f *partNodesFake) NodeSupportsBuildPush(id string) bool { return id != "old" }

func (f *partNodesFake) BuildOnNode(_ context.Context, id string, req RemoteRequest, _ io.Writer, _ func(ProgressEvent)) (*Result, error) {
	f.mu.Lock()
	f.built[req.Platform] = id
	f.mu.Unlock()
	if err := f.fail[req.Platform]; err != nil {
		return nil, err
	}
	platform := req.Platform
	if p := f.makes[platform]; p != "" {
		platform = p
	}
	return &Result{Tag: req.Tag, Digest: f.reg.push(req.Push.Ref, platform)}, nil
}

// partDriver is a control plane builder that can produce every CPU type.
type partDriver struct {
	reg    *partRegistry
	mu     sync.Mutex
	pushed []string
	plain  int
	err    error
}

func (d *partDriver) Build(_ context.Context, req Request, _ func(ProgressEvent)) (*Result, error) {
	d.plain++
	return &Result{Tag: req.Tag}, d.err
}

func (d *partDriver) BuildRailpack(_ context.Context, req RailpackRequest, _ func(ProgressEvent)) (*Result, error) {
	d.plain++
	return &Result{Tag: req.Tag}, d.err
}

func (d *partDriver) BuildPushed(_ context.Context, req Request, _ func(ProgressEvent)) (*Result, error) {
	return d.push(req.Push, req.Platform), nil
}

func (d *partDriver) BuildRailpackPushed(_ context.Context, req RailpackRequest, _ func(ProgressEvent)) (*Result, error) {
	return d.push(req.Push, req.Platform), nil
}

func (d *partDriver) push(g *PushGrant, platform string) *Result {
	if platform == "" {
		platform = ContainerPlatform(HostPlatform())
	}
	d.mu.Lock()
	d.pushed = append(d.pushed, platform)
	d.mu.Unlock()
	return &Result{Digest: d.reg.push(g.Ref, platform)}
}

func (d *partDriver) Describe() DriverInfo                             { return buildKitInfo() }
func (d *partDriver) CacheConfig() CacheConfig                         { return CacheConfig{} }
func (d *partDriver) ImageSize(context.Context, string) int64          { return 0 }
func (d *partDriver) BuildPlatforms(context.Context) ([]string, error) { return MultiPlatforms(), nil }

type memParts map[string]ImageParts

func (m memParts) SaveImageParts(_ context.Context, p ImageParts) error { m[p.Tag] = p; return nil }
func (m memParts) DeleteImageParts(_ context.Context, tag string) error { delete(m, tag); return nil }
func (m memParts) ImageParts(_ context.Context, tag string) (ImageParts, bool, error) {
	p, ok := m[tag]
	return p, ok, nil
}

type partSetup struct {
	reg    *partRegistry
	nodes  *partNodesFake
	local  *partDriver
	parts  memParts
	pulled []string
	multi  *MultiPlatform
}

func newPartSetup(t *testing.T, infos []NodeInfo) *partSetup {
	t.Helper()
	now := time.Unix(1_000_000, 0)
	reg := newPartRegistry(t)
	s := &partSetup{reg: reg, parts: memParts{}, local: &partDriver{reg: reg},
		nodes: &partNodesFake{reg: reg, makes: map[string]string{}, fail: map[string]error{}, built: map[string]string{}}}
	issuer := testIssuer(t, &now)
	cfg := TransferConfig{Mode: TransferRegistry, TokenAuth: true, RegistryHost: reg.host(), Insecure: true, TokenTTL: time.Minute, Issuer: issuer,
		Verifier: &RegistryClient{Insecure: true, Bearer: func(string) (string, error) { return "pull", nil }},
		Pull: func(context.Context, string, string, string) error {
			return errors.New("a part must not be pulled as the image")
		},
		PullPlatform: func(_ context.Context, _, digest, tag, platform string) error {
			s.pulled = append(s.pulled, tag+" "+platform+" "+digest)
			return nil
		},
		Exchange: func(token, path string) (string, error) {
			_, err := issuer.VerifyRepo(token, reg.host()+"/"+path)
			return "push", err
		},
	}
	router := NewDriverRouter(s.local, func(context.Context) ([]NodeInfo, error) { return infos, nil }, s.nodes,
		WithRouterLogger(slog.New(slog.DiscardHandler)), WithRouterPolicy(func(context.Context) Policy { return Policy{} }),
		WithRouterTransfer(func(context.Context) TransferConfig { return cfg }))
	s.multi = NewMultiPlatform(router, router, s.parts)
	return s
}

func buildServer(id, arch string) NodeInfo {
	return NodeInfo{ID: id, Name: id, Arch: arch, AcceptsBuildWorkloads: true, Online: true}
}

func partRequest(t *testing.T) Request {
	return Request{ContextDir: t.TempDir(), Tag: "acme/web:abc", Platforms: MultiPlatforms()}
}

func TestMultiPlatformBuildsEachPartOnItsOwnServer(t *testing.T) {
	s := newPartSetup(t, []NodeInfo{buildServer("arm", "linux/arm64"), buildServer("intel", "linux/amd64")})
	res, err := s.multi.Build(context.Background(), partRequest(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.nodes.built["linux/arm64"] != "arm" || s.nodes.built["linux/amd64"] != "intel" {
		t.Fatalf("built = %v", s.nodes.built)
	}
	idx, ok := s.reg.index("acme/web", "abc")
	if !ok || idx.MediaType != mediaDockerList || len(idx.Manifests) != 2 || idx.Manifests[1].Platform.Architecture != "arm64" {
		t.Fatalf("index = %+v", idx)
	}
	p := s.parts["acme/web:abc"]
	if p.Digest != res.Digest || p.Parts["linux/arm64"] != idx.Manifests[1].Digest || p.App != AppFromTag("acme/web:abc") {
		t.Fatalf("parts = %+v, result = %+v", p, res)
	}
	want := "acme/web:abc " + ContainerPlatform(HostPlatform()) + " " + p.Parts[p.MainPlatform]
	if len(s.pulled) != 1 || s.pulled[0] != want {
		t.Fatalf("pulled = %v, want only the control plane's own part", s.pulled)
	}
	if res.Tag != "acme/web:abc" || !strings.Contains(res.BuilderNodeID, ",") || res.BuilderTrust != TrustServer {
		t.Fatalf("result = %+v", res)
	}
}

func TestMultiPlatformSkipsBuildersThatMayNotPush(t *testing.T) {
	personal, elastic := buildServer("mine", "linux/arm64"), buildServer("burst", "linux/arm64")
	personal.Trust, elastic.Elastic = TrustPersonal, true
	s := newPartSetup(t, []NodeInfo{personal, elastic, buildServer("old", "linux/arm64"), buildServer("intel", "linux/amd64")})
	if _, err := s.multi.Build(context.Background(), partRequest(t), nil); err != nil {
		t.Fatal(err)
	}
	if len(s.local.pushed) != 1 || s.local.pushed[0] != "linux/arm64" || s.nodes.built["linux/arm64"] != "" {
		t.Fatalf("local = %v, nodes = %v", s.local.pushed, s.nodes.built)
	}
}

func TestMultiPlatformPublishesNothingUnlessEveryPartIsRight(t *testing.T) {
	broken := errors.New("compile error")
	for name, breakIt := range map[string]func(*partSetup){
		"wrong cpu type": func(s *partSetup) { s.nodes.makes["linux/arm64"] = "linux/amd64" },
		"failed part":    func(s *partSetup) { s.nodes.fail["linux/arm64"] = broken },
	} {
		t.Run(name, func(t *testing.T) {
			s := newPartSetup(t, []NodeInfo{buildServer("arm", "linux/arm64"), buildServer("intel", "linux/amd64")})
			breakIt(s)
			_, err := s.multi.Build(context.Background(), partRequest(t), nil)
			if err == nil || !strings.Contains(err.Error(), "linux/arm64") {
				t.Fatalf("err = %v, want it to name the part", err)
			}
			if s.nodes.fail["linux/arm64"] != nil && !errors.Is(err, broken) {
				t.Fatalf("err = %v, want the build error kept", err)
			}
			if _, ok := s.reg.index("acme/web", "abc"); ok || len(s.parts) != 0 || len(s.pulled) != 0 {
				t.Fatalf("a broken build left parts %v, pulls %v", s.parts, s.pulled)
			}
		})
	}
}

func TestMultiPlatformNeedsARegistry(t *testing.T) {
	s := newPartSetup(t, nil)
	s.multi.router.transfer = func(context.Context) TransferConfig { return TransferConfig{Mode: TransferTar} }
	if _, err := s.multi.Build(context.Background(), partRequest(t), nil); !errors.Is(err, ErrMultiPlatformRegistry) {
		t.Fatalf("err = %v", err)
	}
	if s.local.plain != 0 || len(s.local.pushed) != 0 {
		t.Fatal("nothing may build without a registry")
	}
}

func TestMultiPlatformSingleTypeBuildForgetsOldParts(t *testing.T) {
	for name, tc := range map[string]struct {
		ctx       context.Context
		platforms []string
	}{
		"option off":         {context.Background(), nil},
		"pinned in the spec": {WithPlatform(context.Background(), "linux/amd64"), MultiPlatforms()},
	} {
		t.Run(name, func(t *testing.T) {
			s := newPartSetup(t, nil)
			s.parts["acme/web:abc"] = ImageParts{Tag: "acme/web:abc"}
			req := partRequest(t)
			req.Platforms = tc.platforms
			if _, err := s.multi.Build(tc.ctx, req, nil); err != nil {
				t.Fatal(err)
			}
			if s.local.plain != 1 || len(s.parts) != 0 {
				t.Fatalf("plain builds = %d, parts = %v", s.local.plain, s.parts)
			}
		})
	}
}

func TestMultiPlatformFailedSingleTypeBuildKeepsOldParts(t *testing.T) {
	for name, build := range map[string]func(*partSetup) error{
		"dockerfile": func(s *partSetup) error {
			req := partRequest(t)
			req.Platforms = nil
			_, err := s.multi.Build(context.Background(), req, nil)
			return err
		},
		"railpack": func(s *partSetup) error {
			_, err := s.multi.BuildRailpack(context.Background(), RailpackRequest{SourceDir: t.TempDir(), Tag: "acme/web:abc"}, nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newPartSetup(t, nil)
			s.local.err = errors.New("compile error")
			s.parts["acme/web:abc"] = ImageParts{Tag: "acme/web:abc"}
			if err := build(s); !errors.Is(err, s.local.err) {
				t.Fatalf("err = %v", err)
			}
			if len(s.parts) != 1 {
				t.Fatal("a failed build must keep the parts of the running release")
			}
		})
	}
}

func TestPartDeliveryRestoresTheMainPart(t *testing.T) {
	s := newPartSetup(t, nil)
	main, arm := "sha256:"+strings.Repeat("b", 64), "sha256:"+strings.Repeat("c", 64)
	s.parts["acme/web:abc"] = ImageParts{Tag: "acme/web:abc", Ref: "reg.example/acme/web:abc", MainPlatform: "linux/amd64",
		Parts: map[string]string{"linux/amd64": main, "linux/arm64": arm}}
	local := "acme/web:abc-linux-arm64-cccccccccccc"
	d := PartDelivery{Parts: s.parts, Config: s.multi.router.transfer,
		ImageID: func(_ context.Context, ref string) (string, error) {
			if ref == local {
				return "sha256:id", nil
			}
			return "", nil
		}}
	if got, err := d.Variant(context.Background(), "acme/web:abc", "linux/arm64"); err != nil || got != local {
		t.Fatalf("variant = %q, %v", got, err)
	}
	if want := "acme/web:abc linux/amd64 " + main; len(s.pulled) != 1 || s.pulled[0] != want {
		t.Fatalf("pulled = %v, want %q", s.pulled, want)
	}
}

func TestPartDeliveryVariant(t *testing.T) {
	digest := "sha256:" + strings.Repeat("c", 64)
	parts := memParts{"acme/web:abc": {Tag: "acme/web:abc", Ref: "reg.example/acme/web:abc", MainPlatform: "linux/amd64",
		Parts: map[string]string{"linux/amd64": "sha256:" + strings.Repeat("b", 64), "linux/arm64": digest}}}
	have := map[string]string{}
	d := PartDelivery{Parts: parts,
		ImageID: func(_ context.Context, ref string) (string, error) { return have[ref], nil },
		Config:  func(context.Context) TransferConfig { return TransferConfig{} }}
	ctx := context.Background()
	for _, c := range [][2]string{{"acme/web:abc", "linux/amd64"}, {"acme/web:other", "linux/arm64"}, {"acme/web:abc", ""}} {
		if got, err := d.Variant(ctx, c[0], c[1]); got != "" || err != nil {
			t.Fatalf("%v = %q, %v, want the image itself", c, got, err)
		}
	}
	if got, err := d.Variant(ctx, "acme/web:abc", "linux/arm64"); !errors.Is(err, ErrPartUnavailable) || got != "acme/web:abc-linux-arm64-cccccccccccc" {
		t.Fatalf("no registry: %q, %v, want the part named with the error", got, err)
	}
	have["acme/web:abc"], have["acme/web:abc-linux-arm64-cccccccccccc"] = "sha256:main", "sha256:id"
	if got, err := d.Variant(ctx, "acme/web:abc", "linux/arm64"); err != nil || got != "acme/web:abc-linux-arm64-cccccccccccc" {
		t.Fatalf("local part = %q, %v", got, err)
	}
}

func TestValidatePlatforms(t *testing.T) {
	for _, ok := range [][]string{nil, {"linux/arm64", "linux/amd64"}} {
		if err := ValidatePlatforms(ok); err != nil {
			t.Errorf("%v: %v", ok, err)
		}
	}
	for _, bad := range [][]string{{"linux/amd64"}, {"linux/amd64", "linux/amd64"}, {"linux/amd64", "windows/amd64"}} {
		if ValidatePlatforms(bad) == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}
