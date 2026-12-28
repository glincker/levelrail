package localbuild

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

const maxImageIndexBytes = 1 << 20

// ErrUnsafeImage means the upload is not a plain single image from `docker save`.
var ErrUnsafeImage = errors.New("unsafe or unsupported image archive")

func unsafeImage(format string, a ...any) error {
	// ref: ce04c8715515
	return fmt.Errorf("%w: "+format, append([]any{ErrUnsafeImage}, a...)...)
}

// Retag copies a `docker save` tar from r to w, naming the image tag and nothing
// else, so an upload can never take over another image's name. Only known keys
// are copied into the two name carrying files.
func Retag(w io.Writer, r io.Reader, tag string) error {
	repo, version, ok := strings.Cut(tag, ":")
	if !ok || repo == "" || version == "" {
		return fmt.Errorf("retag: %q is not name:version", tag)
	}
	in, out := tar.NewReader(r), tar.NewWriter(w)
	sawManifest := false
	for {
		h, err := in.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return unsafeImage("not a tar: %v", err)
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		name := strings.TrimSuffix(h.Name, "/")
		if name != path.Clean(name) || path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
			return unsafeImage("entry path %q", h.Name)
		}
		// A link could redirect a later write onto the manifest.
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
			return unsafeImage("entry %q is not a file or directory", h.Name)
		}
		if name == "repositories" {
			continue
		}
		var body []byte
		if name == "manifest.json" || name == "index.json" {
			if h.Typeflag != tar.TypeReg || h.Size > maxImageIndexBytes {
				return unsafeImage("%s is too large", name)
			}
			raw, err := io.ReadAll(in)
			if err != nil {
				return unsafeImage("read %s: %v", name, err)
			}
			if name == "manifest.json" {
				body, err = rewriteManifest(raw, tag)
				sawManifest = true
			} else {
				body, err = rewriteIndex(raw, tag, version)
			}
			if err != nil {
				return err
			}
		}
		size := h.Size
		if body != nil {
			size = int64(len(body))
		}
		if err := out.WriteHeader(&tar.Header{Name: h.Name, Typeflag: h.Typeflag, Size: size, Mode: h.Mode}); err != nil {
			return fmt.Errorf("retag: write header: %w", err)
		}
		if body != nil {
			_, err = out.Write(body)
		} else {
			_, err = io.Copy(out, in) //nolint:gosec // the caller caps the decompressed stream
		}
		if err != nil {
			return fmt.Errorf("retag: copy %q: %w", h.Name, err)
		}
	}
	if !sawManifest {
		return unsafeImage("no manifest.json, send the output of docker save")
	}
	return out.Close()
}

func rewriteManifest(raw []byte, tag string) ([]byte, error) {
	var in []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &in); err != nil || len(in) != 1 {
		return nil, unsafeImage("manifest.json must list exactly one image")
	}
	return json.Marshal([]map[string]any{{"Config": in[0]["Config"], "RepoTags": []string{tag}, "Layers": in[0]["Layers"]}})
}

func rewriteIndex(raw []byte, tag, version string) ([]byte, error) {
	var in struct {
		Manifests []map[string]json.RawMessage `json:"manifests"`
	}
	if err := json.Unmarshal(raw, &in); err != nil || len(in.Manifests) != 1 {
		return nil, unsafeImage("index.json must list exactly one image")
	}
	m := map[string]any{"annotations": map[string]string{
		"io.containerd.image.name":          "docker.io/library/" + tag,
		"org.opencontainers.image.ref.name": version,
	}}
	for _, k := range []string{"mediaType", "digest", "size", "platform"} {
		if v, ok := in.Manifests[0][k]; ok {
			m[k] = v
		}
	}
	return json.Marshal(map[string]any{"schemaVersion": 2, "mediaType": "application/vnd.oci.image.index.v1+json", "manifests": []any{m}})
}
