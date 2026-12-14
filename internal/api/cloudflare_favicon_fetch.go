package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/html"

	"github.com/glincker/levelrail/internal/platformimport"
)

const (
	faviconDialTimeout   = 3 * time.Second
	faviconTotalTimeout  = 8 * time.Second
	faviconMaxRedirects  = 3
	faviconHTMLReadLimit = 256 << 10
	faviconMaxCandidates = 4
)

var errFaviconRejected = errors.New("favicon: no usable icon")

// faviconFetcher downloads a zone's own site icon. The policy is checked at dial time so DNS rebinding cannot reach an internal address.
type faviconFetcher struct {
	policy  platformimport.NetworkPolicy
	tlsConf *tls.Config
	// remap sends host:port to another address, only set by tests that run a local origin.
	remap map[string]string
}

type faviconResult struct {
	data  []byte
	ctype string
	etag  string
}

func (f *faviconFetcher) control(_, address string, _ syscall.RawConn) error {
	// ref: 52e3f67eaed7
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	return f.policy.Check(ip)
}

func (f *faviconFetcher) client() *http.Client {
	dialer := &net.Dialer{Timeout: faviconDialTimeout, Control: f.control}
	conf := f.tlsConf
	if conf == nil {
		conf = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return &http.Client{
		Timeout: faviconTotalTimeout,
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if to, ok := f.remap[addr]; ok {
					addr = to
				}
				return dialer.DialContext(ctx, network, addr)
			},
			TLSHandshakeTimeout: faviconDialTimeout,
			TLSClientConfig:     conf,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > faviconMaxRedirects {
				return errors.New("favicon: too many redirects")
			}
			if req.URL.Scheme != "https" {
				return errors.New("favicon: redirect leaves https")
			}
			return nil
		},
	}
}

// fetch tries /favicon.ico and then the icon links of the home page. A nil result with an error is a negative answer.
func (f *faviconFetcher) fetch(ctx context.Context, host string, maxBytes int) (*faviconResult, error) {
	if !cloudflarePurgeHostRE.MatchString(host) {
		return nil, errFaviconRejected
	}
	ctx, cancel := context.WithTimeout(ctx, faviconTotalTimeout)
	defer cancel()
	c := f.client()
	base := &url.URL{Scheme: "https", Host: host}
	if res, err := f.getIcon(ctx, c, base.JoinPath("favicon.ico"), maxBytes); err == nil {
		return res, nil
	}
	body, final, err := f.get(ctx, c, base.JoinPath("/"), faviconHTMLReadLimit, true)
	if err != nil {
		return nil, err
	}
	for _, href := range iconLinks(body) {
		ref, perr := url.Parse(href)
		if perr != nil {
			continue
		}
		target := final.ResolveReference(ref)
		if target.Scheme != "https" || target.Host == "" {
			continue
		}
		if res, ierr := f.getIcon(ctx, c, target, maxBytes); ierr == nil {
			return res, nil
		}
	}
	return nil, errFaviconRejected
}

func (f *faviconFetcher) getIcon(ctx context.Context, c *http.Client, u *url.URL, maxBytes int) (*faviconResult, error) {
	data, _, err := f.get(ctx, c, u, maxBytes, false)
	if err != nil {
		return nil, err
	}
	ctype, ok := sniffFavicon(data)
	if !ok {
		return nil, errFaviconRejected
	}
	sum := sha256.Sum256(data)
	return &faviconResult{data: data, ctype: ctype, etag: `"` + hex.EncodeToString(sum[:8]) + `"`}, nil
}

// get reads at most limit bytes; an oversize icon is rejected, an oversize page is cut because only its head matters.
func (f *faviconFetcher) get(ctx context.Context, c *http.Client, u *url.URL, limit int, truncate bool) ([]byte, *url.URL, error) {
	if u.Scheme != "https" || u.Host == "" {
		return nil, nil, errFaviconRejected
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "levelrail-favicon/1")
	resp, err := c.Do(req) //nolint:gosec // https only, host checked at dial time by the network policy
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("favicon: status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > limit {
		if !truncate {
			return nil, nil, errors.New("favicon: too large")
		}
		data = data[:limit]
	}
	return data, resp.Request.URL, nil
}

// iconLinks returns the hrefs of icon links in page order, bounded so a hostile page cannot cause many fetches.
func iconLinks(page []byte) []string {
	var out []string
	z := html.NewTokenizer(bytes.NewReader(page))
	for len(out) < faviconMaxCandidates {
		switch z.Next() {
		case html.ErrorToken:
			return out
		case html.StartTagToken, html.SelfClosingTagToken:
			tok := z.Token()
			if tok.Data != "link" {
				continue
			}
			var rel, href string
			for _, a := range tok.Attr {
				switch a.Key {
				case "rel":
					rel = strings.ToLower(a.Val)
				case "href":
					href = strings.TrimSpace(a.Val)
				}
			}
			if href == "" {
				continue
			}
			for _, w := range strings.Fields(rel) {
				if w == "icon" || w == "apple-touch-icon" {
					out = append(out, href)
					break
				}
			}
		}
	}
	return out
}

// sniffFavicon decides the type from the bytes, never from the server's header.
func sniffFavicon(data []byte) (string, bool) {
	if len(data) == 0 {
		return "", false
	}
	if bytes.HasPrefix(data, []byte{0, 0, 1, 0}) {
		return "image/x-icon", true
	}
	switch ct := http.DetectContentType(data); {
	case ct == "image/png", ct == "image/gif", ct == "image/jpeg", ct == "image/webp":
		return ct, true
	case ct == "image/x-icon", ct == "image/vnd.microsoft.icon":
		return "image/x-icon", true
	case strings.HasPrefix(ct, "text/xml"), strings.HasPrefix(ct, "text/plain"):
		if isSVG(data) {
			return "image/svg+xml", true
		}
	}
	return "", false
}

func isSVG(data []byte) bool {
	dec := xml.NewDecoder(bytes.NewReader(data))
	root := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return root
		}
		if err != nil {
			return false
		}
		if se, ok := tok.(xml.StartElement); ok && !root {
			if se.Name.Local != "svg" {
				return false
			}
			root = true
		}
	}
}
