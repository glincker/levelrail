package peerbackup

import (
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
)

// Space serves the subset of WebDAV the backup client uses, confined to one directory.
type Space struct {
	// Dir is this peer's own directory; os.Root keeps every path and symlink inside it.
	Dir string
	// Full reports that no more bytes should be accepted.
	Full func() error
	// Idle bounds the gap between upload chunks, replacing the server wide body timeout.
	Idle time.Duration
	// Quota caps the bytes stored in Dir and MaxPuts its parallel uploads; both need Tracker.
	Quota   int64
	MaxPuts int
	Tracker *Tracker
}

const fullCheckEvery = 64 << 20

var errFull = errors.New("peerbackup: not enough free space")

// relName turns the part of the URL after Prefix into a root relative name.
func relName(raw string) (string, bool) {
	// ref: cd506855bd01
	if strings.ContainsAny(raw, "\x00\\") {
		return "", false
	}
	for _, s := range strings.Split(raw, "/") {
		if s == ".." {
			return "", false
		}
	}
	name := strings.Trim(path.Clean("/"+raw), "/")
	if name == "" {
		return ".", true
	}
	return name, true
}

// ServeHTTP expects r.URL.Path to start with Prefix and the caller to be authenticated.
func (s Space) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name, ok := relName(strings.TrimPrefix(r.URL.Path, Prefix))
	if !ok {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		http.Error(w, "storage unavailable", http.StatusInternalServerError)
		return
	}
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		http.Error(w, "storage unavailable", http.StatusInternalServerError)
		return
	}
	defer func() { _ = root.Close() }()
	switch r.Method {
	case "MKCOL":
		err = root.Mkdir(name, 0o700)
		if errors.Is(err, fs.ErrExist) {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		finish(w, err, http.StatusCreated)
	case http.MethodPut:
		finish(w, s.put(w, r, root, name), http.StatusCreated)
	case "MOVE":
		s.move(w, r, root, name)
	case http.MethodGet, http.MethodHead:
		s.get(w, r, root, name)
	case http.MethodDelete:
		if name == "." {
			http.Error(w, "refused", http.StatusForbidden)
			return
		}
		err = root.Remove(name)
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		finish(w, err, http.StatusNoContent)
	case "PROPFIND":
		s.propfind(w, r, root, name)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func finish(w http.ResponseWriter, err error, ok int) {
	switch {
	case err == nil:
		w.WriteHeader(ok)
	case errors.Is(err, errFull):
		http.Error(w, "not enough free space", http.StatusInsufficientStorage)
	case errors.Is(err, errQuota):
		http.Error(w, "backup quota for this server is used up", http.StatusInsufficientStorage)
	case errors.Is(err, errBusy):
		http.Error(w, "too many uploads at once", http.StatusTooManyRequests)
	case errors.Is(err, fs.ErrNotExist):
		w.WriteHeader(http.StatusNotFound)
	default:
		w.WriteHeader(http.StatusConflict)
	}
}

type guardedUpload struct {
	r     io.Reader
	rc    *http.ResponseController
	space Space
	since int
	// count charges n bytes against the quota.
	count func(n int) error
}

func (g *guardedUpload) Read(p []byte) (int, error) {
	if g.space.Idle > 0 {
		_ = g.rc.SetReadDeadline(time.Now().Add(g.space.Idle))
	}
	n, err := g.r.Read(p)
	if g.count != nil {
		if qerr := g.count(n); qerr != nil {
			return n, qerr
		}
	}
	if g.since += n; g.since >= fullCheckEvery {
		g.since = 0
		if g.space.Full != nil && g.space.Full() != nil {
			return n, errFull
		}
	}
	return n, err
}

func (s Space) put(w http.ResponseWriter, r *http.Request, root *os.Root, name string) error {
	if s.Full != nil && s.Full() != nil {
		return errFull
	}
	up := &guardedUpload{r: r.Body, rc: http.NewResponseController(w), space: s}
	var written, replaced int64
	var lease *usage
	if s.Tracker != nil {
		u, err := s.Tracker.begin(s.Dir, root, s.MaxPuts)
		if err != nil {
			return err
		}
		defer s.Tracker.end(s.Dir)
		lease = u
		if st, err := root.Stat(name); err == nil && st.Mode().IsRegular() {
			replaced = st.Size()
		}
		after := s.Tracker.add(u, 0) - replaced
		if after >= s.Quota || r.ContentLength > s.Quota-after {
			return errQuota
		}
		up.count = func(n int) error {
			written += int64(n)
			if s.Tracker.add(u, int64(n)) > s.Quota {
				return errQuota
			}
			return nil
		}
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if lease != nil {
		s.Tracker.add(lease, -replaced)
	}
	_, err = io.Copy(f, up)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = root.Remove(name)
		if lease != nil {
			s.Tracker.add(lease, -written)
		}
	}
	return err
}

func (s Space) move(w http.ResponseWriter, r *http.Request, root *os.Root, name string) {
	u, err := url.Parse(r.Header.Get("Destination"))
	if err != nil || !strings.HasPrefix(u.Path, Prefix) {
		http.Error(w, "invalid destination", http.StatusBadRequest)
		return
	}
	to, ok := relName(strings.TrimPrefix(u.Path, Prefix))
	if !ok || to == "." || name == "." {
		http.Error(w, "invalid destination", http.StatusBadRequest)
		return
	}
	finish(w, root.Rename(name, to), http.StatusCreated)
}

func (s Space) get(w http.ResponseWriter, r *http.Request, root *os.Root, name string) {
	f, err := root.Open(name)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

type davProp struct {
	Length *int64    `xml:"d:getcontentlength,omitempty"`
	Type   *struct{} `xml:"d:resourcetype>d:collection,omitempty"`
}

type davResponse struct {
	Href string  `xml:"d:href"`
	Prop davProp `xml:"d:propstat>d:prop"`
}

type davList struct {
	XMLName   xml.Name      `xml:"d:multistatus"`
	NS        string        `xml:"xmlns:d,attr"`
	Responses []davResponse `xml:"d:response"`
}

func entry(href string, info fs.FileInfo) davResponse {
	p := davProp{}
	if info.IsDir() {
		p.Type = &struct{}{}
	} else {
		n := info.Size()
		p.Length = &n
	}
	return davResponse{Href: (&url.URL{Path: href}).EscapedPath(), Prop: p}
}

// propfind answers depth 1: the entry itself and, for a directory, its direct children.
func (s Space) propfind(w http.ResponseWriter, r *http.Request, root *os.Root, name string) {
	f, err := root.Open(name)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	self := strings.TrimRight(r.URL.Path, "/")
	out := davList{NS: "DAV:", Responses: []davResponse{entry(self, st)}}
	if st.IsDir() {
		kids, err := f.ReadDir(-1)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for _, k := range kids {
			info, err := k.Info()
			if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
				continue
			}
			out.Responses = append(out.Responses, entry(self+"/"+k.Name(), info))
		}
	}
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = io.WriteString(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(out)
}
