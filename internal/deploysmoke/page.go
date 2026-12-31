package deploysmoke

import (
	"context"
	"html"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/accesslog"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/telemetry"
)

// States of a start page check.
const (
	PageChecked     = "checked"
	PageNotHTML     = "not_html"
	PageUnreachable = "unreachable"
)

// PageLimits bound one start page check.
type PageLimits struct {
	MaxAssets     int
	MaxPageBytes  int64
	MaxAssetBytes int64
	MaxRefs       int
}

// InsecureRef is an http address named by an https page. URL has no query.
type InsecureRef struct {
	// Kind is link, script, stylesheet, image, frame, media, form or resource.
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

// PageAsset is one of the app's own files the start page loads.
type PageAsset struct {
	Kind      string `json:"kind"`
	Path      string `json:"path"`
	Bytes     int64  `json:"bytes"`
	Measured  bool   `json:"measured"`
	Truncated bool   `json:"truncated,omitempty"`
}

// PageReport is what the start page check found. Sizes are uncompressed.
type PageReport struct {
	State         string        `json:"state"`
	Message       string        `json:"message,omitempty"`
	Status        int           `json:"status"`
	HTTPSPage     bool          `json:"https_page"`
	Insecure      []InsecureRef `json:"insecure"`
	InsecureCount int           `json:"insecure_count"`
	HTMLBytes     int64         `json:"html_bytes"`
	TotalBytes    int64         `json:"total_bytes"`
	Assets        []PageAsset   `json:"assets"`
	// External files are on other hosts and are not requested.
	External int `json:"external_not_measured"`
	// Skipped files were past the asset limit.
	Skipped   int  `json:"skipped"`
	Truncated bool `json:"truncated"`
}

var (
	commentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
	inlineRe  = regexp.MustCompile(`(?is)(<(?:script|style)\b[^>]*>).*?(</(?:script|style)\s*>)`)
	tagRe     = regexp.MustCompile(`(?is)<(a|area|img|script|link|iframe|frame|source|video|audio|embed|form)\b((?:[^>"']|"[^"]*"|'[^']*')*)>`)
	attrRe    = regexp.MustCompile(`(?is)([a-z][a-z0-9_:-]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
)

type pageRef struct {
	kind, url string
	loads     bool
}

func pageRefs(body string) []pageRef {
	// ref: 2387c69e3378
	body = inlineRe.ReplaceAllString(commentRe.ReplaceAllString(body, ""), "$1$2")
	var out []pageRef
	for _, m := range tagRe.FindAllStringSubmatch(body, -1) {
		tag := strings.ToLower(m[1])
		attrs := map[string]string{}
		for _, a := range attrRe.FindAllStringSubmatch(m[2], -1) {
			attrs[strings.ToLower(a[1])] = strings.TrimSpace(html.UnescapeString(a[2] + a[3] + a[4]))
		}
		add := func(kind, v string, loads bool) {
			if v != "" {
				out = append(out, pageRef{kind: kind, url: v, loads: loads})
			}
		}
		switch tag {
		case "a", "area":
			add("link", attrs["href"], false)
		case "form":
			add("form", attrs["action"], false)
		case "img":
			add("image", attrs["src"], true)
		case "script":
			add("script", attrs["src"], true)
		case "iframe", "frame":
			add("frame", attrs["src"], false)
		case "source", "video", "audio", "embed":
			add("media", attrs["src"], false)
		case "link":
			rel := strings.Fields(strings.ToLower(attrs["rel"]))
			switch {
			case slices.Contains(rel, "stylesheet"):
				add("stylesheet", attrs["href"], true)
			case slices.Contains(rel, "preload"), slices.Contains(rel, "modulepreload"), slices.Contains(rel, "icon"), slices.Contains(rel, "manifest"):
				add("resource", attrs["href"], false)
			}
		}
	}
	return out
}

const maxShown = 500

// shownPath is a path fit to store: no known secret, no token-like segment.
func shownPath(p string) string {
	return telemetry.MaskPathIDs(secretmask.Mask(accesslog.RedactSecretPath(p)))
}

func shownURL(u *url.URL) string {
	origin := u.Scheme + "://" + u.Host
	s := secretmask.Mask(origin + accesslog.RedactSecretPath(u.EscapedPath()))
	if p, ok := strings.CutPrefix(s, origin); ok {
		s = origin + telemetry.MaskPathIDs(p)
	}
	return s[:min(len(s), maxShown)]
}

// startPage follows at most two redirects that stay inside the app.
func startPage(ctx context.Context, fetch FetchFunc, domains []string, limit int64) (Fetched, *url.URL, string) {
	at := &url.URL{Scheme: "http", Path: "/"}
	if len(domains) > 0 {
		at.Scheme, at.Host = "https", domains[0]
	}
	for range 3 {
		res, err := fetch(ctx, at.Path, at.RawQuery, limit)
		if err != nil {
			return Fetched{}, at, err.Error()
		}
		if res.Status < 300 || res.Status >= 400 {
			return res, at, ""
		}
		next, err := at.Parse(res.Location)
		if err != nil || !ownHost(next, domains) {
			return res, at, ""
		}
		at = next
		if at.Path == "" {
			at.Path = "/"
		}
	}
	return Fetched{}, at, "the start page redirects too often"
}

func ownHost(u *url.URL, domains []string) bool {
	return u.Host == "" || slices.ContainsFunc(domains, func(d string) bool { return strings.EqualFold(d, u.Host) })
}

// CheckPage reads the start page and the app's own files it loads. Only the
// app's container is asked; files on other hosts are counted, not fetched.
func CheckPage(ctx context.Context, fetch FetchFunc, domains []string, lim PageLimits) PageReport {
	out := PageReport{State: PageChecked, HTTPSPage: len(domains) > 0, Insecure: []InsecureRef{}, Assets: []PageAsset{}}
	res, base, failure := startPage(ctx, fetch, domains, lim.MaxPageBytes)
	if failure != "" {
		out.State, out.Message = PageUnreachable, secretmask.Mask(failure)
		return out
	}
	out.Status, out.Truncated = res.Status, res.Truncated
	if res.Status < 200 || res.Status >= 300 || !strings.Contains(strings.ToLower(res.Type), "html") {
		out.State, out.Message = PageNotHTML, "the start page did not answer with an HTML page"
		return out
	}
	out.HTMLBytes = int64(len(res.Body))
	out.TotalBytes = out.HTMLBytes
	seenInsecure, seenAsset := map[string]bool{}, map[string]bool{}
	for _, ref := range pageRefs(string(res.Body)) {
		u, err := url.Parse(ref.url)
		if err != nil || (u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		if out.HTTPSPage && u.Scheme == "http" && u.Host != "" {
			shown := shownURL(u)
			if !seenInsecure[ref.kind+shown] {
				seenInsecure[ref.kind+shown] = true
				out.InsecureCount++
				if len(out.Insecure) < lim.MaxRefs {
					out.Insecure = append(out.Insecure, InsecureRef{Kind: ref.kind, URL: shown})
				}
			}
		}
		if !ref.loads {
			continue
		}
		abs := base.ResolveReference(u)
		id := abs.Host + abs.Path + "?" + abs.RawQuery
		if abs.Path == "" || seenAsset[id] {
			continue
		}
		seenAsset[id] = true
		if (u.Host != "" || u.Scheme != "") && (u.Host == "" || !ownHost(u, domains)) {
			out.External++
			continue
		}
		if len(out.Assets) >= lim.MaxAssets {
			out.Skipped++
			continue
		}
		shown := shownPath(path.Clean("/" + abs.Path))
		asset := PageAsset{Kind: ref.kind, Path: shown[:min(len(shown), maxShown)]}
		if got, err := fetch(ctx, abs.Path, abs.RawQuery, lim.MaxAssetBytes); err == nil && got.Status >= 200 && got.Status < 300 {
			asset.Bytes, asset.Measured, asset.Truncated = int64(len(got.Body)), true, got.Truncated
			out.TotalBytes += asset.Bytes
		}
		out.Assets = append(out.Assets, asset)
	}
	return out
}
