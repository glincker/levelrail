package web

import (
	"encoding/json"
	"html"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/brand"
)

const (
	manifestPath       = "/manifest.webmanifest"
	neutralTitle       = "Dashboard"
	neutralDescription = "Self-hosted deployment platform"
	iconPath           = "/apple-touch-icon.png"
	previewPath        = "/og-preview.jpg"
	invitePath         = "/accept-invite"
	inviteDescription  = "Accept your invitation to this self-hosted deployment dashboard."
)

var (
	titleTag = regexp.MustCompile(`(?is)<title>.*?</title>`)
	hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9.])?$`)
	metaTags = regexp.MustCompile(`(?i)[ \t]*<meta\s+(?:name="(?:description|theme-color|twitter:[^"]*)"|property="og:[^"]*")[^>]*>\n?`)
)

type manifestIcon struct {
	Src   string `json:"src"`
	Sizes string `json:"sizes"`
	Type  string `json:"type"`
}

type manifestShortcut struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type webManifest struct {
	Name            string             `json:"name"`
	ShortName       string             `json:"short_name"`
	Description     string             `json:"description"`
	StartURL        string             `json:"start_url"`
	Display         string             `json:"display"`
	ThemeColor      string             `json:"theme_color,omitempty"`
	BackgroundColor string             `json:"background_color"`
	Icons           []manifestIcon     `json:"icons"`
	Shortcuts       []manifestShortcut `json:"shortcuts"`
}

func brandName(b *brand.Brand) string {
	if b == nil || b.Name == "" {
		return neutralTitle
	}
	return b.Name
}

func serveManifest(w http.ResponseWriter, b *brand.Brand) {
	m := webManifest{
		Name:            brandName(b),
		ShortName:       brandName(b),
		Description:     neutralDescription,
		StartURL:        "/",
		Display:         "standalone",
		BackgroundColor: "#ffffff",
		Icons: []manifestIcon{
			{Src: "/favicon.svg", Sizes: "any", Type: "image/svg+xml"},
			{Src: iconPath, Sizes: "180x180", Type: "image/png"},
		},
		Shortcuts: []manifestShortcut{
			{Name: "Apps", URL: "/apps"},
			{Name: "Deployments", URL: "/deployments"},
			{Name: "Inbox", URL: "/inbox"},
		},
	}
	if b != nil {
		if b.ShortName != "" {
			m.ShortName = b.ShortName
		}
		m.ThemeColor = b.PrimaryColor
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	_ = json.NewEncoder(w).Encode(m)
}

// injectBrandHead rewrites the static shell's title and appends brand meta
// tags so crawlers and link previews, which never run the SPA, see them.
func injectBrandHead(page []byte, b *brand.Brand, r *http.Request, opts HeadOptions, publicURL ...PublicURLFunc) []byte {
	if b == nil || b.Name == "" {
		return page
	}
	if !opts.isZero() {
		return injectShareHead(page, b, opts, !optedOutOfTracking(r))
	}
	title, description := b.Name, neutralDescription
	if strings.TrimSuffix(r.URL.Path, "/") == invitePath {
		title, description = "You're invited to "+b.Name, inviteDescription
	}
	name, desc := html.EscapeString(title), html.EscapeString(description)
	tags := []string{
		`<meta name="description" content="` + desc + `" />`,
		`<meta name="theme-color" content="` + html.EscapeString(b.PrimaryColor) + `" />`,
		`<meta property="og:type" content="website" />`,
		`<meta property="og:site_name" content="` + html.EscapeString(b.Name) + `" />`,
		`<meta property="og:title" content="` + name + `" />`,
		`<meta property="og:description" content="` + desc + `" />`,
		`<meta name="twitter:card" content="summary_large_image" />`,
		`<meta name="twitter:title" content="` + name + `" />`,
		`<meta name="twitter:description" content="` + desc + `" />`,
	}
	if base := previewBase(r, publicURL...); base != "" {
		img := html.EscapeString(base + previewPath)
		tags = append(tags,
			`<meta property="og:image" content="`+img+`" />`,
			`<meta property="og:image:width" content="1200" />`,
			`<meta property="og:image:height" content="630" />`,
			`<meta name="twitter:image" content="`+img+`" />`)
	}
	out := titleTag.ReplaceAllLiteral(page, []byte("<title>"+name+"</title>"))
	out = metaTags.ReplaceAll(out, nil)
	meta := strings.Join(tags, "\n    ")
	return []byte(strings.Replace(string(out), "</head>", "    "+meta+"\n  </head>", 1))
}

// previewBase is the absolute base of the preview image: the configured
// dashboard URL, else the request host if it is a plain host[:port].
func previewBase(r *http.Request, publicURL ...PublicURLFunc) string {
	if len(publicURL) > 0 && publicURL[0] != nil {
		base := strings.TrimRight(strings.TrimSpace(publicURL[0](r.Context())), "/")
		if u, err := url.Parse(base); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil {
			return base
		}
	}
	if !validHost(r.Host) {
		return ""
	}
	return requestOrigin(r)
}

func validHost(hostport string) bool {
	host := hostport
	if h, port, err := net.SplitHostPort(hostport); err == nil {
		if n, perr := strconv.ParseUint(port, 10, 16); perr != nil || n == 0 {
			return false
		}
		host = h
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if strings.Contains(host, ":") {
		return net.ParseIP(host) != nil
	}
	return hostName.MatchString(host)
}

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
