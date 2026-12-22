package agent

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

const builtRef = "shop-web:abc123"

// builtArchive is a small `docker save` tar with a layer larger than the frame window.
func builtArchive(t *testing.T) (archive []byte, configID, layerID string) {
	t.Helper()
	digest := func(b []byte) string {
		sum := sha256.Sum256(b)
		return hex.EncodeToString(sum[:])
	}
	layer := bytes.Repeat([]byte("levelrail"), 400<<10)
	layerID = "sha256:" + digest(layer)
	config, err := json.Marshal(map[string]any{"rootfs": map[string]any{"type": "layers", "diff_ids": []string{layerID}}})
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := json.Marshal([]map[string]any{{"Config": digest(config) + ".json", "RepoTags": []string{builtRef}, "Layers": []string{"layer.tar"}}})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range []struct {
		name string
		body []byte
	}{{digest(config) + ".json", config}, {"layer.tar", layer}, {"manifest.json", manifest}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o600, Size: int64(len(f.body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(f.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), "sha256:" + digest(config), layerID
}

type fakeImageSource struct {
	id      string
	archive []byte
	mu      sync.Mutex
	saves   int
}

func (s *fakeImageSource) InspectImageID(context.Context, string) (string, error) { return s.id, nil }

func (s *fakeImageSource) SaveImage(context.Context, string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saves++
	return io.NopCloser(bytes.NewReader(s.archive)), nil
}

func (s *fakeImageSource) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saves
}

// imageNode is a node runtime that holds at most one image.
type imageNode struct {
	*execRuntime
	mu      sync.Mutex
	loadID  string
	layers  []string
	id      string
	got     int
	loadErr error
	block   bool
	started chan struct{}
	ended   chan struct{}
}

func (n *imageNode) InspectImageID(context.Context, string) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.id, nil
}

func (n *imageNode) InspectImageLayers(context.Context, string) ([]string, error) {
	return n.layers, nil
}

func (n *imageNode) LoadImage(ctx context.Context, r io.Reader) error {
	if n.loadErr != nil {
		return n.loadErr
	}
	if n.block {
		close(n.started)
		<-ctx.Done()
		close(n.ended)
		return ctx.Err()
	}
	b, err := io.ReadAll(r)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.got = len(b)
	if err == nil {
		n.id = n.loadID
	}
	return err
}

func deliveryHarness(t *testing.T, src *fakeImageSource, node *imageNode, maxBytes int64) *GRPCTransport {
	t.Helper()
	tp := newExecHarness(t, node)
	tp.caps.store([]string{CapImageLoad})
	tp.images = newImageDeliverer(ImageDelivery{
		Source: src,
		Built:  func(_ context.Context, ref string) (bool, error) { return ref == builtRef, nil },
		Limits: func(context.Context) ImageDeliveryLimits {
			return ImageDeliveryLimits{Timeout: time.Minute, MaxBytes: maxBytes, ChunkBytes: 16 << 10, Concurrency: 1}
		},
	})
	return tp
}

func TestImageDelivery_CreateSendsABuiltImageOnce(t *testing.T) {
	archive, configID, layerID := builtArchive(t)
	for name, nodeID := range map[string]string{"same store": configID, "other store type": "sha256:" + strings.Repeat("a", 64)} {
		t.Run(name, func(t *testing.T) {
			src := &fakeImageSource{id: configID, archive: archive}
			node := &imageNode{execRuntime: newExecRuntime(), loadID: nodeID, layers: []string{layerID}}
			tp := deliveryHarness(t, src, node, 0)
			for range 2 {
				if _, err := tp.Create(context.Background(), docker.ContainerSpec{Name: "web", Image: builtRef, ForcePull: true}); err != nil {
					t.Fatalf("Create: %v", err)
				}
			}
			if src.count() != 1 || node.got != len(archive) {
				t.Fatalf("saves = %d, node got %d bytes, want 1 save of %d", src.count(), node.got, len(archive))
			}
			want := ""
			if nodeID != configID {
				want = configID
			}
			if got := node.createSpec.Labels[docker.SourceImageLabel]; got != want || node.createSpec.ForcePull {
				t.Fatalf("source label = %q, want %q; force pull = %v", got, want, node.createSpec.ForcePull)
			}
		})
	}
}

func TestImageDelivery_Refusals(t *testing.T) {
	archive, configID, layerID := builtArchive(t)
	newNode := func() *imageNode {
		return &imageNode{execRuntime: newExecRuntime(), loadID: configID, layers: []string{layerID}}
	}
	t.Run("old agent", func(t *testing.T) {
		tp := deliveryHarness(t, &fakeImageSource{id: configID, archive: archive}, newNode(), 0)
		tp.caps.store(nil)
		if err := tp.CheckImageDelivery(context.Background(), builtRef); !errors.Is(err, ErrImageDeliveryUnsupported) {
			t.Fatalf("check = %v", err)
		}
		if _, err := tp.Create(context.Background(), docker.ContainerSpec{Image: builtRef}); !errors.Is(err, ErrImageDeliveryUnsupported) {
			t.Fatalf("create = %v", err)
		}
		if err := tp.CheckImageDelivery(context.Background(), "nginx:1"); err != nil {
			t.Fatalf("a registry image must not need delivery: %v", err)
		}
	})
	t.Run("image gone", func(t *testing.T) {
		tp := deliveryHarness(t, &fakeImageSource{}, newNode(), 0)
		if err := tp.PullImage(context.Background(), builtRef, nil); !errors.Is(err, ErrImageSourceMissing) {
			t.Fatalf("pull = %v", err)
		}
	})
	t.Run("too large", func(t *testing.T) {
		tp := deliveryHarness(t, &fakeImageSource{id: configID, archive: archive}, newNode(), 64<<10)
		if err := tp.PullImage(context.Background(), builtRef, nil); err == nil || !strings.Contains(err.Error(), "size limit") {
			t.Fatalf("pull = %v", err)
		}
	})
	t.Run("load fails", func(t *testing.T) {
		node := newNode()
		node.loadErr = errors.New("no space left on device")
		tp := deliveryHarness(t, &fakeImageSource{id: configID, archive: archive}, node, 0)
		if err := tp.PullImage(context.Background(), builtRef, nil); err == nil || !strings.Contains(err.Error(), "no space left") {
			t.Fatalf("pull = %v", err)
		}
	})
	t.Run("other content", func(t *testing.T) {
		node := newNode()
		node.layers = []string{"sha256:" + strings.Repeat("b", 64)}
		tp := deliveryHarness(t, &fakeImageSource{id: configID, archive: archive}, node, 0)
		if err := tp.PullImage(context.Background(), builtRef, nil); err == nil || !strings.Contains(err.Error(), "differ") {
			t.Fatalf("pull = %v", err)
		}
	})
}

func TestImageDelivery_CancelStopsTheNodeLoad(t *testing.T) {
	archive, configID, layerID := builtArchive(t)
	node := &imageNode{execRuntime: newExecRuntime(), loadID: configID, layers: []string{layerID}, block: true, started: make(chan struct{}), ended: make(chan struct{})}
	tp := deliveryHarness(t, &fakeImageSource{id: configID, archive: archive}, node, 0)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-node.started
		cancel()
	}()
	if err := tp.PullImage(ctx, builtRef, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("pull = %v", err)
	}
	select {
	case <-node.ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the node kept loading after the caller cancelled")
	}
}

func TestAgentCapabilities_IncludeImageLoad(t *testing.T) {
	if !slices.Contains(agentCapabilities(), CapImageLoad) {
		t.Fatal("image_load is not advertised")
	}
}
