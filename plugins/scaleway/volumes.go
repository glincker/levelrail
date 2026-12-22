package main

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	sbsVolume = "sbs_volume"
	// markPrefix tags a server's volumes before terminate, so a later destroy can still find them.
	markPrefix = "levelrail-delete-"
	// volumeAttempts bounds the wait for detach; the call deadline cuts it shorter.
	volumeAttempts = 12
	// reportMargin is kept back from the deadline so leftovers can still be reported.
	reportMargin = 2 * time.Second

	blockDenied  = "the API key needs BlockStorageFullAccess"
	attachedElse = "attached to another resource, left in place"
)

type blockVolume struct {
	ID         string   `json:"id"`
	ProjectID  string   `json:"project_id"`
	Status     string   `json:"status"`
	Tags       []string `json:"tags"`
	References []struct {
		ResourceID string `json:"product_resource_id"`
	} `json:"references"`
}

func (v blockVolume) usedElsewhere(serverID string) bool {
	for _, r := range v.References {
		if r.ResourceID != serverID {
			return true
		}
	}
	return false
}

func blockPath(zone, rest string) string { return "/block/v1/zones/" + zone + rest }

func blockFail(c creds, r reply) error {
	if r.code == http.StatusForbidden {
		return status.Error(codes.PermissionDenied, blockDenied)
	}
	return fail(c, r)
}

// getVolume returns nil when the volume is gone.
func (s *service) getVolume(ctx context.Context, c creds, zone, id string) (*blockVolume, error) {
	r, err := s.cl.call(ctx, c, "GET", blockPath(zone, "/volumes/"+id), nil, nil, true)
	if err != nil {
		return nil, err
	}
	if r.code == http.StatusNotFound {
		return nil, nil //nolint:nilnil // nil means the volume is gone
	}
	if !okCode(r.code) {
		return nil, blockFail(c, r)
	}
	var v blockVolume
	if err := decode(r, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *service) setTags(ctx context.Context, c creds, zone, id string, tags []string) error {
	r, err := s.cl.call(ctx, c, "PATCH", blockPath(zone, "/volumes/"+id), nil, map[string][]string{"tags": tags}, false)
	if err != nil {
		return err
	}
	if !okCode(r.code) {
		return blockFail(c, r)
	}
	return nil
}

// markVolumes records the server's own block volumes. It must run before terminate detaches them.
func (s *service) markVolumes(ctx context.Context, c creds, zone string, srv *srvJSON) (own, shared []string, err error) {
	mark := markPrefix + srv.ID
	for _, a := range srv.Volumes {
		if a.Type != sbsVolume || !uuidPattern.MatchString(a.ID) {
			continue
		}
		v, err := s.getVolume(ctx, c, zone, a.ID)
		if err != nil {
			return nil, nil, err
		}
		if v == nil {
			continue
		}
		if v.ProjectID != c.ProjectID || v.usedElsewhere(srv.ID) {
			shared = append(shared, a.ID)
			continue
		}
		if !slices.Contains(v.Tags, mark) {
			if err := s.setTags(ctx, c, zone, a.ID, append(v.Tags, mark)); err != nil {
				return nil, nil, err
			}
		}
		own = append(own, a.ID)
	}
	return own, shared, nil
}

// markedVolumes finds volumes an earlier destroy of this server recorded and did not delete.
func (s *service) markedVolumes(ctx context.Context, c creds, zone, serverID string) ([]string, error) {
	mark := markPrefix + serverID
	var out []string
	for page := 1; page <= maxCatalogPages; page++ {
		q := url.Values{"project_id": {c.ProjectID}, "tags": {mark}, "page_size": {pageSize}, "page": {strconv.Itoa(page)}}
		r, err := s.cl.call(ctx, c, "GET", blockPath(zone, "/volumes"), q, nil, true)
		if err != nil {
			return nil, err
		}
		if !okCode(r.code) {
			return nil, blockFail(c, r)
		}
		var body struct {
			Volumes []blockVolume `json:"volumes"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		for _, v := range body.Volumes {
			// The tag is checked again here: a loose server side filter must not widen what gets deleted.
			if v.ProjectID == c.ProjectID && uuidPattern.MatchString(v.ID) && slices.Contains(v.Tags, mark) {
				out = append(out, v.ID)
			}
		}
		if len(body.Volumes) < pageLen {
			break
		}
	}
	return out, nil
}

// deleteVolume makes one attempt. An empty reason means the volume is gone, final means waiting cannot help.
func (s *service) deleteVolume(ctx context.Context, c creds, zone, serverID, id string) (reason string, final bool) {
	v, err := s.getVolume(ctx, c, zone, id)
	switch {
	case err != nil:
		return status.Convert(err).Message(), status.Code(err) == codes.PermissionDenied
	case v == nil || v.Status == "deleted" || v.Status == "deleting":
		return "", true
	case v.usedElsewhere(serverID):
		mark := markPrefix + serverID
		tags := slices.DeleteFunc(slices.Clone(v.Tags), func(t string) bool { return t == mark })
		if err := s.setTags(ctx, c, zone, id, tags); err != nil {
			return status.Convert(err).Message(), false
		}
		return attachedElse, true
	case len(v.References) > 0 || v.Status != "available":
		return "not yet detached", false
	}
	r, err := s.cl.call(ctx, c, "DELETE", blockPath(zone, "/volumes/"+id), nil, nil, false)
	switch {
	case err != nil:
		return status.Convert(err).Message(), false
	case okCode(r.code) || r.code == http.StatusNotFound:
		return "", true
	}
	return status.Convert(blockFail(c, r)).Message(), r.code == http.StatusForbidden
}

// deleteVolumes waits out the detach and returns one line per volume that was not deleted.
func (s *service) deleteVolumes(ctx context.Context, c creds, zone, serverID string, ids []string) []string {
	var left []string
	delay := backoffStart
	for attempt := 1; len(ids) > 0; attempt++ {
		var pending, why []string
		for _, id := range ids {
			reason, final := s.deleteVolume(ctx, c, zone, serverID, id)
			switch {
			case reason == "":
			case final:
				left = append(left, zone+"/"+id+" ("+reason+")")
			default:
				pending, why = append(pending, id), append(why, zone+"/"+id+" ("+reason+")")
			}
		}
		if ids = pending; len(ids) == 0 {
			break
		}
		deadline, bounded := ctx.Deadline()
		if attempt >= volumeAttempts || bounded && time.Until(deadline) < delay+reportMargin || s.cl.sleep(ctx, delay) != nil {
			return append(left, why...)
		}
		delay = min(delay*2, maxBackoff)
	}
	return left
}

func leftError(left []string) error {
	return status.Error(codes.FailedPrecondition, "the server was terminated but block volumes remain and may still bill: "+strings.Join(left, ", "))
}
