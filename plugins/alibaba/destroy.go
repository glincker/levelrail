package main

import (
	"context"
	"net/url"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	// markPrefix is what an earlier build wrote at destroy time. It never proves that we created a resource.
	markPrefix = "levelrail-delete-"
	systemDisk = "system"
	notOurs    = "not created by Levelrail, left in place"
	keptByFlag = "set to outlive the server, left in place"
)

// destroy deletes the instance only. Everything our create call makes is released with it by the provider,
// so any disk or EIP that outlives it is reported by id and never deleted here.
func (s *service) destroy(ctx context.Context, c creds, region, id string) error {
	inst, err := s.taggedInstance(ctx, c, region, id)
	if err != nil || inst == nil {
		return err
	}
	kept, err := s.keptDisks(ctx, c, region, inst)
	if err != nil {
		return err
	}
	if inst.Eip.ID != "" {
		kept = append(kept, prefixEIP+joinID(region, inst.Eip.ID)+" ("+notOurs+")")
	}
	if err := s.release(ctx, c, region, "DeleteInstance", url.Values{"InstanceId": {id}, "Force": {"true"}}, false); err != nil {
		return err
	}
	if len(kept) > 0 {
		return status.Error(codes.FailedPrecondition, "the server was deleted but resources remain and may still bill: "+strings.Join(kept, ", "))
	}
	return nil
}

// keptDisks reports the disks that outlive the instance. It refuses when the delete would take a disk
// that did not come with our create call.
func (s *service) keptDisks(ctx context.Context, c creds, region string, inst *instJSON) ([]string, error) {
	found, err := s.describeDisks(ctx, c, region, url.Values{"InstanceId": {inst.ID}})
	if err != nil {
		return nil, err
	}
	var kept []string
	for _, d := range found {
		if !d.attachedTo(inst.ID) {
			continue
		}
		name := prefixDisk + joinID(region, d.ID)
		created := d.Type == systemDisk || d.Tags.provision() != "" && d.Tags.provision() == inst.Tags.provision()
		switch {
		case d.DeleteWithInstance && !created:
			return nil, status.Error(codes.FailedPrecondition, "nothing was deleted: "+name+" was not created by Levelrail and would be deleted with the server, detach it or turn off its release with instance setting first")
		case d.DeleteWithInstance:
		case created:
			kept = append(kept, name+" ("+keptByFlag+")")
		default:
			kept = append(kept, name+" ("+notOurs+")")
		}
	}
	return kept, nil
}

func (d diskJSON) attachedTo(id string) bool {
	if d.InstanceID == id {
		return true
	}
	for _, a := range d.Attachments.Attachment {
		if a.InstanceID == id {
			return true
		}
	}
	return false
}
