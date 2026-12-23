package main

import (
	"context"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

// Leftover ids ride in CloudServerRef.server_id because the contract has no kind field.
// Plain "<region>/<id>" is an instance, "disk:", "eip:" are billable and deletable, "vpc:", "vsw:", "sg:" are kept.
const (
	leftoverTag = "levelrail-leftovers"
	prefixDisk  = "disk:"
	prefixEIP   = "eip:"
	prefixVpc   = "vpc:"
	prefixVsw   = "vsw:"
	prefixSG    = "sg:"
	keptReason  = "kept, shared network is never deleted"
	pageSizeEnv = "ALIBABA_PAGE_SIZE"
	defaultPage = 50
	// DescribeVpcs and DescribeVSwitches cap a page at 50.
	maxPageSize   = 50
	maxLeftPages  = 40
	diskAvailable = "Available"
)

var (
	diskPattern = regexp.MustCompile(`^d-[a-z0-9]{4,40}$`)
	eipPattern  = regexp.MustCompile(`^eip-[a-z0-9]{4,40}$`)
)

type tagList struct {
	Tag []struct {
		TagKey   string `json:"TagKey"`
		Key      string `json:"Key"`
		TagValue string `json:"TagValue"`
		Value    string `json:"Value"`
	} `json:"Tag"`
}

// provision returns the provision id set at create, or empty. A value written by an older destroy is not one.
func (t tagList) provision() string {
	for _, x := range t.Tag {
		if v := x.TagValue + x.Value; (x.TagKey == provisionKey || x.Key == provisionKey) && !strings.HasPrefix(v, markPrefix) {
			return v
		}
	}
	return ""
}

func (t tagList) hasProvision() bool { return t.provision() != "" }

type diskJSON struct {
	ID     string  `json:"DiskId"`
	Name   string  `json:"DiskName"`
	Status string  `json:"Status"`
	Type   string  `json:"Type"`
	Tags   tagList `json:"Tags"`
	// InstanceID is the instance the disk is attached to, empty once detached.
	InstanceID         string `json:"InstanceId"`
	DeleteWithInstance bool   `json:"DeleteWithInstance"`
	Attachments        struct {
		Attachment []struct {
			InstanceID string `json:"InstanceId"`
		} `json:"Attachment"`
	} `json:"Attachments"`
}

type eipJSON struct {
	ID     string  `json:"AllocationId"`
	IP     string  `json:"IpAddress"`
	Name   string  `json:"Name"`
	Status string  `json:"Status"`
	Tags   tagList `json:"Tags"`
}

func leftoverPageSize() int {
	if n, err := strconv.Atoi(os.Getenv(pageSizeEnv)); err == nil && n > 0 && n <= maxPageSize {
		return n
	}
	return defaultPage
}

// pages walks a paged list until a short page or the reported total, with a hard page cap.
func pages[T any](fetch func(page, size int) ([]T, int, error)) ([]T, error) {
	size := leftoverPageSize()
	var all []T
	for page := 1; page <= maxLeftPages; page++ {
		items, total, err := fetch(page, size)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if len(items) < size || (total > 0 && len(all) >= total) {
			break
		}
	}
	return all, nil
}

func pageQuery(q url.Values, page, size int) url.Values {
	q.Set("PageNumber", strconv.Itoa(page))
	q.Set("PageSize", strconv.Itoa(size))
	return q
}

func (s *service) taggedInstances(ctx context.Context, c creds, region string) ([]instJSON, error) {
	return pages(func(page, size int) ([]instJSON, int, error) {
		var body struct {
			Total     int `json:"TotalCount"`
			Instances struct {
				Instance []instJSON `json:"Instance"`
			} `json:"Instances"`
		}
		q := pageQuery(url.Values{"Tag.1.Key": {provisionKey}}, page, size)
		if err := s.cl.get(ctx, c, region, "DescribeInstances", q, &body); err != nil {
			return nil, 0, err
		}
		out := []instJSON{}
		for _, v := range body.Instances.Instance {
			if v.Tags.hasProvision() {
				out = append(out, v)
			}
		}
		return out, body.Total, nil
	})
}

func (s *service) describeDisks(ctx context.Context, c creds, region string, base url.Values) ([]diskJSON, error) {
	return pages(func(page, size int) ([]diskJSON, int, error) {
		var body struct {
			Total int `json:"TotalCount"`
			Disks struct {
				Disk []diskJSON `json:"Disk"`
			} `json:"Disks"`
		}
		q := pageQuery(url.Values{}, page, size)
		for k, v := range base {
			q[k] = v
		}
		if err := s.cl.get(ctx, c, region, "DescribeDisks", q, &body); err != nil {
			return nil, 0, err
		}
		return body.Disks.Disk, body.Total, nil
	})
}

func (s *service) describeEips(ctx context.Context, c creds, region string, base url.Values) ([]eipJSON, error) {
	return pages(func(page, size int) ([]eipJSON, int, error) {
		var body struct {
			Total int `json:"TotalCount"`
			Eips  struct {
				Eip []eipJSON `json:"EipAddress"`
			} `json:"EipAddresses"`
		}
		q := pageQuery(url.Values{}, page, size)
		for k, v := range base {
			q[k] = v
		}
		if err := s.cl.vpcGet(ctx, c, region, "DescribeEipAddresses", q, &body); err != nil {
			return nil, 0, err
		}
		return body.Eips.Eip, body.Total, nil
	})
}

// leftovers lists every tagged instance, unattached tagged disk and unattached tagged EIP of one region,
// then the shared network it keeps. Nothing is deleted here.
func (s *service) leftovers(ctx context.Context, c creds, region string) ([]*pluginpb.CloudServerRef, error) {
	out := []*pluginpb.CloudServerRef{}
	insts, err := s.taggedInstances(ctx, c, region)
	if err != nil {
		return nil, err
	}
	for _, v := range insts {
		out = append(out, &pluginpb.CloudServerRef{ServerId: joinID(region, v.ID), Name: v.Name, Ipv4: v.ipv4(), State: stateOf(v.Status)})
	}
	disks, err := s.describeDisks(ctx, c, region, url.Values{"Status": {diskAvailable}, "Tag.1.Key": {provisionKey}})
	if err != nil {
		return nil, err
	}
	for _, d := range disks {
		if d.Status == diskAvailable && d.Tags.hasProvision() && diskPattern.MatchString(d.ID) {
			out = append(out, &pluginpb.CloudServerRef{ServerId: prefixDisk + joinID(region, d.ID), Name: d.Name, State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING})
		}
	}
	eips, err := s.describeEips(ctx, c, region, url.Values{"Status": {"Available"}, "Tag.1.Key": {provisionKey}})
	if err != nil {
		return nil, err
	}
	for _, e := range eips {
		if e.Status == "Available" && e.Tags.hasProvision() && eipPattern.MatchString(e.ID) {
			out = append(out, &pluginpb.CloudServerRef{ServerId: prefixEIP + joinID(region, e.ID), Name: e.Name, Ipv4: e.IP, State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING})
		}
	}
	kept, err := s.keptNetwork(ctx, c, region)
	if err != nil {
		return nil, err
	}
	return append(out, kept...), nil
}

// keptNetwork reports the shared VPC, vSwitches and security group so the owner sees them, with the reason they stay.
func (s *service) keptNetwork(ctx context.Context, c creds, region string) ([]*pluginpb.CloudServerRef, error) {
	vpc, err := s.findVpc(ctx, c, region)
	if err != nil || vpc.ID == "" {
		return nil, err
	}
	keep := func(prefix, id, name string) *pluginpb.CloudServerRef {
		return &pluginpb.CloudServerRef{ServerId: prefix + joinID(region, id), Name: name + ": " + keptReason, State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING}
	}
	out := []*pluginpb.CloudServerRef{keep(prefixVpc, vpc.ID, vpc.Name)}
	vsws, err := pages(func(page, size int) ([]vswJSON, int, error) {
		var body struct {
			Total     int           `json:"TotalCount"`
			VSwitches flex[vswJSON] `json:"VSwitches"`
		}
		q := pageQuery(url.Values{"VpcId": {vpc.ID}}, page, size)
		if err := s.cl.vpcGet(ctx, c, region, "DescribeVSwitches", q, &body); err != nil {
			return nil, 0, err
		}
		return body.VSwitches.Items, body.Total, nil
	})
	if err != nil {
		return nil, err
	}
	for _, v := range vsws {
		if v.ID != "" && strings.HasPrefix(v.Name, vswitchPrefix) {
			out = append(out, keep(prefixVsw, v.ID, v.Name))
		}
	}
	var found struct {
		Groups flex[struct {
			ID   string `json:"SecurityGroupId"`
			Name string `json:"SecurityGroupName"`
		}] `json:"SecurityGroups"`
	}
	if err := s.cl.get(ctx, c, region, "DescribeSecurityGroups", url.Values{"SecurityGroupName": {groupName}, "VpcId": {vpc.ID}, "PageSize": {"50"}}, &found); err != nil {
		return nil, err
	}
	for _, g := range found.Groups.Items {
		if g.Name == groupName && g.ID != "" {
			out = append(out, keep(prefixSG, g.ID, g.Name))
		}
	}
	return out, nil
}

// resourceID splits a prefixed leftover id into its kind prefix, region and bare id.
func resourceID(v string) (prefix, region, id string, ok bool) {
	for _, p := range []string{prefixDisk, prefixEIP, prefixVpc, prefixVsw, prefixSG} {
		if rest, found := strings.CutPrefix(v, p); found {
			region, id, found = strings.Cut(rest, "/")
			return p, region, id, found && regionOK(region) == nil && id != ""
		}
	}
	return "", "", "", false
}

// deleteLeftover removes one tagged instance, unattached disk or unattached EIP after reading it back and checking its tag.
// A missing resource is success. An untagged or attached one is refused even when the caller asks.
func (s *service) deleteLeftover(ctx context.Context, c creds, prefix, region, id string) error {
	switch prefix {
	case prefixVpc, prefixVsw, prefixSG:
		return status.Error(codes.FailedPrecondition, keptReason)
	case prefixDisk:
		if !diskPattern.MatchString(id) {
			return nil
		}
		found, err := s.describeDisks(ctx, c, region, url.Values{"DiskIds": {`["` + id + `"]`}})
		if err != nil {
			return err
		}
		for _, d := range found {
			if d.ID != id {
				continue
			}
			if !d.Tags.hasProvision() {
				return status.Error(codes.FailedPrecondition, "refusing to delete a disk without the levelrail tag")
			}
			if d.Status != diskAvailable {
				return status.Error(codes.FailedPrecondition, "refusing to delete a disk that is attached")
			}
			return s.release(ctx, c, region, "DeleteDisk", url.Values{"DiskId": {id}}, false)
		}
		return nil
	case prefixEIP:
		if !eipPattern.MatchString(id) {
			return nil
		}
		found, err := s.describeEips(ctx, c, region, url.Values{"AllocationId": {id}})
		if err != nil {
			return err
		}
		for _, e := range found {
			if e.ID != id {
				continue
			}
			if !e.Tags.hasProvision() {
				return status.Error(codes.FailedPrecondition, "refusing to release an address without the levelrail tag")
			}
			if e.Status != "Available" {
				return status.Error(codes.FailedPrecondition, "refusing to release an address that is in use")
			}
			return s.release(ctx, c, region, "ReleaseEipAddress", url.Values{"AllocationId": {id}}, true)
		}
		return nil
	}
	return nil
}

// release runs one delete action. NotFound means it is already gone.
func (s *service) release(ctx context.Context, c creds, region, action string, q url.Values, vpc bool) error {
	call := s.cl.call
	if vpc {
		call = s.cl.vpcCall
	}
	r, err := call(ctx, c, region, action, q, false)
	if err != nil {
		return err
	}
	if !okCode(r.code) && !notFound(errOf(r).Code) {
		return fail(c, r)
	}
	return nil
}

// taggedInstance reads the instance back. It returns nil when it is gone, and refuses one without the levelrail tag.
func (s *service) taggedInstance(ctx context.Context, c creds, region, id string) (*instJSON, error) {
	found, err := describeInstances(ctx, s.cl, c, region, url.Values{"InstanceIds": {`["` + id + `"]`}})
	if err != nil {
		return nil, err
	}
	for _, v := range found {
		if v.ID != id {
			continue
		}
		if !v.Tags.hasProvision() {
			return nil, status.Error(codes.FailedPrecondition, "refusing to delete an instance without the levelrail tag")
		}
		return &v, nil
	}
	return nil, nil //nolint:nilnil // nil means the instance is gone
}
