package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/awshub"
	"github.com/glincker/levelrail/internal/hubs"
)

const (
	awsHubID       = "aws"
	awsCacheKind   = "aws_inventory"
	awsPageDefault = 50
	awsPageCeiling = 500
)

// AWSHubService is what the AWS hub routes need; the hub is read-only.
type AWSHubService interface {
	Status(ctx context.Context) (awshub.Status, error)
	ConnectWith(ctx context.Context, in awshub.Input, allowNarrower bool) (awshub.Status, error)
	Recheck(ctx context.Context) (awshub.Status, error)
	Disconnect(ctx context.Context) error
	Inventory(ctx context.Context, kind string) ([]awshub.Item, error)
}

type awsConnectRequest struct {
	awshub.Input
	AllowNarrower bool `json:"allow_narrower"`
}

type awsInventoryPage struct {
	Kind   string        `json:"kind"`
	Items  []awshub.Item `json:"items"`
	Total  int           `json:"total"`
	Limit  int           `json:"limit"`
	Offset int           `json:"offset"`
}

func (rt *Router) awsHubOr501(w http.ResponseWriter) (AWSHubService, bool) {
	// ref: b465413dfed9
	if rt.awsHub == nil {
		writeError(w, http.StatusNotImplemented, "aws is not configured on this control plane (no master key set)")
		return nil, false
	}
	return rt.awsHub, true
}

func (rt *Router) awsHubError(w http.ResponseWriter, msg string, err error) {
	switch {
	case errors.Is(err, hubs.ErrRestoreFailed):
		rt.logger.Error(msg, slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, hubs.ErrRestoreFailed.Error())
	case errors.Is(err, hubs.ErrTokenNarrower):
		writeTokenNarrower(w, err)
	case errors.Is(err, awshub.ErrBadInput), errors.Is(err, awshub.ErrInvalidCredentials):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, awshub.ErrNotConnected):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, awshub.ErrForbidden):
		writeError(w, http.StatusBadGateway, "the stored aws credential cannot read this, check its permissions")
	case errors.Is(err, awshub.ErrUnreachable):
		writeError(w, http.StatusBadGateway, "aws could not be reached, try again later")
	default:
		rt.internalError(w, msg, err)
	}
}

func (rt *Router) handleGetAWSHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.awsHubOr501(w)
	if !ok {
		return
	}
	st, err := hub.Status(r.Context())
	if err != nil {
		rt.awsHubError(w, "api: get aws hub", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handlePutAWSHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.awsHubOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[awsConnectRequest](w, r, 1<<14)
	if !ok {
		return
	}
	st, err := hub.ConnectWith(r.Context(), req.Input, req.AllowNarrower)
	// A rotation that stored the credential is audited even when the reply below is an error.
	if st.Rotated {
		rt.auditHubRotate(r, awsHubID, req.AllowNarrower, err)
	}
	if err != nil {
		rt.awsHubError(w, "api: connect aws hub", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handleRecheckAWSHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.awsHubOr501(w)
	if !ok {
		return
	}
	st, err := hub.Recheck(r.Context())
	if err != nil {
		rt.awsHubError(w, "api: recheck aws hub", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handleDeleteAWSHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.awsHubOr501(w)
	if !ok {
		return
	}
	if err := hub.Disconnect(r.Context()); err != nil {
		rt.internalError(w, "api: disconnect aws hub", err)
		return
	}
	st, err := hub.Status(r.Context())
	if err != nil {
		rt.internalError(w, "api: disconnect aws hub: status", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// handleAWSInventory pages one kind of the cached account inventory; an empty page is [] not null.
func (rt *Router) handleAWSInventory(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.awsHubOr501(w)
	if !ok {
		return
	}
	q := r.URL.Query()
	kind := q.Get("kind")
	if !awshub.ValidKind(kind) {
		writeError(w, http.StatusBadRequest, "kind must be one of instances, security_groups, vpcs, hosted_zones")
		return
	}
	ceiling := rt.listMaxLimit(r.Context(), awsPageCeiling)
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > ceiling {
		limit = min(awsPageDefault, ceiling)
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	offset = max(offset, 0)
	items, err := hub.Inventory(r.Context(), kind)
	if err != nil {
		rt.awsHubError(w, "api: aws inventory", err)
		return
	}
	page := awsInventoryPage{Kind: kind, Items: []awshub.Item{}, Total: len(items), Limit: limit, Offset: offset}
	if offset < len(items) {
		page.Items = items[offset:min(offset+limit, len(items))]
	}
	writeJSON(w, http.StatusOK, page)
}

func (rt *Router) awsTTL(context.Context, string) time.Duration {
	return time.Duration(awshub.CacheTTLSecs()) * time.Second
}

// awsHubSource reads the router field at call time, so a service wired after startup is seen.
type awsHubSource struct{ rt *Router }

func (awsHubSource) ID() string { return awsHubID }

func (awsHubSource) InventoryKinds() []string { return awshub.Kinds() }

// Sync stays unsupported: the hub reads live on request and keeps no store.
func (awsHubSource) Sync(context.Context) error { return hubs.ErrUnsupported }

// Drift is 0 until the hub has a desired state to compare against.
func (awsHubSource) Drift(context.Context) (int, error) { return 0, nil }

// Status reads the stored check only and never calls AWS.
func (s awsHubSource) Status(ctx context.Context, full bool) hubStatus {
	out := hubStatus{ID: awsHubID, Status: hubStatusDisconnected}
	if s.rt.awsHub == nil {
		return out
	}
	st, err := s.rt.awsHub.Status(ctx)
	if err != nil {
		out.Status = hubStatusDegraded
		out.Error = "stored connection could not be read"
		return out
	}
	if !st.Connected {
		return out
	}
	out.Connected, out.Status = true, hubStatusOK
	if full && !st.CheckedAt.IsZero() {
		t := st.CheckedAt.UTC()
		out.CheckedAt = &t
	}
	if st.Check != nil {
		if full {
			out.Features = st.Check.Readable
			out.Summary = st.Check.Counts
		}
		if !st.Check.Valid || st.Check.Status != awshub.StatusActive {
			out.Status = hubStatusDegraded
			out.Error = "credential check is " + awsCheckLabel(st.Check.Status)
		}
	}
	return out
}

func awsCheckLabel(status string) string {
	if status == awshub.StatusLimited {
		return status
	}
	return awshub.StatusInvalid
}
