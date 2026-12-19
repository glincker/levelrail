package provision

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

const linodeBaseURL = "https://api.linode.com/v4"

// linodeMaxPages bounds page-number pagination so a misbehaving server
// cannot loop a catalog request forever.
const linodeMaxPages = 20

// linodePageSize is the largest page Linode allows.
const linodePageSize = 500

// linodeImage is the Ubuntu LTS image id; it supports cloud-init metadata.
const linodeImage = "linode/ubuntu24.04"

// linodeMaxTag is Linode's tag length limit.
const linodeMaxTag = 50

// linodeIDRe keeps an empty or odd stored id from becoming a different route.
var linodeIDRe = regexp.MustCompile(`^[0-9]{1,18}$`)

// linodeLabelBad matches runs of characters Linode labels do not allow.
var linodeLabelBad = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// linodeLabelRuns matches consecutive separators, which Linode rejects.
var linodeLabelRuns = regexp.MustCompile(`[._-]{2,}`)

// Linode implements Provisioner against the Linode (Akamai) API v4
// (https://techdocs.akamai.com/linode-api), bearer token auth, no SDK.
type Linode struct {
	client *httpClient
	token  string
}

// NewLinode returns a Linode provisioner authenticating with a personal
// access token.
func NewLinode(token string) *Linode {
	// ref: 7f5020ac93c6
	return &Linode{client: newHTTPClient(linodeBaseURL, token), token: token}
}

// linodeError keeps the HTTP status but drops the provider body and any
// trace of the token.
func (l *Linode) linodeError(op string, err error) error {
	var pe *ProviderError
	if errors.As(err, &pe) {
		return fmt.Errorf("provision: linode %s: %w", op, &ProviderError{Status: pe.Status})
	}
	if l.token != "" && strings.Contains(err.Error(), l.token) {
		return fmt.Errorf("provision: linode %s: %s", op, strings.ReplaceAll(err.Error(), l.token, "[redacted]"))
	}
	return fmt.Errorf("provision: linode %s: %w", op, err)
}

type linodePage struct {
	Page  int `json:"page"`
	Pages int `json:"pages"`
}

// linodePages walks every numbered page of a list endpoint.
func linodePages[T any](ctx context.Context, l *Linode, op, path string, page func(*T) linodePage, each func(*T)) error {
	for n := 1; n <= linodeMaxPages; n++ {
		var out T
		p := fmt.Sprintf("%s?page=%d&page_size=%d", path, n, linodePageSize)
		if err := l.client.do(ctx, http.MethodGet, p, nil, &out); err != nil {
			return l.linodeError(op, err)
		}
		each(&out)
		if pg := page(&out); pg.Page >= pg.Pages {
			return nil
		}
	}
	return nil
}

type linodeRegionsResponse struct {
	Data []struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	} `json:"data"`
	linodePage
}

// ListRegions calls GET /regions, following every page.
func (l *Linode) ListRegions(ctx context.Context) ([]Region, error) {
	var regions []Region
	err := linodePages(ctx, l, "list regions", "/regions",
		func(r *linodeRegionsResponse) linodePage { return r.linodePage },
		func(r *linodeRegionsResponse) {
			for _, x := range r.Data {
				regions = append(regions, Region{ID: x.ID, Name: x.Label})
			}
		})
	return regions, err
}

type linodeTypesResponse struct {
	Data []struct {
		ID     string `json:"id"`
		Label  string `json:"label"`
		Memory int    `json:"memory"` // MB
		Disk   int    `json:"disk"`   // MB
		VCPUs  int    `json:"vcpus"`
		Price  struct {
			Monthly float64 `json:"monthly"`
		} `json:"price"`
	} `json:"data"`
	linodePage
}

// ListSizes calls GET /linode/types. Regions stays empty: the API lists only
// regions with different pricing, not availability, so no region check.
func (l *Linode) ListSizes(ctx context.Context, _ string) ([]Size, error) {
	var sizes []Size
	err := linodePages(ctx, l, "list types", "/linode/types",
		func(r *linodeTypesResponse) linodePage { return r.linodePage },
		func(r *linodeTypesResponse) {
			for _, t := range r.Data {
				sizes = append(sizes, Size{
					ID: t.ID, Name: t.Label, VCPUs: t.VCPUs, Memory: t.Memory, Disk: t.Disk / 1024,
					PriceMonthly: strconv.FormatFloat(t.Price.Monthly, 'f', 2, 64), Currency: "USD",
				})
			}
		})
	return sizes, err
}

// linodeTag ties an instance to its provision row. Linode tags max out at
// 50 characters, so the id is clipped to fit.
func linodeTag(provisionID string) string {
	t := "lr-prov-" + linodeLabelBad.ReplaceAllString(provisionID, "-")
	if len(t) > linodeMaxTag {
		t = t[:linodeMaxTag]
	}
	return t
}

// linodeLabel turns a server name into a valid, account-unique label:
// 3 to 64 chars of [A-Za-z0-9._-], no separator runs, alphanumeric ends.
func linodeLabel(name, provisionID string) string {
	s := name
	if provisionID != "" {
		s += "-" + provisionID
	}
	s = linodeLabelBad.ReplaceAllString(s, "-")
	s = linodeLabelRuns.ReplaceAllString(s, "-")
	if len(s) > 64 {
		s = s[:64]
	}
	s = strings.Trim(s, "._-")
	if len(s) < 3 {
		s = "lr-" + s
		s = strings.Trim(s, "._-")
	}
	return s
}

// linodeRootPass is required by the API. It is random, sent once, and never
// stored or returned: access is by the cloud-init agent, not a password.
func linodeRootPass() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", errors.New("provision: linode: generate root credential failed")
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

type linodeCreateRequest struct {
	Region   string   `json:"region"`
	Type     string   `json:"type"`
	Image    string   `json:"image"`
	Label    string   `json:"label"`
	RootPass string   `json:"root_pass"`
	Tags     []string `json:"tags,omitempty"`
	Booted   bool     `json:"booted"`
	Metadata struct {
		UserData string `json:"user_data"`
	} `json:"metadata"`
}

type linodeInstance struct {
	ID     int      `json:"id"`
	Status string   `json:"status"`
	IPv4   []string `json:"ipv4"`
	Tags   []string `json:"tags"`
}

// publicIPv4 returns the first non-private address, or empty.
func (i linodeInstance) publicIPv4() string {
	for _, a := range i.IPv4 {
		if ip := net.ParseIP(a); ip != nil && !ip.IsPrivate() {
			return a
		}
	}
	return ""
}

// findByTag looks for an instance already tagged for this provision.
func (l *Linode) findByTag(ctx context.Context, tag string) (*linodeInstance, error) {
	var out struct {
		Data []linodeInstance `json:"data"`
	}
	hdr := map[string]string{"X-Filter": `{"tags":"` + tag + `"}`}
	if _, err := l.client.doHeaders(ctx, http.MethodGet, "/linode/instances?page_size=25", hdr, nil, &out); err != nil {
		return nil, l.linodeError("find instance", err)
	}
	for i := range out.Data {
		if containsString(out.Data[i].Tags, tag) {
			return &out.Data[i], nil
		}
	}
	return nil, nil
}

// CreateServer calls POST /linode/instances. Linode has no idempotency key,
// so a retry first finds an instance tagged with the same ProvisionID and
// returns it instead of creating a second server.
// AllowSSHInbound is ignored: Linode has no default firewall, all ports are open.
func (l *Linode) CreateServer(ctx context.Context, opts CreateOpts) (serverID, ipAddr string, err error) {
	if opts.ProvisionID != "" {
		existing, err := l.findByTag(ctx, linodeTag(opts.ProvisionID))
		if err != nil {
			return "", "", err
		}
		if existing != nil {
			return strconv.Itoa(existing.ID), existing.publicIPv4(), nil
		}
	}
	pass, err := linodeRootPass()
	if err != nil {
		return "", "", err
	}
	req := linodeCreateRequest{
		Region: opts.Region, Type: opts.Size, Image: linodeImage,
		Label: linodeLabel(opts.Name, opts.ProvisionID), RootPass: pass, Booted: true,
		Tags: []string{"levelrail"},
	}
	if opts.ProvisionID != "" {
		req.Tags = append(req.Tags, linodeTag(opts.ProvisionID))
	}
	req.Metadata.UserData = base64.StdEncoding.EncodeToString([]byte(opts.UserData))
	var out linodeInstance
	if err := l.client.do(ctx, http.MethodPost, "/linode/instances", req, &out); err != nil {
		return "", "", l.linodeError("create instance", err)
	}
	return strconv.Itoa(out.ID), out.publicIPv4(), nil
}

// GetServer calls GET /linode/instances/{id}.
func (l *Linode) GetServer(ctx context.Context, id string) (ServerStatus, string, error) {
	if !linodeIDRe.MatchString(id) {
		return "", "", errors.New("provision: linode get instance: invalid instance id")
	}
	var out linodeInstance
	if err := l.client.do(ctx, http.MethodGet, "/linode/instances/"+id, nil, &out); err != nil {
		return "", "", l.linodeError("get instance", err)
	}
	ip := out.publicIPv4()
	return linodeStatus(out.Status, ip), ip, nil
}

func linodeStatus(status, ip string) ServerStatus {
	switch status {
	case "running":
		if ip != "" {
			return ServerStatusRunning
		}
		return ServerStatusPending
	case "provisioning", "booting", "rebooting", "migrating", "cloning", "restoring", "rebuilding", "busy":
		return ServerStatusPending
	default:
		return ServerStatusError
	}
}

// DeleteServer calls DELETE /linode/instances/{id} for the stored id only. A
// 404 means it is already gone, which is success for a retried destroy.
func (l *Linode) DeleteServer(ctx context.Context, id string) error {
	if !linodeIDRe.MatchString(id) {
		return errors.New("provision: linode delete instance: invalid instance id")
	}
	err := l.client.do(ctx, http.MethodDelete, "/linode/instances/"+id, nil, nil)
	var pe *ProviderError
	if errors.As(err, &pe) && pe.Status == http.StatusNotFound {
		return nil
	}
	if err != nil {
		return l.linodeError("delete instance", err)
	}
	return nil
}
