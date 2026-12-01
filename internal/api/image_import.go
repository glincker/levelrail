package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/kit/netguard"
)

const (
	imageImportTimeout   = 5 * time.Second
	imageImportRedirects = 3
	imageURLMaxLen       = 2048
)

// imageImporter owns the SSRF-guarded client used to download profile images; the zero value is ready.
type imageImporter struct {
	mu     sync.Mutex
	client *http.Client
}

func (g *imageImporter) httpClient() *http.Client {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.client == nil {
		c := netguard.NewClient()
		c.Timeout = imageImportTimeout
		c.Jar = nil
		c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) > imageImportRedirects {
				return errors.New("too many redirects")
			}
			return checkImageURL(req.URL)
		}
		g.client = c
	}
	return g.client
}

type imageURLRequest struct {
	URL string `json:"url"`
}

// checkImageURL accepts only https on the default port with no credentials.
func checkImageURL(u *url.URL) error {
	if u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return errors.New("the address must be a plain https URL on the default port without credentials")
	}
	return nil
}

// importImage downloads the image named in the JSON body and runs it through the same checks as an upload.
// host is set to the URL host (never the path or query) for audit rows. On failure it has written the response.
func (rt *Router) importImage(w http.ResponseWriter, r *http.Request, bytesKey, dimKey string, host *string) (encoded []byte, sha string, ok bool) {
	if !rt.runtimeSettings.Bool(r.Context(), runtimesettings.KeyProfileImageURLImport) {
		writeCodedError(w, http.StatusForbidden, errCodeImageURLDisabled, "importing an image from a URL is turned off on this server")
		return nil, "", false
	}
	var req imageURLRequest
	if !decodeReqLimit(w, r, &req, 8<<10) {
		return nil, "", false
	}
	u, err := url.Parse(req.URL)
	if err != nil || len(req.URL) > imageURLMaxLen || checkImageURL(u) != nil {
		writeCodedError(w, http.StatusBadRequest, errCodeImageURLInvalid, "give a plain https URL on the default port without a user name or password")
		return nil, "", false
	}
	*host = u.Hostname()
	maxBytes := int64(rt.runtimeSettings.Int(r.Context(), bytesKey))
	maxDim := rt.runtimeSettings.Int(r.Context(), dimKey)
	raw, status, code, msg := rt.fetchImage(r.Context(), u, maxBytes)
	if status != 0 {
		writeCodedError(w, status, code, msg)
		return nil, "", false
	}
	// The declared content type is ignored: the bytes are sniffed.
	return finishImage(w, raw, "", maxBytes, maxDim)
}

func (rt *Router) fetchImage(ctx context.Context, u *url.URL, maxBytes int64) (raw []byte, status int, code, msg string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), imageImportTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, http.StatusBadRequest, errCodeImageURLInvalid, "the URL could not be used"
	}
	req.Header.Set("User-Agent", "levelrail")
	req.Header.Set("Accept", "image/png, image/jpeg")
	resp, err := rt.imageImport.httpClient().Do(req) //nolint:gosec // https only, SSRF-guarded client
	if err != nil {
		if errors.Is(err, netguard.ErrBlockedAddress) {
			return nil, http.StatusBadRequest, errCodeImageURLBlocked, "that address points at an internal network, which the server will not contact"
		}
		var uerr *url.Error
		if errors.As(err, &uerr) && uerr.Timeout() {
			return nil, http.StatusBadGateway, errCodeImageURLFetchFailed, "the download timed out"
		}
		return nil, http.StatusBadGateway, errCodeImageURLFetchFailed, "the image could not be downloaded"
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, http.StatusBadGateway, errCodeImageURLFetchFailed, fmt.Sprintf("the host answered %d", resp.StatusCode)
	}
	raw, err = io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, http.StatusBadGateway, errCodeImageURLFetchFailed, "the download was interrupted"
	}
	if int64(len(raw)) > maxBytes {
		return nil, http.StatusRequestEntityTooLarge, errCodeImageTooLarge, fmt.Sprintf("the image is larger than %d bytes", maxBytes)
	}
	return raw, 0, "", ""
}

// handleImportOrganizationBannerImage handles POST /api/v1/organizations/{id}/banner-image/import.
func (rt *Router) handleImportOrganizationBannerImage(w http.ResponseWriter, r *http.Request) {
	var host string
	rt.putOrganizationBannerImage(w, r, func(string) ([]byte, string, bool) {
		return rt.importImage(w, r, runtimesettings.KeyOrgsBannerMaxBytes, runtimesettings.KeyOrgsBannerMaxDimension, &host)
	}, &host)
}

// handleImportMyAvatar handles POST /api/v1/account/avatar/import.
func (rt *Router) handleImportMyAvatar(w http.ResponseWriter, r *http.Request) {
	rt.putMyAvatar(w, r, func() ([]byte, string, bool) {
		var host string
		return rt.importImage(w, r, runtimesettings.KeyAccountAvatarMaxBytes, runtimesettings.KeyAccountAvatarMaxDim, &host)
	})
}
