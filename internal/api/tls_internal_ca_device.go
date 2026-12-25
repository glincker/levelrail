package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	internalCALinkPrefix     = "/api/v1/hooks/internal-ca/"
	internalCALinkKeyPurpose = "internal-ca-link-v1"
	internalCAProfileFile    = "levelrail-ca.mobileconfig"
	internalCACerFile        = "levelrail-ca.cer"
	// A link token is a unix time, a dot and 43 base64 characters; anything longer is junk.
	maxInternalCALinkLen = 80
)

// internalCALinkResponse holds paths a phone can open without signing in; they serve only the public certificate.
type internalCALinkResponse struct {
	ProfilePath     string    `json:"profile_path"`
	CertificatePath string    `json:"certificate_path"`
	DashboardURL    string    `json:"dashboard_url,omitempty"`
	ExpiresAt       time.Time `json:"expires_at"`
}

// internalCALinkLimiters holds each router's link limiter.
var internalCALinkLimiters sync.Map

func (rt *Router) internalCALinkLimiter() *apiRateLimiter {
	// ref: 70132a91a251
	if l, ok := internalCALinkLimiters.Load(rt); ok {
		return l.(*apiRateLimiter)
	}
	l := newAPIRateLimiter(1)
	l.source = func() int {
		return rt.runtimeSettings.Int(context.Background(), runtimesettings.KeyTLSInternalCALinkRatePerMin)
	}
	actual, _ := internalCALinkLimiters.LoadOrStore(rt, l)
	return actual.(*apiRateLimiter)
}

func (rt *Router) internalCALinkKey() []byte {
	d, ok := rt.secrets.(interface{ DeriveKey(string) []byte })
	if !ok {
		return nil
	}
	return d.DeriveKey(internalCALinkKeyPurpose)
}

// signInternalCALink binds the link to one root, so replacing the authority ends every open link.
func signInternalCALink(key []byte, fingerprint string, expires int64) string {
	exp := strconv.FormatInt(expires, 10)
	m := hmac.New(sha256.New, key)
	m.Write([]byte(exp + "|" + fingerprint))
	return exp + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func validInternalCALink(key []byte, fingerprint, token string, now time.Time) bool {
	if len(key) == 0 || len(token) > maxInternalCALinkLen {
		return false
	}
	exp, _, _ := strings.Cut(token, ".")
	expires, err := strconv.ParseInt(exp, 10, 64)
	if err != nil {
		return false
	}
	return hmac.Equal([]byte(token), []byte(signInternalCALink(key, fingerprint, expires))) && now.Unix() < expires
}

// handleInternalCALink returns short-lived links a phone opens to install the internal CA certificate.
func (rt *Router) handleInternalCALink(w http.ResponseWriter, r *http.Request) {
	ca, ok := rt.loadInternalCA(w, r)
	if !ok {
		return
	}
	key := rt.internalCALinkKey()
	if len(key) == 0 {
		writeError(w, http.StatusServiceUnavailable, "phone links need the server's master key: download the certificate and send it to the device instead")
		return
	}
	minutes := rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyTLSInternalCALinkMinutes)
	expires := time.Now().UTC().Add(time.Duration(minutes) * time.Minute).Truncate(time.Second)
	base := internalCALinkPrefix + signInternalCALink(key, ca.Fingerprint, expires.Unix()) + "/"
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, internalCALinkResponse{
		ProfilePath: base + internalCAProfileFile, CertificatePath: base + internalCACerFile,
		DashboardURL: strings.TrimRight(rt.dashboardURL(), "/"), ExpiresAt: expires,
	})
}

// handleInternalCALinkFile serves the public certificate to a device that cannot sign in. The signed,
// expiring token is the only credential, so every failure is the same 404.
func (rt *Router) handleInternalCALinkFile(w http.ResponseWriter, r *http.Request) {
	if ok, retry := rt.internalCALinkLimiter().allow(clientIP(r)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "too many requests")
		return
	}
	ca, err := rt.readInternalCA(r.Context())
	if err != nil && !errors.Is(err, errNoInternalCA) && !errors.Is(err, errNoCertStorage) {
		rt.internalError(w, "api: internal CA link: read failed", err)
		return
	}
	file := r.PathValue("file")
	if err != nil || (file != internalCAProfileFile && file != internalCACerFile) ||
		!validInternalCALink(rt.internalCALinkKey(), ca.Fingerprint, r.PathValue("token"), time.Now()) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	rt.writeInternalCAFile(w, r, ca, file)
}

// handleInternalCAFile downloads the internal CA certificate as a .cer file or an Apple profile.
func (rt *Router) handleInternalCAFile(w http.ResponseWriter, r *http.Request) {
	var file string
	switch r.URL.Query().Get("format") {
	case "cer":
		file = internalCACerFile
	case "mobileconfig":
		file = internalCAProfileFile
	default:
		writeError(w, http.StatusBadRequest, "format must be cer or mobileconfig")
		return
	}
	ca, ok := rt.loadInternalCA(w, r)
	if !ok {
		return
	}
	rt.writeInternalCAFile(w, r, ca, file)
}

func (rt *Router) writeInternalCAFile(w http.ResponseWriter, r *http.Request, ca internalCAResponse, file string) {
	block, _ := pem.Decode([]byte(ca.PEM))
	if block == nil {
		rt.internalError(w, "api: decode internal CA failed", errors.New("no certificate block"))
		return
	}
	body, contentType := block.Bytes, "application/x-x509-ca-cert"
	if file == internalCAProfileFile {
		profile, err := renderInternalCAProfile(rt.effectiveBrand(r.Context()).Name, ca, block.Bytes)
		if err != nil {
			rt.internalError(w, "api: render internal CA profile failed", err)
			return
		}
		body, contentType = profile, "application/x-apple-aspen-config"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", file))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}

var internalCAProfileTemplate = template.Must(template.New("profile").Funcs(template.FuncMap{
	"x": func(s string) (string, error) {
		var b bytes.Buffer
		err := xml.EscapeText(&b, []byte(s))
		return b.String(), err
	},
}).Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>PayloadContent</key>
	<array>
		<dict>
			<key>PayloadCertificateFileName</key>
			<string>{{x .File}}</string>
			<key>PayloadContent</key>
			<data>{{.Data}}</data>
			<key>PayloadDescription</key>
			<string>{{x .Description}}</string>
			<key>PayloadDisplayName</key>
			<string>{{x .Name}}</string>
			<key>PayloadIdentifier</key>
			<string>{{.ID}}.root</string>
			<key>PayloadType</key>
			<string>com.apple.security.root</string>
			<key>PayloadUUID</key>
			<string>{{.CertUUID}}</string>
			<key>PayloadVersion</key>
			<integer>1</integer>
		</dict>
	</array>
	<key>PayloadDescription</key>
	<string>{{x .Description}}</string>
	<key>PayloadDisplayName</key>
	<string>{{x .Name}}</string>
	<key>PayloadIdentifier</key>
	<string>{{.ID}}</string>
	<key>PayloadRemovalDisallowed</key>
	<false/>
	<key>PayloadType</key>
	<string>Configuration</string>
	<key>PayloadUUID</key>
	<string>{{.UUID}}</string>
	<key>PayloadVersion</key>
	<integer>1</integer>
</dict>
</plist>
`))

// renderInternalCAProfile builds an Apple profile holding only the root. Its ids come from the
// fingerprint, so installing it again replaces the profile instead of adding a second one. The text never
// shows the fingerprint: a swapped profile could print the expected one, only the device's own reading counts.
func renderInternalCAProfile(brandName string, ca internalCAResponse, der []byte) ([]byte, error) {
	var b bytes.Buffer
	err := internalCAProfileTemplate.Execute(&b, map[string]string{
		"File": internalCACerFile, "Data": base64.StdEncoding.EncodeToString(der),
		"Name":        brandName + " internal CA",
		"Description": "Trusts HTTPS for names served by this server.",
		"ID":          "levelrail.internal-ca." + strings.ToLower(strings.ReplaceAll(ca.Fingerprint, ":", ""))[:16],
		"UUID":        profileUUID("profile", ca.Fingerprint), "CertUUID": profileUUID("root", ca.Fingerprint),
	})
	return b.Bytes(), err
}

func profileUUID(purpose, fingerprint string) string {
	sum := sha256.Sum256([]byte(purpose + "|" + fingerprint))
	sum[6] = sum[6]&0x0f | 0x80 // version 8, a custom hash
	sum[8] = sum[8]&0x3f | 0x80
	return strings.ToUpper(fmt.Sprintf("%x-%x-%x-%x-%x", sum[:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16]))
}
