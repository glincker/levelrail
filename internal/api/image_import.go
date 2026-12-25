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
	imageImportCeiling   = 30 * time.Second // the live setting is lower or equal
	imageImportRedirects = 3
	imageURLMaxLen       = 2048
	imageImportPerUser   = 2
)

// imageImporter owns the SSRF-guarded client used to download profile images; the zero value is ready.
type imageImporter struct {
	mu     sync.Mutex
	client *http.Client
	busy   map[string]int

	changes *apiRateLimiter
}

// avatarChanges is the hourly budget of photo uploads and imports per user; its size follows the live setting.
func (rt *Router) avatarChanges() *apiRateLimiter {
	limit := func() int {
		return rt.runtimeSettings.Int(context.Background(), runtimesettings.KeyAccountAvatarPerHour)
	}
	g := &rt.imageImport
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.changes == nil {
		g.changes = newWindowRateLimiter(limit(), time.Hour)
		g.changes.source = limit
	}
	return g.changes
}

// acquire takes one of the caller's import slots; false when imageImportPerUser are in flight.
func (g *imageImporter) acquire(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.busy == nil {
		g.busy = map[string]int{}
	}
	if g.busy[key] >= imageImportPerUser {
		return false
	}
	g.busy[key]++
	return true
}

func (g *imageImporter) release(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.busy[key] <= 1 {
		delete(g.busy, key)
		return
	}
	g.busy[key]--
}

func (g *imageImporter) httpClient() *http.Client {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.client == nil {
		// No opt-in env names: private ranges stay blocked even when an operator allows them for webhooks.
		c := netguard.NewClientAllowing()
		c.Timeout = imageImportCeiling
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

// importImage downloads an image and runs it through the same checks as an upload.
func (rt *Router) importImage(w http.ResponseWriter, r *http.Request, bytesKey, dimKey string, host *string) (encoded []byte, sha string, ok bool) {
	maxBytes := int64(rt.runtimeSettings.Int(r.Context(), bytesKey))
	raw, ok := rt.downloadImage(w, r, maxBytes, host)
	if !ok {
		return nil, "", false
	}
	// The declared content type is ignored: the bytes are sniffed.
	return finishImage(w, raw, "", maxBytes, rt.runtimeSettings.Int(r.Context(), dimKey))
}

// downloadImage fetches the image named in the JSON body, unchecked beyond its size.
// host is set to the URL host (never the path or query) for audit rows. On failure it has written the response.
func (rt *Router) downloadImage(w http.ResponseWriter, r *http.Request, maxBytes int64, host *string) ([]byte, bool) {
	if !rt.runtimeSettings.Bool(r.Context(), runtimesettings.KeyProfileImageURLImport) {
		writeCodedError(w, http.StatusForbidden, errCodeImageURLDisabled, "importing an image from a URL is turned off on this server")
		return nil, false
	}
	var req imageURLRequest
	if !decodeReqLimit(w, r, &req, 8<<10) {
		return nil, false
	}
	u, err := url.Parse(req.URL)
	if err != nil || len(req.URL) > imageURLMaxLen || checkImageURL(u) != nil {
		writeCodedError(w, http.StatusBadRequest, errCodeImageURLInvalid, "give a plain https URL on the default port without a user name or password")
		return nil, false
	}
	*host = u.Hostname()
	slot := rt.accessActor(r).id
	if !rt.imageImport.acquire(slot) {
		writeCodedError(w, http.StatusTooManyRequests, errCodeImageImportBusy, "two image imports are already running for you; wait for one to finish")
		return nil, false
	}
	defer rt.imageImport.release(slot)
	raw, status, code, msg := rt.fetchImage(r.Context(), u, maxBytes)
	if status != 0 {
		writeCodedError(w, status, code, msg)
		return nil, false
	}
	return raw, true
}

func (rt *Router) fetchImage(ctx context.Context, u *url.URL, maxBytes int64) (raw []byte, status int, code, msg string) {
	ctx, cancel := context.WithTimeout(ctx, rt.runtimeSettings.Duration(ctx, runtimesettings.KeyProfileImageTimeout))
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, http.StatusBadRequest, errCodeImageURLInvalid, "the URL could not be used"
	}
	req.Header.Set("User-Agent", "levelrail")
	req.Header.Set("Accept", "image/png, image/jpeg, image/gif;q=0.5")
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
	if resp.ContentLength > maxBytes {
		return nil, http.StatusRequestEntityTooLarge, errCodeImageTooLarge, fmt.Sprintf("the image is larger than %d bytes", maxBytes)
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
	var host string
	rt.putMyAvatar(w, r, runtimesettings.KeyAccountAvatarImportMaxDim, func() ([]byte, bool) {
		return rt.downloadImage(w, r, int64(rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyAccountAvatarImportMaxBytes)), &host)
	}, &host)
}
