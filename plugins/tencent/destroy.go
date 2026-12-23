package main

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	notOurs       = "not created by Levelrail, left in place"
	publicIPClass = "WanIP"
)

var diskPattern = regexp.MustCompile(`^disk-[a-z0-9]{4,40}$`)

type diskJSON struct {
	ID       string `json:"DiskId"`
	Portable bool   `json:"Portable"`
	// DeleteWithInstance disks are released by the provider itself.
	DeleteWithInstance bool `json:"DeleteWithInstance"`
}

type eipJSON struct {
	ID         string `json:"AddressId"`
	Type       string `json:"AddressType"`
	InstanceID string `json:"InstanceId"`
}

// keptDisks reports the data disks that outlive the instance. Create makes none, so each one is the user's,
// and it refuses when terminate would delete one or when that cannot be ruled out.
func (s *service) keptDisks(ctx context.Context, c creds, region string, inst instJSON) ([]string, error) {
	var ids []string
	for _, d := range inst.DataDisks {
		if diskPattern.MatchString(d.ID) {
			ids = append(ids, d.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var body struct {
		Set []diskJSON `json:"DiskSet"`
	}
	if err := s.cl.get(ctx, c, svcCBS, region, "DescribeDisks", map[string]any{"DiskIds": ids, "Limit": pageLimit}, &body); err != nil {
		return nil, err
	}
	var kept []string
	for _, id := range ids {
		i := slices.IndexFunc(body.Set, func(d diskJSON) bool { return d.ID == id })
		if i < 0 || !body.Set[i].Portable || body.Set[i].DeleteWithInstance {
			return nil, status.Error(codes.FailedPrecondition, "nothing was deleted: disk "+joinID(region, id)+" was not created by Levelrail and could be deleted with the server, detach it or turn off its release with instance setting first")
		}
		kept = append(kept, "disk "+joinID(region, id)+" ("+notOurs+")")
	}
	return kept, nil
}

// keptEIPs reports the elastic IPs bound to the instance. Create only asks for the instance's own public address.
func (s *service) keptEIPs(ctx context.Context, c creds, region, id string) ([]string, error) {
	var body struct {
		Set []eipJSON `json:"AddressSet"`
	}
	p := map[string]any{"Filters": []filter{{"instance-id", []string{id}}}, "Limit": pageLimit}
	if err := s.cl.get(ctx, c, svcVPC, region, "DescribeAddresses", p, &body); err != nil {
		return nil, err
	}
	var kept []string
	for _, a := range body.Set {
		if a.InstanceID == id && a.Type != publicIPClass {
			kept = append(kept, "eip "+joinID(region, a.ID)+" ("+notOurs+")")
		}
	}
	return kept, nil
}

// destroy terminates the instance only. Its system disk and own public address go with it, and any disk or
// EIP that outlives it is reported by id and never deleted.
func (s *service) destroy(ctx context.Context, c creds, region, id string) error {
	found, err := describeInstances(ctx, s.cl, c, region, map[string]any{"InstanceIds": []string{id}})
	if err != nil {
		return err
	}
	var kept []string
	for _, v := range found {
		if v.ID != id || !v.live() {
			continue
		}
		// Read first: a failure here leaves the instance intact to retry.
		disks, err := s.keptDisks(ctx, c, region, v)
		if err != nil {
			return err
		}
		eips, err := s.keptEIPs(ctx, c, region, id)
		if err != nil {
			return err
		}
		kept = append(disks, eips...)
	}
	// Both release flags would take resources of the user, so they stay off.
	p := map[string]any{"InstanceIds": []string{id}, "ReleaseAddress": false, "ReleasePrepaidDataDisks": false}
	r, err := s.cl.call(ctx, c, svcCVM, region, "TerminateInstances", p, false)
	if err != nil {
		return err
	}
	e := errOf(r)
	// A server already gone or already being released counts as deleted.
	if !r.ok() && !notFound(e.Code) && !strings.Contains(e.Code, "Terminating") {
		return fail(c, r)
	}
	if len(kept) > 0 {
		return status.Error(codes.FailedPrecondition, "the server was terminated but resources remain and may still bill: "+strings.Join(kept, ", "))
	}
	return nil
}
