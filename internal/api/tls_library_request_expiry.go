package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// The lifetime is counted in days, so the sweep needs no setting of its own.
const tlsRequestSweepEvery = time.Hour

// sweepTLSLibraryRequests expires old pending requests and erases each key once.
// A bad row is reported and skipped; a failed erase keeps the reference for the next pass.
func (rt *Router) sweepTLSLibraryRequests(ctx context.Context, now time.Time) error {
	// ref: e5b8781c0f44
	s, ok := rt.domainTLSCert.(tlsLibraryRequestStore)
	if !ok || rt.domainTLSCertSecrets == nil {
		return nil
	}
	ttl := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSLibraryRequestTTLDays)) * 24 * time.Hour
	tlsLibraryMu.Lock()
	defer tlsLibraryMu.Unlock()
	reqs, err := s.ListTLSLibraryRequestsToExpire(ctx)
	errs := []error{err}
	for _, req := range reqs {
		if req.Status == store.TLSLibraryRequestPending {
			if ttl <= 0 || now.Sub(req.CreatedAt) <= ttl {
				continue
			}
			// The row changes first, so only a request that is no longer pending loses its key.
			if err := s.ExpireTLSLibraryRequest(ctx, req.ID); err != nil {
				errs = append(errs, err)
				continue
			}
			rt.logger.Info("api: certificate request expired", slog.String("request_id", req.ID))
		}
		if rt.eraseTLSLibrarySecrets(ctx, req.ID, req.SecretRef) {
			errs = append(errs, s.ClearTLSLibraryRequestSecretRef(ctx, req.ID))
		}
	}
	return errors.Join(errs...)
}

// StartTLSLibraryRequestExpiry sweeps old certificate requests at start and then hourly.
func (rt *Router) StartTLSLibraryRequestExpiry(ctx context.Context) {
	go func() {
		t := time.NewTicker(tlsRequestSweepEvery)
		defer t.Stop()
		for {
			if err := rt.sweepTLSLibraryRequests(ctx, time.Now()); err != nil {
				rt.logger.Warn("api: certificate request expiry failed", slog.String("error", err.Error()))
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// handleDeleteTLSLibraryRequest removes a cancelled or expired request from the list.
func (rt *Router) handleDeleteTLSLibraryRequest(w http.ResponseWriter, r *http.Request) {
	rt.auditedTLSRequest(auditActionTLSRequestDelete, rt.deleteTLSLibraryRequest)(w, r)
}

func (rt *Router) deleteTLSLibraryRequest(w http.ResponseWriter, r *http.Request, info *store.TLSLibraryRequest) {
	s, ok := rt.tlsLibraryRequests(w)
	if !ok {
		return
	}
	if rt.domainTLSCertSecrets == nil {
		writeCodedError(w, http.StatusNotImplemented, errCodeTLSCertNoMasterKey, msgTLSCertNoMasterKey)
		return
	}
	ctx := r.Context()
	tlsLibraryMu.Lock()
	defer tlsLibraryMu.Unlock()
	req, ok := rt.loadTLSLibraryRequest(w, r, s)
	if !ok {
		return
	}
	*info = req
	if req.Status != store.TLSLibraryRequestCancelled && req.Status != store.TLSLibraryRequestExpired {
		writeCodedError(w, http.StatusConflict, errCodeTLSRequestClosed, "only a cancelled or expired request can be deleted, this one is "+req.Status)
		return
	}
	// The key is erased before the row goes, so a failure leaves something to retry.
	if req.SecretRef != "" && !rt.eraseTLSLibrarySecrets(ctx, req.ID, req.SecretRef) {
		writeCodedError(w, http.StatusInternalServerError, errCodeTLSCertDeleteStoredKey, "the stored key could not be erased: send the delete again")
		return
	}
	if err := s.DeleteTLSLibraryRequest(ctx, req.ID); err != nil && !errors.Is(err, store.ErrTLSLibraryRequestNotPending) {
		rt.internalError(w, "api: delete tls request failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
