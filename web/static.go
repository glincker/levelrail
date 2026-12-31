package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/gzip"
)

const (
	cacheImmutable  = "public, max-age=31536000, immutable"
	cacheRevalidate = "no-cache"
	assetsPrefix    = "assets/"
	// Past this many cached gzip bytes, bodies are rebuilt per request.
	maxGzipCacheBytes = 24 << 20
)

var (
	hashedAsset = regexp.MustCompile(`-[A-Za-z0-9_-]{8,}\.[A-Za-z0-9]+$`)

	// Must match COMPRESSIBLE in web/vite-plugins/precompress.ts.
	compressibleExt = map[string]bool{
		".js": true, ".mjs": true, ".css": true, ".html": true, ".svg": true,
		".json": true, ".map": true, ".txt": true, ".xml": true, ".webmanifest": true,
	}
)

// staticFiles serves the embedded build with long-lived caching for
// content-hashed assets, strong ETags, and build-time precompressed
// .br siblings (written by vite-plugins/precompress.ts).
type staticFiles struct {
	dist  fs.FS
	etags sync.Map
	// gz caches gzip bodies built on demand, so gzip-only clients (plain
	// http) get compressed bytes without embedding a second variant.
	gz      sync.Map
	gzBytes atomic.Int64
}

type gzBody struct {
	etag string
	data []byte
}

func (s *staticFiles) gzipped(name string) (gzBody, bool) {
	if v, ok := s.gz.Load(name); ok {
		return v.(gzBody), true
	}
	raw, err := s.readFile(name)
	if err != nil {
		return gzBody{}, false
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err := zw.Write(raw); err != nil || zw.Close() != nil || buf.Len() >= len(raw) {
		return gzBody{}, false
	}
	b := gzBody{etag: bodyETag(buf.Bytes()), data: buf.Bytes()}
	size := int64(len(b.data))
	if s.gzBytes.Add(size) > maxGzipCacheBytes {
		s.gzBytes.Add(-size)
	} else if _, loaded := s.gz.LoadOrStore(name, b); loaded {
		s.gzBytes.Add(-size)
	}
	return b, true
}

// unpacked rebuilds the raw bytes of a file the release embed step packed
// away (only name.br is embedded), for clients that do not accept br. Only the ETag is cached, not the body, to bound memory.
func (s *staticFiles) unpacked(name string) ([]byte, string, error) {
	f, err := s.dist.Open(name + ".br")
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(brotli.NewReader(f))
	if err != nil {
		return nil, "", err
	}
	key := "raw:" + name
	if v, ok := s.etags.Load(key); ok {
		return data, v.(string), nil
	}
	etag := bodyETag(data)
	s.etags.Store(key, etag)
	return data, etag, nil
}

// readFile reads a dist file, falling back to the packed .br sibling.
func (s *staticFiles) readFile(name string) ([]byte, error) {
	if s.isFile(name) {
		return fs.ReadFile(s.dist, name)
	}
	data, _, err := s.unpacked(name)
	return data, err
}

func (s *staticFiles) isFile(name string) bool {
	info, err := fs.Stat(s.dist, name)
	return err == nil && !info.IsDir()
}

// exists reports whether name is a servable file; precompressed siblings
// are internal variants, not routable URLs. A file packed by the embed step
// (raw removed, only .br left) still exists under its original name.
func (s *staticFiles) exists(name string) bool {
	ext := path.Ext(name)
	if ext == ".br" || ext == ".gz" {
		base := strings.TrimSuffix(name, ext)
		return s.isFile(name) && !s.isFile(base) && !compressibleExt[strings.ToLower(path.Ext(base))]
	}
	if s.isFile(name) {
		return true
	}
	return compressibleExt[strings.ToLower(ext)] && s.isFile(name+".br")
}

func acceptedEncodings(header string) map[string]bool {
	out := map[string]bool{}
	for _, part := range strings.Split(header, ",") {
		token, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		token = strings.ToLower(strings.TrimSpace(token))
		if token == "" {
			continue
		}
		q := 1.0
		if v, ok := strings.CutPrefix(strings.ReplaceAll(strings.TrimSpace(params), " ", ""), "q="); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				q = f
			}
		}
		out[token] = q > 0
	}
	return out
}

func (s *staticFiles) serve(w http.ResponseWriter, r *http.Request, name string) {
	h := w.Header()
	ext := strings.ToLower(path.Ext(name))
	file, enc := name, ""
	var gzb *gzBody
	var plain []byte
	var plainETag string
	if compressibleExt[ext] {
		h.Add("Vary", "Accept-Encoding")
		accepted := acceptedEncodings(r.Header.Get("Accept-Encoding"))
		if accepted["br"] && s.isFile(name+".br") {
			file, enc = name+".br", "br"
		}
		if enc == "" && accepted["gzip"] {
			if b, ok := s.gzipped(name); ok {
				gzb, enc = &b, "gzip"
			}
		}
		if enc == "" && !s.isFile(name) {
			data, etag, err := s.unpacked(name)
			if err != nil {
				http.Error(w, "asset unavailable", http.StatusNotAcceptable)
				return
			}
			plain, plainETag = data, etag
		}
	}
	if plain != nil {
		if typ := mime.TypeByExtension(ext); typ != "" {
			h.Set("Content-Type", typ)
		}
		h.Set("ETag", plainETag)
		if strings.HasPrefix(name, assetsPrefix) && hashedAsset.MatchString(name) {
			h.Set("Cache-Control", cacheImmutable)
		} else {
			h.Set("Cache-Control", cacheRevalidate)
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(plain))
		return
	}
	if gzb != nil {
		if typ := mime.TypeByExtension(ext); typ != "" {
			h.Set("Content-Type", typ)
		}
		h.Set("Content-Encoding", enc)
		h.Set("ETag", gzb.etag)
		if strings.HasPrefix(name, assetsPrefix) && hashedAsset.MatchString(name) {
			h.Set("Cache-Control", cacheImmutable)
		} else {
			h.Set("Cache-Control", cacheRevalidate)
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(gzb.data))
		return
	}
	etag, rs, closeFn, err := s.open(file)
	if err != nil {
		http.Error(w, "asset unavailable", http.StatusInternalServerError)
		return
	}
	defer closeFn()

	if typ := mime.TypeByExtension(ext); typ != "" {
		h.Set("Content-Type", typ)
	}
	if enc != "" {
		h.Set("Content-Encoding", enc)
	}
	h.Set("ETag", etag)
	if strings.HasPrefix(name, assetsPrefix) && hashedAsset.MatchString(name) {
		h.Set("Cache-Control", cacheImmutable)
	} else {
		h.Set("Cache-Control", cacheRevalidate)
	}
	http.ServeContent(w, r, name, time.Time{}, rs)
}

// open returns the file as a ReadSeeker plus its strong ETag, hashed once
// per file and cached for the life of the process (the FS is immutable).
func (s *staticFiles) open(file string) (string, io.ReadSeeker, func(), error) {
	f, err := s.dist.Open(file)
	if err != nil {
		return "", nil, nil, err
	}
	rs, ok := f.(io.ReadSeeker)
	closeFn := func() { _ = f.Close() }
	if !ok {
		data, err := io.ReadAll(f)
		closeFn()
		if err != nil {
			return "", nil, nil, err
		}
		rs, closeFn = bytes.NewReader(data), func() {}
	}
	if v, ok := s.etags.Load(file); ok {
		return v.(string), rs, closeFn, nil
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, rs); err != nil {
		closeFn()
		return "", nil, nil, err
	}
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		closeFn()
		return "", nil, nil, err
	}
	etag := `"` + hex.EncodeToString(sum.Sum(nil))[:32] + `"`
	s.etags.Store(file, etag)
	return etag, rs, closeFn, nil
}

func bodyETag(body []byte) string {
	sum := sha256.Sum256(body)
	return `"` + hex.EncodeToString(sum[:])[:32] + `"`
}
