package agent

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

// variantSource holds the main image and the part another CPU type needs, saved under its own tag.
type variantSource struct {
	fakeImageSource
	ids map[string]string
}

func (s *variantSource) InspectImageID(_ context.Context, ref string) (string, error) {
	return s.ids[ref], nil
}

func TestImageDelivery_SendsThePartForTheNode(t *testing.T) {
	const part = builtRef + "-linux-arm64-cccccccccccc"
	archive, partID, layerID := builtArchive(t)
	saved, err := io.ReadAll(renameArchive(io.NopCloser(bytes.NewReader(archive)), builtRef, part))
	if err != nil {
		t.Fatal(err)
	}
	mainID := "sha256:" + strings.Repeat("b", 64)
	src := &variantSource{fakeImageSource: fakeImageSource{archive: saved}, ids: map[string]string{builtRef: mainID, part: partID}}
	node := &imageNode{execRuntime: newExecRuntime(), loadID: partID, layers: []string{layerID}}
	tp := deliveryHarness(t, &src.fakeImageSource, node, 0)
	tp.images.Source = src
	tp.images.Variant = func(context.Context, string, string) (string, error) { return part, nil }
	for range 2 {
		if _, err := tp.Create(context.Background(), docker.ContainerSpec{Name: "web", Image: builtRef}); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}
	if src.count() != 1 {
		t.Fatalf("saves = %d, want 1", src.count())
	}
	if node.createSpec.Image != builtRef || node.createSpec.Labels[docker.SourceImageLabel] != mainID {
		t.Fatalf("image = %q, source label = %q", node.createSpec.Image, node.createSpec.Labels[docker.SourceImageLabel])
	}

	// The control plane lost its copy of the part and the registry is away.
	delete(src.ids, part)
	tp.images.Variant = func(context.Context, string, string) (string, error) { return part, io.ErrUnexpectedEOF }
	if _, err := tp.Create(context.Background(), docker.ContainerSpec{Name: "web", Image: builtRef}); err != nil {
		t.Fatalf("a node that has its part must not need the registry: %v", err)
	}
	node.mu.Lock()
	node.id = ""
	node.mu.Unlock()
	if _, err := tp.Create(context.Background(), docker.ContainerSpec{Name: "web", Image: builtRef}); err == nil {
		t.Fatal("a node without its part must not get another CPU type's image")
	}
}

func TestImageDelivery_UnverifiedCopyIsNotVouchedFor(t *testing.T) {
	const part = builtRef + "-linux-arm64-cccccccccccc"
	mainID, partID, stale := "sha256:"+strings.Repeat("b", 64), "sha256:"+strings.Repeat("c", 64), "sha256:"+strings.Repeat("d", 64)
	for name, tc := range map[string]struct {
		ids     map[string]string
		variant string
		err     error
		sent    string
		want    error
	}{
		"parts lookup fails":           {ids: map[string]string{builtRef: mainID}, err: io.ErrUnexpectedEOF, sent: stale, want: io.ErrUnexpectedEOF},
		"pull fails, nothing sent":     {ids: map[string]string{builtRef: mainID}, variant: part, err: io.ErrUnexpectedEOF, want: io.ErrUnexpectedEOF},
		"pull fails, other image sent": {ids: map[string]string{builtRef: mainID}, variant: part, err: io.ErrUnexpectedEOF, sent: partID, want: io.ErrUnexpectedEOF},
		"pull fails, this image sent":  {ids: map[string]string{builtRef: mainID}, variant: part, err: io.ErrUnexpectedEOF, sent: stale},
		"part vanished":                {ids: map[string]string{builtRef: mainID}, variant: part, want: ErrImageSourceMissing},
		"main image gone":              {ids: map[string]string{part: stale}, variant: part, want: ErrImageSourceMissing},
		"main image not restorable":    {ids: map[string]string{}, variant: part, err: io.ErrUnexpectedEOF, sent: stale, want: ErrImageSourceMissing},
	} {
		t.Run(name, func(t *testing.T) {
			src := &variantSource{ids: tc.ids}
			node := &imageNode{execRuntime: newExecRuntime(), id: stale}
			tp := deliveryHarness(t, &src.fakeImageSource, node, 0)
			tp.images.Source = src
			tp.images.Variant = func(context.Context, string, string) (string, error) { return tc.variant, tc.err }
			if tc.sent != "" {
				tp.images.sent[deliveryKey(tp.nodeID, builtRef, part)] = tc.sent
			}
			if err := tp.CheckImageDelivery(context.Background(), builtRef); !errors.Is(err, tc.want) {
				t.Fatalf("check = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestImageDelivery_RestoredMainImageIsTheSourceLabel(t *testing.T) {
	const part = builtRef + "-linux-arm64-cccccccccccc"
	mainID, partID := "sha256:"+strings.Repeat("b", 64), "sha256:"+strings.Repeat("c", 64)
	src := &variantSource{ids: map[string]string{part: partID}}
	node := &imageNode{execRuntime: newExecRuntime(), id: partID}
	tp := deliveryHarness(t, &src.fakeImageSource, node, 0)
	tp.images.Source = src
	tp.images.Variant = func(context.Context, string, string) (string, error) {
		src.ids[builtRef] = mainID
		return part, nil
	}
	if _, err := tp.Create(context.Background(), docker.ContainerSpec{Name: "web", Image: builtRef}); err != nil {
		t.Fatal(err)
	}
	if got := node.createSpec.Labels[docker.SourceImageLabel]; got != mainID {
		t.Fatalf("source label = %q, want %q", got, mainID)
	}
}

func TestRenameArchive_OnlyTouchesTagNames(t *testing.T) {
	var in bytes.Buffer
	tw := tar.NewWriter(&in)
	files := [][2]string{
		{"blobs/sha256/aa", "acme/web:abc-part"},
		{"index.json", `{"manifests":[{"annotations":{"io.containerd.image.name":"docker.io/acme/web:abc-part","org.opencontainers.image.ref.name":"abc-part"}}]}`},
		{"manifest.json", `[{"RepoTags":["acme/web:abc-part"]}]`},
		{"repositories", `{"acme/web":{"abc-part":"aa"}}`},
	}
	for _, f := range files {
		if err := tw.WriteHeader(&tar.Header{Name: f[0], Mode: 0o600, Size: int64(len(f[1]))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(f[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	rc := renameArchive(io.NopCloser(&in), "acme/web:abc-part", "acme/web:abc")
	defer func() { _ = rc.Close() }()
	tr := tar.NewReader(rc)
	for i, f := range files {
		h, err := tr.Next()
		if err != nil || h.Name != f[0] {
			t.Fatalf("entry %d = %v, %v", i, h, err)
		}
		got, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		want := f[1]
		if i > 0 {
			want = strings.ReplaceAll(want, "abc-part", "abc")
		}
		if string(got) != want {
			t.Errorf("%s = %s, want %s", f[0], got, want)
		}
	}
}
