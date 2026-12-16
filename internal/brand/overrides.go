package brand

import (
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
)

// Overrides is the operator-editable slice of a Brand. An empty field inherits the brand file.
type Overrides struct {
	Name             string `json:"name"`
	PrimaryColor     string `json:"primary_color"`
	PrimaryColorDark string `json:"primary_color_dark"`
	LogoSVG          string `json:"logo_svg"`
	SupportURL       string `json:"support_url"`
	SupportEmail     string `json:"support_email"`
	DocsURL          string `json:"docs_url"`
	DiscussionsURL   string `json:"discussions_url"`
}

// Fields projects the editable fields of b.
func (b *Brand) Fields() Overrides {
	if b == nil {
		return Overrides{}
	}
	return Overrides{
		Name: b.Name, PrimaryColor: b.PrimaryColor, PrimaryColorDark: b.PrimaryColorDark, LogoSVG: b.LogoSVG,
		SupportURL: b.SupportURL, SupportEmail: b.SupportEmail, DocsURL: b.DocsURL, DiscussionsURL: b.DiscussionsURL,
	}
}

// With returns a copy of b with every non-empty override applied.
func (b *Brand) With(o Overrides) *Brand {
	out := *b
	set := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	set(&out.Name, o.Name)
	set(&out.PrimaryColor, o.PrimaryColor)
	set(&out.PrimaryColorDark, o.PrimaryColorDark)
	set(&out.LogoSVG, o.LogoSVG)
	set(&out.SupportURL, o.SupportURL)
	set(&out.SupportEmail, o.SupportEmail)
	set(&out.DocsURL, o.DocsURL)
	set(&out.DiscussionsURL, o.DiscussionsURL)
	return &out
}

var (
	hexColor  = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	svgUnsafe = regexp.MustCompile(`(?i)<script|<foreignobject|javascript:|\son[a-z]+\s*=`)
)

// Normalize trims every field and checks it, so a stored override is always safe to render.
// The logo is data rendered inline by the dashboard, so scriptable markup is refused here too.
func (o Overrides) Normalize() (Overrides, error) {
	o.Name = strings.TrimSpace(o.Name)
	o.PrimaryColor = strings.TrimSpace(o.PrimaryColor)
	o.PrimaryColorDark = strings.TrimSpace(o.PrimaryColorDark)
	o.LogoSVG = strings.TrimSpace(o.LogoSVG)
	o.SupportURL = strings.TrimSpace(o.SupportURL)
	o.SupportEmail = strings.TrimSpace(o.SupportEmail)
	o.DocsURL = strings.TrimSpace(o.DocsURL)
	o.DiscussionsURL = strings.TrimSpace(o.DiscussionsURL)

	if strings.ContainsAny(o.Name, "\r\n\t") {
		return o, fmt.Errorf("name must be a single line")
	}
	for field, v := range map[string]string{"primary_color": o.PrimaryColor, "primary_color_dark": o.PrimaryColorDark} {
		if v != "" && !hexColor.MatchString(v) {
			return o, fmt.Errorf("%s must be a six digit hex value such as #107292", field)
		}
	}
	for field, v := range map[string]string{"support_url": o.SupportURL, "docs_url": o.DocsURL, "discussions_url": o.DiscussionsURL} {
		if v == "" {
			continue
		}
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return o, fmt.Errorf("%s must be a full http or https URL", field)
		}
	}
	if o.SupportEmail != "" {
		if a, err := mail.ParseAddress(o.SupportEmail); err != nil || a.Address != o.SupportEmail {
			return o, fmt.Errorf("support_email must be a plain email address")
		}
	}
	if o.LogoSVG != "" {
		if !strings.HasPrefix(strings.ToLower(o.LogoSVG), "<svg") || svgUnsafe.MatchString(o.LogoSVG) {
			return o, fmt.Errorf("logo_svg must be a plain <svg> element without scripts")
		}
	}
	return o, nil
}
