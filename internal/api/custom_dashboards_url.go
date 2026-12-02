package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/glincker/levelrail/kit/netguard"
)

const dashboardURLFetchTimeout = 15 * time.Second

// handleImportDashboardURL fetches a board file over https with the same SSRF-guarded client as image import,
// then follows the paste path: preview with ?preview=1, otherwise save.
func (rt *Router) handleImportDashboardURL(w http.ResponseWriter, r *http.Request) {
	owner, ok := rt.dashboardsReady(w, r)
	if !ok {
		return
	}
	var req imageURLRequest
	if !decodeReqLimit(w, r, &req, 8<<10) {
		return
	}
	u, err := url.Parse(req.URL)
	if err != nil || len(req.URL) > imageURLMaxLen || checkImageURL(u) != nil {
		writeError(w, http.StatusBadRequest, "give a plain https address without a user name or password")
		return
	}
	slot := rt.accessActor(r).id
	if !rt.imageImport.acquire(slot) {
		writeError(w, http.StatusTooManyRequests, "two imports are already running for you; wait for one to finish")
		return
	}
	defer rt.imageImport.release(slot)
	limit := rt.dashboardImportLimit(r.Context())
	raw, status, msg := rt.fetchDashboardFile(r.Context(), u, limit)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	rt.finishDashboardImport(w, r, owner, raw, limit)
}

func (rt *Router) fetchDashboardFile(ctx context.Context, u *url.URL, limit int) (raw []byte, status int, msg string) {
	ctx, cancel := context.WithTimeout(ctx, dashboardURLFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, http.StatusBadRequest, "the address could not be used"
	}
	req.Header.Set("User-Agent", "levelrail")
	req.Header.Set("Accept", "application/yaml, application/json, text/plain")
	resp, err := rt.imageImport.httpClient().Do(req) //nolint:gosec // https only, SSRF-guarded client
	if err != nil {
		if errors.Is(err, netguard.ErrBlockedAddress) {
			return nil, http.StatusBadRequest, "that address points at an internal network, which the server will not contact"
		}
		var uerr *url.Error
		if errors.As(err, &uerr) && uerr.Timeout() {
			return nil, http.StatusBadGateway, "the download timed out"
		}
		return nil, http.StatusBadGateway, "the file could not be downloaded"
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, http.StatusBadGateway, fmt.Sprintf("the host answered %d", resp.StatusCode)
	}
	raw, err = io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return nil, http.StatusBadGateway, "the download was interrupted"
	}
	return raw, 0, ""
}
